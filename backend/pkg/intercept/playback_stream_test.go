package intercept

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
)

// 这一组用例盯的是「播放成功 = 真的能放」这条线（见 stream.go 的
// openPlaybackMedia / shortPlayback）。背景（2026-11-30 用户指令）：
// 「无法播放或为试听版本的，替换为第三方源」。
//
// 为什么必须在**发响应头之前**验：官方客户端拿到的第一段字节如果是个错误页
// 或者 30 秒试听片段，它会当成「这首歌就长这样」——不报错、不重试，用户听到的
// 是一段突然消失的音乐。等它报错再换源已经晚了，所以探测要发生在提交响应头之前，
// 而验的必须是**同一次请求**（不能探一次、播一次：CDN 两次给的可能不一样）。

// cdnServer 造一个第三方 CDN 替身。
func cdnServer(t *testing.T, h func(w http.ResponseWriter)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h(w)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// 错误页（200 + HTML，平台防盗链/限流时常见）不能当成音频播出去。
func TestStreamRejectsErrorPage(t *testing.T) {
	cdn := cdnServer(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>blocked</html>"))
	})

	h := newHarness(t)
	track := online.Track{Platform: "wy", PlatformID: "1", Title: "在线歌", Artists: []string{"甲"}, Duration: 200}
	fake := h.it.registry.Put(track)
	h.it.pool = online.NewPool(&stubResolver{platform: "wy", answers: map[string]*online.Resolved{
		"1": {URL: cdn.URL + "/1.mp3", Format: "mp3", Size: 4096, Tier: "320k"},
	}})

	w, _ := h.do(http.MethodGet, "/music/api/v1/track/stream?guid="+fake, "", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("错误页应判成不可播（404），得到 %d：%q", w.Code, w.Body.String())
	}
	if w.Body.String() == "" || w.Body.String()[0] != '{' {
		t.Fatalf("必须是官方认识的错误体，得到 %q", w.Body.String())
	}
}

// 试听片段（30 秒）不能当整首歌播：声明体积 4096 字节、码率 320kbps，
// 算出来只有 0.1 秒，远短于 240 秒的曲目。
//
// 码率单位是 **bps**（`online.Resolved.Bitrate` 直接来自平台的 `br` 字段，
// 网易给的是 320000）。这里写成 320 会让判据恒为假 —— 夹具的单位错了，
// 用例就会变成「永远通过」的假绿。
func TestStreamRejectsShortClip(t *testing.T) {
	cdn := cdnServer(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("CLIP"))
	})

	h := newHarness(t)
	track := online.Track{Platform: "wy", PlatformID: "1", Title: "在线歌", Artists: []string{"甲"}, Duration: 240}
	fake := h.it.registry.Put(track)
	h.it.pool = online.NewPool(&stubResolver{platform: "wy", answers: map[string]*online.Resolved{
		"1": {URL: cdn.URL + "/1.mp3", Format: "mp3", Size: 4096, Bitrate: 320000, Tier: "320k"},
	}})

	w, _ := h.do(http.MethodGet, "/music/api/v1/track/stream?guid="+fake, "", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("试听片段应判成不可播（404），得到 %d：%q", w.Code, w.Body.String())
	}
}

// shortPlayback 的判据本身：体积算出来的时长必须明显短于曲目才算试听片段。
func TestShortPlaybackJudgement(t *testing.T) {
	const bitrate = 320000 // bps
	cases := []struct {
		name string
		want int
		size int64
		bad  bool
	}{
		{"整首（体积对得上）", 240, int64(240 * bitrate / 8), false},
		{"30 秒试听片段", 240, int64(30 * bitrate / 8), true},
		{"长短差一点点不算（尾部标签/重编码）", 240, int64(200 * bitrate / 8), false},
		{"刚好六成不算（判据是明显更短）", 240, int64(156 * bitrate / 8), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := shortPlayback(c.want, c.size, bitrate); got != c.bad {
				t.Fatalf("shortPlayback(%d, %d, %d) = %v，期望 %v", c.want, c.size, bitrate, got, c.bad)
			}
		})
	}
	// 平台没给体积 / 没给码率 / 曲目没给时长：判不了就**别判**，宁可放过去也别
	// 把一首好歌判成试听片段（那会让每次播放都白跑一轮换源搜索）。
	if shortPlayback(240, 0, bitrate) || shortPlayback(240, 4096, 0) || shortPlayback(0, 4096, bitrate) {
		t.Fatal("信息不全时不该判成试听片段")
	}
}

// 平台给的是试听版（上游自己标了 freeTrialInfo）→ 直接换第三方源，不问第二次。
func TestStreamSkipsPreviewAndUsesFallback(t *testing.T) {
	good := cdnServer(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("FULL-AUDIO"))
	})

	h := newHarness(t)
	track := online.Track{Platform: "wy", PlatformID: "1", Title: "在线歌", Artists: []string{"甲"}, Duration: 240}
	fake := h.it.registry.Put(track)
	h.it.cfg.DownloadSources = func() []string { return []string{"mg"} }
	h.setSongs(search.UnifiedSong{
		ID: "mg-1", Songmid: "mg-1", Name: "在线歌", Singer: "甲",
		Album: "专辑", Source: "mg", Duration: 240, Quality: "320k",
	})
	h.it.pool = online.NewPool(
		&stubResolver{platform: "wy", answers: map[string]*online.Resolved{
			"1": {URL: "https://cdn.invalid/preview.mp3", Format: "mp3", Size: 4096, Tier: "128k", Preview: true},
		}},
		&stubResolver{platform: "mg", answers: map[string]*online.Resolved{
			"mg-1": {URL: good.URL + "/mg-1.mp3", Format: "mp3", Size: 8192, Tier: "320k"},
		}},
	)

	w, _ := h.do(http.MethodGet, "/music/api/v1/track/stream?guid="+fake, "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("试听版应换源成功，得到 %d：%q", w.Code, w.Body.String())
	}
	if w.Body.String() != "FULL-AUDIO" {
		t.Fatalf("应播换源后的那条，得到 %q", w.Body.String())
	}
	// 换源了就必须把实际来源报出来（弹窗靠它）：平台名是**实际**给链的那家，
	// 通道标 dl，from 保留这首歌本来的平台。
	now, ok := h.it.nowPlayingOf(fake)
	if !ok {
		t.Fatal("取音成功必须记下实际来源")
	}
	if now.Platform != "mg" || now.Channel != dlChanMusicDL || now.From != "wy" {
		t.Fatalf("实际来源该是 mg/dl（原 wy），得到 %+v", now)
	}
	if now.Quality != "320k" {
		t.Fatalf("档位该是换源后那条的 320k，得到 %q", now.Quality)
	}
}

// 播放成功要能说清「这次用了哪条源、哪一档」—— 页面弹窗读 /api/now?guid=。
func TestStreamRecordsNowPlaying(t *testing.T) {
	cdn := cdnServer(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("FULL-AUDIO"))
	})

	h := newHarness(t)
	track := online.Track{Platform: "wy", PlatformID: "1", Title: "在线歌", Artists: []string{"甲"}, Duration: 200}
	fake := h.it.registry.Put(track)
	h.it.pool = online.NewPool(&stubResolver{platform: "wy", answers: map[string]*online.Resolved{
		"1": {URL: cdn.URL + "/1.mp3", Format: "mp3", Size: 8192, Tier: "320k"},
	}})

	if w, _ := h.do(http.MethodGet, "/music/api/v1/track/stream?guid="+fake, "", nil); w.Code != http.StatusOK {
		t.Fatalf("应能播放，得到 %d", w.Code)
	}
	w, handled := h.do(http.MethodGet, "/music/_qulv/api/now?guid="+fake, "", nil)
	if !handled {
		t.Fatal("/api/now 应当由拦截层接管")
	}
	now := dataOf(t, w)
	if now["platform"] != "wy" || now["tier"] != "320k" {
		t.Fatalf("应报出原平台与实际档位：%v", now)
	}
	if now["channel"] != dlChanNative || now["from"] != "wy" {
		t.Fatalf("原生直取应标 native、from=wy：%v", now)
	}
}

// 没播过的曲子：/api/now 照常应答，但**不带** platform/tier —— 页面据此不弹窗
// （本地曲目没有「用哪条源取的音」这回事）。
func TestQulvNowEmptyForUnplayed(t *testing.T) {
	h := newHarness(t)
	w, _ := h.do(http.MethodGet, "/music/_qulv/api/now?guid=nope", "", nil)
	now := dataOf(t, w)
	if _, ok := now["platform"]; ok {
		t.Fatalf("没播过就不该报来源：%v", now)
	}
	if now["quality"] != PlaybackQualityAuto {
		t.Fatalf("当前偏好仍要照常回：%v", now)
	}
}

// 同一次播放的后续 Range 请求（拖动进度条、边听边存续传、客户端预取）不该被当成
// 「又播了一首」：结论没变就不算变化，否则页面会为同一首歌反复弹窗。
func TestNowPlayingChangesOnlyOnNewConclusion(t *testing.T) {
	h := newHarness(t)
	np := nowPlaying{Platform: "wy", Channel: dlChanNative, From: "wy", Quality: "320k"}
	if !h.it.setNowPlaying("g1", np) {
		t.Fatal("第一次应当算变化")
	}
	if h.it.setNowPlaying("g1", np) {
		t.Fatal("同源同档位不算变化")
	}
	np.Quality = "128k"
	if !h.it.setNowPlaying("g1", np) {
		t.Fatal("档位变了应当算变化")
	}
	np.Quality = "128k"
	np.Channel = dlChanLx
	if !h.it.setNowPlaying("g1", np) {
		t.Fatal("通道变了（原生 → 洛雪）应当算变化")
	}
}

// playbackChannel 的判据：只看「用谁拿到的」，不看平台名在不在下载源列表里。
func TestPlaybackChannelIgnoresPlatformName(t *testing.T) {
	want := online.Track{Platform: "mg", PlatformID: "1"}
	cases := []struct {
		name string
		used online.Track
		ch   string
	}{
		{"同平台同 id = 原生（即便 mg 也是外挂池平台）", online.Track{Platform: "mg", PlatformID: "1"}, dlChanNative},
		{"换成别的平台的同名曲 = 外挂池", online.Track{Platform: "mg", PlatformID: "9"}, dlChanMusicDL},
		{"洛雪同 id = 洛雪", online.Track{Platform: "lx:mg", PlatformID: "1"}, dlChanLx},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := playbackChannel(c.used, want); got != c.ch {
				t.Fatalf("playbackChannel(%q) = %q，期望 %q", c.used.Platform, got, c.ch)
			}
		})
	}
	if got := playbackPlatform("lx:kw"); got != "kw" {
		t.Fatalf("playbackPlatform 应去掉 lx: 前缀，得到 %q", got)
	}
}
