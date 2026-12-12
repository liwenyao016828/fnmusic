package sources

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// ── 每日测速统计（2026-12-02 用户：每天每小时测试一次，记录每天成功率最高的 5 个，
// 增加梯度位置排序，每日自动启动前 5 个音源，每日排序）────────────────────────
//
// 为什么记账在服务端而不是浏览器本地：
//  1. 每日重排要能在没人开浏览器的时候发生（浏览器关着 → 本地记录不在，也没人重排）；
//  2. `source_probe_history` 只留最近 10 条明细，是给「小长条」用的，算不出「今天成功率」；
//  3. 多端打开同一个曲率时，几台设备测的是同一批音源 —— 账面应该合成一本。
//
// 明细按「天」分桶，只留最近 probeKeepDays 天：一天一个桶，桶里每源两列计数。
// 体积上限是「源数 × 14 × 两个整数」，比按次存明细小两个数量级，不值得再压缩。

const probeKeepDays = 14

// SourceScore 是某个音源在一段天数窗口内的成绩单。
// Rate 是**平滑后**的成功率（0–100）：`(ok+1)/(ok+fail+2)`。
// 平滑的理由：只测过一次就成功不该立刻顶到 100% 把老牌音源挤下去，
// 一次失败也不该直接归零 —— 冷启动值 50，样本越多越接近真实值。
type SourceScore struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	OK      int    `json:"ok"`
	Fail    int    `json:"fail"`
	Samples int    `json:"samples"`
	Rate    int    `json:"rate"`
	Rank    int    `json:"rank"`
	// Days 成绩单覆盖的天数窗口（1 = 只看今天）。
	Days int `json:"days"`
	// Total* 包含当前日期桶和已经归档的累计成绩。
	// 窗口内的 ok/fail 只说明「今天测得怎么样」，累计才说明「这个源一贯靠不靠谱」——
	// 两个都摆出来，才不会被一天的手气带偏（2026-12-11 用户：要 x/y 累计次数）。
	TotalOK      int `json:"total_ok"`
	TotalFail    int `json:"total_fail"`
	TotalSamples int `json:"total_samples"`
	TotalRate    int `json:"total_rate"`
	// LastDay 这个源最近一次有记录的服务端日期（今天没测时前端靠它说明「上次什么时候测的」）。
	LastDay string `json:"last_day,omitempty"`
	// Trail 是这个源逐日的取样，给前端画走势用（按日期升序）。
	Trail []ProbeTrailPoint `json:"trail,omitempty"`
}

// ProbeTrailPoint 是某个源在一天的成绩（画走势用）。
type ProbeTrailPoint struct {
	Date string `json:"date"`
	OK   int    `json:"ok"`
	Fail int    `json:"fail"`
}

// ProbeDayTotal 是全账本某一天的总成绩（画整体成功率用）。
type ProbeDayTotal struct {
	Date    string `json:"date"`
	OK      int    `json:"ok"`
	Fail    int    `json:"fail"`
	Samples int    `json:"samples"`
	Sources int    `json:"sources"`
	Rate    int    `json:"rate"`
}

// probeReport 是一次成绩单查询的全部结果：窗口排名 + 全账累计 + 逐日总量。
type probeReport struct {
	Scores    []SourceScore
	LatestDay string
	Days      []ProbeDayTotal
	FirstDay  string
	LastDay   string
	TotalOK   int
	TotalFail int
}

type probeItem struct {
	ID   string `json:"id"`
	OK   int    `json:"ok"`
	Fail int    `json:"fail"`
}

type probeDay struct {
	Date  string      `json:"date"`
	Items []probeItem `json:"items"`
}

type probeFile struct {
	Days     []probeDay           `json:"days"`
	Archived map[string]probeItem `json:"archived,omitempty"`
	LastAuto *autoProbeRound      `json:"last_auto,omitempty"`
}

type autoProbeResult struct {
	day string
	id  string
	ok  bool
}

// ProbeStats 是每日测速账本。并发安全；写盘做了节流（见 maybeSaveLocked）。
type ProbeStats struct {
	path string

	mu      sync.Mutex
	data    probeFile
	savedAt time.Time
	dirty   bool
}

// LoadProbeStats 读账本。文件不存在 / 坏了都当成空账本 —— 这只是统计，
// 不能因为一个坏 JSON 让整个音源页加载不出来。
func LoadProbeStats(path string) *ProbeStats {
	p := &ProbeStats{path: path}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[SOURCES] 测速账本读取失败（按空账本处理）：%v", err)
		}
		return p
	}
	var f probeFile
	if err := json.Unmarshal(raw, &f); err != nil {
		log.Printf("[SOURCES] 测速账本解析失败（按空账本处理）：%v", err)
		return p
	}
	p.data = f
	return p
}

func dayKey(t time.Time) string { return t.Local().Format("2006-01-02") }

// Record 记一次探测结果。id 为空直接忽略（没有 id 的成绩单没有意义）。
func (p *ProbeStats) Record(id string, ok bool) {
	p.RecordCounts(id, boolToInt(ok), boolToInt(!ok))
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// RecordCounts 记一批计数（前端可能把一轮里同源的多次结果合并上报）。
func (p *ProbeStats) RecordCounts(id string, ok, fail int) {
	if p == nil {
		return
	}
	id = trimSpaceASCII(id)
	if id == "" || (ok <= 0 && fail <= 0) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.recordLocked(dayKey(time.Now()), id, ok, fail)
	p.maybeSaveLocked()
}

// recordAutoRound 同时写入完整轮次与日桶，宿主中途停掉时不会留下半轮样本。
func (p *ProbeStats) recordAutoRound(round autoProbeRound, results []autoProbeResult) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, result := range results {
		p.recordLocked(result.day, result.id, boolToInt(result.ok), boolToInt(!result.ok))
	}
	p.data.LastAuto = &round
	if p.path != "" {
		p.saveLocked()
	}
}

func (p *ProbeStats) lastAutoRound() autoProbeRound {
	if p == nil {
		return autoProbeRound{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.data.LastAuto == nil {
		return autoProbeRound{}
	}
	return *p.data.LastAuto
}

func (p *ProbeStats) recordLocked(date, id string, ok, fail int) {
	idx := -1
	for i := range p.data.Days {
		if p.data.Days[i].Date == date {
			idx = i
			break
		}
	}
	if idx < 0 {
		p.data.Days = append(p.data.Days, probeDay{Date: date})
		idx = len(p.data.Days) - 1
	}
	day := &p.data.Days[idx]
	for i := range day.Items {
		if day.Items[i].ID == id {
			day.Items[i].OK += ok
			day.Items[i].Fail += fail
			p.dirty = true
			return
		}
	}
	day.Items = append(day.Items, probeItem{ID: id, OK: ok, Fail: fail})
	p.dirty = true
}

// maybeSaveLocked 节流写盘：一秒内的一串上报合成一次写。
// 账本丢了最多影响一天的排名，不值得每条上报都 fsync 一次。
func (p *ProbeStats) maybeSaveLocked() {
	if !p.dirty || p.path == "" {
		return
	}
	if time.Since(p.savedAt) < time.Second {
		return
	}
	p.saveLocked()
}

func (p *ProbeStats) saveLocked() {
	p.trimLocked()
	raw, err := json.MarshalIndent(p.data, "", "  ")
	if err != nil {
		log.Printf("[SOURCES] 测速账本编码失败：%v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		log.Printf("[SOURCES] 测速账本目录创建失败：%v", err)
		return
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		log.Printf("[SOURCES] 测速账本写入失败：%v", err)
		return
	}
	if err := os.Rename(tmp, p.path); err != nil {
		log.Printf("[SOURCES] 测速账本替换失败：%v", err)
		_ = os.Remove(tmp)
		return
	}
	p.dirty = false
	p.savedAt = time.Now()
}

// Flush 立即落盘（进程退出前用；正常运行时靠节流写）。
func (p *ProbeStats) Flush() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dirty {
		p.saveLocked()
	}
}

func (p *ProbeStats) trimLocked() {
	if len(p.data.Days) <= probeKeepDays {
		return
	}
	sort.Slice(p.data.Days, func(i, j int) bool { return p.data.Days[i].Date < p.data.Days[j].Date })
	cutoff := len(p.data.Days) - probeKeepDays
	if p.data.Archived == nil {
		p.data.Archived = make(map[string]probeItem)
	}
	for _, day := range p.data.Days[:cutoff] {
		for _, item := range day.Items {
			archived := p.data.Archived[item.ID]
			archived.OK += item.OK
			archived.Fail += item.Fail
			p.data.Archived[item.ID] = archived
		}
	}
	p.data.Days = append([]probeDay(nil), p.data.Days[cutoff:]...)
}

// windowLocked 取最近 days 天（按日期字符串倒序取前 days 个桶）。
// 天数不足时有多少算多少 —— 刚装上的第一天不该显示「没有数据」。
func (p *ProbeStats) windowLocked(days int) []probeDay {
	if days <= 0 {
		days = 1
	}
	if days > probeKeepDays {
		days = probeKeepDays
	}
	all := append([]probeDay(nil), p.data.Days...)
	sort.Slice(all, func(i, j int) bool { return all[i].Date > all[j].Date })
	if len(all) > days {
		all = all[:days]
	}
	return all
}

// Score 返回最近 days 天的成绩单，已按排名排好（Rate desc → Samples desc → ID asc）。
// 只出现**有样本**的音源：没测过的源不该凭空占一个名次。
func (p *ProbeStats) Score(days int) []SourceScore {
	scores, _ := p.scoreWindow(days)
	return scores
}

func (p *ProbeStats) scoreWindow(days int) ([]SourceScore, string) {
	rep := p.report(days)
	return rep.Scores, rep.LatestDay
}

// report 一次算齐三样东西：窗口排名、全账累计、逐日总量。
// 三者必须同一把锁里算，否则「今日」和「累计」可能来自只落盘了一半的账本。
func (p *ProbeStats) report(days int) probeReport {
	if p == nil {
		return probeReport{Scores: []SourceScore{}}
	}
	p.mu.Lock()
	win := p.windowLocked(days)
	latestDay := ""
	if len(win) > 0 {
		latestDay = win[0].Date
	}
	sums := map[string]probeItem{}
	for _, d := range win {
		for _, it := range d.Items {
			cur := sums[it.ID]
			cur.ID = it.ID
			cur.OK += it.OK
			cur.Fail += it.Fail
			sums[it.ID] = cur
		}
	}
	// 累计合并归档计数和逐日明细，走势只使用逐日明细。
	all := append([]probeDay(nil), p.data.Days...)
	sort.Slice(all, func(i, j int) bool { return all[i].Date < all[j].Date })
	totals := map[string]*SourceScore{}
	trail := map[string][]ProbeTrailPoint{}
	rep := probeReport{}
	for id, archived := range p.data.Archived {
		totals[id] = &SourceScore{ID: id, TotalOK: archived.OK, TotalFail: archived.Fail}
		rep.TotalOK += archived.OK
		rep.TotalFail += archived.Fail
	}
	for _, d := range all {
		dayTotal := ProbeDayTotal{Date: d.Date}
		for _, it := range d.Items {
			if it.OK+it.Fail <= 0 {
				continue
			}
			cur, ok := totals[it.ID]
			if !ok {
				cur = &SourceScore{ID: it.ID}
				totals[it.ID] = cur
			}
			cur.TotalOK += it.OK
			cur.TotalFail += it.Fail
			trail[it.ID] = append(trail[it.ID], ProbeTrailPoint{Date: d.Date, OK: it.OK, Fail: it.Fail})
			dayTotal.OK += it.OK
			dayTotal.Fail += it.Fail
			dayTotal.Sources++
		}
		if dayTotal.OK+dayTotal.Fail > 0 {
			dayTotal.Samples = dayTotal.OK + dayTotal.Fail
			dayTotal.Rate = smoothedRate(dayTotal.OK, dayTotal.Fail)
			rep.Days = append(rep.Days, dayTotal)
			rep.TotalOK += dayTotal.OK
			rep.TotalFail += dayTotal.Fail
			if rep.FirstDay == "" {
				rep.FirstDay = d.Date
			}
			rep.LastDay = d.Date
		}
	}
	p.mu.Unlock()

	// 成绩单要覆盖「所有测过的音源」，不能只剩窗口内有记录的那几个
	// （2026-12-11 用户：「只要测过速的音源都加入成绩单」）。
	// 今天没测的源 Samples=0，前端显示「今天未测」，但累计 x/y 照常给。
	ids := make([]string, 0, len(sums)+len(totals))
	seen := make(map[string]bool, len(sums)+len(totals))
	for id := range sums {
		if seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	for id, t := range totals {
		if seen[id] || t.TotalOK+t.TotalFail <= 0 {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	sort.Strings(ids) // 进排序前的稳定顺序，避免 map 遍历导致名次抖动

	out := make([]SourceScore, 0, len(ids))
	for _, id := range ids {
		it := sums[id]
		sc := SourceScore{
			ID:      id,
			OK:      it.OK,
			Fail:    it.Fail,
			Samples: it.OK + it.Fail,
			Days:    days,
		}
		if sc.Samples > 0 {
			sc.Rate = smoothedRate(it.OK, it.Fail)
		}
		if t, ok := totals[id]; ok {
			sc.TotalOK = t.TotalOK
			sc.TotalFail = t.TotalFail
			sc.TotalSamples = t.TotalOK + t.TotalFail
			sc.TotalRate = smoothedRate(t.TotalOK, t.TotalFail)
			sc.Trail = trail[id]
			if n := len(sc.Trail); n > 0 {
				sc.LastDay = sc.Trail[n-1].Date
			}
		}
		out = append(out, sc)
	}
	// 窗口内有样本的排前面并按本期成功率排；今天没测的排后面，按累计成功率排。
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Samples > 0) != (b.Samples > 0) {
			return a.Samples > 0
		}
		if a.Samples > 0 {
			if a.Rate != b.Rate {
				return a.Rate > b.Rate
			}
			if a.Samples != b.Samples {
				return a.Samples > b.Samples
			}
			return a.ID < b.ID
		}
		if a.TotalRate != b.TotalRate {
			return a.TotalRate > b.TotalRate
		}
		if a.TotalSamples != b.TotalSamples {
			return a.TotalSamples > b.TotalSamples
		}
		return a.ID < b.ID
	})
	for i := range out {
		out[i].Rank = i + 1
	}
	rep.Scores = out
	rep.LatestDay = latestDay
	return rep
}

// smoothedRate = (ok+1)/(ok+fail+2)，四舍五入到 0–100 的整数。
func smoothedRate(ok, fail int) int {
	if ok < 0 {
		ok = 0
	}
	if fail < 0 {
		fail = 0
	}
	return int(float64(ok+1)/float64(ok+fail+2)*100 + 0.5)
}

// TopIDs 取最近 days 天成功率最高的前 n 个 id（只含有样本的源）。
func (p *ProbeStats) TopIDs(days, n int) []string {
	scores := p.Score(days)
	if n <= 0 || len(scores) == 0 {
		return nil
	}
	if n > len(scores) {
		n = len(scores)
	}
	out := make([]string, 0, n)
	for _, s := range scores {
		// 只给「窗口内真的测过」的源排队：今天没测的源虽然也在成绩单里，
		// 但拿它的历史成绩去抢 4 点重排的名额并不合适（2026-12-11）。
		if s.Samples <= 0 {
			continue
		}
		out = append(out, s.ID)
		if len(out) >= n {
			break
		}
	}
	return out
}

// trimSpaceASCII 只去首尾空白。放这里是为了避免为一行 strings.TrimSpace 再引一个包。
func trimSpaceASCII(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}
