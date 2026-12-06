package intercept

import (
	"context"
	"sync"
	"testing"
	"time"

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

// ── 快腿（rankedSourcesFast）──────────────────────────────────────────
//
// 这一组盯的是「跨源兜底要不要等最慢的源」。真机实测（2026-12-01，NAS 上
// 逐源打 sidecar、每源 1 条）差得离谱：bodian 0.7s、xmfwav 1.1s、mitu 2.6s，
// 而 bi 45s 才超时、kw 根本不返回。慢腿的 `wg.Wait()` 是「等最慢的那一个」，
// 于是 12s 的兜底预算被一两个坏源吃到干净，兜底恒空 —— dl 渠道在播放这条路上
// 等于没接。快腿的契约因此有三条：慢源不许拖住已拿到的候选、每个源都带单源
// 预算、一个能播的都没有时如实返回空。

func fastLegHarness(t *testing.T, platforms ...string) *harness {
	t.Helper()
	h := newHarness(t)
	h.it.cfg.DownloadSources = func() []string { return platforms }
	return h
}

func TestRankedSourcesFastReturnsBeforeSlowSource(t *testing.T) {
	h := fastLegHarness(t, "mg", "kw")
	h.it.searcherCtx = func(ctx context.Context, _ string, platform string, _, _ int) []search.UnifiedSong {
		if platform == "kw" {
			// 真机实测酷我这条链路几十秒都不回；这里压到 3s，够证明「没等它」。
			select {
			case <-time.After(3 * time.Second):
			case <-ctx.Done():
			}
			return nil
		}
		return []search.UnifiedSong{
			{ID: "mg-1", Songmid: "mg-1", Name: "甲", Singer: "A", Source: "mg", Duration: 200, Quality: "320k"},
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	start := time.Now()
	got := h.it.rankedSourcesFast(ctx, "甲", "A", 200)
	elapsed := time.Since(start)

	if len(got) != 1 || got[0].Platform != "mg" {
		t.Fatalf("应拿到 mg 的候选，得到 %+v", got)
	}
	// 宽限 1.2s + 调度余量；慢源的 3s 一定还在睡。
	if elapsed > 2500*time.Millisecond {
		t.Errorf("快源早就回来了，却等了 %v —— 慢源又把整次兜底拖住了", elapsed)
	}
}

func TestRankedSourcesFastCarriesPerSourceBudget(t *testing.T) {
	h := fastLegHarness(t, "mg", "kw")
	var (
		mu   sync.Mutex
		seen []time.Duration
	)
	h.it.searcherCtx = func(ctx context.Context, _ string, _ string, _, _ int) []search.UnifiedSong {
		if d, ok := online.SourceBudget(ctx); ok {
			mu.Lock()
			seen = append(seen, d)
			mu.Unlock()
		}
		return nil
	}

	h.it.rankedSourcesFast(context.Background(), "甲", "A", 200)

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 {
		t.Fatalf("两个源都该拿到单源预算，实际只有 %d 个：%v", len(seen), seen)
	}
	for _, d := range seen {
		if d != fbSourceBudget {
			t.Errorf("单源预算应是 %v，得到 %v", fbSourceBudget, d)
		}
	}
}

func TestRankedSourcesFastReturnsNilWhenNothingMatches(t *testing.T) {
	h := fastLegHarness(t, "mg")
	h.it.searcherCtx = func(context.Context, string, string, int, int) []search.UnifiedSong {
		return []search.UnifiedSong{
			// 同名不同版（时长差太多）：不许当成同一首歌。
			{ID: "mg-9", Songmid: "mg-9", Name: "甲", Singer: "A", Source: "mg", Duration: 95, Quality: "320k"},
		}
	}

	if got := h.it.rankedSourcesFast(context.Background(), "甲", "A", 200); len(got) != 0 {
		t.Fatalf("没有同版录音时应返回空，得到 %+v", got)
	}
}

func TestSameRecordingCandidatesWaitsForSlowSource(t *testing.T) {
	h := fastLegHarness(t, "mg", "kw")
	h.it.searcherCtx = func(ctx context.Context, _ string, platform string, _, _ int) []search.UnifiedSong {
		if platform == "kw" {
			// 1.5s 才回 —— 播放的快腿会在这之前就交卷（宽限 1.2s），
			// 候选列表则要等它，少一条就少一个选择。
			select {
			case <-time.After(1500 * time.Millisecond):
			case <-ctx.Done():
				return nil
			}
			return []search.UnifiedSong{
				{ID: "kw-2", Songmid: "kw-2", Name: "甲", Singer: "A", Source: "kw", Duration: 200, Quality: "flac"},
			}
		}
		return []search.UnifiedSong{
			{ID: "mg-1", Songmid: "mg-1", Name: "甲", Singer: "A", Source: "mg", Duration: 200, Quality: "320k"},
		}
	}

	start := time.Now()
	got := h.it.SameRecordingCandidates(context.Background(), "甲", "A", 200)
	elapsed := time.Since(start)

	if len(got) != 2 {
		t.Fatalf("慢源的候选也要收进来，得到 %d 条：%+v", len(got), got)
	}
	if elapsed < 1400*time.Millisecond {
		t.Errorf("等了 %v 就返回 —— 慢源还没回来，候选列表会缺行", elapsed)
	}
	// 单源预算 5s 是上限：再慢的源也不能把列表拖到十几秒。
	if elapsed > 6*time.Second {
		t.Errorf("耗时 %v 超出单源预算，候选列表太慢", elapsed)
	}
}

func TestSameRecordingCandidatesIgnoresEmptyTitle(t *testing.T) {
	h := fastLegHarness(t, "mg")
	called := false
	h.it.searcherCtx = func(context.Context, string, string, int, int) []search.UnifiedSong {
		called = true
		return nil
	}
	if got := h.it.SameRecordingCandidates(context.Background(), "  ", "A", 200); got != nil {
		t.Fatalf("歌名为空时不该返回候选：%+v", got)
	}
	if called {
		t.Error("歌名为空时不该发出搜索")
	}
}
