/* 下载时间线 —— 「成功 / 失败 / 被替换」到底发生在哪一刻。
 *
 * 用户口径（2026-11-*）：下载页的时间要能一眼看懂三件事：
 *   ① 这条任务**什么时候**成功或失败（不是「什么时候提交的」）；
 *   ② 它如果在盘上被别的版本**替换**过，替换发生在**什么时候**；
 *   ③ 最近一批到底怎么样 —— 成功了几个、失败了几个、最后一次替换是多久前。
 *
 * # 为什么不能直接用 `addedAt`
 *
 * 队列任务里有三个时间，含义完全不同：
 *   · `addedAt`     —— 提交进队列的时刻（用户点下载那一刻）；
 *   · `updatedAt`   —— 后端最后一次更新这条任务的时刻（**终态时 = 结束时刻**，
 *                      `backenddl/queue.go` 每次落状态都会刷新它）；
 *   · `completedAt` —— 旧字段，只在 success 分支被 mapBackendItem 填过（= updatedAt）。
 *
 * 失败任务以前只有 `addedAt` 可用：11:00 提交、11:40 才失败，界面却写「11:00 前」——
 * 那是在说提交时刻，不是在说失败时刻。所以这里**终态一律优先 updatedAt**
 * （权威时刻，后端时钟），只有拿不到时才退回 completedAt / addedAt 并在 `source`
 * 里标出来，调用方可以据此显示「按提交时间估的」而不是假装精确。
 *
 * # 替换
 *
 * 「替换」是**另一条任务**把它顶掉了（同一首歌、盘上同一条目的新旧版本）：
 *   · 重新下载：同曲目又成功下了一份 → 旧的那条被判为 replaced；
 *   · 音质升级 / 换源：`auto-download/records` 里 `trigger=upgrade` 成功的那条，
 *     换掉了盘上的有损或旧版本。
 * 两条记录的「目标路径」相同或同曲目，以**较晚**的那条为替换者。
 *
 * 纯函数、零 Vue / 浏览器依赖：node --test 直跑（见 downloadTimeline.test.mjs）。
 */

import { tsOf, fmtRelativeTime } from './logTime.js'

/** 一次终态：{ at, source, status }。source 说明这个时刻是怎么来的。 */
export const TIME_SOURCE = {
  UPDATED_AT: 'updatedAt',
  COMPLETED_AT: 'completedAt',
  ADDED_AT: 'addedAt',
}

function positive(ms) {
  return Number.isFinite(ms) && ms > 0 ? ms : 0
}

/**
 * 队列任务的成功 / 失败时刻。
 *
 * @param {object} task 界面任务（downloadManager.tasks 里的对象）或后端原始 item
 * @returns {{at: number, source: string, status: string, exact: boolean}}
 *          at=0 表示这条任务还没到终态（或时间拿不到）。
 */
export function terminalTime(task, opts = {}) {
  const now = positive(opts.now ?? Date.now())
  const t = task || {}
  const status = String(t.status || '').toLowerCase()
  // replaced 也是终态：那条任务当年确实成功过，只是盘上现在是更新的版本。
  const terminal = status === 'success' || status === 'failed' || status === 'stopped' || status === 'replaced'
  if (!terminal) return { at: 0, source: '', status, exact: false }

  // 后端原始 item 用 snake_case；界面任务用 camelCase。两种都要认。
  const updated = positive(tsOf(t.updatedAt ?? t.updated_at))
  const completed = positive(tsOf(t.completedAt ?? t.completed_at))
  const added = positive(tsOf(t.addedAt ?? t.added_at))

  // 时钟容差：后端与浏览器不在同一台机器上，DNS / NTP 抖动都可能让 updatedAt 比
  // addedAt 早几百毫秒。小范围倒挂按「同一刻」处理，不当成坏数据丢掉。
  const skew = 5 * 60 * 1000
  const plausible = (ms) => ms > 0 && (!now || ms <= now + skew)

  let at = 0
  let source = ''
  if (plausible(updated)) { at = updated; source = TIME_SOURCE.UPDATED_AT }
  else if (plausible(completed)) { at = completed; source = TIME_SOURCE.COMPLETED_AT }
  else if (plausible(added)) { at = added; source = TIME_SOURCE.ADDED_AT }

  // 估算：拿到的不是「结束那一刻」而是「提交那一刻」。调用方可以用 exact 决定
  // 要不要在界面上加「约」。
  return { at, source, status, exact: source !== TIME_SOURCE.ADDED_AT }
}

/** 终态时刻换算成「当时距现在多久」的秒数；拿不到就是 0。 */
export function terminalAgeSec(task, opts = {}) {
  const now = positive(opts.now ?? Date.now())
  const { at } = terminalTime(task, opts)
  if (!at || !now) return 0
  return Math.max(0, Math.round((now - at) / 1000))
}

function songKeyOf(task) {
  const t = task || {}
  const song = t.song || {}
  const path = String(t.path || '').replace(/\\/g, '/').toLowerCase()
  if (path) return 'p:' + path
  const name = String(song.name || t.name || '').trim().toLowerCase()
  const singer = String(song.singer || t.singer || '').trim().toLowerCase()
  if (!name && !singer) return ''
  return 's:' + singer + '|' + name
}

/**
 * 在队列里找每条成功任务的「被谁替换」：同曲目 / 同目标路径里**较晚**成功的那条。
 *
 * 只认成功任务：失败与被停止的任务没有产生盘上文件，替换不了任何人；
 * 一条任务被「重新下载」时后端会给它新状态，已经被判为 replaced 的旧任务
 * 在队列里可能还在（历史行），所以用时间先后来判，而不是靠状态字面量
 * （旧后端没有 `replaced` 这个状态，新后端有也不该是唯一入口）。
 *
 * @param {Array<object>} tasks 界面任务列表（downloadManager.tasks.value）
 * @param {{now?: number}} [opts]
 * @returns {Map<string, {byId: string, byTitle: string, at: number}>}
 *          key = 被替换任务的 id（task.id ?? task.clientId），只有真被替换的才在表里。
 */
export function replacementMap(tasks, opts = {}) {
  const list = Array.isArray(tasks) ? tasks : []
  const bySong = new Map()
  for (const t of list) {
    const status = String(t?.status || '').toLowerCase()
    // 只有「成功」才是替换者。已经被判为 replaced 的那条是被换下来的，
    // 让它参与「谁更晚」会把新旧关系算反（它本身也可能是旧版本里较晚的那条）。
    if (status !== 'success') continue
    const key = songKeyOf(t)
    if (!key) continue
    const { at } = terminalTime(t, opts)
    if (!at) continue
    const id = String(t.id ?? t.clientId ?? '')
    if (!id) continue
    const prev = bySong.get(key)
    if (!prev || at > prev.at) bySong.set(key, { id, at, task: t })
  }

  const out = new Map()
  for (const t of list) {
    const status = String(t?.status || '').toLowerCase()
    // 被替换的只可能是「曾经成功过」的那条：失败任务没有文件可换。
    if (status !== 'success' && status !== 'replaced') continue
    const key = songKeyOf(t)
    const winner = key ? bySong.get(key) : null
    const id = String(t.id ?? t.clientId ?? '')
    if (!id || !winner || winner.id === id) continue
    const mine = terminalTime(t, opts).at
    if (!mine || winner.at <= mine) continue
    out.set(id, {
      byId: winner.id,
      byTitle: winner.task?.song?.name || winner.task?.name || '',
      at: winner.at,
    })
  }
  return out
}

/**
 * 紧凑的「最近概况」：成功 / 失败 / 替换各几条、最后一条终态是多久前。
 * 用**队列里已有的任务**算，不额外要接口。
 *
 * @param {Array<object>} tasks
 * @param {{now?: number, limit?: number}} [opts] limit = 只看最近 N 条终态（默认全部）
 * @returns {{success: number, failed: number, replaced: number,
 *            lastAt: number, lastAgeSec: number, lastStatus: string,
 *            lastReplacedAt: number, lastReplacedAgeSec: number, total: number,
 *            recent: Array<{id: string, status: string, at: number, ageSec: number}>,
 *            replacedIds: Map<string, {byId: string, byTitle: string, at: number}>}}
 */
export function latestOverview(tasks, opts = {}) {
  const now = positive(opts.now ?? Date.now())
  const limit = Number(opts.limit) > 0 ? Number(opts.limit) : 0
  const list = Array.isArray(tasks) ? tasks : []
  const replacedIds = replacementMap(list, { now })

  let success = 0
  let failed = 0
  let stopped = 0
  let replaced = 0
  let lastAt = 0
  let lastStatus = ''
  let lastReplacedAt = 0
  const recent = []

  for (const t of list) {
    const { at, status } = terminalTime(t, { now })
    if (!at) continue
    if (status === 'success') success += 1
    else if (status === 'failed') failed += 1
    else if (status === 'stopped') stopped += 1
    // 「替换」只有一个口径，绝不两处相加：
    //   · 后端已标 replaced 的任务 —— 本身就是一次替换；
    //   · 仍然写着 success、但同曲目里有更晚的成功任务 —— 按时间线算出的替换。
    // 两条都计入的写法会同一件事数两遍（前者往往正是后者里那个"被换下来的"）。
    const rep = replacedIds.get(String(t.id ?? t.clientId ?? ''))
    if (status === 'replaced') {
      replaced += 1
      if (at > lastReplacedAt) lastReplacedAt = at
    } else if (rep) {
      replaced += 1
      if (rep.at > lastReplacedAt) lastReplacedAt = rep.at
    }
    // 注：success 且同曲目有更晚成功者的那条，与后端标 replaced 的那条，
    // 说的是同一件「这首歌被换掉了」的事 —— 二选一（replaced ? A : rep ? B : 0），
    // 相加会把一次替换数成两次。
    if (at > lastAt) { lastAt = at; lastStatus = status }
    recent.push({ id: String(t.id ?? t.clientId ?? ''), status, at, ageSec: Math.max(0, Math.round((now - at) / 1000)) })
  }

  recent.sort((a, b) => b.at - a.at)
  const kept = limit ? recent.slice(0, limit) : recent

  return {
    success,
    failed,
    stopped,
    replaced,
    total: recent.length,
    lastAt,
    lastStatus,
    lastAgeSec: lastAt && now ? Math.max(0, Math.round((now - lastAt) / 1000)) : 0,
    lastReplacedAt,
    lastReplacedAgeSec: lastReplacedAt && now ? Math.max(0, Math.round((now - lastReplacedAt) / 1000)) : 0,
    recent: kept,
    replacedIds,
  }
}

/**
 * 自动下载记录（`auto-download/records`）里的「替换」时刻。
 *
 * 只有 `trigger=upgrade` 成功的记录才是替换：后台音质补强把盘上的有损换成无损
 * （见 pkg/intercept/upgrade_sweeper.go）。收藏 / 歌单 / 页面下载都是**新增**，
 * 不算替换 —— 把它们混进来，一条正常收藏就会被标成「替换」。
 *
 * 记录的 `at` 是 Unix 秒、且是**动作结束那一刻**（autolog.go 写入时机），
 * 本来就是权威时刻，这里只做秒 → 毫秒换算。
 *
 * @param {Array<{at?: number, ts?: number, trigger?: string, ok?: boolean}>} records
 * @param {{now?: number}} [opts]
 * @returns {{count: number, lastAt: number, lastAgeSec: number, bySong: Map<string, number>}}
 */
export function upgradeReplacements(records, opts = {}) {
  const now = positive(opts.now ?? Date.now())
  const list = Array.isArray(records) ? records : []
  let count = 0
  let lastAt = 0
  const bySong = new Map()
  for (const r of list) {
    const trigger = String(r?.trigger || '').toLowerCase()
    if (trigger !== 'upgrade') continue
    if (r?.ok === false) continue
    const at = positive(tsOf(r.ts ?? r.at))
    if (!at) continue
    if (now && at > now + 5 * 60 * 1000) continue
    count += 1
    if (at > lastAt) lastAt = at
    const key = 's:' + String(r.artist || '').trim().toLowerCase() + '|' + String(r.title || '').trim().toLowerCase()
    const prev = bySong.get(key) || 0
    if (at > prev) bySong.set(key, at)
  }
  return {
    count,
    lastAt,
    lastAgeSec: lastAt && now ? Math.max(0, Math.round((now - lastAt) / 1000)) : 0,
    bySong,
  }
}

/**
 * 任务行上那枚「多久前」的短文案：`成功 3 分钟前` / `失败 2 小时前`。
 *
 * 只有终态才有；不是拿不到时刻就沉默 —— 沉默的行看起来和「还没到时间」一样，
 * 用户会以为界面坏了。拿不到时刻时返回带状态的空时间（`失败`），由调用方决定
 * 要不要显示。`约` 前缀表示按「提交时间」估的（见 terminalTime 的 exact）。
 */
export function terminalAgeText(task, opts = {}) {
  const now = positive(opts.now ?? Date.now())
  const { at, status, exact } = terminalTime(task, { now })
  const label = { success: '成功', failed: '失败', stopped: '已停止', replaced: '已替换' }[status] || ''
  if (!label) return ''
  if (!at) return label
  const rel = fmtRelativeTime(at, now)
  return rel ? `${label} ${exact ? '' : '约'}${rel}` : label
}

/**
 * 替换发生的时刻文案：`已被新版替换 · 5 分钟前`。
 * @param {{at?: number, byTitle?: string}|null} rep replacementMap 里的一条
 */
export function replacementAgeText(rep, opts = {}) {
  const now = positive(opts.now ?? Date.now())
  const at = positive(rep?.at)
  if (!at) return ''
  const rel = fmtRelativeTime(at, now)
  return rel ? `已被新版替换 · ${rel}` : '已被新版替换'
}

/**
 * 「现在 / 历史」边界：只给**本页打开之后**才结束的任务算「多久前」。
 * 打开之前就结束的旧任务用绝对时间更诚实（「3 天前」比「刚刚」准，但这里
 * 要的是「刚刚发生了什么」，历史行不该冒出来抢注意）。
 */
export function endedSince(task, sinceMs, opts = {}) {
  const at = terminalTime(task, opts).at
  return !!at && at >= (positive(sinceMs) || 0)
}
