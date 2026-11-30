package intercept

import (
	"context"
	"strings"
	"time"

	"fn-lx-player/pkg/online"
)

// 「试听音质」：偏好、阶梯、以及「这首歌这次实际用了哪条源、哪一档」。
//
// # 用户口径（2026-10-07 指令）
//
// 「飞牛音乐页面在线播放的时候，播放音质用的哪个源，可以有切换的按钮吗？」
// 「增加音质阶梯：试听音质按 flac → 320k → 128k 逐级递减，能上无损就上无损。」
//
// 于是这一层要回答两个问题，缺一不可：
//
//  1. **按什么档位取音** —— 阶梯在 `pkg/online` 的 `PlaybackLadder`，这里只决定
//     用哪一条阶梯（偏好）。
//  2. **这次实际用的是什么** —— 必须能**如实**报给用户。档位是解析时**回读**
//     出来的（平台会静默降级：网易要 lossless 给 exhigh，不报错、不给 null），
//     源也可能是下载源池换过的。页面自己猜不出来，猜出来的结果就是骗人。
//
// # 用户口径（2026-11-30 指令，覆盖上一条的取值方向）
//
// 「在线播放的音质以快为主：无法播放或为试听版本的，替换为第三方源（lx 或 dl）；
// 播放成功时弹窗显示当前采用的源和音质。」
//
// 这条把**默认阶梯的方向**改掉了：原先默认 auto = 能无损就无损（flac → 320k →
// 128k），现在 auto = 先出声（320k → 128k → 无损兜底）。理由用户自己说清楚了 ——
// 「以快为主」：一份要等一轮跨源搜索才拿到的无损，抵不上首字节延迟。无损优先
// 没有消失，它只是不再是默认（偏好仍可显式切成 lossless）。
//
// 「无法播放或为试听版本」这一半落在这里与 `stream.go`：上游标了 freeTrialInfo 的
// 直接换源（`Resolved.Preview`），拿到错误页 / 试听片段（体积算出来远短于曲目
// 时长）也换源。判据见 `shortPlayback` / `openPlaybackMedia`。
//
// 「弹窗显示当前采用的源和音质」这一半落在 `setNowPlaying` + `/api/now`：一次
// 取音到底走了哪条源、哪一档，只有解析层知道（平台会静默降级），必须由这里如实
// 记下来给页面报（见 `qulvbridge.go` 的 handleQulvNow）。
//
// 改这一层之前先读 `pkg/online/tier.go` 顶部那段：那里写着真机实测的
// 「未登录到底能拿到什么」，很多看起来像 bug 的现象（QQ 恒无 flac）是平台能力。

const (
	// PlaybackQualityAuto 优先起播：320k → 128k → 无损（仅在有损档都不可用时）。
	PlaybackQualityAuto = "auto"
	// PlaybackQualityLossless 是无损优先：本平台拿不到无损时，再去**下载源池**
	// 找同名的无损版（咪咕/酷狗那边常常有 flac，而网易免登录只有 320k mp3）。
	//
	// 代价是首次播放要多等一轮跨源搜索，所以**不设为默认**：试听的首字节延迟
	// 是用户直接感受得到的，为了一份可能存在的无损每次都多等一轮不划算。
	// 要真无损就明确切到这一档 —— 这是一个用户可以自己权衡的选择，不该由我们代选。
	PlaybackQualityLossless = "lossless"
)

// playbackQualityOptions 是界面上可选的档位（顺序即展示顺序）。
var playbackQualityOptions = []string{
	PlaybackQualityAuto, PlaybackQualityLossless, online.Tier320k, online.Tier128k,
}

// validPlaybackQuality 判断一个档位是不是我们能存的值。
func validPlaybackQuality(q string) bool {
	switch strings.ToLower(strings.TrimSpace(q)) {
	case PlaybackQualityAuto, PlaybackQualityLossless, online.Tier320k, online.Tier192k, online.Tier128k:
		return true
	}
	return false
}

// playbackQuality 读当前偏好并归一化；未知 / 空 / nil 一律当 auto。
//
// 归一化放在这里而不是存的时候：配置文件可能被人手改过、也可能是老版本写的，
// 读的时候兜一道，界面与解析就都不会拿到一个认不出的值。
func (i *Interceptor) playbackQuality() string {
	raw := ""
	if i.cfg.PlaybackQuality != nil {
		raw = strings.ToLower(strings.TrimSpace(i.cfg.PlaybackQuality()))
	}
	if validPlaybackQuality(raw) {
		return raw
	}
	return PlaybackQualityAuto
}

// fastPlaybackTiers 是「自动」用的阶梯：**先出声**，无损垫底。
//
// 顺序刻意与 `online.PlaybackLadder`（flac → 320k → 128k）相反。原因不是「无损
// 不好」，而是阶梯是**逐档串行**问的：把 flac 放第一位，每次播放都要先等那一档
// 失败（免登录经常根本拿不到）才轮到 320k，用户听到的是「点了歌要愣几秒」。
// 无损留在最后一位而不是删掉 —— 有损档全灭时它还是比「播不了」强。
var fastPlaybackTiers = []string{online.Tier320k, online.Tier128k, online.TierLossless}

// playbackTiers 按当前偏好给出一条阶梯。
//
// 固定档位（320k / 192k / 128k）就是那一档：**故意不兜底降级** —— 用户在界面上
// 明确选了 320k，悄悄给他 128k 等于骗他，宁可解析失败让他换一档。
func (i *Interceptor) playbackTiers() []string {
	switch i.playbackQuality() {
	case online.Tier320k:
		return []string{online.Tier320k}
	case online.Tier192k:
		return []string{online.Tier192k}
	case online.Tier128k:
		return []string{online.Tier128k}
	case PlaybackQualityLossless:
		return []string{online.TierLossless}
	}
	return fastPlaybackTiers
}

// nowPlaying 是一次试听实际用到的「源 + 档位」，外加「这条链是怎么来的」。
//
// 为什么要把 Channel / From 也记下来：用户要的是「当前采用的源」——只报一个
// 平台名不够准。咪咕既是外挂池的平台、也可能是这首歌自己的平台，同样显示
// 「咪咕」，一个是原平台直取、一个是换源找到的，是两件事。换没换源得能说清楚。
type nowPlaying struct {
	// Platform 是**实际**给这条直链的平台代号（wy/tx/kg/kw/mg…），不带内部前缀。
	Platform string `json:"platform"`
	// Channel 是取得这条链的通道：native（曲目自己平台）/lx（洛雪）/dl（下载源池）。
	Channel string `json:"channel"`
	// From 是曲目**本来**属于哪个平台。Channel 非 native 时与 Platform 不同。
	From string `json:"from"`
	// Quality 是回读出来的实际档位（可能为空：有些外挂源不回报）。
	Quality string `json:"quality"`
	At      int64  `json:"at"`
}

// sameConclusion 判断两条记录是不是「同一个结论」（源、通道、原平台、档位都一致）。
//
// 只看结论不看时间：一次播放会打很多次取流请求，时间必然不同，拿时间比等于
// 每次都算「变了」。
func (np nowPlaying) sameConclusion(other nowPlaying) bool {
	return np.Platform == other.Platform && np.Channel == other.Channel &&
		np.From == other.From && np.Quality == other.Quality
}

// nowPlayLimit 是这张表的上限。
//
// 它只是「当前状态」，不需要留历史：超了就把最旧的一条丢掉 —— 列表页连着点歌
// 时它不会无限涨（一首歌一个 key，一晚上能点几百首）。
const nowPlayLimit = 64

// setNowPlaying 记下「这个虚拟 guid 这次用了哪条源、哪一档」，返回是否**发生了变化**。
//
// 为什么要返回 changed：一次播放会打**很多**次取流请求（拖动进度条、边听边存的
// 续传、客户端预取都会各发一次 Range 请求）。每次都打一行日志的话，真机日志会被
// 「试听取音」刷满，真正的问题反而看不见。只在结论变化时说话。
func (i *Interceptor) setNowPlaying(fake string, np nowPlaying) (changed bool) {
	if fake == "" || (np.Platform == "" && np.Quality == "") {
		return false
	}
	i.nowMu.Lock()
	defer i.nowMu.Unlock()
	if i.nowPlay == nil {
		i.nowPlay = map[string]nowPlaying{}
	}
	if prev, ok := i.nowPlay[fake]; ok && prev.sameConclusion(np) {
		return false
	}
	if len(i.nowPlay) >= nowPlayLimit {
		// 丢最旧的一条。O(n) 但 n 只有 64，而且只在**已满**时才跑。
		var oldestKey string
		var oldestAt int64
		for k, v := range i.nowPlay {
			if oldestKey == "" || v.At < oldestAt {
				oldestKey, oldestAt = k, v.At
			}
		}
		delete(i.nowPlay, oldestKey)
	}
	np.At = time.Now().Unix()
	i.nowPlay[fake] = np
	return true
}

// nowPlayingOf 读「这个虚拟 guid 上次用了哪条源、哪一档」。
func (i *Interceptor) nowPlayingOf(fake string) (nowPlaying, bool) {
	if fake == "" {
		return nowPlaying{}, false
	}
	i.nowMu.Lock()
	defer i.nowMu.Unlock()
	v, ok := i.nowPlay[fake]
	return v, ok
}

// playbackChannel 判断这条直链是**用哪个通道**拿到的：曲目自己平台原生（native）、
// 洛雪脚本（lx）、还是下载源池（dl）。
//
// 判据是「用谁拿到的」，不能只看平台名在不在 `download_sources` 里 —— 咪咕既是
// 外挂池的平台，也可能就是这首歌自己的平台，只看名字会把原生直取误报成换源
// （用户看到的会是「咪咕（下载源）」，而其实一次第三方搜索都没发生）。
//
// 所以：带 `lx:` 前缀的算洛雪；身份与被请求的曲目不同的（平台或平台内 id 变了）
// 算外挂池换过来的；其余是原生。
func playbackChannel(used, want online.Track) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(used.Platform)), lxSourcePrefix) {
		return dlChanLx
	}
	if used.Platform != want.Platform || used.PlatformID != want.PlatformID {
		return dlChanMusicDL
	}
	return dlChanNative
}

// playbackPlatform 去掉内部前缀（`lx:` / `dl:`），只留平台代号。
//
// 界面按代号查中文名（`PLATFORM_LABEL`），带前缀的键一个都查不到；而「是不是
// 换源」这件事已经由 Channel 单独表达了，不需要再塞进平台名里。
func playbackPlatform(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	for _, prefix := range []string{lxSourcePrefix, "dl:"} {
		if rest, ok := strings.CutPrefix(p, prefix); ok {
			return rest
		}
	}
	return p
}

// resolvePlayback 挑出**第一条能用**的直链：本平台优先，其次第三方。
//
// accept 由调用方给（`stream.go` 那边要真取一次响应、排掉试听与错误页），这里
// 只负责「按顺序试、第一个通过的返回」。
//
// 顺序是速度排序，不是音质排序：本平台 ResolveLadder（秒级）→ 洛雪同 id 直问 →
// 候选清单。用户 2026-11-30 的口径是「以快为主」，所以**不再**为了更高的档位把
// 候选逐个试完 —— 那是过去「能无损就无损」的取值方向（`playbackTiers` 的注释
// 里记着这次反转的由来）。
func (i *Interceptor) resolvePlayback(ctx context.Context, t online.Track, checks ...func(online.Track, *online.Resolved) bool) (*online.Resolved, online.Track, error) {
	accept := func(c online.Track, res *online.Resolved) bool {
		return res != nil && res.URL != "" && !res.Preview && (len(checks) == 0 || checks[0](c, res))
	}
	tiers := i.playbackTiers()
	if res, _ := i.pool.ResolveLadder(ctx, t.Platform, t.PlatformID, tiers); accept(t, res) {
		return res, t, nil
	}
	if used, res, ok := i.resolvePlaybackFallback(ctx, t, tiers, accept); ok {
		return res, used, nil
	}
	if i.playbackQuality() == PlaybackQualityLossless {
		if res, _ := i.pool.ResolveLadder(ctx, t.Platform, t.PlatformID, fastPlaybackTiers); accept(t, res) {
			return res, t, nil
		}
	}
	return nil, t, online.ErrNotPlayable
}

// playbackTierOf 取一次解析结果的**展示用**档位：只认回读出来的 `res.Tier`。
//
// ⚠️ 这里**故意不退回** `t.Quality`（曲目声明的档位）。平台会静默降级（要无损给
// 320k、要 320k 给 128k 都不报错），拿声明的档位顶上去等于替上游撒谎 —— 用户看到
// 「无损」而实际听到 320k，比显示一个空档位更糟。空就让界面显示「音质未知」。
func playbackTierOf(res *online.Resolved, _ online.Track) string {
	if res != nil {
		if tier := strings.ToLower(strings.TrimSpace(res.Tier)); tier != "" {
			return tier
		}
	}
	return ""
}
