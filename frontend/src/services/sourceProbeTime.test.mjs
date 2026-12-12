/**
 * 音源自动测速「最近一轮」与成绩单窗口（2026-12-11 用户：音源自动测速的最近时间
 * 与数量误导）——
 *   1. 服务端在 NAS 上跑，墙钟是 UTC；直显 `last_run_at` 会写成「8 小时前才跑过」；
 *   2. 成绩单窗口其实是「最近一个有记录的那天」，标题却写「今天」，加上「成功 2、
 *      失败 3」这种一轮计数，看起来像「今天只测了 5 次」。
 *
 * 这里守的是接线：有是否带时区的取舍、UTC 与上海两套时钟下的文案，以及刷新行为。
 * SourceManager.vue 里是纯接线，用文本钉子保证它不被改回去。
 */
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

import { fmtRelativeTime, fmtLocalDateTime } from './logTime.js'

const here = dirname(fileURLToPath(import.meta.url))
const sourceManager = readFileSync(join(here, '../components/SourceManager.vue'), 'utf8')

// 与服务端 autoProbeRound.At 同一时刻：NAS UTC 2026-12-11 08:47:30
const ROUND_MS = Date.parse('2026-12-11T08:47:30Z')

test('相对时间只有这几种写法，不会出现「8 小时前才跑过」那种误导', () => {
  const now = ROUND_MS + 2 * 3600 * 1000
  assert.equal(fmtRelativeTime(ROUND_MS, now), '2 小时前')
  // 2 小时 10 分仍是「2 小时前」（不需要「刚刚/几分钟前」以外的粒度）
  assert.equal(fmtRelativeTime(ROUND_MS, now + 600 * 1000), '2 小时前')
  assert.equal(fmtRelativeTime(ROUND_MS, ROUND_MS + 30 * 1000), '刚刚')
  // 服务端时钟比浏览器快一点时不至于写成「-1 分钟前」
  assert.equal(fmtRelativeTime(ROUND_MS, ROUND_MS - 5 * 60 * 1000), '5 分钟后')
})

test('秒级 epoch 与毫秒级 epoch 都能算（统一交给 tsOf）', () => {
  const now = ROUND_MS + 3600 * 1000
  assert.equal(fmtRelativeTime(Math.floor(ROUND_MS / 1000), now), '1 小时前')
})

test('UTC 与 Asia/Shanghai 两个时钟下，绝对时间都按浏览器本地显示', () => {
  // 不写死偏移：两种 TZ 跑同一份断言，结果由运行环境的 TZ 决定，
  // 但都必须是 fmtLocalDateTime（浏览器本地），而不是服务端墙钟 08:47:30。
  const local = fmtLocalDateTime(ROUND_MS)
  const tz = process.env.TZ || Intl.DateTimeFormat().resolvedOptions().timeZone
  if (tz === 'Asia/Shanghai') {
    assert.equal(local, '2026-12-11 16:47:30', '上海应显示 16:47:30')
  } else if (tz === 'UTC' || tz === 'Etc/UTC') {
    assert.equal(local, '2026-12-11 08:47:30', 'UTC 机器上本地时间就是 UTC 墙钟')
  } else {
    assert.match(local, /^2026-12-1[01] \d{2}:47:30$/)
  }
})

test('成绩单文案：不是今天的桶就直说日期，不说「今天」', () => {
  // 标题/按钮不再写「今日」「今天」，避免把「最近有记录的那天」说成今天
  assert.ok(!/套用今日前/.test(sourceManager), '「套用今日前 N 个」会误导，应改成不带「今日」的说法')
  assert.ok(sourceManager.includes('按最新有记录日期的排名'), '套用按钮的说明应写「最新有记录日期」')
  assert.ok(sourceManager.includes('最近有记录的日期'), '窗口文案应能在桶不是今天时说「最近有记录的日期」')
  assert.ok(sourceManager.includes('统计日期'), '桶就是今天时应说「统计日期」')
})

test('服务端时钟与浏览器时钟分开标注', () => {
  // 老后端只有墙钟字符串 → 必须标「服务端时间」，不能当本地时间显示
  assert.ok(sourceManager.includes('（服务端时间）'), '老后端的墙钟字段要标明是服务端时间')
  // 新后端带 last_run_at_ms → 用浏览器本地时间，并把完整时间放进 title
  assert.ok(sourceManager.includes('fmtRelativeTime('), '应走现有的相对时间工具')
  assert.ok(sourceManager.includes('fmtLocalDateTime('), '完整本地时间应放在 title 里')
  assert.ok(sourceManager.includes('last_run_at_ms'), '应优先用毫秒时间戳字段')
  assert.ok(sourceManager.includes('last_run_at'), '老字段仍要兼容')
})

test('一轮计数带单位，不会被读成「今天只测了 5 次」', () => {
  assert.ok(sourceManager.includes('个音源'), '应写「共测速 N 个音源」')
  assert.ok(sourceManager.includes('成功 ') && sourceManager.includes('失败 '), '应分开报成功/失败')
  assert.ok(!/最近一次 \$\{[^}]*last_run_at[^}]*\}：成功/.test(sourceManager), '不能直接把 UTC 墙钟拼进「最近一次」')
})

test('刷新：手动刷新 + 回到页面/每分钟自动刷新，且离开页面时停掉', () => {
  assert.ok(sourceManager.includes('visibilitychange'), '回到页面应刷新（服务端一轮可能刚跑完）')
  assert.ok(sourceManager.includes('dailyStatsTimer'), '成绩单应有定时刷新')
  assert.ok(sourceManager.includes('dailyStatsRequest'), '并发刷新要有序号防护，避免旧响应覆盖新响应')
  assert.ok(sourceManager.includes('loadDailyConfig().then(loadDailyStats)'), '应先读配置再读成绩单（重排钟点要一致）')
})

test('空态不冒充「没有数据」：读不到时说明读不到', () => {
  assert.ok(sourceManager.includes('dailyStatsEmptyText'), '空态文案应是状态，不是写死的「今天没有记录」')
  assert.ok(sourceManager.includes('暂时无法读取成绩单'), '读失败要说读失败')
})
