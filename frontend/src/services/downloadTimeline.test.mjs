/**
 * downloadTimeline 的回归测试（请求 #3：下载页讲清「成功 / 失败 / 替换」各是多久前）。
 *
 * 跑法：
 *   cd frontend && node --test src/services/downloadTimeline.test.mjs
 *
 * 守的判据：
 *
 *   1. **终态时刻必须是后端的 updatedAt**，不是提交时间 addedAt。
 *      这是用户报过的真事：11:00 提交、11:40 才失败，界面写「11:00 前」等于在说提交时刻。
 *   2. 替换只认「同曲目/同路径里更晚成功的那条」，失败任务不替换任何人。
 *   3. 自动下载记录里只有 trigger=upgrade 才算替换；收藏 / 歌单是新增。
 *   4. 未来时间（时钟漂移）不拿来做相对文案，免得出现「-3 分钟前」。
 *   5. 纯函数、无 Vue 依赖：node 里直跑。
 */
import assert from 'node:assert/strict'
import test from 'node:test'

import {
  TIME_SOURCE,
  terminalTime,
  terminalAgeSec,
  replacementMap,
  latestOverview,
  upgradeReplacements,
  terminalAgeText,
  replacementAgeText,
  endedSince,
} from './downloadTimeline.js'

const NOW = Date.UTC(2026, 11, 11, 12, 0, 0) // 2026-12-11 12:00:00Z 当作「现在」
const MIN = 60 * 1000

/** ISO 字符串形式的后端 item（真接口就是这么给的）。 */
function task(over = {}) {
  return {
    id: 't1',
    status: 'success',
    song: { name: '晴天', singer: '周杰伦' },
    addedAt: new Date(NOW - 40 * MIN).toISOString(),
    updatedAt: new Date(NOW - 3 * MIN).toISOString(),
    ...over,
  }
}

test('终态时刻取 updatedAt，而不是提交时间 addedAt', () => {
  const t = task()
  const r = terminalTime(t, { now: NOW })
  assert.equal(r.at, NOW - 3 * MIN)
  assert.equal(r.source, TIME_SOURCE.UPDATED_AT)
  assert.equal(r.exact, true)
  assert.equal(terminalAgeSec(t, { now: NOW }), 180)
})

test('失败任务同样按 updatedAt 算「多久前失败」', () => {
  const t = task({ status: 'failed', updatedAt: new Date(NOW - 45 * MIN).toISOString() })
  assert.equal(terminalAgeSec(t, { now: NOW }), 45 * 60)
  assert.equal(terminalAgeText(t, { now: NOW }), '失败 45 分钟前')
})

test('没有 updatedAt 时退回 addedAt，并标 exact=false（界面加「约」）', () => {
  const t = { id: 'x', status: 'failed', addedAt: NOW - 10 * MIN }
  const r = terminalTime(t, { now: NOW })
  assert.equal(r.source, TIME_SOURCE.ADDED_AT)
  assert.equal(r.exact, false)
  assert.match(terminalAgeText(t, { now: NOW }), /^失败 约/)
})

test('snake_case 字段（后端原始 item）也认', () => {
  const t = { id: 'x', status: 'success', added_at: NOW - 40 * MIN, updated_at: NOW - 2 * MIN }
  assert.equal(terminalAgeSec(t, { now: NOW }), 120)
})

test('未到终态的任务没有时间线', () => {
  for (const status of ['pending', 'downloading', 'paused']) {
    const r = terminalTime(task({ status }), { now: NOW })
    assert.equal(r.at, 0)
    assert.equal(terminalAgeText(task({ status }), { now: NOW }), '')
  }
})

test('未来时间（时钟漂移）不当作有效时刻', () => {
  const t = task({ updatedAt: new Date(NOW + 60 * MIN).toISOString() })
  const r = terminalTime(t, { now: NOW })
  assert.notEqual(r.source, TIME_SOURCE.UPDATED_AT)
})

test('replaced 也是终态，能给出「已替换」文案', () => {
  const t = task({ status: 'replaced', updatedAt: new Date(NOW - 5 * MIN).toISOString() })
  assert.equal(terminalAgeSec(t, { now: NOW }), 300)
  assert.equal(terminalAgeText(t, { now: NOW }), '已替换 5 分钟前')
})

test('replacementMap：同曲目后成功的那条替换先成功的那条', () => {
  const older = task({ id: 'a', updatedAt: new Date(NOW - 50 * MIN).toISOString() })
  const newer = task({ id: 'b', updatedAt: new Date(NOW - 5 * MIN).toISOString() })
  const map = replacementMap([older, newer], { now: NOW })
  assert.deepEqual([...map.keys()], ['a'])
  assert.equal(map.get('a').byId, 'b')
  assert.equal(map.get('a').at, NOW - 5 * MIN)
})

test('replacementMap：失败的任务不替换任何人', () => {
  const ok = task({ id: 'a', updatedAt: new Date(NOW - 50 * MIN).toISOString() })
  const bad = task({ id: 'b', status: 'failed', updatedAt: new Date(NOW - 1 * MIN).toISOString() })
  assert.equal(replacementMap([ok, bad], { now: NOW }).size, 0)
})

test('replacementMap：不同歌曲互不替换', () => {
  const a = task({ id: 'a', song: { name: '晴天', singer: '周杰伦' } })
  const b = task({ id: 'b', song: { name: '七里香', singer: '周杰伦' } })
  assert.equal(replacementMap([a, b], { now: NOW }).size, 0)
})

test('replacementAgeText 讲「已被新版替换 · 多久前」', () => {
  const older = task({ id: 'a', updatedAt: new Date(NOW - 50 * MIN).toISOString() })
  const newer = task({ id: 'b', updatedAt: new Date(NOW - 5 * MIN).toISOString() })
  const rep = replacementMap([older, newer], { now: NOW }).get('a')
  assert.equal(replacementAgeText(rep, { now: NOW }), '已被新版替换 · 5 分钟前')
  assert.equal(replacementAgeText(null, { now: NOW }), '')
})

test('latestOverview：数出成功/失败/替换，并给出最近一次终态是多久前', () => {
  const list = [
    // 不同歌曲：同一首歌的两条成功在这里会被正确地判成「后者替换前者」，
    // 那是另一个用例的事，不要把两件事混进同一条断言。
    task({ id: 's1', song: { name: '晴天', singer: '周杰伦' }, updatedAt: new Date(NOW - 30 * MIN).toISOString() }),
    task({ id: 's2', song: { name: '搁浅', singer: '周杰伦' }, updatedAt: new Date(NOW - 20 * MIN).toISOString() }),
    task({ id: 'f1', status: 'failed', song: { name: '稻香', singer: '周杰伦' }, updatedAt: new Date(NOW - 2 * MIN).toISOString() }),
    task({ id: 'r1', status: 'replaced', song: { name: '夜曲', singer: '周杰伦' }, updatedAt: new Date(NOW - 8 * MIN).toISOString() }),
  ]
  const o = latestOverview(list, { now: NOW })
  assert.equal(o.success, 2)
  assert.equal(o.failed, 1)
  assert.equal(o.replaced, 1)
  assert.equal(o.total, 4)
  assert.equal(o.lastStatus, 'failed')
  assert.equal(o.lastAgeSec, 120)
  assert.equal(o.lastReplacedAgeSec, 480)
  assert.equal(o.recent[0].id, 'f1')
})

test('latestOverview：limit 只留最近的几条', () => {
  const list = [
    task({ id: 'a', song: { name: '一', singer: 'X' }, updatedAt: new Date(NOW - 30 * MIN).toISOString() }),
    task({ id: 'b', song: { name: '二', singer: 'X' }, updatedAt: new Date(NOW - 2 * MIN).toISOString() }),
    task({ id: 'c', song: { name: '三', singer: 'X' }, updatedAt: new Date(NOW - 9 * MIN).toISOString() }),
  ]
  const o = latestOverview(list, { now: NOW, limit: 2 })
  assert.deepEqual(o.recent.map(r => r.id), ['b', 'c'])
  assert.equal(o.total, 3) // total 仍是全部终态数，limit 只影响 recent
})

test('upgradeReplacements：只有 trigger=upgrade 且在时间窗内的记录算替换', () => {
  const records = [
    { at: Math.floor((NOW - 5 * MIN) / 1000), trigger: 'upgrade', ok: true },
    { at: Math.floor((NOW - 60 * MIN) / 1000), trigger: 'favorite', ok: true },
    { at: Math.floor((NOW - 2 * 60 * MIN) / 1000), trigger: 'playlist', ok: true },
    { at: Math.floor((NOW - 90 * MIN) / 1000), trigger: 'upgrade', ok: false },
  ]
  const r = upgradeReplacements(records, { now: NOW })
  assert.equal(r.count, 1)
  assert.equal(r.lastAgeSec, 300)
})

test('upgradeReplacements：容忍坏数据与空输入', () => {
  assert.equal(upgradeReplacements(null).count, 0)
  assert.equal(upgradeReplacements([{ trigger: 'upgrade' }, {}]).count, 0)
})

test('endedSince：只认 since 之后结束的任务', () => {
  const since = NOW - 10 * MIN
  assert.equal(endedSince(task({ updatedAt: new Date(NOW - 5 * MIN).toISOString() }), since, { now: NOW }), true)
  assert.equal(endedSince(task({ updatedAt: new Date(NOW - 20 * MIN).toISOString() }), since, { now: NOW }), false)
})
