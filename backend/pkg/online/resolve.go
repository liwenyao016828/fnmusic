package online

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"fn-lx-player/pkg/useragent"
)

// Resolved 是一条解析出来的可播放直链。
type Resolved struct {
	URL     string
	Format  string // mp3 / flac / m4a / aac …
	Size    int64  // 字节；0 = 平台没给
	Bitrate int    // bps；0 = 平台没给
	Expires time.Time
	// Preview 表示上游**明说**这条是试听片段（不是我们猜的）。
	//
	// 判据只看上游的显式标记：网易云的 `freeTrialInfo` 非空即试听版。它出现时这条
	// 直链再快也不能算「播得了」—— 用户听到的是 30 秒就断，比慢更难接受。
	Preview bool
	// Tier 是**实际拿到**的档位（见 tier.go）。空 = 这个解析器不回读、也推不出来。
	//
	// ⚠️ 它**不一定**等于请求的档位：网易的免登录接口在要无损时会**静默降级**成
	// exhigh（320k mp3）—— 不报错、不给 null，只把 level 改写回来。所以档位只有
	// 回读才算数，界面也据此如实显示（「请求无损、实际 320k」不该被说成无损）。
	Tier string

	// Headers 是解析器随直链一起给出的**媒体头**，只透传白名单里的两项：
	// Referer 与 User-Agent。其余头（Cookie、签名之类）一律丢弃 ——
	// 只有白名单项会进到取媒体的请求里，见 intercept.applyMediaHeaders。
	//
	// 为什么要有：很多 CDN 的防盗链是**按来源站校验**的，脚本给的直链配的头
	// 和默认值不一致时，探活与取流会拿不同 UA/Referer 去敲同一个链接 ——
	// 探活通过了、播放却 403，症状像「源站抽风」。统一从解析结果带着走。
	Headers map[string]string
}

// MediaHeaders 从原始头表里抽出允许透传的媒体头。
//
// 键名大小写不敏感（CDN 端不区分）；两个白名单头都没有时返回 nil，
// 调用方就该回落到默认值，而不是塞空 map。
func MediaHeaders(raw map[string]string) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range raw {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		// 归一成标准写法（小写键），调用方一律按 "referer" / "user-agent" 查。
		switch strings.ToLower(k) {
		case "referer":
			out["referer"] = v
		case "user-agent":
			out["user-agent"] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ErrNotPlayable 表示平台**明确**说这条曲目不可播（收费 / 无版权 / 地区限制）。
//
// 与「网络出错了」必须分开：前者是稳定结论、可以进负缓存；后者是临时故障、
// 不该被当成「这首歌不能听」。fnmusic-ext 在熔断器里也做了同样的区分
// （「解析干净但媒体不可用不算源故障」）。
var ErrNotPlayable = errors.New("曲目在该平台不可播放")

// ErrNoResolver 表示该平台没有注册解析器。
var ErrNoResolver = errors.New("该平台没有可用的直链解析器")

// ErrTransient 表示「这次没拿到直链，但这不是这首歌的结论」——
// 宿主没起、请求超时、连接被重置、上游 5xx 都属于这一类。
//
// 它和 ErrNotPlayable 的差别只在**要不要记住**：
//   - 上层（Ladder / 候选链）对它和 ErrNotPlayable 一样**立刻放弃当前候选**，
//     不要拿同一批脚本再问三档 —— 那只是把等待乘三，拿到的还是同样的失败；
//   - 但池**不许**把它写进负缓存。以前洛雪宿主一超时（或 node 进程刚好没起），
//     这条曲目就会被记成「不可播」5 分钟：用户重试多少次都没用，只能等缓存过期，
//     表现是「刚才还能听，突然整整 5 分钟全都是播放失败」。
var ErrTransient = errors.New("音源暂时取不到直链，稍后重试")

// Resolver 解析某个平台的一条曲目。
//
// 平台内 id 一律取曲率既有搜索层的 `UnifiedSong.Songmid` —— 那一层已经把
// 四家的原生 id 都归一到了这个字段（网易 song id、QQ songmid、酷狗 file hash、
// 酷我 rid）。
type Resolver interface {
	// Platform 返回平台代号（wy / tx / kg / kw）。
	Platform() string
	// Resolve 解析单条；平台明确不可播时返回 ErrNotPlayable。
	Resolve(ctx context.Context, platformID string) (*Resolved, error)
	// ResolveBatch 批量解析，只返回**能解析出**的那些。
	//
	// 批量是硬需求不是优化：搜索结果一页 20 条，逐条解析就是 20 次往返；
	// 而网易与 QQ 的接口都原生支持一次问多条。搜索时用它做「可播性过滤」，
	// 保证「搜得到就点得动」。
	ResolveBatch(ctx context.Context, platformIDs []string) (map[string]*Resolved, error)
}

// Query 是解析一条曲目所需的**最小上下文**。
//
// ID 是平台内 id（`UnifiedSong.Songmid`）；Title / Artist 只有需要「回搜」的
// 解析器才用得上，见 QueryResolver。
type Query struct {
	ID     string
	Title  string
	Artist string
}

// QueryResolver 是 Resolver 的**可选扩展**：解析时还需要歌名 / 歌手。
//
// # 为什么要有它
//
// musicdl 这类外挂解析器拿到的是**搜索结果对象上的直链** —— 只给一个平台内 id
// 它无法反查，只能(a)长期缓存搜索结果，或(b)拿关键词回搜一次。(a) 的代价是
// 进程一重启，所有已入库曲目全部解析失败；所以我们让 sidecar 走 (b)，而这需要
// 把歌名/歌手一起传下去。
//
// 原生解析器（wy / tx）按 id 就能直查，**不需要**实现这个接口 —— 于是「要不要
// 关键词」变成每个解析器自己的选择，而不是把关键词硬塞进所有人的签名里
// （那会改动两个既有实现与它们的全部用例）。
type QueryResolver interface {
	ResolveQueries(ctx context.Context, queries []Query) (map[string]*Resolved, error)
}

// 解析结果的缓存时长。
//
// 正面结果 5 分钟：直链本身有时效（网易的 URL 路径里带时间戳，约 20 分钟失效；
// QQ 的 vkey 更长），5 分钟是个安全水位 —— 缓存过期后重新解析一次即可。
//
// 负面结果也缓存：QQ 未登录时约三分之二的曲目返回受限，不缓存的话每次搜索
// 都要为这些曲目重新往返一轮。
const (
	resolveCacheTTL = 5 * time.Minute
	resolveNegTTL   = 5 * time.Minute
)

// Pool 是按平台分派的解析器集合，带结果缓存。
type Pool struct {
	mu        sync.RWMutex
	resolvers map[string]Resolver
	cache     map[string]cacheEntry
	// inflight 记录**正在解析中**的同键请求（M2：同键并发合并）。
	// cache 只护「已完成的结论」；没有它，同一首歌被并发问 3 次就会打出
	// 3 次上游请求 —— 既浪费配额，也可能触发限流。这里让后来者等第一个的结果。
	inflight map[string]*inflightCall
}

// inflightCall 是一次在途解析。done 关闭后 res/err 就可读。
type inflightCall struct {
	done chan struct{}
	res  *Resolved
	err  error
}

type cacheEntry struct {
	res *Resolved // nil 表示「已确认不可用」（具体原因见 err）
	// err 记的是当时那个**稳定结论**：ErrNotPlayable（曲目不可播）或
	// ErrTierUnavailable（这一档没有）。为什么要存错误本身而不是一个布尔：
	// 阶梯要靠它决定「降一档继续」还是「这首歌别试了」—— 混成一个的表现是
	// 只有 128k 的歌会直接报「播不了」，而不是降档播出来。
	err    error
	expire time.Time
}

// NewPool 组装一个解析器池。同名平台后注册的覆盖先注册的。
func NewPool(resolvers ...Resolver) *Pool {
	p := &Pool{
		resolvers: make(map[string]Resolver, len(resolvers)),
		cache:     make(map[string]cacheEntry, 256),
		inflight:  make(map[string]*inflightCall, 16),
	}
	for _, r := range resolvers {
		if r != nil {
			p.resolvers[r.Platform()] = r
		}
	}
	return p
}

// Register 追加（或替换）一个平台的解析器。
//
// 为什么需要它：外挂解析器（musicdl sidecar）覆盖哪些平台是**配置**决定的，
// 而配置能在运行时改 —— 只能在构造时一次性传进去的话，改平台就得重启进程。
func (p *Pool) Register(r Resolver) {
	if r == nil || r.Platform() == "" {
		return
	}
	p.mu.Lock()
	p.resolvers[r.Platform()] = r
	p.mu.Unlock()
}

// Unregister 摘掉某个平台的解析器（sidecar 关掉时用）。
//
// 只摘解析器，**不动缓存** —— 缓存里那几条结果仍然有效（直链 5 分钟就过期），
// 清掉反而会让「刚关掉 sidecar」的那一下把所有已缓存的解析结果丢掉。
func (p *Pool) Unregister(platform string) {
	p.mu.Lock()
	delete(p.resolvers, platform)
	p.mu.Unlock()
}

// Platforms 返回已注册的平台代号。
func (p *Pool) Platforms() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]string, 0, len(p.resolvers))
	for k := range p.resolvers {
		out = append(out, k)
	}
	return out
}

// Resolver 返回某个平台的解析器本人（没有则 nil）。
//
// 给需要**绕开缓存**的调用方用：比如下载队列的降级兜底 —— 阶梯刚把
// ErrTierUnavailable 负缓存进键里，任何走缓存的问法都会直接吃到那份
// 「判死」，兜底就永远问不出「平台其实还有一档」这个事实。
func (p *Pool) Resolver(platform string) Resolver {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.resolvers[platform]
}

// Supports 报告该平台是否有解析器。
func (p *Pool) Supports(platform string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, ok := p.resolvers[platform]
	return ok
}

// ResolveBypassingLadderCache 绕开缓存，直接问解析器本人「平台实际能给哪一档」。
//
// # 为什么必须绕开缓存
//
// `ResolveLadder` 问完一档没拿到就把 `ErrTierUnavailable` **负缓存**进
// `platform\x00id\x00<tier>`。之后任何走缓存的问法都会直接吃到那份「判死」，
// 于是「降级兜底」永远问不出「平台其实还有一档」这个事实 —— 下载队列那边
// 2026-10-30 的两条失败任务就是这么来的。
//
// 裸 `Resolve` 的键（`platform\x00id`）也不干净：它会被别的入口（试听、
// 搜索批解）写上无关结论。所以这里直接拿 `Resolver(platform)` 问本人，
// 一个缓存都不碰。
//
// 语义是 `Pool.Resolve` 的：**让平台自己挑**它能给的那一档 —— 有 TierResolver
// 时先按 `want` 点名问一次（平台静默降级也算成功），不行再裸问一次。
// 返回的 `Resolved.Tier` 是平台**实际**回读的档位，调用方据此判断降了多少。
func (p *Pool) ResolveBypassingLadderCache(ctx context.Context, platform, platformID, want string) (*Resolved, error) {
	if p == nil {
		return nil, ErrNoResolver
	}
	if platformID == "" {
		return nil, fmt.Errorf("空的平台内 id")
	}
	r := p.Resolver(platform)
	if r == nil {
		return nil, ErrNoResolver
	}
	if tr, ok := r.(TierResolver); ok && strings.TrimSpace(want) != "" {
		if res, err := tr.ResolveAtTier(ctx, platformID, want); err == nil && res != nil && strings.TrimSpace(res.URL) != "" {
			return res, nil
		}
	}
	if res, err := r.Resolve(ctx, platformID); err == nil && res != nil && strings.TrimSpace(res.URL) != "" {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return nil, ErrTierUnavailable
}

// doResolve 在缓存未命中时执行解析，并合并同键的并发请求（singleflight）。
//
// 第一个到达的成为 leader：建一个 call 放进 inflight，真正去打解析器；
// 同键后到的变成 follower：等 leader 的 done 关闭，直接拿它的结果。
// 这样一首歌同时被播放 + 下载 + 边听边存问到时，只打一次上游。
//
// resolve 是真正的解析动作，由调用方闭包提供（Resolve 与 ResolveTier 各自的逻辑不同）。
func (p *Pool) doResolve(ctx context.Context, key string, resolve func() (*Resolved, error)) (*Resolved, error) {
	// 注册或认领在途请求。注意 ctx 只由 leader 使用 —— follower 等的是
	// leader 的结果，不能因为自己先取消就把 leader 的结果丢掉。
	p.mu.Lock()
	if call, ok := p.inflight[key]; ok {
		p.mu.Unlock()
		select {
		case <-call.done:
			return call.res, call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &inflightCall{done: make(chan struct{})}
	p.inflight[key] = call
	p.mu.Unlock()

	// leader：无论成功失败都要收尾 —— 关闭 done 并摘掉 inflight，
	// 否则 follower 会永远卡住、后续请求也一直认领这个死 call。
	res, err := resolve()
	p.store(key, res, err)

	p.mu.Lock()
	call.res, call.err = res, err
	delete(p.inflight, key)
	close(call.done)
	p.mu.Unlock()
	return res, err
}

// Resolve 解析一条曲目，带缓存。
func (p *Pool) Resolve(ctx context.Context, platform, platformID string) (*Resolved, error) {
	if platformID == "" {
		return nil, fmt.Errorf("空的平台内 id")
	}
	key := platform + "\x00" + platformID
	if res, hit, miss := p.fromCache(key); hit {
		return res, miss
	}

	return p.doResolve(ctx, key, func() (*Resolved, error) {
		p.mu.RLock()
		r, ok := p.resolvers[platform]
		p.mu.RUnlock()
		if !ok {
			return nil, ErrNoResolver
		}
		return r.Resolve(ctx, platformID)
	})
}

// ResolveMany 批量解析同一平台的一批曲目，只返回能解析出的那些。
//
// 命中缓存的直接拿；未命中的才打一次批量请求。这样重复搜索同一个关键词时
// 上游压力接近零。
func (p *Pool) ResolveMany(ctx context.Context, platform string, platformIDs []string) map[string]*Resolved {
	return p.resolveIDs(ctx, platform, platformIDs, nil)
}

// ResolveTracks 批量解析一批**完整曲目**（带歌名/歌手）。
//
// 与 ResolveMany 的唯一差别：它能把关键词一路传到实现了 QueryResolver 的解析器
// 手里（musicdl 那类需要回搜的）。没有 QueryResolver 时行为与 ResolveMany 完全一致。
//
// 为什么单独开一个方法而不是改 ResolveMany 的签名：既有调用点（搜索合并、歌单与
// 榜单的可播性过滤）手里大多只有 id，改签名会把它们全部卷进来 —— 而它们**不需要**
// 这个能力。
func (p *Pool) ResolveTracks(ctx context.Context, platform string, tracks []Track) map[string]*Resolved {
	ids := make([]string, 0, len(tracks))
	queries := make(map[string]Query, len(tracks))
	for _, t := range tracks {
		id := strings.TrimSpace(t.PlatformID)
		if id == "" {
			continue
		}
		ids = append(ids, id)
		if _, seen := queries[id]; !seen {
			queries[id] = Query{ID: id, Title: t.Title, Artist: t.Artist()}
		}
	}
	return p.resolveIDs(ctx, platform, ids, queries)
}

// resolveIDs 是 ResolveMany / ResolveTracks 的公共实现。
//
// queries 非空且该平台的解析器实现了 QueryResolver 时走带关键词的那条路。
func (p *Pool) resolveIDs(ctx context.Context, platform string, platformIDs []string, queries map[string]Query) map[string]*Resolved {
	out := make(map[string]*Resolved, len(platformIDs))
	if len(platformIDs) == 0 {
		return out
	}

	pending := make([]string, 0, len(platformIDs))
	seen := make(map[string]bool, len(platformIDs))
	for _, id := range platformIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		key := platform + "\x00" + id
		if res, hit, _ := p.fromCache(key); hit {
			if res != nil {
				out[id] = res
			}
			continue
		}
		pending = append(pending, id)
	}
	if len(pending) == 0 {
		return out
	}

	p.mu.RLock()
	r, ok := p.resolvers[platform]
	p.mu.RUnlock()
	if !ok {
		return out
	}

	var got map[string]*Resolved
	var err error
	if qr, ok := r.(QueryResolver); ok && len(queries) > 0 {
		qs := make([]Query, 0, len(pending))
		for _, id := range pending {
			if q, ok := queries[id]; ok {
				qs = append(qs, q)
				continue
			}
			qs = append(qs, Query{ID: id})
		}
		got, err = qr.ResolveQueries(ctx, qs)
	} else {
		got, err = r.ResolveBatch(ctx, pending)
	}
	if err != nil && len(got) == 0 {
		// 整批失败：不写负缓存 —— 这可能只是网络抖动，不该让这批曲目在
		// 接下来的五分钟里都「不可播」。
		return out
	}
	for _, id := range pending {
		if res, ok := got[id]; ok {
			p.store(platform+"\x00"+id, res, nil)
			out[id] = res
			continue
		}
		// 批量接口没给这条 → 平台明确不可播（网易与 QQ 都是「能解析就一定有
		// 条目」，缺条目等价于不可播）。
		p.store(platform+"\x00"+id, nil, ErrNotPlayable)
	}
	return out
}

// fromCache 查缓存。hit=true 表示命中；miss 是当时记下的错误（可能是 nil）。
func (p *Pool) fromCache(key string) (res *Resolved, hit bool, miss error) {
	p.mu.RLock()
	e, ok := p.cache[key]
	p.mu.RUnlock()
	if !ok || time.Now().After(e.expire) {
		return nil, false, nil
	}
	return e.res, true, e.err
}

// store 写缓存。只有「确定」的结论才进缓存：成功，或平台明确说不可播 / 没有这一档。
// 其它错误（网络、超时）不缓存，让下一次能重试。
func (p *Pool) store(key string, res *Resolved, err error) {
	switch {
	case err == nil && res != nil:
		// 短效直链按它自己的过期时间缓存（M3）：CDN 签名 URL 可能只有
		// 几分钟寿命，固定 5 分钟会把死链当好链继续发。平台没说过期时间
		// 才用默认 TTL。
		ttl := resolveCacheTTL
		if !res.Expires.IsZero() {
			// 留 10% 余量：宁可早过期重新解析，也不要拿着临界链去敲 CDN。
			life := time.Until(res.Expires)
			if life > 0 && life < ttl {
				ttl = life - life/10
			}
		}
		p.mu.Lock()
		p.cache[key] = cacheEntry{res: res, expire: time.Now().Add(ttl)}
		p.mu.Unlock()
	case errors.Is(err, ErrNotPlayable), errors.Is(err, ErrTierUnavailable):
		// 只把**稳定结论**写进负缓存：平台明确说没版权、或明确没有这一档。
		p.mu.Lock()
		p.cache[key] = cacheEntry{err: err, expire: time.Now().Add(resolveNegTTL)}
		p.mu.Unlock()
	default:
		// 其它错误（含 ErrTransient：宿主没起 / 超时 / 5xx）**一律不缓存**。
		// 把它们记住的代价是「一次网络抖动 = 这首歌 5 分钟不能听」，
		// 而重算一次的成本只是多打一次请求。
	}
}

// Invalidate 丢掉一条（或一整档）缓存结论，下次解析重新打上游。
//
// 什么时候用（M3）：媒体拉流失败（403/404）说明缓存里的直链已经死了 ——
// 那条 URL 是 CDN 按分钟签发的，解析成功不代表现在还能取。不清掉的话，
// 接下来 5 分钟里每次重试都拿同一条死链，用户看到的是「重试也没用」。
// tier 为空时清掉该曲目的**所有**档位缓存（普通 Resolve 的键没有档位后缀）。
func (p *Pool) Invalidate(platform, platformID string) {
	if platformID == "" {
		return
	}
	prefix := platform + "\x00" + platformID
	p.mu.Lock()
	for key := range p.cache {
		// 键形如 platform\x00id 或 platform\x00id\x00tier —— 前缀匹配两种。
		if key == prefix || strings.HasPrefix(key, prefix+"\x00") {
			delete(p.cache, key)
		}
	}
	delete(p.inflight, prefix)
	p.mu.Unlock()
}

// ResolveTier 按**指定档位**解析一条曲目，带缓存（缓存键含档位）。
//
// 平台没实现 TierResolver 时退化成普通 Resolve，并把 Resolved.Tier 按码率/容器补齐 ——
// 这样调用方拿到的永远是「实际档位」，不必自己判平台。
//
// tier 为空同样退化成普通 Resolve（调用方没指定档位）。
func (p *Pool) ResolveTier(ctx context.Context, platform, platformID, tier string) (*Resolved, error) {
	if platformID == "" {
		return nil, fmt.Errorf("空的平台内 id")
	}
	tier = strings.ToLower(strings.TrimSpace(tier))
	key := platform + "\x00" + platformID + "\x00" + tier
	if res, hit, miss := p.fromCache(key); hit {
		return res, miss
	}

	p.mu.RLock()
	r, ok := p.resolvers[platform]
	p.mu.RUnlock()
	if !ok {
		return nil, ErrNoResolver
	}

	tr, canTier := r.(TierResolver)
	return p.doResolve(ctx, key, func() (*Resolved, error) {
		if !canTier || tier == "" {
			res, err := r.Resolve(ctx, platformID)
			if err == nil && res != nil {
				res.Tier = tierFromResolved(res)
			}
			return res, err
		}

		res, err := tr.ResolveAtTier(ctx, platformID, tier)
		if err == nil && res != nil {
			// 平台回读的档位是权威值；它没回读（老实现）就用码率/容器推断兜。
			// 两个都推不出来时**保持空**而不是补请求档（S4）：把请求档当结果档
			// 报出去，界面会显示「拿到 flac」而实际可能是被静默降级的 128k ——
			// 空档位由调用方如实显示「档位未知」，比谎报好。
			if res.Tier == "" {
				res.Tier = tierFromResolved(res)
			}
		}
		return res, err
	})
}

// ResolveLadder 按 tiers 从高到低依次尝试，返回**第一个拿到**的结果。
//
// 三种结果必须分清 —— 这是这个函数存在的全部理由：
//
//   - 某一档成功 → 立刻返回。返回的 `Resolved.Tier` 是**实际**档位：平台可能
//     静默降级（网易要 lossless 给 exhigh），那不是失败，是一次成功的解析，
//     **不要**再降档重试（白白多打两次请求，还拿到同一份东西）。
//   - 某一档 ErrTierUnavailable（平台明确没有这一档）→ 降下一档继续试。
//   - 某一档 ErrNotPlayable（收费 / 无版权）或 ErrNoResolver → **立刻放弃**：
//     这首歌本身听不了 / 这个平台我们根本不会解析，换低档也一样，继续试只是白等超时。
//
// tiers 为空时用 PlaybackLadder（flac → 320k → 128k）。
func (p *Pool) ResolveLadder(ctx context.Context, platform, platformID string, tiers []string) (*Resolved, error) {
	if len(tiers) == 0 {
		tiers = PlaybackLadder
	}
	var lastErr error
	for _, tier := range tiers {
		res, err := p.ResolveTier(ctx, platform, platformID, tier)
		if err == nil && res != nil {
			return res, nil
		}
		if err == nil {
			// 解析器返回了 nil 结果却没报错 —— 当成「这一档没有」而不是成功。
			err = ErrTierUnavailable
		}
		lastErr = err
		// ErrTransient 与 ErrNotPlayable 的唯一区别在池里（不进负缓存），
		// 对阶梯来说都是「换档也没用」。
		if errors.Is(err, ErrNotPlayable) || errors.Is(err, ErrNoResolver) || errors.Is(err, ErrTransient) {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if lastErr == nil {
		lastErr = ErrTierUnavailable
	}
	return nil, lastErr
}

// ── 出站 HTTP ────────────────────────────────────────────────────────────

// DesktopUA 是出站请求用的 User-Agent。
//
// 规范定义在 pkg/useragent（全应用唯一一份，抓取/下载/封面各条链路共用，
// 避免出现「握手用一个 UA、真正拉流用另一个」导致探活过、播放 403）。
// 这里保留这个名字是因为它在多个解析器和用例里已经被引用。
const DesktopUA = useragent.Desktop

// sharedClient 是所有解析器共用的出站客户端。
//
// 走 http.ProxyFromEnvironment：部署环境如果需要经代理访问外网（比如家里
// 走旁路由），设好 http_proxy 就能生效，不需要额外配置。
var sharedClient = &http.Client{
	Timeout: 12 * time.Second,
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   6 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	},
}

// newRequest 构造一个带通用头的出站请求。
func newRequest(ctx context.Context, method, url string, referer string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", DesktopUA)
	req.Header.Set("Accept", "*/*")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	return req, nil
}

// SharedClient 暴露共用的出站客户端。
//
// 封面抓取之类的「非解析」出站请求复用它 —— 同一个连接池、同一套超时与
// 代理配置，不必再造一个。
func SharedClient() *http.Client { return sharedClient }

// NewRequest 是 newRequest 的导出形式（跨包复用同一套请求头）。
func NewRequest(ctx context.Context, method, url, referer string) (*http.Request, error) {
	return newRequest(ctx, method, url, referer)
}
