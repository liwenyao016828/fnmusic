package intercept

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fn-lx-player/pkg/applog"
)

func TestFavoriteDownloadLifecycleLogs(t *testing.T) {
	for _, tc := range []struct {
		name, skip, outcome string
	}{
		{name: "success", outcome: "自动下载完成并已绑定本地"},
		{name: "transfer failure", outcome: "HTTP 502：音源连接中断 cdn.example.test"},
		{name: "switch disabled", skip: "收藏自动下载开关未开启"},
		{name: "already running", skip: "同一首歌正在下载"},
		{name: "download unavailable", skip: "下载接口或本地登记未就绪"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			logs := applog.New(100)
			done := make(chan struct{}, 1)
			h.it.logf = func(format string, args ...any) {
				logs.Add(fmt.Sprintf(format, args...))
				if tc.outcome != "" && (strings.Contains(format, "自动下载完成并已绑定本地") || strings.Contains(format, "自动下载失败：")) {
					done <- struct{}{}
				}
			}
			fake := registerOnline(h, "w998", "测试歌", "测试歌手")
			h.it.favAutoDownload = func() bool { return tc.name != "switch disabled" }
			switch tc.name {
			case "success":
				srv, _, _ := fakeDownloadBackend(t)
				h.it.localAPI = srv.URL
			case "transfer failure":
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusBadGateway)
					_, _ = w.Write([]byte(`{"code":502,"data":{"error":"音源连接中断 https://cdn.example.test/signed-path?token=fixture-secret"}}`))
				}))
				t.Cleanup(srv.Close)
				h.it.localAPI = srv.URL
			case "already running":
				h.it.markDownloading(fake)
			case "download unavailable":
				h.it.localAPI = ""
			}

			w, _ := h.do(http.MethodPost, apiPrefix+"/favorite-track/create", `{"guid":"`+fake+`"}`, nil)
			if env := decode(t, w); asInt(env["code"]) != 0 {
				t.Fatalf("下载结果不得影响收藏：%+v", env)
			}
			if tc.outcome != "" {
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Fatalf("未收到结果日志：%+v", logs.Recent(0))
				}
			}

			var trace []string
			for _, entry := range logs.Recent(0) {
				if strings.Contains(entry.Message, fmt.Sprintf("guid=%q", fake)) {
					trace = append(trace, entry.Message)
				}
			}
			if len(trace) < 2 || !strings.Contains(trace[0], "检测到在线歌曲收藏") ||
				!strings.Contains(trace[0], `曲目ID="w998"`) || !strings.Contains(trace[0], "触发时间=") {
				t.Fatalf("收藏日志缺少关联信息：%q", trace)
			}
			if tc.skip != "" {
				if len(trace) != 2 || !strings.Contains(trace[1], "收藏未发起下载") || !strings.Contains(trace[1], tc.skip) {
					t.Fatalf("未记录跳过原因 %q：%q", tc.skip, trace)
				}
				return
			}
			if len(trace) < 4 || !strings.Contains(trace[1], "已发起自动下载") ||
				!strings.Contains(trace[2], "自动下载尝试") || !strings.Contains(trace[len(trace)-1], tc.outcome) {
				t.Fatalf("下载日志链不完整：%q", trace)
			}
			if strings.Contains(strings.Join(trace, "\n"), "fixture-secret") || strings.Contains(strings.Join(trace, "\n"), "signed-path") {
				t.Fatalf("下载日志暴露了直链：%q", trace)
			}
		})
	}
}
