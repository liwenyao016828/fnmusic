/* 「执行并下载」两条链路的回归钉子（2026-12-04）。
 *
 * # 用户报障
 *
 * 「开始执行后无法停止吗？我勾选了下载到本地，为什么没有在执行后自动开始下载，
 *   我现在是自己点的补下载。」
 *
 * 两件事：
 *   1. 执行后自动下载：手动执行的推送响应里 `data.missing` 是「这一轮还缺的歌」，
 *      以前只在 5 秒后补一次、或者干脆没有（`autoFillPending` 见
 *      `subscriptionsManaged=true` 就整段 return，推送侧缺口在托管模式下一条都不补）。
 *      现在余下的按「每次下载数量」（`max_downloads`）一批批接上，
 *      且只认**本次执行**的响应，不把旧 `last_result` 在启动轮询时自动重放。
 *   2. 停止本轮：只停这一轮（止血 + 后端 `/monitors/{id}/stop` + 队列里本行的任务），
 *      **不碰订阅的 enabled** —— 用户要的是「这轮别下了」，不是关订阅。
 *
 * 项目没有 DOM 环境（见 downloadManager.init.test.mjs 的先例），这里钉源码约定：
 * 能跑纯逻辑的地方不要用正则，接线部分必须用正则锁住关键判定。
 */
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const here = dirname(fileURLToPath(import.meta.url))
const read = (rel) => readFileSync(join(here, rel), 'utf8')

const pushEngineJs = read('./pushEngine.js')
const pushManagerVue = read('../components/PushManager.vue')
const clientJs = read('../api/client.js')

test('autoFillPending 的托管闸门只挡监控侧，推送缺口照补', () => {
  const fill = pushEngineJs.match(/async function autoFillPending\([^)]*\) \{[\s\S]*?\n\}/)?.[0] || ''
  assert.ok(fill, '找不到 autoFillPending')

  // 以前这里是 `if (... subscriptionsManaged.value === true) return`，
  // 一句 return 把推送侧的 missing 也挡掉了 —— 用户勾了「下载到本地」，执行完一首都没补。
  assert.doesNotMatch(fill, /subscriptionsManaged\.value === true\)\s*return/,
    '托管模式不能再整段早退（会把推送缺口一起挡掉）')
  assert.match(fill, /const backendManaged = backendDownload\.subscriptionsManaged\.value === true/,
    '托管判定要留成常量')

  // 顺序契约：先补「本轮推送缺口」，再决定要不要碰监控待下载。
  const missingAt = fill.indexOf('hasRunMissing')
  const managedAt = fill.indexOf('if (backendManaged) continue')
  assert.ok(missingAt > 0 && managedAt > missingAt,
    '`if (backendManaged) continue` 必须排在「补本轮缺口」之后，否则托管模式下缺口永远补不到')
  assert.match(fill, /if \(busy\) continue[\s\S]*?if \(hasRunMissing\)[\s\S]*?if \(backendManaged\) continue/,
    '缺口补完才能让开监控侧')
})

test('本轮缺口按「每次下载数量」限量，且只认本次执行的响应', () => {
  assert.match(pushEngineJs, /function roundBatchSize\(row\) \{[\s\S]*?max_downloads/,
    '批量上限要取订阅的 max_downloads')
  const fillRun = pushEngineJs.match(/async function fillRunMissing\(row\) \{[\s\S]*?\n\}/)?.[0] || ''
  assert.ok(fillRun, '找不到 fillRunMissing')
  assert.match(fillRun, /limit: roundBatchSize\(row\)/, '一批不能超过 max_downloads')
  assert.match(fillRun, /missing: left\.slice\(\)/, '只补 runMissing 里这一轮记下的')

  // runRow：missing 来自本次响应的 data.missing，不能读 last_result
  const run = pushEngineJs.match(/async function runRow\(row\) \{[\s\S]*?\n\}/)?.[0] || ''
  assert.match(run, /response\.value\?\.data\?\.missing/, '要取本次响应里的 missing')
  assert.match(run, /runMissing\.set\(row\.key, missing\)/, '本次响应存成「本轮缺口」')
  assert.doesNotMatch(run, /last_result/, '执行路径不得回放旧 last_result（旧账不自动重下）')

  // 处理过的要摘掉，否则 8 秒轮询会一直重试同一批
  const fillRow = pushEngineJs.match(/async function fillRow\([\s\S]*?\n\}/)?.[0] || ''
  assert.match(fillRow, /forgetRunMissing\(row\.key, items\)/, '处理过（含搜不到）的要摘掉')
})

test('停止本轮不关订阅：止血 + 后端 stop + 停本行队列', () => {
  const stop = pushEngineJs.match(/async function stopRowRun\(row\) \{[\s\S]*?\n\}/)?.[0] || ''
  assert.ok(stop, '找不到 stopRowRun')
  assert.match(stop, /stoppedKeys\.add\(row\.key\)/, '先止血：正在逐首搜索的那一批要停手')
  assert.match(stop, /MonitorAPI\.stop\(m\.id\)/, '要请求后端停掉当前轮次')
  assert.match(stop, /downloadManager\.stopByRow\(row\.key\)/, '队列里本行的任务也要停')
  // 关键：不能借停止去改订阅开关
  assert.doesNotMatch(stop, /enabled\s*[:=]/, '停止本轮不得改 enabled（那是「停止」能力位的语义）')
  assert.doesNotMatch(stop, /setCapability|setPushEnabled/, '停止本轮不得走能力位开关')

  // 新一轮是用户的明确动作，要清掉上一轮的止血标记
  const run = pushEngineJs.match(/async function runRow\(row\) \{[\s\S]*?\n\}/)?.[0] || ''
  assert.match(run, /stoppedKeys\.delete\(row\.key\)/, '重新执行要允许入队')

  // 后端客户端与路由
  assert.match(clientJs, /stop: \(id\) => api\.post\(`\/monitors\/\$\{encodeURIComponent\(id\)\}\/stop`\)/,
    'MonitorAPI.stop 要打到 /monitors/{id}/stop')
})

test('卡片上有「停止本轮」，且只在真有一轮在跑时出现', () => {
  assert.match(pushManagerVue, /v-if="isRoundActive\(row\)"/, '按钮要跟着轮次活跃显示')
  assert.match(pushManagerVue, /@click\.stop="stopRowRun\(row\)"/, '点击要调 stopRowRun')
  assert.match(pushManagerVue, /停止本轮/, '按钮文案')

  const active = pushEngineJs.match(/function isRoundActive\(row\) \{[\s\S]*?\n\}/)?.[0] || ''
  assert.ok(active, '找不到 isRoundActive')
  assert.match(active, /busyKey\.value === `\$\{row\.key\}:run`/, '执行中算活跃')
  assert.match(active, /runMissing\.get\(row\.key\)/, '还有本轮缺口没补完也算活跃')
  assert.match(active, /t\.autoRowKey === row\.key/, '本行队列还有任务也算活跃')
})