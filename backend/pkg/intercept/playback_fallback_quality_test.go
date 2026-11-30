package intercept

import (
	"context"
	"testing"

	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
)

// 这一组用例盯的是「跨源兜底挑谁」（见 playback_fallback.go 的 resolvePlaybackFallback）。
//
// 政策（2026-11-30 用户拍板：在线播放**以快为主**）：能播就先播，第一个通过
// 验收的候选直接返回，不再为了「更高档位」多问第二个源 —— 换源本身就要多花
// 几秒搜索+解析，而用户要的是尽快出声。所以候选顺序是「声明音质高的在前」，
// 但**第一个能播的就是答案**。
//
// 「能播」的验收由调用方给（accept 回调）：直链非空、不是试听片段、
// 实际拉一下 CDN 能拿到正经音频。所有候选都失败才算失败。

// tierResolverPool 造一个池：每个平台的每条 id 都能解析，并带上指定档位。
func tierResolverPool(answers map[string]map[string]string) *online.Pool {
	resolvers := make([]online.Resolver, 0, len(answers))
	for platform, ids := range answers {
		ans := make(map[string]*online.Resolved, len(ids))
		for id, tier := range ids {
			ans[id] = &online.Resolved{
				URL:    "https://cdn.invalid/" + platform + "-" + id + ".flac",
				Format: "flac",
				Size:   4096,
				Tier:   tier,
			}
		}
		resolvers = append(resolvers, &stubResolver{platform: platform, answers: ans})
	}
	return online.NewPool(resolvers...)
}

func TestPlaybackFallbackPrefersFirstPlayableOverTier(t *testing.T) {
	h := newHarness(t)
	// mg 声明 flac（所以排在候选第一位），实际只给 128k；
	// kw 声明 320k（排第二），实际给无损。
	h.it.pool = tierResolverPool(map[string]map[string]string{
		"wy": {},
		"mg": {"mg-1": "128k"},
		"kw": {"kw-1": "flac"},
	})
	h.it.cfg.DownloadSources = func() []string { return []string{"mg", "kw"} }
	h.setSongs(
		search.UnifiedSong{ID: "mg-1", Songmid: "mg-1", Name: "甲", Singer: "A", Source: "mg", Duration: 200, Quality: "flac"},
		search.UnifiedSong{ID: "kw-1", Songmid: "kw-1", Name: "甲", Singer: "A", Source: "kw", Duration: 200, Quality: "320k"},
	)

	_, used, err := h.it.resolvePlayback(context.Background(), playTrack("wy", "900", "甲", "A", 200))
	if err != nil {
		t.Fatalf("跨源兜底失败：%v", err)
	}
	// 以快为主：排在第一位的 mg 能播就用它，不再为了无损多问 kw。
	if used.Platform != "mg" {
		t.Errorf("第一个能播的候选该是 mg，得到 %s/%s", used.Platform, used.PlatformID)
	}
}

// 试听片段必须被跳过：验收回调说「不行」就继续问下一个。
func TestPlaybackFallbackSkipsRejectedCandidate(t *testing.T) {
	h := newHarness(t)
	h.it.pool = tierResolverPool(map[string]map[string]string{
		"wy": {},
		"mg": {"mg-1": "128k"},
		"kw": {"kw-1": "320k"},
	})
	h.it.cfg.DownloadSources = func() []string { return []string{"mg", "kw"} }
	h.setSongs(
		search.UnifiedSong{ID: "mg-1", Songmid: "mg-1", Name: "甲", Singer: "A", Source: "mg", Duration: 200, Quality: "flac"},
		search.UnifiedSong{ID: "kw-1", Songmid: "kw-1", Name: "甲", Singer: "A", Source: "kw", Duration: 200, Quality: "320k"},
	)

	_, used, err := h.it.resolvePlayback(context.Background(), playTrack("wy", "900", "甲", "A", 200),
		func(cand online.Track, _ *online.Resolved) bool { return cand.Platform != "mg" })
	if err != nil {
		t.Fatalf("跳过一个候选后仍应成功：%v", err)
	}
	if used.Platform != "kw" {
		t.Errorf("mg 被拒后该取 kw，得到 %s/%s", used.Platform, used.PlatformID)
	}
}

// 上游标了「试听」的直链，即使能解析出来也不能当成功。
func TestPlaybackRejectsUpstreamPreview(t *testing.T) {
	h := newHarness(t)
	h.it.pool.Register(&stubResolver{platform: "wy", answers: map[string]*online.Resolved{
		"900": {URL: "https://cdn.invalid/wy-900.mp3", Format: "mp3", Size: 4096, Preview: true},
	}})
	h.it.cfg.DownloadSources = func() []string { return nil }

	if _, _, err := h.it.resolvePlayback(context.Background(), playTrack("wy", "900", "甲", "A", 200)); err == nil {
		t.Fatal("试听直链不该算成功")
	}
}

func TestPlaybackFallbackStillPlaysWhenOnlyOneCandidate(t *testing.T) {
	h := newHarness(t)
	// 只有一个候选，且它给的是 128k —— 有损也得播，不能因为「不是最高档」就报失败。
	h.it.pool = tierResolverPool(map[string]map[string]string{
		"wy": {},
		"mg": {"mg-1": "128k"},
	})
	h.it.cfg.DownloadSources = func() []string { return []string{"mg"} }
	h.setSongs(search.UnifiedSong{
		ID: "mg-1", Songmid: "mg-1", Name: "甲", Singer: "A", Source: "mg", Duration: 200, Quality: "320k",
	})

	res, used, err := h.it.resolvePlayback(context.Background(), playTrack("wy", "900", "甲", "A", 200))
	if err != nil {
		t.Fatalf("只有一个候选时也应能播：%v", err)
	}
	if res == nil || res.URL == "" {
		t.Fatal("应返回一条可播直链")
	}
	if used.Platform != "mg" {
		t.Errorf("应取 mg，得到 %s/%s", used.Platform, used.PlatformID)
	}
}

func TestPlaybackFallbackKeepsPlayingWhenTierUnknown(t *testing.T) {
	h := newHarness(t)
	// 解析器不回报档位（外挂源常见）—— 认不出档位也要能播。
	h.it.pool = chartResolverPool(map[string]map[string]bool{
		"wy": {},
		"mg": {"mg-1": true},
	})
	h.it.cfg.DownloadSources = func() []string { return []string{"mg"} }
	h.setSongs(search.UnifiedSong{
		ID: "mg-1", Songmid: "mg-1", Name: "甲", Singer: "A", Source: "mg", Duration: 200, Quality: "320k",
	})

	res, used, err := h.it.resolvePlayback(context.Background(), playTrack("wy", "900", "甲", "A", 200))
	if err != nil {
		t.Fatalf("认不出档位时也应能播：%v", err)
	}
	if res == nil || res.URL == "" {
		t.Fatal("应返回一条可播直链")
	}
	if used.Platform != "mg" {
		t.Errorf("应取 mg，得到 %s/%s", used.Platform, used.PlatformID)
	}
}
