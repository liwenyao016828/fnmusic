// Package backenddl 是「后端托管的下载队列」：把下载任务交给 NAS 上的后端去跑，
// 浏览器关掉也照样下完。
//
// **为什么需要它**：在此之前，下载的每一步都跑在浏览器里 —— 取直链靠页面里的
// 洛雪音源运行时，落盘是前端队列一条条调 `/api/download/song`。于是「下一批歌」
// 的实际含义是「这个标签页必须一直开着」。2026-10-23 用户明确要求：
// 「只能开网页挂着下载这个能帮我搞定吗？不必开着网页」。
//
// **它是唯一的队列执行者**（2026-10-23 架构定稿）：前端只负责把任务提交进来、
// 把状态展示出去；取链、落盘、重试、暂停/停止全部在这里。浏览器不再保留
// 第二条执行路径 —— 两套执行器同时跑，同一首歌会被下两遍，暂停也停不干净。
//
// **对账键是 client_id**：前端提交时带上自己的任务 id，后端原样存下并回传。
// 前端靠它把结果对回去，**不**靠歌名+歌手 —— 同名同歌手的不同录音（live /
// remix）会让「按名字对账」把结果写到错误的行上。歌名+歌手只剩一个弱兜底
// （前端没给 client_id 时，挡住「正在排队/正在下」的重复提交）。
package backenddl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 任务状态。
//
// paused / stopped 是**单条任务**的状态（用户对某一条点了暂停/停止）；
// 整个队列的暂停是 Queue.paused 这个布尔位（"暂停全部"），不是把每条改成 paused ——
// 否则「继续全部」无法区分「本来就被单独暂停的」和「被整队暂停的」。
const (
	StatusPending     = "pending"
	StatusDownloading = "downloading"
	StatusPaused      = "paused"
	StatusSuccess     = "success"
	StatusFailed      = "failed"
	StatusStopped     = "stopped"
)

// 跳过原因。前端要把它们分别显示成人话，所以必须是稳定的枚举值而不是错误串。
const (
	SkipDuplicate      = "duplicate"       // 同一个 client_id 已在队列里（回原 id 确认）
	SkipDuplicateTrack = "duplicate_track" // 同名同歌手（弱兜底，只在没给 client_id 时生效）
	SkipInvalid        = "invalid"         // 缺歌名（连搜都没法搜）/ 迁移状态不认识
	SkipNoChannel      = "no_channel"      // 没有任何可用渠道（由 API 层判定）
)

// Action 枚举（POST /api/download/backend/actions）。
//
// pause / resume 在**不带 ids** 时是整队暂停/继续；带 ids 时是单条。
const (
	ActionPause       = "pause"
	ActionResume      = "resume"
	ActionStop        = "stop"
	ActionCancel      = "cancel" // stop 的别名（前端历史上叫取消）
	ActionRetry       = "retry"
	ActionRetryFailed = "retry_failed"
	ActionRemove      = "remove"
	ActionClearDone   = "clear_done"
	ActionClearAll    = "clear_all"
)

// ErrUnknownAction 让 API 层回 400（而不是 500）：参数错不是服务器故障。
var ErrUnknownAction = errors.New("未知的队列动作")

// Item 是队列里的一项。
//
// 字段刻意与前端队列任务的最小交集对齐（歌名/歌手/专辑/时长/封面/平台 id/音质），
// 因为提交动作发生在浏览器里，而这些是浏览器手上就有的信息。
// 迁移历史记录时还会带上 status/error/path/actual_quality/size/added_at/updated_at，
// 见 Submit 的 migrate 参数。
type Item struct {
	ID string `json:"id"`
	// ClientID 是前端那条任务的 id（对账键，见包注释）。可以为空（外部程序
	// 直接调接口时没这个概念），为空就只能靠歌名+歌手弱兜底。
	ClientID string `json:"client_id,omitempty"`

	Name     string `json:"name"`
	Singer   string `json:"singer"`
	Album    string `json:"album"`
	Duration int    `json:"duration"`
	Cover    string `json:"cover"`
	// Platform / PlatformID 是**平台内的**身份（wy / tx / kg / kw + 平台 id）。
	// 有它就能走平台直链（纯 Go，不依赖任何外部进程）；没有就只能靠搜索。
	Platform   string `json:"platform,omitempty"`
	PlatformID string `json:"platform_id,omitempty"`
	// Quality 是用户点的目标档位（highest / flac / 320k / 128k…）。
	// 「平台没有这一档时降不降」不再逐条指定 —— 由全局「下载音质」模式
	//（跟随页面 / 仅下载最高 / 自动降档，config.DownloadQualitySetting）
	// 统一决定；单项意愿就是 Quality 本身。
	Quality string `json:"quality,omitempty"`

	// PinScript 是「这条只走哪个洛雪脚本」，值是宿主的脚本**文件名**
	//（如 `全豆要.js`，同名源的落盘名见 lxnode.AssignScriptFiles）。
	//
	// 为什么需要它（2026-12-03 用户：「下载失败的歌曲，可以增加一个已选音源
	// 更换下拉框吗」）：一首歌下不下来，很多时候不是「所有源都不行」，而是
	// 「这一轮问到的源恰好都不行」。用户知道某个音源对这类歌特别靠得住，
	// 却没法指定 —— 后台队列只会按渠道顺序从头问一遍。带上这个字段后，
	// planAttempts 会**只走洛雪、只问这一个脚本**，取不到就明确报错，
	// 不偷偷回退别的渠道（用户点的是「用这个源下」，不是「这个源优先」）。
	//
	// 空 = 老行为（按渠道顺序问全部）。它只影响取音渠道，不改变曲目身份。
	PinScript string `json:"pin_script,omitempty"`

	Status string `json:"status"`
	Error  string `json:"error,omitempty"`

	Path          string `json:"path,omitempty"`
	ActualQuality string `json:"actual_quality,omitempty"`
	Source        string `json:"source,omitempty"`
	SourceDetail  string `json:"source_detail,omitempty"`
	Size          int64  `json:"size,omitempty"`

	// Tries 是「这条被真正尝试过几次」，用来给 UI 区分「刚失败」与「一直失败」。
	Tries int `json:"tries"`

	// QueuePos 是这条任务在**执行顺序**上的排位（1 = 下一个要被领走的）。
	// 只在 pending 上有值，由 List() 现算，不落盘。
	//
	// 为什么要它：界面上要「正在下载的排最前、下一首待下载紧随其后、其余按顺序」，
	// 而队列本身是按 AddedAt 倒序回给前端的（历史上「新的在最上方」）。少了这个
	// 字段，前端只能猜「哪条是下一个」，猜错就会在界面上写错顺序。
	QueuePos int `json:"queue_pos,omitempty"`
	// Progress 是「此刻下到哪了」，只在 downloading 上有值，由 List() 现算。
	Progress *ProgressInfo `json:"progress,omitempty"`

	AddedAt   int64 `json:"added_at"`
	UpdatedAt int64 `json:"updated_at"`
}

// Result 是一次成功取音的结果。
type Result struct {
	Path         string
	Quality      string
	Source       string
	SourceDetail string
	Size         int64
}

// attemptReporter 由 main 注入（队列实例的 SetProgressSource）：取音计划每切到一条
// 候选，就把「这条任务此刻在打哪条源」记下来 —— 正在下载的行因此能显示渠道。
//
// 做成包级变量而不是塞进 FetcherConfig：Fetcher 在队列之前构造（要拿队列实例就得
// 先有队列），这里只是「顺手记事」，晚绑定反而让 main 的组装顺序保持原样。
var attemptReporter func(id, source string)

// SetAttemptReporter 注入「当前尝试源」上报器。传 nil 即关闭（默认就是关的）。
func SetAttemptReporter(fn func(id, source string)) { attemptReporter = fn }

// Fetcher 是「取音 + 落盘」的能力，由 main.go 注入。
//
// 做成函数而不是让本包自己 import 取音那一坨：取音要连平台直链、洛雪宿主、
// 本机下载接口，那些依赖都在 main 里组装；这里只关心「给我一首歌，还我一个文件」。
type Fetcher func(ctx context.Context, it Item) (Result, error)

// Submitted 是一条被接受的任务（前端用它把 client_id 映射到后端 id）。
//
// Existing=true 表示「这条本来就在队列里，这次只是确认，没有新建/重排」。
// 前端据此把本地任务标成「已由后端接管」，**不要**再在浏览器里下一遍。
type Submitted struct {
	ClientID string `json:"client_id"`
	ID       string `json:"id"`
	Existing bool   `json:"existing,omitempty"`
}

// Skipped 是一条被跳过的任务与原因。
type Skipped struct {
	ClientID string `json:"client_id"`
	Reason   string `json:"reason"`
}

// ProgressInfo 是「这条任务此刻下到哪了」（见 Queue.SetProgress）。
//
// 只在内存里，不落盘：重启后那条会被重排成 pending，旧的进度没有意义。
type ProgressInfo struct {
	Done    int64 `json:"done"`
	Total   int64 `json:"total,omitempty"`
	Percent int   `json:"percent,omitempty"`
	// SpeedBps 是「字节/秒」。用滑动平均而不是瞬时值：CDN 的写入本来就是一阵一阵的，
	// 瞬时速度会让界面上的预计时间疯狂跳。
	SpeedBps int64 `json:"speed_bps,omitempty"`
	// EtaSec 是「还剩多少秒」。0 = 算不出来（对端没给长度，或速度还没稳定）。
	EtaSec int `json:"eta_sec,omitempty"`
	// Source 是「这一刻正在打哪条源」（原生 wy/tx/kg/kw、洛雪 lx:xxx、外挂池 mg/bi…）。
	// 取音计划每切一条候选就更新一次 —— 用户要看到的不只是「在下」，而是
	// 「正在从哪儿下」：卡在某个被限流的源上时，这一格就是最直接的证据。
	Source string `json:"source,omitempty"`
}

type progressSample struct {
	done   int64
	total  int64
	speed  int64
	source string
	at     time.Time
	lastAt time.Time
}

// Stats 给界面显示队列概况。paused 是整队暂停位（见 Queue.Paused）。
type Stats struct {
	Pending     int  `json:"pending"`
	Downloading int  `json:"downloading"`
	Paused      int  `json:"paused"`
	Success     int  `json:"success"`
	Failed      int  `json:"failed"`
	Stopped     int  `json:"stopped"`
	Total       int  `json:"total"`
	QueuePaused bool `json:"queue_paused"`
}

func (s *Stats) add(status string) {
	switch status {
	case StatusPending:
		s.Pending++
	case StatusDownloading:
		s.Downloading++
	case StatusPaused:
		s.Paused++
	case StatusSuccess:
		s.Success++
	case StatusFailed:
		s.Failed++
	case StatusStopped:
		s.Stopped++
	}
	s.Total++
}

// Queue 是串行的下载队列。
//
// **为什么串行**：一次取音会同时向上游打搜索与解析请求，洛雪脚本也不是为并发
// 写的（同一个脚本内部状态互相踩）。串行下 300 首慢一点，但不会把源打成 429，
// 也不会出现「同一首歌被两条任务同时下」。
type Queue struct {
	path  string
	fetch Fetcher
	logf  func(string, ...any)

	mu    sync.Mutex
	items []Item
	// paused 是「暂停全部」：true 时不再领取新的 pending，在途那条会继续跑完
	// （单条暂停/停止用 inflight 取消）。它是持久化的 —— 重启后不能自己继续跑。
	paused bool
	// next 是自增序号，只用于造 ID（ID 必须在本次进程内单调，重启后不能撞上
	// 已经落盘的老 ID —— 所以带上时间前缀，见 newIDLocked）。
	next uint64
	// inflight 让「暂停/停止某一条正在下载的任务」能真的把连接收掉，
	// 而不是只改个状态、worker 稍后回来又把状态覆盖掉。
	inflight map[string]context.CancelFunc

	wake     chan struct{}
	stopOnce sync.Once
	stop     chan struct{}
	done     chan struct{}

	// runCtx / cancel 让 Close 能**取消在途的取音**，而不是只关一个标志位
	// 让下载继续跑到超时。下载器本身认 ctx（见 pkg/downloader），所以取消
	// 会真的把连接收掉。
	runCtx context.Context
	cancel context.CancelFunc

	// started 只用于 Close 时判断要不要等 worker 退出。
	started bool

	// now 可替换，单测里用来钉住时间。
	now func() int64

	// prog 是「正在下载的那条下到哪了」，键是任务 id（= 传给下载器的 progress_key）。
	// 单独一把锁：进度每 200ms 就来一次，不该和队列状态抢同一把锁。
	progMu sync.Mutex
	prog   map[string]*progressSample
}

// limitTerminal 是「历史记录」的上限。
//
// 成功后留这么多条是为了让用户回头看「刚才那批下到哪儿了」；无限留着会让
// 这个 JSON 越滚越大，而它每次状态变化都要整体重写一遍。
//
// 定成 500 而不是 200：老版本把队列记在浏览器里，用户攒几百条很常见，迁移
// 时按 200 裁会把更早的历史悄悄扔掉（2026-10-23 实测：266 条迁进来只活下来
// 200 条）。500 条的 JSON 也就几百 KB，不值得为这点体积丢用户的记录。
const limitTerminal = 500

// maxAutoRetries 是「进程退出时正在下」的那条自动重排队的上限。
//
// 只给它一次自动机会：卡死的任务（源一直超时）重启后自动重跑一次仍是失败，
// 就该停下来等用户点重试 —— 否则每次重启都白跑 5 分钟，用户看到的只是
// 「一直在转圈」。超过上限的标 failed 并写明原因，让「重试」按钮有的放矢。
const maxAutoRetries = 2

// New 创建队列。dataDir 是配置目录（与 backend_download_queue.json 同级）。
func New(dataDir string, fetch Fetcher, logf func(string, ...any)) *Queue {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	q := &Queue{
		path:     filepath.Join(dataDir, "backend_download_queue.json"),
		fetch:    fetch,
		logf:     logf,
		inflight: map[string]context.CancelFunc{},
		prog:     map[string]*progressSample{},
		wake:     make(chan struct{}, 1),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
		runCtx:   ctx,
		cancel:   cancel,
		now:      func() int64 { return time.Now().Unix() },
	}
	q.load()
	return q
}

type persisted struct {
	Items  []Item `json:"items"`
	Paused bool   `json:"paused,omitempty"`
}

// load 读盘。文件坏了就当空队列 —— 队列丢了只是列表空，不该让应用起不来。
//
// 恢复策略（必须与 HANDOVER 的口径一致）：
//   - pending：照常排队，worker 起来就会跑；
//   - downloading：上次进程死在半路，**没有人还在下它**。Tries 还没到上限的
//     重新排队（中断往往只是重启），到了上限的标 failed 并说明原因 ——
//     不能让一条坏任务每次开机都白跑一遍；
//   - paused / stopped / success / failed：原样保留，**绝不自动重启**
//     （用户停掉/暂停的任务，重启后又自己跑起来最让人恼火）；
//   - 空状态：按 pending 处理（手工编辑/老文件容错）。
func (q *Queue) load() {
	data, err := os.ReadFile(q.path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			q.logf("[BACKEND-DL] 队列文件读不了，按空队列启动：%v", err)
		}
		return
	}
	var p persisted
	if err := json.Unmarshal(data, &p); err != nil {
		// 这里必须用 Unmarshal 的 err：以前打的是 ReadFile 的 err（恒为 nil），
		// 于是「文件坏了」在日志里长得像「文件好好的」。
		q.logf("[BACKEND-DL] 队列文件解析失败，按空队列启动：%v", err)
		return
	}
	now := q.now()
	dirty := false
	for i := range p.Items {
		it := &p.Items[i]
		if it.ID == "" {
			q.next++
			it.ID = fmt.Sprintf("bd-%d-%d", now*int64(time.Second), q.next)
			dirty = true
		}
		switch it.Status {
		case StatusDownloading:
			dirty = true
			if it.Tries < maxAutoRetries {
				it.Status = StatusPending
				it.Error = "上次退出时还没下完，已重新排队"
			} else {
				it.Status = StatusFailed
				it.Error = "上次退出时还没下完（多次中断），点重试继续"
			}
			it.UpdatedAt = now
		case StatusPending, StatusPaused, StatusStopped, StatusSuccess, StatusFailed:
		default:
			it.Status = StatusPending
			it.UpdatedAt = now
			dirty = true
		}
	}
	q.mu.Lock()
	q.items = p.Items
	q.paused = p.Paused
	q.mu.Unlock()
	if dirty {
		q.mu.Lock()
		if err := q.saveLocked(); err != nil {
			q.logf("[BACKEND-DL] 恢复后的队列写盘失败（本次仍按内存状态跑）：%v", err)
		}
		q.mu.Unlock()
	}
	if p.Paused {
		q.logf("[BACKEND-DL] 队列处于「已暂停」状态，重启后不会自动开跑")
	}
}

// saveLocked 落盘。调用方必须已持锁。
//
// 整文件重写而不是追加：队列最多几百条，原子替换（写 tmp 再 rename）比维护
// 一份只增不减的日志简单得多，也不会出现「进程被杀留下半行 JSON」。
//
// **返回 error 是刻意的**：提交接口必须能区分「真的落盘了」与「只在内存里」。
// 以前是 void + 只打日志，于是磁盘满/目录只读时接口照样回成功，重启后任务
// 悄悄消失 —— 用户看到的是「我明明提交了，怎么没下」，且没有任何线索。
func (q *Queue) saveLocked() error {
	p := persisted{Items: q.items, Paused: q.paused}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("队列序列化失败：%w", err)
	}
	tmp := q.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("队列写盘失败：%w", err)
	}
	if err := os.Rename(tmp, q.path); err != nil {
		// 不留下半截 tmp：失败时清掉，免得下次排查时看到「有个 tmp 但没生效」。
		_ = os.Remove(tmp)
		return fmt.Errorf("队列替换失败：%w", err)
	}
	return nil
}

// Start 起后台 worker。重复调用是幂等的（第二次直接返回）。
func (q *Queue) Start() {
	q.mu.Lock()
	if q.started {
		q.mu.Unlock()
		return
	}
	q.started = true
	q.mu.Unlock()
	go q.loop()
}

// Close 停 worker，并**取消在途取音**。
//
// 顺序：先 cancel（让下载器把连接收掉）再 close(stop)（让 loop 退出），
// 最后有限等待。等不到也不阻塞退出：状态已经落过盘，下次启动按
// load() 的恢复策略处理。
func (q *Queue) Close() {
	q.stopOnce.Do(func() {
		q.cancel()
		close(q.stop)
	})
	q.mu.Lock()
	started := q.started
	q.mu.Unlock()
	if !started {
		return
	}
	select {
	case <-q.done:
	case <-time.After(10 * time.Second):
		q.logf("[BACKEND-DL] worker 未在 10s 内退出，先返回（状态已落盘）")
	}
}

func (q *Queue) wakeup() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *Queue) loop() {
	defer close(q.done)
	// 启动时先把上次没下完的 pending 捞起来（暂停位为真时 claimNext 会拒绝）。
	q.wakeup()
	for {
		select {
		case <-q.stop:
			return
		case <-q.wake:
		}
		for {
			it, ok := q.claimNext()
			if !ok {
				break
			}
			q.runOne(it)
			select {
			case <-q.stop:
				return
			default:
			}
		}
	}
}

// claimNext 取第一条 pending 并标成 downloading（原子地，避免两个 worker 抢同一条）。
// 整队暂停时直接返回 false（不领取新任务，在途的那条由自己的 ctx 跑完）。
func (q *Queue) claimNext() (Item, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.paused {
		return Item{}, false
	}
	for i := range q.items {
		if q.items[i].Status != StatusPending {
			continue
		}
		q.items[i].Status = StatusDownloading
		q.items[i].Tries++
		q.items[i].Error = ""
		q.items[i].UpdatedAt = q.now()
		if err := q.saveLocked(); err != nil {
			// 落盘失败也继续下：文件本身是幂等的（同路径会走 upgrade_if_better），
			// 只是重启后可能重复跑一次。留日志，别让一条磁盘故障把整个队列停住。
			q.logf("[BACKEND-DL] 「开始下载」状态写盘失败（继续下）：%v", err)
		}
		// 返回的是副本：worker 拿着它去取音，不持有锁。
		it := q.items[i]
		// 任务日志：出队开跑这一刻必须留痕。以前只有「完成」「失败」两条，
		// 于是「一直卡在排队」和「已经在取音但很慢」在日志里长得一模一样；
		// 带上「第几次尝试」还能区分「自动重排后重跑」和「用户点了重试」。
		q.logf("[BACKEND-DL] 开始下载：%s - %s（第 %d 次尝试，目标档位 %s，平台 %s）",
			it.Singer, it.Name, it.Tries, orDash(it.Quality), orDash(it.Platform))
		return it, true
	}
	return Item{}, false
}

// runOne 跑一条：取音有总时长上限 —— 一条挂住不能把整条队列堵死。
func (q *Queue) runOne(it Item) {
	ctx, cancel := context.WithTimeout(q.runCtx, 5*time.Minute)
	defer cancel()
	// 这条不管怎么结束（成功/失败/被停/进程关闭），进度都不该留在内存里：
	// 留着会让「已完成」的行还挂着一个百分比。
	defer q.clearProgress(it.ID)
	// 计时用于结果日志：失败时「试了 5 秒就放弃」和「卡满 5 分钟超时」是两种
	// 完全不同的病（前者多为无渠道/无直链，后者是上游不响应）。
	startedAt := time.Now()

	// 登记取消句柄：暂停/停止某一条时靠它把连接收掉。登记在取音之前，
	// 保证「刚领取就被暂停」也能取消。
	q.mu.Lock()
	q.inflight[it.ID] = cancel
	// 领取（claimNext）与登记之间有个微小窗口：这条已标成 downloading，但取消
	// 句柄还没进 inflight —— 若用户恰好在这个窗口点了暂停/停止（含「停止全部」），
	// Apply 改了状态却收不到要取消的连接。不补这个检查，刚领取就被停的任务会
	// 照常取音下完，结束后还把用户的状态覆盖成 success/failed。
	if idx := q.indexLocked(it.ID); idx < 0 || q.items[idx].Status != StatusDownloading {
		delete(q.inflight, it.ID)
		q.mu.Unlock()
		cancel()
		q.logf("[BACKEND-DL] 刚领取即被暂停/停止，不取音：%s - %s", it.Singer, it.Name)
		return
	}
	q.mu.Unlock()

	res, err := q.fetch(ctx, it)

	q.mu.Lock()
	delete(q.inflight, it.ID)

	// 关进程时被取消：**不要**把它写成 failed —— 那不是这首歌的错，
	// 下次启动要按「上次退出时没下完」继续跑（见 load）。
	if q.runCtx.Err() != nil {
		q.mu.Unlock()
		q.logf("[BACKEND-DL] 关闭时中断：%s - %s", it.Singer, it.Name)
		return
	}

	idx := q.indexLocked(it.ID)
	if idx < 0 {
		q.mu.Unlock()
		// 下完之前被用户删了：文件留在盘上（删文件是另一件事，不能在用户
		// 只是「不想看到这条记录」时替他删歌）。
		return
	}
	// 单条取消（暂停/停止）：状态已经被 Apply 改掉了，这里**不能覆盖** ——
	// 否则「点了暂停，过一会儿又变成失败的」。
	if ctx.Err() != nil && (q.items[idx].Status == StatusPaused || q.items[idx].Status == StatusStopped) {
		q.mu.Unlock()
		q.logf("[BACKEND-DL] 已按用户操作取消：%s - %s（当前状态 %s）", it.Singer, it.Name, q.items[idx].Status)
		return
	}
	now := q.now()
	if err != nil {
		q.items[idx].Status = StatusFailed
		q.items[idx].Error = err.Error()
		q.items[idx].UpdatedAt = now
		// 失败日志必须带原因链（err 里已经是「各渠道/各档位：具体原因」的拼接，
		// 见 pkg/backenddl/fetch.go 的 failures 累积）与耗时、尝试次数。
		// 用 %q 而不是裸 %v：原因链里带空格与冒号（「没有拿到任何可用直链：原生：…」），
		// 不加引号时整条会被当成「消息正文」，日志级别也跟着变灰，看起来像成功。
		q.logf("[BACKEND-DL] 失败：%s - %s（第 %d 次尝试，耗时 %s）：%q",
			it.Singer, it.Name, it.Tries, briefDur(time.Since(startedAt)), err.Error())
	} else {
		q.items[idx].Status = StatusSuccess
		q.items[idx].Path = res.Path
		q.items[idx].ActualQuality = res.Quality
		q.items[idx].Source = res.Source
		q.items[idx].SourceDetail = res.SourceDetail
		q.items[idx].Size = res.Size
		q.items[idx].Error = ""
		q.items[idx].UpdatedAt = now
		// 成功日志要能回答「这条是怎么来的」：渠道来源、实际落盘档位、
		// 文件大小、耗时、写到哪。少了任何一项，「下到的怎么是 mp3」
		// 「文件到底在不在」都只能靠翻盘。
		q.logf("[BACKEND-DL] 完成：%s - %s → %s（实际档位 %s，来源 %s，%s，耗时 %s）",
			it.Singer, it.Name, res.Path, orDash(res.Quality), orDash(res.Source),
			briefSize(res.Size), briefDur(time.Since(startedAt)))
	}
	q.trimLocked()
	if err := q.saveLocked(); err != nil {
		// 文件已经下好了；这里丢了状态只会让重启后重下同一首（幂等），
		// 但要留下明确的日志，否则「下完了列表里没有」无从排查。
		q.logf("[BACKEND-DL] 结果写盘失败（文件已落盘，重启后可能重下）：%v", err)
	}
	q.mu.Unlock()
}

func (q *Queue) indexLocked(id string) int {
	for i := range q.items {
		if q.items[i].ID == id {
			return i
		}
	}
	return -1
}

// trimLocked 把「已结束」的历史裁到 limitTerminal 条，最旧的先扔。
func (q *Queue) trimLocked() {
	var terminal []int
	for i := range q.items {
		switch q.items[i].Status {
		case StatusSuccess, StatusFailed, StatusStopped:
			terminal = append(terminal, i)
		}
	}
	excess := len(terminal) - limitTerminal
	if excess <= 0 {
		return
	}
	// 按 UpdatedAt 从旧到新删（同刻按 ID 兜底，保证结果稳定可测）。
	sort.SliceStable(terminal, func(a, b int) bool {
		ia, ib := terminal[a], terminal[b]
		if q.items[ia].UpdatedAt != q.items[ib].UpdatedAt {
			return q.items[ia].UpdatedAt < q.items[ib].UpdatedAt
		}
		return q.items[ia].ID < q.items[ib].ID
	})
	drop := make(map[int]bool, excess)
	for _, idx := range terminal[:excess] {
		drop[idx] = true
	}
	kept := make([]Item, 0, len(q.items)-excess)
	for i, it := range q.items {
		if drop[i] {
			continue
		}
		kept = append(kept, it)
	}
	q.items = kept
}

// newIDLocked 造任务 id。调用方必须已持锁。
//
// 前缀带时间，是为了让「重启后新提交的任务」不会和盘上的老 id 撞车 ——
// q.next 每次重启都从 0 开始。
func (q *Queue) newIDLocked() string {
	q.next++
	return fmt.Sprintf("bd-%d-%d", time.Now().UnixNano(), q.next)
}

// Submit 提交一批任务。
//
// 语义（**幂等提交**，接口可以安全重试）：
//
//   - **client_id 是主键**。同一个 client_id：
//     还在 pending/downloading/paused → added 里回它原来的 id（Existing=true），
//     **不新建也不重排** —— 前端看到这个 id 就该停掉本地那条，否则浏览器和
//     后端会各下一遍（这正是「交接后本地又开始跑」的来源）；
//     已经 success/failed/stopped → 同样回原 id（Existing=true），状态**不动**。
//     网络超时导致的重试因此不会把已经下好的歌再下一遍；失败的重试走
//     `retry` 动作（显式意图），不靠重复提交。
//   - **force=true** 才允许把已结束（success/failed/stopped）的同 client_id 记录
//     **原地重排**（id 不变）：这是用户点「重新下载」的显式意图。
//   - 没给 client_id 时才用「歌名+歌手」做**弱兜底**：命中还在排队/在下的
//     那条就回它的 id（Existing=true）；force=true 则跳过这条兜底、新建一条。
//   - 缺歌名 → skipped(invalid)，整批照常处理其余条目。
//
// **migrate=true 是前端旧本地队列的一次性迁移**：此时 Item 里带的 status/
// error/path/actual_quality/size/added_at/updated_at 会被**原样保留**，
// 用来「不丢用户记录、也不让停掉的任务自己跑起来」：
//   - pending → pending（继续排队）；
//   - downloading → pending（浏览器关掉时它其实没在下，重排一次；与 load 同口径）；
//   - paused / stopped / failed / success → 原状态保留，**绝不自动开跑**；
//     其中 success 只是只读历史记录，不触发任何取音。
//   - 其它未知状态 → skipped(invalid)。
//
// 迁移对同一 client_id 也是幂等的：已经导入过的就回原 id 确认，不改状态。
//
// 持久化：内存状态先做成副本，**落盘成功才算数**；失败整体回滚并返回 err。
func (q *Queue) Submit(items []Item, force, migrate bool) (added []Submitted, skipped []Skipped, err error) {
	if len(items) == 0 {
		return nil, nil, nil
	}

	q.mu.Lock()
	// 失败时回滚到这份快照：调用方拿到 err 就该认为「一条都没进去」。
	snapshot := append([]Item(nil), q.items...)
	snapshotPaused := q.paused

	now := q.now()
	// client_id → 队列下标（同一 client_id 有多条历史时，优先拿「还在跑」的那条，
	// 否则拿最新的那条）。
	byClient := map[string]int{}
	for i := range q.items {
		cid := q.items[i].ClientID
		if cid == "" {
			continue
		}
		if old, ok := byClient[cid]; ok {
			if rankStatus(q.items[old].Status) > rankStatus(q.items[i].Status) {
				continue
			}
		}
		byClient[cid] = i
	}
	// 弱兜底：歌名+歌手 → 只登记「还在排队/在下」的那条的 id。
	byTrack := map[string]string{}
	for i := range q.items {
		if isActive(q.items[i].Status) {
			byTrack[trackKey(q.items[i])] = q.items[i].ID
		}
	}

	changed := false
	hasPending := false
	for _, it := range items {
		it.Name = strings.TrimSpace(it.Name)
		it.Singer = strings.TrimSpace(it.Singer)
		if it.Name == "" {
			skipped = append(skipped, Skipped{ClientID: it.ClientID, Reason: SkipInvalid})
			continue
		}

		// 迁移时先校验状态：不认识的状态不能被当成 pending 悄悄下起来
		// （例如老版本前端写过的 "error"、"cancelled"）。
		if migrate {
			if _, ok := migrateStatus(it.Status); !ok {
				skipped = append(skipped, Skipped{ClientID: it.ClientID, Reason: SkipInvalid})
				continue
			}
		}

		// ① client_id 主键：已在队列里就回原 id（确认），除非显式 force 重排终态。
		if it.ClientID != "" {
			if idx, ok := byClient[it.ClientID]; ok {
				old := &q.items[idx]
				if migrate || isActive(old.Status) || !force {
					added = append(added, Submitted{ClientID: it.ClientID, ID: old.ID, Existing: true})
					continue
				}
				// force && 已结束 → 原地重排（id 不变，前端手上的映射继续有效）。
				old.Status = StatusPending
				old.Error = ""
				old.Path, old.ActualQuality, old.Source, old.Size = "", "", "", 0
				old.SourceDetail = ""
				old.Tries = 0
				old.UpdatedAt = now
				// 重新提交的应该是「最新的意图」：平台 id / 音质可能变了。
				old.Name, old.Singer, old.Album = it.Name, it.Singer, it.Album
				old.Duration, old.Cover = it.Duration, it.Cover
				old.Platform, old.PlatformID, old.Quality = it.Platform, it.PlatformID, it.Quality
				// 指定音源也属于「最新的意图」：用户这次选了别的源重试，
				// 不清掉上一次的选择就会「点了没反应」（还是在问旧脚本）。
				old.PinScript = it.PinScript
				old.AddedAt = now
				byTrack[trackKey(*old)] = old.ID
				added = append(added, Submitted{ClientID: it.ClientID, ID: old.ID})
				hasPending = true
				changed = true
				continue
			}
		}

		// ② 弱兜底（只在没有 client_id 时，且不是迁移：迁移是「把旧记录搬过来」，
		// 有它自己的 id 语义，按歌名合并会丢记录）。
		if it.ClientID == "" && !force && !migrate {
			if id, ok := byTrack[trackKey(it)]; ok && id != "" {
				added = append(added, Submitted{ID: id, Existing: true})
				continue
			}
		}

		// ③ 新建。
		it.ID = q.newIDLocked()
		if migrate {
			status, _ := migrateStatus(it.Status)
			it.Status = status
			if status == StatusPending {
				if strings.TrimSpace(it.Error) != "" {
					// 迁移时 pending 上带的原因（例如「等页面打开时补下载」）多半
					// 已经过时，清掉；真正需要保留的是失败/停止的原因。
					it.Error = ""
				}
				hasPending = true
			}
			if it.Tries < 0 {
				it.Tries = 0
			}
		} else {
			it.Status = StatusPending
			it.Error = ""
			it.Path, it.ActualQuality, it.Source, it.Size = "", "", "", 0
			it.SourceDetail = ""
			it.Tries = 0
			hasPending = true
		}
		if it.AddedAt == 0 {
			it.AddedAt = now
		}
		if it.UpdatedAt == 0 {
			it.UpdatedAt = it.AddedAt
		}
		byTrack[trackKey(it)] = it.ID
		q.items = append(q.items, it)
		added = append(added, Submitted{ClientID: it.ClientID, ID: it.ID})
		changed = true
	}

	if changed {
		q.trimLocked()
		if err := q.saveLocked(); err != nil {
			q.items = snapshot
			q.paused = snapshotPaused
			q.mu.Unlock()
			return nil, nil, err
		}
	}
	paused := q.paused
	q.mu.Unlock()
	if hasPending && !paused {
		q.wakeup()
	}

	// 提交是「任务日志」的起点：入队、跳过、幂等确认都发生在这里，但以前一条
	// 日志都没有 —— 用户报「点了下载 50 首，后台只跑了 3 首」时，成因（重复提交
	// 被确认 / 缺歌名 / 没有可用渠道）全在 skipped 里，日志里却什么都看不到。
	if len(added) > 0 || len(skipped) > 0 {
		fresh, existing := 0, 0
		for _, a := range added {
			if a.Existing {
				existing++
			} else {
				fresh++
			}
		}
		q.logf("[BACKEND-DL] 提交 %d 条：新入队 %d，已在队列 %d，跳过 %d%s%s",
			len(items), fresh, existing, len(skipped), pausedNote(paused), skipSummary(skipped))
	}
	return added, skipped, nil
}

// pausedNote 整队暂停时给提交日志补一句，否则「入队了却一直不动」看不出原因。
func pausedNote(paused bool) string {
	if paused {
		return "（队列处于暂停状态，点继续才开始跑）"
	}
	return ""
}

// skipSummary 把跳过项按原因聚成「no_channel×3；invalid×1」，最多列 3 类 ——
// 日志是给人扫一眼的，不是把 skipped 数组抄一遍。
func skipSummary(skipped []Skipped) string {
	if len(skipped) == 0 {
		return ""
	}
	order := make([]string, 0, len(skipped))
	count := map[string]int{}
	for _, sk := range skipped {
		if _, ok := count[sk.Reason]; !ok {
			order = append(order, sk.Reason)
		}
		count[sk.Reason]++
	}
	var parts []string
	for i, reason := range order {
		if i >= 3 {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, fmt.Sprintf("%s×%d", orDash(reason), count[reason]))
	}
	return "：" + strings.Join(parts, "；")
}

// migrateStatus 把前端旧队列里的状态映射成本包的稳定枚举。
//
// downloading 归一到 pending：迁移发生在「浏览器那条执行路径已经关掉」的时刻，
// 旧队列里停在 downloading 的那条其实**没人在下**，重排一次才是对的。
// 空状态也按 pending（老数据结构没有 status 字段）。
func migrateStatus(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", StatusPending, StatusDownloading:
		return StatusPending, true
	case StatusPaused:
		return StatusPaused, true
	case StatusStopped:
		return StatusStopped, true
	case StatusFailed:
		return StatusFailed, true
	case StatusSuccess:
		return StatusSuccess, true
	}
	return "", false
}

// Apply 执行一个控制动作。返回受影响（真的改变）的条数。
//
// pause/resume 不带 ids 时作用于整队（暂停位）；stop/cancel 不带 ids 时是
// **整队停止**（前端「停止全部」的契约）：队列里所有 pending/downloading/paused
// 原子地全部停止并收掉在途连接，success/failed/stopped 终态不动，整队暂停位
// 保持不变 —— 停完之后下一首不得开跑；retry_failed 不带 ids 重试全部失败项。
// 其余动作必须给 ids。
// 单条暂停/停止会取消在途取音（ctx），并保留状态 —— worker 稍后回来看到
// 状态已是 paused/stopped 就不会覆盖。正在下载的歌**不可能**被标成 success：
// 取消后的半文件是下载器的 .part（可续传），不是成品。
func (q *Queue) Apply(action string, ids []string) (int, error) {
	q.mu.Lock()
	snapshot := append([]Item(nil), q.items...)
	snapshotPaused := q.paused
	now := q.now()

	// 需要收掉的连接：在锁里决定，出锁后再 cancel（cancel 本身不会阻塞，
	// 但先记账再统一调用，避免持锁时触发 fetch 的收尾回调）。
	var toCancel []context.CancelFunc
	// byIDs 按给定 id 列表逐条改状态。
	//
	// 参数**必须**显式传入列表，不再隐式读外面的 `ids`：以前是闭包直接吃 `ids`，
	// 而前端点「重试失败」只发 `{"action":"retry_failed"}`、不带 ids —— 于是这个
	// 循环一行都不转，点上去什么都不发生（用户 2026-10-24：「下载里的重试失败又
	// 失效了吗」）。改成参数后，「哪些动作对整队生效」必须在调用处写明，
	// 同类 bug 不会再从别的动作里冒出来。
	byIDs := func(list []string, fn func(idx int) (bool, string)) int {
		hit := 0
		for _, id := range list {
			idx := q.indexLocked(id)
			if idx < 0 {
				continue
			}
			ok, status := fn(idx)
			if !ok {
				continue
			}
			q.items[idx].Status = status
			q.items[idx].UpdatedAt = now
			hit++
		}
		return hit
	}

	var hit int
	switch action {
	case ActionPause:
		if len(ids) == 0 {
			if q.paused {
				q.mu.Unlock()
				return 0, nil
			}
			q.paused = true
			hit = 1
		} else {
			hit = byIDs(ids, func(idx int) (bool, string) {
				switch q.items[idx].Status {
				case StatusPending:
					q.items[idx].Error = "已暂停（点继续恢复）"
					return true, StatusPaused
				case StatusDownloading:
					if c, ok := q.inflight[q.items[idx].ID]; ok {
						toCancel = append(toCancel, c)
					}
					q.items[idx].Error = "已暂停（点继续恢复；已下载的部分会保留为可续传的临时文件）"
					return true, StatusPaused
				}
				return false, ""
			})
		}

	case ActionResume:
		if len(ids) == 0 {
			if !q.paused {
				q.mu.Unlock()
				return 0, nil
			}
			q.paused = false
			hit = 1
		} else {
			hit = byIDs(ids, func(idx int) (bool, string) {
				switch q.items[idx].Status {
				case StatusPaused, StatusStopped, StatusFailed:
					q.items[idx].Error = ""
					return true, StatusPending
				}
				return false, ""
			})
		}

	case ActionStop, ActionCancel:
		// 空 ids = 整队停止（前端「停止全部」）：队列里所有 pending/downloading/paused
		// 原子地全部停止，**不是**只停当前这条、下一首继续开跑。整队状态与逐条
		// 停止在同一个锁段里完成，用户刚提交、前端还没同步到的任务也在覆盖范围内。
		targets := ids
		if len(targets) == 0 {
			targets = make([]string, 0, len(q.items))
			for i := range q.items {
				targets = append(targets, q.items[i].ID)
			}
		}
		hit = byIDs(targets, func(idx int) (bool, string) {
			switch q.items[idx].Status {
			case StatusPending, StatusPaused, StatusDownloading:
				if c, ok := q.inflight[q.items[idx].ID]; ok {
					toCancel = append(toCancel, c)
				}
				q.items[idx].Error = "已停止（点重试继续）"
				return true, StatusStopped
			}
			return false, ""
		})

	case ActionRetry:
		hit = byIDs(ids, func(idx int) (bool, string) {
			switch q.items[idx].Status {
			case StatusFailed, StatusStopped, StatusPaused:
				q.items[idx].Error = ""
				return true, StatusPending
			}
			return false, ""
		})

	case ActionRetryFailed:
		// 不带 ids = 重试队列里**所有**失败项（前端「重试失败」就是这么调的）。
		// 带 ids = 只重试这几条。
		targets := ids
		if len(targets) == 0 {
			targets = make([]string, 0, len(q.items))
			for i := range q.items {
				targets = append(targets, q.items[i].ID)
			}
		}
		hit = byIDs(targets, func(idx int) (bool, string) {
			if q.items[idx].Status == StatusFailed {
				q.items[idx].Error = ""
				return true, StatusPending
			}
			return false, ""
		})

	case ActionRemove:
		remove := map[string]bool{}
		for _, id := range ids {
			idx := q.indexLocked(id)
			if idx < 0 || q.items[idx].Status == StatusDownloading {
				// 正在下的不能删：先 stop（会取消在途），再删。
				continue
			}
			remove[id] = true
		}
		if len(remove) > 0 {
			kept := q.items[:0]
			for _, it := range q.items {
				if remove[it.ID] {
					hit++
					continue
				}
				kept = append(kept, it)
			}
			q.items = kept
		}

	case ActionClearDone:
		kept := q.items[:0]
		for _, it := range q.items {
			if it.Status == StatusSuccess {
				hit++
				continue
			}
			kept = append(kept, it)
		}
		q.items = kept

	case ActionClearAll:
		// 只清终态：success / failed / stopped。paused、pending、downloading 不动 ——
		// 「清空完成记录」不该把用户还在排队的任务一起吞掉。
		kept := q.items[:0]
		for _, it := range q.items {
			switch it.Status {
			case StatusSuccess, StatusFailed, StatusStopped:
				hit++
				continue
			}
			kept = append(kept, it)
		}
		q.items = kept

	default:
		q.mu.Unlock()
		return 0, ErrUnknownAction
	}

	if hit == 0 {
		q.mu.Unlock()
		return 0, nil
	}
	if err := q.saveLocked(); err != nil {
		q.items = snapshot
		q.paused = snapshotPaused
		q.mu.Unlock()
		return 0, err
	}
	paused := q.paused
	q.mu.Unlock()

	for _, c := range toCancel {
		c()
	}
	// 解除暂停/重试后要有机会立刻开跑（否则要等下一次提交）。
	if !paused {
		q.wakeup()
	}

	// 用户操作留痕：暂停/继续/停止/重试/删除/清空改的都是持久化状态，
	// 「我点了重试没反应」必须先能回答「到底命中了几条」（0 条 = 该状态本就不
	// 在候选里，N 条 = 接下去看 runOne 的失败原因）。
	scope := "整队"
	if len(ids) > 0 {
		scope = fmt.Sprintf("指定 %d 条", len(ids))
	}
	q.logf("[BACKEND-DL] 操作 %s（%s）：影响 %d 条%s", action, scope, hit, pausedNote(paused))
	return hit, nil
}

// Get 返回一条任务的快照。
func (q *Queue) Get(id string) (Item, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	idx := q.indexLocked(id)
	if idx < 0 {
		return Item{}, false
	}
	return q.items[idx], true
}

// Wait 等某条任务进入终态（success/failed/stopped），供订阅（monitor）用：
// 订阅只有在后端真的落盘后才把它标成「已下载」，失败就留在可重试状态。
//
// 返回当前快照；bool=false 表示没等到（ctx 超时/队列里已经没有这条）。
func (q *Queue) Wait(ctx context.Context, id string) (Item, bool) {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		q.mu.Lock()
		idx := q.indexLocked(id)
		if idx >= 0 {
			it := q.items[idx]
			if isTerminal(it.Status) {
				q.mu.Unlock()
				return it, true
			}
		} else {
			q.mu.Unlock()
			return Item{}, false
		}
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return Item{}, false
		case <-q.stop:
			return Item{}, false
		case <-t.C:
		}
	}
}

// List 返回队列快照（**最新加入的在前**）：界面第一眼看到的是刚提交的那批。
// SetProgress 记录「这条任务下到哪了」。由下载器的进度回调驱动（见
// downloader.SetProgressReporter），key 就是任务 id。
//
// 速度用滑动平均：CDN 的写入是一阵一阵的，瞬时速度会让「预计剩余」疯狂跳。
func (q *Queue) SetProgress(key string, done, total int64) {
	if key == "" {
		return
	}
	q.progMu.Lock()
	defer q.progMu.Unlock()
	if q.prog == nil {
		q.prog = map[string]*progressSample{}
	}
	now := time.Now()
	s := q.prog[key]
	if s == nil {
		q.prog[key] = &progressSample{done: done, total: total, at: now, lastAt: now}
		return
	}
	if dt := now.Sub(s.lastAt); dt >= 300*time.Millisecond && done >= s.done {
		inst := int64(float64(done-s.done) / dt.Seconds())
		if s.speed == 0 {
			s.speed = inst
		} else {
			// 0.6 新 / 0.4 旧：既跟得上速度变化，又不会被单次抖动带跑。
			s.speed = int64(0.6*float64(inst) + 0.4*float64(s.speed))
		}
		s.done = done
		s.lastAt = now
	}
	s.total = total
	s.at = now
}

// SetProgressSource 记下「这条任务此刻在打哪条源」（由取音计划在每次切候选时上报）。
// 单独一个方法而不是塞进 SetProgress：切源时还没有字节进度，两条信息各自独立。
func (q *Queue) SetProgressSource(key, source string) {
	if key == "" || source == "" {
		return
	}
	q.progMu.Lock()
	defer q.progMu.Unlock()
	if q.prog == nil {
		q.prog = map[string]*progressSample{}
	}
	s := q.prog[key]
	if s == nil {
		now := time.Now()
		q.prog[key] = &progressSample{source: source, at: now, lastAt: now}
		return
	}
	s.source = source
}

// clearProgress 在一条任务结束时清掉它的进度（失败/成功/停止都一样）。
func (q *Queue) clearProgress(key string) {
	q.progMu.Lock()
	delete(q.prog, key)
	q.progMu.Unlock()
}

// progressOf 取某条任务的进度快照。
func (q *Queue) progressOf(key string) (ProgressInfo, bool) {
	q.progMu.Lock()
	defer q.progMu.Unlock()
	s := q.prog[key]
	if s == nil {
		return ProgressInfo{}, false
	}
	info := ProgressInfo{Done: s.done, Total: s.total, SpeedBps: s.speed, Source: s.source}
	if s.total > 0 {
		info.Percent = int(float64(s.done) / float64(s.total) * 100)
		if info.Percent > 100 {
			info.Percent = 100
		}
	}
	if s.total > 0 && s.speed > 0 && s.total > s.done {
		info.EtaSec = int((s.total - s.done) / s.speed)
	}
	return info, true
}

func (q *Queue) List() []Item {
	q.mu.Lock()
	out := make([]Item, len(q.items))
	copy(out, q.items)
	q.mu.Unlock()
	// 执行顺序：pending 按队列内部顺序（claimNext 就是从头扫）编号，
	// 1 = 下一个会被领走的那条。
	pos := 0
	for i := range out {
		if out[i].Status == StatusPending {
			pos++
			out[i].QueuePos = pos
		}
		if out[i].Status == StatusDownloading {
			if pi, ok := q.progressOf(out[i].ID); ok {
				p := pi
				out[i].Progress = &p
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].AddedAt != out[j].AddedAt {
			return out[i].AddedAt > out[j].AddedAt
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// Stats 返回队列概况。
func (q *Queue) Stats() Stats {
	q.mu.Lock()
	defer q.mu.Unlock()
	var s Stats
	for i := range q.items {
		s.add(q.items[i].Status)
	}
	s.QueuePaused = q.paused
	return s
}

// Paused 报告整队是否处于「暂停全部」。
func (q *Queue) Paused() bool { return q.isPaused() }

func (q *Queue) isPaused() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.paused
}

func isActive(status string) bool {
	switch status {
	case StatusPending, StatusDownloading, StatusPaused:
		return true
	}
	return false
}

func isTerminal(status string) bool {
	switch status {
	case StatusSuccess, StatusFailed, StatusStopped:
		return true
	}
	return false
}

// rankStatus 用于「同一 client_id 有多条历史时该认哪条」：在跑的优先，
// 其次失败/停止（用户可能想重试），最后才是成功的历史记录。
func rankStatus(status string) int {
	switch status {
	case StatusDownloading:
		return 5
	case StatusPending:
		return 4
	case StatusPaused:
		return 3
	case StatusFailed, StatusStopped:
		return 2
	default:
		return 1
	}
}

func trackKey(it Item) string {
	return strings.TrimSpace(it.Name) + "\x00" + strings.TrimSpace(it.Singer)
}

// orDash 日志里的空值统一显示为「未指定」，避免出现「档位 ，平台 ）」这种断句。
func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "未指定"
	}
	return v
}

// briefSize 把字节数写成日志易读的形式（<1MB 用 KB）。
func briefSize(n int64) string {
	switch {
	case n <= 0:
		return "大小未知"
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%dKB", n/1024)
	}
}

// briefDur 把耗时压成「12s」「1m23s」这种一眼能读的形式。
func briefDur(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.0fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}
