<template>
  <!--
    musicdl 音源管理（v2.1.89）。

    # 为什么单独一页

    musicdl 真机上注册了 **56 个源** —— 挤在音源管理首页的一个卡片里放不下，
    而且这个页要做的事（逐个启用/停用 + 单源检测）与「导入 LX 脚本」完全是两件事。

    # 为什么要有「检测」

    **「注册了」不代表「能用」**：真机实测 56 个源里一大半在国内出不了结果
    （超时、被墙、站方改版）。没有检测，用户只能一个个启用再试着搜 —— 而
    启用一个坏源是有代价的：sidecar 每次搜索都会为它等满单源预算。
    所以这一页的核心是「让用户看得出哪些能用」，不是「把 56 个开关摆出来」。
  -->
  <div class="space-y-3">
    <!--
      pageError 只放**真的要用户动手**的错误。
      2026-10-18 用户报「musicdl 音源报错了」，截图里是一条淡红条
      「sidecar 没响应：… dial tcp 127.0.0.1:8901: connect: connection refused」——
      那其实是**首次开启时 sidecar 还在建 venv / 装依赖**（1-2 分钟）的正常中间态：
      源清单要连 8901，而那时进程还没起来。把它渲染成红色报错，用户会以为坏了。
      所以现在这种「还没起来」的情况归 statusNote（琥珀色的准备中），
      只有 failed / 真读不到清单才走这条红条。见 load() 里的 shouldShowSourcesError。
    -->
    <InlineNotice :text="pageError" />

    <!-- ── 状态 + 总开关 ── -->
    <div class="rounded-xl border border-[var(--ys-border)] bg-white px-4 py-3.5">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <div class="flex items-center gap-2">
            <h3 class="text-sm font-semibold text-gray-800">musicdl 外挂音源</h3>
            <span :class="['text-[10px] px-1.5 py-0.5 rounded-full border font-mono', badge.cls]">{{ badge.text }}</span>
          </div>
          <p class="mt-1 text-[11px] leading-relaxed text-gray-500">
            覆盖 {{ total }} 个音源；首次开启要装依赖，1-2 分钟。
          </p>
        </div>
        <button
          role="switch"
          :aria-checked="enabled ? 'true' : 'false'"
          :disabled="busy"
          @click="toggleMaster"
          :class="['relative w-11 h-6 rounded-full transition-colors shrink-0 disabled:opacity-50',
                   enabled ? 'bg-emerald-600' : 'bg-[var(--ys-line-control)]']">
          <span :class="['absolute top-0.5 left-0.5 w-5 h-5 rounded-full bg-white shadow transition-transform',
                         enabled ? 'translate-x-5' : '']" />
        </button>
      </div>
      <div v-if="enabled && statusNote" class="mt-2 flex items-start justify-between gap-2">
        <p class="text-[11px]" :class="statusTone">{{ statusNote }}</p>
        <button
          v-if="canRestart"
          :disabled="restarting"
          class="shrink-0 rounded-lg border border-[var(--ys-border)] px-2 py-1 text-[11px] text-gray-600 hover:border-emerald-200 hover:text-emerald-600 disabled:opacity-50"
          @click="restartSidecar">
          {{ restarting ? '正在重启…' : '重试启动' }}
        </button>
      </div>
    </div>

    <template v-if="enabled">
      <!-- ── 工具条 ── -->
      <div class="rounded-xl border border-[var(--ys-border)] bg-white px-4 py-3">
        <div class="flex flex-wrap items-center gap-2">
          <input
            v-model="filter"
            type="text"
            placeholder="过滤源名 / 短码…"
            class="flex-1 min-w-[10rem] rounded-lg border border-[var(--ys-line-control)] px-3 py-1.5 text-xs outline-none focus:border-emerald-200" />
          <span class="text-[11px] text-gray-500 font-mono">已启用 {{ selected.length }} / {{ total }}</span>
        </div>
        <div class="mt-2 grid grid-cols-2 gap-2 lg:grid-cols-3">
          <!-- 原生 title 会被 ActionCard 的 title prop 吃掉（那个 prop 是卡片主标题），
               所以 tooltip 只能挂在外面这层容器上 -->
          <div :title="'只留下检测到能出结果的源（先点「检测当前启用的」或「检测全部」）'">
            <ActionCard
              title="仅留可用"
              hint="没测过的源会被一起丢掉"
              :icon="ListChecks"
              :disabled="busy || !probed.length"
              @click="selectOnlyUsable"
            />
          </div>
          <ActionCard
            title="全部启用"
            hint="注册的 {{ total }} 个源全打开"
            :icon="CheckCheck"
            :disabled="busy"
            @click="selectAll"
          />
          <ActionCard
            title="全部停用"
            hint="回到只留 mg 一个源"
            :icon="CircleOff"
            :disabled="busy"
            @click="selectNone"
          />
          <ActionCard
            :title="probing ? `检测中 ${probeDone}/${probeTotal}` : '检测已启用'"
            hint="只测当前启用的这几个"
            :icon="Gauge"
            :disabled="probing || !selected.length"
            @click="probeSelected"
          />
          <div title="把 56 个源都试一遍 —— 会跑很久（每个源单源预算十几秒），建议只在你真想筛一遍时用">
            <ActionCard
              title="检测全部"
              hint="56 个源逐个真搜一次，很慢"
              :icon="Gauge"
              icon-class="text-amber-500"
              :disabled="probing"
              @click="probeAll"
            />
          </div>
          <!-- 说明卡：这里没有可点的动作，所以不用 ActionCard（它会渲染成一个按钮，
               点了没反应反而是个坑），只借同一套卡片排版跟动作卡并排 -->
          <div class="rounded-xl border border-dashed border-[var(--ys-border)] px-3 py-2.5">
            <b class="block text-[12.5px] font-bold text-gray-600">试运行</b>
            <span class="mt-0.5 block text-[11px] leading-snug text-gray-500">未启用的源可先试；不写配置、不进搜索</span>
          </div>
        </div>
        <!--
          2026-10-18 用户：「全局卡片化，那些没有包含在卡片里的文字，适配一下，用卡片包含。」
          这句提醒原来是一段裸文字贴在动作卡下面，现在给它一块**淡琥珀底**的圆角条 ——
          它是一条注意事项，不再和卡片网格抢视觉重量，也不会看着像没人管的散字。
        -->
        <p class="mt-2 rounded-lg bg-amber-50/70 px-2.5 py-1.5 text-[11px] text-amber-700">
          ⚠️ 启用一个<b>用不了</b>的源，每次搜索都要等它超时 —— 先检测再启用；检测里的「返回 N 条结果」只证明那一刻能出结果，不代表曲库大小。
        </p>
      </div>

      <!-- ── 试运行状态条 ──
           单独一条、放在列表上方：用户点完「试运行」最想知道的三件事都在这行里
           —— 拉起来没、还剩多久、它**不会**生效（不写配置、不影响搜索）。 -->
      <div v-if="preview" class="rounded-xl border border-amber-200 bg-amber-50 px-4 py-2.5 flex items-start justify-between gap-3">
        <p class="text-[11px] leading-relaxed text-amber-700">{{ previewText }}</p>
        <button
          :disabled="previewBusy"
          @click="stopPreview"
          class="shrink-0 rounded-lg border border-amber-200 bg-white px-2 py-1 text-[11px] text-amber-700 hover:border-amber-300 disabled:opacity-50">
          结束试运行
        </button>
      </div>

      <!-- ── 源列表 ──
           2026-10-30 用户两条口径：
             a. 「musicdl 列表增加适配屏幕的高度，超出部分由该列表滚动」——
                外层容器用 calc(100vh - 头部开销) 封顶，列表自己滚，
                不再把整页撑到 56 行那么长；
             b. 「列表修改为一行多个的卡片，并根据屏幕适配每行数量」——
                grid-cols-2 → sm:3 → lg:4 → xl:5，一行多卡。 -->
      <div class="rounded-xl border border-[var(--ys-border)] bg-white overflow-hidden">
        <div class="overflow-y-auto" :style="{ maxHeight: listMaxHeight }">
          <div class="grid grid-cols-2 gap-2 p-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
            <div
              v-for="s in visibleSources"
              :key="s.id"
              :class="['rounded-xl border p-2.5 flex flex-col gap-2 transition',
                       isOn(s.id)
                         ? 'border-emerald-500/40 bg-[var(--ys-accent-soft)]'
                         : 'border-[var(--ys-border)] bg-white hover:border-[var(--ys-border-strong)]']">
              <!-- 卡片头：开关 + 名称 -->
              <div class="flex items-center gap-2">
                <button
                  role="switch"
                  :aria-checked="isOn(s.id) ? 'true' : 'false'"
                  :disabled="busy"
                  @click="toggle(s.id)"
                  :class="['relative w-9 h-5 rounded-full transition-colors shrink-0 disabled:opacity-50',
                           isOn(s.id) ? 'bg-emerald-600' : 'bg-[var(--ys-line-control)]']">
                  <span :class="['absolute top-0.5 left-0.5 w-4 h-4 rounded-full bg-white shadow transition-transform',
                                 isOn(s.id) ? 'translate-x-4' : '']" />
                </button>
                <span class="text-[12.5px] text-gray-800 truncate min-w-0 flex-1" :title="s.label">{{ s.label }}</span>
              </div>
              <!-- 身份行：短码 / 客户端 / 重叠标记 -->
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-[10px] font-mono text-gray-500">{{ s.id }}</span>
                <span
                  v-if="s.native"
                  class="text-[10px] px-1.5 py-0.5 rounded-full bg-amber-50 text-amber-600 border border-amber-200 shrink-0"
                  title="这个源与曲率原生平台重叠：启用它会把该平台的搜索与解析都换成 musicdl（一个平台只能有一个 id 空间）">
                  会换掉原生
                </span>
              </div>
              <div class="text-[10px] font-mono text-gray-300 truncate" :title="s.client">{{ s.client }}</div>
              <!-- 检测结果 / 试运行 -->
              <div class="mt-auto flex items-center gap-1.5 min-w-0">
                <span
                  v-if="probeOf(s.id)"
                  :class="['text-[10px] font-mono shrink-0 px-1.5 py-0.5 rounded',
                           probeOf(s.id).ok ? 'bg-emerald-50 text-emerald-600' : 'bg-rose-50 text-rose-500']"
                  :title="probeTitle(probeOf(s.id))">
                  {{ probeOf(s.id).ok ? `${probeOf(s.id).ms}ms · ${probeOf(s.id).items} 条` : `失败 ${probeOf(s.id).ms}ms` }}
                </span>
                <span v-else-if="probing" class="text-[10px] text-gray-300 shrink-0 font-mono">待测</span>
                <span v-if="preview && preview.source === s.id" class="shrink-0 flex items-center gap-1.5">
                  <span class="text-[10px] font-mono px-1.5 py-0.5 rounded bg-amber-50 text-amber-600 border border-amber-200">
                    试运行 {{ previewLeft }}
                  </span>
                </span>
                <button
                  v-if="!(preview && preview.source === s.id) && !isOn(s.id)"
                  :disabled="previewBusy"
                  @click="startPreview(s.id)"
                  class="ml-auto shrink-0 rounded-lg border border-[var(--ys-border)] px-2 py-0.5 text-[11px] text-gray-500 hover:border-amber-300 hover:text-amber-600 disabled:opacity-50"
                  title="临时拉起这个源看看能不能用：不写进配置、不进搜索结果，5 分钟不保存自动回收">
                  试运行
                </button>
              </div>
            </div>
          </div>
          <div v-if="!visibleSources.length" class="px-4 py-6 text-center text-xs text-gray-500">没有匹配的源</div>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { Gauge, ListChecks, CheckCheck, CircleOff } from 'lucide-vue-next'
import { ConfigAPI, MusicDLAPI } from '../api/client'
import { describeError } from '../services/userMsg'
import { logInfo, logWarn } from '../services/appLog'
import {
  formatSecondsLeft, previewData, previewDeadline, previewNeedsPolling,
  previewStatusText, secondsUntil, shouldProbePreview,
} from '../services/musicdlPreview'
import InlineNotice from './InlineNotice.vue'
import ActionCard from './ActionCard.vue'

const emit = defineEmits(['changed'])

const enabled = ref(false)
const selected = ref([])          // 启用中的源短码
const allSources = ref([])        // 全部源（来自 sidecar）
const total = ref(0)
const status = ref(null)
const busy = ref(false)
const probing = ref(false)
const probeDone = ref(0)
const probeTotal = ref(0)
const probed = ref([])            // 检测结果
const filter = ref('')

// 列表高度：适配屏幕（用户 2026-10-30 口径「列表增加适配屏幕的高度，超出部分
// 由该列表滚动」）。视口高的 60% 封顶、至少 240px —— 56 个源全展开会把整页
// 撑出好几屏，卡片化之后一行 5 列也还有 12 行，仍然需要内部滚动。
const listMaxHeight = 'max(240px, min(60dvh, 44rem))'

const pageError = ref('')

// ── 试运行（预览一个未启用的源）─────────────────────────────────────────
//
// 为什么要有它：musicdl 有 56 个源，而「注册了」不代表「能用」；此前要判断一个源
// 行不行只能先**真的启用**它（=写进配置、进搜索与解析池），不合适再关掉 ——
// 而启用一个坏源是有代价的（每次搜索都要为它等满单源预算）。
//
// 这里拿到的 `preview` 是**服务端**的状态快照（谁在试、还剩多久、进程起来没）。
// 倒计时用 `previewDeadline` 换成截止时刻后本地每秒重绘 —— 不每秒打接口，
// 也不会因为多轮询了一次而重复计时。
const preview = ref(null)
const previewDeadlineTs = ref(0)
const nowMs = ref(Date.now())
const previewBusy = ref(false)
// probedPreview 记「这个源的试运行已经探过一次了」：轮询每 5 秒回来一次，
// 没有它就会反复探同一个源（每个源真搜一次十几秒）。
let probedPreview = ''
let ticker = null
let poller = null

const badge = computed(() => {
  if (!enabled.value) return { text: '已关闭', cls: 'border-[var(--ys-border)] text-gray-500' }
  const st = status.value?.sidecar?.state || ''
  if (st === 'ready') return { text: '运行中', cls: 'border-emerald-200 bg-emerald-50 text-emerald-600' }
  if (st === 'preparing') return { text: '准备中', cls: 'border-amber-200 bg-amber-50 text-amber-600' }
  if (st === 'starting') return { text: '启动中', cls: 'border-amber-200 bg-amber-50 text-amber-600' }
  if (st === 'failed') return { text: '启动失败', cls: 'border-rose-200 bg-rose-50 text-rose-600' }
  return { text: '待启动', cls: 'border-[var(--ys-border)] text-gray-500' }
})

/** 状态行：失败与准备都要说清 —— 「装依赖失败」和「平台被风控」长得一模一样 */
const statusNote = computed(() => {
  const sc = status.value?.sidecar || {}
  if (status.value?.available === false) return '这个构建里没有带 sidecar 源码（安装包不完整）。'
  if (sc.state === 'failed') return `启动失败：${sc.error || '原因见日志'}`
  if (sc.state === 'preparing') return sc.note || '正在准备 Python 环境…'
  if (sc.state === 'starting') return sc.note || '正在启动外挂进程…'
  if (sc.state === 'ready') return '已就绪。启用哪些源由下面的开关决定，改完立即生效（不用重启）。'
  return ''
})

const restarting = ref(false)

// 倒计时只从「本地截止时刻」算（口径与文案统一在 services/musicdlPreview.js 里，
// 不在这里再写一遍格式化 —— 两处写同一件事必然会分叉）。
const previewLeft = computed(() =>
  formatSecondsLeft(secondsUntil(previewDeadlineTs.value, nowMs.value)))

const previewText = computed(() =>
  previewStatusText(preview.value, labelOf(preview.value?.source), nowMs.value))

function labelOf(id) {
  const hit = allSources.value.find((s) => s.id === id)
  return hit ? hit.label : id
}

/**
 * 只有「进程已经没了」才给重试按钮。
 *
 * preparing / starting 时它正在干活（首次要建 venv 装依赖，一两分钟），
 * 这时候点重试只会把刚起来的进程再掐一遍 —— 越点越起不来。
 */
const canRestart = computed(() => {
  const st = status.value?.sidecar?.state
  return st === 'failed' || st === 'off' || st === 'stopped'
})

/**
 * 重试启动 = 让后端拿当前配置再 Apply 一次（配置没变就不会重建，只把挂掉的进程拉起来）。
 *
 * 没有这个入口时，sidecar 因瞬时原因挂掉（被 OOM 杀掉、装依赖时断网、端口被占）
 * 用户就只能看着「启动失败」—— 要么去动一个音源开关，要么重启整个应用。
 */
async function restartSidecar() {
  restarting.value = true
  pageError.value = ''
  try {
    await MusicDLAPI.restart()
    await load()
  } catch (e) {
    pageError.value = describeError(e)
  } finally {
    restarting.value = false
  }
}

const statusTone = computed(() => {
  const st = status.value?.sidecar?.state
  if (st === 'failed') return 'text-rose-600'
  if (st === 'ready') return 'text-emerald-600'
  return 'text-gray-500'
})

const visibleSources = computed(() => {
  const q = filter.value.trim().toLowerCase()
  if (!q) return allSources.value
  return allSources.value.filter(
    (s) => s.id.includes(q) || (s.label || '').toLowerCase().includes(q) || (s.client || '').toLowerCase().includes(q),
  )
})

function isOn(id) { return selected.value.includes(id) }
function probeOf(id) { return probed.value.find((r) => r.id === id) || null }

/**
 * 检测结果那个数字的 tooltip。
 *
 * 2026-10-24 用户问：「musicdl 检测全部后，检测记录的 2 首 3 首什么意思」——
 * `items` 是**用探针关键词真搜一次**拿到的结果条数（后端 probe 的口径），
 * 它只证明「此刻这个源能出结果」，跟这个源的曲库有多大没有关系：
 * 探针只问一个词，多一首都算多，少一首也可能只是那个词没命中。
 * 所以界面上写「返回 N 条结果」，并在这里把口径说全，别让人误读成曲库容量。
 */
function probeTitle(r) {
  if (!r) return ''
  if (r.ok) return '数字 = 用探针关键词真搜一次拿到的结果条数，只证明这个源此刻能出结果，不代表它的曲库大小'
  return r.error ? (r.error.kind + ': ' + r.error.message) : '这次没搜到结果'
}

/**
 * 这个源清单读不到时，还要不要弹红条。
 *
 * 2026-10-18 用户报「musicdl 音源报错了」——截图里那条淡红条写的是
 * 「sidecar 没响应：… dial tcp 127.0.0.1:8901: connect: connection refused」。
 * 它出现的时机是**首次开启**：配置已写、总开关已亮，但 sidecar 正在建 venv + 装依赖
 * （1-2 分钟），端口自然连不上。这不是故障，是**进度**，界面已经在用琥珀色的
 * 「准备中 / 正在安装 Python 依赖」说同一件事了 —— 再叠一条红条只会让人以为坏了。
 *
 * 反之，只有进程**本该起来却没起来**（failed / 已就绪却读不到）才是真错误。
 */
function shouldShowSourcesError(state) {
  if (state === 'preparing' || state === 'starting') return false
  if (state === 'off' || state === 'stopped' || state === '') return false
  return true // ready（进程在却没响应）或 failed（本次尝试已失败）都该说
}

async function load() {
  // 每一轮都从「没有错误」开始：否则上一轮的红条会在恢复之后一直挂着
  // （sidecar 起来之后源清单能读了，但没人去清它）。
  pageError.value = ''
  try {
    const cfg = await ConfigAPI.get()
    const c = cfg?.config || cfg?.data || cfg || {}
    enabled.value = !!c.musicdl_enabled
    selected.value = Array.isArray(c.musicdl_sources) && c.musicdl_sources.length ? c.musicdl_sources : ['mg']

    const st = await MusicDLAPI.status()
    status.value = st?.data || null

    if (enabled.value) {
      const src = await MusicDLAPI.sources()
      if (src?.code && src.code !== 200) {
        // 见 shouldShowSourcesError：首次开启的那一两分钟不算错，让琥珀色的
        // statusNote 去说「准备中」，别在这里再压一条红条。
        const state = status.value?.sidecar?.state || ''
        if (shouldShowSourcesError(state)) {
          pageError.value = src.msg || '读不到源清单'
        }
      } else {
        const d = src?.data || src || {}
        allSources.value = d.sources || []
        total.value = d.registered || allSources.value.length
        // 以服务端为准（配置文件里的短码可能是旧的/写错的）
        if (Array.isArray(d.enabled) && d.enabled.length) selected.value = d.enabled
      }
    }
  } catch (e) {
    pageError.value = describeError(e)
  }
  // 正在起进程时自己盯着，起来之后把源清单填上 —— 否则用户开着这一页等，
  // 得手动刷新才看得到「运行中」和 56 个源（首启要 1-2 分钟，没人会盯着刷）。
  syncReadinessPolling()
  // 试运行的状态与这一页的其它状态**分开取**：它由服务端持有（到点由服务端回收），
  // 刷新页面要能接着看到 —— 拿不到也不影响上面那些。
  await refreshPreview()
}

// 只在这两种「还在干活」的状态下轮询；ready / failed / off 都停手。
const UNREADY_STATES = ['preparing', 'starting']
let readinessPoller = null
let readinessTicks = 0

function syncReadinessPolling() {
  const st = status.value?.sidecar?.state || ''
  const want = enabled.value && UNREADY_STATES.includes(st)
  if (want && !readinessPoller) {
    readinessTicks = 0
    readinessPoller = setInterval(async () => {
      // 上限 ~5 分钟：装依赖再慢也该出结果了，别让一个卡死的进程把这一页
      // 永远变成每秒一次的后台请求。
      readinessTicks += 1
      if (readinessTicks > 100) { stopReadinessPolling(); return }
      await load()
    }, 3000)
  } else if (!want) {
    stopReadinessPolling()
  }
}

function stopReadinessPolling() {
  if (readinessPoller) { clearInterval(readinessPoller); readinessPoller = null }
}

/** 只提交动到的键（局部 patch），别的设置不受影响 */
async function save(patch) {
  busy.value = true
  pageError.value = ''
  try {
    await ConfigAPI.save(patch)
    await load()
    emit('changed')
  } catch (e) {
    pageError.value = describeError(e)
    await load() // 回滚显示：以服务端为准
  } finally {
    busy.value = false
  }
}

function toggleMaster() {
  const next = !enabled.value
  enabled.value = next
  save({ musicdl_enabled: next })
}

function toggle(id) {
  const set = new Set(selected.value)
  if (set.has(id)) set.delete(id)
  else set.add(id)
  selected.value = allSources.value.map((s) => s.id).filter((x) => set.has(x))
  save({ musicdl_sources: selected.value })
}

function selectAll() {
  selected.value = allSources.value.map((s) => s.id)
  save({ musicdl_sources: selected.value })
}

function selectNone() {
  // 后端语义：空名单 = 回默认。这里给一个「只留 mg」的明确结果，避免歧义。
  selected.value = ['mg']
  save({ musicdl_sources: selected.value })
}

/** 只留下「检测过且出过结果」的源（没测过的会被丢掉 —— 这一点在按钮 title 里写明了） */
function selectOnlyUsable() {
  const ok = probed.value.filter((r) => r.ok).map((r) => r.id)
  if (!ok.length) return
  selected.value = allSources.value.map((s) => s.id).filter((x) => ok.includes(x))
  save({ musicdl_sources: selected.value })
}

async function runProbe(ids) {
  probing.value = true
  probeDone.value = 0
  probeTotal.value = ids.length
  probed.value = []
  try {
    // 一次只发一批（后端每个源要真搜一次，几十个源一起发会把 sidecar 压满）
    const BATCH = 8
    for (let i = 0; i < ids.length; i += BATCH) {
      const batch = ids.slice(i, i + BATCH)
      const res = await MusicDLAPI.probe(batch)
      const d = res?.data || res || {}
      probed.value = probed.value.concat(d.results || [])
      probeDone.value = Math.min(i + BATCH, ids.length)
    }
    const usable = probed.value.filter((r) => r.ok).length
    logInfo(`musicdl 检测完成：${usable}/${ids.length} 个源能出结果`)
    if (usable === 0) logWarn('musicdl 检测：这批源一个都没出结果')
  } catch (e) {
    pageError.value = describeError(e)
  } finally {
    probing.value = false
  }
}

function probeSelected() { runProbe([...selected.value]) }
function probeAll() { runProbe(allSources.value.map((s) => s.id)) }

/* -------------------------------------------------------------- 试运行 */
//
// 一次「试运行」在用户眼里就是两件事：①这个源被临时拉起来了（能看状态）；
// ②它到底能不能出结果（点它的全部目的）。所以进程就绪之后顺手探一次这一个源。

function stopTimers() {
  if (ticker) { clearInterval(ticker); ticker = null }
  if (poller) { clearInterval(poller); poller = null }
}

function ensureTimers() {
  // 1 秒一次只是**重绘**本地倒计时；真正的状态每 5 秒问一次服务端。
  if (!ticker) ticker = setInterval(() => { nowMs.value = Date.now() }, 1000)
  // 「还要不要继续问」由服务端说了算（previewNeedsPolling）：本地倒计时数到 0
  // 不代表结束了 —— 回收发生在服务端，那一刻恰恰最该再问一次。
  if (!poller && previewNeedsPolling(preview.value)) poller = setInterval(refreshPreview, 5000)
}

/** 把服务端（或本地的「已结束」）状态应用进来 */
function applyPreview(resp) {
  const d = previewData(resp)
  preview.value = d && d.active === true ? d : null
  previewDeadlineTs.value = previewDeadline(preview.value)
  nowMs.value = Date.now()

  if (!preview.value) {
    stopTimers()
    probedPreview = ''
    return
  }
  ensureTimers()
  // 进程**就绪之后**才探：没起来时探出来的会是「源不能用」，而那不是源的错
  // （首次要建 venv，一两分钟）。每个源的这一次试运行只探一次。
  if (shouldProbePreview(preview.value) && probedPreview !== preview.value.source) {
    probedPreview = preview.value.source
    probePreviewSource(preview.value.source)
  }
}

async function refreshPreview() {
  try {
    applyPreview(await MusicDLAPI.previewStatus())
  } catch (e) {
    // 读状态失败不影响这一页 —— 而且**回收不靠这里**：到点由服务端的定时器
    // 停进程，前端只是把它显示出来。所以这里不弹错误、也不改试运行状态。
    logWarn(`读 musicdl 试运行状态失败：${e.message}`)
  }
}

/** 试运行之后探**这一个**源。不清空已有检测结果（那可能是刚跑完的「检测全部」）。 */
async function probePreviewSource(id) {
  try {
    const res = await MusicDLAPI.probe([id])
    const d = res?.data || res || {}
    const fresh = d.results || []
    probed.value = probed.value.filter((r) => !fresh.some((f) => f.id === r.id)).concat(fresh)
    const hit = fresh.find((r) => r.id === id)
    if (hit) logInfo(`试运行 ${id} 检测：${hit.ok ? `${hit.ms}ms · ${hit.items} 首` : '没出结果'}`)
  } catch (e) {
    // 检测失败不影响试运行本身（那个进程还在窗口里，用户可以自己再点「检测」）
    logWarn(`试运行 ${id} 的检测失败：${e.message}`)
  }
}

/**
 * 试运行一个**未启用**的源：临时拉起、能看状态、能手动停，TTL 到点由服务端回收。
 *
 * 这里**只**发一个请求，不碰配置 —— 所以它不会改变搜索结果，也不会留在设置里。
 */
async function startPreview(id) {
  previewBusy.value = true
  pageError.value = ''
  try {
    const resp = await MusicDLAPI.previewStart(id)
    if (resp?.code && resp.code !== 200) throw new Error(resp.msg || '试运行失败')
    const d = previewData(resp)
    if (d && d.active !== true) {
      // 已正式启用的源会得到一句说明（不用试运行）——如实告诉用户，不当失败
      logInfo(d.note || `${id} 已在启用列表里，无需试运行`)
      return
    }
    applyPreview(resp)
  } catch (e) {
    pageError.value = describeError(e)
  } finally {
    previewBusy.value = false
  }
}

async function stopPreview() {
  previewBusy.value = true
  try {
    const resp = await MusicDLAPI.previewStop()
    applyPreview(resp)
    const d = previewData(resp)
    if (d && d.stopped) logInfo(`已结束 ${d.stopped} 的试运行`)
  } catch (e) {
    pageError.value = describeError(e)
  } finally {
    previewBusy.value = false
  }
}

onMounted(load)
// 离开这一页就把定时器收掉：试运行本身由服务端照管（到点照样回收），
// 前端没必要在别的页面里继续每秒重绘一个没人看的倒计时，
// 也没必要继续每 3 秒问一次 sidecar 起没起来。
onUnmounted(() => { stopTimers(); stopReadinessPolling() })
</script>
