package api

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"fn-lx-player/pkg/account"
	"fn-lx-player/pkg/ai"
	"fn-lx-player/pkg/applog"
	"fn-lx-player/pkg/appupdate"
	"fn-lx-player/pkg/assistant"
	"fn-lx-player/pkg/backenddl"
	"fn-lx-player/pkg/bridge"
	"fn-lx-player/pkg/charts"
	"fn-lx-player/pkg/config"
	"fn-lx-player/pkg/downloader"
	"fn-lx-player/pkg/downloadqueue"
	"fn-lx-player/pkg/fnos"
	"fn-lx-player/pkg/library"
	"fn-lx-player/pkg/monitor"
	"fn-lx-player/pkg/nameparse"
	"fn-lx-player/pkg/nas"
	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/push"
	"fn-lx-player/pkg/security"
	"fn-lx-player/pkg/sources"
	"fn-lx-player/pkg/takeover"
	"fn-lx-player/pkg/useragent"

	"fn-lx-player/pkg/intercept"
)

// CurrentVersion 应用版本号。发布新版本时与 fpk-package/manifest 的 version 同步修改。
const CurrentVersion = "2.42.0"

// CurrentAppName 对外暴露的应用标识，必须与 fpk-package/manifest 的 appname 一致。
//
// ⚠️ 与 Go module 名 `fn-lx-player` **不是一回事** —— 那是 import 路径，不要动。
// 显示名已更名为「曲率」；技术标识仍是 yinshu-ai（与 fpk manifest 的 appname 一致，
// 保持不动是为了让飞牛应用中心把它认成同一个应用的**升级**）。与更早的「极光音乐」(fn-lx-player) 是两个独立应用。
const CurrentAppName = "yinshu-ai"

func init() {
	_ = mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".css", "text/css; charset=utf-8")
	_ = mime.AddExtensionType(".html", "text/html; charset=utf-8")
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
	_ = mime.AddExtensionType(".png", "image/png")
	_ = mime.AddExtensionType(".json", "application/json; charset=utf-8")
}

type Server struct {
	cfgMgr     *config.ConfigManager
	sourcesMgr *sources.Manager
	chartMgr   *charts.ChartManager
	downloader *downloader.Downloader
	bridge     *bridge.Handler
	staticFS   fs.FS

	// 歌单监控
	monitorStore *monitor.Store
	monitorAPI   *monitor.Handler
	scheduler    *monitor.Scheduler

	discoveredMu sync.Mutex
	discovered   map[string]*discoveredPayload

	// 整理 / 去重 / AI
	libIndex *library.Index
	aiClient *ai.Client
	aiCfgMu  sync.Mutex
	// 用户自定义的命名解析规则（AI 生成的正则），优先于内置启发式
	nameRules *nameparse.Store
	// aiBackupRoot 补全任务的备份根目录（<dataDir>/ai_backup），供「撤销」还原
	aiBackupRoot string

	// AI 助手（2026-10-26 新增）：会话/设置/操作确认的运行时。
	// 懒构造（首次请求时建），构造时需要 aiClient 已就绪 —— 两者都在 NewServer 里初始化。
	assistantRT *assistant.Runtime
	assistantMu sync.Mutex

	// 第三方平台账号（扫码登录，凭据 0600 落盘）
	accountStore *account.Store

	// 推送任务：账号歌单 → 飞牛音乐歌单
	pushStore  *push.Store
	pushRunner *push.Runner
	// snapSched 定时快照调度（用户 2026-10-24「增加定时快照」）。nil = 没启动。
	snapSched *snapshotScheduler

	// 网页端下载队列的持久化（原来只存浏览器 localStorage，换设备就没了）
	downloadQueue *downloadqueue.Store
	// appUpdate 是应用内更新（检查/下载/安装）的唯一入口；进度与安装状态是
	// 进程级状态，因此挂在 Server 上而不是每个请求新建。
	appUpdate *appupdate.Manager

	// 后端托管的下载队列（关网页也照下，见 pkg/backenddl）。
	// nil = 本进程没有启动 worker；接口会明确回「不可用」，而不是假装受理。
	backendDL *backenddl.Queue
	// backendCfg 是取音能力（渠道/候选）的现取配置：渠道开关、洛雪宿主状态
	// 都可能在运行中变化，所以不缓存 Availability，而是每次调用时现算。
	backendCfg backenddl.FetcherConfig

	// 自动下载记录（飞牛页面触发的收藏 / 加歌单 / 点下载那批），见 pkg/online/autolog.go。
	//
	// 写入方是**拦截层**（只有它知道这些下载），这里只读与清 —— 见
	// pkg/api/autodownload.go 顶部那段。nil = 记录功能降级（接口会明说）。
	autoLog *online.AutoLog

	// 音乐入口接管（可选能力，默认关闭）。nil = 本进程未开启。
	takeoverMgr *takeover.Manager
	// takeoverErr 记录「环境变量开了接管、但本次没能接管成功」的原因。
	//
	// 没有它的时候，接管失败和没开启在 /api/takeover/status 上长得一模一样
	// （都是 enabled:false + 「设 QULV_TAKEOVER=1 后重启」），真机上排查时
	// 会往「环境变量没生效」的方向白跑 —— 实际原因是别处（例如 rename 跨文件系统）。
	takeoverErr string
	// musicdlStatus 返回 musicdl sidecar 的状态（见 pkg/api/musicdl.go）。
	// 是函数而不是结构体：状态在变（准备中 / 就绪 / 失败），必须是**现取**的。
	musicdlStatus func() map[string]any
	// musicdlClientFn 返回 sidecar 客户端（nil = 没开）。同样是函数：客户端会在
	// 配置变化时重建（见 pkg/api/musicdl.go）。
	musicdlClientFn func() *online.MusicDL
	// musicdlRestart 让界面上的「重试启动」能真的把挂掉的 sidecar 拉起来。
	musicdlRestart func()
	// 试运行（预览一个未启用的源）的三个动作，见 pkg/api/musicdl.go 的
	// handleMusicDLPreview。都是函数：状态在变（进程准备中 / 就绪 / 失败），
	// 而且**必须**现取 —— 抓一份就等于永远指向启动时的那一刻。
	musicdlPreviewStart  func(source string) (map[string]any, error)
	musicdlPreviewStatus func() map[string]any
	musicdlPreviewStop   func() map[string]any

	// 服务端洛雪宿主（见 pkg/api/lxhost.go）。
	//
	// 两个函数 = 「看状态」与「动它」：宿主是个 Node 子进程，只写配置不会让它
	// 起来或停下，所以除了只读状态还必须有一个真的起停动作 —— 与 musicdl 的
	// SetMusicDL / SetMusicDLRestart 同构。
	lxHostStatus func() map[string]any
	lxHostApply  func(enabled bool, port int) error

	// 「替换音质」的四个动作（见 pkg/api/quality.go）。四个都要传：
	// 起任务/看状态/收回/执行替换是一件事的四个面，分开注册只会出现
	// 「能扫不能换」这种半截能力。
	qualityStart   func(mode string, limit int, refresh bool) (intercept.QualityStatus, error)
	qualityStatus  func() intercept.QualityStatus
	qualityStop    func() intercept.QualityStatus
	qualityReplace func(r *http.Request, paths []string) (any, error)

	// 歌曲修复（v2.35.0）的两个动作：扫坏文件 + 用挑中的候选覆盖。
	repairScan    func(r *http.Request, dir string) (intercept.RepairScanResult, error)
	repairReplace func(r *http.Request, req intercept.TrackReplaceRequest) (intercept.TrackReplaceResult, error)

	// 绑定 Live 候选与用户查看时的本地文件，避免替换到已变化的目标。
	livePreviews livePreviewStore

	// 候选可用性预检（v2.37.0）：只解析不下载，用来在列表里提前标出「点了会失败」的版本。
	repairProbe func(r *http.Request, items []intercept.TrackProbeItem) []intercept.TrackProbeResult

	// 补全整理页头的常驻进度（v2.37.0，见 tidy_progress.go）。
	// 只存一个来源接口：音频/音质两类的「现场扫描结论」都从拦截层的落盘缓存里读，
	// 索引口径（元数据）直接用本包里的 libraryIndex()，不需要它。
	tidyProgress TidyProgressSource

	// 后台「音质补强」的设置面（见 pkg/api/quality_autoupgrade.go，v2.22）。
	//
	// 为什么需要这三个而不是只走 /api/config：用户要的不只是「存下来」，
	// 还要**看见**它在跑（这一轮派了几首、下次什么时候跑、还剩多少欠账）。
	// 那部分是进程内的活状态，config 里没有。
	upgradeStatus func() map[string]any
	upgradeReload func() // 设置改完让轮子立刻按新值重排（内存 → 运行态）
	upgradeRun    func(clearCooldown bool) (dispatched int, pending int, err string)

	// 每日推荐预构建的设置面（见 pkg/api/daily_prebuild.go / pkg/intercept/daily_prebuild.go）。
	//
	// 与 upgrade* 同一个理由：开关要落盘、循环要重排、状态要能看见。
	dailyPrebuildReload  func()
	dailyPrebuildRunning func() bool

	// 洛雪取音的按源冷却快照（见 pkg/api/lxcool.go / pkg/intercept/lxhealth.go）。
	lxCoolSnapshot func() []intercept.LxCoolInfo
	// 洛雪音源脚本的成功率快照（见 pkg/api/lxscripts.go / pkg/intercept/lxscriptstats.go）。
	lxScriptsSnapshot func() []intercept.LxScriptInfo
	// 「同名同版」候选检索：Live 替换的候选列表要能看见洛雪 / 外挂池里的同一份录音
	// （见 pkg/intercept 的 SameRecordingCandidates）。nil = 只列网易云核验过的原唱版。
	sameRecordingSearch func(ctx context.Context, title, artist string, wantSec int) []online.Track

	apiToken string
	// authMode 生效的鉴权模式（none / lan / token），由 FN_AUTH_MODE + FN_API_TOKEN 解析
	authMode string
	// trustedCIDRs = FN_TRUSTED_CIDRS 追加的信任网段，lan 模式下这些来源免 Token
	trustedCIDRs []*net.IPNet
	corsOrigins  []string
	startedAt    time.Time

	// pushOnlineSink 把推送时「曲库里没有 / 版本不同」的曲目写成**在线条目**，
	// 飞牛页面里显示完整歌单（用户 2026-11-21 的要求）。
	// 由 main.go 注入（server.PushOnlineSink = ic.AddSharedPlaylistTracks），
	// 没注入时推送会照常执行，只是只把曲库命中的曲目写进官方歌单。
	pushOnlineSink func(playlistGUID string, tracks []online.Track) (int, error)
}

// effectiveAuthMode 返回生效的鉴权模式。字段没初始化时按 FN_API_TOKEN 推断，
// 这样零值 Server（测试里常见）也不会莫名其妙放开。
func (s *Server) effectiveAuthMode() string {
	if s.authMode != "" {
		return s.authMode
	}
	return ResolveAuthMode("", s.apiToken)
}

// AuthSummary 启动日志用：模式 + 一句话说明 + 追加的信任网段
func (s *Server) AuthSummary() string {
	mode := s.effectiveAuthMode()
	out := mode + "（" + authModeNote(mode) + "）"
	if extra := TrustedCIDRStrings(s.trustedCIDRs); len(extra) > 0 {
		out += " 额外信任网段: " + strings.Join(extra, ", ")
	}
	return out
}

// authModeNote 给 /api/health 用的一句话说明：当前模式到底放行了谁。
func authModeNote(mode string) string {
	switch mode {
	case AuthModeToken:
		return "所有非公开接口都需要 X-API-Token（或 ?token=）"
	case AuthModeNone:
		return "完全不校验：任何能连上本机端口的人都能读写曲库"
	default:
		return "本机/内网/容器地址免校验，其它来源必须带 Token"
	}
}

func NewServer(cfgMgr *config.ConfigManager, sourcesMgr *sources.Manager, staticFS fs.FS) *Server {
	dl := downloader.NewDownloader(cfgMgr)

	// 监控数据与配置同处应用数据目录，便于整体备份
	mStore := monitor.NewStore(cfgMgr.DataDir())
	mHandler := monitor.NewHandler(mStore, nil)

	s := &Server{
		cfgMgr:       cfgMgr,
		sourcesMgr:   sourcesMgr,
		chartMgr:     charts.NewChartManager(),
		downloader:   dl,
		bridge:       bridge.NewHandler(bridge.NewManager()),
		staticFS:     staticFS,
		monitorStore: mStore,
		monitorAPI:   mHandler,
		discovered:   make(map[string]*discoveredPayload),
		corsOrigins:  CORSOrigins(),
		startedAt:    time.Now(),
	}

	// 鉴权：FN_API_TOKEN（凭据）+ FN_AUTH_MODE（none/lan/token，空=auto）
	// + FN_TRUSTED_CIDRS（lan 模式下额外信任的来源，逗号分隔的 IP/CIDR）
	s.apiToken = APIToken()
	s.authMode = ResolveAuthMode(AuthModeEnv(), s.apiToken)
	s.trustedCIDRs = ParseTrustedCIDRs(TrustedCIDRsEnv())

	// 加载目录扫描结果缓存：NAS 页打开时命中缓存即不再全盘重扫
	nas.InitScanCache(cfgMgr.DataDir())

	// 把配置里的手工飞牛令牌注入运行时（非空时优先于环境变量与数据库）。
	// 用户通过 POST /api/fnos/token 改动时会立即重新注入，不用重启。
	fnos.SetManualToken(cfgMgr.Get().FnosToken)

	// 启动即恢复日志落盘（2026-10-26 用户口径「设置增加日志存储位置」，
	// 2026-11-01 改成默认开）。设置过的用户，落盘要跨重启持续生效。
	// 目录失效（被删/权限变了）不拦启动 —— 内存日志照常可用，只记一条原因。
	//
	// 判据统一走 cfgMgr.EffectiveLogDir()：用户没自定义时它给 <数据目录>/logs，
	// 关掉落盘时给空串（见 config.LogDiskEnabled 上的说明）。
	if dir := cfgMgr.EffectiveLogDir(); dir != "" {
		if err := applog.EnableFile(dir); err != nil {
			log.Printf("[applog] 日志落盘目录不可用，继续只写内存: %v", err)
		} else {
			log.Printf("[applog] 运行日志同时落盘到 %s", applog.FilePath())
		}
	}

	// 注入调度：发现走「浏览器上报」，下载复用既有下载器
	mHandler.SetDispatcher(&monitorDispatcher{srv: s})
	s.scheduler = monitor.NewScheduler(mHandler, mStore, time.Minute)

	// 曲库增量索引与 AI 客户端
	s.libIndex = library.NewIndex(cfgMgr.DataDir())
	// 索引比下载器晚构造（下载器在 :179），所以在这里补接线：让 /download/song 与
	// /download/check 能认出「下载目录之外、但曲库里已有」的歌，避免重复下载。
	s.attachDownloadLibraryIndex()
	s.aiClient = ai.NewClient(ai.DefaultConfig())
	s.loadAIConfig()

	// 用户自定义的命名解析规则（AI 生成或手写），与配置同目录便于整体备份
	s.nameRules = nameparse.NewStore(filepath.Join(cfgMgr.DataDir(), "name_rules.json"))

	// 补全改文件前的备份根目录 —— 「撤销上一次补全」从这里还原
	s.aiBackupRoot = filepath.Join(cfgMgr.DataDir(), "ai_backup")

	// 第三方平台账号（与配置同目录，便于整体备份）
	s.accountStore = account.NewStore(cfgMgr.DataDir())

	// 推送任务（账号歌单 → 飞牛音乐歌单），调度器随服务启动
	s.pushStore = push.NewStore(cfgMgr.DataDir())
	s.pushRunner = push.NewRunner(s.pushStore, s.accountStore)
	// 定时/手动推送也要带上本地曲库索引（预览路径一直有，真推路径以前漏了 ——
	// 于是「本地已下好」的歌在真推时仍被判缺失，见 pkg/push/runner.go SetLocalIndex）。
	// 传闭包而不是快照：曲库会随扫描/下载变化，抓一份就等于停在启动那一刻。
	s.pushRunner.SetLocalIndex(func() []push.LocalTrack {
		if fn := s.localTrackSnapshot(); fn != nil {
			return fn()
		}
		return nil
	})
	// 在线条目写入通道：推送时「曲库里没有 / 版本不同」的曲目会写成在线条目，
	// 飞牛页面显示完整歌单（用户 2026-11-21 的要求）。main.go 注入。
	// 用惰性闭包读 s.pushOnlineSink —— 它是在 NewServer 返回后才由 SetPushOnlineSink
	// 设置的，直接传字段值这里还是 nil。
	s.pushRunner.SetOnlineSink(func(playlistGUID string, tracks []online.Track) (int, error) {
		if s.pushOnlineSink == nil {
			return 0, nil
		}
		return s.pushOnlineSink(playlistGUID, tracks)
	})
	s.downloadQueue = downloadqueue.NewStore(cfgMgr.DataDir())
	s.appUpdate = newAppUpdateManager(cfgMgr)
	s.pushRunner.Start(time.Minute)

	// 定时快照：默认关，开着时按配置的间隔自动拍（见 library_snapshot_schedule.go）。
	s.snapSched = newSnapshotScheduler(s)
	s.snapSched.Start()

	// 曲库重扫的节流状态落盘：`lastRun` 只存内存的话进程重启就归零，
	// 重启后 30 秒又能扫一次（真机「音乐任务一直在扫」的成因之一）。
	// 见 pkg/fnos/rescan.go 的 SetStatePath。
	fnos.SetRescanStatePath(filepath.Join(cfgMgr.DataDir(), "fnos_rescan.json"))

	return s
}

// StartScheduler 启动监控调度（由 main 在服务就绪后调用）
func (s *Server) StartScheduler() {
	if s.scheduler != nil {
		s.scheduler.Start()
	}
}

// StopScheduler 停止监控调度与推送调度
func (s *Server) StopScheduler() {
	if s.scheduler != nil {
		s.scheduler.Stop()
	}
	if s.pushRunner != nil {
		s.pushRunner.Stop()
	}
	if s.snapSched != nil {
		s.snapSched.Stop()
	}
	// 待执行的重扫定时器一并取消（`StopLibraryRescan` 以前是没人调的死代码）
	fnos.StopLibraryRescan()
}

func (s *Server) Router() http.Handler {
	mux := http.NewServeMux()

	// API 路由全部登记在 routes.go 的 routeTable 里，这里只按表挂载。
	// 表与 /api/catalog 的一致性由 catalog_routes_test.go 把关。
	for _, rt := range routeTable {
		mux.HandleFunc(rt.Path, rt.Handler(s))
	}

	// 以下静态兜底不进 routeTable：它不是 /api 接口，也不必出现在目录里。
	if s.staticFS != nil {
		fileServer := http.FileServer(http.FS(s.staticFS))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/")
			if path == "" {
				path = "index.html"
			}

			// 未知 API 路径不应回落到前端页面：否则调用方会拿到 200 + HTML，
			// 误以为接口调用成功。统一返回 404 JSON 并提示查阅接口目录。
			if strings.HasPrefix(path, "api/") {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"code":    404,
					"message": "接口不存在: /" + path + "。请调用 GET /api/catalog 获取全部可用接口。",
				})
				return
			}

			f, err := s.staticFS.Open(path)
			if err != nil {
				// SPA fallback to index.html
				indexFile, err := s.staticFS.Open("index.html")
				if err != nil {
					http.NotFound(w, r)
					return
				}
				defer indexFile.Close()
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
				w.Header().Set("Pragma", "no-cache")
				w.Header().Set("Expires", "0")
				_, _ = io.Copy(w, indexFile)
				return
			}
			_ = f.Close()

			if path == "index.html" {
				w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
				w.Header().Set("Pragma", "no-cache")
				w.Header().Set("Expires", "0")
			} else if strings.HasPrefix(path, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				setStaticImageCache(w, path)
			}
			fileServer.ServeHTTP(w, r)
		})
	}

	// 中间件顺序：剥网关前缀 → CORS（含 preflight 短路）→ 鉴权 → 路由
	//
	// 剥前缀必须在最外层：微应用形态下网关把 `/app/yinshu-ai/api/...` 转发过来，
	// 而 `authMiddleware` 是按 `r.URL.Path` 精确匹配 publicPaths（`/api/health` 等）
	// 的 —— 不先剥，探活接口会被当成未知路径要求鉴权。见 gateway.go。
	return stripGatewayPrefix(s.corsMiddleware(s.authMiddleware(mux)))
}

// setStaticImageCache 给 index.html / assets/ 之外的静态文件补缓存头。
//
// 为什么要有（2026-11-03 用户「应用图标有时能显示、有时不能」）：
// 以前除了 index.html 与 assets/，其余静态文件**一个缓存头都不发**，
// 于是每个浏览器/WebView 各自决定怎么缓存 favicon 与 logo —— 有的每次都重新拉，
// 有的（尤其是飞牛微应用的内嵌 WebView）干脆用很久以前的那一份，
// 表现就是「图标时好时坏、清了缓存才好」。
//
// 分三类，按「内容会不会变」定：
//
//	· 图片 / 字体 / svg：地址固定（favicon.png、logo.png）→ 只给 short，
//	  必须配合前端 index.html 里的 ?v= 版本参数换地址，否则改了图用户看不到；
//	· 其它静态资源：保守地用 no-cache，每次带 ETag 回来问一下，命中就 304。
//
// 这里只设 Cache-Control；Last-Modified/ETag/304 由 http.ServeContent
// （http.FileServer 内部）按文件 mtime 自己发，不需要重复实现。
func setStaticImageCache(w http.ResponseWriter, path string) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".ico", ".svg", ".woff", ".woff2", ".ttf":
		w.Header().Set("Cache-Control", "public, max-age=86400")
	default:
		w.Header().Set("Cache-Control", "no-cache")
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"code":   200,
		"status": "ok",
		"data": map[string]interface{}{
			"app":              "qulv (yinshu-ai)",
			"version":          CurrentVersion,
			"uptime_seconds":   int(time.Since(s.startedAt).Seconds()),
			"auth_mode":        s.effectiveAuthMode(),
			"auth_note":        authModeNote(s.effectiveAuthMode()),
			"trusted_cidrs":    TrustedCIDRStrings(s.trustedCIDRs),
			"cors_origins":     s.corsOrigins,
			"bridge":           s.bridge.StatsSnapshot(),
			"catalog_endpoint": "/api/catalog",
		},
	})
}

// handleUIPrefs 读写「窗口记忆」（各页面点击状态）。
//
// 前端各页面的选中状态（发现页 Tab、榜单平台、搜索平台、NAS 目录、播放模式、
// 当前音源）原来只存在浏览器 localStorage，换浏览器/清缓存就丢，多端也不共享。
// 这里把它们落到应用数据目录的 ui_prefs.json，供 GET/POST /api/ui-prefs 读写。
func (s *Server) handleUIPrefs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch r.Method {
	case http.MethodGet:
		all := s.cfgMgr.UIPrefs().All()
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"code":    200,
			"message": "ok",
			"data":    all,
		})
	case http.MethodPost:
		var patch map[string]json.RawMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&patch); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(patch) > 64 {
			http.Error(w, "窗口记忆键过多（上限 64）", http.StatusBadRequest)
			return
		}
		if err := s.cfgMgr.UIPrefs().Merge(patch); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		all := s.cfgMgr.UIPrefs().All()
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"code":    200,
			"message": "ok",
			"data":    all,
		})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleLogs 读取 / 清空后端日志缓冲。
//
// GET    /api/logs?limit=200   读取最近若干条
// DELETE /api/logs             清空
//
// 内存环形缓冲只保留最近若干条；默认同时落盘到应用数据目录的 logs/，
// 按大小自动轮转、重启后仍可排查。用户可在设置中关闭落盘或更换目录。
func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch r.Method {
	case http.MethodGet:
		// ?format=zip 走打包导出（日志 + 环境信息 + 脱敏配置），见 logs_export.go。
		// 放在同一个路由上而不是新开 /api/logs/export：中文注释里那句「一次点击就能
		// 带走全部现场」不需要第二条接口，也省掉 catalog 的登记与一致性测试的面。
		if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("format")), "zip") {
			s.handleLogsExport(w, r)
			return
		}
		limit := 200
		if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 2000 {
				limit = n
			}
		}
		entries := applog.Default().Recent(limit)
		disk := applog.Status()
		hint := "日志只保留在内存里,重启应用即清空。"
		if disk.Enabled && disk.Path != "" {
			hint = "内存里留最近 " + strconv.Itoa(applog.Default().Len()) + " 条，同时落盘到 " + disk.Path + "（按大小自动轮转，重启不清空）。"
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code": 200, "message": "ok",
			"data": map[string]interface{}{
				"entries":      entries,
				"count":        len(entries),
				"total":        applog.Default().Len(),
				"log_file":     disk.Path,
				"hint":         hint,
				"disk_enabled": disk.Enabled,
				"disk_path":    disk.Path,
				"disk_size":    disk.Size,
				"disk_error":   disk.LastErr,
			},
		})
	case http.MethodDelete:
		applog.Default().Clear()
		writeJSON(w, http.StatusOK, map[string]interface{}{"code": 200, "message": "已清空"})
	case http.MethodPost:
		// 网页端上报前端错误（见 frontend/src/services/appLog.js）。
		// 与后端日志汇到同一个缓冲区 —— 排查一次操作失败时，
		// 服务端和浏览器两侧的信息落在同一条时间轴上。
		var req struct {
			Source  string `json:"source"`
			Level   string `json:"level"`
			Message string `json:"message"`
			// At 浏览器侧的绝对时刻（RFC3339，带 offset）。可省：老客户端不传，
			// 后端就用服务器时钟。与服务器时钟相差超过 1 分钟才采用（见 applog.AddFromAt）。
			At string `json:"at"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			errJSON(w, http.StatusBadRequest, "请求体不是合法 JSON")
			return
		}
		if strings.TrimSpace(req.Message) == "" {
			errJSON(w, http.StatusBadRequest, "message 不能为空")
			return
		}
		applog.Default().AddFromAt(req.Source, req.Level, req.Message, req.At)
		writeJSON(w, http.StatusOK, map[string]interface{}{"code": 200, "message": "ok"})
	default:
		errJSON(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleLogsConfig 读取 / 设置日志落盘（2026-10-26 用户口径「设置增加日志存储位置」，
// 2026-11-01 用户口径「出了问题必须能追查」——改成默认开、可关、可换目录）。
//
// GET  /api/logs/config → { enabled, log_dir, effective_dir, log_file }
// POST /api/logs/config body { enabled?, log_dir? }
//
//	· enabled:true/false 开/关落盘；缺省 = 不改（老调用方只传 log_dir 照旧能用）
//	· log_dir:传路径 = 用这个目录；传空串 = 回到默认位置（<数据目录>/logs）
//	· 关掉落盘时 log_dir 仍然保存下来 —— 下次打开还是上次那个位置，不用重填
//
// 自定义目录的校验与下载/缓存目录同一条红线（绝对路径 + NAS 存储卷内），非法 400。
// 默认位置（数据目录下）不经这条校验：那是应用自己的目录，不涉及用户音乐库授权。
//
// ⚠️ 顺序：**先落配置、再切实例**。反过来的话，配置保存失败（磁盘满、只读）
// 会出现「文件句柄已经切到新目录、配置里还是旧的」，重启后又跳回去。
func (s *Server) handleLogsConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch r.Method {
	case http.MethodGet:
		cfg := s.cfgMgr.Get()
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code": 200, "message": "ok",
			"enabled":       cfg.LogDiskOn(),
			"log_dir":       cfg.LogDirPath(),
			"effective_dir": s.cfgMgr.EffectiveLogDir(),
			"log_file":      applog.FilePath(),
		})
	case http.MethodPost:
		var req struct {
			Enabled *bool   `json:"enabled"`
			LogDir  *string `json:"log_dir"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			errJSON(w, http.StatusBadRequest, "请求体不是合法 JSON")
			return
		}
		// 自定义目录要先过红线校验（默认位置不走这里，见函数注释）。
		if req.LogDir != nil {
			if dir := strings.TrimSpace(*req.LogDir); dir != "" {
				if err := downloader.ValidateNasDir(dir, "日志目录"); err != nil {
					errJSON(w, http.StatusBadRequest, err.Error())
					return
				}
			}
		}

		patch := config.AppConfig{LogDiskEnabled: req.Enabled, LogDir: req.LogDir}
		if err := s.cfgMgr.Update(patch); err != nil {
			errJSON(w, http.StatusInternalServerError, "保存日志设置失败: "+err.Error())
			return
		}

		// 配置已经落盘 → 现在按生效值切实例（开/关/换目录都即时生效，不用重启）。
		dir := s.cfgMgr.EffectiveLogDir()
		if err := applog.EnableFile(dir); err != nil {
			// 配置里留着这个目录，但实际写不进去 —— 说清是哪一步失败的，
			// 别只说「无法创建」让用户去猜是权限还是路径。
			errJSON(w, http.StatusBadRequest, "日志目录无法写入（检查权限）: "+err.Error())
			return
		}
		cfg := s.cfgMgr.Get()
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code": 200, "message": "ok",
			"enabled":       cfg.LogDiskOn(),
			"log_dir":       cfg.LogDirPath(),
			"effective_dir": dir,
			"log_file":      applog.FilePath(),
		})
	default:
		errJSON(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// 鉴权模式的解析/说明见 middleware.go 顶部的「鉴权模式」注释与 authModeNote()。

// handleMonitorSubroutes 分发 /api/monitors/{id}[/action] 下的子路由
func (s *Server) handleMonitorSubroutes(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case strings.HasSuffix(path, "/run"):
		s.monitorAPI.HandleRun(w, r)
	case strings.HasSuffix(path, "/stop"):
		s.monitorAPI.HandleStop(w, r)
	case strings.HasSuffix(path, "/discover"):
		s.HandleDiscover(w, r)
	default:
		s.monitorAPI.HandleMonitorDetail(w, r)
	}
}

// derefIntOrZero 取指针指向的值，nil 当成 0（「没给」）。
// 用在 /api/config 的 overwrite 键上：`null` 与「不发这个键」同义，都表示回到默认。
func derefIntOrZero(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// mergeConfigPatch 把「本次请求的 patch」叠到「当前完整配置 next」上。
//
// 为什么需要它：overwrite 分支要求把整份配置交给 Update（否则 0 / 空表会被
// 补丁语义当成「没传」），但整份配置是从 Get() 读的**旧值**，同一个请求里
// 带的其它字段（比如 update_github_token）就会一起丢掉 —— 实测过。
//
// 合并规则：patch 里「有内容」的字段覆盖 next，其余保持 next。
// 用 JSON 往返判别「有没有内容」，和 Update 的补丁语义同一套口径：
// 带 omitempty 的零值 / 空串 / nil 都算没传。
func mergeConfigPatch(next, patch config.AppConfig) config.AppConfig {
	// 只取 patch 里有内容的键，再解回结构体；解出来的零值项不会覆盖任何东西。
	raw, err := json.Marshal(patch)
	if err != nil {
		return next
	}
	var only map[string]json.RawMessage
	if err := json.Unmarshal(raw, &only); err != nil {
		return next
	}
	base, err := json.Marshal(next)
	if err != nil {
		return next
	}
	var merged map[string]json.RawMessage
	if err := json.Unmarshal(base, &merged); err != nil {
		return next
	}
	for k, v := range only {
		merged[k] = v
	}
	out, err := json.Marshal(merged)
	if err != nil {
		return next
	}
	var res config.AppConfig
	if err := json.Unmarshal(out, &res); err != nil {
		return next
	}
	return res
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch r.Method {
	case http.MethodGet:
		cfg := redactConfig(s.cfgMgr.Get())
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"code":    200,
			"message": "ok",
			"data":    cfg,
			"config":  cfg,
		})
	case http.MethodPost:
		var patch config.AppConfig
		raw, rerr := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if rerr != nil {
			http.Error(w, rerr.Error(), http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal(raw, &patch); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// ⚠️ `Update` 对 FnosToken 是**无条件覆盖**（空串就表示清除令牌），
		// 而这里收到的是一份**局部 patch**：不补这一步，用户改个主题就会把
		// 手工飞牛令牌悄悄清掉。所以 body 里没出现 fnos_token 就沿用当前值。
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(raw, &keys); err == nil {
			if _, ok := keys["fnos_token"]; !ok {
				patch.FnosToken = s.cfgMgr.Get().FnosToken
			}
		}
		// 目录类设置（下载目录 / 缓存目录）要成对校验：请求体是**局部 patch**，
		// 只带其中一个时，另一个必须用当前生效值补齐才判得准 —— 否则
		// 「只改下载目录，正好撞上已有的缓存目录」会被放过去。
		eff := s.cfgMgr.Get()
		if patch.DownloadDir != "" {
			eff.DownloadDir = patch.DownloadDir
		}
		if patch.CacheDir != nil {
			eff.CacheDir = patch.CacheDir
		}
		if msg := eff.ValidateDirs(); msg != "" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"code": 400, "message": msg})
			return
		}

		// ── overwrite 钥匙：榜单显示首数、清空 GitHub token、清空更新代理 ──
		//
		// 为什么要专门一套：ChartSize / ChartSizes 带 omitempty，0 和空表在 Go 的
		// 解码里和「没传这个键」长得一模一样，补丁语义会把「改回默认」永远吃掉；
		// UpdateGitHubToken 也是同理（空串 = 「没传」）。所以前端在这些情况下改发
		// `*_overwrite` 键，这里翻译成「整份配置 + 显式覆盖意图」再交给 Update。
		//
		// 关键：**所有覆盖意图必须在同一块里组装同一份 next**。曾经拆成两个 if，
		// 后一个 `patch = next` 用 Get() 的旧值把前一个的修改整个盖掉，
		// 表现为「同一次请求里只生效最后一个」（实测过：token 丢失、首数清不掉）。
		if err := json.Unmarshal(raw, &keys); err == nil {
			_, hasSize := keys["chart_size_overwrite"]
			_, hasSizes := keys["chart_sizes_overwrite"]
			_, hasClearTok := keys["update_token_clear"]
			_, hasClearProxy := keys["update_clear_proxy"]
			// 镜像清单本身走 patch 的普通字段（update_mirrors 有指针，给键=整体替换），
			// 只有「恢复默认」需要 overwrite 块。
			_, hasResetMirrors := keys["update_mirrors_reset"]
			if hasSize || hasSizes || hasClearTok || hasClearProxy || hasResetMirrors {
				var ov struct {
					ChartSizeOverwrite  *int           `json:"chart_size_overwrite"`
					ChartSizesOverwrite map[string]int `json:"chart_sizes_overwrite"`
					UpdateTokenClear    bool           `json:"update_token_clear"`
					UpdateProxyClear    bool           `json:"update_clear_proxy"`
					UpdateMirrorReset   bool           `json:"update_mirrors_reset"`
				}
				if err := json.Unmarshal(raw, &ov); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]interface{}{"code": 400, "message": "参数格式不正确: " + err.Error()})
					return
				}
				// 从当前生效配置出发，先叠本次 patch 里其它字段，再叠这些 overwrite 键。
				next := mergeConfigPatch(s.cfgMgr.Get(), patch)
				if hasSize {
					next.ChartSize = config.NormalizeChartSize(derefIntOrZero(ov.ChartSizeOverwrite))
				}
				if hasSizes {
					next.ChartSizes = config.NormalizeChartSizes(ov.ChartSizesOverwrite)
				}
				patch = next
				// 显式告诉 Update「首数按整体覆盖算」：否则 0 / 空表会被当成没传。
				patch.ChartSizeOverride = hasSize || hasSizes
				if hasClearTok && ov.UpdateTokenClear {
					patch.UpdateClearToken = true
				}
				if hasClearProxy && ov.UpdateProxyClear {
					patch.UpdateClearProxy = true
				}
				if hasResetMirrors && ov.UpdateMirrorReset {
					// 清单用指针存，「清空」只能表达「只要官方源」，回不到「默认清单」；
					// 恢复默认必须走这个独立动作（置 nil = 用 config 内置默认）。
					patch.UpdateResetMirrors = true
				}
			}
		}

		if err := s.cfgMgr.Update(patch); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		cfg := redactConfig(s.cfgMgr.Get())
		// 镜像清单回显时要把内置「GitHub 官方源」那条也带上：它不落盘，但界面
		// 需要看见它才能画「停用/启用」开关，也才对得上「现在会用哪些源」。
		ui := s.cfgMgr.Get().UpdateMirrorsForUI()
		cfg.UpdateMirrors = &ui
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"code":    200,
			"message": "ok",
			"data":    cfg,
		})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// playerStreamUA 中继与校验出站时使用的 UA。
// 与取媒体、下载的 UA 必须**同一份**（见 pkg/useragent 的唯一真源说明）：
// 探活、取流、下载三处 UA 不一致时，会出现「探活过了、播放 403」这种
// 看起来随机、其实只是头不对的故障。
const playerStreamUA = useragent.Desktop

// streamClient 用于把第三方直链转成浏览器可播放的流。
// 复用连接池；不做整体超时（长音频流），由请求上下文与 ResponseHeaderTimeout 兜底。
var streamClient = &http.Client{
	// 流式响应体不能被「单次尝试上限」掐断，所以用 stream 变体：
	// 只保留「连接层失败 → 直连一次」的降级能力
	Transport: security.NewSafeStreamRoundTripper(security.DefaultOptions()),
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return http.ErrUseLastResponse
		}
		_, err := security.ValidateURL(req.URL.String(), security.DefaultOptions())
		return err
	},
}

func handleAudioStream(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	targetURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if targetURL == "" {
		http.Error(w, "url required", http.StatusBadRequest)
		return
	}

	// SSRF 防护：仅允许公网 http/https
	if _, err := security.ValidateURL(targetURL, security.DefaultOptions()); err != nil {
		http.Error(w, "拒绝访问该地址: "+err.Error(), http.StatusForbidden)
		return
	}

	outReq, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL, nil)
	if err != nil {
		http.Error(w, "invalid url", http.StatusBadRequest)
		return
	}
	outReq.Header.Set("User-Agent", playerStreamUA)

	customReferer := strings.TrimSpace(r.URL.Query().Get("referer"))
	if ref := downloader.GetStreamReferer(targetURL, customReferer); ref != "" {
		outReq.Header.Set("Referer", ref)
	}

	if rangeHeader := r.Header.Get("Range"); rangeHeader != "" {
		outReq.Header.Set("Range", rangeHeader)
	}

	resp, err := streamClient.Do(outReq)
	if err != nil {
		http.Error(w, "stream error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// 先读开头一小段，用来纠正「声明与实际不符」的 Content-Type（见下面的注释）。
	// 只在响应确实从文件开头起时才有意义：Range 从中间开始取时，
	// 前几个字节是音频流中段，拿它做魔数判断只会得出错误的结论。
	const headPeek = 512
	rangeHeader := r.Header.Get("Range")
	startsAtZero := rangeHeader == "" ||
		strings.HasPrefix(strings.TrimSpace(resp.Header.Get("Content-Range")), "bytes 0-")

	var head []byte
	if startsAtZero {
		buf := make([]byte, headPeek)
		n, err := io.ReadFull(resp.Body, buf)
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			http.Error(w, "stream error: "+err.Error(), http.StatusBadGateway)
			return
		}
		head = buf[:n]
	}

	w.Header().Set("Accept-Ranges", "bytes")
	detected := downloader.MimeForAudioHead(head)
	contentType := streamContentType(resp.Header.Get("Content-Type"), head)
	// 从文件开头判出来的是可信的 → 记下来给后续 Range 中段请求复用；
	// 中段请求自己判不了，就看这个 URL 之前有没有判过。
	if startsAtZero {
		if detected != "" {
			rememberStreamType(targetURL, detected)
		}
	} else if cached := cachedStreamType(targetURL); cached != "" {
		contentType = cached
	}
	w.Header().Set("Content-Type", contentType)
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}

	w.WriteHeader(resp.StatusCode)
	if len(head) > 0 {
		if _, err := w.Write(head); err != nil {
			return
		}
	}
	_, _ = io.Copy(w, resp.Body)
}

// streamContentType 决定中转音频回给浏览器的 Content-Type。
//
// ⚠️ 上游声明不可信：实测网易云把 FLAC 直链标成 audio/mpeg。原样透传会让
// 浏览器拿到「声明 mp3、实际 FLAC」的响应 —— 桌面 Chrome 靠内容嗅探仍能播，
// 但 canPlayType / MSE 判定与部分移动端 WebView 会按声明类型走，表现成
// 「明明有链接却不出声」，而且看不出是哪一环坏了。
//
// 判据与下载落地、播放预检共用一套（downloader.MimeForAudioHead）：
// 认得出容器就以魔数为准；认不出（head 为空、或 Range 从中间起）才沿用上游声明。
func streamContentType(upstreamCT string, head []byte) string {
	if detected := downloader.MimeForAudioHead(head); detected != "" {
		return detected
	}
	if ct := strings.TrimSpace(upstreamCT); ct != "" {
		return ct
	}
	return "audio/mpeg"
}

// 拖动进度条会让同一个 URL 再来一串 Range 中段请求 —— 那些响应的开头是音频
// 流中段，没法再判魔数，若上游本来就标错，同一个 URL 就会「头一段是 audio/flac、
// 后续全是 audio/mpeg」。所以把从文件开头判出来的类型按 URL 记一小会儿，
// 中段请求直接复用，整条播放过程的类型才是同一个。
//
// 只做有界内存缓存（256 条、1 小时），键里带 vkey 之类的查询串 —— 直链本来就
// 短命，过期即失效，不做持久化。
const (
	streamTypeCacheMax = 256
	streamTypeCacheTTL = time.Hour
)

type streamTypeEntry struct {
	mime string
	at   time.Time
}

var streamTypeCache = struct {
	mu sync.Mutex
	m  map[string]streamTypeEntry
}{m: map[string]streamTypeEntry{}}

func rememberStreamType(url, mime string) {
	if url == "" || mime == "" {
		return
	}
	streamTypeCache.mu.Lock()
	defer streamTypeCache.mu.Unlock()
	if len(streamTypeCache.m) >= streamTypeCacheMax {
		// 满了就先清过期项；还满就整表丢掉 —— 这是纯加速用的缓存，
		// 丢掉最多退化成「沿用上游声明」，不值得为它做 LRU。
		now := time.Now()
		for k, v := range streamTypeCache.m {
			if now.Sub(v.at) > streamTypeCacheTTL {
				delete(streamTypeCache.m, k)
			}
		}
		if len(streamTypeCache.m) >= streamTypeCacheMax {
			streamTypeCache.m = map[string]streamTypeEntry{}
		}
	}
	streamTypeCache.m[url] = streamTypeEntry{mime: mime, at: time.Now()}
}

func cachedStreamType(url string) string {
	if url == "" {
		return ""
	}
	streamTypeCache.mu.Lock()
	defer streamTypeCache.mu.Unlock()
	e, ok := streamTypeCache.m[url]
	if !ok {
		return ""
	}
	if time.Since(e.at) > streamTypeCacheTTL {
		delete(streamTypeCache.m, url)
		return ""
	}
	return e.mime
}

// resetStreamTypeCache 只给测试用：缓存是包级状态，用例之间必须隔开。
func resetStreamTypeCache() {
	streamTypeCache.mu.Lock()
	defer streamTypeCache.mu.Unlock()
	streamTypeCache.m = map[string]streamTypeEntry{}
}

// handlePlayerCheck 轻量校验一个播放地址**是否真的能取到音频**。
//
//	GET /api/player/check?url=<直链>&referer=<可选>
//
// 为什么需要：音源（尤其「服务型」聚合接口）会返回**形状合法但文件不存在**的地址。
// 实测 `聚合API接口 v3` 对 QQ 音乐返回 `RS02...mp3?guid=api.vkeys.cn&...`，
// 上游直接回 `{"errorcode":-46628,"errormsg":"file not exist"}`。
// 而前端只判断「是不是 http(s) 链接」，于是认为取链成功 → 播放器再去拉就 404，
// 用户看到的是「无法在线播放」，界面上没有任何提示、也看不出是哪一环坏了。
//
// 这里用 `Range: bytes=0-2047` **只取开头 2KB 就断开**，绝不把整个音频拉下来。
// 返回 {ok, status, content_type, note}；判据是「状态码 200/206」+「不是错误页」。
//
// ⚠️ 2026-11-20：以前只判状态码。可是防盗链 / 聚合接口的失败响应**常常也是 200**
// （回一页 HTML 或者 `{"errorcode":-46628}`），于是预检说能播、点下去才失败 ——
// 用户看到的就是「明明探活过了，播放还是没反应」。现在把开头 2KB 拿来做一次
// 魔数 / 错误页判断，判据与下载落地共用（downloader.SniffAudioExt、LooksLikeErrorPage）。
func handlePlayerCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	targetURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if targetURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "message": "url required"})
		return
	}
	// 与中继同一套 SSRF 防护：仅允许公网 http/https
	if _, err := security.ValidateURL(targetURL, security.DefaultOptions()); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "message": "拒绝访问该地址: " + err.Error()})
		return
	}

	outReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "message": "invalid url"})
		return
	}
	outReq.Header.Set("User-Agent", playerStreamUA)
	outReq.Header.Set("Range", "bytes=0-2047")
	if ref := downloader.GetStreamReferer(targetURL, strings.TrimSpace(r.URL.Query().Get("referer"))); ref != "" {
		outReq.Header.Set("Referer", ref)
	}

	resp, err := streamClient.Do(outReq)
	if err != nil {
		// 取不到也算「校验不通过」，但仍用 200 返回结构化结果 —— 这是业务判定，不是接口错误
		writeJSON(w, http.StatusOK, map[string]any{
			"code": 200, "message": "ok",
			"data": map[string]any{"ok": false, "note": "取不到音频：" + err.Error()},
		})
		return
	}
	defer resp.Body.Close()

	// 只读开头最多 2KB 就断开 —— 不要为了校验把整个音频拉下来
	head := make([]byte, 2048)
	n, _ := io.ReadFull(resp.Body, head)
	head = head[:n]

	contentType := streamContentType(resp.Header.Get("Content-Type"), head)
	// 预检拿的也是文件开头，判出来的类型对后面的中继同样有效 —— 记下来，
	// 免得预检说 audio/flac、真播时的中段 Range 又说 audio/mpeg。
	if detected := downloader.MimeForAudioHead(head); detected != "" {
		rememberStreamType(targetURL, detected)
	}
	ok, note := judgePlayerCheck(resp.StatusCode, resp.Status, contentType, head)
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200, "message": "ok",
		"data": map[string]any{
			"ok":           ok,
			"status":       resp.StatusCode,
			"content_type": contentType,
			"note":         note,
		},
	})
}

// judgePlayerCheck 判定「这条直链现在能不能取到音频」。
//
// 拆成纯函数是为了能直接对着用例测：状态码与内容是两条独立证据，
// 而防盗链 / 聚合接口的失败响应经常是 200 + 一页 HTML。
func judgePlayerCheck(status int, statusText, contentType string, head []byte) (bool, string) {
	statusOK := status == http.StatusOK || status == http.StatusPartialContent
	if !statusOK {
		return false, "上游返回 " + statusText
	}
	if downloader.LooksLikeErrorPage(head, contentType) {
		// 状态码 200 但内容是 HTML / JSON 错误页：这就是「探活过了却播不了」的主要来源
		return false, "上游返回的是错误页而不是音频"
	}
	if len(head) > 0 && downloader.SniffAudioExt(head) == "" {
		// 认不出容器：可能是不带 ID3 的裸 MP3 片段、也可能是别的东西。
		// 不判死（宁可让播放器试一次），但把情况说清楚，别让用户以为一切正常。
		return true, "认不出音频容器，可能需要播放器自行判断"
	}
	return true, ""
}

// redactConfig 把配置里**不能回传给浏览器**的字段抹掉。
//
// 为什么必须在这里做而不是靠前端不显示：GET /api/config 的响应会进浏览器、
// 进开发者工具、进任何抓包工具。GitHub token 一旦泄出去，别人就能用它跑
// 私有仓库和 5000 次/小时的配额；而 AI key 早就在同一份结构体里，属于同一类风险。
// 这里统一「只回一个布尔、不回值」，前端据此显示「已设置 / 未设置」。
//
// 注意：只做展示层副本，**不改磁盘上的值** —— AppConfig 是值类型，改的是拷贝。
func redactConfig(cfg config.AppConfig) config.AppConfig {
	cfg.UpdateTokenSet = cfg.HasUpdateToken()
	cfg.UpdateGitHubToken = ""
	return cfg
}
