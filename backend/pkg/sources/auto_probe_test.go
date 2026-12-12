package sources

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"fn-lx-player/pkg/config"
	"fn-lx-player/pkg/lxnode"
)

// 服务端自动测速（2026-12-06 用户：「页面不可能一直挂着啊」）。

// fakeResolver 假扮洛雪宿主：按「平台/脚本」决定成功还是失败。
type fakeResolver struct {
	calls []string
	fail  map[string]error
	down  bool
}

func (f *fakeResolver) ResolveCandidates(ctx context.Context, source string, info map[string]any, quality string, scripts []string) ([]lxnode.Candidate, error) {
	script := ""
	if len(scripts) > 0 {
		script = scripts[0]
	}
	f.calls = append(f.calls, source+"/"+script)
	if f.down {
		return nil, lxnode.ErrNotRunning
	}
	if err, ok := f.fail[source+"/"+script]; ok {
		return nil, err
	}
	if info == nil {
		return nil, errors.New("探针曲目丢了")
	}
	return []lxnode.Candidate{{URL: "http://example.com/a.mp3", Script: script}}, nil
}

func autoProbeOpts(targets []ProbeTarget, r LxResolver, every time.Duration, enabled bool) AutoProbeOptions {
	return AutoProbeOptions{
		Enabled:  func() bool { return enabled },
		Every:    func() time.Duration { return every },
		Targets:  func() []ProbeTarget { return targets },
		Resolver: r,
	}
}

func TestProbeTargetFallsBackToOtherPlatforms(t *testing.T) {
	r := &fakeResolver{fail: map[string]error{"kw/s.js": errors.New("kw 挂了")}}
	if err := probeTarget(context.Background(), r, "s.js"); err != nil {
		t.Fatalf("tx 能取到就该算成功，得到 %v", err)
	}
	want := []string{"kw/s.js", "tx/s.js"}
	if len(r.calls) != len(want) || r.calls[0] != want[0] || r.calls[1] != want[1] {
		t.Fatalf("应依次试 kw→tx，得到 %v", r.calls)
	}
}

func TestProbeTargetReportsFirstPlatformError(t *testing.T) {
	r := &fakeResolver{fail: map[string]error{}}
	for _, p := range ProbePlatforms {
		r.fail[p+"/s.js"] = errors.New(p + " 上游 502")
	}
	err := probeTarget(context.Background(), r, "s.js")
	if err == nil {
		t.Fatal("全平台都失败时应回错误")
	}
	if !strings.Contains(err.Error(), "kw") {
		t.Fatalf("应报第一个平台的错误（kw 那次的），得到 %v", err)
	}
	if len(r.calls) != len(ProbePlatforms) {
		t.Fatalf("应把所有平台都试一遍，实际 %d 次", len(r.calls))
	}
}

func TestProbeTargetStopsWhenHostDown(t *testing.T) {
	r := &fakeResolver{down: true}
	err := probeTarget(context.Background(), r, "s.js")
	if !errors.Is(err, lxnode.ErrNotRunning) {
		t.Fatalf("宿主没跑时应回 ErrNotRunning，得到 %v", err)
	}
	if len(r.calls) != 1 {
		t.Fatalf("宿主没跑就不该换平台再试，实际调了 %d 次", len(r.calls))
	}
}

func TestAutoProbeWaitsStartupGrace(t *testing.T) {
	m := newTestManager(t)
	m.AttachProbeStats(newTestStats(t))
	r := &fakeResolver{}
	targets := []ProbeTarget{{ID: "custom_a", Name: "A", Script: "a.js"}}
	opt := autoProbeOpts(targets, r, time.Hour, true)

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	// 刚开机：宿主脚本还没 init 完，测了全是假失败
	m.autoProbeTick(opt, now, now)
	if len(r.calls) != 0 {
		t.Fatalf("开机 grace 内不该测，实际调了 %d 次", len(r.calls))
	}
	// 过了 grace 就该测第一轮
	m.autoProbeTick(opt, now.Add(autoProbeStartupGrace+time.Minute), now)
	if len(r.calls) == 0 {
		t.Fatal("过了 grace 应测第一轮")
	}
}

func TestAutoProbeRespectsInterval(t *testing.T) {
	m := newTestManager(t)
	m.AttachProbeStats(newTestStats(t))
	r := &fakeResolver{}
	targets := []ProbeTarget{{ID: "custom_a", Name: "A", Script: "a.js"}}
	opt := autoProbeOpts(targets, r, 6*time.Hour, true)

	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.Local)
	m.autoProbeTick(opt, start, start.Add(-time.Hour))
	first := len(r.calls)
	if first == 0 {
		t.Fatal("第一轮应真的测了")
	}

	// 不到间隔：不动
	m.autoProbeTick(opt, start.Add(5*time.Hour), start.Add(-time.Hour))
	if len(r.calls) != first {
		t.Fatalf("没到间隔不该再测，实际调了 %d 次", len(r.calls))
	}
	// 过了间隔：再测一轮
	m.autoProbeTick(opt, start.Add(7*time.Hour), start.Add(-time.Hour))
	if len(r.calls) <= first {
		t.Fatalf("过了间隔应再测，实际仍 %d 次", len(r.calls))
	}
}

func TestAutoProbeRecordsIntoStats(t *testing.T) {
	m := newTestManager(t)
	stats := newTestStats(t)
	m.AttachProbeStats(stats)
	r := &fakeResolver{fail: map[string]error{}}
	for _, p := range ProbePlatforms {
		r.fail[p+"/bad.js"] = errors.New("上游 404")
	}
	targets := []ProbeTarget{
		{ID: "custom_ok", Name: "好的", Script: "good.js"},
		{ID: "custom_bad", Name: "坏的", Script: "bad.js"},
		{ID: "custom_empty", Name: "空脚本"}, // 没落进宿主，应被跳过
	}
	ok, fail := m.runAutoProbe(autoProbeOpts(targets, r, time.Hour, true), time.Now())
	if ok != 1 || fail != 1 {
		t.Fatalf("应 1 成功 1 失败，得到 ok=%d fail=%d", ok, fail)
	}
	scores := stats.Score(1)
	if len(scores) != 2 {
		t.Fatalf("账本里应有 2 条（空脚本不记），得到 %+v", scores)
	}
	byID := map[string]SourceScore{}
	for _, s := range scores {
		byID[s.ID] = s
	}
	if got := byID["custom_ok"]; got.OK != 1 || got.Fail != 0 {
		t.Fatalf("成功的源应记 1 次 ok，得到 %+v", got)
	}
	if got := byID["custom_bad"]; got.OK != 0 || got.Fail != 1 {
		t.Fatalf("失败的源应记 1 次 fail，得到 %+v", got)
	}
	if _, ok := byID["custom_empty"]; ok {
		t.Fatal("空脚本的源不该被记分")
	}
}

func TestAutoProbeSkipsRoundWhenHostDown(t *testing.T) {
	m := newTestManager(t)
	stats := newTestStats(t)
	m.AttachProbeStats(stats)
	r := &fakeResolver{down: true}
	targets := []ProbeTarget{
		{ID: "custom_a", Name: "A", Script: "a.js"},
		{ID: "custom_b", Name: "B", Script: "b.js"},
	}

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	ok, fail := m.runAutoProbe(autoProbeOpts(targets, r, time.Hour, true), now)
	if ok != 0 || fail != 0 {
		t.Fatalf("宿主没跑时整轮作废，得到 ok=%d fail=%d", ok, fail)
	}
	if got := stats.Score(1); len(got) != 0 {
		t.Fatalf("宿主没跑时不该记分（会把成绩单砸成 0），得到 %+v", got)
	}
	st := m.AutoProbeStatus()
	if st.LastRunAt != "" {
		t.Fatalf("跳过的这一轮不算「跑过」，得到 last_run_at=%q", st.LastRunAt)
	}
	if st.LastError == "" {
		t.Fatal("应留下跳过原因")
	}
	if len(r.calls) != 1 {
		t.Fatalf("发现宿主没跑就该立刻收手，实际调了 %d 次", len(r.calls))
	}
}

func TestAutoProbeOffDoesNothing(t *testing.T) {
	m := newTestManager(t)
	m.AttachProbeStats(newTestStats(t))
	r := &fakeResolver{}
	targets := []ProbeTarget{{ID: "custom_a", Name: "A", Script: "a.js"}}
	now := time.Now()
	m.autoProbeTick(autoProbeOpts(targets, r, time.Hour, false), now, now.Add(-time.Hour))
	if len(r.calls) != 0 {
		t.Fatalf("开关关着不该测，实际调了 %d 次", len(r.calls))
	}
}

func TestAutoProbeStatusAfterRun(t *testing.T) {
	m := newTestManager(t)
	m.AttachProbeStats(newTestStats(t))
	r := &fakeResolver{}
	targets := []ProbeTarget{{ID: "custom_a", Name: "A", Script: "a.js"}}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	m.runAutoProbe(autoProbeOpts(targets, r, time.Hour, true), now)

	st := m.AutoProbeStatus()
	if st.Running {
		t.Fatal("跑完了不该还标着 running")
	}
	if st.LastOK != 1 || st.LastFail != 0 {
		t.Fatalf("上一轮应是 1 成功 0 失败，得到 %+v", st)
	}
	if !strings.HasPrefix(st.LastRunAt, "2026-12-06 12:00") {
		t.Fatalf("last_run_at 应是这一轮的时间，得到 %q", st.LastRunAt)
	}
	// 墙钟字段在 UTC 机器上差 8 小时，界面靠毫秒时间戳还原绝对时刻。
	if st.LastRunAtMS != now.UnixMilli() {
		t.Fatalf("last_run_at_ms 应是这一轮的绝对时刻，得到 %d（want %d）", st.LastRunAtMS, now.UnixMilli())
	}
}

func TestProbeTrackCoversEveryPlatform(t *testing.T) {
	for _, p := range ProbePlatforms {
		if ProbeTrack(p)["name"] == nil {
			t.Fatalf("平台 %s 的探针曲目缺 name", p)
		}
	}
	// 未知平台回 kw 那首（与前端兜底一致）
	if ProbeTrack("nope")["songmid"] != probeTracks["kw"]["songmid"] {
		t.Fatal("未知平台应回 kw 的探针曲目")
	}
}

func TestAutoProbeConfigDefaults(t *testing.T) {
	cfg := config.AppConfig{}
	if !cfg.AutoProbeOn() {
		t.Fatal("缺省应开（用户要的就是自动测）")
	}
	if cfg.AutoProbeEvery() != 6 {
		t.Fatalf("缺省间隔应是 6 小时，得到 %d", cfg.AutoProbeEvery())
	}
	off := false
	cfg.SourceAutoProbe = &off
	if cfg.AutoProbeOn() {
		t.Fatal("显式关掉应生效")
	}
	cfg.SourceAutoProbeEvery = 999
	if cfg.AutoProbeEvery() != 24 {
		t.Fatalf("越界应夹回 24，得到 %d", cfg.AutoProbeEvery())
	}
}
