package intercept

import (
	"context"
	"testing"

	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
)

// 「歌曲修复」换渠道取音的判据（v2.39.0）。
//
// 这条路写的是**用户曲库里的文件**：候选自己那条平台取不到直链时，允许去洛雪 /
// 外挂池拿同一份录音，但绝不能把「另一份录音」盖上去。所以这里钉三件事：
// 原生渠道不再重复试、换来的必须真的是同名同版那条、一条都拿不到就如实失败。

func repairFallbackHarness(t *testing.T, platforms ...string) *harness {
	t.Helper()
	h := newHarness(t)
	h.it.cfg.DownloadSources = func() []string { return platforms }
	return h
}

// 原生平台自己取不到（mg/mg-1 没答案），但搜索能在库里拿到 mg 的另一条 id
// —— 这种形状在真机上最常见：换个渠道往往是**另一个平台的另一条记录**。
func TestSameRecordingAttemptFallsBackToOtherChannel(t *testing.T) {
	h := repairFallbackHarness(t, "mg")
	h.it.pool = online.NewPool(&stubResolver{platform: "mg", answers: map[string]*online.Resolved{
		"mg-9": {URL: "https://cdn.invalid/mg-9.mp3", Format: "mp3", Size: 4096, Tier: online.Tier320k},
	}})
	h.it.searcherCtx = func(context.Context, string, string, int, int) []search.UnifiedSong {
		return []search.UnifiedSong{
			{ID: "mg-9", Songmid: "mg-9", Name: "晴天", Singer: "周杰伦", Source: "mg", Duration: 269, Quality: "320k"},
		}
	}

	track := online.Track{
		Platform: "mg", PlatformID: "mg-1",
		Title: "晴天", Artists: []string{"周杰伦"}, Duration: 269,
	}.Normalized()

	got, ok := h.it.sameRecordingAttempt(context.Background(), track)
	if !ok {
		t.Fatal("候选自己那条平台取不到，应该能换到别的渠道")
	}
	if got.Channel == dlChanNative {
		t.Errorf("换渠道不该又把原生那条拿回来（刚试过并且失败了）")
	}
	if got.Cand.PlatformID != "mg-9" {
		t.Errorf("应该用搜到的那条 id，得到 %q", got.Cand.PlatformID)
	}
	if got.Res == nil || got.Res.URL == "" {
		t.Errorf("应该带着直链回来，得到 %+v", got.Res)
	}
}

// 搜到的是「同一首歌的另一个版本」（Live / 翻唱）时，必须一条都不给。
// 真机上这条判据救了曲库 —— 拿别的录音覆盖是回不去的破坏。
func TestSameRecordingAttemptRefusesDifferentRecording(t *testing.T) {
	h := repairFallbackHarness(t, "mg")
	h.it.pool = online.NewPool(&stubResolver{platform: "mg", answers: map[string]*online.Resolved{
		"mg-live": {URL: "https://cdn.invalid/live.mp3", Format: "mp3", Size: 4096, Tier: online.Tier320k},
	}})
	h.it.searcherCtx = func(context.Context, string, string, int, int) []search.UnifiedSong {
		return []search.UnifiedSong{
			{ID: "mg-live", Songmid: "mg-live", Name: "晴天 (Live)", Singer: "周杰伦", Source: "mg", Duration: 320, Quality: "320k"},
		}
	}

	track := online.Track{
		Platform: "mg", PlatformID: "mg-1",
		Title: "晴天", Artists: []string{"周杰伦"}, Duration: 269,
	}.Normalized()

	if got, ok := h.it.sameRecordingAttempt(context.Background(), track); ok {
		t.Errorf("Live 版不是同一份录音，不该拿来覆盖；得到 %+v", got)
	}
}

// 原生平台能取到时，这个兜底也不该把原生那条当「换来的」返回。
func TestSameRecordingAttemptSkipsNativeChannel(t *testing.T) {
	h := repairFallbackHarness(t, "mg")
	h.it.pool = online.NewPool(&stubResolver{platform: "mg", answers: map[string]*online.Resolved{
		"mg-1": {URL: "https://cdn.invalid/mg-1.mp3", Format: "mp3", Size: 4096, Tier: online.Tier320k},
	}})
	h.it.searcherCtx = func(context.Context, string, string, int, int) []search.UnifiedSong {
		return []search.UnifiedSong{
			{ID: "mg-1", Songmid: "mg-1", Name: "晴天", Singer: "周杰伦", Source: "mg", Duration: 269, Quality: "320k"},
		}
	}

	track := online.Track{
		Platform: "mg", PlatformID: "mg-1",
		Title: "晴天", Artists: []string{"周杰伦"}, Duration: 269,
	}.Normalized()

	if got, ok := h.it.sameRecordingAttempt(context.Background(), track); ok && got.Channel == dlChanNative {
		t.Errorf("原生渠道不属于「换渠道」，应被跳过；得到 %+v", got)
	}
}
