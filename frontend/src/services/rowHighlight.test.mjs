/**
 * rowHighlight 的回归测试（请求 #1：控制台点一条活动，跳过去要把「是哪一条」指出来）。
 *
 * 跑法：
 *   cd frontend && node --test src/services/rowHighlight.test.mjs
 *
 * 守的判据：
 *
 *   1. `hlAttr` 是目标页 DOM 与控制台活动条目之间**唯一的约定**：同一个 kind + key
 *      必须算出同一个属性值，且只由 hashKey 决定（活动页与目标页各算一遍也不能错）。
 *   2. 长 key（日志正文可能上百字、还带引号/换行）进 DOM 属性前必须被压成短哈希 ——
 *      直接拼进 `[data-hl="…"]` 会拼出坏选择器。
 *   3. 日志行 key 对「time 只在 at 里」的后端老数据也要稳（两边拼法必须一致）。
 *   4. 一次只处理一个请求：新请求顶掉旧的；token 不匹配的收尾不能误清新请求。
 *   5. 视图/分段没对上时不抢跑（node 里没有 document，跑到底也不该抛）。
 */
import assert from 'node:assert/strict'
import test from 'node:test'

import {
  pendingHighlight,
  requestHighlight,
  clearHighlight,
  hashKey,
  hlAttr,
  logRowKey,
  qualityRowKey,
  findHighlightTarget,
  __resetHighlight,
} from './rowHighlight.js'

test('hashKey：同输入同输出，且不含会把选择器拼坏的字面量', () => {
  assert.equal(hashKey('abc'), hashKey('abc'))
  assert.notEqual(hashKey('abc'), hashKey('abd'))
  const nasty = '2026-12-11T12:00:00Z|backend|"引号" \\ 反斜杠\n换行'
  const h = hashKey(nasty)
  assert.match(h, /^[0-9a-z]+$/, '哈希只允许 base36 字符')
  assert.ok(h.length <= 8, `哈希要短，实际 ${h.length} 位`)
  assert.equal(hashKey(undefined), hashKey(''), 'undefined 与空串同键，不抛')
})

test('hlAttr：kind 前缀 + 哈希，两端算法一致', () => {
  assert.equal(hlAttr('dl', 'abc'), `dl:${hashKey('abc')}`)
  assert.equal(hlAttr('log', 12345), `log:${hashKey(String(12345))}`, '数字 key 也要能算')
  assert.match(hlAttr('log', 'x|y'), /^log:[0-9a-z]+$/)
})

test('日志行 key：time 缺失时退回 at，两边拼法一致', () => {
  const a = { time: '2026-12-11T12:00:00Z', source: 'backend', message: '启动完成' }
  const b = { at: '2026-12-11T12:00:00Z', source: 'backend', message: '启动完成' }
  assert.equal(logRowKey(a), logRowKey(b))
  assert.equal(logRowKey({}), '||', '空记录也给稳定 key，不抛')
  // 字段顺序无关：控制台与日志页可能各自拿到不同形状的对象
  assert.equal(logRowKey({ message: 'm', source: 's', time: 't' }), 't|s|m')
})

test('音质替换行 key：at + 曲目标题（标题缺了退回路径）', () => {
  assert.equal(qualityRowKey({ at: 'T', title: '晴天' }), 'T|晴天')
  assert.equal(qualityRowKey({ at: 'T', path: '/music/晴天.flac' }), 'T|/music/晴天.flac')
  assert.equal(qualityRowKey({ at: 'T', title: '晴天', path: '/x' }), 'T|晴天', 'title 优先')
})

test('请求调度：一次只处理一个，旧 token 的收尾不误清新请求', () => {
  __resetHighlight()
  assert.equal(pendingHighlight.value, null)

  assert.equal(requestHighlight({}), null, '参数不全直接忽略')
  assert.equal(requestHighlight({ view: 'download', kind: 'dl', key: 't1' }), 1)

  const first = pendingHighlight.value.token
  assert.equal(pendingHighlight.value.kind, 'dl')

  const second = requestHighlight({ view: 'system', segment: 'logs', kind: 'log', key: 'k' })
  assert.equal(second, first + 1, 'token 递增')
  assert.equal(pendingHighlight.value.view, 'system', '新请求顶掉旧的')

  clearHighlight(first)
  assert.equal(pendingHighlight.value.token, second, '拿旧 token 收尾不能清掉新请求')
  clearHighlight(second)
  assert.equal(pendingHighlight.value, null, '对得上的 token 才真的收尾')

  assert.equal(globalThis.document, undefined, 'node 里没有 document')
  assert.equal(findHighlightTarget('dl', 't1'), null, '没有 DOM 时安静返回 null，不抛')
  assert.equal(findHighlightTarget('dl', { bad: true }), null, '奇怪 key 也不抛')
})