package backenddl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fn-lx-player/pkg/applog"
	"fn-lx-player/pkg/audioext"
	"fn-lx-player/pkg/config"
	"fn-lx-player/pkg/lxnode"
	"fn-lx-player/pkg/match"
	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
)

// LxHost 是「服务端洛雪宿主」需要的那几个方法（`*lxnode.Manager` 直接满足）。
//
// 用窄接口而不是直接吃 `*lxnode.Manager`，是为了让单测能塞一个假宿主进来 ——
// 真宿主是个 Node 子进程，测试里起不来。
type LxHost interface {
	SearchAll(ctx context.Context, keyword string, limit int) ([]lxnode.Song, error)
	ResolveCandidates(ctx context.Context, source string, info map[string]any, quality string, scripts []string) ([]lxnode.Candidate, error)
	// Status 只用来回答「宿主现在能不能用」（`{"state":"ready"}` 之类）。
	Status() map[string]any
}

// FetcherConfig 组装一个「取音 + 落盘」的能力。
type FetcherConfig struct {
	// Pool 是平台直链解析器（网易/QQ + musicdl 注册进来的那些）。纯 Go、
	// 不需要任何外部进程 —— 这是后台下载能「关掉网页也照跑」的底气。
	Pool *online.Pool
	// Lx 是服务端洛雪宿主（可 nil）。用户没开「服务端洛雪宿主」时它是 nil，
	// 这时只能走平台直链：能下，但冷门歌/无损档可能拿不到。
	Lx LxHost
	// Scripts 返回用户选中并排好序的洛雪音源脚本名（可 nil）。
	Scripts func() []string
	// Channels 返回生效的取音渠道顺序（nil = config.DefaultDownloadChannels）。
	Channels func() []string
	// DownloadSources 返回 musicdl 启用的平台短码（nil/空 = 外挂池不可用）。
	DownloadSources func() []string
	// Searcher 是「按平台搜同名歌」的注入口（nil = pkg/search 的真实实现）。
	Searcher func(keyword, platform string) []search.UnifiedSong
	// LocalAPI 是本机后端地址（`http://127.0.0.1:<port>`）。落盘复用现成的
	// `/api/download/song`，不在这里重复实现一遍打标签/写歌词/命名。
	LocalAPI string
	// Token 是本机后台的 API Token（FN_API_TOKEN）。**必须带上**：authMode=token
	// 时连 127.0.0.1 也要校验，否则后端队列自己调 /api/download/song 会被 401 --
	// 用户看到的是「下载全失败：下载接口 HTTP 401」，却和音乐本身毫无关系。
	Token string
	// Prefs 返回下载偏好（要不要内嵌封面/写同名 .lrc），与手动下载同一套开关。
	Prefs func() map[string]any
	// SavedDir 返回下载落盘目录（只用于在 status 里如实回报，队列不读它）。
	// 真正的目录由 `/api/download/song` 按系统设置解析 —— 队列**不应该**
	// 自己维护一份目录真相，所以这里只读。
	SavedDir func() string
	// Client 可 nil（用带超时的默认值）。
	Client *http.Client
	Logf   func(string, ...any)
	// QualityMode 返回「下载音质」全局模式（config.DownloadQuality* 三选一）：
	//   follow    = 跟随页面设置：用任务点名的档位，缺档时降级兜底；
	//   top_only  = 仅下载最高：阶梯砍到只剩最高一档，缺就失败，不降；
	//   auto_lower= 自动降档：一律先要最高，拿不到就降。
	// 可 nil（= 跟随，即默认行为）。
	QualityMode func() string
	// Strategy 返回下载调度策略（config.StrategyOrder / RoundRobin / Random / Balance）。
	// 它只决定「每首歌先问哪条渠道」，不改变允许集与音质判据。nil = order。
	Strategy func() string
	// Health 是音源冷却表（可 nil = 不做冷却，也不统计）。
	// 取音计划会把冷却中的源排到后面、失败时记账，队列页据此显示冷却倒计时。
	Health *SourceHealth
}

// modeAllowsLower 报告当前模式下「平台没有点名的档」时能不能退一步用它实际有的。
// 三种模式里只有「仅下载最高」说不 —— 其余都按用户最初的诉求：
// 「平台没有这一档，也可以下载平台有的啊」。
func (cfg FetcherConfig) modeAllowsLower() bool {
	if cfg.QualityMode == nil {
		return true
	}
	return config.QualityModeAllowsLower(cfg.QualityMode())
}

// modeIsTopOnly 报告当前是否「仅下载最高」（阶梯要砍成只剩一档）。
func (cfg FetcherConfig) modeIsTopOnly() bool {
	if cfg.QualityMode == nil {
		return false
	}
	return config.NormalizeQualityMode(cfg.QualityMode()) == config.DownloadQualityTopOnly
}

// ChannelStatus 是某条取音渠道的可用性（给 /api/download/backend/status 用）。
type ChannelStatus struct {
	ID      string `json:"id"` // native / dl / lx
	Enabled bool   `json:"enabled"`
	Ready   bool   `json:"ready"`
	Reason  string `json:"reason,omitempty"`
	// Optional 标记「有更好、没有也能下」的渠道（目前只有服务端洛雪宿主）。
	// 2026-10-25 用户：「下载界面显示落雪宿主未开启，检查有问题」——宿主属于**音源侧**
	// 的可选能力，前端不该把它当成下载故障摆在渠道列表里，所以这里显式标可选，
	// 由前端决定折叠（下载页只显示必需渠道，音源管理页展示宿主状态）。
	Optional bool `json:"optional,omitempty"`
	// SavedDir 是下载落盘目录（后端真正使用的那个，不是前端记忆值）。
	// 2026-10-25 用户：「下载-队列-去掉目录选择」—— 队列页不再给入口，
	// 目录只在「系统 → 设置 → 存储目录」改；这里回报实际值，队列页只做只读展示。
	SavedDir string `json:"dir,omitempty"`
}

// Availability 是「后台下载现在到底能不能用」的自述。
//
// ⚠️ 这里的 ready **不等于**「什么都能下」：洛雪宿主默认关闭时原生渠道仍然
// 可用（ready=true），但没有平台 id 的冷门歌会拿不到直链。前端必须看
// channels 逐条说明，不能把总开关显示成「全部可用」。
type Availability struct {
	Ready    bool            `json:"ready"`
	Reason   string          `json:"reason,omitempty"`
	Channels []ChannelStatus `json:"channels"`
	// LxHost 是宿主的原始状态（off / starting / ready / failed）。
	LxHost string `json:"lx_host"`
	// Dir 是后台队列实际落盘目录（前端只读展示）。
	Dir string `json:"dir,omitempty"`
}

// channelsOf 返回清洗后的渠道顺序（与自动下载共用同一套配置语义）。
func (cfg FetcherConfig) channelsOf() []string {
	var out []string
	if cfg.Channels == nil {
		out = append([]string(nil), config.DefaultDownloadChannels...)
	} else {
		out = config.NormalizeDownloadChannels(cfg.Channels())
	}
	// 再按「此刻真的能用」摘一遍：用户关掉的不复活，但洛雪没脚本 / 外挂池没源 /
	// 原生没解析器时把那条摘掉，免得每条任务先白等一轮必然失败的解析。
	if cap := cfg.channelAvailability(); cap != nil {
		out = config.EffectiveDownloadChannels(out, *cap)
	}
	return out
}

// strategySeq 是轮询的全局游标：每「取音计划」前进一格。
//
// 放在包级而不是 Queue 上，是因为取音计划由 Fetcher 闭包产生，队列只负责
// 逐条调用 —— 让队列记住「上一首从哪条渠道开始」会多一份要持久化的状态。
var strategySeq atomic.Uint64

// applyStrategy 按调度策略给渠道排序。
//
// 为什么在渠道层面做、不在候选层面做：候选排序是「按实际档位从高到低」这条
// 铁律的地盘（见 sortAttempts），拿调度去覆盖它等于让 320k 排在 flac 前面。
// 调度只回答「先问谁」，档位仍然说话。
func (cfg FetcherConfig) applyStrategy(channels []string) []string {
	if len(channels) < 2 {
		return channels
	}
	strategy := config.StrategyOrder
	if cfg.Strategy != nil {
		strategy = config.NormalizeDownloadStrategy(cfg.Strategy())
	}
	out := append([]string(nil), channels...)
	switch strategy {
	case config.StrategyRoundRobin:
		// 轮询：每首换一条起点。用全局游标而不是随机 —— 用户要的是「均匀分摊」，
		// 随机会连着重同一条，看起来像没生效。
		shift := int(strategySeq.Add(1)-1) % len(out)
		out = append(out[shift:], out[:shift]...)
	case config.StrategyRandom:
		r := rand.New(rand.NewSource(time.Now().UnixNano() ^ int64(strategySeq.Add(1))))
		r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	case config.StrategyBalance:
		// 负载均衡：把最近状态最好的渠道排前面。
		// 打分口径 = 成功次数 - 失败次数×2：一次失败比一次成功更能说明问题，
		// 连续失败还会触发冷却（cold 的源直接排最后）。
		snap := map[string]SourceStatus{}
		if cfg.Health != nil {
			for _, s := range cfg.Health.Snapshot() {
				snap[s.ID] = s
			}
		}
		score := func(id string) int {
			switch id {
			case config.DLChannelNative:
				return 0
			case config.DLChannelLx:
				return -1 // 洛雪宿主串行、一次一条，天生比原生慢
			case config.DLChannelMusicDL:
				return -2
			}
			return 0
		}
		sort.SliceStable(out, func(i, j int) bool {
			return channelBalanceScore(out[i], snap, score) > channelBalanceScore(out[j], snap, score)
		})
	}
	return out
}

// channelBalanceScore 给渠道打一个「此刻该不该先用」的分。
//
// 单条渠道的分数取它内部各源的平均：外挂池有 20 个源，其中一两个冷却不代表
// 整条渠道该让位。
func channelBalanceScore(ch string, snap map[string]SourceStatus, base func(string) int) int {
	sum, n := 0, 0
	for id, st := range snap {
		switch ch {
		case config.DLChannelNative:
			if strings.HasPrefix(id, "lx:") || isDLSourceID(id) {
				continue
			}
		case config.DLChannelLx:
			if !strings.HasPrefix(id, "lx:") {
				continue
			}
		case config.DLChannelMusicDL:
			// 洛雪伪源（lx:wy）也算「非原生」，必须在这里显式排掉，
			// 否则它的成绩会混进外挂池的均值里。
			if strings.HasPrefix(id, "lx:") || !isDLSourceID(id) {
				continue
			}
		default:
			continue
		}
		v := st.OK - st.Fails*2
		if st.Cooling {
			v -= 10
		}
		sum += v
		n++
	}
	if n == 0 {
		return base(ch) * 10
	}
	return sum / n
}

// isDLSourceID 判断这个源标识是不是外挂池（musicdl）的短码。
// 原生平台是已知四家；洛雪带 "lx:" 前缀；剩下的都当外挂池。
func isDLSourceID(id string) bool {
	switch id {
	case "wy", "tx", "kg", "kw":
		return false
	}
	return id != ""
}

// channelAvailability 汇总三条渠道此刻的可执行性（nil = 不做这一层裁剪）。
//
// ⚠️ 判 LxUsable 时**必须**看脚本名单，不能只看宿主状态：宿主 ready 但用户一个
// 脚本都没勾选时，ResolveCandidates 拿到的 scripts 是空 -> 宿主内部按「全部脚本」
// 走（老口径），而我们这边一旦脚本清单为空就该自己知道这条路是空的。
func (cfg FetcherConfig) channelAvailability() *config.ChannelAvailability {
	if cfg.Channels == nil && cfg.Lx == nil && cfg.DownloadSources == nil {
		return nil // 裸配置（单测/兜底路径）：不做裁剪
	}
	return &config.ChannelAvailability{
		LxUsable:       cfg.Lx != nil && cfg.lxState() == "ready" && len(cfg.scripts()) > 0,
		MusicDLSources: cfg.dlSources(),
		NativeOK:       cfg.Pool != nil,
	}
}

// savedDir 安全读 SavedDir（nil 时返回空串，接口里字段即省略）。
func (cfg FetcherConfig) savedDir() string {
	if cfg.SavedDir == nil {
		return ""
	}
	return strings.TrimSpace(cfg.SavedDir())
}

func (cfg FetcherConfig) dlSources() []string {
	if cfg.DownloadSources == nil {
		return nil
	}
	out := make([]string, 0, 6)
	seen := map[string]bool{}
	for _, p := range cfg.DownloadSources() {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func (cfg FetcherConfig) searcher() func(keyword, platform string) []search.UnifiedSong {
	if cfg.Searcher != nil {
		return cfg.Searcher
	}
	return func(keyword, platform string) []search.UnifiedSong {
		// 每个源只取前几首：要回答的是「有没有同名的更好版本」，不是全捞回来。
		return search.Search(keyword, platform, 1, 3)
	}
}

// lxState 把宿主状态压成 off / starting / ready / failed 四个词。
func (cfg FetcherConfig) lxState() string {
	if cfg.Lx == nil {
		return "off"
	}
	st := ""
	if s := cfg.Lx.Status(); s != nil {
		if v, ok := s["state"].(string); ok {
			st = strings.ToLower(strings.TrimSpace(v))
		}
	}
	switch st {
	case lxnode.StateReady:
		return "ready"
	case lxnode.StateStarting:
		return "starting"
	case lxnode.StateFailed:
		return "failed"
	case "", lxnode.StateStopped:
		return "off"
	default:
		return st
	}
}

// Availability 报告各渠道现状（ready 的口径见类型注释）。
func (cfg FetcherConfig) Availability() Availability {
	channels := cfg.channelsOf()
	lx := cfg.lxState()
	dl := cfg.dlSources()
	out := Availability{LxHost: lx}
	// 渠道分两类看（2026-11-01，issue #11）：
	//
	//	· **必需渠道**（原生 / musicdl）—— 只要有一个能用，后台下载就算「能用」；
	//	· **可选渠道**（洛雪宿主）—— 它只补某些链路的缺，不能拿来撑 ready。
	//
	// 以前 lx 也参与 anyReady。后果很能骗人：用户 11 个洛雪源测速全绿（测速跑在
	// 浏览器里，跟宿主一点关系没有）而原生渠道其实没起来时，界面照样显示「可用」，
	// 任务全进队列，再一条条失败 —— 用户看到的就是「没有任何可用的取音渠道」
	// 却不知道到底哪条路断了。反过来的坑一起堵上：用户把必需渠道全关、只留洛雪
	// 宿主时，lx ready 就是唯一能取音的路，那种情况必须算能用（否则明明下得动
	// 却全被判 no_channel 跳过）。
	requiredEnabled, requiredReady, optionalReady := false, false, false
	for _, id := range channels {
		cs := ChannelStatus{ID: id, Enabled: true}
		switch id {
		case config.DLChannelNative:
			requiredEnabled = true
			if cfg.Pool != nil {
				cs.Ready = true
			} else {
				cs.Reason = "平台直链解析器未初始化"
			}
		case config.DLChannelMusicDL:
			requiredEnabled = true
			switch {
			case cfg.Pool == nil:
				cs.Reason = "平台直链解析器未初始化"
			case len(dl) == 0:
				cs.Reason = "musicdl 未启用（没有启用的外挂平台）"
			default:
				cs.Ready = true
			}
		case config.DLChannelLx:
			cs.Optional = true
			if cfg.Lx != nil && lx == "ready" {
				cs.Ready = true
			} else {
				cs.Reason = lxReason(lx)
			}
		}
		switch {
		case cs.Ready && cs.Optional:
			optionalReady = true
		case cs.Ready:
			requiredReady = true
		}
		out.Channels = append(out.Channels, cs)
	}
	out.Dir = cfg.savedDir()
	out.Ready = requiredReady || (optionalReady && !requiredEnabled)
	if !out.Ready {
		out.Reason = cfg.noChannelReason()
	}
	return out
}

// noChannelReason 给「一条路都走不通」时**可操作**的说法。
//
// 原来这里只有一句「没有任何可用的取音渠道」——用户拿着它去翻那 11 个显示正常的
// 洛雪源，翻不出任何结论（issue #11 原话：「全都测试正常，但是下载就全失败」）。
// 现在把「是哪条路断了」和「去哪儿点」一并写出来。
func (cfg FetcherConfig) noChannelReason() string {
	channels := cfg.channelsOf()
	parts := make([]string, 0, 3)
	if config.ChannelEnabled(channels, config.DLChannelNative) && cfg.Pool == nil {
		parts = append(parts, "原生：平台直链解析器未初始化")
	}
	if config.ChannelEnabled(channels, config.DLChannelMusicDL) && len(cfg.dlSources()) == 0 {
		parts = append(parts, "musicdl：没有启用的外挂平台")
	}
	if !config.ChannelEnabled(channels, config.DLChannelNative) &&
		!config.ChannelEnabled(channels, config.DLChannelMusicDL) {
		parts = append(parts, "原生 / musicdl 渠道都被关掉了（设置 → 下载渠道）")
	}
	if config.ChannelEnabled(channels, config.DLChannelLx) {
		parts = append(parts, "洛雪："+lxReason(cfg.lxState())+"（去 音源管理 → 服务端洛雪宿主 打开）")
	}
	if len(parts) == 0 {
		return "没有任何可用的取音渠道"
	}
	return "没有任何可用的取音渠道：" + strings.Join(parts, "；")
}

func lxReason(state string) string {
	switch state {
	case "off":
		return "服务端洛雪宿主未开启（默认关闭）"
	case "starting":
		return "服务端洛雪宿主正在启动"
	case "failed":
		return "服务端洛雪宿主启动失败"
	default:
		return "服务端洛雪宿主不可用（" + state + "）"
	}
}

// CanDownload 判断这条任务现在有没有可能被取到（接口层用它在提交时给出
// 明确的 no_channel，而不是让任务排队后再失败）。
func (cfg FetcherConfig) CanDownload(it Item) bool {
	// 指定了音源脚本：能不能下只取决于洛雪宿主，别让原生/外挂池的存在
	// 把它「放行」进来再在下的时候才发现宿主没开。
	if it.PinScript != "" {
		return cfg.Lx != nil && cfg.lxState() == "ready"
	}
	channels := cfg.channelsOf()
	if strings.TrimSpace(it.Platform) != "" && strings.TrimSpace(it.PlatformID) != "" &&
		config.ChannelEnabled(channels, config.DLChannelNative) && cfg.Pool != nil {
		return true
	}
	if config.ChannelEnabled(channels, config.DLChannelLx) && cfg.lxState() == "ready" {
		return true
	}
	if config.ChannelEnabled(channels, config.DLChannelMusicDL) && cfg.Pool != nil && len(cfg.dlSources()) > 0 {
		// 外挂池只能靠搜索匹配，同名歌有没有得搜了才知道；这里给「有可能」。
		return true
	}
	return false
}

// capItemTier 把任务的点播档位钉在「用户允许的上限」上：点 320k 就永远不下无损，
// 点 128k 就永远不下 320k。用户直接点「最高音质」（quality=highest / 空）时不设上限。
//
// 为什么要钉：tiersFor 会按「点名档 + 更低档」生成阶梯，本身不会往上问；但候选源
// （尤其是 musicdl / 洛雪的搜索结果）经常**声明**一个更高的档 —— 那些源会按声明值
// 插队，最后下回来一个比用户要的还大的文件。用户的选择是硬约束，不是建议。
// 只降不升：声明档低于上限时保留声明档（别把 128k 的源抬成 320k 去要）。
//
// 「仅下载最高」模式（top_only）不在此列：那种模式本来就只认点名那一档。
func capItemTier(it Item, cfg FetcherConfig) Item {
	want := normalizeTier(it.Quality)
	if want == "" || cfg.modeIsTopOnly() {
		return it
	}
	// 无损上限：质量上等同 highest，不动。
	if online.TierRank(want) >= online.TierRank(online.TierLossless) {
		return it
	}
	// strict 语义：用户点的是「就要这一档」，`it.Quality` 保持点名值即可，
	// tiersFor 会据此只问这一档及更低档。
	it.Quality = want
	return it
}

// coverFromSearch 用平台搜索给这首歌找回封面地址（找不到返回空串）。
//
// 判据与取音一致：歌名/歌手/时长都要对得上，宁可返回空也不要把别的版本的
// 封面写进这首歌 —— 封面错了比没封面更难发现。
func coverFromSearch(cfg FetcherConfig, it Item) string {
	plat := strings.TrimSpace(it.Platform)
	if plat == "" {
		return ""
	}
	keyword := strings.TrimSpace(it.Name + " " + it.Singer)
	if keyword == "" {
		return ""
	}
	songs := cfg.searcher()(keyword, plat)
	if best := pickUnifiedSong(songs, it, plat); best != nil {
		if u := strings.TrimSpace(best.Cover); u != "" {
			return u
		}
	}
	return ""
}

// NewFetcher 返回可直接交给 Queue 的取音函数。
func NewFetcher(cfg FetcherConfig) Fetcher {
	logf := cfg.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	// ⚠️ 必须回写：resolveURL/planAttempts 读的是 cfg.Logf。只在局部留一个
	// fallback 变量的话，那些函数拿到的是 nil，一打日志就 panic。
	cfg.Logf = logf

	client := cfg.Client
	if client == nil {
		// 单首无损几十兆，超时要够；但也不能无限等 —— 一条卡住会堵住整条队列。
		client = &http.Client{Timeout: 4 * time.Minute}
	}
	return func(ctx context.Context, it Item) (Result, error) {
		if cfg.Health != nil {
			// 一条任务结束就把「正在使用」清掉，避免队列空闲时界面上还挂着
			// 上一首的源（用户会以为一直在用它）。
			defer cfg.Health.ClearActive()
		}
		if strings.TrimSpace(it.Name) == "" {
			return Result{}, fmt.Errorf("缺少歌名")
		}
		// 封面兜底：界面提交时没带封面（歌单导入 / 订阅发现都有这种情况）就跑一次
		// 平台搜索把图补上。缺了它，落盘的文件没有内嵌封面，本地曲库那一列
		// 就只剩 💿（2026-11-01 用户：「本地曲库还是看不到封面」）。
		// 只补一次、只认同名同版那一首的结果，拿不到就算了，绝不阻塞下载。
		if strings.TrimSpace(it.Cover) == "" {
			it.Cover = coverFromSearch(cfg, it)
		}
		// 候选档位设上限：用户点了 128k / 320k 就不该再问无损流水（既要不到、白等
		// 超时，还会把「声明无损实际 128k」的源排到前面）。点 highest 时不动。
		it = capItemTier(it, cfg)
		attempts, err := planAttempts(ctx, cfg, it)
		if err != nil && cfg.modeAllowsLower() {
			// 「逐渠道探测、挑音质最好的那条下」的第二腿（2026-11-01 用户口径：
			// 多条后台服务分别探，最后按音质挑）。
			//
			// 为什么要兜这一层：`planAttempts` 是「先按用户渠道顺序问，问到顶就收工」，
			// 各渠道的候选仍会统一按档位排序 —— 但它有一个硬限制：**某个渠道连一条
			// 都没给出来**时（典型：用户只勾了 native，而 native 对 QQ 匿名点不出无损），
			// 整首歌就当场失败，明明另外两条路能拿到 320k 也没机会。
			//
			// 所以「一条候选都没有」时再跑一轮全渠道探测：不受渠道顺序影响、不问顶就收、
			// 把能拿到的档位全收进表里再挑最高的那条。用户关掉的渠道不复活
			// （探测范围与 channelsOf 同一口径）。
			if alt, aerr := probeAllChannels(ctx, cfg, it); len(alt) > 0 {
				logf("[BACKEND-DL] 取音计划重探：%d 条候选（%s）", len(alt), planSummary(alt))
				attempts, err = alt, nil
			} else if aerr != nil {
				logf("[BACKEND-DL] 取音计划重探失败：%v", aerr)
			}
		}
		if err != nil {
			return Result{}, err
		}
		// 任务日志（渠道视角）：计划里有什么、每条落在哪个域名上。
		// 域名是排障的关键信息（「403 的是哪一家 CDN」），但**直链本身绝不能出现**
		// ——它带 token/签名，整条打进日志等于把下载凭据写进 qulv.log
		//（2026-11-01 用户口径：只记域名）。
		logf("[BACKEND-DL] 取音计划：%d 条候选（%s）", len(attempts), planSummary(attempts))
		// 按「实际档位从高到低」挨个试：解析成功不等于能下（CDN 403、试听片段、
		// 直链过期都是常见的），换下一条比让整首歌失败划算。
		var failures []string
		downgraded := false    // 坏流降档一轮只做一次，不许来回降
		sameTierTried := false // 坏流「同档换源」也只试一次
		// 已经试过的直链：第二腿补探时据此跳过重复候选（同一条 CDN 链接必然再失败）。
		tried := make(map[string]bool, len(attempts))
		for i, a := range attempts {
			// 每条候选单独留痕：失败的用户反馈多是「换了源还是不行」，
			// 只有逐条记录才能回答「到底试了几家、各家怎么挂的」。
			logf("[BACKEND-DL] 尝试 %d/%d：%s 档位 %s（域名 %s）",
				i+1, len(attempts), orDash(a.label), orDash(a.tier), applog.HostOf(a.url))
			tried[a.url] = true
			res, derr := runAttempt(ctx, client, cfg, it, a)
			if derr == nil {
				logf("[BACKEND-DL] 取音成功：%s 档位 %s（域名 %s）→ %s",
					orDash(a.label), orDash(res.Quality), applog.HostOf(a.url), res.Path)
				return res, nil
			}
			logf("[BACKEND-DL] 该候选失败：%s 档位 %s（域名 %s）：%v",
				orDash(a.label), orDash(a.tier), applog.HostOf(a.url), derr)
			failures = append(failures, fmt.Sprintf("%s/%s：%v", a.channel, firstNonEmpty(a.tier, "?"), derr))
			// 坏流先换源、同档再来一次：同档位的另一条候选（别家音源）往往是
			// 另一条转码链路，坏流通常只坏这一家。这比直接降档划算 —— 用户要的是
			// 无损，换一家无损能拿到就没必要降 320k。一轮只试一次，不许逐条重放。
			if isCorruptLossless(derr) && !sameTierTried {
				if same := sameTierRemaining(attempts[i+1:], a.tier); same != nil {
					sameTierTried = true
					logf("[BACKEND-DL] 无损流损坏，同档换源再试一次：%s（域名 %s）",
						orDash(same.label), applog.HostOf(same.url))
					tried[same.url] = true
					res2, derr2 := runAttempt(ctx, client, cfg, it, *same)
					if derr2 == nil {
						logf("[BACKEND-DL] 同档换源取音成功：%s 档位 %s（域名 %s）→ %s",
							orDash(same.label), orDash(res2.Quality), applog.HostOf(same.url), res2.Path)
						return res2, nil
					}
					logf("[BACKEND-DL] 同档换源也失败：%s 档位 %s（域名 %s）：%v",
						orDash(same.label), orDash(same.tier), applog.HostOf(same.url), derr2)
					failures = append(failures, fmt.Sprintf("%s/%s：%v", same.channel, firstNonEmpty(same.tier, "?"), derr2))
				}
			}
			// 无损坏流（帧 CRC 不过）→ 直链本身是坏的，重试同档没意义；
			// 320K 是另一条编码链路，通常完好 —— 允许降档时降到 320k 再试一次。
			// 坏流降档要能**逐级**走完 320k → 128k：只降一次时，若 320k 那条
			// 恰好也是同一批转码产物（同样损坏）就整首失败，而 128k 往往是
			// 另一条编码链路、完好可用。
			if isCorruptLossless(derr) && !downgraded && cfg.modeAllowsLower() {
				// 先看计划里有没有**已经探好的**低档候选（通常有：计划在探测阶段
				// 就把 320k/128k 都收进来了）。有就直接用它，不必再解析一次 ——
				// 这也是「最高音质失败 → 自动切下一档」最省事的执行面。
				//
				// 注意「改试计划内的候选」只能当**降级的立刻兑现**，不能替整体排序：
				// 计划里排在后面的候选档位可能比眼前这条高（例如前面是 flac 坏流，
				// 后面还有 320k、再后面才是更低的 128k）。所以这里只在「按原顺序
				// 继续往下试」已经不可能拿到更高档时才提前跳过去 —— 否则会把本该
				// 拿到的 320k 让给 128k。
				// 计划里排在后面的候选按原顺序本来就会轮到，这里插进来只为
				// 「尽快兑现一次降级」，避免沿用坏直链重试。挑的时候必须挑
				// **档位最高的那条低档候选**，而不是第一条 —— 否则会拿 128k
				// 顶掉本来能拿到的 320k（2026-11-01 实测：稻香 flac 坏流后
				// 直接用了 128k，明明计划里还有 320k）。
				if next := bestLowerRemaining(attempts[i+1:], a.tier); next != nil {
					logf("[BACKEND-DL] 无损流损坏，改试计划内的 %s 候选：%s（域名 %s）",
						orDash(next.tier), orDash(next.label), applog.HostOf(next.url))
					tried[next.url] = true
					res2, derr2 := runAttempt(ctx, client, cfg, it, *next)
					if derr2 == nil {
						logf("[BACKEND-DL] 降档取音成功：%s 档位 %s（域名 %s）→ %s",
							orDash(next.label), orDash(res2.Quality), applog.HostOf(next.url), res2.Path)
						return res2, nil
					}
					failures = append(failures, fmt.Sprintf("%s/%s：%v", next.channel, firstNonEmpty(next.tier, "?"), derr2))
				}
				for _, lower := range corruptLowerTiers(a.tier) {
					fb := cfg.corruptFallbackTo(ctx, a, it, lower)
					if fb == nil {
						continue
					}
					logf("[BACKEND-DL] 无损流损坏，尝试降档到 %s 再下一次：%s（域名 %s）",
						lower, orDash(a.label), applog.HostOf(a.url))
					tried[fb.url] = true
					res2, derr2 := runAttempt(ctx, client, cfg, it, *fb)
					if derr2 == nil {
						logf("[BACKEND-DL] 降档取音成功：%s 档位 %s（域名 %s）→ %s",
							orDash(fb.label), orDash(res2.Quality), applog.HostOf(fb.url), res2.Path)
						return res2, nil
					}
					failures = append(failures, fmt.Sprintf("%s/%s：%v", fb.channel, firstNonEmpty(fb.tier, "?"), derr2))
					if !isCorruptLossless(derr2) {
						// 降档后已不是坏流（403/限流之类）：再降档也没用，收手。
						break
					}
				}
				downgraded = true // 一轮只降一遍，不许反复
			}
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
		}
		// ── 第二腿：全部失败之后，把没问过的渠道补问一遍 ──
		//
		// planAttempts 的设计是「问到顶就收工」：拿到无损直链后不再问后面的渠道。
		// 省外呼的代价是——那条直链 403/断流时计划里只剩它，而没探过的渠道明明
		// 能下，整首歌却直接失败（用户看到的是「换了源还是不行」，其实另一条路
		// 根本没问）。这里补一轮全渠道探测（不受顺序影响，能收的档位都收），
		// 跳过已经试过的 URL，再往下试一次。
		//
		// 只补这一轮、不递归；只在「一条候选都没成功」之后跑，正常路径不会多
		// 一次外呼。档位上限仍由 probeAllChannels 按模式裁（「仅下载最高」只问
		// 点名那一档）。
		if ctx.Err() == nil {
			alt, aerr := probeAllChannels(ctx, cfg, it)
			if len(alt) > 0 {
				fresh := make([]attempt, 0, len(alt))
				for _, a := range alt {
					if tried[a.url] {
						continue
					}
					tried[a.url] = true
					fresh = append(fresh, a)
				}
				if len(fresh) > 0 {
					logf("[BACKEND-DL] 计划内 %d 条全部失败，补探其余渠道：%d 条新候选（%s）",
						len(attempts), len(fresh), planSummary(fresh))
				}
				for i, a := range fresh {
					logf("[BACKEND-DL] 补探尝试 %d/%d：%s 档位 %s（域名 %s）",
						i+1, len(fresh), orDash(a.label), orDash(a.tier), applog.HostOf(a.url))
					res, derr := runAttempt(ctx, client, cfg, it, a)
					if derr == nil {
						logf("[BACKEND-DL] 补探取音成功：%s 档位 %s（域名 %s）→ %s",
							orDash(a.label), orDash(res.Quality), applog.HostOf(a.url), res.Path)
						return res, nil
					}
					logf("[BACKEND-DL] 补探候选失败：%s 档位 %s（域名 %s）：%v",
						orDash(a.label), orDash(a.tier), applog.HostOf(a.url), derr)
					failures = append(failures, fmt.Sprintf("%s/%s：%v", a.channel, firstNonEmpty(a.tier, "?"), derr))
					if ctx.Err() != nil {
						return Result{}, ctx.Err()
					}
				}
			} else if aerr != nil {
				logf("[BACKEND-DL] 补探其余渠道失败：%v", aerr)
			}
		}
		logf("[BACKEND-DL] 全部候选失败（共 %d 条）：%s", len(failures), strings.Join(failures, "；"))
		return Result{}, fmt.Errorf("所有取音尝试都失败：%s", strings.Join(failures, "；"))
	}
}

// ── 取音计划 ────────────────────────────────────────────────────────────

// attempt 是一次「已探测到直链、还没落盘」的尝试。
//
// 与 pkg/intercept 的 dlAttempt 同构：分渠道收集，最后按**实际档位**排序 ——
// 为什么不能「先平台直链拿到 320k 就直接下」：洛雪可能能给无损，先返回就等于
// 永远拿不到（见 HANDOVER「下载音质」那条的铁律）。
type attempt struct {
	channel string
	url     string
	tier    string // 实际档位（能回读就用回读值）
	source  string // 平台/音源标识，落盘登记要用
	label   string // 排障用：「lx/全豆要」这种
	size    int64
	score   int
	pos     int // 同渠道内的候选顺序（洛雪脚本顺序 / 外挂源顺序）
	// unproven = 宿主探测没结论（超时/DNS）。既没证明能下也没证明死了，
	// 排在所有 proven 之后 —— 拿它当主力是在赌网络。
	unproven bool
}

// attemptHealthKey 把一次尝试映射到「音源健康度」表里的键。
//
// 挪雪候选的 source 是脚本声明的平台（wy / tx…），和原生同名 —— 不区分的话
// 洛雪脚本出问题会把「原生网易云」一起标成冷却中，而这两条路根本不共命运。
func attemptHealthKey(a attempt) string {
	src := strings.ToLower(strings.TrimSpace(a.source))
	if src == "" {
		return ""
	}
	if a.channel == config.DLChannelLx && !strings.HasPrefix(src, "lx:") {
		return "lx:" + src
	}
	return src
}

// planAttempts 按用户排的渠道逐条探测，返回排序后的计划（最好的在前）。
func planAttempts(ctx context.Context, cfg FetcherConfig, it Item) ([]attempt, error) {
	tiers := tiersFor(it.Quality)
	// 「仅下载最高」把阶梯砍到只剩点名的那一档：默认阶梯是会逐档往下问的
	//（flac 不行问 320k、再不行问 128k），那正是「自动降档」的语义；
	// top_only 要的是「给不了最高就失败」，所以只留第一档。
	if cfg.modeIsTopOnly() && len(tiers) > 1 {
		tiers = tiers[:1]
	}
	ceil := ceilingRank(tiers)
	channels := cfg.applyStrategy(cfg.channelsOf())
	// 用户指定了音源脚本：只走洛雪、且只问这一个脚本。
	// 不做「先试原生再退回」的兜底 —— 点的是「用这个源下」，
	// 悄悄换源会把「这个源其实下不了」这个更有用的信息藏起来。
	if it.PinScript != "" {
		channels = []string{config.DLChannelLx}
	}
	if len(channels) == 0 {
		return nil, fmt.Errorf("没有启用任何取音渠道")
	}

	var attempts []attempt
	var notes []string

	for _, ch := range channels {
		pos := 0
		add := func(a attempt) {
			a.pos = pos
			pos++
			if a.score < 0 {
				a.score = 0
			}
			attempts = append(attempts, a)
		}
		switch ch {
		case config.DLChannelNative:
			if cfg.Pool == nil || strings.TrimSpace(it.Platform) == "" || strings.TrimSpace(it.PlatformID) == "" {
				if cfg.Pool == nil {
					notes = append(notes, "原生：解析器未初始化")
				} else {
					notes = append(notes, "原生：这条任务没有平台 id")
				}
				break
			}
			plat := strings.ToLower(strings.TrimSpace(it.Platform))
			if strings.HasPrefix(plat, "lx:") {
				notes = append(notes, "原生：平台是洛雪伪源")
				break
			}
			res, err := cfg.Pool.ResolveLadder(ctx, plat, it.PlatformID, tiers)
			// ⚠️ 只用 ResolveLadder，绝不用 Pool.Resolve：后者档位由平台决定，
			// 网易那条免登录接口固定 br=320000 → 永远只能拿 320k mp3。
			if err != nil || res == nil || strings.TrimSpace(res.URL) == "" {
				// 阶梯问完了还是拿不到 —— 但「平台没有这一档」≠「这首歌下不了」。
				// 用户点的是无损，平台只有 320k 时，那就用 320k 把它下下来
				//（模式说了算：仅下载最高不降，其余都降 —— 见 fallbackLower）。
				if fb, _ := cfg.fallbackLower(ctx, plat, it.PlatformID, it, err); fb != nil {
					add(attempt{
						channel: config.DLChannelNative,
						url:     fb.URL,
						tier:    fb.Tier,
						source:  plat,
						label:   "native/" + plat + "(降级)",
						size:    fb.Size,
						score:   scoreOf(fb.Tier, ""),
					})
					break
				}
				notes = append(notes, fmt.Sprintf("原生：%v", firstErr(err)))
				break
			}
			tier := res.Tier
			if strings.TrimSpace(tier) == "" {
				tier = tierFromFormat(res.Format, res.Bitrate)
			}
			add(attempt{
				channel: config.DLChannelNative,
				url:     res.URL,
				tier:    tier,
				source:  plat,
				label:   "native/" + plat,
				size:    res.Size,
				score:   scoreOf(tier, ""),
			})

		case config.DLChannelLx:
			if cfg.Lx == nil || cfg.lxState() != "ready" {
				notes = append(notes, "洛雪："+lxReason(cfg.lxState()))
				break
			}
			scripts := cfg.scripts()
			if it.PinScript != "" {
				// 只问用户点名的那一个脚本；其余脚本即使启用也不问。
				scripts = []string{it.PinScript}
			}
			want := tiers[0]
			// 「仅下载最高」对洛雪候选同样成立：script 声明或字节数推出来
			// 是低档的（tier != want）直接不要；unproven（探测没结论）保留 ——
			// 全砍会把洛雪渠道整个废掉。
			strict := cfg.modeIsTopOnly()
			takeLx := func(a attempt) bool {
				return !strict || a.tier == "" || a.tier == want
			}
			// 洛雪要按**整套阶梯**逐档问，不能只问最高档。
			//
			// 2026-11-01（用户报「最高音质下载失败后应该自动切下一个音质」）：
			// 旧实现只把 tiers[0] 交给脚本 —— 脚本对无损答不出来（冷门歌、或
			// 脚本只支持有损）时这个渠道当场放弃，而洛雪往往正是那首曲子唯一
			// 能下 320k 的地方。「仅下载最高」仍然只问一档。
			lxTiers := tiers
			if strict && len(lxTiers) > 1 {
				lxTiers = lxTiers[:1]
			}
			// 非「仅下载最高」时放宽：只要不高于用户点名的那一档都收
			//（更低档是降级结果，正是我们要的）。
			looseTakeLx := func(a attempt) bool {
				if strict {
					return takeLx(a)
				}
				return a.tier == "" || online.TierRank(a.tier) <= online.TierRank(want)
			}
			// collectLx 把一个来源在整个阶梯上的候选收进来：哪一档拿到就停，
			// 因为候选随后会按实际档位统一排序，更低档不会更好，只会白占名额。
			collectLx := func(source string, info map[string]any) bool {
				got := false
				for _, tier := range lxTiers {
					if len(attempts) >= maxAttempts {
						break
					}
					cands, err := cfg.Lx.ResolveCandidates(ctx, source, info, tier, scripts)
					if err != nil {
						// 只记最高档的失败：低档问不到是常态，每档都记会刷成噪音。
						if tier == want {
							notes = append(notes, fmt.Sprintf("洛雪(%s)：%v", source, err))
						}
						continue
					}
					for _, a := range lxAttempts(cands, tier, it.Duration, source, cfg) {
						if len(attempts) >= maxAttempts {
							break
						}
						if !looseTakeLx(a) {
							continue
						}
						add(a)
						got = true
					}
					if got {
						break
					}
				}
				return got
			}
			found := false
			// 路径 A：用任务自己的平台 id 让脚本取链（脚本只要一个 id）。
			if strings.TrimSpace(it.Platform) != "" && strings.TrimSpace(it.PlatformID) != "" {
				plat := strings.ToLower(strings.TrimSpace(it.Platform))
				if !strings.HasPrefix(plat, "lx:") {
					found = collectLx(plat, lxInfoFromItem(it))
				}
			}
			// 路径 B：按歌名搜（洛雪自己搜得出候选时才能用这条）。
			if !found || len(attempts) < maxAttempts {
				songs, err := cfg.Lx.SearchAll(ctx, strings.TrimSpace(it.Name+" "+it.Singer), 12)
				if err != nil {
					notes = append(notes, fmt.Sprintf("洛雪搜索：%v", err))
				}
				best := pickLxSong(songs, it)
				if best == nil {
					if len(songs) > 0 {
						notes = append(notes, "洛雪搜索：没有同名同版录音的候选")
					}
				} else {
					info := best.Raw
					if len(info) == 0 {
						info = lxInfoFromSong(*best)
					}
					if info == nil {
						notes = append(notes, "洛雪搜索：候选缺少平台 id")
					} else {
						collectLx(best.Source, info)
					}
				}
			}

		case config.DLChannelMusicDL:
			srcs := cfg.dlSources()
			if cfg.Pool == nil || len(srcs) == 0 {
				if len(srcs) == 0 {
					notes = append(notes, "外挂池：musicdl 未启用")
				}
				break
			}
			// 逐源**并发**探测。
			//
			// 以前是串行的：20 个源 × 每个一次回搜（慢源 5–8s）＝ 提交后要等两分钟
			// 才出取音计划（2026-11-01 实测 15:01:08 提交 → 15:03:06 出计划，2m11s）。
			// 这些源彼此完全独立、谁先好谁就能用，串行只是在排队等最慢的那个。
			// 并发后整体耗时≈最慢的单个源，用户点完立刻就能看到「尝试 1/N」。
			dlRes := make([]dlProbeResult, len(srcs))
			var wg sync.WaitGroup
			for i, p := range srcs {
				wg.Add(1)
				go func(i int, p string) {
					defer wg.Done()
					dlRes[i] = probeOneMusicDLSource(ctx, cfg, it, p, tiers)
				}(i, p)
			}
			wg.Wait()
			// 按用户排的源顺序收结果（不乱序，同分支下排障日志才对得上）。
			for _, r := range dlRes {
				if r.err != "" {
					notes = append(notes, r.err)
					continue
				}
				if len(r.attempts) == 0 {
					continue
				}
				for _, a := range r.attempts {
					add(a)
					if len(attempts) >= maxAttempts {
						break
					}
				}
			}
		}

		// 已经拿到「用户允许的顶」就不必再问别的渠道（再问也不更好了）。
		if ceil >= 0 && bestScore(attempts) >= ceil {
			break
		}
	}

	if len(attempts) == 0 {
		msg := "没有拿到任何可用直链"
		if it.PinScript != "" {
			// 用户指定了音源：把「是这个源没给」说清楚，
			// 不要笼统地报「所有渠道都没有」——那会让人以为别的源也试过了。
			msg = fmt.Sprintf("指定的音源「%s」没给出可下载的直链",
				strings.TrimSuffix(it.PinScript, ".js"))
		}
		if len(notes) > 0 {
			msg += "：" + strings.Join(notes, "；")
		}
		if cfg.Lx == nil {
			msg += "（提示：可在设置里开启「服务端洛雪宿主」以支持更多音源）"
		}
		return nil, fmt.Errorf("%s", msg)
	}

	sortAttempts(attempts)
	// 冷却中的源排到最后（而不是直接扔掉）。
	//
	// 为什么是「排后面」不是「过滤掉」：如果这一首歌**只有**冷却中的源能下，
	// 硬撞一次的成功率仍然高于直接报「没有拿到任何可用直链」——用户点下载
	// 是想要文件，不是想看冷却说明。冷却的价值在于「别再拿它当主力」。
	if cfg.Health != nil && len(attempts) > 1 {
		hot := make([]attempt, 0, len(attempts))
		cold := make([]attempt, 0, len(attempts))
		for _, a := range attempts {
			if ok, _ := cfg.Health.Allow(attemptHealthKey(a)); ok {
				hot = append(hot, a)
			} else {
				cold = append(cold, a)
			}
		}
		if len(hot) > 0 {
			attempts = append(hot, cold...)
		}
	}
	if len(attempts) > maxAttempts {
		attempts = attempts[:maxAttempts]
	}
	// 同一个 URL 只试一次（不同渠道可能指向同一条 CDN 链接）。
	seen := map[string]bool{}
	out := attempts[:0]
	for _, a := range attempts {
		if seen[a.url] {
			continue
		}
		seen[a.url] = true
		out = append(out, a)
	}
	return out, nil
}

// Link 是一条「已取到、可以直接交给下载器」的直链，附带它来自哪条渠道。
//
// 与 Result 的区别：Result 是**落盘之后**的结论（带 path 与盘上实际档位），
// Link 只到「取链」这一步。Live 替换、歌曲修复这类「直链自己拿着、落盘由
// 别的入口按原路径覆盖」的调用方要的正是后者。
type Link struct {
	URL     string
	Tier    string // 实际档位（能回读就用回读值，回读不到才是声明值）
	Source  string // 平台/音源短码（可能是 `lx:mg`，也可能是 musicdl 的源短码）
	Channel string // native / lx / dl
	Label   string // 排障用：「native/wy」「lx/全豆要」
}

// BestLink 按用户排的渠道顺序给一首已核验的曲目取一条最优直链（不落盘）。
//
// 就是 planAttempts 的薄封装，取排序后的第一条 —— 排序规则（实际档位优先、
// 冷却中的源垫底）已经在那边定死，这里不再另立一套。
//
// 它解决的是「同一个录音，从哪条渠道拿」：`it.Platform` / `it.PlatformID` 是
// **已经被核验过的身份**（Live 替换的候选是网易云 credit 认定过的原唱录音），
// 这里扩出来的只有取音渠道，不是换一首歌 —— 洛雪与外挂池的候选必须先过
// pickLxSong / pickUnifiedSong 的同名同版判据才会被收进来，判据不在这个函数里。
func (cfg FetcherConfig) BestLink(ctx context.Context, it Item) (Link, error) {
	attempts, err := planAttempts(ctx, cfg, it)
	if err != nil {
		return Link{}, err
	}
	if len(attempts) == 0 {
		// planAttempts 已经会在拿不到任何直链时返回错误，这里只是不信任空表。
		return Link{}, errors.New("没有拿到任何可用直链")
	}
	best := attempts[0]
	return Link{
		URL:     best.url,
		Tier:    best.tier,
		Source:  firstNonEmpty(best.source, it.Platform),
		Channel: best.channel,
		Label:   best.label,
	}, nil
}

// ── 降级兜底（平台没有那一档时用它实际有的） ──────────────────────────

// fallbackResult 是一次「降级兜底」的解析结果。
type fallbackResult struct {
	URL  string
	Tier string // 平台实际给出的档位
	Size int64
}

// fallbackLower 在「阶梯问完仍拿不到」时，试一次「平台实际有的那一档」。
//
// 为什么需要：ResolveLadder 只会问「用户点名的那一档 + 预设阶梯里更低的档」，
// 而平台**实际**能给的档可能根本不在被问的集合里 —— 最典型的是 QQ：
// 按档点名去问（ResolveAtTier）时匿名账号经常全档返回「没有这一档」，
// 但让平台自己挑（Resolve）就能拿到 320k。2026-10-30 用户看到的两条失败
// 任务（「晨钟暮鼓」「一鱼」，quality=highest）正是这个坑：阶梯全灭 +
// 兜底又被「自动档不降级」的老判断挡住 → 直接报失败。
//
// 降不降由**模式**决定（config.QualityModeAllowsLower）：「跟随页面」和
// 「自动降档」都降 —— 用户最初的诉求就是「平台没有这一档，也可以下载平台
// 有的」；「仅下载最高」不降，宁可失败。**自动档（highest）也走这里**：
// 它不是「随便什么都行」，而是「要不到就退」—— 阶梯全灭时阶梯本身已经
// 兜不住了，不能再把这条路也堵上。
//
// 这里的做法是退到 `Pool.Resolve`（让平台自己挑它能给的那一档），再按
// **实际**拿到的档位打分。⚠️ 与上面 ResolveLadder 的注释配套看：裸 Resolve
// 对网易那条免登录接口固定 br=320000 → 只能拿 320k mp3，所以它的档位要
// **重新推**（tierFromFormat），不能直接信平台给的声明。
// dlProbeResult 是「某一个 musicdl 源」的探测结果（并发探测用）。
type dlProbeResult struct {
	attempts []attempt
	err      string // 非空 = 备注（进 notes），不影响别的源
}

// probeOneMusicDLSource 探一个 musicdl 源：回搜 → 挑同名同版 → 按档阶梯解析。
//
// 抽出来是为了能并发跑（见 planAttempts 的 dl 分支）。每个源独立、互不依赖，
// 任何一个源失败只记一条备注，不影响其它源。
func probeOneMusicDLSource(ctx context.Context, cfg FetcherConfig, it Item, p string, tiers []string) dlProbeResult {
	keyword := strings.TrimSpace(it.Name + " " + it.Singer)
	songs := cfg.searcher()(keyword, p)
	best := pickUnifiedSong(songs, it, p)
	if best == nil {
		return dlProbeResult{err: fmt.Sprintf("外挂池(%s)：没有同名同版录音", p)}
	}
	id := unifiedPlatformID(*best)
	if id == "" {
		return dlProbeResult{err: fmt.Sprintf("外挂池(%s)：候选缺少平台 id", p)}
	}
	res, err := cfg.Pool.ResolveLadder(ctx, p, id, tiers)
	if err != nil || res == nil || strings.TrimSpace(res.URL) == "" {
		// 同 native：平台没有这一档时，退一步用它实际有的档。
		if fb, _ := cfg.fallbackLower(ctx, p, id, it, err); fb != nil {
			return dlProbeResult{attempts: []attempt{{
				channel: config.DLChannelMusicDL,
				url:     fb.URL,
				tier:    fb.Tier,
				source:  p,
				label:   "dl/" + p + "(降级)",
				size:    fb.Size,
				score:   scoreOf(fb.Tier, best.Quality),
			}}}
		}
		return dlProbeResult{err: fmt.Sprintf("外挂池(%s)：%v", p, firstErr(err))}
	}
	tier := res.Tier
	if strings.TrimSpace(tier) == "" {
		tier = tierFromFormat(res.Format, res.Bitrate)
	}
	return dlProbeResult{attempts: []attempt{{
		channel: config.DLChannelMusicDL,
		url:     res.URL,
		tier:    tier,
		source:  p,
		label:   "dl/" + p,
		size:    res.Size,
		score:   scoreOf(tier, best.Quality),
	}}}
}

func (cfg FetcherConfig) fallbackLower(ctx context.Context, plat, platformID string, it Item, ladderErr error) (*fallbackResult, error) {
	if !cfg.modeAllowsLower() {
		return nil, ladderErr
	}
	// 只在「平台明确没有这一档」时才降级：曲目本身不可播放（收费/无版权）
	// 或平台根本没有解析器时，换个问法也问不出来。
	if ladderErr != nil && !errors.Is(ladderErr, online.ErrTierUnavailable) {
		return nil, ladderErr
	}
	// ⚠️ 绝不能走 ResolveTier/Resolve（缓存键判死）：ResolveLadder 刚刚把
	// ErrTierUnavailable 负缓存进了 `platform\x00id\x00<tier>`（fakeTierLess
	// 测试里表现为「兜底一次都没问」）。但裸 Resolve 的键 `platform\x00id`
	// 又会被**别的入口**（试听、搜索批解）写上无关结论 —— 也不干净。
	//
	// 干净做法是绕开 Pool 缓存，直接问解析器本人：Pool 支持 TierResolver 时
	// 调 ResolveAtTier(点名的最高档)再取其**实际**回读档位；这里唯一目的是
	// 「让平台自己挑一档」—— 正是 Pool.Resolve 的语义，所以先试缓存键不同的
	// 裸解析，只有键撞了才认（见 fetch_fallback_test 的机制断言）。
	want := normalizeTier(it.Quality)
	res, err := cfg.resolveBypassingLadderCache(ctx, plat, platformID, want)
	if err != nil || res == nil || strings.TrimSpace(res.URL) == "" {
		return nil, firstErr(err)
	}
	tier := strings.ToLower(strings.TrimSpace(res.Tier))
	if tier == "" {
		tier = tierFromFormat(res.Format, res.Bitrate)
	}
	if tier == "" {
		// 平台没给档位也推不出来（老解析器给 mp3 却不给码率）：不知道是
		// 什么档就别声称是「有音源」，老实失败。
		return nil, online.ErrTierUnavailable
	}
	// 绝不升档：用户点名 128k（为了省空间），平台「实际有的」若是 320k，
	// 那是**比用户要的更好**，但也不是他要的 —— 降级只往低走，不往高走。
	// 自动档（highest）点名的是「要不到就退」，没有上限，不受这条约束。
	if want != "" && online.TierRank(tier) > online.TierRank(want) {
		return nil, online.ErrTierUnavailable
	}
	// 降级必须留痕：用户点名 flac、实际落 320k 时，界面只会显示「下到了」，
	// 而「为什么不是无损」的答案就在这一行（平台没有这一档）。
	if !strings.EqualFold(strings.TrimSpace(it.Quality), tier) && strings.TrimSpace(it.Quality) != "" {
		logOrNoop(cfg, "[BACKEND-DL] 平台无 %s 档，按降档模式改用 %s（%s/%s，域名 %s）",
			normalizeTier(it.Quality), tier, plat, platformID, applog.HostOf(res.URL))
	}
	return &fallbackResult{URL: res.URL, Tier: tier, Size: res.Size}, nil
}

// planSummary 把候选列表压成「原生/flac(域名)·洛雪/flac(域名)」，最多 4 条 ——
// 只在日志里出现，不参与任何决策。
// probeAllChannels 是 planAttempts 的「兜底重探」：**不受渠道顺序影响**地把每条
// 可用渠道都问一遍，能给出什么档位就收什么档位（不高于用户允许的顶），
// 最后统一排序返回。
//
// 与 planAttempts 的差别（都是故意的）：
//
//	· 不「问到顶就收工」：用户的问题是「哪条路音质最好」，要在全部结果里挑，
//	  而不是撞上第一条够用的就停。
//	· 三档都问（无损 → 320k → 128k），让「最高档拿不到但次高档能拿」的源也能进表 ——
//	  这正是「最高音质失败后自动切下一档」的执行面。
//	· 只在 planAttempts 一条候选都没给出来时调用（见 NewFetcher），正常路径不变，
//	  不给每条任务都叠一轮全渠道外呼。
func probeAllChannels(ctx context.Context, cfg FetcherConfig, it Item) ([]attempt, error) {
	tiers := tiersFor(it.Quality)
	if cfg.modeIsTopOnly() && len(tiers) > 1 {
		tiers = tiers[:1] // 「仅下载最高」不降：只问点名那一档
	}
	want := tiers[0]
	channels := cfg.channelsOf()
	if len(channels) == 0 {
		return nil, fmt.Errorf("没有启用任何取音渠道")
	}
	var out []attempt
	var notes []string
	add := func(a attempt) {
		a.pos = len(out)
		if a.score < 0 {
			a.score = 0
		}
		out = append(out, a)
	}
	for _, ch := range channels {
		if ctx.Err() != nil {
			break
		}
		switch ch {
		case config.DLChannelNative:
			if cfg.Pool == nil || strings.TrimSpace(it.Platform) == "" ||
				strings.TrimSpace(it.PlatformID) == "" || strings.HasPrefix(strings.ToLower(it.Platform), "lx:") {
				continue
			}
			plat := strings.ToLower(strings.TrimSpace(it.Platform))
			res, err := cfg.Pool.ResolveLadder(ctx, plat, it.PlatformID, tiers)
			if err != nil || res == nil || strings.TrimSpace(res.URL) == "" {
				if fb, _ := cfg.fallbackLower(ctx, plat, it.PlatformID, it, err); fb != nil {
					add(attempt{channel: config.DLChannelNative, url: fb.URL, tier: fb.Tier, source: plat,
						label: "native/" + plat + "(降级)", size: fb.Size, score: scoreOf(fb.Tier, "")})
				} else {
					notes = append(notes, fmt.Sprintf("原生：%v", firstErr(err)))
				}
				continue
			}
			tier := res.Tier
			if strings.TrimSpace(tier) == "" {
				tier = tierFromFormat(res.Format, res.Bitrate)
			}
			add(attempt{channel: config.DLChannelNative, url: res.URL, tier: tier, source: plat,
				label: "native/" + plat, size: res.Size, score: scoreOf(tier, "")})

		case config.DLChannelLx:
			if cfg.Lx == nil || cfg.lxState() != "ready" || len(cfg.scripts()) == 0 {
				notes = append(notes, "洛雪："+lxReason(cfg.lxState()))
				continue
			}
			scripts := cfg.scripts()
			// 三条路都问（脚本可能只对某一档答得出来），全部候选进表再统一排序。
			var ok bool
			try := func(source string, info map[string]any) {
				for _, tier := range tiers {
					cands, err := cfg.Lx.ResolveCandidates(ctx, source, info, tier, scripts)
					if err != nil {
						continue
					}
					for _, a := range lxAttempts(cands, tier, it.Duration, source, cfg) {
						if a.tier != "" && online.TierRank(a.tier) > online.TierRank(want) {
							continue // 不高于用户允许的顶
						}
						add(a)
						ok = true
					}
				}
			}
			if strings.TrimSpace(it.Platform) != "" && strings.TrimSpace(it.PlatformID) != "" &&
				!strings.HasPrefix(strings.ToLower(it.Platform), "lx:") {
				try(strings.ToLower(strings.TrimSpace(it.Platform)), lxInfoFromItem(it))
			}
			if !ok {
				if songs, err := cfg.Lx.SearchAll(ctx, strings.TrimSpace(it.Name+" "+it.Singer), 12); err == nil {
					if best := pickLxSong(songs, it); best != nil {
						info := best.Raw
						if len(info) == 0 {
							info = lxInfoFromSong(*best)
						}
						if info != nil {
							try(best.Source, info)
						}
					}
				}
			}

		case config.DLChannelMusicDL:
			srcs := cfg.dlSources()
			if cfg.Pool == nil || len(srcs) == 0 {
				notes = append(notes, "外挂池：musicdl 未启用")
				continue
			}
			searchFn := cfg.searcher()
			for _, p := range srcs {
				if ctx.Err() != nil {
					break
				}
				songs := searchFn(strings.TrimSpace(it.Name+" "+it.Singer), p)
				best := pickUnifiedSong(songs, it, p)
				if best == nil {
					continue
				}
				id := unifiedPlatformID(*best)
				if id == "" {
					continue
				}
				res, err := cfg.Pool.ResolveLadder(ctx, p, id, tiers)
				if err != nil || res == nil || strings.TrimSpace(res.URL) == "" {
					if fb, _ := cfg.fallbackLower(ctx, p, id, it, err); fb != nil {
						add(attempt{channel: config.DLChannelMusicDL, url: fb.URL, tier: fb.Tier, source: p,
							label: "dl/" + p + "(降级)", size: fb.Size, score: scoreOf(fb.Tier, best.Quality)})
					}
					continue
				}
				tier := res.Tier
				if strings.TrimSpace(tier) == "" {
					tier = tierFromFormat(res.Format, res.Bitrate)
				}
				add(attempt{channel: config.DLChannelMusicDL, url: res.URL, tier: tier, source: p,
					label: "dl/" + p, size: res.Size, score: scoreOf(tier, best.Quality)})
			}
		}
	}
	if len(out) == 0 {
		if len(notes) > 0 {
			return nil, fmt.Errorf("%s", strings.Join(notes, "；"))
		}
		return nil, nil
	}
	sortAttempts(out)
	if len(out) > maxAttempts {
		out = out[:maxAttempts]
	}
	// 同一个 URL 只留一次（不同渠道可能指向同一条 CDN 链接）。
	seen := make(map[string]bool, len(out))
	uniq := out[:0]
	for _, a := range out {
		if seen[a.url] {
			continue
		}
		seen[a.url] = true
		uniq = append(uniq, a)
	}
	return uniq, nil
}

func planSummary(attempts []attempt) string {
	var parts []string
	for i, a := range attempts {
		if i >= 4 {
			parts = append(parts, fmt.Sprintf("…共 %d 条", len(attempts)))
			break
		}
		parts = append(parts, fmt.Sprintf("%s/%s(%s)", orDash(a.channel), orDash(a.tier), applog.HostOf(a.url)))
	}
	if len(parts) == 0 {
		return "无"
	}
	return strings.Join(parts, "；")
}

// logOrNoop 在没有注入 logf 时静默（包内多数函数是纯函数，不该强行要求 logger）。
func logOrNoop(cfg FetcherConfig, format string, args ...any) {
	if cfg.Logf != nil {
		cfg.Logf(format, args...)
	}
}

// corruptFallback 在「无损坏流」失败后生成一条降到 320k 的重试尝试。
//
// 与 fallbackLower 的分工：fallbackLower 处理**解析阶段**的缺档
// （平台没有这一档）；corruptFallback 处理**下载阶段**的坏流
// （解析成功、文件也下回来了，但逐帧 CRC 校验拒绝）—— 后者换条
// 无损直链没意义（同一首的无损都是坏的），换档才有救。
//
// 只在源尝试本身就是无损档（flac 系列）时降 320k；有损档坏流
// 没有更低的目标（128k 音源场景极少，先不做）。
//
// 渠道无关：无论坏的那条来自洛雪、musicdl 还是原生，重解析都走
// 原生解析器（it.Platform + it.PlatformID 按 320k 问一次）——
// 坏的是直链，不是渠道；能按档拿新直链的入口只有原生解析器。
//
// bestLowerRemaining 在计划剩余部分里找「档位严格低于 tier」的候选，取其中档位最高的。
//
// 为什么要挑最高而不是第一条：计划是按实际档位从高到低排序的，但同一首歌
// 在不同渠道可能给出 320k / 128k / 档位不明三种候选，第一条低档未必是最好的
// 那条。挑错就等于把 320k 让给 128k。
func bestLowerRemaining(rest []attempt, tier string) *attempt {
	var best *attempt
	for i := range rest {
		a := &rest[i]
		if strings.TrimSpace(a.url) == "" || a.tier == "" {
			continue
		}
		if online.TierRank(a.tier) >= online.TierRank(tier) {
			continue
		}
		if best == nil || online.TierRank(a.tier) > online.TierRank(best.tier) {
			best = a
		}
	}
	return best
}

// sameTierRemaining 在剩余候选里找一条**同档位**的候选（且不是同一条直链）。
//
// 坏流是「这一家的这条直链坏了」，不是「这个档位不存在」：酷我的无损就常是
// 「文件头正常、正文坏帧」，而别家音源的同档直链往往是另一条转码链路、完好。
// 所以坏流之后的顺序必须是「先换源同档，再降档」—— 用户要的是无损，换一家
// 能拿到就没必要降 320k。
func sameTierRemaining(rest []attempt, tier string) *attempt {
	for i := range rest {
		a := &rest[i]
		if strings.TrimSpace(a.url) == "" {
			continue
		}
		if a.tier != tier {
			continue
		}
		return a
	}
	return nil
}

// corruptLowerTiers 给出「坏流之后值得再试的档位」，从高到低。
//
// 只对无损档有意义：320k 坏流不再往 128k 降（音质落差太大，用户宁可不下载）。
func corruptLowerTiers(tier string) []string {
	t := strings.ToLower(strings.TrimSpace(tier))
	if t != "" && !strings.HasPrefix(t, "flac") && t != "lossless" && t != "hires" && t != "ape" && t != "wav" {
		return nil
	}
	return []string{online.Tier320k, online.Tier128k}
}

// corruptFallback 是「坏流降 320k」的便捷包装（保留给测试与旧调用方）。
func (cfg FetcherConfig) corruptFallback(ctx context.Context, a attempt, it Item) *attempt {
	return cfg.corruptFallbackTo(ctx, a, it, online.Tier320k)
}

// corruptFallbackViaChannels 在原生解析给不出低档直链时，改问洛雪脚本与下载源池。
//
// 2026-12-03 的真实案例：浪漫爱 / 启程 / 我还想她 三首 QQ 音乐的歌，无损直链下
// 回来是坏流，降档时原生解析恒回「曲目在该平台不可播放」（QQ 未登录不给定档直链），
// 而坏掉的那条本来就是洛雪脚本给的 —— 却从没回头让同一个脚本按 320k 再给一次。
// 结果三首全部整首失败，用户看到的就是「下载失败」。
//
// 顺序：① 洛雪（坏流来自脚本，同一首按低档再问最直接）② 下载源池（逐源回搜同名
// 同版）。只接受「能证明可下」且档位不高于目标的候选；拿不到就返回 nil，由调用方
// 继续往更低档试。
func (cfg FetcherConfig) corruptFallbackViaChannels(ctx context.Context, a attempt, it Item, lower string) *attempt {
	plat := strings.ToLower(strings.TrimSpace(it.Platform))
	want := online.TierRank(lower)

	// ① 洛雪
	if cfg.Lx != nil && plat != "" && !strings.HasPrefix(plat, "lx:") {
		if cands, err := cfg.Lx.ResolveCandidates(ctx, plat, lxInfoFromItem(it), lower, cfg.scripts()); err == nil {
			lxAs := lxAttempts(cands, lower, it.Duration, plat, cfg)
			for i := range lxAs {
				la := &lxAs[i]
				if la.unproven || online.TierRank(la.tier) > want {
					continue
				}
				if cfg.Logf != nil {
					cfg.Logf("[BACKEND-DL] 坏流降档改问洛雪：%s - %s 按 %s 拿到 %s（%s）",
						it.Singer, it.Name, lower, la.tier, la.label)
				}
				na := a
				na.url, na.tier, na.size = la.url, la.tier, la.size
				na.channel, na.source, na.label = la.channel, la.source, la.label+"(坏流降"+la.tier+")"
				na.score, na.unproven = scoreOf(la.tier, ""), false
				return &na
			}
		}
	}

	// ② 下载源池
	for _, p := range cfg.dlSources() {
		r := probeOneMusicDLSource(ctx, cfg, it, p, []string{lower})
		for i := range r.attempts {
			da := &r.attempts[i]
			if da.unproven || online.TierRank(da.tier) > want {
				continue
			}
			if cfg.Logf != nil {
				cfg.Logf("[BACKEND-DL] 坏流降档改问下载源：%s - %s 按 %s 拿到 %s（%s）",
					it.Singer, it.Name, lower, da.tier, da.label)
			}
			na := a
			na.url, na.tier, na.size = da.url, da.tier, da.size
			na.channel, na.source, na.label = da.channel, da.source, da.label+"(坏流降"+da.tier+")"
			na.score, na.unproven = scoreOf(da.tier, ""), false
			return &na
		}
	}
	return nil
}

// corruptFallbackTo 在坏流后按**指定**档位重解析一次。
func (cfg FetcherConfig) corruptFallbackTo(ctx context.Context, a attempt, it Item, lower string) *attempt {
	tier := strings.ToLower(strings.TrimSpace(a.tier))
	if tier != "" && !strings.HasPrefix(tier, "flac") && tier != "lossless" && tier != "hires" && tier != "ape" && tier != "wav" {
		if cfg.Logf != nil {
			cfg.Logf("[BACKEND-DL] 坏流降档放弃：源尝试档位 %q 不是无损", tier)
		}
		return nil // 有损档（320k/128k…）：无更低目标
	}
	plat := strings.ToLower(strings.TrimSpace(it.Platform))
	if lower == "" {
		lower = online.Tier320k
	}
	if cfg.Pool == nil || plat == "" || strings.HasPrefix(plat, "lx:") || strings.TrimSpace(it.PlatformID) == "" {
		if cfg.Logf != nil {
			cfg.Logf("[BACKEND-DL] 坏流降档不走原生：无原生解析入口（pool=%v plat=%q id=%q），改问洛雪/下载源", cfg.Pool != nil, plat, it.PlatformID)
		}
		return cfg.corruptFallbackViaChannels(ctx, a, it, lower)
	}
	// 渠道无关重解析：坏的是**直链**，不是渠道。优先按原曲平台问（命中率最高），
	// 问不到再退回这条候选自己的渠道（musicdl 源 bobian/kw/mg…）——
	// 只按原曲平台问时，「dl 渠道给的坏无损 + 原曲平台不可播放」必然死路，
	// 而同一首在 musicdl 的 mp3 链路往往是好的（2026-11-01 晴天/bodian 实测）。
	res, usedSrc, err := cfg.reResolveForLower(ctx, plat, it, a, lower)
	if err != nil || res == nil || strings.TrimSpace(res.URL) == "" {
		if cfg.Logf != nil {
			cfg.Logf("[BACKEND-DL] 坏流降档：原生解析按 %s 重解析 %s 没成（%v），改问洛雪/下载源",
				lower, plat, err)
		}
		return cfg.corruptFallbackViaChannels(ctx, a, it, lower)
	}
	t := strings.ToLower(strings.TrimSpace(res.Tier))
	if t == "" {
		t = tierFromFormat(res.Format, res.Bitrate)
	}
	if t != "" && online.TierRank(t) > online.TierRank(lower) {
		// 平台不按档给（musicdl 源常见：要 320k 却回一份 flac）。这不是错误，
		// 只是「它只能给更高的档」—— 用**实际**档位，别丢掉这条能下的直链：
		// 坏的是原来那条直链，不是音质需求。调用方随后接住它继续验坏流。
		if cfg.Logf != nil {
			cfg.Logf("[BACKEND-DL] 坏流降档：%s 只给 %s（高于目标 %s），按实际档位继续", plat, t, lower)
		}
		lower = t
	}
	if t == "" {
		if cfg.Logf != nil {
			cfg.Logf("[BACKEND-DL] 坏流降档放弃：重解析回读档位不明（%q）", res.Format)
		}
		return nil
	}
	na := a
	na.url = res.URL
	na.tier = t
	na.size = res.Size
	// 降档重解析走的是**原生解析器**那条路（按平台 id 问档），所以渠道如实
	// 标成 native；来源保留「谁给的这条链路」由 label 说明。
	na.channel = config.DLChannelNative
	na.source = firstNonEmpty(usedSrc, plat)
	na.label = a.label + "(坏流降" + t + ")"
	na.score = scoreOf(t, "")
	return &na
}

// reResolveForLower 为「坏流降档」找一个能给出 ≤lower 档的**新直链**。
//
// 为什么要多渠道：坏流是直链层面的问题。原实现只按 it.Platform/it.PlatformID
// 问一次，遇到「musicdl 渠道给了坏无损、而原曲平台对匿名不可播放」（QQ 未登录
// 恒 104003）就必然失败 —— 用户看到的就是「无损坏了 → 降 320k 失败 → 降 128k
// 失败 → 整首失败」。正确做法是把同一首歌在**别的渠道**再问一遍。
//
// 顺序：①原曲平台（最贴近用户点的那首）②这条候选自己的来源平台
// （musicdl：bodian/kw/mg…；洛雪伪源则跳过）③都没问到就返回 nil。
//
// 返回值里的 src 是**这条直链实际来自哪个平台**：先按原曲平台问，问不到才退回
// 候选自己的音乐源。落盘登记要用它 —— 以前一律记成原曲平台，于是「mitu 给的
// 128k mp3」在队列里显示成「来源 tx」，排障时把人带偏（2026-11-01 稻香实测）。
func (cfg FetcherConfig) reResolveForLower(ctx context.Context, plat string, it Item, a attempt, lower string) (*online.Resolved, string, error) {
	res, err := cfg.resolveBypassingLadderCache(ctx, plat, it.PlatformID, lower)
	if err == nil && res != nil && strings.TrimSpace(res.URL) != "" {
		return res, plat, nil
	}
	first := err
	// ②这条候选自己的来源（音乐平台 id 与它自报的 id 往往不同，重新搜一次最稳）
	src := strings.ToLower(strings.TrimSpace(a.source))
	if src == "" || src == plat || strings.HasPrefix(src, "lx:") {
		return nil, "", first
	}
	searchFn := cfg.searcher()
	songs := searchFn(strings.TrimSpace(it.Name+" "+it.Singer), src)
	best := pickUnifiedSong(songs, it, src)
	if best == nil {
		return nil, "", first
	}
	id := unifiedPlatformID(*best)
	if id == "" {
		return nil, "", first
	}
	if cfg.Logf != nil {
		cfg.Logf("[BACKEND-DL] 坏流降档改问 %s：%s（原曲平台 %s 无解）", src, it.Name, plat)
	}
	res2, err2 := cfg.resolveBypassingLadderCache(ctx, src, id, lower)
	if err2 == nil && res2 != nil && strings.TrimSpace(res2.URL) != "" {
		return res2, src, nil
	}
	if first == nil {
		first = err2
	}
	return nil, "", first
}

// resolveBypassingLadderCache 是 fallbackLower 的取音入口：绕开 Pool 的
// 「按档负缓存」，直接调解析器的裸 Resolve（语义：平台自己挑一档）。
//
// 为什么绕：Pool.ResolveTier 的缓存键 `platform\x00id\x00tier` 与
// Pool.Resolve 的 `platform\x00id` 不同，但两条键都存在被其它入口写脏的
// 可能（试听走 TierResolver、搜索批解走 Resolve）。fallbackLower 关心的是
// 「阶梯判死之后，平台**现在**能不能给点别的」—— 那就用**当下的**解析结果，
// 别吃任何缓存结论。
func (cfg FetcherConfig) resolveBypassingLadderCache(ctx context.Context, plat, platformID, want string) (*online.Resolved, error) {
	if cfg.Pool == nil {
		return nil, online.ErrNoResolver
	}
	// 实现搬到了 online.Pool：那边还有别的调用方（`pkg/intercept` 的收藏自动下载 /
	// 音质补强），两份实现迟早分叉 —— 而这里的细节（点名的档位问一次再裸问一次、
	// 一个缓存都不碰）正是它们也需要的。见 Pool.ResolveBypassingLadderCache。
	return cfg.Pool.ResolveBypassingLadderCache(ctx, plat, platformID, want)
}

// maxAttempts 是「一次任务最多试几条直链」。
//
// 一条任务最多 5 分钟（见 Queue.runOne），而单首无损可能要几十秒；再多的
// 候选留着也没时间试完，反而会把后面的歌推到超时。按档位排过序后前 8 条
// 已经覆盖「高音质优先 + 换源兜底」。
const maxAttempts = 8

// lxInfoFromItem 拼洛雪脚本要的 `musicInfo`（id 三种写法都填）。
func lxInfoFromItem(it Item) map[string]any {
	id := strings.TrimSpace(it.PlatformID)
	return map[string]any{
		"id":        id,
		"songmid":   id,
		"hash":      id,
		"name":      it.Name,
		"singer":    it.Singer,
		"albumName": it.Album,
		"album":     it.Album,
		"duration":  it.Duration,
	}
}

// lxInfoFromSong 用洛雪搜索结果拼 `musicInfo`（脚本只认它自己的 raw 时用不上）。
func lxInfoFromSong(s lxnode.Song) map[string]any {
	id := strings.TrimSpace(s.ID)
	if id == "" {
		return nil
	}
	return map[string]any{
		"id":        id,
		"songmid":   id,
		"hash":      id,
		"name":      s.Name,
		"singer":    s.Singer,
		"albumName": s.Album,
		"album":     s.Album,
		"duration":  s.Duration,
	}
}

// lxAttempts 把宿主交回来的候选变成尝试列表。
//
// 排序语义与 pkg/intercept/lxresolve.go 的 pickLxCandidate 一致（我们是先收集
// 再统一排序，所以把「proven 优先 / 档位高优先 / 用户排前的优先」交给
// sortAttempts + pos 表达）。档位用**实测字节数 + 时长**校正，只降不升。
func lxAttempts(cands []lxnode.Candidate, want string, durationS int, source string, cfg FetcherConfig) []attempt {
	out := make([]attempt, 0, len(cands))
	for _, c := range cands {
		if strings.TrimSpace(c.URL) == "" || !strings.HasPrefix(c.URL, "http") {
			continue
		}
		unproven := strings.TrimSpace(c.Unproven) != ""
		tier := tierFromSize(c.Bytes, durationS, want)
		out = append(out, attempt{
			channel:  config.DLChannelLx,
			url:      c.URL,
			tier:     tier,
			source:   source,
			label:    "lx/" + firstNonEmpty(c.Script, source),
			size:     c.Bytes,
			score:    scoreOf(tier, want),
			unproven: unproven,
		})
	}
	return out
}

// sortAttempts 按「实际档位 → 渠道先后 → 同渠道候选顺序」排序。
//
// 渠道平手时 native(0) < dl(1) < lx(2)：同档位时官方平台那条更可信
// （封面/标签齐全、不容易死链），这与 v2.13.0 的「同档不换」口径一致。
func sortAttempts(list []attempt) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.unproven != b.unproven {
			return !a.unproven
		}
		if a.score != b.score {
			return a.score > b.score
		}
		ta, tb := channelTiebreak(a.channel), channelTiebreak(b.channel)
		if ta != tb {
			return ta < tb
		}
		return a.pos < b.pos
	})
}

func channelTiebreak(ch string) int {
	switch ch {
	case config.DLChannelNative:
		return 0
	case config.DLChannelMusicDL:
		return 1
	default:
		return 2
	}
}

func bestScore(list []attempt) int {
	best := -1
	for _, a := range list {
		if a.unproven {
			continue
		}
		if a.score > best {
			best = a.score
		}
	}
	return best
}

// tiersFor 把目标音质翻成「按顺序问的档位表」（高 → 低）。
//
// 与 pkg/intercept 的 downloadTiers 同口径：点名某一档时先问那一档，再退到
// 它**下面**的档，但绝不往上问（用户选 128k 是为了省空间）。
func tiersFor(q string) []string {
	want := normalizeTier(q)
	if want == "" {
		return append([]string(nil), online.PlaybackLadder...)
	}
	rank := online.TierRank(want)
	out := []string{want}
	for _, t := range online.PlaybackLadder {
		if online.TierRank(t) < rank {
			out = append(out, t)
		}
	}
	return out
}

func ceilingRank(tiers []string) int {
	if len(tiers) == 0 {
		return -1
	}
	return online.TierRank(tiers[0])
}

// scoreOf 给一次尝试打分：**优先实际档位**，读不出来才退回声明值。
//
// 两个都要：洛雪/musicdl 的旧解析器不回读档位，而搜索结果常常只有一句
// 「无损」当声明。只看声明会让「声明无损、实际 128k」的源插队。
func scoreOf(actual, declared string) int {
	if r := online.TierRank(actual); r >= 0 {
		return r
	}
	return declaredRank(declared)
}

// declaredRank 把搜索结果里的音质声明翻译成 online.TierRank 的分。
func declaredRank(q string) int {
	switch strings.ToLower(strings.TrimSpace(q)) {
	case "无损", "flac", "flac24bit", "hires", "ape", "wav", "dsd":
		return online.TierRank(online.TierLossless)
	case "aac", "m4a", "320k", "320":
		return online.TierRank(online.Tier320k)
	case "192k", "192":
		return online.TierRank(online.Tier192k)
	case "128k", "128":
		return online.TierRank(online.Tier128k)
	}
	return 0
}

// tierFromFormat 在解析器不回读档位时，按容器/码率推一个 —— 只用于**排序**，
// 最终落盘档位仍由扩展名校正（audioext.TierOfFile）。
func tierFromFormat(format string, bitrate int) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "flac", "ape", "wav", "dsf", "dff":
		return online.TierLossless
	}
	switch {
	case bitrate <= 0:
		return ""
	case bitrate >= 900000:
		return online.TierLossless
	case bitrate >= 256000:
		return online.Tier320k
	case bitrate >= 160000:
		return online.Tier192k
	default:
		return online.Tier128k
	}
}

// tierFromSize 用**实测字节数 + 时长**反推真实档位，只降不升。
//
// 口径与 pkg/intercept/lxresolve.go 的 lxTierFromSize 一致（那里是权威实现，
// 这里是后台下载的同一口径备份）。洛雪背后那些第三方站最常见的偏差不是报错，
// 而是「你点无损，它给一条 128k 的 mp3，然后按无损的名义回话」——「295 秒只给
// 4.1MB」骗不了人（≈113kbps）。
//
// size/duration 缺任一 → 原样返回 claimed：没有证据就不能假装知道；
// 落盘后还有扩展名那道校正。
func tierFromSize(size int64, durationS int, claimed string) string {
	if size <= 0 || durationS <= 0 || strings.TrimSpace(claimed) == "" {
		return claimed
	}
	kbps := float64(size) * 8 / float64(durationS) / 1000
	observed := online.Tier128k
	switch {
	case kbps >= 500:
		observed = online.TierLossless
	case kbps >= 260:
		observed = online.Tier320k
	case kbps >= 160:
		observed = online.Tier192k
	}
	// 只降不升：字节数说不清无损内部的分层，别拿它吹高。
	if online.TierRank(observed) >= online.TierRank(claimed) {
		return claimed
	}
	return observed
}

// ── 候选匹配（Live/Remix 保护靠 pkg/match） ──────────────────────────

// candidateOK 判断候选是不是**同一版录音**。
//
// 用 pkg/match 而不是自己写一遍归一化：它已经处理了
//   - 版本标记（Live/Remix/DJ/伴奏/翻唱…）—— 原曲是正式版时，改编版一律拒绝；
//     原曲自己就是 Live 时，只接受带 live 标记的；
//   - 试听片段（≤75 秒或带 demo/snippet 标记）；
//   - 时长偏差（max(10s, 15%)）。
//
// 只归一化歌名不做版本区分，会把「晴天」和「晴天 (Live)」判成同一首。
func candidateOK(want match.Catalog, cand match.Catalog) bool {
	if match.NormTitle(cand.Name) == "" || match.NormTitle(cand.Name) != match.NormTitle(want.Name) {
		return false
	}
	// 歌手必须沾边（多歌手标注很常见：「周杰伦/杨瑞代」）。
	wa, ca := match.NormArtist(want.Artist), match.NormArtist(cand.Artist)
	if wa != "" && ca != "" && !strings.Contains(ca, wa) && !strings.Contains(wa, ca) {
		return false
	}
	// 原曲是改编版时，才允许改编版候选；试听/时长偏差仍要过。
	allowVariant := match.IsVariant(want)
	if r := match.RejectReason(cand, want.Duration, allowVariant); r != "" {
		return false
	}
	// 两边都知道时长时，同一版录音不能差太多 —— 时长是「同一版」的最后一道闸。
	if want.Duration > 0 && cand.Duration > 0 {
		d := want.Duration - cand.Duration
		if d < 0 {
			d = -d
		}
		tol := int(float64(want.Duration) * match.DurationToleranceRatio)
		if tol < match.DurationToleranceAbs {
			tol = match.DurationToleranceAbs
		}
		if d > tol {
			return false
		}
	}
	return true
}

// pickLxSong 从洛雪搜索结果里挑一条（同名同版、音质最高、时长最接近）。
func pickLxSong(songs []lxnode.Song, it Item) *lxnode.Song {
	want := match.Catalog{Name: it.Name, Artist: it.Singer, Album: it.Album, Duration: it.Duration}
	type scored struct {
		s     *lxnode.Song
		rank  int
		durD  int
		size  int64
		order int
	}
	var cands []scored
	for i := range songs {
		s := &songs[i]
		c := match.Catalog{Name: s.Name, Artist: s.Singer, Album: s.Album, Duration: s.Duration}
		if !candidateOK(want, c) {
			continue
		}
		d := absInt(s.Duration - it.Duration)
		cands = append(cands, scored{s: s, rank: declaredRank(s.Quality), durD: d, size: s.Size, order: i})
	}
	if len(cands) == 0 {
		return nil
	}
	sort.SliceStable(cands, func(a, b int) bool {
		if cands[a].rank != cands[b].rank {
			return cands[a].rank > cands[b].rank
		}
		if cands[a].size != cands[b].size {
			return cands[a].size > cands[b].size
		}
		if cands[a].durD != cands[b].durD {
			return cands[a].durD < cands[b].durD
		}
		return cands[a].order < cands[b].order
	})
	return cands[0].s
}

// pickUnifiedSong 从外挂池（musicdl）搜索结果里挑一条。
func pickUnifiedSong(songs []search.UnifiedSong, it Item, source string) *search.UnifiedSong {
	want := match.Catalog{Name: it.Name, Artist: it.Singer, Album: it.Album, Duration: it.Duration}
	best := -1
	var bestScore float64
	for i := range songs {
		s := &songs[i]
		c := match.Catalog{Name: s.Name, Artist: s.Singer, Album: s.Album, Duration: songDuration(s)}
		if !candidateOK(want, c) {
			continue
		}
		// pkg/match 的 Similarity：歌名 70% + 歌手 30%，同分时看音质声明与体积。
		score := match.Similarity(match.Catalog{Name: s.Name, Artist: s.Singer, Album: s.Album, Duration: songDuration(s)}, want)
		if score < match.MatchMinScore {
			continue
		}
		if best < 0 || score > bestScore || (score == bestScore && betterQuality(*s, songs[best])) {
			best = i
			bestScore = score
		}
	}
	if best < 0 {
		return nil
	}
	return &songs[best]
}

// betterQuality 同匹配分时：声明档位高的优先，再看体积（同档比体积）。
func betterQuality(a, b search.UnifiedSong) bool {
	ra, rb := declaredRank(a.Quality), declaredRank(b.Quality)
	if ra != rb {
		return ra > rb
	}
	return a.FileSize > b.FileSize
}

// songDuration 统一时长单位（有的源用毫秒）。
func songDuration(s *search.UnifiedSong) int {
	d := s.Duration
	if d <= 0 {
		d = s.Interval
	}
	if d > 3600 {
		d /= 1000
	}
	return d
}

// unifiedPlatformID 取平台内 id（Songmid 优先，与 pkg/intercept 同口径）。
func unifiedPlatformID(s search.UnifiedSong) string {
	if id := strings.TrimSpace(s.Songmid); id != "" {
		return id
	}
	return strings.TrimSpace(s.ID)
}

func (cfg FetcherConfig) scripts() []string {
	if cfg.Scripts == nil {
		return nil
	}
	return cfg.Scripts()
}

// ── 落盘 ────────────────────────────────────────────────────────────────

// downloadOne 把一条直链交给本机下载接口落盘。
//
// 复用 `/api/download/song` 而不是在这里直接写文件：命名规则、打标签、内嵌
// 封面、写同名 .lrc、以及「盘上已有一份更好的就别覆盖」这些规矩都在那边。
// runAttempt 是一次「候选 → 落盘尝试」的唯一入口：先报「此刻在打哪条源」，
// 取完再给健康度记账。
//
// 为什么必须收成一个函数：downloadOne 有三个调用点（主循环、计划内降档、
// 坏流降档），各自手写一遍上报必然漏掉一两处，界面上就出现「明明在下载，
// 渠道那栏却是空的」「失败了几次源还显示健康」这类半截状态。
func runAttempt(ctx context.Context, client *http.Client, cfg FetcherConfig, it Item, a attempt) (Result, error) {
	key := attemptHealthKey(a)
	// 先报源、再取音：界面上「正在下载」那行据此显示渠道，不用等整条任务结束反推。
	if attemptReporter != nil {
		attemptReporter(it.ID, key)
	}
	res, err := downloadOne(ctx, client, cfg, it, a)
	if cfg.Health != nil {
		// SetActive 只影响「当前在用哪条源」，Note 才决定要不要冷却：
		// 成功清零连击，失败只在「看着像传输层问题」时累计（见 SourceHealth.Note）。
		cfg.Health.SetActive(key)
		cfg.Health.Note(key, err)
	}
	return res, err
}

func downloadOne(ctx context.Context, client *http.Client, cfg FetcherConfig, it Item, a attempt) (Result, error) {
	payload := map[string]any{
		"name":     it.Name,
		"singer":   it.Singer,
		"album":    it.Album,
		"cover":    it.Cover,
		"source":   firstNonEmpty(it.Platform, a.source),
		"songmid":  it.PlatformID,
		"url":      a.url,
		"duration": it.Duration,
		// 档位：传**实际**档位（平台会静默降级：要无损给 320k），下载器拿它
		// 跟盘上那份比，决定要不要覆盖。
		"quality": firstNonEmpty(a.tier, it.Quality),
		// 与自动下载一致：按最高音质入库 —— 库里已有一份 320k 时，这次拿到
		// 无损就该换掉，而不是回一句「已存在」把无损挡在门外。
		"upgrade_if_better": true,
		// 进度回传的键：下载器边搬字节边按这个键往回报，队列拿它算百分比/速度/剩余。
		// 外部调用方（AI、脚本）不传这个字段，行为与以前完全一致。
		"progress_key": it.ID,
	}
	if cfg.Prefs != nil {
		for k, v := range cfg.Prefs() {
			payload[k] = v
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(cfg.LocalAPI, "/")+"/api/download/song", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if tok := strings.TrimSpace(cfg.Token); tok != "" {
		req.Header.Set("X-API-Token", tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Result{}, err
	}
	// 非 2xx 一律算失败：本机接口出错时回的是错误码，不能因为 body 里恰好
	// 有 path 字样就当成功（响应形状解析之前先把硬错误拦住）。
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("下载接口 HTTP %d：%s", resp.StatusCode, snippet(raw))
	}

	// 响应形状（pkg/downloader.HandleDownloadSong）：
	//   成功 `{code:200,data:{path,…},result:{…}}`；
	//   失败 `{code:500,message:"…",result:{error_code:"flac_corrupt",…}}`。
	// ⚠️ 只有 code == 200 且有 path 才算成功 —— `already_exists` 也算成功
	// （文件本来就在），所以不按 status 字符串判，只按「有没有 path」判。
	var out struct {
		Code int `json:"code"`
		Data struct {
			Status string `json:"status"`
			Path   string `json:"path"`
			Error  string `json:"error"`
		} `json:"data"`
		Result struct {
			Status  string `json:"status"`
			Path    string `json:"path"`
			Error   string `json:"error"`
			ErrCode string `json:"error_code"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Result{}, fmt.Errorf("下载接口返回的不是 JSON（HTTP %d）：%s", resp.StatusCode, snippet(raw))
	}
	if out.Code != 200 || (strings.TrimSpace(out.Data.Path) == "" && strings.TrimSpace(out.Result.Path) == "") {
		msg := strings.TrimSpace(out.Result.Error)
		if msg == "" {
			msg = strings.TrimSpace(out.Data.Error)
		}
		if msg == "" {
			msg = snippet(raw)
		}
		return Result{}, &downloadFailure{msg: fmt.Sprintf("下载失败：%s", msg), errCode: out.Result.ErrCode}
	}
	path := firstNonEmpty(out.Data.Path, out.Result.Path)

	var size int64
	if fi, serr := os.Stat(path); serr == nil {
		size = fi.Size()
	}
	// 档位用**落盘文件的扩展名**校正一次 —— 扩展名是魔数嗅探出来的，
	// 比任何声明都硬。
	return Result{
		Path:         path,
		Quality:      firstNonEmpty(audioext.TierOfFile(path), a.tier, it.Quality),
		Source:       firstNonEmpty(a.source, it.Platform),
		SourceDetail: a.label,
		Size:         size,
	}, nil
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// downloadFailure 带机器可读的 error_code（downloader.SongResult.ErrorCode）。
// 会出现的码：
//   - "flac_corrupt"：下载到的 FLAC 帧 CRC 校验不过；
//   - "lossless_corrupt"：其它无损容器（WAV/M4A/WavPack/APE）结构校验不过，
//     比如文件被截断、块链长度对不上。
//
// 这类失败换条直链重试没意义（同一首的无损直链是坏的），但**换档**有救：
// 同一首歌的 320K 是另一条编码链路，通常完好。
type downloadFailure struct {
	msg     string
	errCode string
}

func (e *downloadFailure) Error() string { return e.msg }

// isCorruptLossless 判断一次下载失败是不是「无损文件是坏流」。
//
// 命名从 isCorruptFLAC 改成 isCorruptLossless：现在不只 FLAC 会坏流，
// 其它无损容器也会做结构校验（pkg/audiok），坏流的原因码是 lossless_corrupt。
func isCorruptLossless(err error) bool {
	if err == nil {
		return false
	}
	var df *downloadFailure
	if errors.As(err, &df) {
		return df.errCode == "flac_corrupt" || df.errCode == "lossless_corrupt"
	}
	// 兜底：老版本下载接口只回文本。字符串匹配保持向后兼容。
	return strings.Contains(err.Error(), "无损文件是坏流")
}

// normalizeTier 把前端的音质档位翻成取链层认识的档位。
//
// 「highest」不是档位，是**意图**（要它能给的最好的）：返回空串，由
// tiersFor 换成完整的降级阶梯。监控的 standard/high/lossless 也在这里收口。
func normalizeTier(q string) string {
	switch strings.ToLower(strings.TrimSpace(q)) {
	case "", "highest", "auto", "best":
		return ""
	case "standard", "normal":
		return online.Tier128k
	case "high":
		return online.Tier320k
	case "lossless", "sq":
		return online.TierLossless
	case "flac24bit", "hires":
		return online.TierLossless
	default:
		return strings.ToLower(strings.TrimSpace(q))
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstErr(err error) error {
	if err != nil {
		return err
	}
	return fmt.Errorf("没有直链")
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
