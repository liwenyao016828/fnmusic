import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const here = dirname(fileURLToPath(import.meta.url))
import { DEAD_STREAK, PROBE_SWEEP_INTERVAL_MS, SWEEP_BUDGET, chooseProbePlatform, isDeadByHistory, probeSuccessSummary, sweepPlan } from './probePlan.js'

const fail = n => Array.from({ length: n }, (_, i) => ({ ok: false, ms: 0, t: i }))
const ok = n => Array.from({ length: n }, (_, i) => ({ ok: true, ms: 120, t: i }))
const src = (...ids) => ids.map(id => ({ id, name: id }))

test('probeSuccessSummary：只按十个记录点算，8 绿 2 红就是 80% · 8/10', () => {
  assert.deepEqual(probeSuccessSummary([...ok(8), ...fail(2)]), { success: 8, total: 10, rateText: '测速 80% · 8/10' })
  assert.deepEqual(probeSuccessSummary([...ok(8), ...fail(2), ...ok(3)]), { success: 8, total: 10, rateText: '测速 80% · 8/10' })
  assert.equal(probeSuccessSummary([]).rateText, '尚无测速记录')
})

test('chooseProbePlatform：优先当前平台，不支持才回退且排除 mg/local', () => {
  assert.equal(chooseProbePlatform(['kw', 'wy', 'tx'], 'wy'), 'wy')
  assert.equal(chooseProbePlatform(['kw', 'wy', 'tx'], 'tx'), 'tx')
  assert.equal(chooseProbePlatform(['kw', 'wy'], 'tx'), 'kw')
  assert.equal(chooseProbePlatform(['mg', 'local', 'kw'], 'wy'), 'kw')
  assert.equal(chooseProbePlatform([], 'wy'), '')
})

test('isDeadByHistory：不足 DEAD_STREAK 条一律不算失效', () => {
  assert.equal(DEAD_STREAK, 3)
  assert.equal(isDeadByHistory({ a: [] }, 'a'), false)
  assert.equal(isDeadByHistory({ a: fail(1) }, 'a'), false)
  assert.equal(isDeadByHistory({ a: fail(2) }, 'a'), false)
  assert.equal(isDeadByHistory({}, 'a'), false)
  assert.equal(isDeadByHistory({}, ''), false)
})

test('isDeadByHistory：最近 DEAD_STREAK 次全失败才算', () => {
  assert.equal(isDeadByHistory({ a: fail(3) }, 'a'), true)
  assert.equal(isDeadByHistory({ a: fail(10) }, 'a'), true)
  // 最近 3 条里有一次成功 = 上游还活着，不能判死
  assert.equal(isDeadByHistory({ a: [...fail(2), { ok: true, ms: 90, t: 9 }] }, 'a'), false)
  // 只看最近 3 条：更早的失败不该拖累它
  assert.equal(isDeadByHistory({ a: [...fail(5), ...ok(1)] }, 'a'), false)
  // 最近的 3 条是失败，但之前是成功 —— 那是刚挂的，仍算熔断
  assert.equal(isDeadByHistory({ a: [...ok(2), ...fail(3)] }, 'a'), true)
})

test('sweepPlan：所有音源都参加轮转（池内在前，池外有记录的其次，没测过的最后）', () => {
  const plan = sweepPlan({
    sources: src('pool1', 'pool2', 'old1', 'new1'),
    activeIds: ['pool1', 'pool2'],
    history: { old1: ok(4) }, // 池外、有记录 → 照样要测（每日排名要可比样本）
    budget: 10,
  })
  assert.deepEqual(plan.ids, ['pool1', 'pool2', 'old1', 'new1'])
  assert.equal(plan.total, 4)
  assert.equal(plan.skipped, 0) // 现在没有「跳过」这一说了：全部参加轮转
})

test('sweepPlan：已熔断的源也继续参加轮转（好起来要能被排名重新看见）', () => {
  const plan = sweepPlan({
    sources: src('dead1', 'deadInPool'),
    activeIds: ['deadInPool'],
    history: { dead1: fail(3), deadInPool: fail(3) },
    budget: 10,
  })
  assert.deepEqual(plan.ids, ['deadInPool', 'dead1'])
})

test('sweepPlan：单轮受预算约束，游标轮转让下一轮接着走', () => {
  const all = Array.from({ length: 10 }, (_, i) => `s${i}`)
  const sources = src(...all)
  const first = sweepPlan({ sources, budget: 6 })
  assert.equal(first.ids.length, 6)
  assert.deepEqual(first.ids, all.slice(0, 6))
  assert.equal(first.nextCursor, 6)

  const second = sweepPlan({ sources, budget: 6, cursor: first.nextCursor })
  assert.deepEqual(second.ids, ['s6', 's7', 's8', 's9', 's0', 's1'])
  assert.equal(second.nextCursor, 2)

  const third = sweepPlan({ sources, budget: 6, cursor: second.nextCursor })
  assert.deepEqual(third.ids, ['s2', 's3', 's4', 's5', 's6', 's7'])
})

test('sweepPlan：连转多轮能覆盖全部候选，不重不漏', () => {
  const all = Array.from({ length: 7 }, (_, i) => `s${i}`)
  const seen = new Set()
  let cursor = 0
  for (let round = 0; round < 7; round++) {
    const p = sweepPlan({ sources: src(...all), budget: 1, cursor })
    p.ids.forEach(id => seen.add(id))
    cursor = p.nextCursor
  }
  assert.equal(seen.size, all.length)
})

test('sweepPlan：cursor 是按旧候选长度算的也不炸，取模后仍合法', () => {
  const p = sweepPlan({ sources: src('a', 'b'), budget: 1, cursor: 99 })
  assert.equal(p.ids.length, 1)
  assert.ok(['a', 'b'].includes(p.ids[0]))
  assert.ok(p.nextCursor >= 0 && p.nextCursor < 2)
  // 负数 / NaN / 小数都不该把它带出界
  for (const cursor of [-5, NaN, 2.7, undefined]) {
    const q = sweepPlan({ sources: src('a', 'b', 'c'), budget: 2, cursor })
    assert.equal(q.ids.length, 2)
    assert.ok(q.nextCursor >= 0 && q.nextCursor < 3)
  }
})

test('sweepPlan：没有音源时返回空计划（池外有记录也不再被跳过）', () => {
  assert.deepEqual(sweepPlan({}).ids, [])
  const p = sweepPlan({ sources: src('a'), activeIds: [], history: { a: ok(1) } })
  assert.deepEqual(p.ids, ['a'])
  assert.equal(p.total, 1)
})

test('sweepPlan：脏数据（字符串 id、缺 id、空列表）不抛异常', () => {
  const p = sweepPlan({ sources: ['s1', { name: '无 id' }, null, 's1'], activeIds: null, history: null, budget: 5 })
  assert.deepEqual(p.ids, ['s1', 's1'])
  assert.deepEqual(sweepPlan({ sources: null, activeIds: undefined, history: undefined }).ids, [])
})

test('sweepPlan：预算至少为 1（0 / 负数也不该让后台整轮空转）', () => {
  assert.equal(sweepPlan({ sources: src('a', 'b'), budget: 0 }).ids.length, 1)
  assert.equal(sweepPlan({ sources: src('a', 'b'), budget: -3 }).ids.length, 1)
  assert.equal(SWEEP_BUDGET, 6)
})

// 2026-12-02 用户要求：后台巡检从 5 分钟改成 1 小时（一次巡检 = 一次真实取链，
// 会消耗脚本背后「每日 N 次」计费的接口），并加一个开关。
test('巡检间隔：1 小时（不是 5 分钟）', () => {
  assert.equal(PROBE_SWEEP_INTERVAL_MS, 60 * 60 * 1000)
  // 别有人改回 5 分钟 —— 那是一天 1700 多次调用
  assert.notEqual(PROBE_SWEEP_INTERVAL_MS, 5 * 60 * 1000)
})

// 巡检开关的接线是「源码约定」而不是纯函数：开关状态存在偏好里、
// autoProbeSweep 第一行就认它、开关关着时不挂定时器。
test('巡检开关：偏好键、巡检入口、定时器三处都认开关', () => {
  const vue = readFileSync(join(here, '../components/SourceManager.vue'), 'utf8')
  assert.ok(vue.includes("source_probe_sweep_enabled"), '应使用偏好键 source_probe_sweep_enabled')
  assert.ok(vue.includes('if (!probeSweepEnabled.value) return'), 'autoProbeSweep 应先认开关')
  assert.ok(vue.includes('if (!probeSweepEnabled.value) return\n  autoProbeTimer'), '开关关着时不挂定时器')
  assert.ok(vue.includes('toggleProbeSweep'), '应有 toggleProbeSweep 开关处理')
})
