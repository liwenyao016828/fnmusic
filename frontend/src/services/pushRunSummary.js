import { fmtLocalDateTime, tsOf } from './logTime.js'

const warningLabels = {
  scan_warning: '曲库扫描',
  cover_warning: '封面更新',
  prune_warning: '过期清理',
  online_warning: '在线条目',
}

// 详情里逐条最多列出几条未匹配，其余折成一行「另有 N 首」。
const UNMATCHED_PREVIEW = 5

export function pushRunTime(value) {
  // Run.started_at 是 Unix 秒。先解析绝对时刻，再按浏览器时区显示。
  const date = new Date(tsOf(value))
  if (!date.getTime()) return { text: '时间未知', exact: '', datetime: '' }
  const exact = fmtLocalDateTime(date)
  return { text: exact.slice(0, 16), exact, datetime: date.toISOString() }
}

function formatDuration(value) {
  if (!Number.isFinite(value) || value < 0) return ''
  if (value < 1000) return `${value} 毫秒`
  if (value < 60000) return `${(value / 1000).toFixed(1)} 秒`
  return `${Math.floor(value / 60000)} 分 ${Math.floor((value % 60000) / 1000)} 秒`
}

function connectionAction(error) {
  if (/飞牛音乐不可用：未找到可用登录令牌或音乐服务未运行/.test(error)) {
    return { view: 'accounts', label: '检查飞牛连接' }
  }
  if (/尚未连接\s*(网易云|QQ 音乐)账号|登录态已过期/.test(error)) {
    return { view: 'search', segment: 'discover', label: '检查平台登录' }
  }
  return null
}

function baseName(path) {
  const text = String(path || '').trim()
  if (!text) return ''
  const parts = text.split(/[\\/]/).filter(Boolean)
  return parts[parts.length - 1] || ''
}

// 歌单里本来就有的曲目数。AlreadyPresent 里混着「你手动删过、故意没加回」的，
// 展示时要把这部分扣掉，否则数字和「跳过已手动移除」对不上。
function presentCount(result) {
  if (!result || result.dry_run) return 0
  if (!Number.isFinite(result.already_present)) return 0
  return Math.max(0, result.already_present - (result.skipped_manual || 0))
}

// 未匹配的曲目要说清「为什么没进去」，不能只丢一个原始 reason。
function unmatchedEntry(item) {
  const title = item?.name || '未命名曲目'
  const parts = []
  if (item?.artist) parts.push(item.artist)
  if (item?.source === 'local_version_diff') {
    const diff = item.local_duration > 0 && item.source_duration > 0
      ? `本地 ${item.local_duration} 秒 / 这首 ${item.source_duration} 秒`
      : ''
    parts.push(diff ? `本地是另一个版本（${diff}）` : '本地是另一个版本，需要你选用哪一版')
    const file = baseName(item.local_path)
    if (file) parts.push(`本地文件 ${file}`)
  } else if (item?.reason) {
    parts.push(item.reason)
  }
  return { title, detail: parts.join(' · ') }
}

// 把一次同步的结果拆成几组，让「真正改了歌单」「需要注意」「没有效果」
// 「重复 / 已存在」各自独立，不再混在一行灰字里。
function pushRunGroups(result, warnings, unmatched, duration) {
  const changes = []
  const noop = []
  const manual = []
  const existing = []
  const facts = []
  const entries = []

  if (result) {
    if (!result.dry_run) {
      if (result.created_playlist) changes.push('新建歌单')
      if (result.added > 0) changes.push(`添加曲库歌曲 ${result.added} 首`)
      if (result.online_added > 0) changes.push(`添加在线歌曲 ${result.online_added} 首`)
      if (result.expired > 0) changes.push(`移除过期 ${result.expired} 首`)
      if (result.local_adopted > 0) changes.push(`收编本地曲目 ${result.local_adopted} 首`)
    }

    // 用户在飞牛那边的手动操作：被记住 → 以后不再自动加回；自己加回 → 恢复自动加回。
    if (result.skipped_manual > 0) manual.push(`跳过已手动移除 ${result.skipped_manual} 首（按你的选择不再加回）`)
    if (result.manual_removed > 0) manual.push(`识别到你手动删除 ${result.manual_removed} 首（以后不会再自动加回）`)
    if (result.revived > 0) manual.push(`你自己加回 ${result.revived} 首（已恢复自动加回）`)
    for (const title of (result.manual_removed_titles || []).slice(0, UNMATCHED_PREVIEW)) {
      entries.push({ title: String(title), detail: '你手动删除' })
    }
    for (const title of (result.revived_titles || []).slice(0, UNMATCHED_PREVIEW)) {
      entries.push({ title: String(title), detail: '你手动加回' })
    }

    if (result.dry_run) noop.push('仅预览，未写入歌单')
    else if (!changes.length) noop.push('本次没有向歌单写入任何曲目')

    const present = presentCount(result)
    if (present > 0) existing.push(`已在歌单 ${present} 首（无需重复添加）`)
    if (result.local_matched > 0) existing.push(`本地曲库已有 ${result.local_matched} 首（无需重新下载）`)

    if (Number.isFinite(result.total)) facts.push(`源歌单 ${result.total} 首`)
    if (Number.isFinite(result.matched)) facts.push(`匹配飞牛曲库 ${result.matched} 首`)
    if (result.online > 0) facts.push(`以在线条目显示 ${result.online} 首`)
    if (result.pushed_total > 0) facts.push(`本任务已推送 ${result.pushed_total} 首`)
    if (duration) facts.push(`耗时 ${duration}`)
  }

  const groups = []
  if (changes.length) groups.push({ key: 'changes', title: '实际改动', tone: 'change', lines: changes, entries: [] })
  if (warnings.length || unmatched.length) {
    groups.push({
      key: 'attention',
      title: '需要留意',
      tone: 'warn',
      lines: warnings,
      entries: unmatched.slice(0, UNMATCHED_PREVIEW).map(unmatchedEntry),
      more: unmatched.length > UNMATCHED_PREVIEW ? `另有 ${unmatched.length - UNMATCHED_PREVIEW} 首未匹配` : '',
    })
  }
  if (manual.length) groups.push({ key: 'manual', title: '手动调整', tone: 'muted', lines: manual, entries })
  if (noop.length) groups.push({ key: 'noop', title: '无效果', tone: 'muted', lines: noop, entries: [] })
  if (existing.length) groups.push({ key: 'existing', title: '重复 / 已存在', tone: 'muted', lines: existing, entries: [] })
  if (facts.length) groups.push({ key: 'facts', title: '本次统计', tone: 'muted', lines: facts, entries: [] })
  return groups
}

export function summarizePushRun(run) {
  const result = run.result
  const failed = run.status !== 'success'
  const error = String(run.error || '').trim()
  const warnings = Object.entries(warningLabels).flatMap(([field, label]) => {
    const warning = String(result?.[field] || '').trim()
    return warning ? [`${label} · ${warning}`] : []
  })
  const missing = Array.isArray(result?.missing) ? result.missing : []
  // 按在线条目处理的歌曲通常不需要干预。写入失败时，online_warning 会单独提示。
  const unmatched = missing.filter((item) => item && !item.online)
  const attention = failed || warnings.length > 0 || unmatched.length > 0
  const tone = failed ? 'failed' : attention ? 'warning' : 'ok'
  const status = failed ? '失败' : warnings.length ? '有警告' : unmatched.length ? '有未匹配' : '成功'
  const trigger = { manual: '手动执行', schedule: '定时执行' }[run.trigger] || ''
  const duration = formatDuration(run.duration_ms)
  const details = []
  if (Number.isFinite(result?.total)) details.push(`源歌单 ${result.total} 首`)
  if (Number.isFinite(result?.matched)) details.push(`匹配飞牛曲库 ${result.matched} 首`)
  if (!result?.dry_run && Number.isFinite(result?.already_present)) {
    // AlreadyPresent 也包含因用户手动删除而跳过的歌曲。
    details.push(`已在歌单 ${Math.max(0, result.already_present - (result.skipped_manual || 0))} 首`)
  }
  if (result?.local_matched > 0) details.push(`本地曲库已有 ${result.local_matched} 首`)
  if (result?.skipped_manual > 0) details.push(`跳过已手动移除 ${result.skipped_manual} 首`)
  if (result && duration) details.push(`耗时 ${duration}`)

  let summary = '旧记录未保存同步结果'
  if (failed) {
    summary = error || '同步失败，未记录具体原因'
  } else if (result) {
    const changes = []
    if (!result.dry_run) {
      if (result.created_playlist) changes.push('新建歌单')
      if (result.added > 0) changes.push(`添加曲库歌曲 ${result.added} 首`)
      if (result.online_added > 0) changes.push(`添加在线歌曲 ${result.online_added} 首`)
      if (result.expired > 0) changes.push(`移除过期 ${result.expired} 首`)
    }
    if (!changes.length) changes.push(result.dry_run ? '仅预览，未写入歌单' : '曲目无变化')
    if (unmatched.length) changes.push(`未匹配 ${unmatched.length} 首`)
    summary = changes.join(' · ')
  }

  const groups = pushRunGroups(result, warnings, unmatched, duration)

  return {
    id: String(run.id),
    taskId: String(run.task_id || ''),
    name: run.task_name || '未命名订阅',
    time: pushRunTime(run.started_at),
    trigger,
    status,
    tone,
    attention,
    summary,
    warnings,
    unmatched,
    details,
    // 新分组：实际改动 / 需要留意 / 手动调整 / 无效果 / 重复已存在 / 本次统计。
    groups,
    hasDetails: groups.length > 0,
    action: failed ? connectionAction(error) : null,
  }
}
