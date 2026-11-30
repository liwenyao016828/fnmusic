package intercept

import (
	"testing"
	"time"
)

// ── 每日推荐预构建（见 daily_prebuild.go）────────────────────────────────

func prebuildTestInterceptor(hour int) *Interceptor {
	i := &Interceptor{logf: func(string, ...any) {}}
	i.dailyPrebuildEnabled = func() bool { return true }
	i.dailyPrebuildHourFn = func() int { return hour }
	return i
}

func TestNoteDailyUserCapsAndEvictsOldest(t *testing.T) {
	i := prebuildTestInterceptor(5)

	// 塞满，最后一个最「新」。
	for n := 0; n < dailyUserLimit; n++ {
		i.noteDailyUser(string(rune('a' + n)))
	}
	// 把第一个改成「很久以前来过」——它该被淘汰。
	i.dailyUsersMu.Lock()
	i.dailyUsers["a"] = time.Now().Add(-48 * time.Hour)
	i.dailyUsersMu.Unlock()

	i.noteDailyUser("zz")
	i.dailyUsersMu.Lock()
	_, keptOld := i.dailyUsers["a"]
	size := len(i.dailyUsers)
	i.dailyUsersMu.Unlock()

	if keptOld {
		t.Fatal("表满时应淘汰最久没来的那个")
	}
	if size != dailyUserLimit {
		t.Fatalf("表大小应恒为 %d，实际 %d", dailyUserLimit, size)
	}
}

func TestNoteDailyUserIgnoresEmpty(t *testing.T) {
	i := prebuildTestInterceptor(5)
	i.noteDailyUser("")
	i.noteDailyUser("   ")
	if got := len(i.dailyPrebuildUsers(0)); got != 0 {
		t.Fatalf("空标识（没有凭据）不该进表，实际 %d 条", got)
	}
}

func TestDailyPrebuildUsersOrderedByRecency(t *testing.T) {
	i := prebuildTestInterceptor(5)
	base := time.Now()
	seed := []struct {
		user string
		at   time.Time
	}{
		{"old", base.Add(-3 * time.Hour)},
		{"new", base.Add(-1 * time.Minute)},
		{"mid", base.Add(-30 * time.Minute)},
	}
	i.dailyUsersMu.Lock()
	i.dailyUsers = map[string]time.Time{}
	for _, s := range seed {
		i.dailyUsers[s.user] = s.at
	}
	i.dailyUsersMu.Unlock()

	got := i.dailyPrebuildUsers(2)
	if len(got) != 2 {
		t.Fatalf("应只返回 2 个，实际 %v", got)
	}
	if got[0] != "new" || got[1] != "mid" {
		t.Fatalf("应按最近来访倒序并截断，实际 %v", got)
	}
}

func TestNextDailyPrebuildAt(t *testing.T) {
	i := prebuildTestInterceptor(5)
	loc := time.Local

	// 凌晨 2 点问 → 今天 5 点。
	early := time.Date(2026, 11, 25, 2, 0, 0, 0, loc)
	next := i.nextDailyPrebuildAt(early)
	if want := time.Date(2026, 11, 25, 5, 0, 0, 0, loc); !next.Equal(want) {
		t.Fatalf("凌晨应先排今天 5 点，期望 %s，实际 %s", want, next)
	}

	// 上午 9 点问 → 明天 5 点。
	late := time.Date(2026, 11, 25, 9, 0, 0, 0, loc)
	next = i.nextDailyPrebuildAt(late)
	if want := time.Date(2026, 11, 26, 5, 0, 0, 0, loc); !next.Equal(want) {
		t.Fatalf("过点后应排明天 5 点，期望 %s，实际 %s", want, next)
	}

	// 正好 5 点整 → 明天（严格晚于 now，避免启动瞬间重复跑）。
	exact := time.Date(2026, 11, 25, 5, 0, 0, 0, loc)
	next = i.nextDailyPrebuildAt(exact)
	if want := time.Date(2026, 11, 26, 5, 0, 0, 0, loc); !next.Equal(want) {
		t.Fatalf("正好到点应排明天，期望 %s，实际 %s", want, next)
	}
}

func TestDailyPrebuildHourFallsBackToDefault(t *testing.T) {
	i := &Interceptor{logf: func(string, ...any) {}}
	if got := i.dailyPrebuildHour(); got != vDailyPrebuildDefaultHour {
		t.Fatalf("没注入时应用默认钟点 %d，实际 %d", vDailyPrebuildDefaultHour, got)
	}
	// 越界值不该被当真（配置里手改出来的 99 会让定时器算到很远）。
	i.dailyPrebuildHourFn = func() int { return 99 }
	if got := i.dailyPrebuildHour(); got != vDailyPrebuildDefaultHour {
		t.Fatalf("越界钟点应回落默认值，实际 %d", got)
	}
	i.dailyPrebuildHourFn = func() int { return 22 }
	if got := i.dailyPrebuildHour(); got != 22 {
		t.Fatalf("正常钟点应被采用，实际 %d", got)
	}
}

func TestDailyPrebuildCaughtUp(t *testing.T) {
	i := prebuildTestInterceptor(5)
	i.noteDailyUser("someone")

	// 还没到点：不需要补做（今天那次会正常触发）。
	before := time.Date(2026, 11, 25, 3, 0, 0, 0, time.Local)
	if i.dailyPrebuildCaughtUp(before) {
		t.Fatal("没到点不该判成「需要补做」")
	}

	// 过了点、缓存里也没有今天这一份 → 需要补做。
	after := time.Date(2026, 11, 25, 9, 0, 0, 0, time.Local)
	if !i.dailyPrebuildCaughtUp(after) {
		t.Fatal("过了点且缓存为空，应当补做")
	}

	// 算过一份之后就不再补做。
	i.vCacheStore(vDailyGUID(after, "someone"), vPlaylist{Name: "每日推荐", Tracks: nil})
	// 注意：空曲目仍算「没算出来」（预构建不写空歌单），所以这里仍应为 true。
	if !i.dailyPrebuildCaughtUp(after) {
		t.Fatal("空曲目等于没算出来，应当仍判需要补做")
	}
}

func TestDailyPrebuildRunningTracksStartClose(t *testing.T) {
	i := prebuildTestInterceptor(5)
	if i.DailyPrebuildRunning() {
		t.Fatal("没起过就不该报 running")
	}
	// 只验状态机的起停，不真的等定时器（Stop 会从循环里退出）。
	i.StartDailyPrebuild()
	if !i.DailyPrebuildRunning() {
		t.Fatal("Start 之后应当 running")
	}
	i.CloseDailyPrebuild()
	if i.DailyPrebuildRunning() {
		t.Fatal("Close 之后不该 running")
	}
	// 幂等：重复 Close 不该 panic（chan 只关一次）。
	i.CloseDailyPrebuild()
}
