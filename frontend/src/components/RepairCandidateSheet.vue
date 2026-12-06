<template>
  <SideSheet v-model="open" :title="sheetTitle" :subtitle="item ? item.title || item.name || baseName(item.path) : ''">
    <div class="space-y-3">
      <!-- 当前文件：让用户先看清「为什么要换」 -->
      <div class="rounded-[var(--ys-radius-control)] bg-[var(--ys-surface-sunken)] px-3 py-2">
        <div class="text-[11px] text-[var(--ys-text-muted)]">{{ isLive ? '当前 Live 文件' : '当前文件' }}</div>
        <div class="mt-1 flex flex-wrap items-baseline gap-x-3 gap-y-1 text-[12px] text-[var(--ys-text)]">
          <span class="ys-num">{{ currentMeta }}</span>
          <span v-if="issueText" class="text-[var(--ys-danger)]">{{ issueText }}</span>
        </div>
        <div v-if="item && (item.title || item.artist)" class="mt-1 truncate text-[11px] text-[var(--ys-text-muted)]">
          {{ [item.title, item.artist].filter(Boolean).join(' · ') }}
        </div>
        <div v-if="isLive && item?.path" class="mt-1 break-all font-mono text-[10px] text-[var(--ys-text-aux)]">{{ item.path }}</div>
      </div>

      <!-- 普通修复可编辑关键词；Live 展示的是服务端给的两类候选：网易云核验过的原唱版
           （排在最上面）和按同名同版匹配到的其他渠道录音（带「同名同版」标记）。 -->
      <div v-if="!isLive" class="flex items-center gap-2">
        <input
          v-model="keyword"
          type="search"
          class="h-8 min-w-0 flex-1 rounded-lg border border-[var(--ys-line-control)] px-2.5 text-xs"
          placeholder="歌名（只填歌名，搜索更准）"
          @keyup.enter="search()"
        >
        <button class="ys-btn ys-btn-primary ys-btn-sm" :disabled="searching || !keyword.trim()" @click="search()">
          <Loader2 v-if="searching" class="h-3.5 w-3.5 animate-spin" />
          {{ searching ? '搜索中' : '搜索' }}
        </button>
      </div>

      <InlineNotice v-if="errorText" :text="errorText" />
      <button v-if="isLive && errorText && !lastResult" type="button" class="ys-btn ys-btn-sm" :disabled="searching || replacing" @click="loadLiveCandidates">重新核验</button>
      <div v-if="isLive && searching" class="ys-empty flex items-center justify-center gap-2">
        <Loader2 class="h-3.5 w-3.5 animate-spin" />正在核验原版录音…
      </div>
      <div v-else-if="isLive && !rows.length && !errorText" class="ys-empty">
        {{ lastResult ? '替换已完成。可以关闭抽屉查看结果。' : '没有找到可替换的录音。上面这些候选里，带「同名同版」标记的是按歌名 / 歌手 / 时长匹配来的，没有原唱核验；也可以稍后重试或保留当前文件。' }}
        <button v-if="!lastResult" type="button" class="ys-btn ys-btn-sm mt-2" :disabled="searching || replacing" @click="loadLiveCandidates">重新核验</button>
      </div>

      <!-- 换完的结果：前后一眼可比 -->
      <div
        v-if="lastResult"
        class="rounded-[var(--ys-radius-control)] border border-[var(--ys-border)] px-3 py-2 text-[12px]"
      >
        <div class="font-medium text-[var(--ys-text)]">{{ isLive ? 'Live 替换完成' : '已替换' }}</div>
        <div v-if="isLive && lastResult.path" class="mt-1 break-all font-mono text-[10px] text-[var(--ys-text-muted)]">{{ lastResult.path }}</div>
        <div class="mt-1 text-[11px] text-[var(--ys-text-muted)]">{{ lastResult.note || (isLive ? '文件已替换' : '文件已覆盖') }}</div>
        <div class="mt-1.5 grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 text-[11px] ys-num">
          <span class="text-[var(--ys-text-muted)]">替换前</span>
          <span>{{ audioMeta(lastResult.before) }}</span>
          <span class="text-[var(--ys-text-muted)]">替换后</span>
          <span class="text-[var(--ys-accent)]">{{ audioMeta(lastResult.after) }}</span>
          <template v-if="isLive && lastResult.backup_path">
            <span class="text-[var(--ys-text-muted)]">回收站</span>
            <span class="break-all">{{ lastResult.backup_path }}</span>
          </template>
        </div>
      </div>

      <!-- 候选列表 -->
      <div v-if="searching && !rows.length && !isLive" class="ys-empty">正在搜各平台的版本…</div>
      <div v-else-if="!rows.length && !isLive" class="ys-empty">
        没搜到别的版本。可以改改关键词再搜一次 —— 也可以在文件名里补上歌手名试试。
      </div>
      <ul v-else class="divide-y divide-[var(--ys-border)]">
        <li v-for="c in rows" :key="c.key">
          <div class="flex items-center gap-1.5">
            <!-- 试听：只放音，不勾选替换。单独按钮，避免和整行的「选中这一版」抢点击 -->
            <button
              v-if="candidatePlayer"
              type="button"
              class="ys-btn ys-btn-ghost h-9 w-9 shrink-0 !p-0"
              :disabled="replacing || candidateResolving(c)"
              :title="candidatePlayLabel(c)"
              :aria-label="`${candidatePlayLabel(c)}《${c.name}》`"
              @click="playCandidate(c)"
            >
              <Loader2 v-if="candidateResolving(c)" class="h-4 w-4 animate-spin" />
              <Pause v-else-if="candidatePlaying(c)" class="h-4 w-4" />
              <Play v-else class="h-4 w-4" />
            </button>
            <button
              type="button"
              class="flex min-w-0 flex-1 items-center gap-2.5 py-2 text-left ys-press"
              :class="probeDead(c) ? 'opacity-50' : ''"
              :disabled="replacing || searching || (!isLive && probeDead(c))"
              :title="probeDead(c) ? `这个版本用不了：${c.probe.reason}` : ''"
              @click="pick(c)"
            >
              <img
                v-if="c.cover"
                :src="c.cover"
                alt=""
                class="h-9 w-9 shrink-0 rounded-[6px] object-cover"
                loading="lazy"
                referrerpolicy="no-referrer"
                @error="$event.target.style.display = 'none'"
              >
              <span v-else class="h-9 w-9 shrink-0 rounded-[6px] bg-[var(--ys-surface-sunken)]" />
              <span class="min-w-0 flex-1">
                <span class="flex min-w-0 items-center gap-1.5">
                  <span class="ys-cell min-w-0 text-[12px] font-medium text-[var(--ys-text)]">{{ c.name || '（无标题）' }}</span>
                  <!-- 原唱 / 翻唱：跟随主题色（--ys-accent-* 那一族，换主题自动跟着变） -->
                  <span
                    v-if="c.version"
                    class="shrink-0 rounded-full px-1.5 py-[1px] text-[10px] leading-[15px]"
                    :class="c.version === '原唱'
                      ? 'bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]'
                      : 'bg-[var(--ys-surface-sunken)] text-[var(--ys-text-muted)]'"
                  >{{ c.version }}</span>
                  <!-- 同名同版：这一行没有做原唱核验，是按歌名/歌手/时长匹配来的 -->
                  <span
                    v-if="c.verified === false"
                    class="shrink-0 rounded-full bg-[var(--ys-surface-sunken)] px-1.5 py-[1px] text-[10px] leading-[15px] text-[var(--ys-text-muted)]"
                    :title="c.note || '按同名同版匹配，没有原唱核验'"
                  >同名同版</span>
                </span>
                <span class="ys-cell block text-[11px] text-[var(--ys-text-muted)]">
                  {{ [c.singer, c.album].filter(Boolean).join(' · ') || '—' }}
                </span>
                <span v-if="c.version === '翻唱' && c.originalArtist" class="ys-cell block text-[11px] text-[var(--ys-text-muted)]" :title="`平台标注原唱：${c.originalArtist}`">
                  原唱：{{ c.originalArtist }}
                </span>
                <!-- 预检说这条用不了：把原因摆出来，别让用户点了才知道 -->
                <span v-if="probeDead(c)" class="mt-0.5 block text-[11px] text-[var(--ys-danger)]">
                  {{ c.probe.reason || '这个版本取不到直链' }}
                </span>
              </span>
              <span class="shrink-0 text-right text-[11px] leading-tight ys-num">
                <span class="block text-[var(--ys-text)]">{{ platformLabel(c.platform) }} · {{ qualityLabel(c.quality) }}</span>
                <span class="block text-[var(--ys-text-muted)]">
                  {{ formatDuration(c.durationSec) }}<template v-if="c.sizeBytes"> · {{ formatSize(c.sizeBytes) }}</template>
                </span>
              </span>
            </button>
          </div>
          <div
            v-if="armedKey === c.key"
            class="mb-2 rounded-[var(--ys-radius-control)] border border-[var(--ys-danger)] px-2.5 py-2 text-[11px]"
          >
            <span class="text-[var(--ys-text)]">{{ confirmHint(c) }}</span>
            <span class="mt-1.5 flex gap-2">
              <button class="ys-btn ys-btn-danger ys-btn-sm" :disabled="replacing" @click="confirmReplace(c)">
                <Loader2 v-if="replacing" class="h-3.5 w-3.5 animate-spin" />
                {{ replacing ? '正在替换' : '确认替换' }}
              </button>
              <button class="ys-btn ys-btn-ghost ys-btn-sm" :disabled="replacing" @click="armedKey = ''">取消</button>
            </span>
          </div>
        </li>
      </ul>

      <!-- 预检进度：只占一行，别做成阻塞式 loading -->
      <div v-if="!isLive && probing" class="flex items-center gap-1.5 text-[11px] text-[var(--ys-text-muted)]">
        <Loader2 class="h-3 w-3 animate-spin" />
        正在检测这些版本能不能取到直链…
      </div>
      <div v-else-if="!isLive && probeNote" class="text-[11px] text-[var(--ys-text-muted)]">{{ probeNote }}</div>
    </div>

    <template #footer>
      <p class="text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
        {{ isLive ? '只替换你确认的这一首。原文件会移到曲目原目录下的 .tidy_trash 子目录；需要恢复时可按下方回收站路径找回。替换结果以服务端返回为准。带「同名同版」标记的行没有原唱核验，是按歌名 / 歌手 / 时长匹配来的，排在最上面的是网易云核验过的原唱版。' : '换掉的是文件本身：扩展名、码率、时长都以新文件为准。原来的坏文件不另存 —— 要保险的话，先在「快照」段拍一张。' }}
      </p>
    </template>
  </SideSheet>
</template>

<script setup>
/**
 * 「歌曲修复(替换)」的候选版本抽屉。
 *
 * 为什么先搜索再让用户点：坏文件（扩展名与真实容器不符 / 时长过短 / 假无损）
 * 往往「同一首歌有好几个版本」，自动挑一个换掉风险太大 —— 用户明确要求
 * 「通过搜索歌名，返回各种版本让用户选择」，所以这里是**人来做决定**。
 *
 * 复用 `/api/search`（source=all）而不是新开搜索接口：它已经把原生四个平台
 * 和 musicdl 外挂源并起来了；`songmid` 才是平台内 id，传给后端才取得到流。
 */
import { computed, inject, ref, watch } from 'vue'
import { Loader2, Pause, Play } from 'lucide-vue-next'
import SideSheet from './SideSheet.vue'
import InlineNotice from './InlineNotice.vue'
import { LiveReplaceAPI, RepairAPI, SearchAPI } from '../api/client'
import { platformName } from '../services/libraryFields'
import { qualityLabel as baseQualityLabel } from '../engine/quality'
import { fail as failText } from '../services/userMsg'
import { logInfo } from '../services/appLog'
import { notifyTidyProgress } from '../services/tidyProgress'
import {
  baseName, formatDuration, formatSize, candidateRows, candidateKeyword,
} from '../services/repairList'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  /** `{path, name, title, artist, duration_sec, container, kbps, size, kind, detail}` */
  item: { type: Object, default: null },
  /** repair 保持原搜索/预检流程；live 只读取服务端核验过的原版候选。 */
  mode: { type: String, default: 'repair' },
})
const emit = defineEmits(['update:modelValue', 'replaced', 'busy-change'])
const isLive = computed(() => props.mode === 'live')

/**
 * 试听（2026-12-06 用户要求：搜出来的歌要能先听一下）。
 *
 * 播放器只有底部那一套（App.vue provide 下来的 playSong）。抽屉不自己造 <audio>：
 * 两个播放器会两首同时响，还会和全局的上一首 / 下一首、音量、进度脱节。
 * 取不到就如实报失败 —— 见 playSong 的 exactVersion 注释。
 */
const candidatePlayer = inject('repairCandidatePlayer', null)

function candidateId(c) {
  return `repair-candidate:${c['key']}`
}

function isCurrentCandidate(c) {
  return candidatePlayer?.currentSong.value?.id === candidateId(c)
}

function candidateResolving(c) {
  return isCurrentCandidate(c) && candidatePlayer.isResolving.value
}

function candidatePlaying(c) {
  return isCurrentCandidate(c) && candidatePlayer.isPlaying.value
}

function candidatePlayLabel(c) {
  if (candidateResolving(c)) return '正在取链'
  return candidatePlaying(c) ? '暂停试听' : '播放试听'
}

function playCandidate(c) {
  if (!candidatePlayer) return
  if (candidatePlaying(c)) {
    candidatePlayer.togglePlay()
    return
  }
  candidatePlayer.playSong({
    song: {
      id: candidateId(c),
      // 洛雪源的 platform 形如 `lx:wy`，取链只认裸平台；外挂源本来就带平台键，直接透传
      source: String(c.platform || '').replace(/^lx:/i, ''),
      songmid: c.platformId,
      name: c.name,
      singer: c.singer,
      album: c.album,
      cover: c.cover,
      quality: c.quality,
      qualitys: c.qualitys,
      duration: c.durationSec,
      album_mid: c.albumMid,
      hash: c.hash,
    },
  }, { exactVersion: true })
}

/** 只检前多少个候选：后端上限 40，排序已把最可能的放最前面，再多也没人看。 */
const PROBE_LIMIT = 40

const open = computed({
  get: () => props.modelValue,
  // A confirmed replacement cannot be cancelled once the server starts writing the file.
  set: (v) => {
    if (!v && replacing.value) return
    emit('update:modelValue', v)
  },
})

const keyword = ref('')
const searching = ref(false)
const replacing = ref(false)
const rows = ref([])
const errorText = ref('')
const armedKey = ref('')
const lastResult = ref(null)
const liveRevision = ref('')
const liveBefore = ref(null)
let requestGeneration = 0
watch(replacing, (busy) => emit('busy-change', busy))
/** 可用性预检：正在检测 / 一句结论（检测完给个汇总，别让人以为没发生） */
const probing = ref(false)
const probeNote = ref('')
/** 预检代数：用户改关键词重搜时，上一轮预检的迟到结果必须丢掉 */
let probeGen = 0

const sheetTitle = computed(() => {
  const it = props.item
  if (isLive.value) return '选择原版录音'
  if (!it) return '换一个版本'
  const kindText = { ext_mismatch: '格式不对', too_short: '时长过短', fake_lossless: '假无损' }[it.kind] || ''
  return kindText ? `换版本 · ${kindText}` : '换一个版本'
})

const currentMeta = computed(() => {
  if (isLive.value && liveBefore.value) return audioMeta(liveBefore.value)
  const it = props.item
  if (!it) return '—'
  return [
    it.container ? String(it.container).toUpperCase() : (it.ext ? String(it.ext).toUpperCase() : ''),
    it.duration_sec ? formatDuration(it.duration_sec) : '',
    it.size ? formatSize(it.size) : '',
    it.kbps ? `${it.kbps} kbps` : '',
  ].filter(Boolean).join(' · ') || '—'
})

const issueText = computed(() => {
  const it = props.item
  if (!it) return ''
  return it.detail || ''
})

function platformLabel(id) {
  const value = String(id || '')
  const musicdlNames = { mg: '咪咕', bq: '千千', bi: 'B站' }
  const lxPlatformNames = { wy: '网易云', tx: 'QQ 音乐', kg: '酷狗', kw: '酷我', ...musicdlNames }
  if (value.toLowerCase().startsWith('lx:')) {
    const source = value.slice(3).toLowerCase()
    return `洛雪 · ${lxPlatformNames[source] || platformName(source) || source.toUpperCase()}`
  }
  return musicdlNames[value.toLowerCase()] || platformName(value) || value.toUpperCase()
}

function qualityLabel(value) {
  return value ? baseQualityLabel(value) : '音质未知'
}

function audioMeta(info) {
  if (!info) return '—'
  return [
    info.container ? String(info.container).toUpperCase() : '',
    formatDuration(info.duration_sec),
    formatSize(info.size),
    (info.nominal_kbps || info.kbps) ? `${Math.round(info.nominal_kbps || info.kbps)} kbps` : '',
  ].filter(Boolean).join(' · ')
}

/**
 * 这条候选是不是「稳定用不了」。
 *
 * 只有 ok=false 且 transient=false 才算判死：transient 只是这次没拿到直链
 * （宿主没起 / 上游抽风），禁掉它会让用户白等一轮重试。
 */
function probeDead(c) {
  return !!(c.probe && !c.probe.ok && !c.probe.transient)
}

/**
 * 点「确认替换」时那句问话。
 *
 * Live 模式要区分候选的身份：网易云核验过的原唱版，和按同名同版匹配来的行 ——
 * 后者是覆盖写本地文件，用户必须知道这一下没有原唱核验兜着。
 */
function confirmHint(c) {
  if (!isLive.value) return '用这个版本覆盖原文件？原文件会被直接替换，不保留旧的那份。'
  if (c && c.verified === false) {
    return '这条是按歌名 / 歌手 / 时长匹配到的，没有原唱核验 —— 确认用它替换当前 Live 文件？原文件会移到回收站，可按下方路径找回。'
  }
  return '确认用这个原版录音替换当前 Live 文件？原文件会移到回收站，可按下方路径找回。'
}

/**
 * 对候选做可用性预检（用户要求「提前检测列表中的歌曲是否可用」）。
 *
 * 为什么不在 search() 里同步等：预检最坏要几秒（后端 8 并发、每条约 5 秒），
 * 把搜索结果卡在它后面等于搜完再转圈 —— 先出列表，再在后台把「用不了」的标红，
 * 用户想点的多半是排在前面那几条，等标注到达时他还没点到。
 *
 * 只检前 N 条（后端上限 40），因为排序已经把最可能的放在最前面了。
 */
async function probeRows(gen) {
  const items = rows.value
    .slice(0, PROBE_LIMIT)
    .map((c) => ({ platform: c.platform, platform_id: c.platformId }))
  if (!items.length) return
  probing.value = true
  probeNote.value = ''
  try {
    const res = await RepairAPI.probe(items)
    if (gen !== probeGen) return // 已经重搜过一轮，这批结果作废
    const payload = (res && (res.data || res)) || {}
    const list = Array.isArray(payload.items) ? payload.items : []
    const byKey = new Map()
    list.forEach((it) => byKey.set(`${it.platform}:${it.platform_id}`, it))
    rows.value = rows.value.map((c) => ({ ...c, probe: byKey.get(c.key) || c.probe || null }))
    const dead = list.filter((it) => !it.ok && !it.transient).length
    const soft = list.filter((it) => !it.ok && it.transient).length
    const ok = list.filter((it) => it.ok).length
    const parts = []
    if (ok) parts.push(`${ok} 个可用`)
    if (dead) parts.push(`${dead} 个用不了（已置灰）`)
    if (soft) parts.push(`${soft} 个暂时取不到`)
    probeNote.value = parts.length ? `已检测前 ${list.length} 个版本：${parts.join('，')}` : ''
    logInfo(`修复替换：可用性检测 ${list.length} 条 → ${parts.join('，') || '无结论'}`)
  } catch (e) {
    // 预检失败不该毁掉搜索：只在界面留一句，详情进日志
    if (gen === probeGen) probeNote.value = '可用性检测没跑成，仍可直接点选（取不到直链时会报原因）'
    logInfo(`修复替换：可用性检测失败 ${e && e.message ? e.message : ''}`)
  } finally {
    if (gen === probeGen) probing.value = false
  }
}

async function loadLiveCandidates() {
  const it = props.item
  if (!it?.path) return
  const generation = ++requestGeneration
  searching.value = true
  errorText.value = ''
  armedKey.value = ''
  rows.value = []
  liveRevision.value = ''
  liveBefore.value = null
  try {
    const res = await LiveReplaceAPI.candidates(it.path)
    if (generation !== requestGeneration || !props.modelValue) return
    if (res?.code !== 200) throw new Error(res?.message || '候选获取失败')
    const data = res.data || {}
    liveRevision.value = String(data.revision || '')
    liveBefore.value = data.before || null
    // 这里只展示服务端给的候选：核验过的原唱版 + 同名同版匹配到的其他渠道录音，
    // 不再走普通搜索或预检（Live 是覆盖写，不能拿搜索结果直接顶上去）。
    const list = candidateRows(Array.isArray(data.list) ? data.list : [], 0, { keyword: it.base_title })
    // 核验过的排最前：这是「敢不敢覆盖」的依据，不该被音质/匹配度挤到下面。
    // Array#sort 是稳定的，所以组内仍按 candidateRows 的排序。
    if (isLive.value) list.sort((a, b) => (b.verified ? 1 : 0) - (a.verified ? 1 : 0))
    rows.value = list
  } catch (e) {
    if (generation === requestGeneration) errorText.value = failText('获取原版录音', e, '没有找到可用的原版录音，可以稍后重试')
  } finally {
    if (generation === requestGeneration) searching.value = false
  }
}

async function search() {
  const kw = keyword.value.trim()
  if (!kw) return
  searching.value = true
  errorText.value = ''
  armedKey.value = ''
  probeNote.value = ''
  const gen = ++probeGen
  try {
    // 12s 预算：聚合全部平台实测能到 50s 以上（被最慢的平台拖住），远超 axios
    // 默认的 30s —— 不点名预算的话抽屉就是「搜 60 秒然后超时报错」。到点后端把
    // 已经回来的平台结果先交出来（budget_hit=true），洛雪自己的预算是 8s，赶得上。
    const data = await SearchAPI.search(kw, 'all', 1, 30, 'lx', 12000, true)
    // /api/search 的信封把 list 放在顶层，同时也镜像一份在 data 里 —— 两种都认
    const payload = (data && (data.data || data)) || {}
    const it = props.item || {}
    rows.value = candidateRows(payload.list, it.duration_sec || 0, { keyword: kw })
    const hit = payload.budget_hit ? '（已到等待上限，只含先返回的平台）' : ''
    logInfo(`修复替换：搜「${kw}」得到 ${rows.value.length} 个版本${hit}`)
    if (rows.value.length) probeRows(gen)
  } catch (e) {
    // fail() 自己会写日志（完整信息进日志、一句人话给界面），不要再单独 logError
    errorText.value = failText('修复替换：搜索版本', e, '搜索失败，换个关键词再试')
    rows.value = []
  } finally {
    searching.value = false
  }
}

function pick(c) {
  if (replacing.value) return
  // 两次点击确认：第一次只武装，避免手一滑就把歌换掉
  armedKey.value = armedKey.value === c.key ? '' : c.key
}

async function confirmReplace(c) {
  const it = props.item
  if (!it || !it.path || replacing.value) return
  if (isLive.value && !liveRevision.value) {
    errorText.value = '候选信息已失效，请重新获取原版录音'
    return
  }
  const generation = requestGeneration
  replacing.value = true
  errorText.value = ''
  try {
    const res = isLive.value
      ? await LiveReplaceAPI.replace({ path: it.path, revision: liveRevision.value, platform: c.platform, platform_id: c.platformId })
      : await RepairAPI.replace({
        path: it.path,
        platform: c.platform,
        platform_id: c.platformId,
        title: c.name,
        artist: c.singer,
        album: c.album,
        duration: Math.round(c.durationSec || 0),
        quality: c.quality,
        cover_url: c.cover,
      })
    if (generation !== requestGeneration) return
    if (res?.code !== 200 || (isLive.value && !res.data?.ok)) throw new Error(res?.message || res?.data?.note || '服务端没有确认替换成功')
    // 后端统一信封（{code,message,data}），替换结果在 data 里
    const result = res.data
    lastResult.value = result
    if (isLive.value) {
      // The file has changed, so the prior revision/candidate list must not be reused.
      liveRevision.value = ''
      rows.value = []
    }
    armedKey.value = ''
    logInfo(`${isLive.value ? 'Live 替换' : '修复替换'}：${baseName(it.path)} ← ${platformLabel(c.platform)} ${c.name}`)
    // 普通修复仍刷新整理页进度；Live 只更新自己的列表，不混入 repair 统计。
    if (!isLive.value) notifyTidyProgress()
    emit('replaced', { item: it, candidate: c, result })
  } catch (e) {
    if (generation === requestGeneration) errorText.value = failText(isLive.value ? 'Live 替换' : '修复替换：覆盖文件', e, '替换失败，请稍后重试')
  } finally {
    if (generation === requestGeneration) replacing.value = false
  }
}

watch(
  () => [props.modelValue, props.item?.path, props.mode],
  ([isOpen]) => {
    if (!isOpen && replacing.value) return
    requestGeneration += 1
    if (!isOpen) {
      searching.value = false
      rows.value = []
      liveRevision.value = ''
      armedKey.value = ''
      return
    }
    const it = props.item
    lastResult.value = null
    errorText.value = ''
    armedKey.value = ''
    rows.value = []
    liveRevision.value = ''
    probing.value = false
    probeNote.value = ''
    probeGen += 1
    if (isLive.value) {
      liveBefore.value = it?.liveResult?.before || null
      if (it?.liveResult?.ok) lastResult.value = it.liveResult
      else loadLiveCandidates()
      return
    }
    // 普通修复保持既有行为：只填歌名，打开即搜索并做可用性预检。
    keyword.value = candidateKeyword(it && (it.title || baseName(it.path)), it && it.artist)
    if (keyword.value) search()
  },
)
</script>