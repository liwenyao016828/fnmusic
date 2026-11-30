import assert from 'node:assert/strict'
import test from 'node:test'
import { pushRunTime, summarizePushRun } from './pushRunSummary.js'

process.env.TZ = 'Asia/Shanghai'

const run = { id: 7, task_id: 't7', task_name: '每日推荐', status: 'success', trigger: 'schedule', duration_ms: 187 }

test('同步历史把后端的 Unix 秒按浏览器时区显示，时间跨日也正确', () => {
  const instant = '2026-11-26T16:30:05.000Z'
  assert.deepEqual(pushRunTime(Date.parse(instant) / 1000), {
    text: '2026-11-27 00:30', exact: '2026-11-27 00:30:05', datetime: instant,
  })
  assert.equal(pushRunTime(0).text, '时间未知')
  assert.equal(pushRunTime('not-a-date').text, '时间未知')
})

test('同步历史区分新增曲库歌曲、在线歌曲、过期移除和已有曲目', () => {
  const unchanged = summarizePushRun({
    ...run, result: { total: 99, matched: 32, added: 0, already_present: 32, skipped_manual: 2, online: 67 },
  })
  assert.equal(unchanged.summary, '曲目无变化')
  assert.equal(unchanged.trigger, '定时执行')
  assert.ok(unchanged.details.includes('已在歌单 30 首'))
  assert.ok(unchanged.details.includes('跳过已手动移除 2 首'))
  const changed = summarizePushRun({ ...run, result: { added: 2, online_added: 3, expired: 1 } })
  assert.equal(changed.summary, '添加曲库歌曲 2 首 · 添加在线歌曲 3 首 · 移除过期 1 首')
  const preview = summarizePushRun({ ...run, result: { dry_run: true, added: 2, online_added: 3 } })
  assert.equal(preview.summary, '仅预览，未写入歌单')
  assert.equal(summarizePushRun(run).summary, '旧记录未保存同步结果')
})

test('同步历史区分真实未匹配、正常在线回退和写入警告', () => {
  const online = { name: '在线歌曲', online: true }
  const unmatched = { name: '未匹配歌曲', artist: '歌手', reason: '版本不同' }
  const result = { missing: [online], online_added: 1 }
  assert.equal(summarizePushRun({ ...run, result }).attention, false)
  const warning = summarizePushRun({ ...run, result: { ...result, online_warning: '在线条目写入失败' } })
  assert.equal(warning.status, '有警告')
  assert.deepEqual(warning.warnings, ['在线条目 · 在线条目写入失败'])
  assert.equal(warning.attention, true)
  const partial = summarizePushRun({ ...run, result: { missing: [online, unmatched] } })
  assert.equal(partial.status, '有未匹配')
  assert.equal(partial.attention, true)
  assert.equal(partial.summary, '曲目无变化 · 未匹配 1 首')
  assert.deepEqual(partial.unmatched, [unmatched])
})

test('同步历史的连接问题跳到相应入口，其他错误保留原始原因', () => {
  const failed = { ...run, status: 'failed', trigger: 'manual' }
  const fnos = summarizePushRun({ ...failed, error: '飞牛音乐不可用：未找到可用登录令牌或音乐服务未运行' })
  assert.equal(fnos.id, '7')
  assert.equal(fnos.status, '失败')
  assert.deepEqual(fnos.action, { view: 'accounts', label: '检查飞牛连接' })
  const source = summarizePushRun({ ...failed, error: '拉取源歌单失败: 尚未连接 QQ 音乐账号，请先扫码登录' })
  assert.deepEqual(source.action, { view: 'search', segment: 'discover', label: '检查平台登录' })
  const other = summarizePushRun({ ...failed, error: '读取目标歌单失败' })
  assert.equal(other.action, null)
  assert.equal(other.summary, '读取目标歌单失败')
})
