package backenddl

import (
	"context"
	"strings"
	"testing"

	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
)

// BestLink 是「已知是哪一首，从哪条渠道拿这份音频」的出口 —— Live 替换用它在
// 候选自己那条渠道取不到时，按同名同版去洛雪/外挂池拿**同一份录音**。
//
// 这一组测试盯两件事：
//  1. 渠道真的会被走全（不是只问候选自己的平台）；
//  2. 换了渠道也还是**同一首歌** —— 同名同版判据不能因为换渠道就松掉。

// fakeTiered 是按档位点名的假解析器（`ResolveAtTier` 只在给定的档位上有货）。
type fakeTiered struct {
	platform string
	has      map[string]string // 档位 → 直链
}

func (f fakeTiered) Platform() string { return f.platform }
func (f fakeTiered) Resolve(ctx context.Context, id string) (*online.Resolved, error) {
	return nil, online.ErrNotPlayable
}
func (f fakeTiered) ResolveBatch(ctx context.Context, ids []string) (map[string]*online.Resolved, error) {
	return nil, nil
}
func (f fakeTiered) ResolveAtTier(ctx context.Context, id, tier string) (*online.Resolved, error) {
	url, ok := f.has[tier]
	if !ok {
		return nil, online.ErrTierUnavailable
	}
	return &online.Resolved{URL: url, Tier: tier, Format: "flac", Size: 30 << 20}, nil
}

func linkItem() Item {
	return Item{
		Name: "晴天", Singer: "周杰伦", Album: "叶惠美", Duration: 269,
		Platform: "wy", PlatformID: "186016", Quality: "highest",
	}
}

// 候选自己那条渠道能给出最高档时，就用它 —— 换源不是目的，只是退路。
func TestBestLinkPrefersOwnChannelWhenItHasTopTier(t *testing.T) {
	cfg := FetcherConfig{
		Pool: online.NewPool(fakeTiered{platform: "wy", has: map[string]string{
			online.TierLossless: "https://native/wy.flac",
		}}),
		Channels: func() []string { return []string{"native", "dl"} },
		// 故意给一个能用的外挂源：如果实现无脑选渠道顺序以外的，就会漏出来。
		DownloadSources: func() []string { return []string{"mg"} },
		Searcher: func(keyword, platform string) []search.UnifiedSong {
			return []search.UnifiedSong{{Source: "mg", Songmid: "42", Name: "晴天", Singer: "周杰伦", Duration: 269, Quality: "flac"}}
		},
	}
	link, err := cfg.BestLink(context.Background(), linkItem())
	if err != nil {
		t.Fatalf("原生能给无损时不该失败：%v", err)
	}
	if link.Channel != "native" || link.URL != "https://native/wy.flac" || link.Tier != online.TierLossless {
		t.Fatalf("应在原生渠道拿到无损，得到 %+v", link)
	}
}

// 网易云取不到（收费/无版权）时，由外挂池给同一份录音 —— 这就是 Live 替换
// 之前缺的那条路。
func TestBestLinkFallsBackToDLSameRecording(t *testing.T) {
	cfg := FetcherConfig{
		Pool: online.NewPool(
			fakeTiered{platform: "wy", has: map[string]string{}}, // 一档都拿不到
			fakeTiered{platform: "mg", has: map[string]string{
				online.Tier320k: "https://mg/same-recording.mp3",
			}},
		),
		Channels:        func() []string { return []string{"native", "dl"} },
		DownloadSources: func() []string { return []string{"mg"} },
		Searcher: func(keyword, platform string) []search.UnifiedSong {
			return []search.UnifiedSong{{
				ID: "mg_42", Source: "mg", Songmid: "42",
				Name: "晴天", Singer: "周杰伦", Duration: 269, Quality: "320k",
			}}
		},
	}
	link, err := cfg.BestLink(context.Background(), linkItem())
	if err != nil {
		t.Fatalf("外挂池有同版录音时不该失败：%v", err)
	}
	if link.Channel != "dl" || link.Source != "mg" || link.URL != "https://mg/same-recording.mp3" {
		t.Fatalf("应落到外挂池的咪咕那条，得到 %+v", link)
	}
	if link.Tier != online.Tier320k {
		t.Fatalf("档位应取实际拿到的 320k，得到 %q", link.Tier)
	}
}

// 洛雪那条路同样要能走通（Live 替换的常见情形：网易云没有，洛雪脚本有）。
func TestBestLinkFallsBackToLxSameRecording(t *testing.T) {
	cfg := FetcherConfig{
		Pool:     online.NewPool(fakeTiered{platform: "wy", has: map[string]string{}}),
		Lx:       fakeLx{},
		Channels: func() []string { return []string{"native", "lx"} },
		Scripts:  func() []string { return []string{"全豆要"} },
	}
	link, err := cfg.BestLink(context.Background(), linkItem())
	if err != nil {
		t.Fatalf("洛雪有候选时不该失败：%v", err)
	}
	if link.Channel != "lx" || link.URL != "https://lx/flac" {
		t.Fatalf("应落到洛雪那条，得到 %+v", link)
	}
	if link.Tier != online.TierLossless {
		t.Fatalf("50MB / 269s 应推出无损，得到 %q", link.Tier)
	}
}

// 换渠道不等于换歌：搜索结果里只有别的录音时，宁可失败也不能拿它覆盖现场录音。
func TestBestLinkRefusesDifferentRecording(t *testing.T) {
	cfg := FetcherConfig{
		Pool: online.NewPool(
			fakeTiered{platform: "wy", has: map[string]string{}},
			fakeTiered{platform: "mg", has: map[string]string{online.Tier320k: "https://mg/other.mp3"}},
		),
		Channels:        func() []string { return []string{"native", "dl"} },
		DownloadSources: func() []string { return []string{"mg"} },
		Searcher: func(keyword, platform string) []search.UnifiedSong {
			// 同歌手、同档位，但歌名是另一首（更常见的是同名不同版：Live、伴奏）。
			return []search.UnifiedSong{{
				ID: "mg_9", Source: "mg", Songmid: "9",
				Name: "晴天 (Live)", Singer: "周杰伦", Duration: 269, Quality: "flac",
			}}
		},
	}
	link, err := cfg.BestLink(context.Background(), linkItem())
	if err == nil {
		t.Fatalf("只有别的录音时不该给出直链，得到 %+v", link)
	}
	if !strings.Contains(err.Error(), "没有拿到任何可用直链") {
		t.Fatalf("错误信息应说明拿不到直链，得到 %v", err)
	}
}

// 渠道表为空（nil）时按 config.DefaultDownloadChannels 走 —— 这是 FetcherConfig
// 的既有约定（见 channelsOf），BestLink 不能把这条约定改掉，否则「没设置过渠道」
// 的用户会突然完全取不到音。
func TestBestLinkUsesDefaultChannelsWhenUnset(t *testing.T) {
	cfg := FetcherConfig{
		Pool: online.NewPool(fakeTiered{platform: "wy", has: map[string]string{online.TierLossless: "https://native/wy.flac"}}),
	}
	link, err := cfg.BestLink(context.Background(), linkItem())
	if err != nil {
		t.Fatalf("没设置渠道时应走默认渠道，不该失败：%v", err)
	}
	if link.Channel != "native" || link.URL != "https://native/wy.flac" {
		t.Fatalf("默认渠道含原生，应拿到原生那条，得到 %+v", link)
	}
}
