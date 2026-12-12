/**
 * DownloadQueuePanel「最近动态」一行 + 行内时间文案的回归测试（请求 #3）。
 *
 * 跑法：
 *   cd frontend && node --test src/components/DownloadQueuePanel.test.mjs
 *
 * 为什么测这个文件而不是只测 services：
 * 用户要的是**这个页面**说清楚三件事 —— 成功多久前、失败多久前、有没有替换。
 * services 里各段都能单测，但拼成一句话的规则（取哪个数、念不念「约」、
 * 空列表时行不出现）只在这一层，所以这里直接读源码断言这些规则没有回退。
 *
 * 断言方式是「读源码找关键表达式」：组件没法在 node 里挂载（依赖浏览器 + Vite），
 * 而这几条规则一旦被改掉，测试必须红 —— 所以钉在表达式上，比快照脆但更有意义。
 */
import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const HERE = dirname(fileURLToPath(import.meta.url))
const SRC = readFileSync(join(HERE, 'DownloadQueuePanel.vue'), 'utf8')

test('「最近动态」这一行只在有内容时出现（空队列不挂一行「暂无」）', () => {
  assert.match(SRC, /v-if="overviewParts\.length"/)
})

test('概况由三段组成：成功 / 失败 / 替换', () => {
  for (const key of ["key: 'success'", "key: 'failed'", "key: 'replaced'"]) {
    assert.ok(SRC.includes(key), `缺少 ${key} 这一段`)
  }
})

test('每一段都带相对时间（「多久前」），而不是只有条数', () => {
  assert.match(SRC, /最近一次成功 \$\{newest\.age\}/)
  assert.match(SRC, /最近一次失败 \$\{newest\.age\}/)
  assert.match(SRC, /最近一次替换 \$\{fmtRelativeTime\(/)
})

test('失败段会同时报「待处理几条」，替换段会报「共几首」', () => {
  assert.ok(SRC.includes('未处理 ${failed.length}'))
  assert.ok(SRC.includes('共 ${replacedCount}'))
})

test('行内时间用终态时刻（downloadTimeline.terminalAgeText），不是提交时间', () => {
  assert.match(SRC, /terminalAgeText\(task, \{ now: nowTick\.value \}\)/)
  // 提交时间 addedAt 不得作为「成功/失败时刻」出现在本页时间文案里
  assert.ok(!/terminalAgeText\(task, \{ now: nowTick\.value \}\) \|\| [^\n]*addedAt/.test(SRC))
})

test('失败的时间胶囊单独着色（红），成功不抢色', () => {
  assert.match(SRC, /task\.status === 'failed' \? 'download-task__pill--fail' : ''/)
  assert.match(SRC, /\.download-task__pill--fail\s*\{/)
})

test('被替换的行额外说明「已被新版替换 · 多久前」', () => {
  assert.match(SRC, /taskReplacementAgeText\(task\)/)
  assert.ok(SRC.includes("'已被新版替换'"))
})

test('相对时间会自己走：10 秒一推进，页面不可见时不空转', () => {
  assert.match(SRC, /setInterval\(/)
  assert.match(SRC, /document\.visibilityState === 'hidden'/)
  assert.match(SRC, /onBeforeUnmount\(\(\) => \{\s*clearInterval\(nowTimer\)/)
})

test('自动下载记录读取失败静默降级，不阻塞队列、不弹错误', () => {
  // loadReplacementApprox 的 catch 里不许出现 notify/fail 之类的报错出口
  const m = SRC.match(/function loadReplacementApprox\(\)[\s\S]*?\n\}/)
  assert.ok(m, '找不到 loadReplacementApprox')
  assert.ok(!/notify|failText|userMsg/.test(m[0]), '加载自动记录失败不应惊动用户')
  assert.match(m[0], /catch/)
})

test('「已完成」口径包含被替换的任务（它们确实下成功过）', () => {
  assert.match(SRC, /return order\.filter\(t => t\.status === 'success' \|\| t\.status === 'replaced'\)/)
  assert.match(SRC, /return status === 'success' \|\| status === 'replaced' \|\| status === 'failed' \|\| status === 'stopped'/)
})

test('替换任务可以「重新下载」并可以被清除', () => {
  assert.match(SRC, /v-if="task\.status === 'success' \|\| task\.status === 'replaced'"/)
})
