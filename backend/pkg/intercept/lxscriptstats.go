package intercept

import (
	"sort"
	"strings"
	"time"

	"fn-lx-player/pkg/lxnode"
)

// 洛雪音源脚本的成功率记账（2026-12-01 用户：「我有很多音源，这 5 个是固定的吗？
// 优化为成功率最高的 5-8 个」）。
//
// # 为什么按脚本记
//
// 宿主每次轮询会**挨个问名单里的每个脚本**，回来的候选里带 `Script`（见
// lxnode.Candidate）—— 于是「问了几次、交回几条」这件事只有这一侧知道：
// 宿主的失败应答只给一段拼好的文本（`describeLxFailure`），拿不到逐脚本结构。
// 按脚本记账，就能把「老是交不出东西的脚本」排到后面，不必等用户自己数。
//
// # 为什么只在内存里
//
// 这是**当前网络与当前季节下**的表现，换个网络就该重新观察；而且这些数字不值得
// 写盘（重启后重新累积，冷启动有平滑兜底）。与平台级冷却（lxhealth.go）是两件事：
// 那个记的是「这个站现在被限流了」，这个是「这个脚本平时交不交得出东西」。
type lxScriptStat struct {
	Asked     int       // 被问过几轮
	Delivered int       // 交回候选的轮数（同一轮多条候选只算一次）
	Unproven  int       // 交回了但没能证明能下（candidate.Unproven 非空）
	LastAsk   time.Time // 最后一次被问
	LastOK    time.Time // 最后一次交回候选
}

// LxScriptInfo 是给接口层 / 设置页看的只读快照。
type LxScriptInfo struct {
	Script    string `json:"script"`    // 脚本文件名，如 `全豆要.js`
	Asked     int    `json:"asked"`     // 被问过几轮
	Delivered int    `json:"delivered"` // 交回候选的轮数
	// Rate 是**平滑后**的成功率百分比（0–100）：(Delivered+1)/(Asked+2)。
	// 平滑的意义：从没问过的脚本显示 50，而不是 0 —— 否则新加的音源一上来
	// 就被排到最后，永远拿不到机会。
	Rate   int   `json:"rate"`
	LastOK int64 `json:"last_ok"` // unix 秒；0 = 从没交回过
}

// lxScriptRate 取某个脚本的平滑成功率（0–1）。没记录 = 0.5。
func (i *Interceptor) lxScriptRate(script string) float64 {
	i.lxStatMu.Lock()
	defer i.lxStatMu.Unlock()
	st := i.lxStats[script]
	if st == nil {
		return 0.5
	}
	return float64(st.Delivered+1) / float64(st.Asked+2)
}

// lxNoteAsked 记「这一轮问了这些脚本」。在真正发请求**之前**记：
// 中途超时/取消的脚本也该算被问过，否则老是拖到超时的脚本永远不会被记账。
func (i *Interceptor) lxNoteAsked(scripts []string) {
	if i == nil || len(scripts) == 0 {
		return
	}
	now := time.Now()
	i.lxStatMu.Lock()
	defer i.lxStatMu.Unlock()
	if i.lxStats == nil {
		i.lxStats = make(map[string]*lxScriptStat, len(scripts))
	}
	for _, s := range scripts {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		st := i.lxStats[s]
		if st == nil {
			st = &lxScriptStat{}
			i.lxStats[s] = st
		}
		st.Asked++
		st.LastAsk = now
	}
}

// lxNoteCandidates 记「这一轮这些脚本交回了东西」。按 Script 去重：
// 一个脚本在同一轮里给三条候选，也只算成功一轮。
func (i *Interceptor) lxNoteCandidates(cands []lxnode.Candidate) {
	if i == nil || len(cands) == 0 {
		return
	}
	now := time.Now()
	i.lxStatMu.Lock()
	defer i.lxStatMu.Unlock()
	if i.lxStats == nil {
		i.lxStats = make(map[string]*lxScriptStat, len(cands))
	}
	seen := make(map[string]bool, len(cands))
	for _, c := range cands {
		s := strings.TrimSpace(c.Script)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		st := i.lxStats[s]
		if st == nil {
			// 没问过就交回候选（老宿主不认 scripts、或脚本自己冒出来）：
			// 记一次「被问」把分母补上，否则成功率会超过 100%。
			st = &lxScriptStat{Asked: 1, LastAsk: now}
			i.lxStats[s] = st
		}
		if strings.TrimSpace(c.Unproven) != "" {
			st.Unproven++
			continue
		}
		st.Delivered++
		st.LastOK = now
	}
}

// lxScriptsAutoOn 判断要不要自动挑（nil = 没接这条线 → 保持老行为，全部照问）。
func (i *Interceptor) lxScriptsAutoOn() bool {
	return i != nil && i.lxScriptsAuto != nil && i.lxScriptsAuto()
}

// lxScriptsLimitN 取「自动模式下最多问几个」，缺省 8、上限 16。
func (i *Interceptor) lxScriptsLimitN() int {
	n := 0
	if i != nil && i.lxScriptsLimit != nil {
		n = i.lxScriptsLimit()
	}
	if n <= 0 {
		n = 8
	}
	if n > 16 {
		n = 16
	}
	return n
}

// pickLxScripts 把「用户勾选的全部脚本」收成「这一轮实际要问的脚本」。
//
// 规则：
//   - 自动模式关着、或名单不比上限长 → 原样返回（顺序不动）。
//   - 否则按**平滑成功率**降序取前 N；并列时问得少的优先。
//   - 额外留一个探索位：如果名单外还有**从没问过**的脚本，就把最后一个名额给它。
//     没有这条，一旦前 8 个都攒了记录，新加的音源就永远排不上号 —— 用户「有很多
//     音源」时这正是他最想避免的。
//   - 最后按**用户原顺序**排回来：轮询顺序保持可预期，日志里也看得懂。
func (i *Interceptor) pickLxScripts(names []string) []string {
	if len(names) <= 1 || !i.lxScriptsAutoOn() {
		return names
	}
	limit := i.lxScriptsLimitN()
	if len(names) <= limit {
		return names
	}

	type scored struct {
		name  string
		rate  float64
		asked int
		pos   int
	}
	all := make([]scored, 0, len(names))
	for pos, n := range names {
		i.lxStatMu.Lock()
		asked := 0
		if st := i.lxStats[n]; st != nil {
			asked = st.Asked
		}
		i.lxStatMu.Unlock()
		all = append(all, scored{name: n, rate: i.lxScriptRate(n), asked: asked, pos: pos})
	}
	sort.SliceStable(all, func(a, b int) bool {
		if all[a].rate != all[b].rate {
			return all[a].rate > all[b].rate
		}
		if all[a].asked != all[b].asked {
			return all[a].asked < all[b].asked
		}
		return all[a].pos < all[b].pos
	})

	keep := limit
	// 探索位：从「没被选中的人」里找一个从没问过的（问得最少的那个）。
	var explorer *scored
	if keep >= 2 {
		for k := keep; k < len(all); k++ {
			if all[k].asked == 0 {
				explorer = &all[k]
				break
			}
		}
		if explorer != nil {
			keep--
		}
	}

	picked := make([]scored, 0, limit)
	picked = append(picked, all[:keep]...)
	if explorer != nil {
		picked = append(picked, *explorer)
	}
	sort.SliceStable(picked, func(a, b int) bool { return picked[a].pos < picked[b].pos })

	out := make([]string, 0, len(picked))
	for _, p := range picked {
		out = append(out, p.name)
	}

	// 只在结果集变化时打一行，避免每次取链都刷日志。
	key := strings.Join(out, "\x00")
	i.lxStatMu.Lock()
	changed := i.lxPickKey != key
	if changed {
		i.lxPickKey = key
	}
	i.lxStatMu.Unlock()
	if changed {
		i.logf("[INTERCEPT] 洛雪音源自动挑选：从 %d 个里取 %d 个（%s）",
			len(names), len(out), strings.Join(shortLxNames(out), " → "))
	}
	return out
}

// shortLxNames 去掉 `.js` 后缀，日志与界面都用它。
func shortLxNames(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, strings.TrimSuffix(n, ".js"))
	}
	return out
}

// LxScriptSnapshot 给接口层/设置页用。没有记录时返回空切片（不是 nil，便于 JSON）。
func (i *Interceptor) LxScriptSnapshot() []LxScriptInfo {
	out := []LxScriptInfo{}
	if i == nil {
		return out
	}
	i.lxStatMu.Lock()
	defer i.lxStatMu.Unlock()
	for name, st := range i.lxStats {
		if st == nil {
			continue
		}
		var lastOK int64
		if !st.LastOK.IsZero() {
			lastOK = st.LastOK.Unix()
		}
		out = append(out, LxScriptInfo{
			Script:    name,
			Asked:     st.Asked,
			Delivered: st.Delivered,
			Rate:      int(float64(st.Delivered+1) / float64(st.Asked+2) * 100),
			LastOK:    lastOK,
		})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Rate != out[b].Rate {
			return out[a].Rate > out[b].Rate
		}
		if out[a].Delivered != out[b].Delivered {
			return out[a].Delivered > out[b].Delivered
		}
		return out[a].Script < out[b].Script
	})
	return out
}
