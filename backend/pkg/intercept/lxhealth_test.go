package intercept

import (
	"context"
	"errors"
	"testing"
	"time"

	"fn-lx-player/pkg/lxnode"
	"fn-lx-player/pkg/online"
)

// ── 洛雪取音的按源冷却（见 lxhealth.go）──────────────────────────────────
//
// 这一组钉的是**隔离**：一个源被上游限流时，只该熔它自己。
// 参考实现（fnmusic-ext）翻过的车正是「咪咕按出口 IP 限流 → 全局熔断 600s →
// 用户看到五个平台一起挂」，所以这里对「别的源不受影响」有单独的断言。

func lxCoolTestInterceptor() *Interceptor {
	return &Interceptor{logf: func(string, ...any) {}}
}

// expireLxCool 把冷却截止时间拨到过去，模拟「冷却到点了」。
func expireLxCool(i *Interceptor, src string) {
	i.lxCoolMu.Lock()
	defer i.lxCoolMu.Unlock()
	if st := i.lxCools[src]; st != nil {
		st.until = time.Now().Add(-time.Second)
	}
}

func TestLxCoolTripsAfterTwoTransientFailures(t *testing.T) {
	i := lxCoolTestInterceptor()

	if _, ok := i.lxCoolRemaining("tx"); !ok {
		t.Fatal("没有失败记录时就该放行")
	}
	i.lxCoolNote("tx", context.DeadlineExceeded)
	if _, ok := i.lxCoolRemaining("tx"); !ok {
		t.Fatal("只失败一次不该冷却（当场抖动很常见）")
	}
	i.lxCoolNote("tx", context.DeadlineExceeded)
	remain, ok := i.lxCoolRemaining("tx")
	if ok {
		t.Fatal("连续两次传输层失败后应当冷却")
	}
	if remain <= 0 || remain > lxCoolBase {
		t.Fatalf("首次冷却应在 (0, %s] 内，实际 %s", lxCoolBase, remain)
	}

	// 关键断言：按源隔离。
	if _, ok := i.lxCoolRemaining("kg"); !ok {
		t.Fatal("一个源冷却时，别的源必须照常放行")
	}
}

func TestLxCoolIgnoresRealConclusions(t *testing.T) {
	i := lxCoolTestInterceptor()
	// 脚本说「这首不可播 / 找不到直链」是真结论：既不加罚，也不该清零重来。
	for n := 0; n < 5; n++ {
		i.lxCoolNote("wy", online.ErrNotPlayable)
	}
	if _, ok := i.lxCoolRemaining("wy"); !ok {
		t.Fatal("「这条歌不行」不该把整个源关掉")
	}
	if snap := i.LxCoolSnapshot(); len(snap) != 0 {
		t.Fatalf("真结论不该留下冷却记录，实际 %+v", snap)
	}
}

func TestLxCoolIgnoresHostDownAndCancel(t *testing.T) {
	i := lxCoolTestInterceptor()

	// 宿主没起是全局环境问题：各源会一起失败，按源记等于让它们同时冷却，
	// 宿主恢复后还要白等一轮。
	for n := 0; n < 5; n++ {
		i.lxCoolNote("wy", lxnode.ErrNotRunning)
	}
	if _, ok := i.lxCoolRemaining("wy"); !ok {
		t.Fatal("宿主没起不该冷却某个源")
	}

	// 调用方取消（用户关页面 / 切歌）不是源的问题。
	for n := 0; n < 5; n++ {
		i.lxCoolNote("wy", context.Canceled)
	}
	if _, ok := i.lxCoolRemaining("wy"); !ok {
		t.Fatal("调用方取消不该冷却源")
	}
}

func TestLxCoolSuccessResets(t *testing.T) {
	i := lxCoolTestInterceptor()
	i.lxCoolNote("wy", context.DeadlineExceeded)
	i.lxCoolNote("wy", nil) // 成功一次
	i.lxCoolNote("wy", context.DeadlineExceeded)
	if _, ok := i.lxCoolRemaining("wy"); !ok {
		t.Fatal("中间成功过就该从零开始计数，不该被一次抖动关掉")
	}
}

func TestLxCoolSecondOpeningIsLonger(t *testing.T) {
	i := lxCoolTestInterceptor()

	trip := func() time.Duration {
		i.lxCoolNote("kg", context.DeadlineExceeded)
		i.lxCoolNote("kg", context.DeadlineExceeded)
		remain, ok := i.lxCoolRemaining("kg")
		if ok {
			t.Fatal("两次传输层失败后应当冷却")
		}
		return remain
	}

	first := trip()
	expireLxCool(i, "kg")
	second := trip()
	if second <= first {
		t.Fatalf("第二次冷却应当更长（翻倍），第一次 %s，第二次 %s", first, second)
	}

	// 反复熔断也不该超过上限。
	for n := 0; n < 8; n++ {
		expireLxCool(i, "kg")
		trip()
	}
	remain, _ := i.lxCoolRemaining("kg")
	if remain > lxCoolMax {
		t.Fatalf("冷却时长封顶 %s，实际 %s", lxCoolMax, remain)
	}
}

func TestLxCoolErrIsTransientForPool(t *testing.T) {
	// 冷却期内必须报 ErrTransient：池据此**不写负缓存**，否则一次限流会让
	// 这首歌被记住「不可播」5 分钟，用户重试多少次都没用。
	err := lxCoolErr("wy", 30*time.Second)
	if !errors.Is(err, online.ErrTransient) {
		t.Fatalf("冷却错误应当是 ErrTransient 的包装，实际 %v", err)
	}
	if errors.Is(err, online.ErrNotPlayable) {
		t.Fatal("冷却错误不该被认成 ErrNotPlayable")
	}
}

func TestLxCoolSnapshotSortedAndReportsRemain(t *testing.T) {
	i := lxCoolTestInterceptor()
	for _, src := range []string{"kw", "kg", "wy"} {
		i.lxCoolNote(src, context.DeadlineExceeded)
		i.lxCoolNote(src, context.DeadlineExceeded)
	}
	snap := i.LxCoolSnapshot()
	if len(snap) != 3 {
		t.Fatalf("应有三条冷却记录，实际 %d：%+v", len(snap), snap)
	}
	want := []string{"kg", "kw", "wy"}
	for n, s := range snap {
		if s.Source != want[n] {
			t.Fatalf("快照应按源名排序，期望 %v，实际 %+v", want, snap)
		}
		if s.RemainMs <= 0 {
			t.Fatalf("%s 应报剩余时间，实际 %+v", s.Source, s)
		}
		if s.Fails != lxCoolAfter {
			t.Fatalf("%s 应记 %d 次失败，实际 %d", s.Source, lxCoolAfter, s.Fails)
		}
	}
}
