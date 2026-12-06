import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

// 每日成绩单（2026-12-02 用户：每天每小时测试一次，记录每天成功率最高的 5 个，
// 增加梯度位置排序，每日自动启动前 5 个音源，每日排序）。
//
// 这里是**接线**层面的钉子：真正的算法在服务端（pkg/sources/probestat.go，
// 有 Go 单测），前端要保证三件事不被改掉：
//   1. 测速结果真的上报（否则服务端账本是空的，排名永远是空的）；
//   2. 勾选能整批换成前几名（否则只能一个个 setActive，顺序会乱）；
//   3. 开关写的是服务端配置键（否则重排循环读不到用户的意愿）。

const here = dirname(fileURLToPath(import.meta.url))
const read = (rel) => readFileSync(join(here, rel), 'utf8')

const sourceManager = read('../components/SourceManager.vue')
const client = read('../api/client.js')

test('client：整批写启用池 / 上报成绩 / 读成绩单三个接口都在', () => {
  assert.ok(client.includes("api.post('/sources/pool', { ids })"), 'setPool 应整批提交 ids')
  assert.ok(client.includes("api.post('/sources/probe/report', { items }"), 'reportProbe 应提交 items')
  assert.ok(client.includes("api.get('/sources/probe/stats'"), 'probeStats 应读成绩单')
})

test('测速结果会上报服务端，并按源合批（不逐条打请求）', () => {
  assert.ok(sourceManager.includes('reportProbeToServer(id, !!ok)'), 'recordProbe 里必须接上上报')
  assert.ok(sourceManager.includes('pendingProbeReports'), '应有待上报队列')
  assert.ok(sourceManager.includes('SourcesAPI.reportProbe(items)'), '应把合并后的 items 发出去')
  assert.ok(sourceManager.includes('loadDailyStats()'), '上报成功后应刷新成绩单')
})

test('「套用前几名」走整批接口，并以服务端返回的池为准', () => {
  assert.ok(sourceManager.includes('SourcesAPI.setPool(ids)'), '必须用 setPool，不能用五次 setActive')
  assert.ok(sourceManager.includes('active_source_ids'), '应以服务端返回的池刷新本地')
})

test('开关写的是服务端配置键 source_daily_top（不是本地偏好）', () => {
  assert.ok(sourceManager.includes('source_daily_top: next'), '应写服务端配置')
  assert.ok(sourceManager.includes('source_daily_top_n'), '应读前几名配置')
  assert.ok(sourceManager.includes('source_daily_top_at'), '应读几点重排配置')
})

test('巡检覆盖所有音源（排名要可比，池外也测）', () => {
  const plan = read('./probePlan.js')
  assert.ok(plan.includes('所有音源都参加轮转'), '口径说明应写明改了')
  assert.ok(!plan.includes('!pool.has(id) && hasHistory(history, id)'), '池外有记录就跳过的老逻辑应已删除')
})
