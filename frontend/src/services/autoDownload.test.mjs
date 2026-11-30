/* 「自动下载记录 + 音质」这条链的源码约定测试（v2.1.120）。
 *
 * # 为什么用这种形态
 *
 * 这条链的「正确」不在某个纯函数里，而在**四个文件的接线**上：
 *   · 后端把记录写进 pkg/online 的 autolog（写入方是拦截层）；
 *   · 前端通过 AutoDownloadAPI 读它、能多选、能一键清；
 *   · 侧栏「任务状态」里有一行指过去；
 *   · 榜单管理里的「音质下载」真的写回配置。
 * 任何一处接错，界面上都不会报错 —— 只是「记录页永远是空的」或「改了音质没生效」。
 * 组件实例没法在 node 里起（项目没有 DOM 环境），所以照 chartRelocation.test.mjs 的做法：
 * 把真源码读进来，钉住这些**约定**。
 */
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const here = dirname(fileURLToPath(import.meta.url))
const read = (rel) => readFileSync(join(here, rel), 'utf8')

const clientJs = read('../api/client.js')
const downloadHubVue = read('../components/DownloadHub.vue')
const pushManagerVue = read('../components/PushManager.vue')
const tidyViewVue = read('../components/TidyView.vue')
// 2026-10-29：「替换音质」从整理页独立成页 —— 它那套接线约定搬到这里继续钉。
const qualityViewVue = read('../components/QualityView.vue')
// 2026-10-18：榜单管理页（ChartManager.vue）已融进「发现音乐」的榜单段 ——
// 这批开关与音质下拉现在住在 SearchView.vue 里，断言改指向它。
const searchViewVue = read('../components/SearchView.vue')
const queuePanelVue = read('../components/DownloadQueuePanel.vue')
const downloadManagerJs = read('./downloadManager.js')
const chartInjectJs = read('./chartInject.js')
const libraryViewJs = read('./libraryView.js')
const navViewsJs = read('./navViews.js')
const pushStoreGo = read('../../../backend/pkg/push/store.go')
const uiJs = read('../../../backend/pkg/intercept/assets/ui.js')
const qulvbridgeGo = read('../../../backend/pkg/intercept/qulvbridge.go')
const autodownloadGo = read('../../../backend/pkg/intercept/autodownload.go')

test('自动下载记录：API 客户端有读与清两条', () => {
  assert.match(clientJs, /export const AutoDownloadAPI/, '应导出 AutoDownloadAPI')
  assert.ok(clientJs.includes("api.get('/auto-download/records'"), '应有读接口')
  assert.ok(clientJs.includes("api.delete('/auto-download/records'"), '应有清接口')
})

test('自动下载记录：下载页有这一段、能多选、能一键清', () => {
  // import 是一条长语句（同一个 import 里还有一堆别的 API），所以只钉「它在这个包里」
  assert.match(downloadHubVue, /import \{[^}]*AutoDownloadAPI[^}]*\} from '\.\.\/api\/client'/,
    '应 import AutoDownloadAPI')
  // 导航框架重做后「自动下载记录」不再是 LibraryManager 的二级标签，
  // 而是「下载」视图的第三段（queue / playlist / autodl）——分段登记在 navViews.js。
  // 2026-10-18：条目现在带 desc，会折成多行，所以按 id/name 两段匹配而不是钉单行形状。
  assert.match(navViewsJs, /id: 'autodl',[\s\S]{0,80}?name: '自动记录'/, 'navViews 的 download 段里应有 autodl 项')
  // 当前分段读 navBus 的 segmentOf('download')，autodl 段是 <template v-else> 分支
  assert.ok(downloadHubVue.includes("segmentOf('download')"), 'DownloadHub 应读 navBus 的当前分段')
  // 多选：用 Set 存 id，两个动作分别对应「清选中」与「一键清」
  assert.ok(downloadHubVue.includes('autoDownloadSelected'), '应有勾选集合')
  assert.ok(downloadHubVue.includes('clearAutoDownload([])'), '「一键清除」应传空 ids')
  assert.ok(downloadHubVue.includes('clearAutoDownload(selectedAutoIds)'), '「清除选中」应传勾选的 id')
  // 进 autodl 段才拉一次（懒加载）：watch(sub) 命中 + onMounted 兜底当前就在该段的情况
  assert.match(downloadHubVue, /watch\(sub, \(s\) => \{ if \(s === 'autodl'\) loadAutoDownload\(\) \}\)/,
    '进 autodl 段应拉一次记录')
  assert.match(downloadHubVue, /onMounted\(\(\) => \{ if \(sub\.value === 'autodl'\) loadAutoDownload\(\) \}\)/,
    'onMounted 时若已在 autodl 段也应拉一次')
})

test('自动下载记录：失败在记录表里逐行标红', () => {
  // 全局「任务状态」条只喂 downloadManager + pushEngine 两个单例（补全/自动下载是页面内操作，
  // 不进全局列表）；自动下载的失败由 DownloadHub 的 autodl 记录表逐行标「失败」红badge呈现。
  assert.ok(downloadHubVue.includes('失败</span>'), 'autodl 记录表应有逐行「失败」标记')
  assert.ok(downloadHubVue.includes('bg-rose-50'), '失败标记应是红色调')
  // sidebarStatusItems 仍保留 autodl-failed 这一项的能力（任何喂 autoDownload.failed 的页面都能用），
  // 它自身有 libraryView.test 单测覆盖；这里只钉能力没被删掉。
  assert.ok(libraryViewJs.includes("id: 'autodl-failed'"), 'sidebarStatusItems 仍应支持 autodl-failed 项')
  assert.ok(libraryViewJs.includes("tab: 'autodl'"), '该项仍应指向 autodl')
})

test('音质下载：榜单段里的选项真的写回配置', () => {
  assert.ok(searchViewVue.includes('音质下载'), '榜单段应有「音质下载」')
  assert.ok(searchViewVue.includes('@update:model-value="setAutoDownloadQuality"'),
    '选项应接到 setAutoDownloadQuality')
  assert.ok(chartInjectJs.includes('export function setAutoDownloadQuality'), 'chartInject 应导出它')
  assert.ok(chartInjectJs.includes('saveAutoDownloadQuality'), '写入队列应真的发这个键')
  assert.ok(clientJs.includes('auto_download_quality'), '请求体键名应是 auto_download_quality')
  // 后端要认这个键（配置选择性合并两处都登记过，否则「写进去读不回来」）
  assert.ok(autodownloadGo.includes('func (i *Interceptor) autoDownloadQuality()'),
    '后端应有读这个偏好的方法')
})

test('下载队列：多选与一键清除记录都在，且只清「已结束」的', () => {
  assert.ok(queuePanelVue.includes('clearSelected'), '应有「清除选中」')
  assert.ok(queuePanelVue.includes('clearAllRecords'), '应有「一键清除记录」')
  assert.ok(queuePanelVue.includes('function isTerminal('), '应有「已结束」判据')
  assert.ok(downloadManagerJs.includes('removeTasks'), 'service 应支持批量移除')
  assert.ok(downloadManagerJs.includes('clearRecords'), 'service 应支持清记录')
  // 「清记录」不能把正在下的歌停掉 —— 那是 clearAll 的语义，两者必须分开。
  // 单后端队列下 clearRecords 只挑终态行发给后端 remove，下载中的行不在 ids 里。
  assert.match(downloadManagerJs, /async function clearRecords\(\)[\s\S]{0,220}t\.status\)\.includes\('downloading'\)|async function clearRecords\(\)[\s\S]{0,400}'stopped'/,
    'clearRecords 只清已结束的行，不得移除正在下载的任务')
})

test('试听音质：注入面板的切换按钮接的是同源通道那两条接口', () => {
  assert.ok(uiJs.includes("BASE + '/api/quality'"), '面板应 POST 音质偏好')
  // /api/now 的用途变过一次，别再让下一个人以为它是给面板用的：
  // 2026-10-29 移除了面板里常驻的「正在播放」段；2026-11-30 起它只服务
  // 「播放成功时弹窗显示实际源与音质」—— 播放开始时按 guid 问**一次**。
  assert.ok(uiJs.includes("BASE + '/api/now?guid='"), '播放开始时应按 guid 问一次实际源与档位')
  // 这件事必须是事件驱动的：不许开长连接、不许开定时器（脚本是常驻注入的，
  // 一条 setInterval 会在用户开着页面听歌的整个下午一直跑）。
  assert.ok(!uiJs.includes('EventSource'), '不要为播报开 SSE 长连接')
  assert.ok(!uiJs.includes('setInterval('), '零轮询：不要用 setInterval 起定时器')
  assert.ok(uiJs.includes('qualityLabel'), '应有档位标签（认不出的档位照原样显示）')
  // 后端白名单必须真的有这两条 —— 否则脚本发出去只会拿到 404。
  assert.ok(qulvbridgeGo.includes('func (i *Interceptor) handleQulvNow('), '后端应有 now 处理器')
  assert.ok(qulvbridgeGo.includes('func (i *Interceptor) handleQulvQuality('), '后端应有 quality 处理器')
})

test('推送同步历史：多选与一键清除都在，且后端真的支持删', () => {
  // 导航框架重做后「订阅更新」是独立页面 PushManager.vue，历史区随之搬家
  assert.ok(pushManagerVue.includes('clearPushRuns'), '应有清除动作')
  assert.ok(pushManagerVue.includes('pushRunSelected'), '应有勾选集合')
  assert.ok(pushManagerVue.includes('clearPushRuns([])'), '「一键清除记录」应传空 ids')
  assert.ok(pushManagerVue.includes('clearPushRuns(Array.from(pushRunSelected))'), '「清除选中」应传勾选的 id')
  assert.ok(clientJs.includes('clearRuns:'), 'PushAPI 应有 clearRuns')
  assert.ok(pushStoreGo.includes('func (s *Store) ClearRuns('), 'push.Store 应支持清历史')
  // 只删历史、不动任务本身：顺手清掉 LastStatus/LastError 会让一个失败任务
  // 看起来像从没跑过 —— 那正是用户最需要看见的信息。
  const fn = pushStoreGo.slice(pushStoreGo.indexOf('func (s *Store) ClearRuns('))
  const body = fn.slice(0, fn.indexOf('\n}\n'))
  for (const field of ['LastStatus', 'LastError', 'LastResult', 'NextRunAt']) {
    assert.ok(!body.includes(field), `ClearRuns 不该碰 ${field}（任务状态不是历史）`)
  }
})

// 2026-10-21：用户点名「不要再用 ⋯ 按钮了，换成顶部的导航栏，一个功能页面可以常驻」——
// 补全整理从「四个 ActionCard」→「渐进式披露 + ⋯」→「顶部分段导航」。
// 原来钉 ActionCard 的断言在 10-19 那轮重构后就已经是红的（HEAD 里 TidyView 也没有
// ActionCard 了），这里按新契约重钉：主功能入口必须是分段，⋯ 不许再当主入口。
test('补全整理是顶部分段导航（TidyView）', () => {
  assert.match(tidyViewVue, /import \{[^}]*\bsegmentOf\b[^}]*\} from '\.\.\/services\/navBus'/,
    'TidyView 应从 navBus 读当前分段')
  // 2026-10-29 第六次改版：一页多格后，TidyView 的「画哪一段」改由壳传入的
  // `segment` prop 决定（`props.segment || segmentOf('tidy')`，见 App.vue 的 #inner-tidy-*），
  // 否则一页挂 4 份实例会全画同一段、另外三格空白。`segmentOf` 仍是兜底来源，
  // 所以这里钉的是「有 prop 优先、无 prop 回退 navBus」这条契约，而不是旧的单一写法。
  assert.match(tidyViewVue, /const sub = computed\(\(\) => props\.segment \|\| segmentOf\('tidy'\)\)/,
    '分段状态：壳传 segment 优先，缺省回退 navBus（壳层分段条与页面读同一个 source of truth）')
  // 2026-10-29 分类重排（用户：「按你说的来」）：整理页按**用户心智**分四段 ——
  //   补全（东西缺）/ 修复（东西不对）/ 音质（换音频文件）/ 快照（怕出事）。
  // 「音质」当过一次独立页（QualityView.vue 全屏），用户当天又说「还是放回补全整理页面吧」，
  // 于是它回来当第四段 —— 所以 TidyView **仍然不实现**音质，音质永远是 QualityView 那个组件，
  // 只是被塞进整理页的 #inner-tidy-quality 槽（见 App.vue）。
  for (const seg of ['complete', 'repair', 'records']) {
    assert.ok(tidyViewVue.includes(`v-show="sub === '${seg}'"`),
      `「${seg}」段必须用 v-show 常驻（不能用 v-if，否则切走丢结果）`)
  }
  // 老段 id 不许再出现在模板里：dedupe / audit / quality 三段已经不存在了
  for (const gone of ['dedupe', 'audit', 'quality']) {
    assert.ok(!tidyViewVue.includes(`v-show="sub === '${gone}'"`),
      `「${gone}」段已下线（2026-10-29 重排），模板里不该还挂着它`)
  }
  // 查重只此一处：并进「修复」段（不再单开一段，也不在歌名修复卡里复制折叠区）
  assert.ok(!tidyViewVue.includes("v-if=\"dupOpen\""),
    '查重不该再复制一份折叠区 —— 它现在是修复段里的一张独立卡')
})

// 2026-10-24：「本地曲库 → 体检文件名」要查**用户当前看的那个目录**。
// 踩过的坑：入口只把目录写进 localStorage 偏好，卡片却优先用 props.dir（tidyDir || nasDir），
// 于是用户走进子目录再点体检，扫的还是曲库根目录；偏好写死了还会在之后改目录时继续扫旧路径。
// 现在改一次性 payload，这里钉住两端不许改回去。
//
// ⚠️ 2026-10-26 用户：「本地曲库——移除体检文件名和批量内嵌歌词按钮」。
// → NasExplorer 上那个入口已被**撤掉**（见 NasExplorer.vue 模板注释），体检的完整交互
//   现在只在「补全整理 → 歌名修复」里有一份。所以这里不能再钉 NasExplorer 里的
//   navigateTo('tidy', {...}) —— 那个断言钉的入口已经不存在了，留着只会永远红。
//   改为钉「入口确实撤干净了」+「LibraryHealthCard 仍按 payload 优先取目录」。
test('体检入口已从本地曲库撤掉，目录优先级仍在（NasExplorer / LibraryHealthCard）', () => {
  const nasExplorerVue = read('../components/NasExplorer.vue')
  // 入口撤干净：本地曲库里不该再有「体检文件名」跳转，也不该再往偏好里写体检目录
  assert.ok(!/navigateTo\('tidy'/.test(nasExplorerVue),
    '本地曲库不该再带体检入口（2026-10-26 已移除，统一走补全整理）')
  assert.ok(!/savePref\('nas_health_dir'/.test(nasExplorerVue),
    '不许再把体检目录写进持久偏好 —— 那是下次从导航栏走进来时的过期值')

  const healthCardVue = read('../components/LibraryHealthCard.vue')
  // 目录优先级：页面传进来的 > 记下的那个 > 空（后端用默认根）
  assert.match(healthCardVue, /props\.dir|dir:\s*String/,
    'LibraryHealthCard 仍应接受页面传入的目录')
  assert.ok(healthCardVue.includes('体检'),
    '体检卡片本体应还在（只是入口换了地方）')

  assert.ok(!tidyViewVue.includes('tidyMenu'),
    '旧的 ⋯ 主菜单 tidyMenu 必须删掉 —— 主功能入口不能再藏在 ⋯ 后面')
  assert.ok(tidyViewVue.includes('completeMenu'),
    '补全段应只保留一个次要动作的 ⋯（增量扫描）')
  // 2026-10-29：「替换音质」永远是**独立组件** QualityView.vue（接线形状在那边钉）。
  // 它现在是整理页的第四段，但实现只有一份 —— TidyView 里不许出现音质逻辑
  // （否则就是两份实现，改一处不生效；这正是上一版「音质两处各写一遍」的病根）。
  assert.ok(!tidyViewVue.includes('QualityAPI'),
    'TidyView 不该再有 QualityAPI —— 音质实现在 QualityView.vue，别复制回来')
  assert.ok(!tidyViewVue.includes("sub === 'quality'"),
    'TidyView 不该自己渲染 quality 段 —— 它由 App.vue 的 #inner-tidy-quality 槽提供')
})

/**
 * 音质替换的接线（2026-10-29 从「补全整理」拆成独立组件 QualityView.vue 后，断言跟着搬过来；
 * 当天下午它作为**分段**回到整理页，实现仍是这一个文件，所以断言不变）。
 *
 * 钉的是**契约形状**而不是某个函数名 —— 契约见 client.js 的 QualityAPI 注释：
 * scan 是异步任务（start 只是启动，进度靠轮询 status），replace 一次最多 50 条。
 * 这些接错时界面不会报错，只会「点了没反应」或「进度条永远不动」。
 */
test('音质替换页接线（QualityView）：扫描 / 轮询 / 替换 / 勾选条', () => {
  assert.ok(clientJs.includes("api.post('/quality/scan'"), 'client.js 应有 QualityAPI.scan（POST /quality/scan）')
  assert.ok(clientJs.includes("api.post('/quality/replace'"), 'client.js 应有 QualityAPI.replace（POST /quality/replace）')
  assert.match(qualityViewVue, /import \{[^}]*QualityAPI[^}]*\} from '\.\.\/api\/client'/,
    'QualityView 应 import QualityAPI')
  assert.ok(qualityViewVue.includes("QualityAPI.scan('start'"), '「开始扫描」应真的发起扫描任务')
  assert.ok(qualityViewVue.includes("QualityAPI.scan('status'"), 'running 时应轮询 status 拿进度')
  assert.ok(qualityViewVue.includes("QualityAPI.scan('stop'"), '「停止」应真的通知后端停下（不只是停前端轮询）')
  assert.ok(qualityViewVue.includes('QualityAPI.replace('), '替换应真发 POST /quality/replace')
  assert.ok(qualityViewVue.includes('开始扫描'), '应有「开始扫描」主按钮')
  assert.ok(qualityViewVue.includes('扫描中…'), 'running 时按钮应变成「扫描中…」并禁用')
  assert.ok(qualityViewVue.includes('已停止'), '停止后状态必须诚实显示「已停止」')
  for (const label of ['洛雪', 'musicdl', '原生']) {
    assert.ok(qualityViewVue.includes(label), `渠道三格应显示「${label}」`)
  }
  assert.ok(qualityViewVue.includes('拿不到'), '渠道拿不到应显示灰的「拿不到」')
  assert.ok(qualityViewVue.includes(':disabled="!e.upgradeable || e.replaced"'),
    '勾选框必须只对 upgradeable 且未替换的行开放')
  assert.ok(qualityViewVue.includes('用最高音质替换'), 'SelectionBar 主按钮应是「用最高音质替换」')
  // 必须挂在 App.vue 的**整理页音质段**槽位上（#inner-tidy-quality），
  // 否则分段是死的（点得到、里面空白）。
  const appVue = read('../App.vue')
  assert.ok(appVue.includes('#inner-tidy-quality'), 'App.vue 应有 #inner-tidy-quality 槽位')
  assert.ok(appVue.includes('<QualityView'), 'App.vue 应真的挂载 QualityView')
  assert.ok(!appVue.includes('#view-quality'),
    '#view-quality 是它当独立页时的旧槽位，留着就是一棵谁也点不到的孤儿树')
})

test('推送能力位是并排的卡片（PushManager）', () => {
  // 两个能力位并排：包在一层 lg:grid-cols-2 的网格里，且各自是带边框的白卡
  assert.ok(pushManagerVue.includes('下载到本地曲库</p>'), '保留「下载到本地曲库」标题')
  assert.ok(pushManagerVue.includes('同步到飞牛歌单</p>'), '保留「同步到飞牛歌单」标题')
  assert.match(pushManagerVue, /grid-cols-1 gap-3 lg:grid-cols-2/,
    '两个能力位应并排成一行（窄屏再叠）')
  assert.ok(!pushManagerVue.includes("row.hasDownload ? 'border-t border-gray-100 pt-3' : ''"),
    '并排之后不再需要 border-top 分隔（那是「上下两块」的做法）')
})
