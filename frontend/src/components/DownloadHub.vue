<template>
  <!--
    下载中心（2026-10-19 渐进式披露重构）

    改之前：顶部一枚「队列 · 歌单 · 自动记录」说明胶囊（分段控件就在正上方，属于重复），
    四张指标大卡占掉首屏 1/5，自动记录卡头上三个带文字的按钮（刷新 / 清除选中 / 一键清除），
    再加一张空态卡 + 一张表格。用户口径是「一窝蜂挤在一起」。

    改之后：
      · 说明胶囊删掉（分段控件自己会说），
      · 四张指标大卡压成一行 StatLine（数字是背景信息，不该占版面）。

    第二轮（2026-10-30，用户口径「刷新和清除完全可以放到下载记录那行」「队列和歌单导入
    顶部的四个彩色点和文字可以去除，下面有相同并且更好的」）：
      · 顶部那行指标整段删掉 —— 队列卡片里本来就有「全部/下载中/已暂停/已完成/失败」
        一排带数字的筛选标签，同一份数字在这里再说一遍只是重复；歌单那边下面也有自己的计数。
      · 刷新 / 清空从页首动作区挪到「自动下载记录」卡片头上（就是它所作用的那个列表的标题行）：
        动作应该长在它作用的对象旁边，页首那排离得太远。
  -->
  <PageShell>
    <!-- 队列 / 歌单：两个子视图组件本身没动（v2.1.26 起就是同一队列的两个入口） -->
    <DownloadQueueView v-if="sub === 'queue'" embedded :active-source="activeSource" />
    <PlaylistDownload v-else-if="sub === 'playlist'" embedded />

    <template v-else>
      <!-- ══ 自动下载记录 ══ -->
      <SectionCard
        :icon="History"
        title="自动下载记录"
        title-title="飞牛页面里收藏 / 加歌单 / 点下载触发的那批。成功与失败都记。"
        compact
      >
        <!-- 动作就长在它作用的列表标题行上：刷新（高频、单动作）+ 清空全部（不可撤销，
             点前问一句）。「清除选中」仍走勾选后浮出的底部操作条（SelectionBar）。 -->
        <template #actions>
          <button
            type="button"
            @click="loadAutoDownload"
            :disabled="autoDownloadLoading"
            class="ys-press grid h-10 w-10 place-items-center sm:h-7 sm:w-7 rounded-[var(--ys-radius-control)] border border-[var(--ys-border)] text-[var(--ys-text-muted)] transition-colors hover:border-[var(--ys-border-strong)] hover:text-[var(--ys-text)] disabled:pointer-events-none disabled:opacity-30"
            title="刷新记录"
            aria-label="刷新记录"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="autoDownloadLoading ? 'animate-spin' : ''" :stroke-width="1.9" />
          </button>
          <!--
            两步确认（2026-11-26）：第一次点只武装（图标换成 √、底色转实心红、
            title 改口），5 秒内再点一次才真清。原来这里走 `window.confirm()`，
            在飞牛面板 / 手机 WebView 的 iframe 里会被静默吞掉 —— 用户点了一直没反应。
          -->
          <button
            type="button"
            @click="clearAutoDownload([])"
            :disabled="!autoDownloadRecords.length"
            class="ys-press grid h-10 w-10 place-items-center sm:h-7 sm:w-7 rounded-[var(--ys-radius-control)] border transition-colors disabled:pointer-events-none disabled:opacity-30"
            :class="clearArm === 'all'
              ? 'border-rose-600 bg-rose-600 text-white'
              : 'border-[var(--ys-border)] text-[var(--ys-text-muted)] hover:border-rose-200 hover:bg-[#fff1f0] hover:text-[var(--ys-danger)]'"
            :aria-label="clearArm === 'all' ? '确认清空全部记录' : '清空全部记录'"
            :title="clearArm === 'all'
              ? `再点一次就清空全部 ${autoDownloadRecords.length} 条（5 秒内有效）`
              : '清空全部记录'"
          >
            <Check v-if="clearArm === 'all'" class="h-3.5 w-3.5" :stroke-width="2.6" />
            <Eraser v-else class="h-3.5 w-3.5" :stroke-width="1.9" />
          </button>
        </template>
        <!-- 「没有记录」与「功能没起来」必须分开说：界面上长得一样会让人以为功能坏了 -->
        <p v-if="autoDownloadAvailable === false" class="rounded-[8px] bg-amber-50/70 px-3 py-2 text-[11px] text-amber-700">
          记录功能本次没起来（数据目录不可写）—— 下面是空的，但不代表你没下过歌。
        </p>
        <p v-else-if="!autoDownloadRecords.length" class="rounded-[8px] border border-dashed border-[var(--ys-border)] px-3 py-5 text-center text-[11px] text-[var(--ys-text-aux)]">
          还没有自动下载记录 —— 在飞牛音乐里收藏一首在线歌曲试试
        </p>

        <div v-if="autoDownloadRecords.length" class="auto-download-records mt-1" data-hl-group="auto">
          <div class="auto-download-records__mobile">
            <label class="flex min-h-11 w-fit cursor-pointer items-center gap-2 px-2 text-xs text-[var(--ys-text-muted)]">
              <input type="checkbox" class="h-4 w-4" :checked="allAutoSelected"
                :indeterminate="autoDownloadSelected.size > 0 && !allAutoSelected" @change="toggleAllAuto" />
              全选记录
            </label>
            <ul class="divide-y divide-[var(--ys-border)] border-t border-[var(--ys-border)]" aria-label="自动下载记录">
              <li v-for="r in autoDownloadRecords" :key="r.id" class="flex items-start gap-1 py-2"
                :data-hl="hlAttr('auto', r.id)"
                :class="autoDownloadSelected.has(r.id) ? 'bg-[var(--ys-accent-soft)]' : ''">
                <label class="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center">
                  <input type="checkbox" class="h-4 w-4" :checked="autoDownloadSelected.has(r.id)"
                    :aria-label="`选择记录：${r.title || '无标题'}`" @change="toggleAutoSelect(r.id)" />
                </label>
                <div class="min-w-0 flex-1 py-1.5 pr-2">
                  <div class="flex items-start justify-between gap-2">
                    <div class="min-w-0 [overflow-wrap:anywhere]">
                      <div class="text-[13px] font-medium leading-snug text-[var(--ys-text)]">{{ r.title || '（无标题）' }}</div>
                      <div v-if="r.artist" class="mt-0.5 text-xs text-[var(--ys-text-muted)]">{{ r.artist }}</div>
                    </div>
                    <span class="shrink-0 rounded-[8px] px-1.5 py-0.5 text-[11px]"
                      :class="r.ok ? 'bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]' : 'bg-rose-50 text-rose-600'">
                      {{ r.ok ? '已下载' : '失败' }}
                    </span>
                  </div>
                  <div class="mt-2 flex flex-wrap items-baseline gap-x-2 gap-y-1 text-xs text-[var(--ys-text-muted)] [overflow-wrap:anywhere]">
                    <!-- 请求 #3：这一列先讲「多久以前」，精确时刻退到 title / 长表。 -->
                    <span v-if="r.at" class="font-mono tabular-nums" :title="fmtAutoTimeExact(r.at)">{{ fmtAutoTime(r.at) }}</span>
                    <span :title="autoTriggerHint(r.trigger)">{{ autoTriggerLabel(r.trigger) }}</span>
                    <span v-if="r.source || r.quality">{{ r.source ? platformName(r.source) : '' }}<template v-if="r.source && r.quality"> · </template>{{ r.quality }}</span>
                  </div>
                  <p v-if="!r.ok && r.error" class="mt-1.5 text-xs leading-relaxed text-rose-600 [overflow-wrap:anywhere]">{{ r.error }}</p>
                  <p v-if="r.path" class="mt-1.5 font-mono text-[11px] leading-relaxed text-[var(--ys-text-muted)] [overflow-wrap:anywhere]">{{ r.path }}</p>
                </div>
              </li>
            </ul>
          </div>
          <div class="auto-download-records__desktop -mx-4 overflow-x-auto sm:-mx-5">
            <table class="w-full min-w-[560px] text-[11.5px]">
              <thead class="text-[var(--ys-text-aux)]">
                <tr>
                  <th class="w-9 px-2 py-1.5 text-left font-medium">
                    <input type="checkbox" class="align-middle" aria-label="全选记录" :checked="allAutoSelected"
                      :indeterminate="autoDownloadSelected.size > 0 && !allAutoSelected" @change="toggleAllAuto" />
                  </th>
                  <th class="px-2 py-1.5 text-left font-medium">时间</th>
                  <th class="px-2 py-1.5 text-left font-medium">歌曲</th>
                  <th class="px-2 py-1.5 text-left font-medium">实际取音</th>
                  <th class="px-2 py-1.5 text-left font-medium">触发</th>
                  <th class="px-2 py-1.5 text-left font-medium">结果</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="r in autoDownloadRecords" :key="r.id"
                  :data-hl="hlAttr('auto', r.id)"
                  class="border-t border-[var(--ys-border)] align-top transition-colors hover:bg-black/[0.015]"
                >
                  <td class="px-2 py-2">
                    <input type="checkbox" class="align-middle" :aria-label="`选择记录：${r.title || '无标题'}`"
                      :checked="autoDownloadSelected.has(r.id)" @change="toggleAutoSelect(r.id)" />
                  </td>
                  <td class="whitespace-nowrap px-2 py-2 font-mono text-[10.5px] text-[var(--ys-text-aux)] tabular-nums" :title="fmtAutoTimeExact(r.at)">{{ fmtAutoTime(r.at) }}</td>
                  <td class="px-2 py-2">
                    <div class="max-w-[240px] truncate font-medium text-[var(--ys-text)]" :title="r.title">{{ r.title || '（无标题）' }}</div>
                    <div class="max-w-[240px] truncate text-[10.5px] text-[var(--ys-text-aux)]">{{ r.artist }}</div>
                  </td>
                  <td class="px-2 py-2 text-[var(--ys-text-muted)]">
                    <template v-if="r.source">{{ platformName(r.source) }}</template>
                    <template v-else>—</template>
                    <span v-if="r.quality" class="ml-1 font-mono text-[10.5px] text-[var(--ys-text-aux)]">{{ r.quality }}</span>
                  </td>
                  <td class="px-2 py-2 text-[var(--ys-text-muted)]">
                    <!--
                      触发来源（2026-10-23 用户问：「音质补强」是什么意思）。
                      加 title 是因为这一列只有四个字，没法在表里讲清它和「收藏」的区别：
                      「音质补强」不是用户点的动作，是后台轮子**替你把有损换成无损**
                      （见 pkg/intercept/upgrade_sweeper.go）。它失败不代表歌没下来。
                    -->
                    <span :title="autoTriggerHint(r.trigger)">{{ autoTriggerLabel(r.trigger) }}</span>
                  </td>
                  <td class="px-2 py-2">
                    <span v-if="r.ok" class="rounded-[8px] bg-[var(--ys-accent-soft)] px-1.5 py-0.5 text-[var(--ys-accent)]">已下载</span>
                    <span v-else class="rounded-[8px] bg-rose-50 px-1.5 py-0.5 text-rose-600" :title="r.error">失败</span>
                    <div v-if="!r.ok && r.error" class="mt-1 max-w-[300px] text-[10.5px] leading-snug text-rose-500">{{ r.error }}</div>
                    <div v-if="r.path" class="mt-0.5 max-w-[300px] truncate font-mono text-[10.5px] text-[var(--ys-text-aux)]" :title="r.path">{{ r.path }}</div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </SectionCard>

      <!-- 勾选后才浮出的操作条（Apple 相册 / Files 的同一套模式）。
           2026-11-26：动作文案跟着两步确认走 —— 第一次点变成「确定清除 N 条？」，
           第二次才真清（SelectionBar 的按钮不再有 window.confirm 兜底）。 -->
      <SelectionBar
        :count="autoDownloadSelected.size"
        :actions="[{ key: 'clear', label: clearArm === 'sel' ? `确定清除 ${autoDownloadSelected.size} 条？` : '清除选中', icon: clearArm === 'sel' ? Check : Trash2, danger: true }]"
        @action="clearAutoDownload(selectedAutoIds)"
        @clear="autoDownloadSelected = new Set()"
      />
    </template>
  </PageShell>
</template>

<script setup>
/**
 * 下载中心（DownloadHub）—— 新框架 v2.4.x 从「曲库管家」拆出来的独立视图。
 *
 * 三个分段（队列 / 歌单 / 自动记录）由壳上的 SegmentedControl 切换，
 * 当前分段读 navBus 的 segmentOf('download') —— 深链 navigateTo('download','autodl')
 * 或手机底部标签进来都能落在正确的段上。
 *
 * 「下载行为」四个开关（收藏自动下载 / 边听边下 / 歌词 / 封面内嵌）
 * 已移到「系统 → 设置」的下载行为区 —— 它们是**全局配置**而不是这一页的操作，
 * 放在下载页会让人以为只对当前队列生效。
 */
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import PageShell from './PageShell.vue'
import SectionCard from './SectionCard.vue'
import SelectionBar from './SelectionBar.vue'
import { History, RefreshCw, Trash2, Eraser, Check } from 'lucide-vue-next'
import DownloadQueueView from './DownloadQueueView.vue'
import PlaylistDownload from './PlaylistDownload.vue'
import { segmentOf } from '../services/navBus'
import { hlAttr } from '../services/rowHighlight.js'
import { AutoDownloadAPI } from '../api/client'
import { platformName } from '../services/libraryFields'
import { fail as failText } from '../services/userMsg'
import { ok as notifyOk, fail as notifyFail } from '../services/feedback'
import { fmtRelativeTime } from '../services/logTime.js'

const props = defineProps({
  /** 当前音源元信息（队列视图解析直链用），由壳传入 */
  activeSource: Object,
  /**
   * 本实例负责渲染哪一段（2026-10-29 第六次改版）。
   *
   * 页内滑轨是「每段一个格子、每格一份内容」，而本组件**读的是 navBus 的全局分段**——
   * 不钉住的话，队列 / 歌单 / 自动记录三格会同时渲染当前那一段，另外两格空白。
   * 传了就以 props 为准，没传退回 navBus（单实例老用法）。
   */
  segment: { type: String, default: '' },
})

const sub = computed(() => props.segment || segmentOf('download'))

// ── 自动下载记录（见 api/client.js 的 AutoDownloadAPI）──
//
// 这些下载发生在飞牛官方页面上（收藏 / 加歌单 / 点「下载到曲率」），
// 本前端看不见它们 —— 只有拦截层知道。所以记录由后端记、这里只读与清
// （见 pkg/online/autolog.go）。
const autoDownloadRecords = ref([])
const autoDownloadAvailable = ref(true)
const autoDownloadLoading = ref(false)
/** 多选用的 id 集合。用 Set 而不是数组：勾选/取消是 O(1)，且天然去重。 */
const autoDownloadSelected = ref(new Set())

/**
 * 清空全部：卡片头上那枚橡皮（`clearAutoDownload([])`）。
 * 「清除选中」不在这里 —— 勾选了就浮出底部操作条（SelectionBar），
 * 没勾选时按了也没有意义。
 */

const selectedAutoIds = computed(() => Array.from(autoDownloadSelected.value))
const allAutoSelected = computed(() =>
  autoDownloadRecords.value.length > 0 &&
  autoDownloadRecords.value.every((r) => autoDownloadSelected.value.has(r.id)))

/** 触发来源翻人话。与 pkg/online 的 Trigger* 常量一一对应。 */
function autoTriggerLabel(t) {
  // `upgrade` = 后台音质补强轮（`pkg/intercept/upgrade_sweeper.go`）。它必须和「收藏失败」
  // 分开显示：同一行里「收藏 · 失败」是「你要的歌没下下来」，
  // 「音质补强 · 失败」只是「这首的无损版还没搞到，mp3 好好地在盘上」。
  return { fav: '收藏', playlist: '加入飞牛歌单', page: '页面点下载', upgrade: '音质补强' }[t] || t || '自动'
}

/**
 * 触发来源的一句话解释（鼠标悬停时显示）。
 *
 * 「音质补强」最容易被误读成「用户点了什么」，所以要把三件事说清：谁发起的、
 * 干什么、失败意味着什么。失败那半句尤其重要 —— 补强失败时歌**是好好的**，
 * 只是还差一份无损，与「收藏 · 失败」（歌压根没下下来）完全是两回事。
 */
function autoTriggerHint(t) {
  switch (t) {
    case 'upgrade':
      return '音质补强：后台每隔一段时间替你试一次，把盘上的有损（mp3）换成无损（flac）。'
        + '失败只代表这次渠道仍只给有损，歌本身在盘上好着；连续几次不成会停手，剩下的去「替换音质」页手动换。'
    case 'fav':
      return '收藏：你收藏了一首歌，后台自动把它下到本地。失败=歌没下下来。'
    case 'playlist':
      return '加入飞牛歌单：在线曲目被加入飞牛歌单时，由设置中的收藏/加歌单自动下载触发，不是订阅同步记录。'
    case 'page':
      return '页面点下载：你在发现音乐 / 歌单页面直接点了下载。'
    default:
      return '自动下载记录：后台替你把歌下到本地曲库。'
  }
}

/**
 * 记录时间（请求 #3）：先说「多久以前」，超过一天才退回日期。
 *
 * 理由：这一屏最常被问的永远是「刚刚那几次下上了吗」，而不是「11 月 3 号 14:02:07 那条」。
 * 精确时刻没丢 —— 它在这个元素的 title 里（悬停可见），长表（桌面）同样带 title。
 * 相对时间走 logTime 的共享 helper，和队列页、活动页口径一致，免得同一件事在
 * 两个页面上一个写「5 分钟前」一个写「14:02」。
 */
function fmtAutoTime(sec) {
  if (!sec) return ''
  const at = sec * 1000
  const now = nowTick.value
  // 一天以内：相对时间（含「刚刚」）。更早的不再相对 ——「37 天前」比日期难读得多。
  if (now - at < 24 * 3600 * 1000) {
    return fmtRelativeTime(at, now) || fmtAutoTimeExact(sec)
  }
  return fmtAutoTimeExact(sec)
}

/** 精确时刻（title / 长表兜底）：今天的只给时分秒，更早的带上月日。 */
function fmtAutoTimeExact(sec) {
  if (!sec) return ''
  const d = new Date(sec * 1000)
  const p = (n) => String(n).padStart(2, '0')
  const hm = `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
  const today = new Date()
  const sameDay = d.getFullYear() === today.getFullYear() && d.getMonth() === today.getMonth() && d.getDate() === today.getDate()
  return sameDay ? hm : `${p(d.getMonth() + 1)}-${p(d.getDate())} ${hm}`
}

async function loadAutoDownload() {
  autoDownloadLoading.value = true
  try {
    const res = await AutoDownloadAPI.records(200)
    const d = res?.data || {}
    autoDownloadRecords.value = d.list || []
    autoDownloadAvailable.value = d.available !== false
    // 选中的 id 里已经不存在的要摘掉（刚清过、或被上限挤掉了），
    // 否则「清除选中（3）」会数到三条幽灵记录，点了也删不掉任何东西。
    const live = new Set(autoDownloadRecords.value.map((r) => r.id))
    autoDownloadSelected.value = new Set(selectedAutoIds.value.filter((id) => live.has(id)))
  } catch (e) {
    autoDownloadAvailable.value = false
    notifyFail(failText('读取自动下载记录', e))
  } finally {
    autoDownloadLoading.value = false
  }
}

function toggleAutoSelect(id) {
  const next = new Set(autoDownloadSelected.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  autoDownloadSelected.value = next
}

function toggleAllAuto() {
  autoDownloadSelected.value = allAutoSelected.value
    ? new Set()
    : new Set(autoDownloadRecords.value.map((r) => r.id))
}

/**
 * 清除记录。`ids` 为空 = 全清（那一键）。
 *
 * **两步确认**（2026-11-26，取代原来的 `window.confirm`）：删记录不可撤销，
 * 而两个入口挨着放，误点一下就没了 —— 确认是**界面**的责任（后端只是接口）。
 *
 * 为什么不能用 `window.confirm`：应用在飞牛面板 / 手机 WebView 里以 iframe 运行，
 * 宿主没给 allow-modals 时浏览器会把它静默吞掉、直接返回 false —— 用户点一下，
 * 界面毫无反应。v2.37.1 的「飞牛同步一键清除」就是同一个根因（那里也是改成就地两步）。
 *
 * 武装是按**入口**分的：清全部和清选中各自独立，5 秒内点第二次才执行。
 */
const clearArm = ref('')          // '' | 'all' | 'sel'
let clearArmTimer = 0
function armClear(scope) {
  clearArm.value = scope
  clearTimeout(clearArmTimer)
  clearArmTimer = setTimeout(() => { clearArm.value = '' }, 5000)
}

async function clearAutoDownload(ids) {
  const n = ids.length
  const scope = n ? 'sel' : 'all'
  if (clearArm.value !== scope) {
    armClear(scope)
    return
  }
  clearArm.value = ''
  clearTimeout(clearArmTimer)
  try {
    const res = await AutoDownloadAPI.clear(ids)
    const removed = res?.data?.removed ?? 0
    notifyOk(`已清除 ${removed} 条记录`)
    autoDownloadSelected.value = new Set()
    await loadAutoDownload()
  } catch (e) {
    notifyFail(failText('清除自动下载记录', e))
  }
}

/**
 * 相对时间的「现在」刻度（请求 #3）。
 *
 * 「5 分钟前」不是静态值 —— 页面开着不动，它必须自己往前走，否则十分钟后还写着
 * 5 分钟前。每 10 秒（页面可见时才走）推进一次 nowTick，格式化函数读它即自动重算。
 * 队列页有一份同样的（那边是独立组件），两处都只有 8 行，抽成共享 hook 反而要为
 * 一个 setInterval 多建一个文件。
 */
const nowTick = ref(Date.now())
let nowTimer = 0
function onVisibilityChange() {
  if (document.visibilityState !== 'hidden') nowTick.value = Date.now()
}

function stopClock() {
  clearInterval(nowTimer)
  nowTimer = 0
}
function startClock() {
  if (nowTimer) return
  nowTimer = setInterval(() => {
    if (document.visibilityState === 'hidden') return
    nowTick.value = Date.now()
  }, 10 * 1000)
}
onMounted(() => {
  startClock()
  document.addEventListener('visibilitychange', onVisibilityChange)
})

onUnmounted(() => {
  clearTimeout(clearArmTimer)
  stopClock()
  document.removeEventListener('visibilitychange', onVisibilityChange)
})

// 进「自动记录」段才拉（懒加载）；深链直接落在这一段时首屏就要拉一次
watch(sub, (s) => { if (s === 'autodl') loadAutoDownload() })
onMounted(() => { if (sub.value === 'autodl') loadAutoDownload() })
</script>

<style scoped>
.auto-download-records { container-type: inline-size; }
.auto-download-records__desktop { display: none; }

@container (min-width: 36rem) {
  .auto-download-records__mobile { display: none; }
  .auto-download-records__desktop { display: block; }
}
</style>
