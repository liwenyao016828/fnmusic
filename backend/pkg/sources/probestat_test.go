package sources

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"fn-lx-player/pkg/config"
)

// 每日测速统计与每日重排（2026-12-02 用户：每天每小时测试一次，记录每天成功率最高的
// 5 个，每日自动启动前 5 个音源，每日排序）。

func newTestStats(t *testing.T) *ProbeStats {
	t.Helper()
	return LoadProbeStats(filepath.Join(t.TempDir(), "probe_stats.json"))
}

func TestProbeStatsRateIsSmoothed(t *testing.T) {
	p := newTestStats(t)
	// 冷启动：没样本时不算分，Score 里直接不出现
	if got := p.Score(1); len(got) != 0 {
		t.Fatalf("没样本时不该出现在成绩单里，得到 %v", got)
	}
	p.RecordCounts("custom_a", 3, 0)
	got := p.Score(1)
	if len(got) != 1 {
		t.Fatalf("应有 1 条，得到 %v", got)
	}
	// (3+1)/(3+0+2) = 0.8 → 80，不是 100：只测三次就满分的东西不该压过老牌音源
	if got[0].Rate != 80 {
		t.Fatalf("3 次全对应为 80（平滑），得到 %d", got[0].Rate)
	}
	if got[0].Samples != 3 || got[0].Rank != 1 {
		t.Fatalf("样本数/名次不对：%+v", got[0])
	}
}

func TestProbeStatsRanksByRateThenSamples(t *testing.T) {
	p := newTestStats(t)
	p.RecordCounts("custom_a", 2, 2) // 50%
	p.RecordCounts("custom_b", 8, 0) // 90%
	p.RecordCounts("custom_c", 8, 0) // 90%，与 b 同率但同样本 → 按 id 排
	got := p.Score(1)
	if len(got) != 3 {
		t.Fatalf("应有 3 条，得到 %d", len(got))
	}
	if got[0].ID != "custom_b" || got[1].ID != "custom_c" || got[2].ID != "custom_a" {
		t.Fatalf("排序不对：%v %v %v", got[0].ID, got[1].ID, got[2].ID)
	}
	for i, s := range got {
		if s.Rank != i+1 {
			t.Fatalf("名次应连续，第 %d 个是 %d", i, s.Rank)
		}
	}
}

func TestProbeStatsWindowKeepsRecentDays(t *testing.T) {
	p := newTestStats(t)
	now := time.Now()
	p.mu.Lock()
	p.recordLocked(dayKey(now.AddDate(0, 0, -3)), "custom_old", 1, 9) // 老账：10% 档
	p.recordLocked(dayKey(now), "custom_new", 9, 1)                   // 今天：83%
	p.mu.Unlock()

	today := p.Score(1)
	// 2026-12-11 用户：只要测过的音源都要在成绩单里 —— 三天前测过的 custom_old
	// 今天没测也要出现，只是 Samples=0（前端显示「今天未测」），累计 1/10 仍可看。
	if len(today) != 2 || today[0].ID != "custom_new" {
		t.Fatalf("只看今天时窗口外的源也要在列，且今天有样本的排前面，得到 %v", today)
	}
	if today[1].ID != "custom_old" || today[1].Samples != 0 || today[1].TotalSamples != 10 || today[1].TotalOK != 1 {
		t.Fatalf("窗口外的源应保留累计成绩，得到 %+v", today[1])
	}
	if got := today[1].LastDay; got != dayKey(now.AddDate(0, 0, -3)) {
		t.Fatalf("应标出最近一次记录的日期，得到 %q", got)
	}
	if ids := p.TopIDs(1, 5); len(ids) != 1 || ids[0] != "custom_new" {
		t.Fatalf("今天没测的源不该进推荐名单，得到 %v", ids)
	}
	week := p.Score(7)
	if len(week) != 2 {
		t.Fatalf("看七天时应含两条，得到 %v", week)
	}
	if week[0].ID != "custom_new" {
		t.Fatalf("七天窗口里今天这条仍该排第一，得到 %v", week)
	}
	if week[1].Rate != 17 {
		t.Fatalf("老账 1/10 平滑后应约 17，得到 %d", week[1].Rate)
	}
}

func TestProbeStatsTrimsAndPersists(t *testing.T) {
	p := newTestStats(t)
	p.mu.Lock()
	base := time.Now().AddDate(0, 0, -30)
	for i := 0; i < 20; i++ {
		p.recordLocked(dayKey(base.AddDate(0, 0, i)), "custom_a", 1, 0)
	}
	p.mu.Unlock()
	p.Flush()

	reloaded := LoadProbeStats(p.path)
	reloaded.mu.Lock()
	days := len(reloaded.data.Days)
	reloaded.mu.Unlock()
	if days != probeKeepDays {
		t.Fatalf("账本只该留 %d 天，得到 %d", probeKeepDays, days)
	}

	report := reloaded.report(1)
	if len(report.Scores) != 1 || report.Scores[0].Samples != 1 || report.Scores[0].TotalSamples != 20 || report.Scores[0].TotalOK != 20 || report.TotalOK != 20 || len(report.Days) != probeKeepDays {
		t.Fatalf("逐日记录裁剪后仍应保留累计次数，得到 %+v", report)
	}
	reloaded.mu.Lock()
	reloaded.recordLocked(dayKey(base.AddDate(0, 0, 20)), "custom_a", 0, 1)
	reloaded.mu.Unlock()
	reloaded.Flush()
	if got := LoadProbeStats(p.path).report(1); got.TotalOK != 20 || got.TotalFail != 1 || got.Scores[0].TotalSamples != 21 {
		t.Fatalf("再次裁剪和重启后既不能重复累计，也不能丢计数，得到 %+v", got)
	}

	// 坏文件不该让音源页起不来：按空账本处理
	if got := LoadProbeStats(filepath.Join(t.TempDir(), "nope.json")).Score(1); len(got) != 0 {
		t.Fatalf("缺文件时应是空账本，得到 %v", got)
	}
}

func TestHandleProbeReportRecords(t *testing.T) {
	m := newTestManager(t)
	seedThree(t, m)
	m.AttachProbeStats(newTestStats(t))

	code, out := call(t, m, http.MethodPost, "/api/sources/probe/report",
		`{"items":[{"id":"custom_a","ok":1,"fail":0},{"id":"custom_b","ok":0,"fail":2},{"id":"","ok":1}]}`,
		m.HandleProbeReport)
	if code != http.StatusOK {
		t.Fatalf("HTTP %d: %v", code, out)
	}
	data := out["data"].(map[string]any)
	if data["recorded"].(float64) != 2 {
		t.Fatalf("应记 2 条（空 id 丢掉），得到 %v", data["recorded"])
	}
	scores := m.probeStats().Score(1)
	if len(scores) != 2 || scores[0].ID != "custom_a" {
		t.Fatalf("账面不对：%v", scores)
	}
}

func TestHandleProbeStatsFillsNamesAndRecommend(t *testing.T) {
	m := newTestManager(t)
	seedThree(t, m)
	m.AttachProbeStats(newTestStats(t))

	call(t, m, http.MethodPost, "/api/sources/probe/report",
		`{"items":[{"id":"custom_c","ok":5,"fail":0},{"id":"custom_a","ok":1,"fail":3}]}`,
		m.HandleProbeReport)

	code, out := call(t, m, http.MethodGet, "/api/sources/probe/stats?days=1&top=2", "", m.HandleProbeStats)
	if code != http.StatusOK {
		t.Fatalf("HTTP %d: %v", code, out)
	}
	data := out["data"].(map[string]any)
	items := data["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("应有 2 条成绩，得到 %d", len(items))
	}
	first := items[0].(map[string]any)
	if first["id"] != "custom_c" || first["name"] != "C" {
		t.Fatalf("成绩单应带名字，得到 %v", first)
	}
	rec := data["recommend"].([]any)
	if len(rec) != 2 || rec[0] != "custom_c" {
		t.Fatalf("推荐名单不对：%v", rec)
	}
}

func TestHandleSetPoolReplacesWholePoolInOrder(t *testing.T) {
	m := newTestManager(t)
	seedThree(t, m)

	code, out := call(t, m, http.MethodPost, "/api/sources/pool",
		`{"ids":["custom_c","custom_a","custom_ghost","custom_c"]}`, m.HandleSetPool)
	if code != http.StatusOK {
		t.Fatalf("HTTP %d: %v", code, out)
	}
	got := m.cfgMgr.Get().ActiveIDs()
	if len(got) != 2 || got[0] != "custom_c" || got[1] != "custom_a" {
		t.Fatalf("应整批替换成 [custom_c custom_a]，得到 %v", got)
	}
	data := out["data"].(map[string]any)
	if data["dropped"].(float64) != 1 {
		t.Fatalf("未知 id 应记 1 个丢弃，得到 %v", data["dropped"])
	}

	// 空数组 = 一个都不启用（合法）
	call(t, m, http.MethodPost, "/api/sources/pool", `{"ids":[]}`, m.HandleSetPool)
	if got := m.cfgMgr.Get().ActiveIDs(); len(got) != 0 {
		t.Fatalf("空数组应清空启用池，得到 %v", got)
	}
}

func dailyRankOpts(m *Manager, now time.Time, n int) DailyRankOptions {
	return DailyRankOptions{
		Enabled: func() bool { return true },
		TopN:    func() int { return n },
		Hour:    func() int { return now.Hour() },
		Days:    func() int { return 1 },
		Now:     func() time.Time { return now },
	}
}

func TestDailyRankRewritesPoolBySuccessRate(t *testing.T) {
	m := newTestManager(t)
	seedThree(t, m)
	stats := newTestStats(t)
	m.AttachProbeStats(stats)
	stats.RecordCounts("custom_a", 1, 4) // 33%
	stats.RecordCounts("custom_b", 5, 0) // 86%
	stats.RecordCounts("custom_c", 4, 1) // 71%

	now := time.Date(2026, 12, 2, 4, 0, 30, 0, time.Local)
	if !m.applyDailyRank(dailyRankOpts(m, now, 2), dayKey(now)) {
		t.Fatal("有样本时应该真的重排")
	}
	got := m.cfgMgr.Get().ActiveIDs()
	if len(got) != 2 || got[0] != "custom_b" || got[1] != "custom_c" {
		t.Fatalf("应按成功率写成 [custom_b custom_c]，得到 %v", got)
	}
	// 只有前 N 个，a 被挤出去（源本身没删）
	cfg := m.cfgMgr.Get()
	if len(cfg.CustomSources) != 3 {
		t.Fatalf("重排不该删源，得到 %d 个", len(cfg.CustomSources))
	}
}

func TestDailyRankKeepsPoolWhenNoSamples(t *testing.T) {
	m := newTestManager(t)
	seedThree(t, m)
	m.AttachProbeStats(newTestStats(t))
	before := m.cfgMgr.Get().ActiveIDs()

	now := time.Date(2026, 12, 2, 4, 0, 0, 0, time.Local)
	if m.applyDailyRank(dailyRankOpts(m, now, 5), dayKey(now)) {
		t.Fatal("没有样本时不该重排")
	}
	if got := m.cfgMgr.Get().ActiveIDs(); len(got) != len(before) {
		t.Fatalf("启用池应保持原样，得到 %v", got)
	}
}

func TestDailyRankRunsOncePerDay(t *testing.T) {
	m := newTestManager(t)
	seedThree(t, m)
	stats := newTestStats(t)
	m.AttachProbeStats(stats)
	stats.RecordCounts("custom_c", 9, 0)

	now := time.Date(2026, 12, 2, 4, 10, 0, 0, time.Local)
	opt := dailyRankOpts(m, now, 1)

	m.dailyRankTick(opt, now)
	if got := m.cfgMgr.Get().ActiveIDs(); len(got) != 1 || got[0] != "custom_c" {
		t.Fatalf("到点应重排成 [custom_c]，得到 %v", got)
	}

	// 同一天再来一次：即使账面变了也不该再动（进程重启不会一天重排多次）
	stats.RecordCounts("custom_a", 99, 0)
	m.dailyRankTick(opt, now.Add(20*time.Minute))
	if got := m.cfgMgr.Get().ActiveIDs(); len(got) != 1 || got[0] != "custom_c" {
		t.Fatalf("同一天不该重排第二次，得到 %v", got)
	}

	// 没到小时不动作
	m2 := newTestManager(t)
	seedThree(t, m2)
	stats2 := newTestStats(t)
	m2.AttachProbeStats(stats2)
	stats2.RecordCounts("custom_b", 9, 0)
	opt2 := dailyRankOpts(m2, now, 1)
	m2.dailyRankTick(opt2, now.Add(-3*time.Hour))
	if got := m2.cfgMgr.Get().ActiveIDs(); len(got) == 1 && got[0] == "custom_b" {
		t.Fatalf("没到钟点不该重排，得到 %v", got)
	}
}

func TestDailyRankOtherConfigDefaults(t *testing.T) {
	cfg := config.AppConfig{}
	if !cfg.DailyTopOn() {
		t.Fatal("缺省应开（用户明确要自动重排）")
	}
	if cfg.DailyTopLimit() != 5 || cfg.DailyTopHour() != 4 || cfg.DailyTopDays() != 1 {
		t.Fatalf("缺省值不对：n=%d h=%d d=%d", cfg.DailyTopLimit(), cfg.DailyTopHour(), cfg.DailyTopDays())
	}
	off := false
	cfg.SourceDailyTop = &off
	if cfg.DailyTopOn() {
		t.Fatal("显式关掉应生效")
	}
	badHour := 42
	cfg.SourceDailyTopN = 99
	cfg.SourceDailyTopAt = &badHour
	cfg.SourceDailyTopDays = 99
	if cfg.DailyTopLimit() != 20 || cfg.DailyTopHour() != 4 || cfg.DailyTopDays() != 14 {
		t.Fatalf("越界应夹回缺省/上限：n=%d h=%d d=%d", cfg.DailyTopLimit(), cfg.DailyTopHour(), cfg.DailyTopDays())
	}
}

// 每日成绩单（2026-12-16）：重排前先测一轮全源，再用刚拿到的成绩选前 N 个。
func TestDailyRankRunsProbeBeforeRewritingPool(t *testing.T) {
	m := newTestManager(t)
	seedThree(t, m)
	stats := newTestStats(t)
	m.AttachProbeStats(stats)

	now := time.Date(2026, 12, 2, 4, 0, 0, 0, time.Local)
	opt := dailyRankOpts(m, now, 1)
	called := false
	opt.BeforeRank = func() {
		called = true
		// 重排前才到手的成绩必须参与当天排名，证明顺序是「先测后排」。
		stats.RecordCounts("custom_b", 9, 0)
	}

	m.dailyRankTick(opt, now)
	if !called {
		t.Fatal("到点应先跑测速再重排")
	}
	if got := m.cfgMgr.Get().ActiveIDs(); len(got) != 1 || got[0] != "custom_b" {
		t.Fatalf("应按重排前刚测出来的成绩选出 [custom_b]，得到 %v", got)
	}
}
