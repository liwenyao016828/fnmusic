import { fmtLocalDateTime, tsOf } from './logTime.js'

const warningLabels = {
  scan_warning: '曲库扫描',
  cover_warning: '封面更新',
  prune_warning: '过期清理',
  online_warning: '在线条目',
}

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
    action: failed ? connectionAction(error) : null,
  }
}
