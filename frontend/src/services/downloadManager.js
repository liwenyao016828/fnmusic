/**
 * 下载队列 —— 前端只做「提交 / 展示 / 控制」，真正的下载在 NAS 后端。
 *
 * 2026-10-23 架构收敛（用户口径）：只保留**一套**后台持久队列。
 * 所有 addSong/addBatch 都只是 POST 到 `backend/pkg/backenddl`；取链、下载、
 * 落盘、重试都由 Go worker 执行，关掉本页也继续。这里不再有：
 *   · 浏览器取链（lxRuntime / 平台直链）
 *   · 浏览器落盘（DownloadAPI.downloadSong）
 *   · processQueue 执行循环 / 换源 / 音质降级 / 本地自动重试
 *
 * `tasks` 是后端队列的界面映射，字段形状尽量保持旧组件认识的样子。
 * 唯一对账键是 client_id；旧本地任务做一次幂等迁移（见 downloadMigration.js），
 * 成功记录只导入历史，失败/停止/暂停保留原意，绝不因为迁移自动开跑。
 */
import { computed, ref, watch } from 'vue'
import { ConfigAPI, DownloadAPI, NasAPI } from '../api/client.js'
import { qualityModeTarget } from './qualityOverride.js'
import { qualityLabel, isHighestQuality } from '../engine/quality.js'
import { logError, logInfo } from './appLog.js'
import { notify } from './feedback.js'
import { platformName } from './libraryFields.js'
import { fail, apiError } from './userMsg.js'
import { loadBool, savePref } from './prefs.js'
import { backendDownload } from './backendDownload.js'
import { replacementMap } from './downloadTimeline.js'
import { createProducerGate } from './producerGate.js'
import {
  MIGRATION_FLAG,
  MIGRATION_BATCH_SIZE,
  songToBackendItem,
  platformSongId,
  legacyTaskToBackendItem,
  splitMigrationReceipt,
  legacyTasksToMigrate,
} from './downloadMigration.js'

export const QUALITY_OPTIONS = [
  { value: 'highest', label: '最高音质（自动轮询）' },
  { value: 'flac24bit', label: 'FLAC 24bit' },
  { value: 'flac', label: 'FLAC 无损' },
  { value: '320k', label: '320K' },
  { value: '128k', label: '128K' },
]

const TASKS_STORAGE_KEY = 'fn_download_tasks_v1'
const SETTINGS_STORAGE_KEY = 'fn_download_settings_v1'
const ROW_KEY_STORAGE_KEY = 'fn_download_row_keys_v1'
// 提交中断/失败但后端未确认的占位。只存这些，不存后端已确认的任务。
const UNSENT_STORAGE_KEY = 'fn_download_unsent_v1'
// 「这条任务的终态已经记过日志」——**必须落盘**，见 noteFinalState 的说明。
const FINAL_LOG_STORAGE_KEY = 'fn_download_final_logged_v1'
const FINAL_LOG_MAX = 800

// ── 状态 ──

const tasks = ref([])
const downloadedMap = ref({})
const isOpen = ref(false)
// 2026-10-31：默认目录不再写死 /vol1/Music —— 那是项目历史默认，不是飞牛授权目录。
// 空串表示「还没确定」，由 loadConfig() 用后端配置填，后端没有配置就继续空着，
// 界面显示「选择曲库目录」引导用户先授权目录（见 NasDirPicker / AppSettings）。
const currentDownloadDir = ref('')
const lastActionError = ref('')
const migration = ref({ active: false, total: 0, remaining: 0, done: false })

// 设置：只保留「音质」是真正逐任务生效的；其余保留字段是为了旧组件不炸。
const defaultQuality = ref('highest')
const qualityModeSetting = ref('')
// 「平台没有目标音质时要不要降级」：ask / always / never（与后端 config 一致）。
// 默认 ask：下载时弹窗问一句，用户在设置里可以改成「一律接受」或「一律不接受」。
const maxAttempts = ref(3)
const autoFailover = ref(true)
const concurrency = ref(1)
const embedLyric = ref(false)
const writeLrc = ref(true)
const startIntervalSec = ref(5)
const doneIntervalSec = ref(3)

// 目录弹窗
const showDirModal = ref(false)
const isSavingDir = ref(false)
const dirError = ref('')
const browseFolders = ref([])
const browseParentPath = ref('')
const editDownloadDir = ref('')

/**
 * 目录浏览里是否连 `.`/`$`/`@` 开头的隐藏目录一起列出来。
 *
 * 用户 2026-10-25 报障「曲库在 music-v2/.dev/music，中间的 .dev 在目录选择器里看不到」——
 * 这个弹窗（下载页/发现页的「设置目录」）以前根本不传 hidden，于是那条路永远选不到点目录。
 * 与 `NasDirPicker.vue` 共用同一个偏好键，两边开关状态一致。
 */
const browseShowHidden = ref(loadBool('nas_show_hidden', false))
const browseHiddenCount = ref(0)
const browseHiddenDirs = ref([])

// ── 后端任务 → 界面任务 ──

// client_id 稳定，所以同一任务在多次轮询里复用同一个对象：
// pushEngine 的 watchQueueDrain / watchFillCompletion 靠对象引用观察状态变化。
const taskCache = new Map()
const provisional = ref([])
const rowKeys = ref(loadRowKeys())

function loadRowKeys() {
  try {
    const raw = localStorage.getItem(ROW_KEY_STORAGE_KEY)
    return raw ? JSON.parse(raw) : {}
  } catch (_) { return {} }
}

function persistRowKeys() {
  try { localStorage.setItem(ROW_KEY_STORAGE_KEY, JSON.stringify(rowKeys.value)) } catch (_) {}
}

function setTaskRowKey(task, rowKey) {
  if (!task || !rowKey) return
  task.autoRowKey = rowKey
  const key = task.clientId || task.id
  if (key) {
    rowKeys.value = { ...rowKeys.value, [key]: rowKey }
    persistRowKeys()
  }
}

/**
 * 时间戳统一成毫秒。后端 added_at / updated_at 是**秒**（queue.go 的 now() 用
 * time.Now().Unix()），前端占位任务用 Date.now() 是**毫秒**。小于 1e12 的值
 * 一定是秒（1e12 毫秒 = 2001 年，永远大于等于任何「秒」时间戳）。
 */
function toMillis(v) {
  const n = Number(v) || 0
  if (!n) return 0
  return n < 1e12 ? n * 1000 : n
}

function songKeyOf(song) {
  const s = song || {}
  return s.id || s.songmid || s.song_id || `${s.singer || s.artist || ''} - ${s.name || s.song_name || ''}`
}

// 任务日志（前端侧）：后端队列是「查询出来的当前状态」，同一个任务每次刷新都会重放一遍，
// 所以终态只在**首次看到**时记一条 —— 否则一首歌下载完会在日志里刷出几十行。
//
// ⚠️ 2026-11-01（用户：「日志里一直在报下载失败，可我根本没在下歌」）：
// 以前这个集合只活在内存里，**刷新一次页面就清空**，而 syncTasks() 是
// `watch(…, { immediate: true })` —— 每次打开/刷新页面，后端队列里全部历史终态
// 任务都会被当成「刚看到」重记一遍并上报到 /api/logs。实测 11:52 一次刷新就把
// 10 条一模一样的旧失败（Lemon / 晨钟暮鼓…）重新刷了出来。
// 现在：① 落盘，跨刷新/跨重载有效；② 记住 key 时顺带记住任务完成时刻，
// 本页打开**之前**就已终态的历史任务一律不记（它们该在当初那一刻记过）。
const finalizedLog = new Set()

function loadFinalLog() {
  let rows = []
  try {
    const raw = localStorage.getItem(FINAL_LOG_STORAGE_KEY)
    const parsed = raw ? JSON.parse(raw) : []
    if (Array.isArray(parsed)) rows = parsed
  } catch (_) { rows = [] }
  for (const k of rows) {
    if (typeof k === 'string' && k) finalizedLog.add(k)
  }
}

function persistFinalLog() {
  try {
    // Set 保留插入顺序：超限就丢最早的（FIFO 足够，队列本身也留不住那么久）
    const rows = [...finalizedLog]
    const kept = rows.length > FINAL_LOG_MAX ? rows.slice(rows.length - FINAL_LOG_MAX) : rows
    if (kept.length !== rows.length) {
      finalizedLog.clear()
      for (const k of kept) finalizedLog.add(k)
    }
    localStorage.setItem(FINAL_LOG_STORAGE_KEY, JSON.stringify(kept))
  } catch (_) {}
}

// 这个页面实例是什么时候打开的：早于它结束的任务属于「历史」，不再记账。
const PAGE_OPENED_AT = Date.now()

loadFinalLog()

function noteFinalState(t) {
  if (!t || (t.status !== 'success' && t.status !== 'failed')) return
  const key = `${t.clientId || t.id}:${t.status}`
  if (finalizedLog.has(key)) return
  const endedAt = toMillis(t.completedAt) || toMillis(t.addedAt) || 0
  if (endedAt && endedAt < PAGE_OPENED_AT) {
    // 打开页面前就结束了：当初结束那一刻已经记过（或被用户清理过），不再补记。
    finalizedLog.add(key)
    persistFinalLog()
    return
  }
  finalizedLog.add(key)
  persistFinalLog()
  const title = t.song?.name || '未知曲目'
  const singer = t.song?.singer ? ' — ' + t.song.singer : ''
  if (t.status === 'success') {
    // 用户最关心三件事：到底存哪儿了、是哪个音源给的、实际拿到什么档位
    const detail = `${qualityLabel(t.resolvedQuality || t.quality)} · ${t.resolvedSource ? platformName(t.resolvedSource) : '未知来源'}`
      + `${t.resolvedSourceDetail ? ` · ${t.resolvedSourceDetail}` : ''}`
      + `${t.resolvedSource && t.platform && t.resolvedSource !== t.platform ? `（原歌曲：${platformName(t.platform)}）` : ''}`
    logInfo('下载完成', `《${title}》${singer} · ${detail}`, t.path || '')
    notify(`下载成功：《${title}》${singer}`, { level: 'ok' })
  } else {
    const reason = t.error || '未知原因'
    // 失败提示通道同时写日志；在这里提供详情，避免同一终态重复记录。
    notify(`下载失败：《${title}》${singer}：${reason}`, {
      level: 'fail', goLogs: true, scope: '下载失败',
      detail: `tries=${t.attempts || 0} quality=${t.quality || ''} path=${t.path || ''}`,
    })
  }
}

function mapBackendItem(item) {
  const key = item.clientId || item.id
  // 占位任务已经挂在 tasks 里（PushManager 可能刚给它打了 autoRowKey），
  // 后端队列第一次出现时继续用同一个对象，watcher 的引用观察才不会断。
  let t = taskCache.get(key) || provisional.value.find(p => (p.clientId || p.id) === key)
  if (!t) {
    t = {}
  }
  taskCache.set(key, t)
  const song = {
    id: item.platformId || item.clientId || item.id,
    songmid: item.platformId || '',
    source: item.platform || '',
    name: item.name,
    singer: item.singer,
    album: item.album,
    duration: item.duration,
    cover: item.cover,
  }
  Object.assign(t, {
    id: key,
    clientId: item.clientId,
    _backendId: item.id,
    songKey: item.clientId || `${item.singer} - ${item.name}`,
    song,
    status: item.status,
    error: item.error || '',
    errorCode: item.error ? 'BACKEND' : '',
    quality: item.quality || 'highest',
    // 指定音源脚本（后端 pin_script）；空 = 按渠道顺序问全部。
    pinScript: item.pinScript || '',
    attempts: item.tries || 0,
    platform: item.platform || '',
    resolvedQuality: item.actualQuality || '',
    resolvedSource: item.source || '',
    resolvedSourceDetail: item.sourceDetail || '',
    queuePos: item.queuePos || 0,
    progress: item.progress || null,
    path: item.path || '',
    size: item.size || 0,
    // addedAt 一律存**毫秒**。后端给的是秒（queue.go 的 now() = time.Now().Unix()），
    // 而占位任务（makeProvisional）用 Date.now() 是毫秒 —— 以前原样混存，界面上
    // 「按时间倒序」就等于拿秒去比毫秒：后端任务的 addedAt 比占位任务小一千倍，
    // 一有占位任务在，所有后端任务都被挤到后面，看着就是「没按最新在前排」。
    // 这里换算成毫秒统一口径（小于 1e12 视为秒）。
    addedAt: toMillis(item.addedAt),
    // updatedAt = 后端最后一次更新这条任务的时刻（**终态时就是结束时刻**，见
    // backenddl/queue.go）。以前只给 success 暴露（藏在 completedAt 里），失败行只剩
    // 提交时间可用 —— 界面只好写「11:00 前」，而那其实是提交时刻，不是失败时刻
    // （请求 #3）。原样保留成毫秒字段，展示层用 services/downloadTimeline.js 取用。
    updatedAt: toMillis(item.updatedAt),
    // 终态时刻：成功 / 失败 / 停止都认 updatedAt；拿不到才退回提交时间（展示会标「约」）。
    endedAt: (item.status === 'success' || item.status === 'failed' || item.status === 'stopped')
      ? (toMillis(item.updatedAt) || toMillis(item.addedAt))
      : 0,
    completedAt: item.status === 'success' ? (toMillis(item.updatedAt) || toMillis(item.addedAt)) : 0,
    autoRowKey: rowKeys.value[key] || t.autoRowKey || '',
    actualFormat: '',
    embedded: false,
    _submitItem: null,
  })
  if (t.status === 'success') markDownloaded(song, t.path)
  noteFinalState(t)
  return t
}

/**
 * 标记「这条成功任务已经被盘上更新的版本替换掉了」。
 *
 * 后端队列只记「谁成功了」，不知道两条成功记录里哪条是新的 —— 但同一首歌
 * （或同一个目标路径）有两条成功任务时，**时刻较晚的那条**就是把旧文件换下来的
 * 那条（重新下载 / 音质升级 / 换源都会产生新任务，而不是原地改旧任务）。
 * 判定规则在 services/downloadTimeline.js（纯函数，有单测），这里只负责落状态：
 *   · `status` 由 success 改成 replaced —— 行会多一句「已被新版替换」，筛选与
 *     动作按钮（重新下载 / 清除）也照常可用；累计口径见 completedCount。
 *   · `replacedAt` / `replacedBy` 留在任务对象上，展示层直接读，不用再算一遍。
 *
 * 只在 syncTasks 里跑：每次队列刷新后重算一次，替换关系变了（新任务成功、
 * 记录被清）就跟着变，不会留下粘住的旧标记。
 */
function applyReplaced(list) {
  const rep = replacementMap(list)
  for (const t of list) {
    const key = String(t.clientId || t.id || '')
    const hit = key ? rep.get(key) : null
    if (hit) {
      t.status = 'replaced'
      t.replacedAt = hit.at
      t.replacedBy = hit.byId
    } else if (t.status === 'replaced') {
      // 替换者被清了记录 / 又变回唯一一条：恢复成普通成功任务。
      t.status = 'success'
      t.replacedAt = 0
      t.replacedBy = ''
    }
  }
}

function syncTasks() {
  const list = []
  const seen = new Set()
  for (const item of backendDownload.items.value) {
    const t = mapBackendItem(item)
    list.push(t)
    seen.add(t.clientId || t.id)
  }
  // 已提交但后端队列还没刷新出来的：保留占位，避免任务「闪一下消失」。
  for (const p of provisional.value) {
    if (seen.has(p.clientId || p.id)) continue
    list.push(p)
  }
  applyReplaced(list)
  tasks.value = list
  // 后台队列里已经出现的占位可以退休了（对象本身被 mapBackendItem 复用了）。
  if (provisional.value.some(p => seen.has(p.clientId || p.id))) {
    provisional.value = provisional.value.filter(p => !seen.has(p.clientId || p.id))
  }
  persistUnsent()
}

// 必须早于下面这个 immediate watcher 声明：watcher 在模块求值阶段就会立刻跑
// syncTasks → persistUnsent，那时若 unsentReady 还在 TDZ，抛的是 ReferenceError
// 「Cannot access 'unsentReady' before initialization」——整页白屏（v2.18.0 首版踩过）。
let unsentReady = false

watch(backendDownload.items, syncTasks, { immediate: true })

// ── 计数 ──

const countBy = (...statuses) => computed(() => tasks.value.filter(t => statuses.includes(t.status)).length)
// 后台明确说了「现在不能下」时，界面别再假报「已加入队列」。
// null = 还没探测完，不拦；false = 后端报告不可用，入队必失败。
const canEnqueue = computed(() => backendDownload.ready.value !== false)
const enqueueBlockReason = computed(() => (backendDownload.ready.value === false
  ? (backendDownload.unavailableReason.value || backendDownload.errorText.value || '后台下载当前不可用')
  : ''))

const activeCount = computed(() => tasks.value.filter(t => t.status === 'pending' || t.status === 'downloading').length)
const queuePaused = computed(() => !!backendDownload.paused.value)
const pendingCount = countBy('pending')
const downloadingCount = countBy('downloading')
const pausedCount = countBy('paused')
const stoppedCount = countBy('stopped')
const failedCount = countBy('failed')
// 「已完成」= 成功 + 被替换：被替换的那条当年确实下成功了，只是盘上后来是更新的版本。
// 计数可以合并（都算「下到过」），但**行上的状态字不能合并** —— 用户得看得出这一条
// 现在盘上已经是新版本了（请求 #3）。replacedCount 单独给，给需要分开看的界面用。
const completedCount = countBy('success', 'replaced')
const replacedCount = countBy('replaced')
const totalCount = computed(() => tasks.value.length)
const recentSuccessRate = computed(() => {
  // replaced 也算「那次下成功了」：它当年确实写到了盘上，只是后来被新版覆盖。
  const terminal = tasks.value.filter(t => ['success', 'failed', 'stopped', 'replaced'].includes(t.status)).slice(-50)
  if (!terminal.length) return 0
  return Math.round(terminal.filter(t => t.status === 'success').length * 100 / terminal.length)
})

function effectiveDefaultQuality() {
  return qualityModeTarget(defaultQuality.value, qualityModeSetting.value)
}

// ── 本地已下载标记 ──

function markDownloaded(song, path = '') {
  if (!song) return
  const name = song.singer || song.artist
    ? `${song.singer || song.artist} - ${song.name || song.song_name || ''}`
    : (song.name || '')
  const patch = {}
  if (song.id) patch[song.id] = path || true
  if (song.songmid) patch[song.songmid] = path || true
  if (name) patch[name] = path || true
  downloadedMap.value = { ...downloadedMap.value, ...patch }
}

function isSongDownloaded(song) {
  if (!song) return false
  const id = song.id || song.songmid || song.song_id
  if (id && downloadedMap.value[id]) return true
  const name = `${song.singer || song.artist || ''} - ${song.name || song.song_name || ''}`
  if (downloadedMap.value[name]) return true
  return tasks.value.some(t => t.status === 'success' && (
    (id && (t.song?.id === id || t.song?.songmid === id)) ||
    (name !== ' - ' && `${t.song?.singer || ''} - ${t.song?.name || ''}` === name)
  ))
}

function isSongDownloading(song) {
  if (!song) return false
  const id = song.id || song.songmid || song.song_id
  const name = `${song.singer || song.artist || ''} - ${song.name || song.song_name || ''}`
  return tasks.value.some(t => {
    if (!['pending', 'downloading', 'paused'].includes(t.status)) return false
    if (id && (t.song?.id === id || t.song?.songmid === id || t.songKey === id)) return true
    return name !== ' - ' && `${t.song?.singer || ''} - ${t.song?.name || ''}` === name
  })
}

async function checkSongsDownloaded(songs) {
  if (!Array.isArray(songs) || !songs.length) return
  try {
    const payload = songs.map(s => ({
      id: s.id || s.songmid || '',
      name: s.name || s.song_name || '',
      singer: s.singer || s.artist || '',
      album: s.album || '',
      duration: Number(s.duration || s.interval || 0) || 0,
      // 不要固定 highest：用户可能把默认档位/覆盖开关调低了。
      quality: s.quality || effectiveDefaultQuality(),
    }))
    const res = await DownloadAPI.checkDownloaded(payload)
    if (res?.code === 200 && res.exists) {
      downloadedMap.value = { ...downloadedMap.value, ...res.exists }
    }
  } catch (e) {
    console.warn('Failed to check download status:', e)
  }
}

// ── 入队 ──

let provisionalSeq = 0

function makeClientId() {
  const seq = (++provisionalSeq).toString(36)
  return `ui-${Date.now().toString(36)}-${seq}-${Math.random().toString(36).slice(2, 7)}`
}

function makeProvisional(song, sourceId, quality) {
  const clientId = makeClientId()
  const item = songToBackendItem(song, {
    clientId,
    sourceId,
    quality: quality || effectiveDefaultQuality(),
  })
  const task = {
    id: clientId,
    clientId,
    _backendId: '',
    songKey: songKeyOf(song),
    song: {
      ...song,
      id: song.id || song.songmid || '',
      songmid: song.songmid || '',
      source: song.source || '',
      name: song.name || song.song_name || '',
      singer: song.singer || song.artist || '',
      album: song.album || '',
    },
    status: 'pending',
    error: '',
    errorCode: '',
    quality: item.quality,
    attempts: 0,
    platform: item.platform,
    resolvedQuality: '',
    resolvedSource: '',
    path: '',
    addedAt: Date.now(),
    completedAt: 0,
    autoRowKey: '',
    _submitItem: item,
  }
  return task
}

function persistUnsent() {
  // 模块加载时 items watcher 会先 immediate 跑一次；那时还没读旧占位，
  // 绝不能把磁盘上的「未确认提交」当成空队列擦掉。
  if (!unsentReady) return
  try {
    const rows = provisional.value
      .filter(p => p._submitItem && !p._backendId && p.status !== 'success' && p.status !== 'paused' && p.status !== 'stopped')
      .map(p => ({
        clientId: p.clientId,
        song: p.song,
        item: p._submitItem,
        quality: p.quality,
        autoRowKey: p.autoRowKey || '',
        addedAt: p.addedAt || 0,
      }))
    if (rows.length) localStorage.setItem(UNSENT_STORAGE_KEY, JSON.stringify(rows))
    else localStorage.removeItem(UNSENT_STORAGE_KEY)
  } catch (_) {}
}

function loadUnsent() {
  try {
    const raw = localStorage.getItem(UNSENT_STORAGE_KEY)
    if (!raw) return
    const rows = JSON.parse(raw)
    if (!Array.isArray(rows)) return
    const loaded = []
    for (const row of rows) {
      if (!row?.clientId || !row?.item) continue
      loaded.push({
        id: row.clientId,
        clientId: row.clientId,
        _backendId: '',
        songKey: row.item.platform_id || row.clientId,
        song: row.song || {},
        // 上次页面在请求途中关掉/网络失败：不算后台失败，提示用户重试；
        // 重试复用同一 client_id，后端会幂等返回同一条，不会重复下载。
        status: 'failed',
        error: '上次提交到后台未确认，点重试重新提交（同一条任务不会重复下载）',
        errorCode: 'SUBMIT_UNKNOWN',
        quality: row.quality || 'highest',
        attempts: 0,
        platform: row.item.platform || '',
        resolvedQuality: '',
        resolvedSource: '',
        path: '',
        addedAt: toMillis(row.addedAt) || Date.now(),
        completedAt: 0,
        autoRowKey: row.autoRowKey || '',
        _submitItem: row.item,
      })
    }
    if (loaded.length) provisional.value = [...provisional.value, ...loaded]
  } catch (_) {
    // 存储坏了也不能一直不落盘新任务。
  } finally {
    unsentReady = true
  }
}

function markProvisionalFailed(task, reason) {
  task.status = 'failed'
  task.error = reason || '提交到后台失败'
  task.errorCode = 'SUBMIT_FAILED'
  task.completedAt = 0
}

async function submitProvisional(list, { force = false } = {}) {
  if (!list.length) return { added: 0, duplicate: 0, skipped: 0 }
  const items = list.map(t => t._submitItem).filter(Boolean)
  try {
    const receipt = await backendDownload.submitItems(items, { force })
    const confirmed = new Set([
      ...(receipt.added || []).map(x => x.client_id),
      ...(receipt.skipped || []).filter(x => String(x.reason).toLowerCase() === 'duplicate').map(x => x.client_id),
    ])
    const skipped = new Map(
      (receipt.skipped || []).filter(x => String(x.reason).toLowerCase() !== 'duplicate')
        .map(x => [x.client_id, x.reason]),
    )
    for (const t of list) {
      if (confirmed.has(t.clientId)) continue
      const reason = skipped.get(t.clientId)
      markProvisionalFailed(t, reason ? skipReasonText(reason) : '后台没有确认接收，任务已保留，可重试')
    }
    // 刷新队列后，已确认的占位会被真正的后台任务替换（同一个 client_id）。
    await backendDownload.refreshQueue().catch(() => {})
    // 只把仍未被后台确认的占位留下。
    const backendIds = new Set(backendDownload.items.value.map(i => i.clientId).filter(Boolean))
    provisional.value = provisional.value.filter(p => !backendIds.has(p.clientId))
    syncTasks()
    return {
      added: confirmed.size,
      duplicate: (receipt.skipped || []).filter(x => String(x.reason).toLowerCase() === 'duplicate').length,
      skipped: skipped.size,
    }
  } catch (e) {
    const msg = e?.userMessage || e?.message || '提交到后台失败'
    // 最危险的边界：请求超时/断线，但后端其实已经入队。
    // 这时「把任务标记失败」会让用户重试时又提交一遍。先对账一次队列：
    // 只要同一 client_id 已经在后台，就认领它；没对上的才标失败并保留原记录。
    await backendDownload.refreshQueue().catch(() => {})
    const backendIds = new Set(backendDownload.items.value.map(i => i.clientId).filter(Boolean))
    const recovered = list.filter(t => backendIds.has(t.clientId))
    if (recovered.length) {
      const recoveredIds = new Set(recovered.map(t => t.clientId))
      provisional.value = provisional.value.filter(p => !recoveredIds.has(p.clientId))
      for (const t of list) if (!recoveredIds.has(t.clientId)) markProvisionalFailed(t, msg)
      syncTasks()
      return { added: recovered.length, duplicate: 0, skipped: list.length - recovered.length, recovered: recovered.length }
    }
    for (const t of list) markProvisionalFailed(t, msg)
    syncTasks()
    throw e
  }
}

function skipReasonText(reason) {
  return ({
    no_channel: '后台没有可用渠道取到这首：缺平台 id，或取音渠道没起来（音源管理 → 服务端洛雪宿主 / 设置 → 下载渠道）',
    invalid: '后台认为任务信息不完整',
    duplicate_track: '后台队列里已有同名同歌手的任务',
    duplicate: '后台队列里已有这条任务',
  })[reason] || `后台未接收（${reason || '未知原因'}）`
}

/**
 * 加一首到后台队列。同步返回占位任务（旧调用方要用它观察完成/打 autoRowKey），
 * 提交在后台异步完成；失败会把占位标成 failed 并保留，绝不静默丢。
 *
 * 只返回任务、不告诉你后台到底收没收 —— 需要「已加入队列」这种结论时用
 * addSongWithReceipt（2026-12-03：界面此前不等回执就报成功，后台回 no_channel
 * 时用户看到的是「已加入」+ 任务列表里一条失败）。
 */
function addSong(song, activeSourceId, autoOpen = true, quality = '') {
  return addSongWithReceipt(song, activeSourceId, autoOpen, quality).task
}

/**
 * 加一首并拿到后台回执：`{ task, done }`。
 *
 * done 一定 resolve（不会 reject），形状是 submitProvisional 的汇总
 * `{ added, duplicate, skipped, error? }`；调用方据此决定提示「已加入 / 已在队列 /
 * 未接收（原因）」，而不是在提交之前先报成功。
 */
function addSongWithReceipt(song, activeSourceId, autoOpen = true, quality = '') {
  const name = song?.name || song?.song_name
  if (!name) {
    return { task: null, done: Promise.resolve({ added: 0, duplicate: 0, skipped: 0, error: '这首歌缺少歌名' }) }
  }
  if (isSongDownloading(song)) {
    return { task: null, done: Promise.resolve({ added: 0, duplicate: 1, skipped: 0 }) }
  }
  const task = makeProvisional(song, activeSourceId, quality)
  // 操作日志：正常「加入下载队列」也留痕（2026-10-26 用户口径）；批量入口在 addBatch 记一条汇总。
  logInfo('下载', `加入队列：《${name}》`)
  provisional.value = [...provisional.value, task]
  let done
  if (!canEnqueue.value) {
    const reason = enqueueBlockReason.value
    markProvisionalFailed(task, reason)
    syncTasks()
    done = Promise.resolve({ added: 0, duplicate: 0, skipped: 1, error: reason })
  } else {
    syncTasks()
    done = submitProvisional([task]).catch(e => ({
      added: 0,
      duplicate: 0,
      skipped: 1,
      error: e?.userMessage || e?.message || '提交到后台失败',
    }))
  }
  if (autoOpen) isOpen.value = true
  return { task, done }
}

function addBatch(songs, activeSourceId, autoOpen = false, pickSourceFor = null) {
  return addBatchWithReceipt(songs, activeSourceId, autoOpen, pickSourceFor).tasks
}

/** 批量版：`{ tasks, done }`，done 汇总所有分块的回执（同样不会 reject）。 */
function addBatchWithReceipt(songs, activeSourceId, autoOpen = false, pickSourceFor = null) {
  const list = (Array.isArray(songs) ? songs : []).filter(s => s && (s.name || s.song_name))
  const created = []
  for (const song of list) {
    if (isSongDownloading(song)) continue
    const sid = (typeof pickSourceFor === 'function' ? pickSourceFor(song) : '') || activeSourceId || ''
    created.push(makeProvisional(song, sid, ''))
  }
  if (!created.length) {
    return { tasks: [], done: Promise.resolve({ added: 0, duplicate: 0, skipped: 0 }) }
  }
  // 操作日志：批量只记一条汇总（N 首挤 N 条会刷穿 200 条环形缓冲）；单首入口在 addSong。
  logInfo('下载', `批量加入队列：${created.length} 首（首曲《${created[0].name || '?'}》）`)
  provisional.value = [...provisional.value, ...created]
  let done
  if (!canEnqueue.value) {
    const reason = enqueueBlockReason.value
    for (const t of created) markProvisionalFailed(t, reason)
    syncTasks()
    if (autoOpen) isOpen.value = true
    done = Promise.resolve({ added: 0, duplicate: 0, skipped: created.length, error: reason })
  } else {
    syncTasks()
    if (autoOpen) isOpen.value = true
    // 分块提交，避免一次 POST 太大；每块独立成败，失败块保留原占位。
    done = (async () => {
      const total = { added: 0, duplicate: 0, skipped: 0 }
      let lastError = ''
      for (let i = 0; i < created.length; i += MIGRATION_BATCH_SIZE) {
        const chunk = created.slice(i, i + MIGRATION_BATCH_SIZE)
        try {
          const r = await submitProvisional(chunk)
          total.added += r.added || 0
          total.duplicate += r.duplicate || 0
          total.skipped += r.skipped || 0
        } catch (e) {
          total.skipped += chunk.length
          lastError = e?.userMessage || e?.message || lastError || '提交到后台失败'
        }
      }
      if (lastError) total.error = lastError
      return total
    })()
  }
  return { tasks: created, done }
}

// ── 控制：全部走后端 actions ──

function taskById(id) {
  return tasks.value.find(t => t.id === id || t.clientId === id || t._backendId === id) || null
}

function backendIds(ids) {
  const out = []
  for (const id of Array.isArray(ids) ? ids : [ids]) {
    const t = taskById(id)
    if (t?._backendId) out.push(t._backendId)
  }
  return out
}

async function runAction(action, ids) {
  const bid = backendIds(ids)
  if (!bid.length) {
    lastActionError.value = '任务还没同步到后台，请稍后再试'
    return 0
  }
  lastActionError.value = ''
  try {
    return await backendDownload.act(action, bid)
  } catch (e) {
    lastActionError.value = e?.userMessage || e?.message || '操作失败'
    logError('后台队列操作', lastActionError.value, `action=${action}`)
    throw e
  }
}

const pauseTask = (id) => runAction('pause', [id])
const resumeTask = (id) => runAction('resume', [id])
const cancelTask = (id) => runAction('stop', [id])

/**
 * 生产者闸门：「停止全部」关，用户主动继续/重试/重新下载时开。
 *
 * 见 `services/producerGate.js` 的说明 —— 后端整队停止只覆盖「已经进队列的」，
 * 生产者（订阅自动补下载 / 补下载 / 批量执行）下一刻还能再塞一批进去，
 * 那才是「停止全部后下一首仍继续」的真正来源。
 */
const producerGate = createProducerGate()

/**
 * 按 id 批量暂停 / 停止（2026-10-25 #4 新增）。
 *
 * 以前只有整队操作（`pauseAll` 是后端不带 ids 的整队开关，`stopAll` 停的是**全部**
 * 在跑任务）和逐条操作两条路，中间缺了「只动我勾的这几条」—— 挑几首正在下的歌暂停
 * 只能一首一首点右侧小按钮。这两个函数就是这个缺口，走的仍是 `runAction`，
 * 所以「任务还没同步到后台」之类的判断与单条完全一致。
 */
async function pauseTasksByIds(ids) {
  const list = (Array.isArray(ids) ? ids : []).map(taskById).filter(Boolean)
  const targets = list.filter(t => ['pending', 'downloading'].includes(t.status))
  return targets.length ? runAction('pause', targets.map(t => t.id)) : 0
}

async function stopTasksByIds(ids) {
  const list = (Array.isArray(ids) ? ids : []).map(taskById).filter(Boolean)
  const targets = list.filter(t => ['pending', 'downloading', 'paused'].includes(t.status))
  return targets.length ? runAction('stop', targets.map(t => t.id)) : 0
}

const removeTask = (id) => removeTasks([id])
async function removeTasks(ids) {
  const list = (Array.isArray(ids) ? ids : [ids]).map(taskById).filter(Boolean)
  // 从没被后台确认的占位（提交失败/离线）在后台没有记录，只能本地删；
  // 直接发 remove 会 hit=0，任务永远留在列表里，看起来像「删不掉」。
  const unsynced = list.filter(t => !t._backendId)
  if (unsynced.length) {
    const drop = new Set(unsynced.map(t => t.clientId || t.id))
    provisional.value = provisional.value.filter(t => !drop.has(t.clientId || t.id))
    syncTasks()
  }
  const syncedIds = list.filter(t => t._backendId).map(t => t.id)
  const hit = await (syncedIds.length ? runAction('remove', syncedIds) : Promise.resolve(0))
  return (hit || 0) + unsynced.length
}
const retryTask = (id) => retryTasksByIds([id])

// 整队暂停/继续：后端 pause/resume 不带 ids 是 data-level 的整队开关，
// 比逐条发 ids 稳（新入队的任务也在开关覆盖范围内）。
async function pauseAll() {
  lastActionError.value = ''
  try {
    return await backendDownload.act('pause', [])
  } catch (e) {
    lastActionError.value = e?.userMessage || e?.message || '暂停队列失败'
    throw e
  }
}

async function resumeAll() {
  lastActionError.value = ''
  try {
    // 单条暂停的任务要带 ids 才会回到 pending；整队暂停标志再单独恢复。
    const pausedIds = tasks.value.filter(t => t.status === 'paused').map(t => t.id)
    if (pausedIds.length) await runAction('resume', pausedIds)
    if (backendDownload.paused.value) return await backendDownload.act('resume', [])
    return pausedIds.length
  } catch (e) {
    lastActionError.value = e?.userMessage || e?.message || '继续队列失败'
    throw e
  }
}

async function resumeStopped() {
  // 用户主动要把停掉的任务放回队列 —— 生产者闸门一并打开，
  // 否则「停止全部」之后订阅的自动补下载会永远停在那里，只能刷新页面才恢复。
  reopenProducers()
  return runAction('resume', tasks.value.filter(t => t.status === 'stopped' || t.status === 'paused').map(t => t.id))
}

async function stopAll() {
  // 后端「整队停止」契约：空 ids 停掉队列里所有 pending/downloading/paused，
  // 不依赖当前浏览器的 tasks 快照（可能尚未同步完整），否则下一首会继续开跑。
  // 绕过 runAction 的空数组检查，直接发给后端。
  //
  // ⚠️ 只发后端动作**不够**（2026-11-03 用户反馈「停止全部后下一首仍继续推送下载」）：
  // 队列里的歌是订阅/补下载一批批塞进来的，后端停掉的是「已经进队列的」，
  // 生产者下一刻还能再塞一批。所以这里同时把生产者闸门关上 —— `pushEngine`
  // 正在逐首搜索的那一批看到闸门就会停，批次 ticker 也不会再开下一批。
  // 生产者闸门 `producerGate` 是同一条链的「上半段」，两段必须一起关。
  producerGate.close('stop_all')
  cancelProducers()
  lastActionError.value = ''
  try {
    return await backendDownload.act('stop', [])
  } catch (e) {
    lastActionError.value = e?.userMessage || e?.message || '停止失败'
    logError('停止全部下载', lastActionError.value)
    throw e
  }
}

/** 生产者（订阅自动补下载 / 补下载 / 批量执行）此刻是否必须停止入队。 */
function producerStopped() {
  return producerGate.isClosed()
}

/**
 * 停止全部时收掉生产者侧的「排空 / 回写」定时器。
 *
 * 用动态 import 而不是顶部静态 import：`pushEngine` 自己就 import 了
 * `downloadManager`，静态 import 会形成循环（ESM 能容忍，但依赖求值顺序，
 * 这个项目已经因为模块初始化顺序白屏过一次，见 downloadManager.init.test.mjs）。
 * 停止是低频动作，动态 import 命中模块缓存，代价可以忽略。
 */
function cancelProducers() {
  import('./pushEngine.js')
    .then((m) => m.pushEngine?.clearFillTimers?.())
    .catch(() => {})
}

/**
 * 开生产者闸门。只在用户**主动**要重新下的时候调用 ——
 * 「停止全部」是整条下载队列的停止，不该永远锁死后面的「继续」「重试」「重新下载」。
 */
function reopenProducers() {
  producerGate.open()
}

async function stopByRow(rowKey) {
  const ids = tasks.value.filter(t => t.autoRowKey === rowKey && ['pending', 'downloading', 'paused'].includes(t.status)).map(t => t.id)
  return ids.length ? runAction('stop', ids) : 0
}

async function retryAllFailed() {
  // 「重试失败」是用户主动要再下：开生产者闸门（见 resumeStopped 的说明）
  reopenProducers()
  lastActionError.value = ''
  try {
    return await backendDownload.retryFailed()
  } catch (e) {
    lastActionError.value = e?.userMessage || e?.message || '重试失败'
    throw e
  }
}

async function retryTasksByIds(ids) {
  const list = (Array.isArray(ids) ? ids : []).map(taskById).filter(Boolean)
  const retry = list.filter(t => ['failed', 'stopped'].includes(t.status))
  const success = list.filter(t => t.status === 'success')
  let hit = 0
  // 从没被后台确认过的占位（提交失败 / 超时）没有 backend id，发 action 只会得到
  // 「任务还没同步」；用同一个 client_id 重新提交才是幂等的重试路径。
  const unsynced = retry.filter(t => !t._backendId && t._submitItem)
  const synced = retry.filter(t => t._backendId)
  if (unsynced.length) {
    const receipt = await submitProvisional(unsynced)
    hit += receipt?.added || 0
  }
  if (synced.length) hit += await runAction('retry', synced.map(t => t.id))
  if (success.length) {
    const receipt = await resubmitTasks(success)
    hit += receipt?.added?.length || 0
  }
  return hit
}

async function resumeTasksByIds(ids) {
  const list = (Array.isArray(ids) ? ids : []).map(taskById).filter(t => t && ['paused', 'stopped'].includes(t.status))
  return list.length ? runAction('resume', list.map(t => t.id)) : 0
}

async function resubmitTasks(list, quality = '', pinScript = '') {
  const items = list.map(t => ({
    client_id: t.clientId || t.id,
    name: t.song?.name || '',
    singer: t.song?.singer || '',
    album: t.song?.album || '',
    duration: Number(t.song?.duration || 0) || 0,
    cover: t.song?.cover || '',
    platform: t.platform || t.song?.source || '',
    platform_id: platformSongId(t.song, t.platform || t.song?.source),
    quality: quality || t.quality || effectiveDefaultQuality(),
    // 只走哪个洛雪脚本（文件名）。空就是老行为：按渠道顺序问全部。
    // 显式传空串也要写进 item —— 后端把它当「最新的意图」，不写就会被
    // 上一次的选择粘住（点了改回「自动」却还在问同一个脚本）。
    pin_script: pinScript || '',
  }))
  // 后端单批上限 500 条（超过直接 400）。一批失败不能让整次操作白干，
  // 所以按批提交、累积回执；某批失败时把后面的也标成未确认，交给调用方
  // 决定重试 —— 已成功的批次不能被回滚掉（同 client_id 重提是幂等的）。
  const added = []
  const skipped = []
  for (let i = 0; i < items.length; i += MIGRATION_BATCH_SIZE) {
    const chunk = items.slice(i, i + MIGRATION_BATCH_SIZE)
    const receipt = await backendDownload.submitItems(chunk, { force: true })
    if (receipt?.added) added.push(...receipt.added)
    if (receipt?.skipped) skipped.push(...receipt.skipped)
  }
  await backendDownload.refreshQueue().catch(() => {})
  return { added, skipped }
}

async function redownloadTasksByIds(ids) {
  const list = (Array.isArray(ids) ? ids : []).map(taskById).filter(Boolean)
  if (!list.length) return 0
  // 用户主动重下：开生产者闸门（见 resumeStopped 的说明）
  reopenProducers()
  const receipt = await resubmitTasks(list)
  // 后端对同 client_id 的终态任务会回 existing:true，added 里仍算一条，
  // 因此这里直接数 added 就是「真正重新排队了几首」。
  return receipt?.added?.length || 0
}

async function setTaskQuality(id, quality) {
  const t = taskById(id)
  if (!t) return null
  if (['pending', 'downloading', 'paused'].includes(t.status)) {
    lastActionError.value = '任务正在后台队列里，先停止再改音质'
    return null
  }
  return resubmitTasks([t], quality, t.pinScript || '')
}

/**
 * 指定「只用这个洛雪脚本」重试（用户 2026-12-03：下载失败的歌，能不能给个已选音源
 * 的下拉框换一个源）。传空串 = 回到「按渠道顺序问全部」。
 *
 * 为什么在跑的任务直接拒：后端对活跃任务是幂等回执（不会再排队），
 * 悄悄改字段等于「点了没反应」，不如说清楚要先停止。
 */
async function setTaskScript(id, pinScript) {
  const t = taskById(id)
  if (!t) return null
  if (['pending', 'downloading', 'paused'].includes(t.status)) {
    lastActionError.value = '任务正在后台队列里，先停止再换音源'
    return null
  }
  return resubmitTasks([t], t.quality || '', pinScript || '')
}

function switchSource() {
  // 单一后台队列由服务端按渠道顺序取源；要指定某个音源就用失败行上的
  // 「音源」下拉（setTaskScript），不再有全局切换。
  lastActionError.value = '在失败任务的「音源」下拉里指定走哪个音源重试'
  return null
}

async function clearCompleted() {
  return backendDownload.clearDone()
}

async function clearRecords() {
  // 只清已结束的记录；'downloading' / pending / paused 一概不碰，
  // 那是 clearAll 之外的「停止全部」语义，两者必须分开。
  // replaced 也算「已结束」：它当年下成功了，只是被新版本换掉，记录同样该能清。
  const ids = tasks.value.filter(t => ['success', 'failed', 'stopped', 'replaced'].includes(t.status)).map(t => t.id)
  return ids.length ? removeTasks(ids) : 0
}

async function clearAll() {
  return backendDownload.clearAll()
}

function dropTasks(predicate) {
  const list = typeof predicate === 'function' ? tasks.value.filter(predicate) : []
  provisional.value = provisional.value.filter(t => !list.includes(t))
  syncTasks()
  return list
}

// ── 设置 / 目录 / 迁移 ──

function persistSettings() {
  try {
    localStorage.setItem(SETTINGS_STORAGE_KEY, JSON.stringify({
      defaultQuality: defaultQuality.value,
      maxAttempts: maxAttempts.value,
      autoFailover: autoFailover.value,
      concurrency: concurrency.value,
      embedLyric: embedLyric.value,
      writeLrc: writeLrc.value,
      startIntervalSec: startIntervalSec.value,
      doneIntervalSec: doneIntervalSec.value,
    }))
  } catch (_) {}
}

function loadSettings() {
  try {
    const raw = localStorage.getItem(SETTINGS_STORAGE_KEY)
    if (!raw) return
    const s = JSON.parse(raw)
    if (s.defaultQuality) defaultQuality.value = s.defaultQuality
    if (s.maxAttempts) maxAttempts.value = s.maxAttempts
    if ('autoFailover' in s) autoFailover.value = !!s.autoFailover
    if (s.concurrency) concurrency.value = s.concurrency
    if ('embedLyric' in s) embedLyric.value = !!s.embedLyric
    if ('writeLrc' in s) writeLrc.value = !!s.writeLrc
    if (s.startIntervalSec != null) startIntervalSec.value = s.startIntervalSec
    if (s.doneIntervalSec != null) doneIntervalSec.value = s.doneIntervalSec
  } catch (_) {}
}

function updateSettings(patch) {
  if ('defaultQuality' in patch) defaultQuality.value = patch.defaultQuality
  if ('maxAttempts' in patch) maxAttempts.value = Math.min(8, Math.max(1, patch.maxAttempts))
  if ('autoFailover' in patch) autoFailover.value = !!patch.autoFailover
  if ('concurrency' in patch) concurrency.value = Math.min(3, Math.max(1, patch.concurrency))
  if ('startIntervalSec' in patch) startIntervalSec.value = Math.min(120, Math.max(0, Number(patch.startIntervalSec)))
  if ('doneIntervalSec' in patch) doneIntervalSec.value = Math.min(120, Math.max(0, Number(patch.doneIntervalSec)))
  if ('embedLyric' in patch) embedLyric.value = !!patch.embedLyric
  if ('writeLrc' in patch) writeLrc.value = !!patch.writeLrc
  persistSettings()
}

function setQualityMode(v) {
  qualityModeSetting.value = v || ''
}

function setAllQuality(quality) {
  updateSettings({ defaultQuality: quality })
}

async function openDirModal() {
  editDownloadDir.value = currentDownloadDir.value
  // 每次打开都重读偏好：用户可能在「本地曲库」弹窗里刚切过开关
  browseShowHidden.value = loadBool('nas_show_hidden', false)
  showDirModal.value = true
  browseDir(currentDownloadDir.value)
}

/** 切「显示隐藏目录」：记住偏好并就地重读当前目录（不跳回上一层） */
function setBrowseShowHidden(v) {
  browseShowHidden.value = !!v
  savePref('nas_show_hidden', browseShowHidden.value)
  browseDir(editDownloadDir.value)
}

async function browseDir(path) {
  try {
    const res = await NasAPI.browse(path, { hidden: browseShowHidden.value })
    if (res.code === 200 && res.data) {
      browseFolders.value = res.data.folders || []
      browseParentPath.value = res.data.parent || ''
      browseHiddenCount.value = res.data.hidden_count || 0
      browseHiddenDirs.value = res.data.hidden_dirs || []
      if (res.data.current) editDownloadDir.value = res.data.current
    }
  } catch (e) {
    console.warn('Failed to browse dir:', e)
  }
}

async function saveDownloadDir() {
  const dir = editDownloadDir.value.trim()
  if (!dir) return
  isSavingDir.value = true
  dirError.value = ''
  try {
    const res = await DownloadAPI.saveConfig(dir)
    const bad = apiError(res, '保存失败')
    if (bad) {
      dirError.value = bad
      logError('保存下载目录', bad, `code=${res?.code} message=${res?.message} dir=${dir}`)
      return
    }
    currentDownloadDir.value = dir
    showDirModal.value = false
  } catch (e) {
    dirError.value = fail('保存下载目录', e)
  } finally {
    isSavingDir.value = false
  }
}

async function loadConfig() {
  try {
    const res = await DownloadAPI.getConfig()
    if (res.code === 200) {
      currentDownloadDir.value = res.download_dir || res.default_nas_dir || ''
      editDownloadDir.value = currentDownloadDir.value
    }
  } catch (e) {
    console.warn('Failed to load download config:', e)
  }
  try {
    const cfg = await ConfigAPI.get()
    if (cfg) {
      qualityModeSetting.value = String(cfg.download_quality_override || '')
    }
  } catch (_) {}
}

// ── 旧本地队列迁移 ──

function legacyToTask(t, index) {
  const song = t.song || {}
  const id = t.id || `legacy-${index}`
  const task = {
    id,
    clientId: id,
    _backendId: '',
    songKey: songKeyOf(song),
    song,
    status: t.status,
    error: t.error || '',
    errorCode: 'MIGRATED',
    quality: t.quality || effectiveDefaultQuality(),
    attempts: t.attempts || 0,
    platform: t.platform || song.source || '',
    resolvedQuality: t.resolvedQuality || '',
    resolvedSource: t.resolvedSource || '',
    path: t.path || '',
    addedAt: t.addedAt || 0,
    completedAt: t.completedAt || 0,
    autoRowKey: t.autoRowKey || '',
    _submitItem: null,
  }
  return task
}

function readLegacyTasks() {
  try {
    const raw = localStorage.getItem(TASKS_STORAGE_KEY)
    if (!raw) return []
    const list = JSON.parse(raw)
    return Array.isArray(list) ? legacyTasksToMigrate(list) : []
  } catch (_) { return [] }
}

function writeLegacyTasks(list) {
  try {
    if (list.length) localStorage.setItem(TASKS_STORAGE_KEY, JSON.stringify(list))
    else localStorage.removeItem(TASKS_STORAGE_KEY)
  } catch (_) {}
}

async function migrateLegacyQueue() {
  try {
    if (localStorage.getItem(MIGRATION_FLAG) === '1') {
      migration.value = { active: false, total: 0, remaining: 0, done: true }
      writeLegacyTasks([])
      return
    }
  } catch (_) {}
  let legacy = readLegacyTasks()
  if (!legacy.length) {
    try { localStorage.setItem(MIGRATION_FLAG, '1') } catch (_) {}
    migration.value = { active: false, total: 0, remaining: 0, done: true }
    return
  }
  migration.value = { active: true, total: legacy.length, remaining: legacy.length, done: false }
  const display = legacy.map(legacyToTask)
  provisional.value = [...provisional.value, ...display]
  syncTasks()

  try {
    // 用队列而不是固定下标：部分失败时数组会缩短，`i += 50` 会跳过还没试过的记录。
    let pending = [...legacy]
    while (pending.length) {
      const chunk = pending.slice(0, MIGRATION_BATCH_SIZE)
      const items = chunk.map((t, j) => legacyTaskToBackendItem(t, { qualityFallback: effectiveDefaultQuality(), index: j }))
      // migrate:true 才允许带 status/path 等迁移字段，且 success 只落历史、不取音。
      const receipt = await backendDownload.submitItems(items, { migrate: true })
      const { confirmedIds, duplicateIds, skippedReasons } = splitMigrationReceipt(receipt)
      const confirmed = new Set([...confirmedIds, ...duplicateIds])
      const remain = []
      for (let j = 0; j < chunk.length; j++) {
        const t = chunk[j]
        const cid = items[j].client_id
        if (confirmed.has(cid)) continue
        const reason = skippedReasons.get(cid)
        if (reason) t.error = skipReasonText(reason)
        remain.push(t)
      }
      pending = [...remain, ...pending.slice(chunk.length)]
      // 已确认的从本地删除；未确认的写回，下次启动继续（同 client_id 幂等）。
      writeLegacyTasks(pending)
      provisional.value = provisional.value.filter(p => !confirmed.has(p.clientId || p.id))
      migration.value = { active: true, total: migration.value.total, remaining: pending.length, done: false }
      syncTasks()
      if (!remain.length && !pending.length) break
      // 整批都没被确认（例如后端暂时不可用）就别空转重试同一批。
      if (remain.length === chunk.length) break
    }
    legacy = pending
    await backendDownload.refreshQueue().catch(() => {})
    if (!legacy.length) {
      try { localStorage.setItem(MIGRATION_FLAG, '1') } catch (_) {}
      migration.value = { active: false, total: migration.value.total, remaining: 0, done: true }
    } else {
      migration.value = { active: true, total: migration.value.total, remaining: legacy.length, done: false }
    }
  } catch (e) {
    // 后端不可用/网络失败：一条不删，保留到下次启动；界面显示为原状态。
    logError('迁移下载队列', e?.userMessage || e?.message || '提交失败', `remaining=${legacy.length}`)
    migration.value = { active: true, total: migration.value.total, remaining: legacy.length, done: false }
    syncTasks()
  }
}

// ── 初始化 ──

let initialized = false
async function init() {
  if (initialized) return
  initialized = true
  loadSettings()
  await loadConfig()
  loadUnsent()
  // 先探一次可用性：搜索页在 addSong 之前就能拦住「后端不可用」，
  // 不会先让用户看到「已加入」再变成失败。
  await backendDownload.refreshStatus().catch(() => {})
  await backendDownload.refreshQueue().catch(() => {})
  syncTasks()
  await migrateLegacyQueue()
}

init()

function open() { isOpen.value = true }
function close() { isOpen.value = false }
function toggle() { isOpen.value = !isOpen.value }

function slimTasks() {
  return tasks.value.map(t => ({
    id: t.clientId || t.id,
    status: t.status,
    quality: t.quality,
    addedAt: t.addedAt,
    // 终态时刻（权威 updatedAt，见 mapBackendItem）：给外层「最近动态」用，不参与持久化。
    updatedAt: t.updatedAt || 0,
    endedAt: t.endedAt || 0,
    replacedAt: t.replacedAt || 0,
    path: t.path,
    autoRowKey: t.autoRowKey,
  }))
}

export const downloadManager = {
  // 状态
  tasks,
  downloadedMap,
  isOpen,
  currentDownloadDir,
  lastActionError,
  migration,

  // 计数
  activeCount,
  queuePaused,
  canEnqueue,
  enqueueBlockReason,
  pendingCount,
  downloadingCount,
  pausedCount,
  stoppedCount,
  failedCount,
  completedCount,
  replacedCount,
  totalCount,
  recentSuccessRate,

  // 设置
  defaultQuality,
  qualityModeSetting,
  maxAttempts,
  autoFailover,
  concurrency,
  embedLyric,
  writeLrc,
  startIntervalSec,
  doneIntervalSec,
  updateSettings,
  setQualityMode,
  setAllQuality,
  effectiveDefaultQuality,

  // 目录
  showDirModal,
  isSavingDir,
  dirError,
  browseFolders,
  browseParentPath,
  editDownloadDir,
  browseShowHidden,
  browseHiddenCount,
  browseHiddenDirs,
  openDirModal,
  browseDir,
  setBrowseShowHidden,
  saveDownloadDir,
  loadConfig,

  // 查询
  isSongDownloading,
  isSongDownloaded,
  checkSongsDownloaded,

  // 入队
  addSong,
  addSongWithReceipt,
  addBatch,
  addBatchWithReceipt,

  // 控制
  pauseTask,
  resumeTask,
  cancelTask,
  pauseTasksByIds,
  stopTasksByIds,
  removeTask,
  removeTasks,
  retryTask,
  retryAllFailed,
  retryTasksByIds,
  resumeTasksByIds,
  resumeStopped,
  redownloadTasksByIds,
  setTaskQuality,
  setTaskScript,
  switchSource,
  pauseAll,
  resumeAll,
  stopAll,
  stopByRow,
  clearCompleted,
  clearRecords,
  clearAll,
  dropTasks,

  // 兼容
  slimTasks,
  saveTasks: () => backendDownload.refreshQueue().catch(() => {}),
  syncTasksFromServer: () => backendDownload.refreshQueue().catch(() => {}),

  // UI
  open,
  close,
  toggle,

  // 给生产者（pushEngine）查的停止闸门：「停止全部」关，继续/重试/重下开。
  // 只读判断走 producerStopped()，开闸只能走用户动作（不经 UI 直接开会让
  // 「停止全部」失去意义）。
  producerStopped,
  producerGateReason: () => producerGate.reason(),

  // 质量
  QUALITY_OPTIONS,
  qualityLabel,
  isHighestQuality,

  // 路由/DOM 之外的辅助
  setTaskRowKey,

  // 旧组件仍读这个（后台队列没有「浏览器音源」概念，返回空）
  availableSourceIds: ref([]),
  sourceHealth: ref({}),
}
