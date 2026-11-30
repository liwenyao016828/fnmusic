package intercept

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"fn-lx-player/pkg/lxnode"
	"fn-lx-player/pkg/online"
)

// 洛雪取音的**按源冷却**（不是全局熔断）。
//
// # 为什么需要
//
// 洛雪宿主的 /resolve 会按用户排的顺序逐个脚本去要直链，每个脚本最多 8s。
// 某个源被上游按出口 IP 限流时，每一次取链都要把这一圈跑完才失败：候选多的
// 时候一条歌就是几十秒，整批下载就像卡死。而这里的失败是**环境问题**，不是
// 「这首歌不可播」—— 我们已经在 lxErrorForPool 里把它归成 ErrTransient（不进
// 池的负缓存），但仍然会一条一条地重新撞上去。
//
// # 为什么按源、不做全局
//
// 参照 haonanren118/fnos_music_ext 的一次真实事故：咪咕按出口 IP 限流触发了
// **全局**熔断，五个平台一起熔 600s，用户看到的是「所有音源都挂了」。它们的
// 修法正是「按平台独立熔断 + 只把传输层故障计入」。这里照同一个口径：
//
//   - 键是洛雪源（`wy` / `tx` / `kg` / `mg`…），一个源被限流不影响其它源，
//     也不影响曲目自己平台的解析器（网易/QQ 那条路照常）。
//   - 只有**传输层**失败计入（超时、连接被拒/重置、宿主不可用之外的环境错误）；
//     脚本明确说「无版权 / 需要 VIP / 找不到直链」是**真结论**，不计入，
//     否则一次正常的不命中就会把源关掉。
//   - 冷却期内直接返回 ErrTransient（池不缓存），不做无效重试；到点自动放开。
//
// # 为什么不是「按脚本」冷却
//
// 宿主的 200 应答只给候选（含 `script`），拿不到「每个脚本为什么不行」；
// 失败应答里的 `tried` 才有逐脚本原因，而且只是拼接后的一段文本（见
// lxnode.Resolve 的 describeLxFailure）。要按脚本冷却就得改宿主协议，让它
// 在成功应答里也回 tried —— 那属于另一件事，不在这里硬凑。脚本级的「这次
// 哪个脚本没给」已经在 pickLxCandidate 里体现（排序时优先 proven 的候选）。

const (
	// lxCoolAfter 连续几次传输层失败才冷却。
	//
	// 取 2：一次失败可能只是当场抖动（脚本换源、CDN 边缘节点），两次连着失败
	// 才是「这个源现在不通」。阈值放高会把 8s×N 的等待白跑很多轮。
	lxCoolAfter = 2
	// lxCoolBase 第一次冷却时长；之后每次翻倍，封顶 lxCoolMax。
	lxCoolBase = 30 * time.Second
	lxCoolMax  = 5 * time.Minute
)

// lxCoolState 是某一个洛雪源的冷却状态。
type lxCoolState struct {
	fails int       // 连续传输层失败次数（成功或非传输层失败会清零/不动）
	until time.Time // 冷却截止时间；零值 = 没在冷却
	why   string    // 最后一次失败原因（只留短文本，给日志和报错用）
	at    time.Time // 最后一次失败时间
	opens int       // 已经被熔断过几次（用来算翻倍）
}

// lxCoolRemaining 返回「这个源还要冷却多久」。ok=false 表示现在不能取链。
//
// src 为空或没有记录时一律放行。
func (i *Interceptor) lxCoolRemaining(src string) (time.Duration, bool) {
	src = strings.TrimSpace(src)
	if i == nil || src == "" {
		return 0, true
	}
	i.lxCoolMu.Lock()
	defer i.lxCoolMu.Unlock()
	st := i.lxCools[src]
	if st == nil || st.until.IsZero() {
		return 0, true
	}
	if remain := time.Until(st.until); remain > 0 {
		return remain, false
	}
	// 冷却到点：清掉 until，但保留 fails/opens —— 下次再失败要接着翻倍，
	// 否则「限流 → 冷却结束 → 立刻又失败」会永远停在 30s 一轮。
	st.until = time.Time{}
	return 0, true
}

// lxCoolNote 记录一次取链的结果。只有传输层失败会推进冷却。
//
// ctx 被调用方取消（用户关页面、切换歌）不算这个源的问题，直接忽略。
func (i *Interceptor) lxCoolNote(src string, err error) {
	src = strings.TrimSpace(src)
	if i == nil || src == "" {
		return
	}
	i.lxCoolMu.Lock()

	if err == nil {
		// 成功：整条记录归零 —— 源是好的，之前攒的翻倍不该继续罚它。
		if st := i.lxCools[src]; st != nil {
			st.fails, st.opens, st.until, st.why = 0, 0, time.Time{}, ""
		}
		i.lxCoolMu.Unlock()
		return
	}
	if errors.Is(err, context.Canceled) {
		i.lxCoolMu.Unlock()
		return
	}
	// 宿主没起是全局环境问题（node 崩了、刚重启还在加载）。各个源都会一样失败，
	// 按源记下来只会得到「所有源同时冷却」，而宿主恢复后还要白等一轮。
	if errors.Is(err, lxnode.ErrNotRunning) {
		i.lxCoolMu.Unlock()
		return
	}
	if !lxErrorIsTransient(err) {
		// 脚本给的是真结论（无版权 / 需要 VIP / 找不到直链）：
		// 既不加罚，也不清零 —— 这条歌不行不代表源不健康。
		i.lxCoolMu.Unlock()
		return
	}

	// 到这一步才是传输层失败，这时才值得为它建一条记录（真结论不该在快照里留痕）。
	if i.lxCools == nil {
		i.lxCools = map[string]*lxCoolState{}
	}
	st := i.lxCools[src]
	if st == nil {
		st = &lxCoolState{}
		i.lxCools[src] = st
	}

	st.fails++
	st.why = trimLxCoolReason(err.Error())
	st.at = time.Now()
	tripped := false
	if st.fails >= lxCoolAfter {
		st.opens++
		wait := lxCoolBase
		for n := 1; n < st.opens && wait < lxCoolMax; n++ {
			wait *= 2
		}
		if wait > lxCoolMax {
			wait = lxCoolMax
		}
		st.until = st.at.Add(wait)
		tripped = true
	}
	fails, why, wait := st.fails, st.why, time.Until(st.until)
	i.lxCoolMu.Unlock()

	if tripped {
		i.logf("[INTERCEPT] 洛雪源 %s 连续 %d 次取链失败，冷却 %s 再试：%s",
			src, fails, wait.Round(time.Second), why)
	}
}

// trimLxCoolReason 把失败原因压成一句短的（日志与报错里用）。
//
// 宿主失败文本形如 `宿主没有交回任何候选（a.js → 超时；b.js → 502 bad gateway）`，
// 太长会把日志刷得很难读；这里只留头 120 个字符。
func trimLxCoolReason(msg string) string {
	msg = strings.TrimSpace(strings.ReplaceAll(msg, "\n", " "))
	if r := []rune(msg); len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return msg
}

// lxCoolErr 生成冷却期内的错误。用 ErrTransient 包裹：池据此不写负缓存。
func lxCoolErr(src string, remain time.Duration) error {
	secs := remain.Round(time.Second)
	if secs < time.Second {
		secs = time.Second
	}
	return fmt.Errorf("%w：洛雪源 %s 刚才连续取链失败，%s 后再试", online.ErrTransient, src, secs)
}

// LxCoolInfo 是某一源冷却状态的对外快照（排障用：谁在冷却、还剩多久）。
//
// 只导出必要字段，别把内部结构漏出去。
type LxCoolInfo struct {
	Source   string    `json:"source"`
	Fails    int       `json:"fails"`
	Openings int       `json:"openings"`
	RemainMs int64     `json:"remain_ms,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	LastAt   time.Time `json:"last_at,omitempty"`
}

// LxCoolSnapshot 给接口层/日志用。没有记录时返回空切片（不是 nil，便于 JSON 输出）。
func (i *Interceptor) LxCoolSnapshot() []LxCoolInfo {
	if i == nil {
		return []LxCoolInfo{}
	}
	i.lxCoolMu.Lock()
	defer i.lxCoolMu.Unlock()
	out := make([]LxCoolInfo, 0, len(i.lxCools))
	for src, st := range i.lxCools {
		if st == nil {
			continue
		}
		info := LxCoolInfo{
			Source:   src,
			Fails:    st.fails,
			Openings: st.opens,
			Reason:   st.why,
			LastAt:   st.at,
		}
		if remain := time.Until(st.until); remain > 0 {
			info.RemainMs = remain.Milliseconds()
		}
		out = append(out, info)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Source < out[b].Source })
	return out
}
