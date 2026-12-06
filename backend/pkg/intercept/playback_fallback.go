package intercept

// 试听的「跨源兜底」：本平台解析不出直链时，去下载源池 / 洛雪里找同名同版录音。
//
// # 为什么要它（2026-10-24 用户拍板）
//
// 用户原话：「网易云不能播放的歌曲，用其他源代替。飞牛音乐上显示歌单还是保证
// 是真实，歌曲都在的状态。比如 100 首，就显示 100 首源歌单，网易有 36 能播，
// 还有 64 就用其他源去补充」。
//
// 于是榜单 / 在线歌单**不再**按可播性过滤（见 vchart.go 的 chartPlaylist），
// 列表按源榜单原样给满。代价是列表里会出现本平台拿不到直链的曲目 —— 这一步
// 就是那 64 首的出路。
//
// # 判据与下载完全共用
//
// 候选来自 `rankedSources`（acquire.go），匹配判据是 sameTitle + 时长对得上，
// 与「收藏自动下载」「注入页点下载」是同一份代码。这样不会出现「下载找得到、
// 试听找不到」这种两套语义 —— 那是最容易让用户觉得「随机抽风」的一类 bug。
//
// # 为什么带缓存
//
// 一次跨源搜索要并发打四五个源（musicdl 单条约 16s 才返回），放在**首次播放**
// 的路径上是实打实的等待。而同一首歌会被反复播（拖动进度条、切歌回来、多端）。
// 所以：
//   - 找得到的缓存 30 分钟（与榜单缓存同量级）；
//   - 找不到的也缓存 5 分钟 —— 一首全平台都没有的歌，不该每次播放都白搜一遍；
//   - 搜索超时**不**写缓存（那只是这次没等到，不代表没有）。

import (
	"context"
	"strings"
	"time"

	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
)

const (
	// fbCacheTTL 是「找得到替代源」的缓存时长。
	fbCacheTTL = 30 * time.Minute
	// fbNegTTL 是「找不到替代源」的缓存时长。
	fbNegTTL = 5 * time.Minute
	// fbCacheMax 是缓存条数上限（一首一条，1024 条足够覆盖几天的试听）。
	fbCacheMax = 1024
	// fbCandidates 是一次兜底最多记住几个候选源。
	//
	// 3 个：候选按优先级排过序，前三个都不行基本就是「这首歌哪都没有」。
	// 再多只是把首次播放的等待拉长，命中率提升很有限。
	fbCandidates = 3
	// fbBudget 是一次兜底搜索的时间上限。
	//
	// 取流那条路整体是 20s（见 stream.go），这里留 12s 给它 —— 超了就放弃，
	// 让上层按「播不了」处理，而不是把一次播放拖到二十几秒。
	fbBudget = 12 * time.Second
	// fbSourceBudget 是快腿里**单个源**最多等多久。
	//
	// 5s 是从真机逐源实测倒推的（2026-12-01，关键词「晴天 周杰伦」、每源 1 条）：
	// 快的源 bodian 0.7s / xmfwav 1.1s / mitu 2.6s / gequhai 2.6s / apple 3.5s /
	// lizhi 4.5s，慢的 bi 45s、kw 直接不返回。5s 能装下所有「能用的源」，
	// 又不会让一两个坏源把整次播放拖死。
	fbSourceBudget = 5 * time.Second
	// fbFastGrace 是拿到第一个候选之后，再给同样快的兄弟源留的宽限。
	//
	// 有它才能既「先到先用」又「在几个快源里挑最好的」：第一个候选一到就再等
	// 1.2s，这段时间里陆续回来的快源结果一起参与排序；1.2s 一到立刻返回。
	fbFastGrace = 1200 * time.Millisecond
)

// fbEntry 是一条兜底缓存。
type fbEntry struct {
	tracks []online.Track
	expire time.Time
}

// resolvePlaybackFallback 找一条**第三方**的录音顶上，拿到第一条能播的就收手。
//
// 顺序：先问洛雪（同 id 直问，不用搜，最快）→ 再走候选清单（洛雪 / 下载源池，
// 由 rankedSources 按同名同时长筛出来）。
//
// ⚠️ 这里**故意不挑最高档**：以前是「候选逐个试到最高档为止」，用户点一首歌要等
// 十几秒才出声。现在只要 accept 认了就用 —— 快比高优先（用户 2026-11-30 定的口径）。
// 想看档位的话，`setNowPlaying` 会如实记下这次到底用了哪一档。
func (i *Interceptor) resolvePlaybackFallback(ctx context.Context, t online.Track, tiers []string, accept func(online.Track, *online.Resolved) bool) (online.Track, *online.Resolved, bool) {
	if i.lxResolve != nil && ctx.Err() == nil {
		res, err := i.lxProbe(ctx, t, tiers)
		if err == nil && res != nil {
			c := lxTrackOf(t, res.Tier)
			if accept(c, res) {
				return c, res, true
			}
		}
	}
	for _, c := range i.playbackFallbacks(ctx, t) {
		if ctx.Err() != nil {
			break
		}
		res, err := i.pool.ResolveLadder(ctx, c.Platform, c.PlatformID, tiers)
		if err == nil && accept(c, res) {
			return c, res, true
		}
	}
	return online.Track{}, nil, false
}

// rankedSourcesFast 是 rankedSources 的「快腿」，只给播放兜底用。
//
// 与下载那条慢腿的三处差别，全部围绕一件事：**用户点下播放，慢源不该收全场的票**。
//
//  1. 每个源只要 1 条。musicdl 每搜到一条就要串十几个第三方站去解析直链（单条 16s
//     量级），3 条就是三倍。判断「有没有同版录音」一条就够（见 provider.go 的
//     musicDLPlatformSearcher：ctx 里带预算时它自己也会把条数夹到 1）。
//  2. ctx 里挂单源预算（online.WithSourceBudget）。预算沿 ctx 传到 musicdl 那条链路，
//     变成每个源各自的 HTTP 超时 —— 坏源（bi 45s、kw 不返回）到点自己烂掉，
//     好源照常出结果。这是全局唯一能「按源」下刀的地方。
//  3. 不等所有源。第一个过筛候选一到，再给同样快的兄弟源 fbFastGrace 的宽限，
//     然后立刻返回。慢腿的 wg.Wait() 在这里是致命的：它等最慢的那一个。
//
// ⚠️ 宁可拿到次优档也要先出声（用户 2026-11-30 定的口径）：返回的列表已经按音质
// 排过序，但排序的只是「这段时间内回来的那几条」，不是全池。
func (i *Interceptor) rankedSourcesFast(ctx context.Context, title, artist string, wantSec int) []online.Track {
	return i.rankedSourcesWindow(ctx, title, artist, wantSec, fbFastGrace)
}

// rankedSourcesWindow 是快腿的通用形态。graceWin > 0 = 第一个命中后再等 graceWin 就返回
// （播放要抢时间）；graceWin <= 0 = 等所有源回来（列表要给人挑，少一条就少一个选择）。
//
// 两种情况都受同一套约束：每源 1 条、单源预算 fbSourceBudget、ctx 到点把已拿到的交出去。
func (i *Interceptor) rankedSourcesWindow(ctx context.Context, title, artist string, wantSec int, graceWin time.Duration) []online.Track {
	plats := i.searchPlatforms()
	keyword := strings.TrimSpace(title + " " + artist)
	lxOn := i.lxSearch != nil
	if keyword == "" || (len(plats) == 0 && !lxOn) {
		return nil
	}
	sctx := online.WithSourceBudget(ctx, fbSourceBudget)
	accept := sourceAccept(title, wantSec)

	// 每个源一条 goroutine，结果谁先回来谁先进 channel。容量按发送方数量给足，
	// 中途返回时剩下的 goroutine 直接写完就走，不会漏在 channel 上。
	ch := make(chan []search.UnifiedSong, len(plats)+1)
	for _, p := range plats {
		go func(p string) {
			ch <- i.searchCtx(sctx, keyword, p, 1, 3)
		}(p)
	}
	if lxOn {
		go func() {
			ch <- i.lxCandidates(sctx, keyword)
		}()
	}
	pending := len(plats)
	if lxOn {
		pending++
	}

	// 宽限计时器：未命中时停着（graceC 为 nil，select 里等于不存在）。
	grace := time.NewTimer(time.Hour)
	if !grace.Stop() {
		<-grace.C
	}
	defer grace.Stop()
	var graceC <-chan time.Time

	matched := make([]search.UnifiedSong, 0, len(plats)+1)
	for ; pending > 0; pending-- {
		select {
		case songs := <-ch:
			for _, s := range songs {
				if accept(s) {
					matched = append(matched, s)
				}
			}
			if len(matched) > 0 && graceC == nil && graceWin > 0 {
				grace.Reset(graceWin)
				graceC = grace.C
			}
		case <-graceC:
			return i.tracksFromSongs(matched)
		case <-ctx.Done():
			// 到点了也要把已经拿到的交出去 —— 有一条能播的就不该算「没有」。
			return i.tracksFromSongs(matched)
		}
	}
	return i.tracksFromSongs(matched)
}

// playbackFallbacks 返回这首歌的兜底候选（已按优先级排序、可能有缓存）。
//
// 返回空 = 这首歌在池里找不到同版录音（或池压根没配）。
func (i *Interceptor) playbackFallbacks(ctx context.Context, t online.Track) []online.Track {
	key := t.RealID()
	if key == "" {
		return nil
	}
	if list, ok := i.fbLookup(key); ok {
		return list
	}

	// 池是空的（没开外挂音源、也没接洛雪）→ 一次搜索都不发。
	// 这条必须先判：rankedSources 在两边都空时会直接返回 nil，
	// 但**只有**在 keyword 非空时才这么判 —— 这里自己再看一眼更省事。
	if len(i.downloadSources()) == 0 && i.lxSearch == nil {
		return nil
	}
	if t.Title == "" {
		return nil
	}

	sctx, cancel := context.WithTimeout(ctx, fbBudget)
	defer cancel()

	// 走「快腿」而不是 rankedSources：播放这条路上，等最慢的那个源就是等 45s。
	// 快腿的差别只有三处（每源 1 条、单源预算、先到先用），见 rankedSourcesFast。
	done := make(chan []online.Track, 1)
	go func() {
		done <- i.rankedSourcesFast(sctx, t.Title, t.Artist(), t.Duration)
	}()

	var ranked []online.Track
	select {
	case ranked = <-done:
	case <-sctx.Done():
		// 快腿自己会在 ctx 到点时把**已经拿到的**交出去（见 rankedSourcesFast 的
		// ctx.Done 分支），所以这里再给它一点时间把结论送过来 —— 一条能播的候选
		// 不该因为「另一个源完全不理会 ctx」被丢掉。
		select {
		case ranked = <-done:
		case <-time.After(200 * time.Millisecond):
			return nil
		}
	}

	out := make([]online.Track, 0, fbCandidates)
	dlSources := i.downloadSources()
	for _, c := range ranked {
		if (c.Platform == t.Platform && c.PlatformID == t.PlatformID) ||
			channelOfCandidate(c.Platform, dlSources) == dlChanNative ||
			(len(t.Artists) > 0 && len(c.Artists) > 0 && !artistOverlap(t.Artists, c.Artists)) {
			continue
		}
		out = append(out, c)
		if len(out) >= fbCandidates {
			break
		}
	}
	if sctx.Err() == nil {
		i.fbStore(key, out)
	}
	return out
}

// SameRecordingCandidates 是「同名同版」候选：洛雪 + 外挂池里按歌名、歌手、时长匹配到的
// 同一份录音。
//
// 与播放兜底共用同一份检索，但用途不同，所以走 graceWin = 0（等所有源回来）：这份列表是
// 给人挑的，慢源晚到一条就少一个选择；播放那边反过来要抢时间。
//
// **它不做原唱核验**：洛雪 / musicdl 的响应里没有 originCoverType 这类字段，核验不了。
// 所以它只回答「哪里能拿到这份录音」，不回答「这是不是原唱发行版」—— Live 替换的界面
// 必须把这两件事分开写清楚（见 pkg/api/live.go 的 liveCandidate.Verified）。
func (i *Interceptor) SameRecordingCandidates(ctx context.Context, title, artist string, wantSec int) []online.Track {
	if strings.TrimSpace(title) == "" {
		return nil
	}
	return i.rankedSourcesWindow(ctx, title, artist, wantSec, 0)
}

// fbLookup 读缓存。第二个返回值 = 命中（空列表也算命中 = 「确认找不到」）。
func (i *Interceptor) fbLookup(key string) ([]online.Track, bool) {
	i.fbMu.Lock()
	defer i.fbMu.Unlock()
	e, ok := i.fbCache[key]
	if !ok {
		return nil, false
	}
	if time.Now().After(e.expire) {
		delete(i.fbCache, key)
		return nil, false
	}
	return e.tracks, true
}

// fbStore 写缓存。空结果用更短的寿命。
func (i *Interceptor) fbStore(key string, tracks []online.Track) {
	ttl := fbCacheTTL
	if len(tracks) == 0 {
		ttl = fbNegTTL
	}
	i.fbMu.Lock()
	defer i.fbMu.Unlock()
	if i.fbCache == nil {
		i.fbCache = make(map[string]fbEntry, 16)
	}
	if len(i.fbCache) >= fbCacheMax {
		now := time.Now()
		for k, e := range i.fbCache {
			if now.After(e.expire) {
				delete(i.fbCache, k)
			}
		}
		// 清完还是满的（全都没过期）→ 整体丢掉重建。这张表只是加速，
		// 丢掉的代价是下一次播放多搜一轮，比在遍历里挑最旧一条便宜。
		if len(i.fbCache) >= fbCacheMax {
			i.fbCache = make(map[string]fbEntry, 16)
		}
	}
	i.fbCache[key] = fbEntry{tracks: tracks, expire: time.Now().Add(ttl)}
}
