package backenddl

// 这一组测试盯的是「用户看得见的行为」：
//
//   - 一条源连续坏两次才冷却，一次抖动不算；
//   - 平台给的真结论（缺档 / 不可播）永远不冷却 —— 冷却它等于让下载随机失效；
//   - 冷却到点后能立刻再用，且再失败一次就重新冷却（不必重新攒两次）；
//   - 冷却按源隔离：咪咕限流不该把网易云一起停；
//   - 「此刻在用哪条源」只留一条，任务结束要清掉。

import (
	"errors"
	"testing"
	"time"
)

func newTestHealth(cool time.Duration, on bool) (*SourceHealth, *time.Time) {
	cur := time.Now()
	h := NewSourceHealth(func() (time.Duration, bool) { return cool, on })
	h.now = func() time.Time { return cur }
	return h, &cur
}

func TestSourceHealthCoolsAfterTwoTransientFails(t *testing.T) {
	h, cur := newTestHealth(60*time.Second, true)
	boom := errors.New("dial tcp 1.2.3.4:443: i/o timeout")

	h.Note("kg", boom)
	if ok, _ := h.Allow("kg"); !ok {
		t.Fatal("第一次失败不该冷却（可能只是当场抖动）")
	}

	h.Note("kg", boom)
	ok, remain := h.Allow("kg")
	if ok {
		t.Fatal("连续两次传输层失败必须冷却")
	}
	if remain <= 0 || remain > 60*time.Second {
		t.Fatalf("剩余冷却时间不合理：%v", remain)
	}
	// 按源隔离：别的源照常可用
	if ok, _ := h.Allow("wy"); !ok {
		t.Fatal("咪咕/酷狗坏了不该连累网易云")
	}
	*cur = cur.Add(61 * time.Second)
	if ok, _ := h.Allow("kg"); !ok {
		t.Fatal("冷却到点后应该放行")
	}
	// 到点后保留连击：再失败一次立刻重新冷却，不用重新攒两次
	h.Note("kg", boom)
	if ok, _ := h.Allow("kg"); ok {
		t.Fatal("冷却到点后再失败一次应立刻重新冷却")
	}
}

func TestSourceHealthIgnoresRealConclusions(t *testing.T) {
	h, _ := newTestHealth(60*time.Second, true)
	for _, msg := range []string{
		"这个版本取不到直链（kg/E8EE）：该平台没有可用的直链解析器",
		"曲目在该平台不可播放",
		"没有这一档：flac24bit",
	} {
		for i := 0; i < 5; i++ {
			h.Note("kg", errors.New(msg))
		}
	}
	if snap := h.Snapshot(); len(snap) != 0 {
		t.Fatalf("真结论不该在冷却表里留记录：%+v", snap)
	}
}

func TestSourceHealthSuccessResetsAndClearsCooling(t *testing.T) {
	h, _ := newTestHealth(60*time.Second, true)
	boom := errors.New("connection reset by peer")
	h.Note("mg", boom)
	h.Note("mg", boom)
	if ok, _ := h.Allow("mg"); ok {
		t.Fatal("应该已经在冷却")
	}
	h.Note("mg", nil)
	if ok, _ := h.Allow("mg"); !ok {
		t.Fatal("成功一次就该立刻解冷却（能下就说明源是好的）")
	}
	for _, s := range h.Snapshot() {
		if s.ID != "mg" {
			continue
		}
		if s.Fails != 0 || s.OK != 1 || s.Cooling || s.Reason != "" {
			t.Fatalf("成功后的状态不干净：%+v", s)
		}
	}
}

func TestSourceHealthCooldownCanBeDisabled(t *testing.T) {
	h, _ := newTestHealth(60*time.Second, false)
	boom := errors.New("http 503 service unavailable")
	for i := 0; i < 5; i++ {
		h.Note("kw", boom)
	}
	if ok, _ := h.Allow("kw"); !ok {
		t.Fatal("关掉冷却后不应拦截任何源")
	}
	if info := h.Cooldown(); info.Enabled {
		t.Fatalf("配置为关时 Cooldown() 应回 Enabled=false：%+v", info)
	}
	for _, s := range h.Snapshot() {
		if s.Cooling {
			t.Fatalf("关掉冷却后不该有源处于冷却：%+v", s)
		}
	}
}

func TestSourceHealthTracksSingleActiveSource(t *testing.T) {
	h, _ := newTestHealth(60*time.Second, true)
	h.SetActive("lx:wy")
	if got := h.ActiveSource(); got != "lx:wy" {
		t.Fatalf("ActiveSource = %q，期望 lx:wy", got)
	}
	h.SetActive("kg")
	if got := h.ActiveSource(); got != "kg" {
		t.Fatalf("切源后旧标记要清掉，ActiveSource = %q", got)
	}
	h.ClearActive()
	if got := h.ActiveSource(); got != "" {
		t.Fatalf("ClearActive 之后应为空，got %q", got)
	}
}

func TestSourceHealthSnapshotSortsCoolingFirst(t *testing.T) {
	h, _ := newTestHealth(60*time.Second, true)
	boom := errors.New("i/o timeout")
	h.Note("wy", nil)
	h.Note("tx", boom)
	h.Note("tx", boom)

	snap := h.Snapshot()
	if len(snap) != 2 || snap[0].ID != "tx" {
		t.Fatalf("冷却中的源要排在最前：%+v", snap)
	}
	if !snap[0].Cooling || snap[0].RemainMs <= 0 || snap[0].Reason == "" {
		t.Fatalf("冷却条目缺 RemainMs / Reason：%+v", snap[0])
	}
}

// 冷却时长来自配置回调，改配置后立刻生效（设置页改完不用重启）。
func TestSourceHealthCooldownFollowsConfig(t *testing.T) {
	cur := time.Now()
	cool := 60 * time.Second
	h := NewSourceHealth(func() (time.Duration, bool) { return cool, true })
	h.now = func() time.Time { return cur }

	cool = 150 * time.Second
	if info := h.Cooldown(); !info.Enabled || info.Seconds != 150 {
		t.Fatalf("Cooldown() = %+v，期望 150 秒", info)
	}

	boom := errors.New("timeout")
	h.Note("bq", boom)
	h.Note("bq", boom)
	_, remain := h.Allow("bq")
	if remain < 149*time.Second {
		t.Fatalf("冷却时长应跟随配置（≥149s），got %v", remain)
	}
}