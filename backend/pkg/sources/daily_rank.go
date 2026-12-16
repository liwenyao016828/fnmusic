package sources

import (
	"log"
	"strings"
	"time"
)

// ── 每日重排（2026-12-02 用户：记录每天成功率最高的 5 个…每日自动启动前 5 个音源，
// 每日排序）────────────────────────────────────────────────
//
// 门槛设得很低，只做一件事：到了配置的小时，把启用池按「最近 N 天成功率」重写一遍，
// 顺序即取链优先级（池是有序的，见 HandleSetActive 的注释）。
//
// 三个刻意不给的能力：
//  1. **不删用户的选择** —— 只重排启用池，源本身一条不删；
//  2. **没样本时不动手** —— 当天一条测速都没有就保持原样，不在样本为零时把池清空；
//  3. **不覆盖「今天已经重排过」** —— 进程重启不会在同一个日期里再来一次。

// DailyRankOptions 是每日重排的全部外部依赖，都是读取器（配置那侧兜缺省值），
// Now 留空用 time.Now，测试里注入固定时间。
type DailyRankOptions struct {
	Enabled func() bool
	TopN    func() int
	Hour    func() int
	Days    func() int
	Now     func() time.Time
	// BeforeRank 在写池之前跑（main.go 里接的是「立刻测一遍所有源」）。
	// 留空时只按账本里已有的成绩重排，老调用方不受影响。
	BeforeRank func()
}

func (m *Manager) nowFn(opt DailyRankOptions) func() time.Time {
	if opt.Now != nil {
		return opt.Now
	}
	return time.Now
}

// StartDailyRank 起一个每分钟检查一次的后台循环，返回停止函数。
func (m *Manager) StartDailyRank(opt DailyRankOptions) (stop func()) {
	done := make(chan struct{})
	now := m.nowFn(opt)

	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		// 先查一次：进程在配置小时之后才起来的话，当天仍该补做一次。
		m.dailyRankTick(opt, now())
		for {
			select {
			case <-done:
				return
			case <-t.C:
				m.dailyRankTick(opt, now())
			}
		}
	}()
	return func() { close(done) }
}

func (m *Manager) dailyRankTick(opt DailyRankOptions, now time.Time) {
	if opt.Enabled == nil || !opt.Enabled() {
		return
	}
	hour := 4
	if opt.Hour != nil {
		if h := opt.Hour(); h >= 0 && h <= 23 {
			hour = h
		}
	}
	if now.Hour() != hour {
		return
	}
	today := dayKey(now)

	m.rankMu.Lock()
	ranToday := m.lastRankDay == today
	m.rankMu.Unlock()
	if ranToday {
		return
	}
	if opt.BeforeRank != nil {
		// 先拿到当天所有源的成绩再排名；这一步可能要几分钟（逐源取链），
		// 跑在 StartDailyRank 的后台 goroutine 里，不占 HTTP 请求。
		opt.BeforeRank()
	}
	m.applyDailyRank(opt, today)
}

// applyDailyRank 按最近 days 天的成功率重写启用池。返回是否真的改了池。
func (m *Manager) applyDailyRank(opt DailyRankOptions, today string) bool {
	// 先落一天标记：即使下面因为「没样本」跳过，也不要在同一分钟里反复重试。
	m.rankMu.Lock()
	m.lastRankDay = today
	stats := m.stats
	m.rankMu.Unlock()

	if stats == nil {
		return false
	}
	n := 5
	if opt.TopN != nil {
		if v := opt.TopN(); v > 0 {
			n = v
		}
	}
	days := 1
	if opt.Days != nil {
		if v := opt.Days(); v > 0 {
			days = v
		}
	}

	cfg := m.cfgMgr.Get()
	known := map[string]bool{}
	for _, cs := range cfg.CustomSources {
		known[cs.ID] = true
	}
	top := stats.TopIDs(days, n)
	ids := make([]string, 0, len(top))
	for _, id := range top {
		if known[id] {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		log.Printf("[SOURCES] 每日重排：最近 %d 天还没有测速样本，启用池保持原样（%d 个）", days, len(cfg.ActiveIDs()))
		return false
	}
	if sameIDList(cfg.ActiveIDs(), ids) {
		log.Printf("[SOURCES] 每日重排：前 %d 名与当前启用池一致（%s），不写盘", len(ids), strings.Join(ids, " > "))
		return false
	}

	before := cfg.ActiveIDs()
	cfg.SetActiveIDs(ids)
	if err := m.cfgMgr.Update(cfg); err != nil {
		log.Printf("[SOURCES] 每日重排写盘失败（本次改动未生效）：%v", err)
		return false
	}
	log.Printf("[SOURCES] 每日重排：按最近 %d 天成功率启用前 %d 个，%s → %s",
		days, len(ids), joinOrNone(before), strings.Join(ids, " > "))
	return true
}

func joinOrNone(ids []string) string {
	if len(ids) == 0 {
		return "（空）"
	}
	return strings.Join(ids, " > ")
}

// AttachProbeStats 接上测速账本（main.go 里 LoadProbeStats 之后调用）。
func (m *Manager) AttachProbeStats(p *ProbeStats) {
	m.rankMu.Lock()
	m.stats = p
	m.rankMu.Unlock()
}

// probeStats 取账本（可能为 nil：没接线时所有统计接口都回空账）。
func (m *Manager) probeStats() *ProbeStats {
	m.rankMu.Lock()
	defer m.rankMu.Unlock()
	return m.stats
}
