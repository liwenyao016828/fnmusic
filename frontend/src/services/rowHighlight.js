/**
 * 跨页定位高亮 —— 控制台「近期活动」点一条，跳过去以后把**那一条**指出来。
 *
 * 2026-12-11 用户口径：「近期活动,点击的每个活动,在跳转后,增加一个动效表明是哪条日志
 * 或者记录等.」——以前 `open()` 只做 navigateTo(view, segment)，到了目标页是一整片
 * 列表，用户还得自己找刚才点的是哪条。
 *
 * 做法（不引三方库、不碰目标页的数据流）：
 *   1. 目标行的 DOM 上带 `data-hl="<kind>:<hash>"`，整块列表带 `data-hl-group="<kind>"`；
 *   2. 活动条目带上同一份 kind + key，跳转前调 `requestHighlight()`；
 *   3. 本模块盯 `currentView` / 当前分段：视图和分段都对上以后开始找那一行 ——
 *      找到就滚到它、加 `.ys-row-flash` 闪一下；找不到（数据还没回来、或这条不在
 *      当前筛选/分页里）就退到「整块列表」闪，并且明确告诉用户原因。
 *
 * ⚠️ 两个坑：
 *   · 同一份组件会在多个分段里各挂一份（App.vue 的 v-show 切换），
 *     DOM 里会有多个同 key 的节点 —— **只认当前可见的那个**（getClientRects 非空）。
 *   · key 一律过 `hashKey()` 再进 DOM 属性/选择器：日志的 key 是
 *     `时间|来源|正文`，又长又可能带引号，直接拼进属性会拼出坏选择器。
 */
import { ref, watch } from 'vue'
import { notify } from './feedback.js'
import { currentView, segmentOf } from './navBus.js'

/** 待处理的高亮请求（一次只处理一个；null = 没有） */
export const pendingHighlight = ref(null)

/** 行闪一下的时长（与 style.css 的 .ys-row-flash 动画时长一致） */
const FLASH_MS = 2800
/** 目标行还没渲染出来时的重试间隔 / 最多等多久（后端数据慢时日志页可能得等一会儿） */
const RETRY_MS = 140
const DEADLINE_MS = 6000

let seq = 0
let timer = null

/**
 * 申请一次跨页高亮。
 *
 * @param {{view:string, segment?:string, kind:string, key:string|number,
 *          label?:string, section?:boolean}} payload
 *   · view / segment：跳过去的目标页（与 navigateTo 的参数一致）
 *   · kind / key：要指出的那条记录（key 与目标页 data-hl 上的 key 同源）
 *   · label：提示语里的中文名，如「下载完成 · 晴天」
 *   · section：true 表示「这次只跳到整个区块」（记录与日志里的入口按钮），不找行
 * @returns {number|null} token（null = 参数不全，忽略）
 */
export function requestHighlight(payload) {
  if (!payload || !payload.view || !payload.kind || payload.key == null) return null
  seq += 1
  pendingHighlight.value = { ...payload, token: seq, at: Date.now() }
  return seq
}

/** 处理完 / 放弃时收尾（token 不匹配说明已经有更新的请求，别把别人的清掉） */
export function clearHighlight(token) {
  const cur = pendingHighlight.value
  if (!cur) return
  if (token != null && cur.token !== token) return
  pendingHighlight.value = null
}

/** 字符串短哈希（djb2 → base36）：只为了把长 key 塞进 DOM 属性，不做安全用途 */
export function hashKey(input) {
  const s = String(input == null ? '' : input)
  let h = 5381
  for (let i = 0; i < s.length; i += 1) h = ((h << 5) + h + s.charCodeAt(i)) >>> 0
  return h.toString(36)
}

/** 行 key → data-hl 属性值。目标页与活动页必须用同一个函数算。 */
export function hlAttr(kind, key) {
  return `${kind}:${hashKey(key)}`
}

/**
 * 日志行的稳定 key：控制台与「系统 → 日志」两边读同一个接口、同一份字段，
 * 拼法必须一模一样（`time` 可能只出现在 at 里，见 LogViewer 的 serverTime）。
 */
export function logRowKey(entry) {
  const e = entry || {}
  return `${e.time || e.at || ''}|${e.source || ''}|${e.message || ''}`
}

/** 音质替换行的稳定 key（QualityView 与 ActivityView 都按 at + 曲目标题认人） */
export function qualityRowKey(row) {
  const r = row || {}
  return `${r.at || ''}|${r.title || r.path || ''}`
}

function escAttr(value) {
  return String(value).replace(/\\/g, '\\\\').replace(/"/g, '\\"')
}

/**
 * 元素是否「当前看得见」。
 *
 * ⚠️ 横向滑动分页（.swipe-page）会把**所有**已挂载的页都留在 DOM 里，
 * 只是用 transform 横向挪开 —— 它们的 getClientRects() 也非空！
 * 只判「有矩形」会选到隔壁那页的同名行（DownloadQueuePanel 就同时挂在
 * 抽屉 / 完整队列页 / 曲库管家三处）。
 * 所以这里额外要求：**横向**与视口有交叠（纵向不要求 —— 目标行可能在长列表
 * 下面还没滚到，等下要自己滚它）。
 */
function isVisible(el) {
  if (!el || typeof el.getClientRects !== 'function') return false
  const rects = el.getClientRects()
  if (!rects.length) return false
  const rect = rects[0]
  if (!(rect.width > 0) || !(rect.height > 0)) return false
  const vw = (typeof window !== 'undefined' && window.innerWidth) || 0
  if (!vw) return true
  return rect.right > 0 && rect.left < vw
}

/**
 * 找目标元素：先找那一行，找不到退到「整块列表」。
 * @returns {{el:Element, scope:'row'|'group'}|null}
 */
export function findHighlightTarget(kind, key) {
  if (typeof document === 'undefined') return null
  const rows = Array.from(document.querySelectorAll(`[data-hl="${escAttr(hlAttr(kind, key))}"]`))
  const row = rows.find(isVisible)
  if (row) return { el: row, scope: 'row' }
  const groups = Array.from(document.querySelectorAll(`[data-hl-group="${escAttr(kind)}"]`))
  const group = groups.find(isVisible)
  return group ? { el: group, scope: 'group' } : null
}

/**
 * 只做**纵向**滚动，把目标行滚到所在滚动容器的中间。
 *
 * ⚠️ 为什么不用 `el.scrollIntoView()`：它会把**所有**可滚祖先都滚一遍，
 * 包括横向的滑动分页容器（.swipe-page 那一串）—— 那样整页会被横向甩到一边，
 * 界面直接空掉（实测踩过：定位日志行后主区一片空白）。
 * 这里自己沿滚动链由外向内调 scrollTop，横向一律不碰。
 */
function scrollRowIntoView(el) {
  if (typeof window === 'undefined' || !el) return
  const chain = []
  let node = el.parentElement
  while (node && node !== document.body && node !== document.documentElement) {
    const cs = window.getComputedStyle(node)
    const scrollable = /(auto|scroll)/.test(cs.overflowY) && node.scrollHeight > node.clientHeight + 1
    if (scrollable) chain.push(node)
    node = node.parentElement
  }
  // 由外向内：先滚外层，内层滚完后外层位置不再变
  for (const sc of chain.reverse()) {
    const sr = sc.getBoundingClientRect()
    const er = el.getBoundingClientRect()
    const delta = (er.top - sr.top) - (sc.clientHeight - er.height) / 2
    if (Math.abs(delta) > 1) {
      try {
        sc.scrollTo({ top: sc.scrollTop + delta, behavior: 'smooth' })
      } catch (_) {
        sc.scrollTop += delta
      }
    }
  }
}

/** 滚到元素 + 闪一下（连续点同一条也要能重新播放） */
export function flashElement(el) {
  if (!el || !el.classList) return
  el.classList.remove('ys-row-flash')
  // 读一次布局，强制把「移除 → 添加」合成两次真实的状态变化，动画才会重头播
  void el.offsetWidth
  el.classList.add('ys-row-flash')
  scrollRowIntoView(el)
  if (typeof window !== 'undefined') {
    window.setTimeout(() => el.classList.remove('ys-row-flash'), FLASH_MS)
  }
}

function stopTimer() {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
}

/** 视图/分段已对上 → 反复找目标，找到就闪，超时就收摊 */
function run() {
  stopTimer()
  const req = pendingHighlight.value
  if (!req) return
  if (req.view !== currentView.value) return
  if (req.segment && req.segment !== segmentOf(currentView.value)) return

  const id = req.token
  const deadline = Date.now() + DEADLINE_MS

  const tick = () => {
    timer = null
    const cur = pendingHighlight.value
    if (!cur || cur.token !== id) return

    // 「记录与日志」里的入口按钮只指到整块，不找具体行
    const hit = cur.section
      ? (() => {
        if (typeof document === 'undefined') return null
        const groups = Array.from(document.querySelectorAll(`[data-hl-group="${escAttr(cur.kind)}"]`))
        const el = groups.find(isVisible) || null
        return el ? { el, scope: 'group' } : null
      })()
      : findHighlightTarget(cur.kind, cur.key)

    if (hit) {
      flashElement(hit.el)
      notify(
        hit.scope === 'row'
          ? `已定位到：${cur.label || '这条记录'}`
          : `已跳到${cur.label || '对应列表'}，这条记录不在当前筛选/分页里`,
        { level: 'info' },
      )
      clearHighlight(id)
      return
    }
    if (Date.now() >= deadline) {
      clearHighlight(id)
      return
    }
    timer = setTimeout(tick, RETRY_MS)
  }
  tick()
}

// 请求本身、当前视图、当前分段，任一变就重试一次 —— 视图/分段没对上时 run() 会直接返回，
// 等 navigateTo 把两样都切好了再开始找。
watch(
  () => [pendingHighlight.value && pendingHighlight.value.token, currentView.value, segmentOf(currentView.value)],
  run,
)

/** 供测试：复位（生产代码不要用） */
export function __resetHighlight() {
  stopTimer()
  pendingHighlight.value = null
  seq = 0
}