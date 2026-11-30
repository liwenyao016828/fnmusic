/**
 * 音源冷却与「此刻正在用哪条源」——全站唯一的一份状态。
 *
 * 数据只有一个来源：`GET /api/download/backend/status` 的
 * `sources` / `active_source` / `cooldown`（后端 `backenddl.SourceHealth`）。
 * 队列页的「N 个源冷却中」和音源管理页的冷却面板都读这里，**不要各自再轮询一遍**
 * 同一个接口 —— 两处独立计时的结果是倒计时会差一两秒，用户看着像两个数。
 *
 * 为什么前端要自己算倒计时：后端只给「还剩多少毫秒」的快照，5 秒才刷一次；
 * 界面上那个数字每秒都要动，否则会像卡住。这就是这里的 `nowTick`。
 */
import { computed, ref } from 'vue'
import { BackendDownloadAPI } from '../api/client'

/** 后端最后一次回报的音源状态（已按「冷却中的在前」排好）。 */
const sources = ref([])
/** 此刻正在打哪条源（取音过程中才有值，空闲时为空串）。 */
const activeSource = ref('')
/** 冷却开关与时长（全局设置的回显，见 设置 → 下载 → 下载调度与冷却）。 */
const cooldown = ref({ enabled: true, seconds: 60 })
/** 这份快照是什么时候拿到的（毫秒），用来把 remain_ms 折算成倒计时。 */
const fetchedAt = ref(0)
/** 1 秒一跳的心跳，只为了让倒计时重算。 */
const tick = ref(0)

let pollTimer = 0
let tickTimer = 0
let refs = 0
let inflight = false

async function load() {
  if (inflight) return
  inflight = true
  try {
    const res = await BackendDownloadAPI.status()
    const data = res?.data || res || {}
    const list = Array.isArray(data.sources) ? data.sources : []
    const next = list.map((s) => ({
      id: String(s.id || s.source || ''),
      cooling: Boolean(s.cooling),
      remainMs: Number(s.remain_ms || s.remainMs || 0),
      fails: Number(s.fails || 0),
      ok: Number(s.ok || 0),
      reason: String(s.reason || ''),
      active: Boolean(s.active),
    })).filter((s) => s.id)
    sources.value = next
    activeSource.value = String(data.active_source || data.activeSource || '')
    const cd = data.cooldown || {}
    cooldown.value = {
      enabled: cd.enabled !== false,
      seconds: Number(cd.seconds || 0),
    }
    fetchedAt.value = Date.now()
  } catch (_) {
    // 后台队列没启用（404/501）或网络抖动：保留上一份快照，不把界面清空。
    // 冷却面板本来就不是关键路径，为它报错只会制造噪音。
  } finally {
    inflight = false
  }
}

/** 冷却中的源，按剩余时间升序；`remainSec` 每秒重算一次。 */
const cooling = computed(() => {
  const elapsed = tick.value ? tick.value - fetchedAt.value : 0
  return sources.value
    .filter((s) => s.cooling)
    .map((s) => ({ ...s, remainSec: Math.max(0, Math.round((s.remainMs - elapsed) / 1000)) }))
    .filter((s) => s.remainSec > 0)
    .sort((a, b) => a.remainSec - b.remainSec)
})

/** 最快恢复的那条还剩几秒（没有冷却中的源时为 0）。 */
const soonestSec = computed(() => (cooling.value.length ? cooling.value[0].remainSec : 0))

/**
 * 开始订阅。多次调用只保留一个定时器（引用计数），页面卸载时 stop。
 * 5 秒一轮够用：冷却最短 30 秒，界面上的数字交给本地心跳去跑。
 */
export function startSourceCooling() {
  refs += 1
  if (pollTimer) return
  load()
  pollTimer = setInterval(load, 5000)
  tickTimer = setInterval(() => { tick.value = Date.now() }, 1000)
}

export function stopSourceCooling() {
  refs = Math.max(0, refs - 1)
  if (refs > 0) return
  clearInterval(pollTimer)
  clearInterval(tickTimer)
  pollTimer = 0
  tickTimer = 0
}

/** 手动刷新（比如用户刚点完「恢复默认」）。 */
export function refreshSourceCooling() {
  return load()
}

export const sourceCooling = {
  sources,
  activeSource,
  cooldown,
  cooling,
  soonestSec,
  start: startSourceCooling,
  stop: stopSourceCooling,
  refresh: refreshSourceCooling,
}

/** 源 id → 人话：洛雪 lx:wy 这类要带出是哪个脚本源，只说「洛雪」等于没说。 */
export function coolingSourceLabel(id) {
  const v = String(id || '')
  if (!v) return '未知来源'
  const KNOWN = {
    wy: '网易云', tx: 'QQ 音乐', kg: '酷狗', kw: '酷我',
    mg: '咪咕', bq: '千千', bi: 'B站', native: '原生平台', lx: '洛雪', dl: '外挂池',
  }
  if (v.startsWith('lx:')) {
    const src = v.slice(3)
    return `洛雪 · ${KNOWN[src] || src.toUpperCase()}`
  }
  return KNOWN[v] || v.toUpperCase()
}
