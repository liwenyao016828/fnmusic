package intercept

import (
	"context"
	"sort"
	"strings"
	"time"
)

// 每日推荐的**预构建**（可选，默认关）。
//
// # 为什么要这个东西
//
// 每日推荐是**现算**的：一次要跑几轮关键词搜索 + 可播放性过滤 + （可选）大模型那一层，
// 冷路径上十几秒很常见。用户点开「每日推荐」时就在等这一下。
//
// 参照 haonanren118/fnos_music_ext 的做法（它的 `recommend_schedule.py`：启动补做一次 +
// 每天刷新时刻静默补做），这里在低峰时段把**已有缓存里没有的那一份**提前算出来，
// 用户白天点开就直接命中缓存。
//
// # 为什么默认关
//
// 预构建是**替用户提前花上游配额**：搜索、解析、可能还有大模型。默认打开等于
// 在用户没要求的情况下天天打几十次外呼 —— 对第三方音源不友好，也让「空闲时也在跑」
// 这件事变得不可预期。所以它是一个显式开关（设置 → 下载 → 每日推荐预构建），
// 关着的时候这一整个文件都不干活（循环都不起）。
//
// # 只给「认识的用户」算
//
// 用户标识来自凭据指纹（`userKey`）。没有凭据时它是空串 —— 那种情况下不预构建：
// 替一个不存在的账号算歌单既没意义也浪费。认识的用户表在 `noteDailyUser` 里攒，
// 上限 `dailyUserLimit` 条，超出淘汰最久没来的那个。
//
// # 为什么用「启动补做 + 每天一个时刻」而不是固定间隔
//
// 每日推荐的口径是**按天**变的（guid 带日期，见 vDailyGUID）。固定间隔会在一天里
// 反复算同一份（有缓存挡着，等于空转），而隔天的那一份又不一定来得及。对齐到
// 一个钟点，一天只认真算一次。

const (
	// dailyUserLimit 是「认识的用户」表上限。
	//
	// 家用 NAS 上真的会有多个凭据指纹的场景极少（换过账号、多人共用），
	// 16 条足够，且内存占用可以忽略。
	dailyUserLimit = 16
	// vDailyPrebuildMaxUsers 是一次预构建最多算几个用户。
	vDailyPrebuildMaxUsers = 4
	// vDailyPrebuildBudget 是单个用户的预算。
	//
	// 一次每日推荐要跑几轮搜索；给 90s 是为了「慢但不至于卡住整轮」——
	// 超时的那一份就留空，等用户自己点开时现算（行为与没有预构建时一致）。
	vDailyPrebuildBudget = 90 * time.Second
	// vDailyPrebuildCatchUp 是「启动补做」的延迟。
	//
	// 不立刻做：刚启动时官方 daemon 的连接、索引预热、洛雪宿主加载都还在抢资源，
	// 这时候连着打几十次搜索最容易撞超时（还会被记进冷却位）。等一分半再说。
	vDailyPrebuildCatchUp = 90 * time.Second
	// vDailyPrebuildDefaultHour 是没配置时的默认钟点（凌晨 5 点）。
	vDailyPrebuildDefaultHour = 5
)

// noteDailyUser 记下「这个用户标识今天来过」，供预构建挑选对象。
//
// 空标识（没有凭据）直接忽略：那种情况下用户维度本来就不存在。
func (i *Interceptor) noteDailyUser(user string) {
	if i == nil {
		return
	}
	user = strings.TrimSpace(user)
	if user == "" {
		return
	}
	now := time.Now()
	i.dailyUsersMu.Lock()
	defer i.dailyUsersMu.Unlock()
	if i.dailyUsers == nil {
		i.dailyUsers = map[string]time.Time{}
	}
	if _, seen := i.dailyUsers[user]; !seen && len(i.dailyUsers) >= dailyUserLimit {
		// 满了：淘汰最久没来的那个。线性扫一遍就够（上限 16 条）。
		oldest, oldestAt := "", time.Time{}
		for k, at := range i.dailyUsers {
			if oldest == "" || at.Before(oldestAt) {
				oldest, oldestAt = k, at
			}
		}
		if oldest != "" {
			delete(i.dailyUsers, oldest)
		}
	}
	i.dailyUsers[user] = now
}

// dailyPrebuildUsers 返回「按最近来访排序」的用户标识，最多 max 个。
func (i *Interceptor) dailyPrebuildUsers(max int) []string {
	if i == nil {
		return nil
	}
	i.dailyUsersMu.Lock()
	users := make([]string, 0, len(i.dailyUsers))
	last := make(map[string]time.Time, len(i.dailyUsers))
	for k, at := range i.dailyUsers {
		users = append(users, k)
		last[k] = at
	}
	i.dailyUsersMu.Unlock()

	sort.Slice(users, func(a, b int) bool {
		if !last[users[a]].Equal(last[users[b]]) {
			return last[users[a]].After(last[users[b]])
		}
		return users[a] < users[b]
	})
	if max > 0 && len(users) > max {
		users = users[:max]
	}
	return users
}

// vCacheLookup 只查不写：这一份今天算过了没有。
func (i *Interceptor) vCacheLookup(key string) (vPlaylist, bool) {
	i.vMu.Lock()
	defer i.vMu.Unlock()
	e, ok := i.vCache[key]
	if !ok {
		return vPlaylist{}, false
	}
	return e.pl, true
}

// vCacheStore 把算好的歌单放进缓存（与 vPlaylistFor 里的落缓存同一套规则）。
func (i *Interceptor) vCacheStore(key string, pl vPlaylist) {
	i.vMu.Lock()
	// 懒建：用例会直接构造 Interceptor（不经过 New），这时 vCache 还是 nil。
	if i.vCache == nil || len(i.vCache) > 32 {
		i.vCache = make(map[string]vEntry, 8)
	}
	i.vCache[key] = vEntry{pl: pl, ts: time.Now()}
	i.vMu.Unlock()
}

// runDailyPrebuild 跑一轮：把「今天还没有缓存」的每日推荐算出来。
//
// 返回算成功（有曲目）的份数，只用于日志。
func (i *Interceptor) runDailyPrebuild() int {
	users := i.dailyPrebuildUsers(vDailyPrebuildMaxUsers)
	if len(users) == 0 {
		i.logf("[INTERCEPT] 每日推荐预构建：还没有认识的用户，跳过")
		return 0
	}
	now := time.Now()
	built, cached, failed := 0, 0, 0
	for _, user := range users {
		guid := vDailyGUID(now, user)
		if pl, ok := i.vCacheLookup(guid); ok && len(pl.Tracks) > 0 {
			cached++
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), vDailyPrebuildBudget)
		pl := i.dailyPlaylistFor(ctx, user, now)
		cancel()
		if len(pl.Tracks) == 0 {
			// 算空了：不写缓存。空歌单写进去会让用户点开时看到一张空卡片，
			// 比「现算一下」更糟（与 vPlaylistCards「空歌单不注入」同一条口径）。
			failed++
			continue
		}
		for _, t := range pl.Tracks {
			i.registry.Put(t)
		}
		pl.GUID = guid
		pl.CoverID = i.vPickCover(pl.Tracks, guid)
		i.vCacheStore(guid, pl)
		built++
	}
	i.logf("[INTERCEPT] 每日推荐预构建：新算 %d 份，已有 %d 份，未算出 %d 份（共 %d 个用户）",
		built, cached, failed, len(users))
	return built
}

// dailyPrebuildHour 读配置的钟点（1–23），没注入或越界时用默认值。
//
// 下界是 1 不是 0：0 点在配置里是「没设过」的零值（见 config.DailyPrebuildAt），
// 放进来会让预构建跑到「午夜刚过」——那时大家都在听歌，正是上游最忙的时候。
func (i *Interceptor) dailyPrebuildHour() int {
	if i.dailyPrebuildHourFn != nil {
		if h := i.dailyPrebuildHourFn(); h >= 1 && h <= 23 {
			return h
		}
	}
	return vDailyPrebuildDefaultHour
}

func (i *Interceptor) dailyPrebuildOn() bool {
	return i.dailyPrebuildEnabled != nil && i.dailyPrebuildEnabled()
}

// nextDailyPrebuildAt 返回下一次触发时刻（严格晚于 now）。
func (i *Interceptor) nextDailyPrebuildAt(now time.Time) time.Time {
	next := time.Date(now.Year(), now.Month(), now.Day(), i.dailyPrebuildHour(), 0, 0, 0, now.Location())
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next
}

// StartDailyPrebuild 起预构建循环（幂等）。
//
// ⚠️ 与升级轮同一个约定：**不能**在 New() 里起 goroutine（几十个用例都会调 New），
// 必须由 main.go 显式启动。
func (i *Interceptor) StartDailyPrebuild() {
	i.dailyPrebuildMu.Lock()
	if i.dailyPrebuildStop != nil {
		i.dailyPrebuildMu.Unlock()
		return
	}
	i.dailyPrebuildGen++
	gen := i.dailyPrebuildGen
	stop := make(chan struct{})
	i.dailyPrebuildStop = stop
	i.dailyPrebuildMu.Unlock()

	go i.dailyPrebuildLoop(stop, gen)
}

// dailyPrebuildLoop 是常驻循环：每天在配置的钟点跑一次。
//
// 启动时如果**今天的钟点已经过了、而今天那份还没算**，就补做一次（对齐
// fnmusic-ext 的「启动补做」）：否则晚上装好应用的用户要等到明天凌晨才会有预构建。
func (i *Interceptor) dailyPrebuildLoop(stop chan struct{}, gen int) {
	now := time.Now()
	wait := time.Until(i.nextDailyPrebuildAt(now))
	if i.dailyPrebuildCaughtUp(now) {
		wait = vDailyPrebuildCatchUp
		i.logf("[INTERCEPT] 每日推荐预构建：今天这一份还没算，%s 后补做", vDailyPrebuildCatchUp)
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-stop:
			return
		case <-timer.C:
			// 配置可能在等待期间被改（关掉）：现取一次再决定。
			if !i.dailyPrebuildOn() {
				timer.Reset(time.Until(i.nextDailyPrebuildAt(time.Now())))
				continue
			}
			i.runDailyPrebuild()
			timer.Reset(time.Until(i.nextDailyPrebuildAt(time.Now())))
		}
	}
}

// dailyPrebuildCaughtUp 报告「今天该算的那一份是不是已经在缓存里了」。
//
// 判断口径保守：只要有**任意一个**认识的用户今天还没算出来，就算没补齐 ——
// 多跑一轮顶多是几个缓存命中，漏掉却是要等到明天。
func (i *Interceptor) dailyPrebuildCaughtUp(now time.Time) bool {
	if now.Hour() < i.dailyPrebuildHour() {
		// 今天还没到点：明天那次会正常触发，不需要补做。
		return false
	}
	users := i.dailyPrebuildUsers(vDailyPrebuildMaxUsers)
	if len(users) == 0 {
		return false
	}
	for _, user := range users {
		if pl, ok := i.vCacheLookup(vDailyGUID(now, user)); !ok || len(pl.Tracks) == 0 {
			return true
		}
	}
	return false
}

// ReloadDailyPrebuild 让配置改动立刻生效（停 + 起，口径同 ReloadUpgradeSweeper）。
func (i *Interceptor) ReloadDailyPrebuild() {
	i.CloseDailyPrebuild()
	if i.dailyPrebuildOn() {
		i.StartDailyPrebuild()
	}
}

// CloseDailyPrebuild 停掉循环（没起过就是空操作）。
//
// 先在锁内取出并置 nil 再 close：锁内 close 会让并发的 Start 撞上同一个 chan。
func (i *Interceptor) CloseDailyPrebuild() {
	i.dailyPrebuildMu.Lock()
	stop := i.dailyPrebuildStop
	i.dailyPrebuildStop = nil
	i.dailyPrebuildMu.Unlock()
	if stop != nil {
		close(stop)
	}
}

// DailyPrebuildRunning 报告循环在不在跑（接口/界面显示用）。
func (i *Interceptor) DailyPrebuildRunning() bool {
	i.dailyPrebuildMu.Lock()
	defer i.dailyPrebuildMu.Unlock()
	return i.dailyPrebuildStop != nil
}
