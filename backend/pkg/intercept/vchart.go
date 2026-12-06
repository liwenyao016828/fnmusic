package intercept

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"fn-lx-player/pkg/online"
)

// 榜单歌单：把 `pkg/charts` 里的多平台排行榜挂成飞牛音乐里的在线歌单。
//
// # 从哪来
//
// 产品形态移植自 zouclang/fnos_music_ext v2.8.0 的 `proxy/charts.py` ——
// 「一个总开关 + 每榜可勾选，勾中的榜变成官方歌单列表里的卡片」。它把那 38 个
// 榜单（20 酷狗 + 18 网易云）写死在代码里。
//
// # 换掉了两处实现
//
//  1. **榜单目录不抄常量表**，直接用曲率自己的 `pkg/charts`（四平台实时榜单，
//     15 分钟缓存）。写死的 id 会随平台改版慢慢腐烂，而实时目录永远和用户在
//     「发现音乐」里看到的一致；顺带也不用维护那张表。
//  2. **只放有直链解析器的平台**（网易云 wy / QQ tx）。酷狗、酷我的榜单曲目
//     在曲率里解析不出可播地址（`online.Pool` 只注册了这两个），挂上去只会
//     变成「点开能看、点了不出声」的空壳 —— 那比没有更糟。
//
// # 与「每日推荐 / 热门推荐」共用同一条只读通道
//
// 卡片插在官方歌单列表最前；详情与曲目列表本地应答；写接口（加曲 / 移曲 /
// 删歌单）一律透传给官方 —— 虚拟歌单在本地一个字节都不落盘。
const vChartPrefix = "online:playlist:chart:"

const (
	// vChartSize 是单个榜单**默认**显示多少首（用户可在设置里改，见 chartSize）。
	//
	// 官方歌单首屏是整页全量交付的，所以这个数直接决定一次响应多大。
	// 100 与 fnmusic-ext 的口径一致。
	//
	// ⚠️ 现在是「榜单有多少给多少，最多 100」——**不再**先过滤掉解析不出直链的
	// 那些（2026-10-24 用户拍板：显示的就是真榜单，播不响的由取音层跨源兜底）。
	vChartSize = 100

	// vChartFetchMax 是一次从榜单详情里取多少首**候选**。
	//
	// 过滤掉之后它只用来兜两层：上游一次给超量时截断，以及去重后填满 vChartSize
	//（同一首歌在榜单里重复出现是常态）。
	// 上限取 300 是因为 `pkg/charts` 的 QQ 详情一次给 300 首（网易自己封顶 100），
	// 再多也拿不到。这条路径**算完就进 vCache**（30 分钟）。
	vChartFetchMax = 300

	// vChartParallel 是「同时抓几个榜单」的上限。
	//
	// 勾了 5 个榜，串行抓就是 5 次上游往返叠在**一次歌单列表请求**里；
	// 并行之后总耗时约等于一次往返。真忙的榜单也就十几个，不需要更宽。
	vChartParallel = 4

	// vChartNegTTL 是「空榜单」的缓存时长。
	//
	// 拉失败（上游抖动）和「整榜都不可播」都会算出 0 首。这种结果**必须缓存**，
	// 否则官方前端每进一次歌单页都会重新抓一遍所有空榜 —— 一个恒空的榜会变成
	// 每次请求都打上游。但也不能照 vCacheTTL 留 30 分钟：一次网络抖动就让榜单
	// 消失半小时太长。5 分钟是「抖动自己会好」与「别打上游」之间的折中。
	vChartNegTTL = 5 * time.Minute

	// vChartFetchTimeout 是「取一个榜单」的硬超时。
	//
	// 这个超时**不跟客户端的请求走**（见 chartPlaylist 里的脱钩 ctx）：客户端
	// 关页面时榜单也要取完并缓存下来 —— 否则下一次进歌单页又要重新等一遍。
	vChartFetchTimeout = 20 * time.Second

	// vChartRetryTTL 是「整批榜都拉失败」时的重试等待时长。
	//
	// 单个榜失败 → 空榜按 vChartNegTTL（5 分钟）缓存（老行为，别每次都打上游）。
	// 整批都失败 → 说明不是抖动而是环境性问题，用户干等 5 分钟太过分，
	// 所以把这批空格的有效期压到 30 秒：顶多看 30 秒空白，之后自动重试。
	// 为什么不直接删缓存：删了等于每次列歌单页都重打一遍上游。
	vChartRetryTTL = 30 * time.Second
)

// errChartEmpty 表示「这个榜确实取回 0 首」（不是拉取失败）。
//
// 为什么要把它和「拉取失败」分开：空榜是上游的**正常结果**（该缓存 5 分钟），
// 而失败要分两种 —— 上游真挂了（也缓存 5 分钟）与**请求被掐断**
// （这一轮根本不算数，**绝不进缓存**）。
var errChartEmpty = errors.New("榜单取回 0 首")

// isRequestGone 判断这个错误是不是「请求被掐断了」。
//
// 掐断的来源有两个：客户端主动取消（关页面 / 切走歌单页）与上下文超时。
// 这两种都不是上游的错 —— 上游可能一点问题都没有，只是没人要这份数据了。
//
// 为什么必须单独认出来（2026-12-06 用户报的那个 bug 的根因）：
// 榜单取数是**内联在客户端的「歌单列表」请求里**做的（见 chartCards），
// 客户端一掐断，我们的取数跟着取消、返回空 —— 而空结果被当成「这个榜是空的」
// 写进缓存（vChartNegTTL 5 分钟）。于是「用户随手关掉页面」变成「整批榜单从
// 飞牛音乐里消失 5 分钟」，而且用户「取消注入 → 重新注入」也完全无效
// （缓存键没变、缓存也没清）。日志现场：21:49:18 九个榜同时 context canceled，
// 之后只剩「热门」和新注入的两个榜可见，直到 21:57 负缓存过期才全部回来。
func isRequestGone(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// vChartPlatforms 是允许挂成榜单歌单的平台白名单。
//
// 判据是「`online.Pool` 有没有这个平台的解析器」，不是「曲率能不能列它的榜」。
// `pkg/charts` 四个平台都列得出来，但酷狗 / 酷我没有解析器。
var vChartPlatforms = map[string]bool{"wy": true, "tx": true}

// vChartRef 是一条被勾选的榜单。
type vChartRef struct {
	Source string // wy / tx
	ID     string // 平台内的榜单 id（如网易 19723756）
}

// key 是配置里存的形态：`<source>_<id>`，例如 `wy_19723756`。
func (r vChartRef) key() string { return r.Source + "_" + r.ID }

// guid 是这条榜单在飞牛里的歌单 id。
func (r vChartRef) guid() string { return vChartPrefix + r.key() }

// parseVChartRef 解析配置里的榜单键。
//
// 平台不认识 / id 为空都算无效 —— 配置层只做规范化，合法性判断留在这里，
// 这样以后加平台只改 `vChartPlatforms` 一处。
func parseVChartRef(key string) (vChartRef, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	src, id, found := strings.Cut(key, "_")
	if !found {
		return vChartRef{}, false
	}
	id = strings.TrimSpace(id)
	if !vChartPlatforms[src] || id == "" {
		return vChartRef{}, false
	}
	return vChartRef{Source: src, ID: id}, true
}

// enabledChartRefs 读出当前勾选的榜单（已去重、已剔除无效项）。
//
// `i.chartList` 是**函数**而不是值：榜单管理页保存后要立刻生效，拿启动时的
// 拷贝就等于「改完必须重启」。函数为 nil（未接线）时返回空 —— 也就是「没勾
// 任何榜」，这是最安全的行为。
//
// 总开关（`i.chartEnabled`）在最前面判：关掉时**连读都不读名单**就返回空。
// 名单本身照旧留在配置里，用户下次打开总开关时勾选原样还在。
func (i *Interceptor) enabledChartRefs() []vChartRef {
	if i.chartEnabled != nil {
		if !i.chartEnabled() {
			i.noteChartDisabled()
			i.noteChartRefsChanged(nil)
			return nil
		}
		// 开关重新打开：把「已经记过关掉」的标记清掉，
		// 将来再关掉时还能在日志里留下一条线索。
		i.chartLogMu.Lock()
		i.chartDisabledSeen = false
		i.chartLogMu.Unlock()
	}
	if i.chartList == nil {
		return nil
	}
	keys := i.chartList()
	if len(keys) == 0 {
		// 一个榜都不勾了 —— 名单**变了**（指纹从有到无），空榜缓存要作废。
		// 不作废的话，用户「取消注入 → 重新注入」会被 5 分钟前的空结果挡住。
		i.noteChartRefsChanged(nil)
		return nil
	}
	seen := make(map[string]bool, len(keys))
	out := make([]vChartRef, 0, len(keys))
	for _, k := range keys {
		ref, ok := parseVChartRef(k)
		if !ok || seen[ref.key()] {
			continue
		}
		seen[ref.key()] = true
		out = append(out, ref)
	}
	// 名单变了 → 之前那些「空榜缓存」要作废。
	//
	// 用户「取消注入 → 重新注入」走的还是同一个缓存键（guid#首数），要是那格
	// 缓存里存的是 5 分钟前的空结果，重新注入看起来就「完全无效」——
	// 这正是 2026-12-06 用户报的第二个症状。名单一变就清掉空榜缓存，
	// 让下一次请求重新取数。
	i.noteChartRefsChanged(out)
	return out
}

// noteChartRefsChanged 看注入名单有没有变；变了就清掉「空榜缓存」。
//
// 只清**空**的：非空的那格是真实榜单内容（30 分钟 TTL），重新注入后直接复用
// 没问题，没必要重新打上游。清空的目的是「刚勾上的榜立刻能出内容」。
func (i *Interceptor) noteChartRefsChanged(refs []vChartRef) {
	sig := ""
	for _, r := range refs {
		sig += r.key() + ","
	}
	i.chartLogMu.Lock()
	changed := i.chartRefsSeen != sig
	i.chartRefsSeen = sig
	i.chartLogMu.Unlock()
	if !changed {
		return
	}
	i.dropEmptyChartCache()
}

// dropEmptyChartCache 清掉「空榜」缓存（负缓存）。
//
// 只清 `vChartPrefix` 开头的键 —— 那是榜单歌单。「每日推荐 / 热门推荐」的空结果
// 是另一回事（它们空是因为库里没歌，不是因为上游挂了），留着没坏处。
func (i *Interceptor) dropEmptyChartCache() {
	i.vMu.Lock()
	defer i.vMu.Unlock()
	for k, e := range i.vCache {
		if strings.HasPrefix(k, vChartPrefix) && len(e.pl.Tracks) == 0 {
			delete(i.vCache, k)
		}
	}
}

// InvalidateChartCache 作废「空榜缓存」，让下一次取榜重新打上游。
//
// 谁调它：配置保存后的回调（main.go 里 `cfgMgr.OnUpdate`）。为什么需要它：
// 空榜会进 5 分钟的负缓存，而「取消注入 → 重新注入」走的还是**同一个缓存键**
// （guid#首数）—— 没有这个作废动作，用户重新注入看起来就「完全无效」。
// 这是 2026-12-06 用户报的第二个症状。
//
// 非空的缓存不动：那是真实榜单内容（30 分钟 TTL），重新注入后直接复用没问题。
func (i *Interceptor) InvalidateChartCache() {
	i.dropEmptyChartCache()
	// 名单指纹也重置：下一次列歌单时按新名单重新算一遍。
	i.chartLogMu.Lock()
	i.chartRefsSeen = ""
	i.chartLogMu.Unlock()
}

// noteChartDisabled 记一条「榜单注入被关掉了」的日志（同一种状态只记一次）。
//
// 刻意不做「每次请求都记」：取歌单列表是高频动作，逐次记会把日志淹掉。
// 只记状态变化的那一刻 —— 用户翻日志时能看到「什么时候关的」，而不是
// 面对一个「从某天起就再也没出现过」的空白。
func (i *Interceptor) noteChartDisabled() {
	i.chartLogMu.Lock()
	first := !i.chartDisabledSeen
	i.chartDisabledSeen = true
	i.chartLogMu.Unlock()
	if !first {
		return
	}
	i.logf("[INTERCEPT] 榜单注入总开关是关的（chart_playlists_enabled=false）：" +
		"已勾选的榜单不会出现在飞牛音乐的歌单列表里。要恢复请到「搜索 → 榜单注入」重新启用，或 POST /api/config {\"chart_playlists_enabled\":true}")
}

// chartFetchCall 是一次「正在进行的取数」。
type chartFetchCall struct {
	done chan struct{}
	pl   vPlaylist
	err  error
}

// chartPlaylistCached 取一个榜单，**同一个榜同时只跑一份**。
//
// # 为什么需要这层去重
//
// 取数已经改成脱钩 ctx（客户端取消也不掐断），好处是「客户端走了榜单照样取回来
// 并缓存」，代价是**被丢下的请求会继续把取数跑完**。用户连续刷新歌单页时，
// 同一个榜可能被同时取好几遍 —— 白白打上游。
//
// 所以这里按缓存键（guid#首数）做一层「在途去重」：后来的请求等前面那一份，
// 拿到同样的结果（成功或失败），不重复打上游。
//
// 等待方如果自己的请求先被取消了（客户端走了），它直接放弃、不写缓存 ——
// 这一轮的账由第一个请求那边记。
func (i *Interceptor) chartPlaylistCached(cacheKey string, ref vChartRef, ctx context.Context) (vPlaylist, error) {
	i.chartFetchMu.Lock()
	if i.chartFetchInFlight == nil {
		i.chartFetchInFlight = map[string]*chartFetchCall{}
	}
	if call, ok := i.chartFetchInFlight[cacheKey]; ok {
		i.chartFetchMu.Unlock()
		select {
		case <-call.done:
			return call.pl, call.err
		case <-ctx.Done():
			return vPlaylist{}, ctx.Err()
		}
	}
	call := &chartFetchCall{done: make(chan struct{})}
	i.chartFetchInFlight[cacheKey] = call
	i.chartFetchMu.Unlock()

	pl, err := i.chartPlaylist(ctx, ref)

	i.chartFetchMu.Lock()
	call.pl, call.err = pl, err
	delete(i.chartFetchInFlight, cacheKey)
	i.chartFetchMu.Unlock()
	close(call.done)
	return pl, err
}

// chartPlaylist 生成一条榜单歌单。
//
// # 取数的 ctx 不跟客户端走
//
// 榜单歌单是**内联在客户端的「歌单列表」请求里**算出来的：客户端问一次列表，
// 我们顺手把每个勾选中的榜取一遍（chartCards）。这意味着客户端一掐断请求
// （关页面 / 切走 / 超时），取数也一起被取消。
//
// 以前这里直接用 `r.Context()`，结果就是「被取消的取数」= 空结果 = 「这个榜是空的」，
// 而空结果会被缓存 5 分钟 —— 用户随手关一下页面，整批榜单就在飞牛音乐里消失 5 分钟，
// 而且「取消注入 → 重新注入」救不回来（缓存键没变、缓存也没清）。
// 2026-12-06 用户报的「已注入的榜单在飞牛音乐里不见了」就是这个。
//
// 所以取数用**脱钩的 ctx**（`context.WithoutCancel` + 自己的超时）：客户端走不走
// 都把榜单取完并缓存下来，下一次请求直接命中缓存，不必重新等上游。
//
// # 为什么**不**再做可播性过滤（2026-10-24 用户拍板）
//
// 以前这里要过 `playableOnly`（只留解析得出直链的），结果网易热歌榜 100 首只
// 显示 36 首、QQ 更少 —— 用户看到的榜单不是真榜单。用户的原话是「比如 100 首，
// 就显示 100 首源歌单，网易有 36 能播，还有 64 就用其他源去补充」。
//
// 所以：**列表按源榜单原样给满**，能不能响交给取音那一层兜（`resolvePlayback`
// 的跨源换源兜底 + 下载链路的 `collectDownloadAttempts`，两条都会去下载源池 /
// 洛雪里找同名同版录音）。代价是极少数歌可能连兜底都找不到 —— 那种才 404。
//
// # 返回值
//
// 第二个返回值是「取数为什么没成」：
//   - nil：取到了（可能是空榜，但那是上游的正常结果）；
//   - `errChartEmpty`：这个榜确实 0 首；
//   - 其他：拉取失败（其中 context.Canceled = 客户端走了，不该进缓存）。
func (i *Interceptor) chartPlaylist(ctx context.Context, ref vChartRef) (vPlaylist, error) {
	// 脱钩 + 自己给超时：客户端取消不影响取数，取完照样缓存。
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), vChartFetchTimeout)
	defer cancel()

	name, _, tracks, err := i.chartFetch(fctx, ref.Source, ref.ID, vChartFetchMax)
	if err != nil {
		if ctx.Err() != nil {
			// 客户端确实走了（关页面 / 切走）：这一轮不算数，不写缓存。
			i.logf("[INTERCEPT] 榜单 %s 取数被客户端取消，本轮不计入缓存", ref.key())
			return vPlaylist{}, ctx.Err()
		}
		i.logf("[INTERCEPT] 榜单 %s 拉取失败：%v", ref.key(), err)
		return vPlaylist{}, fmt.Errorf("拉取失败：%w", err)
	}
	// 上游一次给多少不由我们决定，先按 vChartFetchMax 兜一层。
	if len(tracks) > vChartFetchMax {
		tracks = tracks[:vChartFetchMax]
	}
	tracks = dedupeTracks(tracks)
	if len(tracks) == 0 {
		// 空榜不注入是**刻意**的（宁可少一张卡片，也不要一张点进去什么都没有的卡片），
		// 但必须留痕：这条分支以前一声不响，用户看到的就是「榜单卡片不见了」，
		// 无从判断是「上游挂了」还是「自己关掉了」。
		// 负面结果有 5 分钟缓存（vChartNegTTL），所以这条日志最多每榜每 5 分钟一条。
		i.logf("[INTERCEPT] 榜单 %s 取回 0 首，本次不注入", ref.key())
		return vPlaylist{}, errChartEmpty
	}
	limit := i.chartSizeFor(ref.key())
	if len(tracks) > limit {
		tracks = tracks[:limit]
	}

	name = strings.TrimSpace(name)
	if name == "" {
		// 上游没给名字时用榜 id 兜底，总比卡片上空白强。
		name = ref.key()
	}

	// 时间戳取「今天零点」而不是「现在」：榜单是每天刷新的，卡片上的
	// updatedAt 不该每缓存过期一次就跳一下。
	ts := vChartDayStart()

	return vPlaylist{
		Name:      name,
		CreatedAt: ts,
		UpdatedAt: ts,
		Tracks:    tracks,
	}, nil
}

// chartSizeFor 返回某个榜单**实际显示多少首**（`wy_19723756` → 100）。
//
// 优先级全在配置层（AppConfig.ChartSizeFor），这里只做拦截层的两层兜底：
//   - `chartSize` 没接线（单测 / 极早期构造）→ 用 vChartSize；
//   - 配得比一次能取回的还多 → 夹到 vChartFetchMax（多出来的只会是空）。
//
// 为什么单独成函数：`vPlaylistFor` 的缓存键也要用它 —— 两边各算一次迟早会漂，
// 漂了的表现就是「改完首数，列表跟着变，但缓存还是旧的那份」。
func (i *Interceptor) chartSizeFor(chartID string) int {
	n := vChartSize
	if i.chartSize != nil {
		if v := i.chartSize(chartID); v > 0 {
			n = v
		}
	}
	if n > vChartFetchMax {
		n = vChartFetchMax
	}
	return n
}

// chartCards 并行算出所有已勾选榜单的卡片，返回顺序与勾选顺序一致。
//
// 顺序稳定是有意的：官方歌单列表里卡片的位置不该每次刷新都换一换。
func (i *Interceptor) chartCards(ctx context.Context, r *http.Request) []vPlaylist {
	refs := i.enabledChartRefs()
	if len(refs) == 0 {
		return nil
	}
	pls := make([]vPlaylist, len(refs))
	filled := make([]bool, len(refs))
	errs := make([]error, len(refs))

	var wg sync.WaitGroup
	sem := make(chan struct{}, vChartParallel)
	for n, ref := range refs {
		wg.Add(1)
		go func(n int, ref vChartRef) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			pl, ok, err := i.vPlaylistForErr(ref.guid(), r)
			errs[n] = err
			if ok && len(pl.Tracks) > 0 {
				pls[n] = pl
				filled[n] = true
			}
		}(n, ref)
	}
	wg.Wait()

	i.noteChartRoundOutcome(refs, filled, errs)

	out := make([]vPlaylist, 0, len(refs))
	for n := range pls {
		if filled[n] {
			out = append(out, pls[n])
		}
	}
	return out
}

// noteChartRoundOutcome 看本轮榜单的结果，决定要不要把「空榜缓存」的有效期缩短。
//
// # 为什么需要这一步
//
// 空榜会进 5 分钟的负缓存（vChartNegTTL）。单看一个榜，这缓存是对的：上游抖一下
// 不该让官方前端每次进歌单页都重打一遍所有空榜。但**整批**榜同时挂掉就不是抖动 ——
// 那是环境性问题（上游整体不可用、或取数路径出了问题）。这时让用户干等 5 分钟
// 太过分：他会以为功能坏了。
//
// 折中：**不删除缓存**（否则每次列歌单页都重打一遍上游，一个恒挂的榜会变成
// 上游的 DDoS），而是把这批空格的有效期缩短到 vChartRetryTTL（30 秒）。
// 30 秒之后自动重试 —— 用户顶多看 30 秒的空白，不会被锁死。
//
// 单个榜失败时**不动**：那正是负缓存设计要覆盖的场景（老用例
// TestChartFetchFailureIsCachedButOnlyBriefly 钉的就是它）。
func (i *Interceptor) noteChartRoundOutcome(refs []vChartRef, filled []bool, errs []error) {
	allEmpty := true
	for n := range refs {
		if filled[n] {
			allEmpty = false
			break
		}
	}
	if !allEmpty {
		return
	}
	canceled, failed, empty := 0, 0, 0
	for n := range refs {
		switch {
		case errs[n] == nil:
		case errors.Is(errs[n], errChartEmpty):
			empty++
		case isRequestGone(errs[n]):
			canceled++
		default:
			failed++
		}
	}
	if canceled > 0 {
		// 被取消的本来就没进缓存，这轮不算数；下一次请求自然会重试。
		i.logf("[INTERCEPT] 榜单本轮有 %d 个取数被取消，本次不注入、不写缓存", canceled)
		return
	}
	// 只有一个榜挂掉 = 单点问题，交给负缓存自己扛（5 分钟）。
	if failed < 2 {
		return
	}
	// 整批挂掉：把这批空格的有效期压到 vChartRetryTTL。
	shortened := 0
	for n, ref := range refs {
		if errs[n] == nil || isRequestGone(errs[n]) || errors.Is(errs[n], errChartEmpty) {
			continue
		}
		key := ref.guid() + "#" + itoa(i.chartSizeFor(ref.key()))
		i.vMu.Lock()
		if e, ok := i.vCache[key]; ok && len(e.pl.Tracks) == 0 {
			e.ttl = vChartRetryTTL
			e.ts = time.Now()
			i.vCache[key] = e
			shortened++
		}
		i.vMu.Unlock()
	}
	if shortened > 0 {
		i.logf("[INTERCEPT] 榜单本轮 %d 个全部拉取失败（空榜 %d 个），空榜缓存有效期缩到 %s，下次请求会自动重试",
			failed, empty, vChartRetryTTL)
	}
}

// vChartDayStart 返回本地时区今天 00:00 的 Unix 时间戳。
//
// 不能用 `time.Now().Truncate(24*time.Hour)` —— `Truncate` 是相对**绝对时间**
// （UTC 零时）截断的，在东八区会得到当天 08:00。
func vChartDayStart() int64 {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
}

// ── 榜单内容：走本机回环 ────────────────────────────────────────────────

// chartDetailViaLocalAPI 从本机曲率后端的 `/api/charts/detail` 取一条榜单。
//
// # 为什么走 HTTP 而不是直接调 `pkg/charts`
//
// 那边四个平台的详情抓取都是「解析完直接写 http.ResponseWriter」的形态，要拿到
// 数据得把四个函数都拆成「取数 + 写响应」两半 —— 那是重写几百行解析代码的风险，
// 而这条路的成本只是一次本机回环请求。解析代码只留一份，行为天然一致。
//
// 地址用的是启动时定死的 `LocalAPI`（回环），**不接受请求里的任何 host** ——
// 这条通道不引入 SSRF 面。
func (i *Interceptor) chartDetailViaLocalAPI(ctx context.Context, source, id string, limit int) (string, string, []online.Track, error) {
	if i.localAPI == "" {
		return "", "", nil, errors.New("本机曲率后端地址未知（未接线 LocalAPI）")
	}
	endpoint := i.localAPI + "/api/charts/detail?source=" + urlQueryEscape(source) + "&id=" + urlQueryEscape(id)
	req, err := i.newLocalRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", nil, err
	}
	resp, err := online.SharedClient().Do(req)
	if err != nil {
		return "", "", nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", "", nil, fmt.Errorf("榜单接口返回 HTTP %d", resp.StatusCode)
	}

	var payload chartDetailPayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return "", "", nil, err
	}
	if payload.Code != 200 {
		return "", "", nil, fmt.Errorf("榜单接口返回 code=%d", payload.Code)
	}

	songs := payload.Data.Songs
	if limit > 0 && len(songs) > limit {
		songs = songs[:limit]
	}
	tracks := make([]online.Track, 0, len(songs))
	for _, s := range songs {
		if t, ok := s.track(source); ok {
			tracks = append(tracks, t)
		}
	}
	return payload.Data.Name, payload.Data.Cover, tracks, nil
}

// chartDetailPayload 是 `/api/charts/detail` 的响应形状（只取我们用的字段）。
type chartDetailPayload struct {
	Code int `json:"code"`
	Data struct {
		Name  string          `json:"name"`
		Cover string          `json:"cover"`
		Songs []chartSongItem `json:"songs"`
	} `json:"data"`
}

// chartSongItem 是 `pkg/charts` 的 `ChartSongItem`（字段名与那边一致）。
type chartSongItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Singer   string `json:"singer"`
	Album    string `json:"album"`
	Duration int    `json:"duration"`
	Cover    string `json:"cover"`
	Source   string `json:"source"`
	Songmid  string `json:"songmid"`
}

// track 把榜单曲目转成在线曲目。
//
// 平台内 id 优先用 `songmid`（QQ 侧它是真主键），没有才从 `id` 上剥平台前缀：
// `pkg/charts` 的 `id` 是 `<平台>_<平台内 id>` 的复合形态（如 `wy_1234567`），
// 直接当平台内 id 用会让解析器拿着 `wy_1234567` 去问网易要 `1234567`，必然失败。
func (s chartSongItem) track(fallbackSource string) (online.Track, bool) {
	src := strings.ToLower(strings.TrimSpace(s.Source))
	if src == "" {
		src = fallbackSource
	}
	if !vChartPlatforms[src] {
		return online.Track{}, false
	}

	pid := strings.TrimSpace(s.Songmid)
	if pid == "" {
		pid = strings.TrimPrefix(strings.TrimSpace(s.ID), src+"_")
	}
	title := strings.TrimSpace(s.Name)
	if pid == "" || title == "" {
		return online.Track{}, false
	}

	return online.Track{
		Platform:   src,
		PlatformID: pid,
		Title:      title,
		// 复用搜索那条路的拆分规则（search.go 的 splitArtists）：榜单曲目的
		// `singer` 在 `pkg/charts` 里就是用 `, ` 拼出来的，与搜索结果同一来源。
		// 一个包内两套拆分规则比「AC/DC 被拆开」更让人困惑。
		Artists:  splitArtists(s.Singer),
		Album:    strings.TrimSpace(s.Album),
		Duration: s.Duration,
		CoverURL: strings.TrimSpace(s.Cover),
	}.Normalized(), true
}
