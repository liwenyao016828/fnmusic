/**
 * 后台巡检的**选源计划**：每一轮到底该探哪几个音源。
 *
 * 巡检间隔见 `PROBE_SWEEP_INTERVAL_MS`（1 小时）—— 为什么从 5 分钟拉长：
 * 一次巡检 = 一次**真实取链**，脚本背后按次数计费的接口会被消耗；
 * 5 分钟一轮、每轮 6 个源，一天就是 1700 多次调用，而巡检只是「标出坏源」。
 *
 * 为什么需要它（实测 2026-09-30，29 个音源的压测）：
 * 旧实现是「把 sources 全量串行探一遍」，于是
 *   · 一个「注册了 handler 但永不 send('inited')」的源，单次探测要吃满
 *     3 × (waitInited 5s + 退避 0.7s) ≈ 17s，全量轮询直接卡在「检测中 0/29」半分钟；
 *   · 一轮全量 = 29 次真实取链 + 1.8s 主线程阻塞，而且**每小时重来一次**；
 *   · 音源越多，后台越接近「永远在探」，叠加播放动画/解码就是用户说的「很卡」。
 *
 * 选源口径（2026-12-02 改）：**所有音源都参加轮转**，池内池外一视同仁。
 *
 * 为什么不再「池外有记录就跳过」：每日排名（`/api/sources/probe/stats` + 每日重排）
 * 要靠成功率把好源推上来。如果池外永不探测，它们的成绩永远停在「上次测的时候」——
 * 排名就会锁死在当前前五上（自锁），新导入的好源、被挤出去但恢复了的源都翻不了身。
 * 代价是池外源也每小时被敲一次（一轮 6 个、环形轮转，源越多单源越稀），
 * 换来的是「排名对所有源可比」。真不想消耗用量，关掉巡检开关即可。
 *
 * 再加一个**每轮预算 + 游标轮转**：单轮最多探 `budget` 个，下一轮从上次停下的地方接着走。
 * 于是不管导入多少音源，单轮工作量恒定，不会出现「越用越卡」。
 */

/** 每轮后台巡检最多探几个源（启用池 + 待补记录，合起来不超过这个数） */
export const SWEEP_BUDGET = 6

/**
 * 后台巡检的间隔（毫秒）。
 *
 * 2026-12-02 用户要求：从 5 分钟改成 1 小时，并加开关（省音源的调用次数）。
 * 唯一出处 —— 组件只从这里读，别在组件里另写一个 5 分钟。
 */
export const PROBE_SWEEP_INTERVAL_MS = 60 * 60 * 1000

/** 连续失败几次算熔断。**唯一出处**：「清理失效音源」的判据也读这里，别改单边。 */
export const DEAD_STREAK = 3

/**
 * 该音源是否已被测速记录判定为失效：最近 `streak` 次**全部失败**。
 * 不足 `streak` 条一律不算 —— 单次失败可能只是上游抖一下，按单次判死会把还能用的源清掉。
 */
/**
 * 测速成功率只认记录条本身：最近 10 条里成功几条就是百分之几。
 * 不要混入 sourceHealth 的累计成功/失败数，否则它和下方十个记录点会对不上。
 */
export function probeSuccessSummary(list = []) {
  const rows = Array.isArray(list) ? list.slice(-10) : []
  const success = rows.filter((r) => r && r.ok).length
  return {
    success,
    total: rows.length,
    rateText: rows.length ? `测速 ${Math.round(success * 100 / rows.length)}% · ${success}/${rows.length}` : '尚无测速记录',
  }
}

/**
 * 优先测用户正在浏览的平台；音源不支持时明确退回它声明的第一个平台。
 * 不把当前平台硬塞给不支持它的脚本，也不再用「列表第一个」冒充当前平台测速。
 */
export function chooseProbePlatform(platforms = [], preferred = '') {
  const usable = [...new Set((platforms || []).filter((p) => p && p !== 'mg' && p !== 'local'))]
  return usable.includes(preferred) ? preferred : (usable[0] || '')
}

export function isDeadByHistory(history = {}, id, streak = DEAD_STREAK) {
  const list = (history || {})[id] || []
  if (list.length < streak) return false
  return list.slice(-streak).every(r => !r.ok)
}

/** 该音源是否已有测速记录（有记录 = 卡片上已有记录点，不需要再"补一次"） */
function hasHistory(history, id) {
  const list = (history || {})[id]
  return Array.isArray(list) && list.length > 0
}

/**
 * 算出一轮巡检该探哪些源。
 *
 * @param {object}   o
 * @param {Array}    o.sources   音源列表（对象数组取 `.id`，也容忍直接给字符串 id）
 * @param {string[]} o.activeIds 启用池（有序，服务端返回的 active_source_ids）
 * @param {object}   o.history   测速记录 { [id]: [{ ok, ms, t }] }
 * @param {number}   o.cursor    上一轮停下的位置（本轮从这个下标继续，环形轮转）
 * @param {number}   o.budget    本轮最多探几个
 * @returns {{ ids: string[], nextCursor: number, total: number, skipped: number }}
 *          `total` = 候选总数，`skipped` = 被跳过的音源数（想解释「为什么没全探」时用）
 */
export function sweepPlan({
  sources = [],
  activeIds = [],
  history = {},
  cursor = 0,
  budget = SWEEP_BUDGET,
} = {}) {
  // 池内优先排在前面（它们直接决定「现在能不能播」），池外跟在后面继续轮转 ——
  // 但**都在候选里**：没有可比样本就没法排名（见上面的口径说明）。
  const pool = new Set(activeIds || [])
  const inPool = []
  const outside = []

  for (const s of sources || []) {
    const id = typeof s === 'string' ? s : s && s.id
    if (!id) continue
    if (pool.has(id)) inPool.push(id)
    else outside.push(id)
  }
  // 池外有记录的排在池外没记录的前面：它们已经有一份成绩，
  // 再测一次立刻就能更新排名；从没测过的补一次只是点亮卡片。
  const fresh = outside.filter((id) => !hasHistory(history, id))
  const known = outside.filter((id) => hasHistory(history, id))
  const candidates = [...inPool, ...known, ...fresh]

  const total = candidates.length
  const skipped = (sources || []).length - total
  if (!total) return { ids: [], nextCursor: 0, total: 0, skipped }

  const size = Math.max(1, Math.floor(budget) || 1)
  // cursor 可能是按旧的候选长度算出来的，取模保证永远落在合法下标上
  const start = ((Math.floor(cursor) || 0) % total + total) % total
  const take = Math.min(size, total)
  const ids = []
  for (let i = 0; i < take; i++) ids.push(candidates[(start + i) % total])

  return { ids, nextCursor: (start + take) % total, total, skipped }
}
