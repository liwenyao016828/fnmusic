package intercept

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fn-lx-player/pkg/online"
)

// 这一组用例盯的是 2026-12-06 用户报的那个 bug：
//
//	「榜单注入有 bug，已注入的榜单，在飞牛音乐里不见了。我在取消注入后再次注入也无效，
//	  其他榜单新注入就没有问题」
//
// 根因（见 vchart.go 的 isRequestGone / chartPlaylist 注释）：榜单取数是**内联在
// 客户端的「歌单列表」请求里**做的，用的是客户端那个请求的 ctx。客户端一掐断
// 请求（关页面 / 切走 / 超时），取数跟着取消、返回空 —— 而空结果被当成「这个榜
// 是空的」写进 5 分钟的负缓存。于是：
//
//  1. 整批榜单从飞牛音乐里消失（用户看到的「不见了」）；
//  2. 取消注入 → 重新注入也无效（缓存键没变、缓存也没清）。
//
// 现场：日志里 21:49:18 九个榜同时 `context canceled`，之后只剩「热门」和新注入
// 的两个榜可见，直到 21:57 负缓存过期才全部回来。

// doWithCtx 发一个带指定 ctx 的请求（用来模拟「客户端把请求掐了」）。
func (h *harness) doWithCtx(ctx context.Context, method, target string) (*httptest.ResponseRecorder, bool) {
	r := httptest.NewRequest(method, target, nil).WithContext(ctx)
	w := httptest.NewRecorder()
	return w, h.it.Handle(w, r)
}

// TestChartSurvivesClientCancel 钉住「客户端取消请求，榜单照样取回并缓存」。
//
// 修好之前的形状：取数用的是客户端那个 ctx，客户端一取消，取数就取消、返回空，
// 空结果进负缓存 → 整批榜单消失 5 分钟。
//
// 修好之后：取数用脱钩的 ctx（WithoutCancel + 自己的超时），客户端走不走都把榜单
// 取完并缓存下来；下一次请求直接命中缓存，榜单照常出现。
func TestChartSurvivesClientCancel(t *testing.T) {
	h := newHarness(t)
	h.setCharts("wy_19723756")
	h.setChartTracks(chartTrack("wy", "501", "甲", "A"))
	h.setOfficial("GET /music/api/v1/playlist/list", http.StatusOK, chartListBody)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 客户端已经走了（关页面 / 切走歌单页）
	h.doWithCtx(ctx, http.MethodGet, "/music/api/v1/playlist/list")

	if got := h.chartFetchCalls(); got != 1 {
		t.Fatalf("客户端取消不该影响取数，榜单接口应被调 1 次，实际 %d 次", got)
	}

	// 关键：下一次（正常）请求必须还能看到榜单 —— 这正是 2026-12-06 现场
	// 「整批榜单不见了」的地方。
	w, _ := h.do(http.MethodGet, "/music/api/v1/playlist/list", "", nil)
	list, _ := dataOf(t, w)["list"].([]any)
	if len(list) != 2 {
		t.Fatalf("客户端取消之后榜单应照常出现，应有 2 个歌单（1 榜单 + 1 官方），得到 %d", len(list))
	}
	if got := h.chartFetchCalls(); got != 1 {
		t.Errorf("榜单应已缓存，第二次不该再打上游，实际调了 %d 次", got)
	}
}

// TestChartCanceledFetchIsNotCached 钉住「被取消的取数不进缓存」。
//
// 这一条是「重新注入无效」的最后一道保险：拿不到数据的原因如果是「请求被掐断」，
// 那它就不是「这个榜是空的」，绝不能当成空榜缓存 5 分钟。
func TestChartCanceledFetchIsNotCached(t *testing.T) {
	h := newHarness(t)
	h.setCharts("wy_19723756")
	h.setOfficial("GET /music/api/v1/playlist/list", http.StatusOK, chartListBody)

	// 取数失败，且原因是「请求被掐断」。
	h.it.chartFetch = func(context.Context, string, string, int) (string, string, []online.Track, error) {
		return "", "", nil, context.Canceled
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h.doWithCtx(ctx, http.MethodGet, "/music/api/v1/playlist/list")

	h.it.vMu.Lock()
	cached := 0
	for k := range h.it.vCache {
		if strings.HasPrefix(k, vChartPrefix) {
			cached++
		}
	}
	h.it.vMu.Unlock()
	if cached != 0 {
		t.Fatalf("被取消的取数不该进缓存，榜单缓存里有 %d 条", cached)
	}
}

// TestChartReinjectAfterEmptyCacheTakesEffect 钉住「取消注入 → 重新注入立刻生效」。
//
// 场景：上游抖了一下 → 空榜进负缓存（5 分钟）→ 用户取消注入又重新注入 →
// 之前这个榜还是不见（同一个缓存键、缓存没清）。现在名单一变就作废空榜缓存，
// 重新注入后第一次请求就该拿到内容。
func TestChartReinjectAfterEmptyCacheTakesEffect(t *testing.T) {
	h := newHarness(t)
	h.setCharts("wy_19723756")
	h.setOfficial("GET /music/api/v1/playlist/list", http.StatusOK, chartListBody)

	// 第一轮：上游挂了 → 空榜被负缓存住。
	h.mu.Lock()
	h.chartErr = errChartUnreachable
	h.mu.Unlock()
	h.do(http.MethodGet, "/music/api/v1/playlist/list", "", nil)
	if got := h.chartFetchCalls(); got != 1 {
		t.Fatalf("第一轮应取数 1 次，实际 %d 次", got)
	}

	// 用户「取消注入」：名单空了 → 指纹变了 → 空榜缓存作废。
	h.setCharts()
	h.do(http.MethodGet, "/music/api/v1/playlist/list", "", nil)

	// 上游恢复，用户「再次注入」。
	h.mu.Lock()
	h.chartErr = nil
	h.chart = []online.Track{chartTrack("wy", "501", "甲", "A")}
	h.mu.Unlock()
	h.setCharts("wy_19723756")

	w, _ := h.do(http.MethodGet, "/music/api/v1/playlist/list", "", nil)
	list, _ := dataOf(t, w)["list"].([]any)
	if len(list) != 2 {
		t.Fatalf("重新注入后榜单应立刻出现，应有 2 个歌单，得到 %d", len(list))
	}
	if got := asString(asMap(list[0])["guid"]); got != vChartPrefix+"wy_19723756" {
		t.Errorf("第一个应是榜单卡片，guid 得到 %q", got)
	}
}

// TestChartWholeRoundFailureShortensNegativeCache 钉住「整批榜都失败 → 不锁死 5 分钟」。
//
// 空榜的 5 分钟负缓存对**单个**榜是对的（别每次请求都打上游，老用例
// TestChartFetchFailureIsCachedButOnlyBriefly 钉的就是它）。但整批榜同时挂掉说明
// 是环境性问题，用户干等 5 分钟会以为功能坏了 —— 所以这批空格的有效期要缩到
// vChartRetryTTL（30 秒），30 秒后自动重试。
func TestChartWholeRoundFailureShortensNegativeCache(t *testing.T) {
	h := newHarness(t)
	h.setCharts("wy_19723756", "tx_26")
	h.setOfficial("GET /music/api/v1/playlist/list", http.StatusOK, chartListBody)

	h.mu.Lock()
	h.chartErr = errChartUnreachable
	h.mu.Unlock()
	h.do(http.MethodGet, "/music/api/v1/playlist/list", "", nil)
	if got := h.chartFetchCalls(); got != 2 {
		t.Fatalf("第一轮应取数 2 次（两个榜），实际 %d 次", got)
	}

	// 两个榜都失败 → 两格空榜缓存的有效期都该被压到 vChartRetryTTL。
	h.it.vMu.Lock()
	shortened := 0
	for k, e := range h.it.vCache {
		if !strings.HasPrefix(k, vChartPrefix) {
			continue
		}
		if len(e.pl.Tracks) != 0 {
			continue
		}
		if e.ttl != vChartRetryTTL {
			t.Errorf("整批失败时空榜缓存的有效期应为 %s，实际 %s", vChartRetryTTL, e.ttl)
			continue
		}
		shortened++
	}
	h.it.vMu.Unlock()
	if shortened != 2 {
		t.Errorf("两个榜的空榜缓存都该被缩短有效期，实际 %d 个", shortened)
	}

	// 缩短之后仍然是要缓存的（别每次请求都打上游）——第二次请求命中缓存。
	h.do(http.MethodGet, "/music/api/v1/playlist/list", "", nil)
	if got := h.chartFetchCalls(); got != 2 {
		t.Errorf("短 TTL 内应命中缓存，榜单接口不该再被调，实际调了 %d 次", got)
	}
}

// TestChartSingleFailureKeepsLongNegativeCache 钉住反面：只有一个榜挂掉时，
// 负缓存照旧是 5 分钟（老行为），别因为新逻辑把上游打爆。
func TestChartSingleFailureKeepsLongNegativeCache(t *testing.T) {
	h := newHarness(t)
	h.setCharts("wy_19723756")
	h.setOfficial("GET /music/api/v1/playlist/list", http.StatusOK, chartListBody)

	h.mu.Lock()
	h.chartErr = errChartUnreachable
	h.mu.Unlock()
	h.do(http.MethodGet, "/music/api/v1/playlist/list", "", nil)

	h.it.vMu.Lock()
	defer h.it.vMu.Unlock()
	for k, e := range h.it.vCache {
		if !strings.HasPrefix(k, vChartPrefix) {
			continue
		}
		if e.ttl != 0 {
			t.Errorf("单榜失败时空榜缓存不该缩短有效期，实际 %s", e.ttl)
		}
	}
}

// TestInvalidateChartCacheKeepsGoodEntries 钉住 InvalidateChartCache 的边界：
// 只清**空**的，非空的（真实榜单内容）留着不动 —— 否则每次改配置都要重打一遍上游。
func TestInvalidateChartCacheKeepsGoodEntries(t *testing.T) {
	h := newHarness(t)
	h.setCharts("wy_19723756", "tx_26")
	h.setOfficial("GET /music/api/v1/playlist/list", http.StatusOK, chartListBody)

	// wy 有内容、tx 拉不到。
	h.it.chartFetch = func(_ context.Context, source, id string, _ int) (string, string, []online.Track, error) {
		if source == "tx" {
			return "", "", nil, errChartUnreachable
		}
		return "榜 " + id, "", []online.Track{chartTrack("wy", "501", "甲", "A")}, nil
	}
	h.do(http.MethodGet, "/music/api/v1/playlist/list", "", nil)

	h.it.InvalidateChartCache()

	h.it.vMu.Lock()
	empty, full := 0, 0
	for k, e := range h.it.vCache {
		if !strings.HasPrefix(k, vChartPrefix) {
			continue // 每日推荐 / 热门推荐的空结果不受影响
		}
		if len(e.pl.Tracks) == 0 {
			empty++
		} else {
			full++
		}
	}
	h.it.vMu.Unlock()
	if empty != 0 {
		t.Errorf("空榜缓存应被作废，还剩 %d 条", empty)
	}
	if full != 1 {
		t.Errorf("非空的榜单缓存应保留，得到 %d 条", full)
	}
}

// TestIsRequestGone 钉住「哪些错误算『请求被掐断了』」。
func TestIsRequestGone(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"取消", context.Canceled, true},
		{"超时", context.DeadlineExceeded, true},
		{"包着的取消", errors.New("外层: " + context.Canceled.Error()), false},
		{"普通失败", errChartUnreachable, false},
	}
	for _, c := range cases {
		if got := isRequestGone(c.err); got != c.want {
			t.Errorf("%s：isRequestGone 得到 %v，期望 %v", c.name, got, c.want)
		}
	}
	// 真正的包装错误（url.Error 之类）要能认出来 —— 真实取数失败就是这种形状。
	if !isRequestGone(&urlErrWrap{err: context.Canceled}) {
		t.Error("包着 context.Canceled 的错误应认作『请求被掐断』")
	}
}

// urlErrWrap 模拟 url.Error 的 Unwrap 行为。
type urlErrWrap struct{ err error }

func (e *urlErrWrap) Error() string { return "wrapped: " + e.err.Error() }
func (e *urlErrWrap) Unwrap() error { return e.err }

// TestChartConcurrentRequestsShareOneFetch 钉住「同一个榜同时只取一份」。
//
// 取数改成脱钩 ctx 之后，被客户端丢下的请求仍会把取数跑完 —— 这是好事（数据
// 照样回来并缓存），但用户连续刷新歌单页时，同一个榜会被同时取好几遍，白白打上游。
//
// 所以加了「在途去重」：后来的请求等前一份的结果，不重复取。
func TestChartConcurrentRequestsShareOneFetch(t *testing.T) {
	h := newHarness(t)
	h.setCharts("wy_19723756")
	h.setOfficial("GET /music/api/v1/playlist/list", http.StatusOK, chartListBody)

	// 取数故意慢一点，让几个请求真的撞在一起。
	var calls atomic.Int64
	h.it.chartFetch = func(_ context.Context, _ string, id string, _ int) (string, string, []online.Track, error) {
		calls.Add(1)
		time.Sleep(80 * time.Millisecond)
		return "榜 " + id, "", []online.Track{chartTrack("wy", "501", "甲", "A")}, nil
	}

	var wg sync.WaitGroup
	for n := 0; n < 4; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.do(http.MethodGet, "/music/api/v1/playlist/list", "", nil)
		}()
	}
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("并发请求应共用同一份取数，实际调了 %d 次", got)
	}
}
