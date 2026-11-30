<template>
  <div class="space-y-3">
    <div class="flex flex-wrap items-center gap-2 rounded-[12px] bg-[var(--ys-surface-sunken)] px-3 py-2.5">
      <div class="min-w-0 flex-1 basis-[190px]">
        <div class="text-[12px] font-medium text-[var(--ys-text)]">扫描 Live 录音</div>
        <div class="mt-0.5 truncate text-[10.5px] text-[var(--ys-text-muted)]" :title="dir || '默认曲库目录'">
          {{ dir || '默认曲库目录' }}
        </div>
      </div>
      <button
        type="button"
        class="ys-btn ys-btn-primary ys-press shrink-0"
        :disabled="scanning || sheetOpen || liveReplacing"
        :title="scanButtonTitle"
        @click="scanLive"
      >
        <Loader2 v-if="scanning" class="h-3.5 w-3.5 animate-spin" />
        <Search v-else class="h-3.5 w-3.5" />
        {{ scanning ? '扫描中…' : tracks.length ? '重新扫描' : '开始扫描' }}
      </button>
    </div>

    <p class="text-[10.5px] leading-relaxed text-[var(--ys-text-muted)]">
      先找出曲库中的 Live 录音，再从服务端核验过的同曲目原版录音中选择。只替换你确认的单曲；原文件会移到回收站，可以恢复。
    </p>

    <InlineNotice v-if="errorText" :text="errorText" />
    <div v-if="scanning" class="ys-empty flex items-center justify-center gap-2">
      <Loader2 class="h-3.5 w-3.5 animate-spin" />正在读取目录并识别 Live 录音…
    </div>
    <div v-else-if="!hasScanned" class="ys-empty">
      尚未扫描。点击「开始扫描」读取当前曲库目录；不会在打开页面时自动请求。
    </div>

    <template v-else>
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[10.5px] text-[var(--ys-text-aux)]">
        <span>找到 <b class="ys-num text-[var(--ys-text)]">{{ tracks.length }}</b> 首</span>
        <span>已检查 <b class="ys-num text-[var(--ys-text)]">{{ scanMeta?.scanned || 0 }}</b> 个文件</span>
        <span v-if="scanMeta?.skipped_unreadable">跳过 {{ scanMeta.skipped_unreadable }} 个不可读文件</span>
        <span v-if="scanMeta?.truncated" class="text-amber-700">扫描未覆盖全部目录或文件</span>
      </div>
      <div v-if="!tracks.length" class="ys-empty">
        当前扫描结果没有找到 Live 录音
        <span v-if="scanMeta?.skipped_unreadable">（{{ scanMeta.skipped_unreadable }} 个文件无法读取）</span>
        <span v-if="scanMeta?.truncated">；扫描未覆盖全部目录或文件，可调整目录/权限后重新扫描。</span>
      </div>
      <ul v-else class="max-h-[440px] divide-y divide-[var(--ys-border)] overflow-y-auto rounded-[12px] border border-[var(--ys-border)] bg-white">
        <li v-for="track in tracks" :key="track.path" class="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5">
          <div class="min-w-0 flex-1 basis-[190px]">
            <div class="truncate text-[12px] font-medium text-[var(--ys-text)]" :title="track.title || baseName(track.path)">
              {{ track.title || baseName(track.path) }}
            </div>
            <div class="mt-0.5 truncate text-[11px] text-[var(--ys-text-muted)]">
              {{ [track.artist, track.album].filter(Boolean).join(' · ') || '未知歌手 / 专辑' }}
            </div>
            <div v-if="track.detail" class="mt-0.5 truncate text-[10.5px] text-[var(--ys-text-aux)]" :title="track.detail">{{ track.detail }}</div>
            <div class="mt-0.5 truncate font-mono text-[10px] text-[var(--ys-text-aux)]" :title="track.path">{{ track.path }}</div>
            <div v-if="track.liveResult?.backup_path" class="mt-1 break-all text-[10.5px] text-[var(--ys-accent)]">
              已替换 · 回收站路径（可按路径找回）：{{ track.liveResult.backup_path }}
            </div>
          </div>
          <div class="flex shrink-0 items-center gap-2 text-right text-[10.5px] text-[var(--ys-text-muted)] ys-num">
            <span v-if="track.size">{{ formatSize(track.size) }}</span>
            <button
              type="button"
              class="ys-btn ys-btn-sm ys-press"
              :disabled="sheetOpen || liveReplacing"
              @click="openCandidates(track)"
            >
              <Check v-if="track.liveResult?.ok" class="h-3 w-3" />
              {{ track.liveResult?.ok ? '查看结果' : '选择原版' }}
            </button>
          </div>
        </li>
      </ul>
    </template>

    <RepairCandidateSheet
      v-model="sheetOpen"
      mode="live"
      :item="selectedTrack"
      @busy-change="liveReplacing = $event"
      @replaced="onReplaced"
    />
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Check, Loader2, Search } from 'lucide-vue-next'
import InlineNotice from './InlineNotice.vue'
import RepairCandidateSheet from './RepairCandidateSheet.vue'
import { LiveReplaceAPI } from '../api/client'
import { loadPref } from '../services/prefs'
import { fail as failText } from '../services/userMsg'
import { formatSize as displaySize } from '../services/repairList'

const dir = ref(loadPref('nas_dir', '') || '')
const tracks = ref([])
const scanMeta = ref(null)
const hasScanned = ref(false)
const scanning = ref(false)
const errorText = ref('')
const sheetOpen = ref(false)
const selectedTrack = ref(null)
const liveReplacing = ref(false)
let scanGeneration = 0

const scanButtonTitle = computed(() => liveReplacing.value
  ? '替换已在进行中，请等待它完成后再扫描'
  : sheetOpen.value ? '先完成或关闭当前候选抽屉' : '只扫描当前曲库目录，不会自动替换文件')

function baseName(path) {
  return String(path || '').split(/[\\/]/).pop()
}

function formatSize(value) {
  return displaySize(value)
}

async function scanLive() {
  if (scanning.value || sheetOpen.value || liveReplacing.value) return
  const generation = ++scanGeneration
  const requestedDir = dir.value
  scanning.value = true
  errorText.value = ''
  tracks.value = []
  scanMeta.value = null
  hasScanned.value = false
  try {
    const res = await LiveReplaceAPI.scan(requestedDir)
    if (generation !== scanGeneration || requestedDir !== dir.value) return
    const data = (res && res.data) || {}
    if (res?.code !== 200) {
      errorText.value = failText('扫描 Live 录音', res, '扫描没有完成，请稍后重试')
      return
    }
    tracks.value = Array.isArray(data.tracks) ? data.tracks : []
    scanMeta.value = data
    hasScanned.value = true
  } catch (e) {
    if (generation === scanGeneration) errorText.value = failText('扫描 Live 录音', e)
  } finally {
    if (generation === scanGeneration) scanning.value = false
  }
}

function openCandidates(track) {
  if (sheetOpen.value || liveReplacing.value) return
  selectedTrack.value = track
  sheetOpen.value = true
}

function onReplaced({ item, result }) {
  if (!result?.ok) return
  tracks.value = tracks.value.map((track) => track.path === item?.path
    ? { ...track, liveResult: result }
    : track)
}

function onDirectoryChanged(event) {
  const nextDir = typeof event?.detail?.dir === 'string' ? event.detail.dir : (loadPref('nas_dir', '') || '')
  if (nextDir === dir.value) return
  dir.value = nextDir
  scanGeneration += 1
  scanning.value = false
  tracks.value = []
  scanMeta.value = null
  hasScanned.value = false
  errorText.value = ''
  // 已明确确认且正在执行的替换针对具体绝对路径，允许该请求结束；其余旧目录候选立即失效。
  if (!liveReplacing.value) {
    sheetOpen.value = false
    selectedTrack.value = null
  }
}

onMounted(() => window.addEventListener('ys:dir-changed', onDirectoryChanged))
onUnmounted(() => window.removeEventListener('ys:dir-changed', onDirectoryChanged))
</script>
