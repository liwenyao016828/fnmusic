package intercept

import (
	"reflect"
	"testing"

	"fn-lx-player/pkg/lxnode"
)

// ── 洛雪脚本按成功率自动挑前 N 个（2026-12-01 用户要求）────────────────

// lxPickHarness 造一个只关心「自动挑选」的拦截层。
func lxPickHarness(t *testing.T, names []string, auto bool, limit int) *Interceptor {
	t.Helper()
	h := newHarness(t)
	h.it.lxSourceNames = func() []string { return append([]string(nil), names...) }
	h.it.lxScriptsAuto = func() bool { return auto }
	h.it.lxScriptsLimit = func() int { return limit }
	return h.it
}

// 自动模式关着 / 没接线时，名单原样返回 —— 老行为不能因为加了新功能就变。
func TestPickLxScriptsKeepsAllWhenAutoOff(t *testing.T) {
	names := []string{"a.js", "b.js", "c.js", "d.js"}
	ic := lxPickHarness(t, names, false, 2)
	if got := ic.lxScriptNames(); !reflect.DeepEqual(got, names) {
		t.Fatalf("关掉自动挑选时应原样返回，得到 %v", got)
	}

	// 没接线（nil）= 老行为。
	h := newHarness(t)
	h.it.lxSourceNames = func() []string { return append([]string(nil), names...) }
	if got := h.it.lxScriptNames(); !reflect.DeepEqual(got, names) {
		t.Fatalf("没接线时应原样返回，得到 %v", got)
	}
}

// 名单不比上限长时不做任何裁剪（也没必要打日志）。
func TestPickLxScriptsKeepsShortList(t *testing.T) {
	names := []string{"a.js", "b.js"}
	ic := lxPickHarness(t, names, true, 8)
	if got := ic.lxScriptNames(); !reflect.DeepEqual(got, names) {
		t.Fatalf("名单短于上限时应原样返回，得到 %v", got)
	}
}

// 核心行为：按成功率取前 N，且**按用户原顺序**排回来（轮询顺序要可预期）。
func TestPickLxScriptsTakesTopByRate(t *testing.T) {
	names := []string{"a.js", "b.js", "c.js", "d.js", "e.js", "f.js"}
	ic := lxPickHarness(t, names, true, 3)
	// a/b/c 各问 4 轮交回 0 次（成功率 1/6≈0.17）；d/e/f 各问 4 轮交回 4 次（5/6≈0.83）。
	for _, s := range []string{"a.js", "b.js", "c.js"} {
		ic.lxNoteAsked([]string{s, s, s, s})
	}
	for _, s := range []string{"d.js", "e.js", "f.js"} {
		ic.lxNoteAsked([]string{s, s, s, s})
		ic.lxNoteCandidates([]lxnode.Candidate{{Script: s, URL: "http://x"}, {Script: s, URL: "http://y"}})
	}
	got := ic.lxScriptNames()
	want := []string{"d.js", "e.js", "f.js"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("应取成功率最高的三个并按原顺序返回，得到 %v", got)
	}
}

// 探索位：名单外还有从没问过的脚本时，要留一个名额给它 ——
// 否则一旦前 N 个攒了记录，新加的音源永远排不上号。
func TestPickLxScriptsReservesExplorerSlot(t *testing.T) {
	names := []string{"a.js", "b.js", "c.js", "d.js", "new.js"}
	ic := lxPickHarness(t, names, true, 3)
	for _, s := range []string{"a.js", "b.js", "c.js", "d.js"} {
		ic.lxNoteAsked([]string{s, s})
		ic.lxNoteCandidates([]lxnode.Candidate{{Script: s, URL: "http://x"}})
	}
	got := ic.lxScriptNames()
	if len(got) != 3 {
		t.Fatalf("应取 3 个，得到 %v", got)
	}
	var hasNew bool
	for _, s := range got {
		if s == "new.js" {
			hasNew = true
		}
	}
	if !hasNew {
		t.Fatalf("名单外还有没问过的脚本时应留一个探索位，得到 %v", got)
	}
	// 探索位不该挤掉用户顺序：结果仍按原顺序。
	for i := 1; i < len(got); i++ {
		if posOf(names, got[i-1]) > posOf(names, got[i]) {
			t.Fatalf("结果应按用户原顺序，得到 %v", got)
		}
	}
}

func posOf(names []string, s string) int {
	for i, n := range names {
		if n == s {
			return i
		}
	}
	return len(names)
}

// 记账本身：同一轮多条候选只算成功一轮；Unproven 不算交回；成功率按平滑公式。
func TestLxScriptAccounting(t *testing.T) {
	h := newHarness(t)
	ic := h.it

	ic.lxNoteAsked([]string{"a.js", "b.js"})
	ic.lxNoteCandidates([]lxnode.Candidate{
		{Script: "a.js", URL: "http://x"},
		{Script: "a.js", URL: "http://y"}, // 同轮第二条不该重复计数
		{Script: "b.js", Unproven: "宿主没回长度"}, // 交回了但没证明能下
	})

	snap := ic.LxScriptSnapshot()
	if len(snap) != 2 {
		t.Fatalf("应有两个脚本的记录，得到 %d 个", len(snap))
	}
	// 按成功率降序：a(2/3≈67) 在 b(1/3≈33) 前面。
	if snap[0].Script != "a.js" || snap[1].Script != "b.js" {
		t.Fatalf("应按成功率降序，得到 %v", []string{snap[0].Script, snap[1].Script})
	}
	if snap[0].Asked != 1 || snap[0].Delivered != 1 || snap[0].Rate != 66 {
		t.Fatalf("a.js 记账不对：%+v", snap[0])
	}
	if snap[1].Delivered != 0 || snap[1].Rate != 33 {
		t.Fatalf("b.js（只有 Unproven）不该算交回：%+v", snap[1])
	}
}

// 从没问过的脚本不该显示 0%（那样新音源一上来就被判死刑），而是平滑后的 50%。
func TestLxScriptRateColdStartIsHalf(t *testing.T) {
	h := newHarness(t)
	if got := h.it.lxScriptRate("nobody.js"); got != 0.5 {
		t.Fatalf("没记录时成功率应为 0.5，得到 %v", got)
	}
}

// 宿主交回一个没在名单里的脚本（老宿主不认 scripts）：要把分母补上，
// 否则成功率会算出超过 100%。
func TestLxScriptCandidatesWithoutAskDoesNotOverflow(t *testing.T) {
	h := newHarness(t)
	h.it.lxNoteCandidates([]lxnode.Candidate{{Script: "ghost.js", URL: "http://x"}})
	snap := h.it.LxScriptSnapshot()
	if len(snap) != 1 || snap[0].Rate > 100 {
		t.Fatalf("没问过就交回候选时成功率不该超 100%%：%+v", snap)
	}
}
