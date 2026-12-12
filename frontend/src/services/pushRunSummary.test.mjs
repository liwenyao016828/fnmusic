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

// 详情分组：实际改动 / 需要留意 / 手动调整 / 无效果 / 重复已存在 / 本次统计。
const groupOf = (view, key) => view.groups.find((g) => g.key === key)

test('详情把「实际改动」和「重复 / 已存在」分开，不再混在一起', () => {
  const view = summarizePushRun({
    ...run,
    result: {
      total: 40, matched: 30, added: 2, online_added: 3, expired: 1, already_present: 28,
      local_matched: 4, online: 12, pushed_total: 31,
    },
  })
  assert.deepEqual(groupOf(view, 'changes').lines, ['添加曲库歌曲 2 首', '添加在线歌曲 3 首', '移除过期 1 首'])
  assert.deepEqual(groupOf(view, 'existing').lines, ['已在歌单 28 首（无需重复添加）', '本地曲库已有 4 首（无需重新下载）'])
  assert.deepEqual(groupOf(view, 'facts').lines, ['源歌单 40 首', '匹配飞牛曲库 30 首', '以在线条目显示 12 首', '本任务已推送 31 首', '耗时 187 毫秒'])
  // 有改动就不该再出现「没有写入歌单」。
  assert.equal(groupOf(view, 'noop'), undefined)
  // 旧字段照旧可用（ActivityView / 旧渲染都依赖它）。
  assert.ok(view.details.includes('已在歌单 28 首'))
  assert.ok(view.details.includes('耗时 187 毫秒'))
})

test('详情把「无效果」与「实际改动」区分开：没有写入时明说', () => {
  const unchanged = summarizePushRun({ ...run, result: { total: 99, matched: 32, already_present: 32, skipped_manual: 2, online: 67 } })
  assert.equal(unchanged.summary, '曲目无变化')
  assert.equal(groupOf(unchanged, 'changes'), undefined)
  assert.deepEqual(groupOf(unchanged, 'noop').lines, ['本次没有向歌单写入任何曲目'])
  // 已在歌单（含重复）单独成组，不和「无效果」混。
  assert.deepEqual(groupOf(unchanged, 'existing').lines, ['已在歌单 30 首（无需重复添加）'])
  // 手动删过的歌：单独成组，并保留曲名。
  const manual = summarizePushRun({
    ...run,
    result: { total: 10, matched: 6, already_present: 6, skipped_manual: 2, manual_removed: 2, manual_removed_titles: ['甲', '乙'], revived: 1, revived_titles: ['丙'] },
  })
  assert.deepEqual(groupOf(manual, 'manual').lines, [
    '跳过已手动移除 2 首（按你的选择不再加回）',
    '识别到你手动删除 2 首（以后不会再自动加回）',
    '你自己加回 1 首（已恢复自动加回）',
  ])
  assert.deepEqual(groupOf(manual, 'manual').entries, [
    { title: '甲', detail: '你手动删除' },
    { title: '乙', detail: '你手动删除' },
    { title: '丙', detail: '你手动加回' },
  ])
})

test('详情把「需要留意」的警告与未匹配曲目列清楚', () => {
  const missing = [
    { name: '在线歌曲', online: true },
    { name: '没有的歌', artist: '歌手', reason: '飞牛曲库和本地曲库都没有这首歌' },
    { name: '另一个版本', artist: '歌手', source: 'local_version_diff', reason: '本地曲库里有一版，但时长差得多', local_path: '/music/另一个版本.flac', local_duration: 300, source_duration: 240 },
  ]
  const view = summarizePushRun({ ...run, result: { missing, online_warning: '在线条目写入失败' } })
  const attention = groupOf(view, 'attention')
  assert.equal(attention.tone, 'warn')
  assert.deepEqual(attention.lines, ['在线条目 · 在线条目写入失败'])
  assert.deepEqual(attention.entries, [
    { title: '没有的歌', detail: '歌手 · 飞牛曲库和本地曲库都没有这首歌' },
    { title: '另一个版本', detail: '歌手 · 本地是另一个版本（本地 300 秒 / 这首 240 秒） · 本地文件 另一个版本.flac' },
  ])
  // 未匹配超过 5 首时折成一行，避免详情面板被刷屏。
  const many = summarizePushRun({
    ...run,
    result: { missing: Array.from({ length: 7 }, (_, i) => ({ name: `歌 ${i}` })) },
  })
  assert.equal(groupOf(many, 'attention').entries.length, 5)
  assert.equal(groupOf(many, 'attention').more, '另有 2 首未匹配')
})

test('旧记录和预览记录不硬塞分组，详情按钮按需出现', () => {
  const legacy = summarizePushRun(run)
  assert.equal(legacy.summary, '旧记录未保存同步结果')
  assert.deepEqual(legacy.groups, [])
  assert.equal(legacy.hasDetails, false)
  const preview = summarizePushRun({ ...run, result: { dry_run: true, total: 12, matched: 0, added: 4, online_added: 2 } })
  assert.equal(preview.summary, '仅预览，未写入歌单')
  assert.equal(groupOf(preview, 'changes'), undefined)
  assert.deepEqual(groupOf(preview, 'noop').lines, ['仅预览，未写入歌单'])
  assert.ok(preview.hasDetails)
})
