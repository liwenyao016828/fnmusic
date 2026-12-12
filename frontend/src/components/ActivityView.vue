<template>
  <PageShell>
    <div class="mb-3 flex flex-wrap items-center justify-end gap-3 text-xs text-[var(--ys-text-muted)]">
      <span v-if="refreshedAt" :title="fmtLocalDateTime(refreshedAt)">更新于 {{ fmtRelativeTime(refreshedAt, now) }}</span>
      <button type="button" class="ys-press flex min-h-9 items-center gap-1.5 rounded-lg border border-[var(--ys-border)] bg-white px-3 disabled:opacity-50"
        :disabled="loading" @click="refresh">
        <RefreshCw class="h-3.5 w-3.5" :class="loading ? 'animate-spin' : ''" aria-hidden="true" /> 刷新
      </button>
    </div>
    <p v-if="unavailable.length" role="status" class="mb-3 rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-800">
      暂时读不到{{ unavailable.join('；') }}。曾读取成功的记录仍会显示。
    </p>

    <!-- ══ 数据概览（2026-12-11 用户：页面里用图表展示数据）══
         不引图表库：柱状图就是 div 的高度百分比。数据全部来自下面已经拉到的同一批接口，
         不额外发请求 —— 「控制台」页的价值是「一眼看出最近几天怎么样」，不是再堆一屏文字。 -->
    <div class="mb-3 grid gap-3 sm:grid-cols-2 min-[1900px]:grid-cols-4">
      <SectionCard :icon="Gauge" title="每日测速" :sub="probeSub" compact>
        <MiniBars v-if="probeBars.length" :items="probeBars" :height="88" />
        <p v-if="probeBars.length" class="mt-1.5 flex justify-between text-[10px] text-[var(--ys-text-muted)]">
          <span>{{ probeBars[0].label }}</span><span>{{ probeBars[probeBars.length - 1].label }}</span>
        </p>
        <p v-else class="py-6 text-center text-xs text-[var(--ys-text-muted)]">还没有测速记录</p>
      </SectionCard>

      <SectionCard :icon="Trophy" title="音源成绩" sub="累计成功率" compact>
        <div v-if="probeTop.length" class="space-y-1.5">
          <div v-for="s in probeTop" :key="s.id">
            <div class="flex items-baseline justify-between gap-2 text-[11px]">
              <span class="min-w-0 truncate" :title="s.name || s.id">{{ s.name || s.id }}</span>
              <span class="shrink-0 font-mono" :class="s.total_rate >= 60 ? 'text-emerald-600' : 'text-rose-500'">{{ s.total_ok }}/{{ s.total_samples }}</span>
            </div>
            <div class="mt-0.5 h-1.5 overflow-hidden rounded-full bg-[var(--ys-surface-sunken)]">
              <div class="h-full rounded-full" :class="s.total_rate >= 60 ? 'bg-emerald-500' : 'bg-rose-400'" :style="{ width: `${(s.total_ok / s.total_samples) * 100}%` }" />
            </div>
          </div>
          <p class="pt-0.5 text-[10px] text-[var(--ys-text-muted)]">合计 {{ probeTotals.ok || 0 }}/{{ probeTotals.samples || 0 }} 次成功（{{ probeTotals.rate || 0 }}%）</p>
        </div>
        <p v-else class="py-6 text-center text-xs text-[var(--ys-text-muted)]">还没有样本</p>
      </SectionCard>

      <SectionCard :icon="Send" title="飞牛同步" :sub="`最近 ${pushMix.total} 次`" compact>
        <template v-if="pushMix.total">
          <div class="flex h-3 overflow-hidden rounded-full bg-[var(--ys-surface-sunken)]">
            <div v-for="seg in pushSegments" :key="seg.key" :style="{ width: `${seg.pct}%` }" :class="seg.color" :title="`${seg.label} ${seg.value} 次`" />
          </div>
          <ul class="mt-2 grid grid-cols-3 gap-1 text-center">
            <li v-for="seg in pushSegments" :key="seg.key">
              <span class="block text-sm font-semibold leading-tight">{{ seg.value }}</span>
              <span class="text-[10px] text-[var(--ys-text-muted)]">{{ seg.label }}</span>
            </li>
          </ul>
        </template>
        <p v-else class="py-6 text-center text-xs text-[var(--ys-text-muted)]">还没有同步记录</p>
      </SectionCard>

      <SectionCard :icon="Download" title="下载" sub="近 30 天" compact>
        <MiniBars v-if="downloadTotal" :items="downloadItems" :height="88" />
        <p v-if="downloadTotal" class="mt-1.5 flex justify-between text-[10px] text-[var(--ys-text-muted)]">
          <span>{{ downloadItems[0].label }}</span><span>共 {{ downloadTotal }} 条</span>
        </p>
        <p v-else class="py-6 text-center text-xs text-[var(--ys-text-muted)]">近 30 天没有下载记录</p>
      </SectionCard>
    </div>

    <div class="grid items-start gap-3 lg:grid-cols-[minmax(0,2fr)_minmax(260px,1fr)]">
      <SectionCard :icon="History" title="近期活动" compact class="order-2 min-w-0 lg:order-1">
        <div class="mb-2 flex flex-wrap gap-1" aria-label="筛选活动">
          <button v-for="filter in filters" :key="filter.id" type="button" :aria-pressed="kind === filter.id"
            class="rounded-lg px-2.5 py-2 text-xs" :class="kind === filter.id ? 'bg-[var(--ys-accent-soft)] font-semibold text-[var(--ys-accent)]' : 'text-[var(--ys-text-muted)] hover:bg-[var(--ys-surface-sunken)]'"
            @click="kind = filter.id">{{ filter.label }}</button>
        </div>
        <p v-if="!visibleEvents.length" class="py-4 text-sm text-[var(--ys-text-muted)]">
          {{ loading ? '正在读取活动…' : unavailable.length ? '已读取的来源中暂无这类活动。' : '暂无这类活动。' }}
        </p>
        <ol v-else class="divide-y divide-[var(--ys-border)]">
          <li v-for="event in visibleEvents" :key="event.id" class="py-2.5">
            <button type="button" class="flex w-full min-w-0 items-start gap-2.5 text-left hover:text-[var(--ys-accent)]" @click="open(event)">
              <component :is="icons[event.kind]" class="mt-0.5 h-4 w-4 shrink-0" :class="event.attention ? 'text-amber-700' : 'text-[var(--ys-accent)]'" aria-hidden="true" />
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-baseline justify-between gap-x-2 gap-y-0.5">
                  <span class="text-sm font-medium [overflow-wrap:anywhere]">{{ event.label }} · {{ event.title }}<span v-if="event.count > 1" class="ml-1 text-xs font-normal text-[var(--ys-text-muted)]">共 {{ event.count }} 次</span></span>
                  <time class="shrink-0 text-xs text-[var(--ys-text-muted)]" :datetime="new Date(event.at).toISOString()" :title="fmtLocalDateTime(event.at)">{{ fmtRelativeTime(event.at, now) }}</time>
                </div>
                <p v-if="event.detail" class="mt-0.5 line-clamp-2 text-xs leading-relaxed text-[var(--ys-text-muted)] [overflow-wrap:anywhere]" :title="event.detail">{{ event.detail }}</p>
              </div>
            </button>
          </li>
        </ol>
      </SectionCard>

      <div class="order-1 grid min-w-0 gap-3 lg:order-2">
        <SectionCard :icon="CircleAlert" title="需要关注" compact>
          <p v-if="!attentionEvents.length" class="text-sm text-[var(--ys-text-muted)]">{{ loading ? '正在读取…' : unavailable.length ? '已读取的来源中暂无异常。' : '近期没有发现异常。' }}</p>
          <ul v-else class="divide-y divide-[var(--ys-border)]">
            <li v-for="event in attentionEvents" :key="event.id">
              <button type="button" class="block w-full py-2 text-left text-sm hover:text-[var(--ys-accent)]" @click="open(event)">
                <span class="block truncate" :title="event.title">{{ event.label }} · {{ event.title }}<span v-if="event.count > 1" class="ml-1 text-[var(--ys-text-muted)]">共 {{ event.count }} 次</span></span>
                <span class="text-xs text-[var(--ys-text-muted)]" :title="fmtLocalDateTime(event.at)">{{ fmtRelativeTime(event.at, now) }}</span>
              </button>
            </li>
          </ul>
        </SectionCard>
        <SectionCard :icon="FolderOpen" title="记录与日志" compact>
          <div class="grid grid-cols-2 gap-1 text-sm">
            <button v-for="link in links" :key="link.label" type="button"
              class="flex min-h-9 items-center justify-between gap-1 rounded-lg bg-[var(--ys-surface-sunken)] px-2 text-left text-[var(--ys-text-muted)] hover:text-[var(--ys-accent)]"
              @click="open(link)">{{ link.label }}<ChevronRight class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /></button>
          </div>
        </SectionCard>
      </div>
    </div>
  </PageShell>
</template>

<script setup>
import { computed, onUnmounted, ref, watch } from 'vue'
import { ChevronRight, CircleAlert, Download, FolderOpen, Gauge, History, RefreshCw, Send, Trophy, Waves } from 'lucide-vue-next'
import { AutoDownloadAPI, BackendDownloadAPI, LogsAPI, PushAPI, QualityAPI, SourcesAPI } from '../api/client'
import { fmtLocalDateTime, fmtRelativeTime, tsOf } from '../services/logTime.js'
import { currentView, navigateTo } from '../services/navBus.js'
import { logRowKey, qualityRowKey, requestHighlight } from '../services/rowHighlight.js'
import { summarizePushRun } from '../services/pushRunSummary.js'
import PageShell from './PageShell.vue'
import MiniBars from './MiniBars.vue'
import SectionCard from './SectionCard.vue'

// 「记录与日志」里的入口：只跳到整块（不指具体某一条），所以每项带一个 hlGroup，
// 目标页对应区块上有 data-hl-group="<hlGroup>"，跳过去会闪一下那一块。
const links = [
  { label: '下载队列', view: 'download', segment: 'queue', hlGroup: 'dl' },
  { label: '自动下载', view: 'download', segment: 'autodl', hlGroup: 'auto' },
  { label: '音质替换', view: 'tidy', segment: 'quality', hlGroup: 'qual' },
  { label: '飞牛同步', view: 'push', hlGroup: 'push' },
  { label: '音源测速', view: 'sources', hlGroup: 'probe' },
  { label: '运行日志', view: 'system', segment: 'logs', hlGroup: 'log' },
]
const [queueLink, autoLink, qualityLink, pushLink, probeLink, logLink] = links
const filters = [
  { id: 'all', label: '全部' }, { id: 'download', label: '下载' }, { id: 'push', label: '飞牛同步' },
  { id: 'quality', label: '音质' }, { id: 'probe', label: '测速' }, { id: 'log', label: '日志' },
]
const icons = { download: Download, push: Send, quality: Waves, probe: Gauge, log: CircleAlert }

/**
 * 拼一条活动。
 *
 * `target` 是「这条活动对应的那条记录」：{ kind, key }，key 与目标页 data-hl 上的
 * key 同源（见 services/rowHighlight.js）。跳过去以后靠它把那一行找出来闪一下。
 */
function event(link, kind, id, time, label, title, detail, attention = false, target = null) {
  return { ...link, kind, id: `${kind}:${link.label}:${id}`, at: tsOf(time), label, title, detail, attention, target }
}

const sources = [
  [queueLink, () => BackendDownloadAPI.queue(), (data) => {
    const items = data.items || []
    const out = items
      .filter((row) => row.status === 'success' || row.status === 'failed')
      .map((row) => event(queueLink, 'download', row.id, row.updated_at,
        row.status === 'success' ? '下载完成' : '下载失败', row.name || '未知曲目',
        [row.singer, row.status === 'failed' ? row.error : row.actual_quality].filter(Boolean).join(' · '), row.status === 'failed',
        { kind: 'dl', key: row.id }))
    // 「替换」是队列里推不出来的第二层信息：同一首歌又被更晚的一次成功下载顶掉。
    // 后端没有 replaced 状态，所以在同曲目里按时间取最新一条当替换者。
    const latest = new Map()
    for (const row of items) {
      if (row.status !== 'success') continue
      const key = `${row.name || ''}|${row.singer || ''}`
      const at = tsOf(row.updated_at)
      if (!at) continue
      const prev = latest.get(key)
      if (!prev || at > prev.at) latest.set(key, { at, id: row.id })
    }
    for (const row of items) {
      if (row.status !== 'success') continue
      const at = tsOf(row.updated_at)
      const winner = latest.get(`${row.name || ''}|${row.singer || ''}`)
      if (!at || !winner || winner.id === row.id || winner.at <= at) continue
      out.push(event(queueLink, 'download', `${row.id}:replaced`, winner.at,
        '被新版替换', row.name || '未知曲目',
        [row.singer, '同一首歌有更晚的下载，盘上保留更新的那份'].filter(Boolean).join(' · '), false,
        { kind: 'dl', key: row.id }))
    }
    return out
  }],
  [autoLink, () => AutoDownloadAPI.records(60), (data) => {
    if (data.available === false) throw new Error('自动下载记录不可用')
    return (data.list || []).filter((row) => row.trigger !== 'upgrade').map((row) => event(autoLink, 'download', row.id, row.at,
      row.ok ? '自动下载完成' : '自动下载失败', row.title || '未知曲目',
      [row.artist, row.ok ? row.quality : row.error].filter(Boolean).join(' · '), !row.ok,
      { kind: 'auto', key: row.id }))
  }],
  // 音质记录只取**前 8 条**：QualityView 的「最近替换」就只摆 8 行（见那里的 qRecords），
  // 多出来的活动点过去找不到对应行，只能退化成整块闪烁 —— 那就白点了。
  [qualityLink, () => QualityAPI.scan('status'), (data) => (data.records || []).slice(0, 8)
    .map((row, i) => event(qualityLink, 'quality', `${row.at}:${i}`, row.at,
      row.ok ? '音质已替换' : '音质替换失败', row.title || row.path?.split('/').pop() || '未知曲目',
      [row.by === 'upgrade' ? '后台自动补强' : '', row.ok ? [row.from, row.to].filter(Boolean).join(' → ') : row.note].filter(Boolean).join(' · '), !row.ok,
      { kind: 'qual', key: qualityRowKey(row) }))],
  // 只要 20 条：PushManager 的同步记录列表读的就是 runs('', 20)，拉 40 条会有一半点过去看不见。
  [pushLink, () => PushAPI.runs('', 20), (data) => (data.runs || []).map((row) => {
    const run = summarizePushRun(row)
    const started = tsOf(row.started_at)
    const duration = Number(row.duration_ms) || 0
    const finished = started ? started + (duration < 1000000 ? duration : duration) : 0
    return event(pushLink, 'push', row.id, finished || started, `飞牛同步 · ${run.status}`, run.name,
      [run.trigger, run.summary].filter(Boolean).join(' · '), run.attention,
      { kind: 'push', key: row.id })
  }).concat((() => {
    const mix = { ok: 0, warning: 0, failed: 0, total: 0 }
    for (const row of data.runs || []) {
      const tone = summarizePushRun(row).tone
      // 注意不能写 if (!mix[tone]) continue —— 计数初值是 0，!0 为真会把第一句就跳过。
      if (tone !== 'ok' && tone !== 'warning' && tone !== 'failed') continue
      mix[tone] += 1
      mix.total += 1
    }
    meta.value.pushMix = mix
    return []
  })())],
  [probeLink, () => SourcesAPI.probeStats(1, 5), (data) => {
    // 图表口径与活动流同源：逐日总量 → 柱状，逐源累计 → 排行条。
    meta.value.probeDaily = (data.daily || []).slice(-14)
    meta.value.probeTotals = data.totals || {}
    meta.value.probeTop = (data.items || [])
      .filter((row) => (row.total_samples || 0) > 0)
      .sort((a, b) => (b.total_samples || 0) - (a.total_samples || 0) || (b.total_rate || 0) - (a.total_rate || 0))
      .slice(0, 4)
    const status = data.auto?.status
    if (!status?.last_run_at_ms) return []
    return [event(probeLink, 'probe', 'latest', status.last_run_at_ms, '自动测速', '最近一轮',
      `共 ${(status.last_ok || 0) + (status.last_fail || 0)} 个音源，成功 ${status.last_ok || 0} / 失败 ${status.last_fail || 0}`, false,
      { kind: 'probe', key: 'latest' })]
  }],
  [logLink, () => LogsAPI.list(100), (data) => {
    const seen = new Set()
    return (data.entries || []).slice().sort((a, b) => tsOf(b.time) - tsOf(a.time)).flatMap((row, i) => {
      const key = `${row.source}:${row.message}`
      if (!['warn', 'warning', 'error'].includes(row.level?.toLowerCase()) || !row.message || seen.has(key)) return []
      seen.add(key)
      return [event(logLink, 'log', i, row.time, row.level.toLowerCase() === 'error' ? '运行错误' : '运行警告', row.source || '运行日志', row.message, false,
        { kind: 'log', key: logRowKey(row) })]
    })
  }],
]

const now = ref(Date.now())
const kind = ref('all')
const loading = ref(false)
const refreshedAt = ref(0)
const unavailable = ref([])
const records = ref({})
// 图表口径（与活动流同一批响应，不再多发请求）
const meta = ref({
  probeDaily: [], probeTop: [], probeTotals: {},
  pushMix: { ok: 0, warning: 0, failed: 0, total: 0 },
})
const events = computed(() => Object.values(records.value).flat().filter((row) => row.at).sort((a, b) => b.at - a.at))
// 同一件事反复发生（典型：同一个同步任务每天失败一次、同一行日志刷屏）只留一行，
// 记下次数与最近时间 —— 否则「最近做了什么」会被同一条旧错误淹没。
const groupedEvents = computed(() => {
  const seen = new Map()
  for (const row of events.value) {
    const key = `${row.kind}|${row.title}|${row.detail || ''}`
    const hit = seen.get(key)
    if (hit) hit.count += 1
    else seen.set(key, { ...row, count: 1 })
  }
  return [...seen.values()]
})
// ── 图表 ──
// 注意：模板里用的必须是这些 computed，不能直接写 meta.xxx ——
// meta 是 ref，模板顶层取不到它的字段（Vue 会报 "not defined on instance"，整页渲染失败）。
const probeTop = computed(() => meta.value.probeTop)
const probeTotals = computed(() => meta.value.probeTotals || {})
const pushMix = computed(() => meta.value.pushMix || { ok: 0, warning: 0, failed: 0, total: 0 })
const probeSub = computed(() => {
  const days = meta.value.probeDaily
  return days.length ? `柱高表示测速次数 · ${days.length} 个有记录日期` : '最近测速记录'
})
const probeBars = computed(() => meta.value.probeDaily.map((day) => ({
  key: day.date,
  label: day.date.slice(5),
  value: day.samples,
  color: day.rate >= 60 ? 'bg-emerald-500' : day.rate >= 40 ? 'bg-amber-400' : 'bg-rose-400',
  title: `${day.date}：成功 ${day.ok} / 共 ${day.samples}（${day.rate}%）`,
})))
const pushSegments = computed(() => {
  const mix = pushMix.value
  const total = mix.total || 0
  const pct = (n) => (total ? Math.round((n / total) * 100) : 0)
  return [
    { key: 'ok', label: '成功', value: mix.ok || 0, pct: pct(mix.ok || 0), color: 'bg-emerald-500' },
    { key: 'warning', label: '警告', value: mix.warning || 0, pct: pct(mix.warning || 0), color: 'bg-amber-400' },
    { key: 'failed', label: '失败', value: mix.failed || 0, pct: pct(mix.failed || 0), color: 'bg-rose-400' },
  ]
})
// 近 30 天每天的下载条数：按本地日期归桶，成功绿、含失败红。
const downloadItems = computed(() => {
  const buckets = new Map()
  const day = (ms) => {
    const d = new Date(ms)
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  }
  for (const row of events.value) {
    if (row.kind !== 'download' || row.title === '被新版替换') continue
    const key = day(row.at)
    const cur = buckets.get(key) || { key, label: key.slice(5), ok: 0, bad: 0 }
    if (row.attention) cur.bad += 1
    else cur.ok += 1
    buckets.set(key, cur)
  }
  const out = []
  for (let i = 29; i >= 0; i -= 1) {
    const key = day(Date.now() - i * 86400000)
    const cur = buckets.get(key) || { key, label: key.slice(5), ok: 0, bad: 0 }
    out.push({
      ...cur,
      value: cur.ok + cur.bad,
      color: cur.bad ? 'bg-rose-400' : cur.ok ? 'bg-emerald-500' : 'bg-[var(--ys-surface-sunken)]',
      title: `${cur.label}：成功 ${cur.ok} 条${cur.bad ? `，失败 ${cur.bad} 条` : ''}`,
    })
  }
  // 一条都没有的日子不画空柱子
  return out.some((row) => row.value) ? out : []
})
// 30 天内的真实条数（downloadItems 只在有数据的日期产生柱子，不能拿它当总数）。
const downloadTotal = computed(() => downloadItems.value.reduce((sum, row) => sum + row.value, 0))
const visibleEvents = computed(() => groupedEvents.value.filter((row) => kind.value === 'all' || kind.value === row.kind).slice(0, 20))
const attentionEvents = computed(() => groupedEvents.value.filter((row) => row.attention).slice(0, 5))

/**
 * 跳到活动对应的页面。
 *
 * 2026-12-11 用户：「点击的每个活动,在跳转后,增加一个动效表明是哪条日志或者记录等」——
 * 除了切页面，还要把「是哪一条」带过去：行级活动用 target（kind + key），
 * 「记录与日志」里的入口按钮用 hlGroup（只到整块）。具体的高亮由
 * services/rowHighlight.js 在目标页 DOM 就绪后完成（滚到那一行 + 闪一下）。
 */
function open(ev) {
  const { view, segment } = ev
  const target = ev.target || (ev.hlGroup ? { kind: ev.hlGroup, key: 'group', section: true } : null)
  if (target) {
    requestHighlight({
      view,
      segment,
      kind: target.kind,
      key: target.key,
      section: !!target.section,
      label: [ev.label, ev.title].filter(Boolean).join(' · '),
    })
  }
  navigateTo(view, segment)
}

async function refresh() {
  if (loading.value) return
  loading.value = true
  const results = await Promise.allSettled(sources.map(async ([link, load, map]) => {
    const response = await load()
    // 后端统一响应成功码是 200（不是 0）；只有显式其它码才算这一源失败，
    // 例如音质记录在「取音通道没起来」时回 502 + available:false。
    if (response && response.code != null && ![0, 200].includes(response.code)) {
      throw new Error(response.msg || '读取失败')
    }
    const data = response?.data || response
    if (!data) throw new Error('没有返回数据')
    return map(data)
  }))
  const missing = []
  const next = { ...records.value }
  for (const [index, result] of results.entries()) {
    const { label } = sources[index][0]
    if (result.status === 'fulfilled') next[label] = result.value
    else missing.push(`${label}：${(result.reason && result.reason.message) || '读取失败'}`)
  }
  records.value = next
  unavailable.value = missing
  now.value = Date.now()
  if (missing.length < sources.length) refreshedAt.value = now.value
  loading.value = false
}

let timer
watch(currentView, (view) => {
  clearInterval(timer)
  if (view !== 'activity') return
  refresh()
  timer = setInterval(() => { now.value = Date.now() }, 30000)
}, { immediate: true })
onUnmounted(() => clearInterval(timer))
</script>
