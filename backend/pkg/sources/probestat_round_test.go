package sources

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// 自动测速的「上一轮」与成绩单窗口（2026-12-11 用户：音源自动测速的最近时间与
// 数量误导 —— 界面把服务端 UTC 墙钟当本地时间显示，成绩单标题写「今天」但窗口
// 其实是「最近一个有记录的那天」）。

func TestRecordAutoRoundPersistsWholeRound(t *testing.T) {
	stats := newTestStats(t)
	at := time.Date(2026, 12, 11, 8, 47, 30, 0, time.UTC)
	stats.recordAutoRound(autoProbeRound{At: at, OK: 1, Fail: 2}, []autoProbeResult{
		{day: "2026-12-11", id: "custom_a", ok: true},
		{day: "2026-12-11", id: "custom_b", ok: false},
	})
	// 写盘必须同步完成（不靠节流），否则重启那一下「上一轮」就丢了。
	reloaded := LoadProbeStats(stats.path)
	got := reloaded.lastAutoRound()
	if !got.At.Equal(at) || got.OK != 1 || got.Fail != 2 {
		t.Fatalf("重启后应记得上一轮，得到 %+v", got)
	}
	if scores := reloaded.Score(1); len(scores) != 2 {
		t.Fatalf("整轮两张成绩都该落盘，得到 %+v", scores)
	}
}

func TestProbeStatsKeepsHistoricalDayKeys(t *testing.T) {
	p := newTestStats(t)
	// 老账本里已经有 UTC 日期的桶：读回来必须原样还是这些键（不做时区迁移）。
	raw := `{"days":[{"date":"2026-12-09","items":[{"id":"custom_a","ok":3,"fail":1}]},` +
		`{"date":"2026-12-10","items":[{"id":"custom_a","ok":2,"fail":0}]}]}`
	if err := os.WriteFile(p.path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadProbeStats(p.path)
	scores, latest := reloaded.scoreWindow(2)
	if latest != "2026-12-10" {
		t.Fatalf("窗口应回最新有记录的日期，得到 %q", latest)
	}
	if len(scores) != 1 || scores[0].OK != 5 || scores[0].Fail != 1 {
		t.Fatalf("两天桶应合并成 5/1，得到 %+v", scores)
	}
}

func TestScoreWindowOnEarlierStaleDay(t *testing.T) {
	p := newTestStats(t)
	// 今天没测（服务端挂了 / 刚过零点），最近一次记录在三天前：窗口照样回那一桶，
	// 但 latest_day 必须如实报出来，界面才好说「不是今天」。
	p.mu.Lock()
	p.recordLocked("2026-12-08", "custom_a", 4, 1)
	p.mu.Unlock()
	scores, latest := p.scoreWindow(1)
	if latest != "2026-12-08" {
		t.Fatalf("latest_day 应是 2026-12-08，得到 %q", latest)
	}
	if len(scores) != 1 || scores[0].Samples != 5 {
		t.Fatalf("窗口应取那个旧桶，得到 %+v", scores)
	}
}

func TestHandleProbeStatsReportsDayWindow(t *testing.T) {
	m := newTestManager(t)
	seedThree(t, m)
	p := newTestStats(t)
	m.AttachProbeStats(p)
	p.mu.Lock()
	p.recordLocked("2026-12-09", "custom_a", 5, 0)
	p.mu.Unlock()

	code, out := call(t, m, http.MethodGet, "/api/sources/probe/stats?days=1", "", m.HandleProbeStats)
	if code != http.StatusOK {
		t.Fatalf("HTTP %d: %v", code, out)
	}
	data := out["data"].(map[string]any)
	if data["latest_day"] != "2026-12-09" {
		t.Fatalf("latest_day 不对：%v", data["latest_day"])
	}
	if data["server_today"] != dayKey(time.Now()) {
		t.Fatalf("server_today 应是服务端当天，得到 %v", data["server_today"])
	}
	if zone, _ := data["server_zone"].(string); zone == "" || !strings.Contains(zone, "UTC") {
		t.Fatalf("server_zone 应带 UTC 偏移，得到 %q", zone)
	}
	// 老字段全部保留（老前端读 items / recommend / active / auto）。
	for _, key := range []string{"days", "items", "recommend", "active", "auto"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("缺老字段 %q", key)
		}
	}
}

func TestAutoProbeStatusWireShape(t *testing.T) {
	m := newTestManager(t)
	stats := newTestStats(t)
	m.AttachProbeStats(stats)
	res := &fakeResolver{fail: map[string]error{}}
	targets := []ProbeTarget{
		{ID: "custom_a", Script: "a.js"},
		{ID: "custom_b", Script: "b.js"},
	}
	at := time.Date(2026, 12, 11, 8, 47, 30, 0, time.UTC)
	m.runAutoProbe(autoProbeOpts(targets, res, 6*time.Hour, true), at)

	raw, err := json.Marshal(m.AutoProbeStatus())
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["last_run_at_ms"].(float64) != float64(at.UnixMilli()) {
		t.Fatalf("last_run_at_ms 应是毫秒时间戳，得到 %v", wire["last_run_at_ms"])
	}
	if wire["last_run_at"] != "2026-12-11 08:47:30" {
		t.Fatalf("老的墙钟字段应保留，得到 %v", wire["last_run_at"])
	}
	if wire["last_ok"].(float64) != 2 || wire["last_fail"].(float64) != 0 {
		t.Fatalf("一轮两个源都该成功，得到 %v", wire)
	}

	// 进程重启（内存现场丢了）后靠账本还原同一轮：界面不会退回「还没跑过」。
	fresh := newTestManager(t)
	fresh.AttachProbeStats(LoadProbeStats(stats.path))
	st := fresh.AutoProbeStatus()
	if st.LastRunAtMS != at.UnixMilli() || st.LastOK != 2 {
		t.Fatalf("重启后应记得上一轮，得到 %+v", st)
	}
}

func TestAutoProbeSkipsRoundIsNotPersisted(t *testing.T) {
	m := newTestManager(t)
	stats := newTestStats(t)
	m.AttachProbeStats(stats)
	at := time.Date(2026, 12, 11, 8, 47, 30, 0, time.UTC)
	m.runAutoProbe(autoProbeOpts([]ProbeTarget{{ID: "custom_a", Script: "a.js"}}, &fakeResolver{down: true}, time.Hour, true), at)

	st := m.AutoProbeStatus()
	if st.LastRunAtMS != 0 || !st.LastSkipped {
		t.Fatalf("跳过的这一轮不该冒充「上一轮成功」，得到 %+v", st)
	}
	if got := stats.lastAutoRound(); !got.At.IsZero() {
		t.Fatalf("跳过的一轮不该落盘，得到 %+v", got)
	}
}
