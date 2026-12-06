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
	Days []probeDay `json:"days"`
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
	p.data.Days = append([]probeDay(nil), p.data.Days[len(p.data.Days)-probeKeepDays:]...)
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
	if p == nil {
		return []SourceScore{}
	}
	p.mu.Lock()
	win := p.windowLocked(days)
	p.mu.Unlock()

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
	out := make([]SourceScore, 0, len(sums))
	for _, it := range sums {
		if it.OK+it.Fail <= 0 {
			continue
		}
		out = append(out, SourceScore{
			ID:      it.ID,
			OK:      it.OK,
			Fail:    it.Fail,
			Samples: it.OK + it.Fail,
			Rate:    smoothedRate(it.OK, it.Fail),
			Days:    days,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rate != out[j].Rate {
			return out[i].Rate > out[j].Rate
		}
		if out[i].Samples != out[j].Samples {
			return out[i].Samples > out[j].Samples
		}
		return out[i].ID < out[j].ID
	})
	for i := range out {
		out[i].Rank = i + 1
	}
	return out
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
	for _, s := range scores[:n] {
		out = append(out, s.ID)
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
