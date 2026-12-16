package sources

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"fn-lx-player/pkg/lxnode"
)

// ── 服务端自动测速（2026-12-06 用户：「前面说的自动测试，后段不能测试吗？
// 页面不可能一直挂着啊」）──────────────────────────────────────────
//
// v2.41.0 的测速是**浏览器**测的：SourceManager 挂上后每小时巡检一轮，结果
// POST 回 /api/sources/probe/report。可那套定时器活在页面里 —— 用户关掉标签页
// 就一起停了。于是账本停在最后一次开页那天，成绩单天天是同一批数字，而每天 4 点的
// 重排还在读那个旧桶：算出来的前 5 名永远等于当前启用池，日志里就是
// 「前 5 名与当前启用池一致，不写盘」，池子永远不动。
//
// 这里把同一件事搬到服务端：洛雪宿主本来就跑在本进程里（pkg/lxnode，sidecar 子进程），
// 取链完全不需要浏览器。每 AutoProbeEvery 小时按脚本逐个源取一次链，成功/失败记进
// 同一本账（ProbeStats），成绩单与每日重排从此不再依赖「有人开着页面」。
//
// 三个刻意的克制：
//  1. **只探不判死** —— 一轮失败只记一次 fail，不做熔断、不删源；
//  2. **宿主没跑就整轮跳过** —— 宿主关着时每条都会失败，记进去等于自己把成绩单砸了；
//  3. **开机先等一会儿** —— 宿主刚起时脚本还没 init 完，这时候测全是假失败。

const (
	// autoProbeSourceTimeout 单个源一轮测速的总时限（跨平台重试共用这一个预算）。
	autoProbeSourceTimeout = 20 * time.Second
	// autoProbeStartupGrace 开机后先等一会儿再测第一轮。
	autoProbeStartupGrace = 2 * time.Minute
	// autoProbeTick 是**检查**间隔，不是测速间隔：真正的间隔由配置（小时）决定，
	// 用 1 分钟粒度是为了「用户刚改了间隔/刚开机」能尽快跟上，不必等一个大 Ticker。
	autoProbeTick = time.Minute
)

// ProbePlatforms 依次尝试的平台。先用 kw（与前端 probeSource 的缺省平台一致，
// 保证新旧样本可比），失败再换 tx / wy / kg —— 有些脚本只声明了某一个平台，
// 只按 kw 判会把「只支持 wy」的源常年误判成 0 分。
var ProbePlatforms = []string{"kw", "tx", "wy", "kg"}

// probeTracks 是各平台的固定探针曲目，与前端 frontend/src/engine/lx-runtime.js
// 的 PROBE_TRACKS 同一批 —— 两边探的是同一首歌，成绩才可比。
//
// 为什么不随便找一首：探针曲目要是**长期存在**的（随便一首热歌下架了，
// 所有源一起变成「失败」，那是曲目的问题不是源的问题）。
var probeTracks = map[string]map[string]any{
	"kw": {"name": "测试", "singer": "测试", "songmid": "228908", "songId": "228908"},
	"wy": {"name": "小半", "singer": "陈粒", "songmid": "421423806", "songId": "421423806"},
	"tx": {"name": "晴天", "singer": "周杰伦", "songmid": "0039MnYb0qxYhV", "songId": "0039MnYb0qxYhV"},
	"kg": {"name": "测试", "singer": "测试", "songmid": "EEDBDCB8E3A9453390DBF897FEBB629", "hash": "EEDBDCB8E3A9453390DBF897FEBB629"},
}

// ProbeTrack 取某平台的探针曲目（未知平台回 kw 的那首，与前端兜底一致）。
func ProbeTrack(platform string) map[string]any {
	if t, ok := probeTracks[strings.ToLower(strings.TrimSpace(platform))]; ok {
		return t
	}
	return probeTracks["kw"]
}

// ProbeTarget 是一个待测的源。Script 是**宿主里的文件名**（AssignScriptFiles 的结论），
// 不是源的名字 —— 宿主只认文件名，同名源会被追加 id 尾号。
type ProbeTarget struct {
	ID     string
	Name   string
	Script string
}

// LxResolver 是测速需要的唯一外部能力（*lxnode.Manager 满足它）。
// 抽成接口是为了测试能塞一个假的，不必真起 sidecar。
type LxResolver interface {
	ResolveCandidates(ctx context.Context, source string, info map[string]any, quality string, scripts []string) ([]lxnode.Candidate, error)
}

// AutoProbeOptions 是自动测速的全部外部依赖。
type AutoProbeOptions struct {
	Enabled  func() bool
	Every    func() time.Duration
	Targets  func() []ProbeTarget
	Resolver LxResolver
	// Now 留空用 time.Now（测试里注入固定时间）。
	Now func() time.Time
}

type autoProbeRound struct {
	At   time.Time `json:"at"`
	OK   int       `json:"ok"`
	Fail int       `json:"fail"`
}

// AutoProbeStatus 是给界面看的一轮结果（GET /api/sources/probe/stats 的 auto 字段）。
type AutoProbeStatus struct {
	Running     bool   `json:"running"`
	LastRunAt   string `json:"last_run_at,omitempty"`
	LastRunAtMS int64  `json:"last_run_at_ms,omitempty"` // Unix milliseconds
	LastSkipped bool   `json:"last_skipped,omitempty"`
	LastOK      int    `json:"last_ok"`
	LastFail    int    `json:"last_fail"`
	LastError   string `json:"last_error,omitempty"`
	EveryHours  int    `json:"every_hours,omitempty"`
}

// StartAutoProbe 起后台循环，返回停止函数。
func (m *Manager) StartAutoProbe(opt AutoProbeOptions) (stop func()) {
	now := opt.Now
	if now == nil {
		now = time.Now
	}
	done := make(chan struct{})
	// 留一份给夜间重排：到点后先用这套依赖跑一轮全源测速，再按新成绩选前 N 个。
	m.probeMu.Lock()
	m.autoOpt = &opt
	m.probeMu.Unlock()
	go func() {
		t := time.NewTicker(autoProbeTick)
		defer t.Stop()
		startedAt := now()
		// 先查一次：进程在开机 grace 之后才起来（比如被 systemd 重启）时，
		// 下一分钟就该轮到，不必等满一个间隔。
		m.autoProbeTick(opt, now(), startedAt)
		for {
			select {
			case <-done:
				return
			case <-t.C:
				m.autoProbeTick(opt, now(), startedAt)
			}
		}
	}()
	return func() {
		close(done)
		m.probeMu.Lock()
		m.autoOpt = nil
		m.probeMu.Unlock()
	}
}

// RunAutoProbeOnce 立刻跑一轮自动测速（与 Scheduler 共用同一把 probing 锁）。
//
// 给每日重排用：4 点先测一遍所有源，再按当天成绩换池。正在跑的一轮不会被打断，
// 这种情况下直接返回 0,0 —— 重排照常按账本里已有的样本进行，不会卡在锁上。
func (m *Manager) RunAutoProbeOnce(now time.Time) (ok, fail int) {
	m.probeMu.Lock()
	opt := m.autoOpt
	m.probeMu.Unlock()
	if opt == nil || opt.Enabled == nil || !opt.Enabled() || opt.Resolver == nil || opt.Targets == nil {
		return 0, 0
	}
	return m.runAutoProbe(*opt, now)
}

func (m *Manager) autoProbeTick(opt AutoProbeOptions, now, startedAt time.Time) {
	if opt.Enabled == nil || !opt.Enabled() {
		return
	}
	if opt.Resolver == nil || opt.Targets == nil {
		return
	}
	every := 6 * time.Hour
	if opt.Every != nil {
		if d := opt.Every(); d > 0 {
			every = d
		}
	}

	m.probeMu.Lock()
	busy := m.probing
	last := m.lastProbeAt
	m.probeMu.Unlock()
	if busy {
		return // 上一轮还没跑完（源多、有超时的时候确实会跨过 tick）
	}
	if last.IsZero() {
		if now.Sub(startedAt) < autoProbeStartupGrace {
			return
		}
	} else if now.Sub(last) < every {
		return
	}
	m.runAutoProbe(opt, now)
}

// runAutoProbe 跑一轮：逐源取链，结果记进账本。返回成功/失败数。
func (m *Manager) runAutoProbe(opt AutoProbeOptions, now time.Time) (ok, fail int) {
	m.probeMu.Lock()
	if m.probing {
		m.probeMu.Unlock()
		return 0, 0
	}
	m.probing = true
	m.probeMu.Unlock()

	started := time.Now()
	targets := opt.Targets()
	stats := m.probeStats()
	hostDown := false
	lastErr := ""
	var results []autoProbeResult

	for _, t := range targets {
		if strings.TrimSpace(t.ID) == "" || strings.TrimSpace(t.Script) == "" {
			continue // 空正文的源根本没落进宿主，探它只会得到「脚本不存在」
		}
		ctx, cancel := context.WithTimeout(context.Background(), autoProbeSourceTimeout)
		err := probeTarget(ctx, opt.Resolver, t.Script)
		cancel()
		if err != nil && errors.Is(err, lxnode.ErrNotRunning) {
			// 宿主没在跑：这一轮的全部结果都不算数，立刻收手。
			hostDown = true
			lastErr = err.Error()
			break
		}
		if err != nil {
			fail++
			if lastErr == "" {
				lastErr = err.Error()
			}
			log.Printf("[SOURCES] 自动测速失败：%s（%s）", probeLabel(t), err)
		} else {
			ok++
		}
		results = append(results, autoProbeResult{day: dayKey(time.Now()), id: strings.TrimSpace(t.ID), ok: err == nil})
	}

	round := autoProbeRound{At: now, OK: ok, Fail: fail}
	if !hostDown && len(results) > 0 {
		stats.recordAutoRound(round, results)
	}

	m.probeMu.Lock()
	m.probing = false
	m.lastProbeErr = lastErr
	m.lastProbeSkipped = hostDown
	if !hostDown {
		m.lastProbeAt = now
		if len(results) > 0 {
			m.lastProbe = round
		}
	}
	m.probeMu.Unlock()

	if hostDown {
		log.Printf("[SOURCES] 自动测速跳过本轮：洛雪宿主没在跑（%s）", lastErr)
		return 0, 0
	}
	if ok+fail > 0 {
		log.Printf("[SOURCES] 自动测速完成：%d 个源，成功 %d，失败 %d，耗时 %s",
			ok+fail, ok, fail, time.Since(started).Round(time.Second))
	}
	return ok, fail
}

// probeTarget 按 ProbePlatforms 的顺序探一个源，任一平台拿到候选就算成功。
//
// 失败时回**第一个**平台的错误：那是「最该能用的那个平台为什么不行」，
// 比最后一个平台的错误更有诊断价值。
func probeTarget(ctx context.Context, r LxResolver, script string) error {
	var firstErr error
	for _, p := range ProbePlatforms {
		if ctx.Err() != nil {
			break
		}
		cands, err := r.ResolveCandidates(ctx, p, ProbeTrack(p), "128k", []string{script})
		if err == nil && len(cands) > 0 {
			return nil
		}
		if err == nil {
			err = errors.New("宿主没有交回任何候选")
		}
		if errors.Is(err, lxnode.ErrNotRunning) {
			return err // 宿主没跑，换平台也一样
		}
		if firstErr == nil {
			firstErr = fmt.Errorf("%s：%w", p, err)
		}
	}
	if firstErr == nil {
		firstErr = errors.New("测速超时")
	}
	return firstErr
}

func probeLabel(t ProbeTarget) string {
	if name := strings.TrimSpace(t.Name); name != "" {
		return name
	}
	return t.Script
}

// AutoProbeStatus 回上一轮的现场（界面用来显示「服务端最近一次测速」）。
func (m *Manager) AutoProbeStatus() AutoProbeStatus {
	m.probeMu.Lock()
	defer m.probeMu.Unlock()
	round := m.lastProbe
	if round.At.IsZero() {
		round = m.probeStats().lastAutoRound()
	}
	st := AutoProbeStatus{
		Running:     m.probing,
		LastSkipped: m.lastProbeSkipped,
		LastOK:      round.OK,
		LastFail:    round.Fail,
		LastError:   m.lastProbeErr,
	}
	if !round.At.IsZero() {
		st.LastRunAt = round.At.Format("2006-01-02 15:04:05")
		st.LastRunAtMS = round.At.UnixMilli()
	}
	return st
}
