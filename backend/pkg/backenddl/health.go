package backenddl

// 音源健康度与冷却。
//
// 2026-11-26 用户：「冷却时间：页面中增加冷却时间展示；增加冷却设置。」以及
// 「音源页面：增加展示当前处于冷却状态的音源（哪些源在冷却,冷却时间,当前下载
// 使用的源）」。
//
// 为什么单独做一份，而不是复用 pkg/intercept 的洛雪冷却：那一份管的是**服务端
// 洛雪宿主**（脚本取链），而下载队列这边要管的是**平台直链解析器 + 外挂池**，
// 两边的失败语义、生命周期、消费方都不一样。这里只关心一件事：
//
//	某个源（wy / tx / kg / kw / mg / lx:xx）连续取音失败 → 暂时跳过它。
//
// 三条硬约定（都是踩过的坑，别改）：
//
//  1. **按源冷却，不按渠道**。咪咕按出口 IP 限流时，如果冷却整条「外挂池」渠道，
//     另外几个源明明好好的也一起被停 —— fnmusic-ext 有过全局熔断 600s 的事故。
//  2. **只记传输层的问题**。403/超时/连接被重置/限流这类是「这条源现在不好用」；
//     而「平台没有这一档」「曲目不可播放」是脚本/平台给的真结论，冷却它只会
//     让用户觉得下载随机失效。见 looksTransient。
//  3. **连续两次才算**。一次失败可能只是当场抖动（CDN 单点抽风很常见），
//     立刻冷却会让「重试一下就好了」的歌变成要等一分钟。
//
// 冷却时长由配置决定（config.SourceCooldownSeconds，0=默认 60s，负数=关闭）。

import (
	"sort"
	"strings"
	"sync"
	"time"
)

// sourceCoolStrikes 是「连续失败几次开始冷却」的门槛。
const sourceCoolStrikes = 2

// SourceStatus 是某个音源此刻的状态（给 /api/download/backend/status 用）。
//
// ID 是原始源标识（wy / tx / kg / kw / mg / bq / bi / lx:wy…）；中文名在前端
// 用自己那份 platformName 映射，后端不重复维护一份会被翻译漂移的字典。
type SourceStatus struct {
	ID       string `json:"id"`
	Cooling  bool   `json:"cooling"`
	RemainMs int64  `json:"remain_ms,omitempty"`
	Fails    int    `json:"fails,omitempty"`
	OK       int    `json:"ok,omitempty"`
	Reason   string `json:"reason,omitempty"`
	// Active 表示「此刻正在用这条源下载」。队列是串行的，所以最多一条为真。
	Active bool `json:"active,omitempty"`
}

type sourceStat struct {
	fails  int
	ok     int
	until  time.Time
	why    string
	lastAt time.Time
	// lastOK 记录上一次尝试的成败，用来算「连续」——成功一次就把连击清零。
	lastOK bool
	active bool
}

// SourceHealth 是音源冷却表。零值不可用，请用 NewSourceHealth。
type SourceHealth struct {
	mu sync.Mutex
	// cooldown 返回当前生效的冷却时长与开关。做成回调是为了「设置页改完立刻生效」，
	// 而不是在构造时拍一个死值。
	cooldown func() (time.Duration, bool)
	stats    map[string]*sourceStat
	now      func() time.Time
}

// NewSourceHealth 建一张冷却表。cooldown 可 nil（= 默认 60 秒，永远开）。
func NewSourceHealth(cooldown func() (time.Duration, bool)) *SourceHealth {
	return &SourceHealth{
		cooldown: cooldown,
		stats:    make(map[string]*sourceStat),
		now:      time.Now,
	}
}

func (h *SourceHealth) cooldownFor() (time.Duration, bool) {
	if h == nil {
		return 0, false
	}
	if h.cooldown == nil {
		return 60 * time.Second, true
	}
	return h.cooldown()
}

func normSource(src string) string {
	return strings.ToLower(strings.TrimSpace(src))
}

// Allow 报告这条源现在能不能用；不能用时一并返回还要等多久。
func (h *SourceHealth) Allow(src string) (bool, time.Duration) {
	if h == nil {
		return true, 0
	}
	src = normSource(src)
	if src == "" {
		return true, 0
	}
	_, on := h.cooldownFor()
	if !on {
		return true, 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.stats[src]
	if st == nil || st.until.IsZero() {
		return true, 0
	}
	now := h.now()
	if !now.Before(st.until) {
		// 到点：清掉冷却窗口，但**保留 fails**。
		// 清零的话「限流 → 到点 → 立刻又失败」会永远停在 60 秒一轮；
		// 保留连击，则到点后再失败一次就立刻重新冷却，等于按轮次退避。
		st.until = time.Time{}
		return true, 0
	}
	return false, st.until.Sub(now)
}

// Note 记录一次尝试结果。err == nil 表示这条源这次取音成功。
func (h *SourceHealth) Note(src string, err error) {
	if h == nil {
		return
	}
	src = normSource(src)
	if src == "" {
		return
	}
	dur, on := h.cooldownFor()
	now := h.now()
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.stats[src]
	if err != nil && !looksTransient(err) {
		// 真结论（缺档 / 不可播）既不计罚也不建记录 —— 冷却表只收「源此刻不好用」。
		// 早退在这里而不是建完记录再 return：否则界面会多出一堆 Cooling=false、
		// Fails=0 的空条目，看起来像「这些源被检查过但没问题」，实际什么都没发生。
		if st != nil {
			st.lastAt = now
			st.lastOK = false
		}
		return
	}
	if st == nil {
		st = &sourceStat{}
		h.stats[src] = st
	}
	st.lastAt = now
	if err == nil {
		// 成功：连击清零、冷却立刻解除 —— 能下就说明这条源是好的。
		st.fails = 0
		st.ok++
		st.lastOK = true
		st.until = time.Time{}
		st.why = ""
		return
	}
	st.lastOK = false
	st.fails++
	st.why = shortSourceReason(err)
	if !on {
		return
	}
	if st.fails < sourceCoolStrikes {
		return
	}
	st.until = now.Add(dur)
}

// looksTransient 判断这个错误是不是「这条源现在不好用」。
//
// 只认传输层信号。命中越多误判越少的关键是**别把真结论算进来**：
// 「这个版本取不到直链（该平台没有可用的直链解析器）」「曲目在该平台不可播放」
// 都属于答案，不是故障。
func looksTransient(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, bad := range []string{
		"该平台没有可用的直链解析器", "不可播放", "没有这一档", "不支持的音质",
		"no resolver", "not playable",
	} {
		if strings.Contains(msg, bad) {
			return false
		}
	}
	for _, sig := range []string{
		"timeout", "超时", "deadline exceeded", "context deadline",
		"connection refused", "connection reset", "broken pipe", "unexpected eof",
		"i/o timeout", "no such host", "dial tcp", "tls handshake",
		"http 429", "http 502", "http 503", "http 504",
		"限流", "频繁", "too many requests", "service unavailable", "bad gateway",
		"下载请求失败", "读取响应失败", "下载中断", "下载不完整",
	} {
		if strings.Contains(msg, sig) {
			return true
		}
	}
	return false
}

// shortSourceReason 把错误压成一句能放进 tooltip 的话（冷却原因会被反复显示）。
func shortSourceReason(err error) string {
	msg := strings.TrimSpace(err.Error())
	msg = strings.ReplaceAll(msg, "\n", " ")
	if i := strings.Index(msg, "；"); i > 0 && i < 60 {
		msg = msg[:i]
	}
	if r := []rune(msg); len(r) > 80 {
		msg = string(r[:80]) + "…"
	}
	return msg
}

// SetActive 标记「这条任务正在用这个源下载」（队列串行，同时只有一条）。
func (h *SourceHealth) SetActive(src string) {
	if h == nil {
		return
	}
	src = normSource(src)
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, st := range h.stats {
		st.active = false
	}
	if src == "" {
		return
	}
	st := h.stats[src]
	if st == nil {
		st = &sourceStat{}
		h.stats[src] = st
	}
	st.active = true
}

// ClearActive 清掉「正在使用」标记（一条任务结束后调用）。
func (h *SourceHealth) ClearActive() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, st := range h.stats {
		st.active = false
	}
}

// ActiveSource 返回此刻正在用于下载的源（没有则空串）。
func (h *SourceHealth) ActiveSource() string {
	if h == nil {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, st := range h.stats {
		if st.active {
			return id
		}
	}
	return ""
}

// Snapshot 给出全部源的当前状态（冷却中的在前，其余按名字排）。
func (h *SourceHealth) Snapshot() []SourceStatus {
	if h == nil {
		return []SourceStatus{}
	}
	_, on := h.cooldownFor()
	now := h.now()
	h.mu.Lock()
	out := make([]SourceStatus, 0, len(h.stats))
	for id, st := range h.stats {
		item := SourceStatus{
			ID:      id,
			Fails:   st.fails,
			OK:      st.ok,
			Reason:  st.why,
			Active:  st.active,
			Cooling: false,
		}
		if on && !st.until.IsZero() && now.Before(st.until) {
			item.Cooling = true
			item.RemainMs = st.until.Sub(now).Milliseconds()
			if item.RemainMs <= 0 {
				item.RemainMs = 1
			}
		}
		out = append(out, item)
	}
	h.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cooling != out[j].Cooling {
			return out[i].Cooling
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// CooldownInfo 给设置页/文档用：当前生效的冷却时长与开关。
type CooldownInfo struct {
	Enabled bool  `json:"enabled"`
	Seconds int64 `json:"seconds"`
}

// Cooldown 返回当前生效的冷却配置。
func (h *SourceHealth) Cooldown() CooldownInfo {
	dur, on := h.cooldownFor()
	if !on {
		return CooldownInfo{Enabled: false}
	}
	return CooldownInfo{Enabled: true, Seconds: int64(dur / time.Second)}
}
