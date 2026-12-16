package intercept

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"fn-lx-player/pkg/online"
)

// 虚拟歌单：由拦截层实时生成、插进官方歌单列表的「推荐歌单」。
//
// # 为什么不写官方库
//
// 官方 `music.db` 的 `playlist` 表是**用户在用的资产** —— 能改名、能删、能分享。
// 推荐歌单是每天变的派生内容，写进去会搅乱用户自己的歌单列表，还得处理过期清理。
// 所以只做拦截层内的现造：请求进来时算出来，请求走了只剩缓存，官方库里一行不多。
// （已查证：fnmusic-ext 用的也是这个做法，它的 `recommend.py` 里 4 处
// `sqlite3.connect` 全是 `mode=ro`；见 HANDOVER §9。）
//
// # 沿用 fnmusic-ext 的 guid 命名
//
// 命名与它完全一致，这样用户在两个扩展之间切换时，看到的名字与链接不会变。
// 这是**唯一**从它那里照搬的东西；生成策略按本项目自己的模型重写（见各函数注释）。

const (
	vDailyPrefix = "online:playlist:daily:"
	vHotPrefix   = "online:playlist:hot:"
	vNMPrefix    = "online:playlist:nm:"

	// vDailySize 是每日推荐的曲目数。
	vDailySize = 50

	// vDailyLocalQuota 是每日推荐里**固定留给本地曲库**的名额。
	//
	// 与旧版「本地只补空位」不同：本地曲目现在是推荐里稳定占一份的一层
	// （用户口中的「本地随机 10 首」）。在线层与大模型的名额加起来最多到
	// vDailySize-vDailyLocalQuota，剩下的位置**只给本地**，不会被在线推荐挤掉。
	// 本地曲库本身不够时，才把空位交还在线层补满。
	vDailyLocalQuota = 10
	// vHotSize 是热门推荐的曲目数上限。
	vHotSize = 50

	// vCacheTTL 是「一个虚拟歌单算出来之后留多久」。
	//
	// 不能太短：每算一次都要打搜索/解析（每日推荐）或网易公开接口（热门推荐），
	// 而官方前端在歌单页会反复请求同一份列表。也不能太长：推荐内容得能变。
	vCacheTTL = 30 * time.Minute

	// vFetchTimeout 是单次抓网易公开接口的预算。
	vFetchTimeout = 6 * time.Second
	// vSongBatch 是网易 `song/detail` 一次批量取多少首。
	vSongBatch = 100

	// vDailyRecentPlayWindow 是每日推荐「最近播放」的排除窗口：最近这么多次播放过的
	// 曲目不再推给他。
	//
	// 为什么是**窗口**而不是全部历史：历史最多留 500 条，而每日推荐虽有 50 个名额，
	// 但真正来自关键词搜索的只有 40 个（另 10 个留给本地、25 个可给大模型）。
	// 把 500 首都排除掉会先把候选池吃干净 —— 那是「推荐变少」，
	// 不是「推荐变准」。20 与参考实现的口径一致（`recommend.py:43` 的 `SEED_LIMIT`：
	// 它把最近播放当种子收集，`collect_exclude_sets` 再把这批种子整体当排除集）。
	vDailyRecentPlayWindow = 20
)

// vChartID 是「热门推荐」取的网易公开榜单。
//
// 3778678 = 热歌榜。该接口**不需要登录**（实测 `200` + 完整 200 条 `trackIds`），
// 与 `pkg/online` 已经在打的 `music.163.com` 属同一类请求，不算新增依赖。
const vChartID = "3778678"

// vDailyKeywords 是每日推荐在「本地信号不足」时用来补足的种子词。
//
// 为什么不用网易的每日推荐接口：那个要登录，而且它的内容**每天只有一份、
// 当天只有第一个构建者能用**（fnmusic-ext 的 docstring 明写「占用音源名额」）。
// 我们不进那个队列 —— 改用「用户自己的听歌记录 + 按日期轮换的种子」，
// 这样每天每个用户拿到的都是属于他自己的。
var vDailyKeywords = []string{
	"华语流行", "经典老歌", "民谣", "轻音乐", "粤语金曲",
	"摇滚", "爵士", "钢琴曲", "英文流行", "日语流行",
	"新歌速递", "现场版", "翻唱", "女声", "男声",
}

// vEntry 缓存一个算好的虚拟歌单。
type vEntry struct {
	pl vPlaylist
	ts time.Time
	// ttl 是这一格的**有效期覆盖**（0 = 按默认口径算）。
	//
	// 为什么需要它：「整批榜都拉失败」时不能把用户锁死 5 分钟（见 vchart.go 的
	// noteChartRoundOutcome），但也不能完全不作废 —— 否则每次列歌单页都重打一遍
	// 上游。折中办法是给这批空格改一个短 TTL（vChartRetryTTL）。
	ttl time.Duration
}

// vPlaylist 是一个虚拟歌单：元数据 + 曲目。
type vPlaylist struct {
	GUID      string
	Name      string
	CoverID   string
	CreatedAt int64
	UpdatedAt int64
	Tracks    []online.Track
}

// isVirtualPlaylistGUID 判断一个 guid 是不是我们生成的推荐歌单。
func isVirtualPlaylistGUID(guid string) bool {
	s := strings.TrimSpace(guid)
	return strings.HasPrefix(s, vDailyPrefix) ||
		strings.HasPrefix(s, vHotPrefix) ||
		strings.HasPrefix(s, vNMPrefix) ||
		strings.HasPrefix(s, vChartPrefix)
}

// vUserSuffix 取官方 user guid 里的字母数字前 12 位，用于按账户隔离歌单 guid。
//
// 算法与 fnmusic-ext 一致（先剔非字母数字、再截 12 位）—— 这样算出来的 guid
// 才和它对齐，用户切换扩展时看到的是同一个歌单。
func vUserSuffix(user string) string {
	var b strings.Builder
	for _, r := range user {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
			if b.Len() >= 12 {
				break
			}
		}
	}
	return b.String()
}

// vDailyGUID / vHotGUID / vNMGUID 拼出各类虚拟歌单的 guid。
//
// 形状（与 fnmusic-ext 一致）：
//
//	online:playlist:daily:<YYYYMMDD>:<用户前缀>
//	online:playlist:hot:<YYYYMMDD>:<用户前缀>
//	online:playlist:nm:<网易歌单 id>
//
// 歌单 guid 里带 `:` 是安全的 —— 官方对**歌单 guid** 与**曲目 guid** 走不同的
// 校验路径。曲目 guid 仍然必须是 32 位纯 hex。
func vDailyGUID(now time.Time, user string) string {
	g := vDailyPrefix + now.Format("20060102")
	if s := vUserSuffix(user); s != "" {
		g += ":" + s
	}
	return g
}

func vHotGUID(now time.Time, user string) string {
	g := vHotPrefix + now.Format("20060102")
	if s := vUserSuffix(user); s != "" {
		g += ":" + s
	}
	return g
}

func vNMGUID(id string) string { return vNMPrefix + strings.TrimSpace(id) }

// ── 生成 ────────────────────────────────────────────────────────────────

// dailyPlaylist 生成「每日推荐」。
//
// 确定性：同一天、同一个用户算出来的是同一份（guid 带日期，结果进缓存）。
// 种子优先级：
//
//  1. 播放历史里出现**次数最多**的歌手（他真在听谁）
//  2. 收藏里的歌手（没有历史时兜底）
//  3. 按日期轮换的关键词（信号不足时补足）
//
// 候选全部来自 `collectOnline`，它内部已经做了**可播放性**过滤 —— 查得到点不动
// 比查不到更糟，所以解析不出直链的曲目根本不进列表。排除集见 `dailyExclude`：
// 已收藏的、以及最近播放过的都不再推（推一首他早就收藏过、或者刚听完的歌没有意义）。
//
// # 三层
//
//	在线推荐（按种子搜） → 大模型推荐（预留 vDailyLLMQuota 个名额） → 本地随机（固定 vDailyLocalQuota 个名额）
//
// 中间那层是 v2.1.118 加的，全在 `vdaily_llm.go`：拿最近播放 / 收藏当种子问大模型，
// 模型给的歌名再走一遍搜索 + 匹配 + 可播过滤。它**不在场时（没注入 / 开关关着 /
// 没配置 / 超时 / 空回复）配额就是 0**，下面走的代码路径与加它之前逐字节相同。
//
// 最后一层用**本地已有文件**的曲目（见 `localDailyFill`）：固定占 vDailyLocalQuota 个
// 名额，在线 + 大模型加起来也吃不掉它；只有在线与大模型的候选**不足**时它才多补
// 空位。在线推荐永远排在前面。
func (i *Interceptor) dailyPlaylist(ctx context.Context, r *http.Request, now time.Time) vPlaylist {
	user := i.userKey(r)
	// 记下「这个用户今天来过」：每日推荐预构建（daily_prebuild.go）只给认识的用户
	// 提前算，不然等于替陌生人花钱打上游。
	i.noteDailyUser(user)
	return i.dailyPlaylistFor(ctx, user, now)
}

// dailyPlaylistFor 是不带 http.Request 的每日推荐生成。
//
// 抽出来是给**预构建**用的：预构建发生在定时器里，手上没有请求，只有用户标识。
// 除却「用户从哪来」，它与以前的 dailyPlaylist 逐字节一致。
func (i *Interceptor) dailyPlaylistFor(ctx context.Context, user string, now time.Time) vPlaylist {
	ex := i.dailyExclude(user)
	seeds := i.dailySeeds(user, now)

	quota := i.llmQuota()
	// 在线层 + 大模型层加起来最多填到这里，剩下的 vDailyLocalQuota 个名额留给本地。
	remoteTarget := vDailySize - vDailyLocalQuota

	// ⚠️ 顺序要紧：大模型这一路**先发出去**，再去做在线搜索。
	//
	// 它慢（要过 SSE），而这里是同步算歌单的请求路径。先发出去，它的等待就被
	// 在线搜索的时间**遮住**大半，请求路径真正多等的时间远小于 vDailyLLMSyncWait。
	deadline := time.Now().Add(vDailyLLMSyncWait)
	llm := i.startLLMCandidates(ctx, user, now, quota)

	out := make([]online.Track, 0, vDailySize)
	seen := make(map[string]bool, vDailySize*2)

	i.fillOnline(ctx, seeds, ex, seen, &out, remoteTarget-quota)

	if llm != nil {
		i.fillFromLLM(llm, deadline, ex, seen, &out, remoteTarget)
	}

	// 大模型那一层没把预留的名额交满（超时 / 空回复 / 匹配不上 / 全被排除集滤掉）时，
	// 把名额**还给在线层**：开了这个开关不该让推荐变少，也不该让本地层去顶它的位。
	// 配额为 0 时这一步整个不执行 —— 加这一层之前是几次搜索，之后还是几次。
	if llm != nil && len(out) < remoteTarget {
		i.fillOnline(ctx, seeds, ex, seen, &out, remoteTarget)
	}

	// 本地随机层：固定占 vDailyLocalQuota 个名额 —— 即使在线 + 大模型把 remoteTarget
	// 填满，这 10 首也不会被挤掉。在线/大模型不够时它顺带多补空位（兜底属性保留）。
	if len(out) < vDailySize {
		for _, t := range i.localDailyFill(ex, seen, now, vDailySize-len(out)) {
			seen[t.RealID()] = true
			out = append(out, t)
		}
	}

	// 本地曲库不够 10 首时，把剩下的空位交回在线层补满 50 首。
	// 这时列表里本地不足 10 首是客观限制（硬盘上没有那么多能推的歌），
	// 但至少不会给一个比 50 首短得多的歌单。
	if len(out) < vDailySize {
		i.fillOnline(ctx, seeds, ex, seen, &out, vDailySize)
	}

	ts := now.Unix()
	return vPlaylist{
		GUID:      vDailyGUID(now, user),
		Name:      "每日推荐 " + now.Format("01-02"),
		CreatedAt: ts,
		UpdatedAt: ts,
		Tracks:    out,
	}
}

// fillOnline 按种子词搜在线候选，补到 target 为止。
//
// 从 `dailyPlaylist` 里抽出来是因为它现在要**被调用两次**：第一次按「去掉大模型
// 预留名额之后」的目标，第二次在大模型那层没交满时把名额补回来。
//
// 第二次调用是**接着**第一次继续的，不是重头来：`seen` 与 `ex` 都是同一份，
// 已经进列表的曲目会被跳过，所以它会自然地从上次停下的地方往下取。
// `collectOnline` 自己带 5 分钟缓存，所以第二次那几搜基本是命中缓存、不重打上游。
func (i *Interceptor) fillOnline(ctx context.Context, seeds []string, ex vDailyExclude, seen map[string]bool, out *[]online.Track, target int) {
	for _, seed := range seeds {
		if len(*out) >= target {
			return
		}
		for _, t := range i.collectOnline(ctx, seed) {
			if len(*out) >= target {
				return
			}
			if seen[t.RealID()] || ex.has(t.FakeID(), t) {
				continue
			}
			seen[t.RealID()] = true
			*out = append(*out, t)
		}
	}
}

// vTrackKey 是曲目的「身份键」：歌名 + 歌手，只用于**跨平台**认出同一首歌。
//
// 为什么排除集不能只按虚拟 id 比：虚拟 id 是 `平台 + 平台内 id` 的哈希。他刚在网易
// 听完《晴天》，QQ 上那条同名单曲是**另一个**虚拟 id —— 只比 id 就会把同一首歌换个
// 平台又推给他一遍。标题为空时返回空串（调用方跳过），免得一堆空标题互相撞键。
func vTrackKey(t online.Track) string {
	title := strings.ToLower(strings.TrimSpace(t.Title))
	if title == "" {
		return ""
	}
	return title + "\x1f" + strings.ToLower(strings.TrimSpace(t.Artist()))
}

// vDailyExclude 是每日推荐的排除集，外加「听过的程度」。
//
// 三件事分开记，因为用途不同：
//   - favs：收藏过的（按虚拟 id）—— 推他早就收藏过的歌没有意义；
//   - recent / recentKey：**最近播放过**的（虚拟 id + 身份键，窗口见
//     `vDailyRecentPlayWindow`）；
//   - last / lastKey：**全量**历史里每首曲目的最近一次播放时间。本地兜底要靠它
//     排「最久未听」，所以不能只留最近窗口那 20 条。
type vDailyExclude struct {
	favs      map[string]bool
	recent    map[string]bool
	recentKey map[string]bool
	last      map[string]int64
	lastKey   map[string]int64
}

// dailyExclude 读一次播放历史与收藏，折成排除集。
func (i *Interceptor) dailyExclude(user string) vDailyExclude {
	ex := vDailyExclude{
		favs:      i.store.FavoriteGUIDs(user),
		recent:    map[string]bool{},
		recentKey: map[string]bool{},
		last:      map[string]int64{},
		lastKey:   map[string]int64{},
	}
	// History 已经是「新的在前」（store 按 PlayedAt 倒序），所以前 N 条就是最近播放。
	for idx, h := range i.store.History(user) {
		if h.GUID != "" {
			if h.PlayedAt > ex.last[h.GUID] {
				ex.last[h.GUID] = h.PlayedAt
			}
			if idx < vDailyRecentPlayWindow {
				ex.recent[h.GUID] = true
			}
		}
		if key := vTrackKey(h.Track); key != "" {
			if h.PlayedAt > ex.lastKey[key] {
				ex.lastKey[key] = h.PlayedAt
			}
			if idx < vDailyRecentPlayWindow {
				ex.recentKey[key] = true
			}
		}
	}
	return ex
}

// has 判断一首曲目是否在排除集里（收藏过 / 最近播放过）。
//
// ⚠️ fake 必须由调用方传**曲目算出来的**虚拟 id（`t.FakeID()`）：本地池里的曲目
// 手上只有自身描述符，两边都要能过同一套判断。
func (ex vDailyExclude) has(fake string, t online.Track) bool {
	if fake != "" && (ex.favs[fake] || ex.recent[fake]) {
		return true
	}
	key := vTrackKey(t)
	return key != "" && ex.recentKey[key]
}

// lastPlayed 返回这首曲目最近一次播放的时间（0 = 从没听过）。
func (ex vDailyExclude) lastPlayed(fake string, t online.Track) int64 {
	last := ex.last[fake]
	if key := vTrackKey(t); key != "" && ex.lastKey[key] > last {
		last = ex.lastKey[key]
	}
	return last
}

// localDailyFill 用「本地已经有文件」的曲目补齐每日推荐的**空位**。
//
// # 为什么本地池是这一批曲目
//
// 曲率能推的本地曲目只有**我们自己知道身份**的那些：飞牛没有「列出全部曲目」的
// 接口（HANDOVER §3.2），用户在别处放进曲库的文件拿不到官方 guid —— 塞进推荐就是
// 一张点不动的死条目，比不推更糟（「查得到点不动比查不到更糟」）。所以本地池 =
// 已经落本地（收藏自动下载 / 边听边下）且描述符还在登记表里的曲目。
// 它们本来就在磁盘上：推给他等于零带宽、瞬时播放。
//
// # 顺位（与参考实现的 local-random 层同一条口径，见 `recommend.py:8-9`）
//
//  1. **从未听过**的在前：让曲库里还没被听过的那些有机会被听见。
//  2. 不够再按**最久未听**补齐：最近一次播放时间最早的先上。
//
// 从未听过那组的相对顺序由「日期 + 虚拟 id」的哈希决定：同一天可复现（推荐要能进
// 缓存、要能被用例钉住），隔天会换（否则一个小曲库每天推的都是同一批）。
func (i *Interceptor) localDailyFill(ex vDailyExclude, seen map[string]bool, now time.Time, need int) []online.Track {
	if need <= 0 || i.downloaded == nil {
		return nil
	}
	type cand struct {
		track online.Track
		last  int64
		rank  string
	}
	fresh := make([]cand, 0, need)
	played := make([]cand, 0, need)

	for _, it := range i.downloaded.All() {
		if it.GUID == "" {
			continue
		}
		// 描述符不在登记表里 → 说不清这是哪首歌（虚拟 id 是单向后指），不推。
		t, ok := i.registry.Lookup(it.GUID)
		if !ok {
			continue
		}
		if seen[t.RealID()] || ex.has(it.GUID, t) {
			continue
		}
		// 文件被删了 / 是条空登记 → 推了也点不动，跳过（不在此处摘登记，
		// 摘登记是 serveDownloadedIfAny 的职责，这里只负责不推）。
		if !fileExists(it.Path) {
			continue
		}
		c := cand{track: t, rank: vDailyRank(now, it.GUID)}
		if last := ex.lastPlayed(it.GUID, t); last > 0 {
			c.last = last
			played = append(played, c)
			continue
		}
		fresh = append(fresh, c)
	}

	// 同一天里排序必须稳定：map 遍历顺序 + 并列的 mtime/时间戳都会让「每天推哪些」
	// 变成不可复现的随机，用例也就钉不住了。rank 兼作并列时的破平键。
	sort.SliceStable(fresh, func(a, b int) bool { return fresh[a].rank < fresh[b].rank })
	sort.SliceStable(played, func(a, b int) bool {
		if played[a].last != played[b].last {
			return played[a].last < played[b].last // 最久未听在前
		}
		return played[a].rank < played[b].rank
	})

	out := make([]online.Track, 0, need)
	for _, group := range [][]cand{fresh, played} {
		for _, c := range group {
			if len(out) >= need {
				return out
			}
			out = append(out, c.track)
		}
	}
	return out
}

// vDailyRank 给本地兜底候选一个「当天稳定、隔天会换」的排序键。
func vDailyRank(now time.Time, key string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(now.Format("20060102")))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(key))
	return strconv.FormatUint(h.Sum64(), 16)
}

// dailySeeds 排出每日推荐要搜的种子词。
func (i *Interceptor) dailySeeds(user string, now time.Time) []string {
	counts := make(map[string]int, 32)
	add := func(t online.Track) {
		for _, a := range t.Artists {
			if a = strings.TrimSpace(a); a != "" {
				counts[a]++
			}
		}
	}
	for _, h := range i.store.History(user) {
		add(h.Track)
	}
	if len(counts) == 0 {
		// 没有播放历史（新装的用户）时退回收藏，再不行就全靠关键词。
		for _, f := range i.store.Favorites(user) {
			add(f.Track)
		}
	}

	type kv struct {
		name string
		n    int
	}
	ranked := make([]kv, 0, len(counts))
	for k, v := range counts {
		ranked = append(ranked, kv{k, v})
	}
	// 并列时按名字排 —— 否则顺序取决于 map 遍历，同一个用户刷两次会拿到
	// 两个不同的推荐歌单，看起来像 bug。
	sort.Slice(ranked, func(a, b int) bool {
		if ranked[a].n != ranked[b].n {
			return ranked[a].n > ranked[b].n
		}
		return ranked[a].name < ranked[b].name
	})

	out := make([]string, 0, 8)
	for idx, e := range ranked {
		if idx >= 3 {
			break
		}
		out = append(out, e.name)
	}

	// 关键词兜底：起点由日期决定，所以同一天是稳定的、隔天会换。
	start := 0
	for _, c := range now.Format("20060102") {
		start += int(c)
	}
	for n := 0; n < len(vDailyKeywords) && len(out) < 6; n++ {
		out = append(out, vDailyKeywords[(start+n)%len(vDailyKeywords)])
	}
	return out
}

// hotPlaylist 生成「热门推荐」：取网易公开榜单。
func (i *Interceptor) hotPlaylist(ctx context.Context, r *http.Request, now time.Time) vPlaylist {
	user := i.userKey(r)
	_, _, tracks := i.nmFetch(ctx, vChartID, vHotSize)

	ts := now.Unix()
	return vPlaylist{
		GUID:      vHotGUID(now, user),
		Name:      "热门推荐",
		CreatedAt: ts,
		UpdatedAt: ts,
		Tracks:    tracks,
	}
}

// nmPlaylist 生成「网易歌单」虚拟歌单：guid 里自包含网易歌单 id，无需反解表。
func (i *Interceptor) nmPlaylist(ctx context.Context, id string, now time.Time) vPlaylist {
	name, _, tracks := i.nmFetch(ctx, id, vHotSize)
	if strings.TrimSpace(name) == "" {
		name = "网易歌单 " + id
	}

	ts := now.Unix()
	return vPlaylist{
		GUID:      vNMGUID(id),
		Name:      name,
		CreatedAt: ts,
		UpdatedAt: ts,
		Tracks:    tracks,
	}
}

// ── 取用 ────────────────────────────────────────────────────────────────

// vPlaylistFor 取一个虚拟歌单（带缓存）。
//
// 第二个返回值表示「这个 guid 是不是虚拟歌单」—— 调用方据此决定是短路自己应答，
// 还是照常把请求转发给官方。**非虚拟 guid 会立刻返回 false**，不做任何网络动作。
func (i *Interceptor) vPlaylistFor(guid string, r *http.Request) (vPlaylist, bool) {
	pl, ok, _ := i.vPlaylistForErr(guid, r)
	return pl, ok
}

// vPlaylistForErr 是 vPlaylistFor 的带错版本：第三个返回值是「取数为什么没成」。
//
// 为什么需要它：歌单列表那一路（chartCards）要分清「这一榜是**真的空**」、
// 「上游挂了」和「请求被掐断了」—— 前两种进负缓存没问题，第三种**绝不能进缓存**
// （否则用户随手关一下页面，整批榜单就在飞牛音乐里消失 5 分钟，
// 而且「取消注入 → 重新注入」也救不回来。见 vchart.go 的 isRequestGone）。
func (i *Interceptor) vPlaylistForErr(guid string, r *http.Request) (vPlaylist, bool, error) {
	guid = strings.TrimSpace(guid)
	if !isVirtualPlaylistGUID(guid) {
		return vPlaylist{}, false, nil
	}

	// 榜单的缓存键带上「当前显示首数」：用户把某个榜从 100 改成 30，改完
	// 立刻就该看到 30 —— 只按 guid 缓存的话要等 vCacheTTL（30 分钟）才生效，
	// 用户会以为按钮没反应。键里带首数等于「改了就是一格新缓存」，旧的那格
	// 自然过期（vCache 有 32 条上限，不会无限涨）。
	cacheKey := guid
	if strings.HasPrefix(guid, vChartPrefix) {
		cacheKey = guid + "#" + itoa(i.chartSizeFor(strings.TrimPrefix(guid, vChartPrefix)))
	}

	i.vMu.Lock()
	if e, ok := i.vCache[cacheKey]; ok {
		// 空结果（拉取失败 / 整榜都不可播）只留 vChartNegTTL：一次上游抖动
		// 不该让榜单消失半小时，但也不能放成「每次请求都重新打上游」。
		// ttl 字段是「整批失败」时给的短 TTL 覆盖（见 vEntry 的注释）。
		ttl := e.ttl
		if ttl <= 0 {
			ttl = vCacheTTL
			if len(e.pl.Tracks) == 0 {
				ttl = vChartNegTTL
			}
		}
		if time.Since(e.ts) < ttl {
			i.vMu.Unlock()
			return e.pl, true, nil
		}
	}
	i.vMu.Unlock()

	now := time.Now()
	var pl vPlaylist
	var fetchErr error
	// cacheable=false 的意思是「这一轮的结果不算数，别进缓存」。
	// 目前只有一种情况：请求被掐断（客户端关页面 / 切走）。
	cacheable := true
	switch {
	case strings.HasPrefix(guid, vDailyPrefix):
		pl = i.dailyPlaylist(r.Context(), r, now)
	case strings.HasPrefix(guid, vHotPrefix):
		pl = i.hotPlaylist(r.Context(), r, now)
	case strings.HasPrefix(guid, vChartPrefix):
		ref, ok := parseVChartRef(strings.TrimPrefix(guid, vChartPrefix))
		if !ok {
			return vPlaylist{}, false, nil
		}
		pl, fetchErr = i.chartPlaylistCached(cacheKey, ref, r.Context())
		if fetchErr != nil {
			if isRequestGone(fetchErr) {
				cacheable = false
			}
			pl = vPlaylist{}
		}
	default:
		pl = i.nmPlaylist(r.Context(), strings.TrimPrefix(guid, vNMPrefix), now)
	}

	// 曲目登记进虚拟 id 表，后面的取流 / 歌词 / 封面才认得出它们。
	for _, t := range pl.Tracks {
		i.registry.Put(t)
	}
	pl.GUID = guid
	pl.CoverID = i.vPickCover(pl.Tracks, guid)

	if cacheable {
		i.vMu.Lock()
		if len(i.vCache) > 32 {
			i.vCache = make(map[string]vEntry, 8)
		}
		i.vCache[cacheKey] = vEntry{pl: pl, ts: now}
		i.vMu.Unlock()

		i.logf("[INTERCEPT] 虚拟歌单 %s → %d 首（%s）", pl.Name, len(pl.Tracks), pl.GUID)
	}
	return pl, true, fetchErr
}

// vPickCover 选歌单封面用的 coverId。
//
// 借的是**第一首带封面的在线曲目的虚拟 id** —— 封面端点对在线曲目的虚拟 id
// 本来就能出图（走 `pkg/intercept/cover.go`），所以歌单卡片能直接显示真实封面，
// 不需要为歌单再造一条封面链路。一首都没有封面时退回歌单自己的 guid，
// 官方前端会显示它的默认样式。
func (i *Interceptor) vPickCover(tracks []online.Track, guid string) string {
	for _, t := range tracks {
		if strings.TrimSpace(t.CoverURL) == "" {
			continue
		}
		if fake := t.FakeID(); fake != "" {
			return fake
		}
	}
	return guid
}

// vPlaylistCards 返回要插进官方歌单列表的推荐歌单卡片。
//
// 顺序：**每日推荐在前、热门推荐在后**（每日推荐是更个人化的那一份）。
//
// **空歌单不注入**：一个点进去什么都没有的「每日推荐」卡片比没有卡片更糟 ——
// 用户会以为功能坏了。算不出曲目时（网易不可达、搜索全挂、曲库太空）卡片就
// 不出现，官方列表照常。这也是整层的失效方向：最坏情况只是推荐消失。
func (i *Interceptor) vPlaylistCards(r *http.Request) []any {
	now := time.Now()
	user := i.userKey(r)

	out := make([]any, 0, 8)
	for _, g := range []string{vDailyGUID(now, user), vHotGUID(now, user)} {
		pl, ok := i.vPlaylistFor(g, r)
		if !ok || len(pl.Tracks) == 0 {
			continue
		}
		out = append(out, vPlaylistCard(pl))
	}
	// 榜单排在推荐之后：推荐是每天变的「给你听的」，榜单是常驻目录。
	for _, pl := range i.chartCards(r.Context(), r) {
		out = append(out, vPlaylistCard(pl))
	}
	return out
}

// vPlaylistCard 按官方歌单卡片的字段形状构造一张卡片。
//
// 字段集照抄 fnmusic-ext 的 `build_playlist_record` —— 那个形状是在真机上
// 被官方前端渲染过的，别自己改字段名。
func vPlaylistCard(pl vPlaylist) map[string]any {
	return map[string]any{
		"guid":       pl.GUID,
		"name":       pl.Name,
		"coverId":    pl.CoverID,
		"createdAt":  pl.CreatedAt,
		"updatedAt":  pl.UpdatedAt,
		"trackCount": len(pl.Tracks),
		"isDaily":    true,
	}
}

// vPlaylistDetail 构造 `playlist/detail` 的 data。
//
// 官方对虚拟歌单没有记录，所以这里给的是卡片字段的超集：详情页要读的
// name/coverId/trackCount 都在，另补 `description` 与 `isFavorite`，
// 免得客户端读到 null 时行为不可预期。
func vPlaylistDetail(pl vPlaylist) map[string]any {
	out := vPlaylistCard(pl)
	out["description"] = ""
	out["isFavorite"] = false
	out["source"] = "qulv"
	return out
}

// writeVirtualTrackList 应答虚拟歌单的曲目列表。
//
// 分页口径与官方歌单一致：`size == -1` 表示全量（官方约定），页码越界返回空
// 列表而 total 保持不变 —— 与官方搜索那边的处理一样，客户端据此才知道翻到底了。
//
// 虚拟歌单没有官方段，所以窗口直接落在自己的曲目上，不需要官方「先占一段」的
// 那套偏移换算（见 handlePlaylistTrackList）。
func (i *Interceptor) writeVirtualTrackList(w http.ResponseWriter, r *http.Request, pl vPlaylist, page, size int) {
	tracks := pl.Tracks
	total := len(tracks)

	if size > 0 {
		start := (page - 1) * size
		if start < 0 {
			start = 0
		}
		switch end := start + size; {
		case start >= total:
			tracks = nil
		case end > total:
			tracks = tracks[start:]
		default:
			tracks = tracks[start:end]
		}
	}

	favorites := i.store.FavoriteGUIDs(i.userKey(r))
	list := make([]any, 0, len(tracks))
	for _, t := range tracks {
		fake := i.registry.Put(t)
		list = append(list, online.FavoriteVO(t, online.Playback{}, pl.CreatedAt, favorites[fake], nil))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"code": 0,
		"msg":  "",
		"data": map[string]any{"list": list, "total": total},
	})
}

// ── 网易公开接口（免登录）────────────────────────────────────────────────

// 这两个端点实测都返回 `200` 且不需要任何凭据（NAS 与开发机各验过一次）：
//
//	GET /api/v6/playlist/detail?id=<id>  → playlist.name / coverImgUrl / trackIds[].id
//	GET /api/song/detail?ids=[...]       → songs[].{id,name,dt,ar[].name,al.name,al.picUrl}
//
// ⚠️ `playlist` 里只带**前 10 首**完整曲目，完整列表在 `trackIds`（热歌榜是 200 条）。
// 只读 `playlist.tracks` 会让「热歌榜」变成 10 首 —— 必须再打一次 `song/detail` 批量取。

const neteaseAPIBase = "https://music.163.com"

type nmPlaylistPayload struct {
	Playlist struct {
		Name        string `json:"name"`
		CoverImgURL string `json:"coverImgUrl"`
		TrackCount  int    `json:"trackCount"`
		TrackIDs    []struct {
			ID json.Number `json:"id"`
		} `json:"trackIds"`
		Tracks []nmSong `json:"tracks"`
	} `json:"playlist"`
}

type nmSong struct {
	ID   json.Number `json:"id"`
	Name string      `json:"name"`
	// Dt 是毫秒；有的响应给 `duration` 也是毫秒。两个都收。
	Dt       json.Number `json:"dt"`
	Duration json.Number `json:"duration"`
	Ar       []struct {
		Name string `json:"name"`
	} `json:"ar"`
	Artists []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Al struct {
		Name   string `json:"name"`
		PicURL string `json:"picUrl"`
	} `json:"al"`
	Album struct {
		Name   string `json:"name"`
		PicURL string `json:"picUrl"`
	} `json:"album"`
}

type nmSongPayload struct {
	Songs []nmSong `json:"songs"`
}

// neteasePlaylist 取一个网易公开歌单：返回歌单名、封面直链、以及**已过滤成可播**的曲目。
//
// 任何一步失败都返回空 —— 虚拟歌单少一份没关系，但绝不能让它把官方歌单列表
// 拖垮或者报错。
func (i *Interceptor) neteasePlaylist(ctx context.Context, id string, limit int) (string, string, []online.Track) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", "", nil
	}

	ctx, cancel := context.WithTimeout(ctx, vFetchTimeout)
	defer cancel()

	var pl nmPlaylistPayload
	if err := i.nmGetJSON(ctx, "/api/v6/playlist/detail?id="+urlQueryEscape(id), &pl); err != nil {
		i.logf("[INTERCEPT] 取网易歌单 %s 失败：%v", id, err)
		return "", "", nil
	}

	ids := make([]string, 0, len(pl.Playlist.TrackIDs))
	for _, t := range pl.Playlist.TrackIDs {
		if s := strings.TrimSpace(t.ID.String()); s != "" && s != "0" {
			ids = append(ids, s)
		}
	}
	// trackIds 为空时退回 playlist.tracks 里那 10 首（端点行为变化时的兜底）。
	if len(ids) == 0 {
		for _, t := range pl.Playlist.Tracks {
			if s := strings.TrimSpace(t.ID.String()); s != "" {
				ids = append(ids, s)
			}
		}
	}
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}

	tracks := i.neteaseSongs(ctx, ids)
	// 与榜单同一条口径（2026-10-24 用户拍板）：**列表按源歌单原样给满**，
	// 不再先砍掉解析不出直链的那些 —— 那会让一个 100 首的歌单只剩三四十首，
	// 用户看到的是「残缺的歌单」。播不响的由取音层跨源兜底。
	return pl.Playlist.Name, pl.Playlist.CoverImgURL, dedupeTracks(tracks)
}

// neteaseSongs 批量取网易曲目详情。
func (i *Interceptor) neteaseSongs(ctx context.Context, ids []string) []online.Track {
	if len(ids) == 0 {
		return nil
	}
	out := make([]online.Track, 0, len(ids))
	for start := 0; start < len(ids); start += vSongBatch {
		end := start + vSongBatch
		if end > len(ids) {
			end = len(ids)
		}
		batch := ids[start:end]

		var payload nmSongPayload
		path := "/api/song/detail?ids=[" + strings.Join(batch, ",") + "]"
		if err := i.nmGetJSON(ctx, path, &payload); err != nil {
			i.logf("[INTERCEPT] 取网易曲目详情失败（%d 首）：%v", len(batch), err)
			continue
		}
		for _, s := range payload.Songs {
			if t, ok := nmTrack(s); ok {
				out = append(out, t)
			}
		}
	}
	return out
}

// nmTrack 把网易的单曲结构转成本项目的在线曲目描述符。
func nmTrack(s nmSong) (online.Track, bool) {
	id := strings.TrimSpace(s.ID.String())
	title := strings.TrimSpace(s.Name)
	if id == "" || id == "0" || title == "" {
		return online.Track{}, false
	}

	var artists []string
	for _, a := range s.Ar {
		if n := strings.TrimSpace(a.Name); n != "" {
			artists = append(artists, n)
		}
	}
	if len(artists) == 0 {
		for _, a := range s.Artists {
			if n := strings.TrimSpace(a.Name); n != "" {
				artists = append(artists, n)
			}
		}
	}

	album, cover := s.Al.Name, s.Al.PicURL
	if strings.TrimSpace(album) == "" {
		album = s.Album.Name
	}
	if strings.TrimSpace(cover) == "" {
		cover = s.Album.PicURL
	}

	// 时长统一压到秒。网易给的 dt 是毫秒。
	dur := nmMillis(s.Dt)
	if dur <= 0 {
		dur = nmMillis(s.Duration)
	}

	return online.Track{
		Platform:   "wy",
		PlatformID: id,
		Title:      title,
		Artists:    artists,
		Album:      strings.TrimSpace(album),
		Duration:   dur,
		CoverURL:   strings.TrimSpace(cover),
	}.Normalized(), true
}

// nmMillis 把毫秒字段换成秒；值看起来已经是秒时原样返回。
func nmMillis(v json.Number) int {
	n, err := v.Int64()
	if err != nil || n <= 0 {
		return 0
	}
	if n > 3600 {
		return int(n / 1000)
	}
	return int(n)
}

// dedupeTracks 规范化并原地去重（按真实 id），保留首次出现。
//
// 榜单 / 歌单里同一首歌重复出现不是「数据错误」，而是上游常态（多版本、精选
// 榜合并）。截断到 vChartSize 之前必须先去过重，否则 100 个坑里可能有重复。
func dedupeTracks(tracks []online.Track) []online.Track {
	if len(tracks) == 0 {
		return nil
	}
	out := make([]online.Track, 0, len(tracks))
	seen := make(map[string]bool, len(tracks))
	for _, t := range tracks {
		t = t.Normalized()
		if strings.TrimSpace(t.PlatformID) == "" || strings.TrimSpace(t.Title) == "" {
			continue
		}
		if seen[t.RealID()] {
			continue
		}
		seen[t.RealID()] = true
		out = append(out, t)
	}
	return out
}

// preferPlayable 把解析得出直链的曲目排在前面，**但一首都不丢**。
//
// 它是 playableOnly 的「只排序不过滤」版本，用在「列表要按源原样给满」的地方
// （榜单、在线歌单、在线专辑）。为什么不能一直用 playableOnly：那张表在真机上
// 会把 100 首砍成 36 首，用户看到的是残缺的歌单，而播放其实还有跨源兜底
// （见 playback_fallback.go）。
//
// 排序是**稳定**的：同组内保持上游给的原顺序，榜单第 1 首不该因为「解析快」变成第 7 首。
func (i *Interceptor) preferPlayable(ctx context.Context, platform string, tracks []online.Track) []online.Track {
	if len(tracks) == 0 || i.pool == nil {
		return tracks
	}
	ids := make([]string, 0, len(tracks))
	for _, t := range tracks {
		ids = append(ids, t.PlatformID)
	}
	resolved := i.pool.ResolveMany(ctx, platform, ids)

	out := make([]online.Track, 0, len(tracks))
	seen := make(map[string]bool, len(tracks))
	push := func(onlyPlayable bool) {
		for _, t := range tracks {
			if seen[t.RealID()] {
				continue
			}
			_, ok := resolved[t.PlatformID]
			if ok != onlyPlayable {
				continue
			}
			seen[t.RealID()] = true
			out = append(out, t)
		}
	}
	push(true)
	push(false)
	return out
}

// playableOnly 只保留解析得出直链的曲目。
//
// 虚拟歌单的曲目点开就要能响 —— 这是「查得到点不动比查不到更糟」那条规矩
// 在推荐场景的延伸。
//
// ⚠️ **榜单不再走它**（见 vchart.go 的 chartPlaylist）：榜单要的是「显示的就是
// 真榜单」，宁可少几首能响也不能少几首显示。仍在用的是搜索合并、每日推荐、
// 在线专辑这几条「推荐」路径 —— 那些列表本来就是挑出来的，少几首不构成失真。
func (i *Interceptor) playableOnly(ctx context.Context, platform string, tracks []online.Track) []online.Track {
	if len(tracks) == 0 || i.pool == nil {
		return tracks
	}
	ids := make([]string, 0, len(tracks))
	for _, t := range tracks {
		ids = append(ids, t.PlatformID)
	}
	resolved := i.pool.ResolveMany(ctx, platform, ids)

	out := make([]online.Track, 0, len(tracks))
	seen := make(map[string]bool, len(tracks))
	for _, t := range tracks {
		if _, ok := resolved[t.PlatformID]; !ok {
			continue
		}
		if seen[t.RealID()] {
			continue
		}
		seen[t.RealID()] = true
		out = append(out, t)
	}
	return out
}

// nmGetJSON 打一次网易公开接口并解出 JSON。
func (i *Interceptor) nmGetJSON(ctx context.Context, path string, out any) error {
	req, err := online.NewRequest(ctx, http.MethodGet, neteaseAPIBase+path, neteaseAPIBase+"/")
	if err != nil {
		return err
	}
	resp, err := online.SharedClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errStatus(resp.StatusCode)
	}
	// 响应体可能很大（600KB 级），但只是解析一次，不退化成流式读。
	return json.NewDecoder(resp.Body).Decode(out)
}

type errStatus int

func (e errStatus) Error() string { return "网易接口返回 " + itoa(int(e)) }

// urlQueryEscape 只转义会破坏 query 的字符。
//
// 歌单 id 是纯数字，本来不需要转义；留着这一层是为了以后接 `nm:<id>` 之外的
// 形态时不会因为拼接而破掉。
func urlQueryEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			r == '-' || r == '_' || r == '.' || r == '~' {
			b.WriteRune(r)
			continue
		}
		b.WriteString("%")
		const hexDigits = "0123456789ABCDEF"
		b.WriteByte(hexDigits[(r>>4)&0xF])
		b.WriteByte(hexDigits[r&0xF])
	}
	return b.String()
}
