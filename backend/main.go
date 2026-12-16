package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"fn-lx-player/pkg/api"
	"fn-lx-player/pkg/applog"
	"fn-lx-player/pkg/backenddl"
	"fn-lx-player/pkg/config"
	"fn-lx-player/pkg/downloader"
	"fn-lx-player/pkg/fnos"
	"fn-lx-player/pkg/intercept"
	"fn-lx-player/pkg/lxnode"
	"fn-lx-player/pkg/namefmt"
	"fn-lx-player/pkg/nas"
	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
	"fn-lx-player/pkg/sources"
	"fn-lx-player/pkg/takeover"
)

//go:embed all:dist
var frontendDist embed.FS

func main() {
	port := flag.Int("port", 8899, "HTTP server listening port")
	dataDir := flag.String("data", "./data", "Data directory for persistent configuration")
	// socket 是飞牛统一网关（微应用）要连的 Unix domain socket 路径。
	// 由 fpk-package/cmd/main 传 `--socket ${TRIM_APPDEST}/app.sock`，必须落在
	// 应用安装的 target 目录里 —— 网关只认那儿（官方 gatewaySocket 文档）。
	// 留空 = 只监听 TCP（本地开发 / 直接跑二进制时的默认行为）。
	socketPath := flag.String("socket", "", "Unix domain socket path for fnOS gateway (empty = TCP only)")
	flag.Parse()

	// 日志同时写 stderr 与内存环形缓冲：网页端「日志」页读后者。
	// 应用跑在 NAS 上，没有这个就得 SSH 上去翻文件才能知道后端在干什么。
	// 只保留最近若干条且不落盘，重启即清空。
	log.SetOutput(io.MultiWriter(os.Stderr, applog.Default()))

	log.Printf("[INIT] Starting 曲率 (fn-lx-player) on port %d, data directory: %s", *port, *dataDir)

	// 1. Prepare frontend static FS
	var staticFS fs.FS
	sub, err := fs.Sub(frontendDist, "dist")
	if err == nil {
		staticFS = sub
	}

	// 2. Initialize Config & Sources Manager (Pure Custom Sources)
	cfgMgr, err := config.NewConfigManager(*dataDir, *port)
	if err != nil {
		log.Fatalf("[FATAL] Failed to initialize config manager: %v", err)
	}

	// 2.05 「默认曲库目录」的唯一来源：路径守卫的真实授权根。
	//
	// 2026-10-31：以前这里（和 pkg/config、pkg/downloader 各写一份）都是写死
	// "/vol1/Music" 兜底。用户没在「应用中心 → 曲率 → 设置 → 授权目录」里授权
	// 任何目录时，它会把一个**无权访问**的路径当成曲库：界面拿它当默认值、
	// 下载任务往里写 —— 表现成「没授权却在动别处」。
	//
	// 现在的口径：
	//   - 飞牛环境（fnos.Detected()）→ 只认 AllowedRoots()（管理员共享授权 +
	//     系统注入的授权路径），一个都没有就回空串（fail closed，界面提示去授权）；
	//   - 非飞牛（本地开发）→ 保留老行为，回落到数据目录下的 music/。
	// 注意 AllowedRoots() 在飞牛里可能因为「开放 API 暂时调不通」而拿不到共享目录，
	// 但 data-share 注入的路径（TRIM_DATA_SHARE_PATHS）仍在，所以这里不会空得莫名。
	config.SetDefaultDirProvider(func() string {
		if roots := nas.AllowedRoots(); len(roots) > 0 {
			return roots[0]
		}
		if fnos.Detected() {
			return ""
		}
		dir := filepath.Join(*dataDir, "music")
		_ = os.MkdirAll(dir, 0755)
		return dir
	})

	sourcesMgr := sources.NewManager(cfgMgr, nil, "")

	// 每日测速结算（2026-12-02 用户：「每天每小时测试一次，记录每天成功率最高的 5 个，
	// 每日自动启动前 5 个音源」）——账本落 `<数据目录>/probe_stats.json`：
	// 网页端每探测一次就上报成绩，服务端按天累计；每日重排只读账本，不自己发请求。
	probeStats := sources.LoadProbeStats(filepath.Join(cfgMgr.DataDir(), "probe_stats.json"))
	sourcesMgr.AttachProbeStats(probeStats)

	// 2.1 曲库文件命名格式（`歌曲名 - 歌手名` / `歌手名 - 歌曲名`）
	//
	// 这是个**进程级约定**：下载写入（downloader/tee）与扫描读取（nas/tidy）都按它走，
	// 所以开机设一次、每次保存配置再设一次（pkg/namefmt 用 atomic 存，随时可切）。
	namefmt.Set(cfgMgr.Get().FilenameFormat)
	cfgMgr.OnUpdate(func(c config.AppConfig) { namefmt.Set(c.FilenameFormat) })

	// 2.5 在线解析池 + musicdl sidecar（可选，默认关）
	//
	// 解析池在这里**显式**建好并交给拦截层，而不是让拦截层自己建：sidecar 的解析器
	// 要注册进这个池子（见 musicdl_wiring.go），两边必须是同一个池。
	//
	// 原生解析器（网易 / QQ）照旧在这里注册 —— 外挂进程只是**多几个平台**，
	// 不是替换它们。
	pool := online.NewPool(online.NetEaseResolver{}, online.QQResolver{})
	mdl := newMusicDLWiring(pool, *dataDir, log.Printf)
	mdl.Apply(cfgMgr.Get())    // 开机按配置决定起不起
	cfgMgr.OnUpdate(mdl.Apply) // 开关一翻就热切换（不用重启应用）
	defer mdl.Stop()           // 退出时停进程：sidecar 是子进程，不主动收就成孤儿

	// 服务端洛雪宿主（goal-a5eb2a23 ⑤ 方案 b）—— 缺省关。
	//
	// ⚠️ Manager 在这里先建出来（而不是等到下面那个块），因为拦截层的配置里要用
	// 它的方法值：洛雪音源脚本的搜索也要进下载源池（见 pkg/intercept/lxsource.go）。
	// **起停仍由下面那个块负责** —— 这里只是拿着句柄，不 Apply。
	lxn := lxnode.New()
	// 测速专用宿主：与上面那个「只装启用池脚本」的宿主分开进程 / 端口 / 目录。
	// 这里装的是**所有**有正文的音源，否则没被套用的源永远拿不到服务端样本，
	// 4 点重排只能在当前池里打转（用户 2026-12-16）。
	probeLxn := lxnode.New()

	// 3. 音乐入口接管（可选，默认关闭）
	//
	// 开启后本应用会监听飞牛官方音乐的 Unix socket，除自己处理的路径外全部透传。
	// 默认关闭是因为它让本应用成为官方音乐的必经之路 —— 进程崩了音乐就打不开，
	// 所以只有明确设了 QULV_TAKEOVER=1 才启用。
	//
	// 三种情况都会安全退出，不阻塞启动：
	//   - 官方 daemon 还没起来（开机竞态）→ 在预算内等它出现，超时则放弃接管；
	//   - 已经有别的扩展在代理（例如 fnmusic-ext）→ 自动让路，不抢位置；
	//   - socket 被陌生进程占着 → 拒绝接管并说明原因。
	// 前一次接管崩在半路时，这里会先按 journal 把官方还原，再重新接管。
	// 「自动下载记录」：飞牛音乐页面里收藏 / 加歌单 / 点「下载到曲率」触发的那批下载
	// 的流水（见 pkg/online/autolog.go）。
	//
	// 在这里建、而不是在拦截层里建：它**不管接管开没开都要存在** —— 接管关着时
	// 一条记录都不会产生，但接口仍要能回一个空列表，而不是 500。
	// （「没有记录」与「功能没起来」是两件事，不该长得一样。）
	autoLog, autoLogErr := online.NewAutoLog(filepath.Join(*dataDir, "online"))
	if autoLogErr != nil {
		log.Printf("[INIT] 自动下载记录打不开（本次不记流水）：%v", autoLogErr)
		autoLog = nil
	}
	// 包一层而不是直接传 Append：Append 会返回写盘错误，而记录是「收藏」的
	// 附加产物 —— 写不进去不该让下载看起来失败，但也不能悄无声息（下次真查
	// 「记录怎么少了一条」时，这行日志就是唯一的线索）。
	var autoLogAppend func(online.AutoLogEntry)
	if autoLog != nil {
		autoLogAppend = func(e online.AutoLogEntry) {
			if err := autoLog.Append(e); err != nil {
				log.Printf("[INTERCEPT] 自动下载记录写盘失败：%v", err)
			}
		}
	}

	var tk *takeover.Manager
	// ic 提到 if 外面：优雅关闭时要调它的 CloseTee（收掉在途的后台续传）。
	var ic *intercept.Interceptor
	// tkErr 非 nil 表示「接管开了但没接上」，交给状态接口如实报告。
	var tkErr error
	if takeover.Enabled() {
		opts := takeover.DefaultOptions(*dataDir)

		// 拦截层：接管生效后，官方客户端的每个请求都先经过它。它只认自己
		// 登记过的在线曲目（搜索合并、在线取流、在线收藏/歌单/历史），其余
		// 一律交回透传。所以就算它整个坏掉，表现也只是「在线曲库消失」，
		// 官方音乐本身照常 —— 这是它必须守住的失效模式。
		//
		// Upstream 指向「让路后的官方 socket」：拦截层要读官方原始响应才能合并。
		ic = intercept.New(intercept.Config{
			DataDir:  filepath.Join(*dataDir, "online"),
			Upstream: takeover.UnixClient(opts.Upstream),
			Logf:     log.Printf,
			// 同源通道要用的本机后端地址：注入到官方页面里的脚本发起的请求
			// 先到这里，再由拦截层转给本机后端（见 pkg/intercept/qulvbridge.go）。
			// 用回环地址，且**不接受请求里的 host** —— 这条通道不引入 SSRF 面。
			LocalAPI: fmt.Sprintf("http://127.0.0.1:%d", *port),
			// token 模式（设了 FN_API_TOKEN / FN_AUTH_MODE=token）下，本机回环
			// 同样要凭据：不带就是 401 → 榜单取回空 → 卡片静默消失。
			// 统一由 intercept 的 newLocalRequest 加头（见 pkg/intercept/loopback.go）。
			LocalToken: api.APIToken(),
			// 注入脚本标签上的版本串（见 pkg/intercept/pageshell.go）：
			// 对着官方页面源码就能看出「这行脚本是哪个版本发的」。
			Revision: api.CurrentVersion,
			// 榜单歌单勾了哪些榜：**每次现取**（见 pkg/intercept/vchart.go）。
			// 传值就等于把启动瞬间的配置固定住，榜单管理页改完得重启才生效。
			ChartPlaylists: func() []string { return cfgMgr.Get().ChartPlaylists },
			// 显示首数也是现取：设置页保存后立刻生效，不用重启。
			ChartSizeOf: func(chartID string) int { return cfgMgr.Get().ChartSizeFor(chartID) },
			// 总开关：`ChartsInjectEnabled()` 里含「没设置过 = 开」的口径，
			// 别在这里再判一次 nil（两处判空迟早会不一致）。
			ChartPlaylistsEnabled: func() bool { return cfgMgr.Get().ChartsInjectEnabled() },
			// 页面注入的一键退路（见 pkg/intercept/pageshell.go）：关掉之后
			// 官方页面由接管层反向代理逐字节原样透传，与没做注入时完全一致。
			UIInjectEnabled: func() bool { return cfgMgr.Get().InjectUIEnabled() },
			// 注入面板四个功能块的显隐（quality/assistant/jump/download）。
			// 现取：每次打开面板 / 每次菜单弹出，拦截层都重新问一遍配置，
			// 关掉的功能下一次打开面板就消失，不用重启应用。
			UIPanelFeatures: func() map[string]bool { return cfgMgr.Get().UIPanelFeatures() },
			// 试听的音质偏好（见 pkg/intercept/playback_quality.go）。现取：
			// 在飞牛页面里点了切换，**下一首歌**就按新档位取，不用重启应用。
			PlaybackQuality: func() string { return cfgMgr.Get().PlaybackQuality },
			// 「自动下载记录」的落点与「飞牛页面触发的下载」的音质偏好（见
			// pkg/intercept/autodownload.go）。两者都是现取：用户在界面上改了
			// 「音质下载」，下一次收藏就按新档位取。
			AutoDownloadLog: autoLogAppend,
			// 取的是「模式套上去之后」的档位，不是原始的 auto_download_quality ——
			// 「下载音质」模式（跟随页面 / 仅下载最高 / 自动降档）是**盖住**它的，
			// 套不套这一步必须只有一个地方做（见 config.QualityModeTarget）。
			AutoDownloadQuality: func() string {
				c := cfgMgr.Get()
				return config.QualityModeTarget(c.AutoDownloadQuality, c.DownloadQualitySetting())
			},
			// 「下载音质模式」本身，现取。拦截层要靠它区分「仅下载最高」（不降档）
			// 和「自动降档」—— 光看上面那个套过的档位分不出来（两者都是 flac）。
			QualityMode: func() string { return cfgMgr.Get().DownloadQualitySetting() },
			// 「自动下载源」的允许集与顺序（见 pkg/config/channels.go）。现取：
			// 用户在界面上勾掉某条渠道，下一次收藏就不碰它，不需要重启。
			AutoDownloadChannels: func() []string { return cfgMgr.Get().DownloadChannels() },
			// 写回配置（同源通道的切换按钮用它）。只写这一个键 ——
			// ConfigManager.Update 是选择性合并，空字段不会被碰，所以不会顺手动到别的设置。
			SetPlaybackQuality: func(q string) error {
				return cfgMgr.Update(config.AppConfig{PlaybackQuality: q})
			},
			// 注入脚本的「开发覆盖」：文件存在时优先发它（见 qulvbridge.go）。
			// 注入界面只能在官方页面里看效果，而这个文件平时是编译进二进制的
			// —— 改一行要重打包 + 重装应用（约两分钟）。留这个口子，改完刷新
			// 官方页面就能看到。文件不存在 = 走嵌入的那份，生产行为不变。
			UIDevFile: filepath.Join(*dataDir, "ui.dev.js"),
			// 收藏 / 加入歌单 → 自动下载并绑定本地（默认关）。
			// 现取：用户在界面上打开就该立刻生效。
			FavAutoDownload: func() bool { return cfgMgr.Get().FavAutoDownloadOn() },
			// 后台「音质补强」轮的四个维度（见 pkg/intercept/upgrade_sweeper.go）。
			// 全部现取：设置页改完立刻按新值走，不用重启应用。
			UpgradeSweepEnabled:   func() bool { return cfgMgr.Get().UpgradeSweepOn() },
			UpgradeSweepInterval:  func() time.Duration { return cfgMgr.Get().UpgradeSweepInterval() },
			UpgradeSweepBatch:     func() int { return cfgMgr.Get().UpgradeSweepPerRound() },
			UpgradeIgnoreCooldown: func() bool { return cfgMgr.Get().UpgradeSweepIgnoreCooldownOn() },
			// 每日推荐预构建（见 pkg/intercept/daily_prebuild.go）。缺省关；
			// 现取：用户打开后下一轮生效，不用重启。
			DailyPrebuildEnabled: func() bool { return cfgMgr.Get().DailyPrebuildOn() },
			DailyPrebuildHour:    func() int { return cfgMgr.Get().DailyPrebuildAt() },
			// 下载时要不要带歌词 / 内嵌封面（见 pkg/intercept/autodownload.go）。
			LyricAutoDownload: func() bool { return cfgMgr.Get().LyricAutoDownloadOn() },
			CoverEmbed:        func() bool { return cfgMgr.Get().CoverEmbedOn() },
			// 「边听边下」与它的暂存落点（见 pkg/intercept/tee.go）。
			TeeEnabled:  func() bool { return cfgMgr.Get().TeeOn() },
			DownloadDir: func() string { return cfgMgr.Get().DownloadDir },
			// 缓存/暂存目录（空 = 用默认位置）。现取：改了下一首歌就生效。
			CacheDir: func() string { return cfgMgr.Get().CacheDirPath() },
			// 「每日推荐的大模型层」的用户同意开关（见 pkg/intercept/vdaily_llm.go）。
			//
			// 现取：用户打开就该立刻生效。**这里只有这一个字段** ——
			// 「有没有模型可调」是另一回事，走下面那个 SetRecommendLLM 注入，
			// 不在这里判（两处判同一条判断迟早不一致）。
			DailyLLMEnabled: func() bool { return cfgMgr.Get().DailyLLMOn() },
			// 「下载源池」= 当前启用的外挂平台。下载时先去池里找同名曲目挑最高音质，
			// 找不到才回落用曲目自己平台的直链（见 pkg/intercept/acquire.go）。
			// 外挂音源关着时返回空 → 池不起作用，行为与以前一致。
			DownloadSources: func() []string {
				if !cfgMgr.Get().MusicDLOn() {
					return nil
				}
				return cfgMgr.Get().MusicDLActiveSources()
			},
			// 解析池：**同一个池**，这样外挂平台（musicdl）与原生平台
			// （网易 / QQ）在拦截层眼里没有区别。
			// 洛雪音源脚本的搜索也进池（见 pkg/intercept/lxsource.go）。
			//
			// 传的是宿主的方法值，不在这里判开关：宿主没起来时 SearchAll 返回
			// lxnode.ErrNotRunning，拦截层把它当「源没开」**静默跳过** ——
			// 所以「缺省关」这条不需要在两处各判一次（两处判空迟早会不一致）。
			LxSearch: lxn.SearchAll,
			// 取链那一半（2026-10-08 补）：池里 `lx:<src>` 的解析器调它。
			// 在这之前只注了 SearchAll —— 洛雪候选能进池、却取不到直链。
			LxResolve: lxn.Resolve,
			// 轮询那一半（2026-10-21 加）：用户勾了好几个洛雪音源时，
			// 「挨个问、谁给的高用谁」——候选整批交回来，由拦截层按实测档位挑。
			LxResolveAll: lxn.ResolveCandidates,
			// 选中的洛雪音源脚本名（顺序 = 用户排的轮询顺序）。
			//
			// 是函数不是切片：用户在设置页改完勾选，下一次取链就该按新名单走。
			// 名字要与 pkg/lxnode/sync.go 落盘时用的键一致（`<Name>.js`），
			// 否则宿主匹配不到，会直接回「选中的音源在宿主里不存在」。
			LxSourceNames: func() []string {
				c := cfgMgr.Get()
				// 与落盘**同一套**文件名分配（lxnode.AssignScriptFiles）：
				// 同名源会被错开成不同文件，两边算出来的名单必须一模一样，
				// 否则宿主里找不到那个名字。
				files := lxnode.AssignScriptFiles(lxScriptEntries(c))
				out := make([]string, 0, len(files))
				for _, f := range files {
					out = append(out, f.File)
				}
				return out
			},
			// 洛雪音源脚本按成功率自动挑前 N 个（2026-12-01 用户要求）。
			// 现取：设置页改完下一轮取链就按新值走。
			LxScriptsAuto:  func() bool { return cfgMgr.Get().LxScriptsAutoOn() },
			LxScriptsLimit: func() int { return cfgMgr.Get().LxScriptsLimitN() },
			Pool:           pool,
			// 参与「官方页面搜索合并」的平台 = 内置默认（网易 + QQ）
			// ∪ 当前启用的外挂平台。
			//
			// 是函数不是切片：外挂平台由开关决定，开关一开就该出现在飞牛页面的
			// 搜索里（用户不会想到「还要重启一下」）。
			PlatformsFunc: func() []string {
				out := intercept.DefaultPlatforms()
				if cfgMgr.Get().MusicDLOn() {
					out = append(out, cfgMgr.Get().MusicDLActiveSources()...)
				}
				return dedupePlatforms(out)
			},
		})
		if ic != nil {
			opts.Interceptor = ic
		}

		tk = takeover.New(opts)
		if err := tk.Enable(); err != nil {
			// 接管失败不是致命错误：本应用自己的功能全部照常，只是官方入口没被接管。
			// 原因要留着交给 /api/takeover/status —— 否则「失败了」和「没开」在界面上
			// 长得一样，排查时会去查环境变量（真机上就白跑过一趟）。
			log.Printf("[TAKEOVER] 未接管音乐入口：%v", err)
			tkErr = err
			tk = nil
		}
	}

	// 榜单名单一改就把「空榜缓存」作废（2026-12-06 用户报的「取消注入后再次注入
	// 也无效」：重新注入走的还是同一个缓存键，没有这个作废动作就会被 5 分钟前
	// 的空结果挡住）。配置一保存就回调这里 —— 不必等下一次列歌单才发现名单变了。
	if ic != nil {
		cfgMgr.OnUpdate(func(config.AppConfig) { ic.InvalidateChartCache() })
	}

	// 4. Initialize HTTP API Server
	server := api.NewServer(cfgMgr, sourcesMgr, staticFS)

	// 每日推荐的大模型层：把「问模型要候选」这条路注进拦截层
	// （见 pkg/intercept/vdaily_llm.go）。
	//
	// ⚠️ 只能**这里**注，不能在构造拦截层时注：AI 客户端由 server 持有，
	// 而拦截层在 `api.NewServer` 之前就建好了。
	// ⚠️ 必须在开始服务之前注（下面 httpServer.Serve 之前）—— 它写的是拦截层的
	// 配置，服务期间那份配置会被并发读。
	//
	// 注进去**不等于**这一层就生效：还要用户在设置里打开 `daily_llm_enabled`
	// （那是对「把收听历史发给大模型」这件事的明确同意），见 Config.DailyLLMEnabled。
	if ic != nil {
		ic.SetRecommendLLM(server.RecommendCandidates)
	}
	// 自动下载记录表交给接口层**读**（写入方是拦截层，见 pkg/api/autodownload.go）。
	// 无论接管开没开都要交：接管关着时它只是一张空表，接口照常回空列表。
	server.SetAutoLog(autoLog)
	// 状态与客户端都传**函数**：客户端会在配置变化时重建，构造时抓一份
	// 就等于永远指向旧的那个（见 pkg/api/musicdl.go 的说明）。
	server.SetMusicDL(mdl.Status, mdl.Client)
	// 界面上的「重试启动」= 拿当前配置再 Apply 一次（配置没变就不会重建，只拉起进程）。
	server.SetMusicDLRestart(func() { mdl.Apply(cfgMgr.Get()) })
	// 「试运行」：临时拉起一个**未启用**的源给用户看（不写配置、不进搜索，
	// TTL 到点自动回收），见 musicdl_wiring.go 的 StartPreview。
	server.SetMusicDLPreview(mdl.StartPreview, mdl.PreviewStatus, mdl.StopPreview)

	// 「替换音质」：扫曲库 → 逐首探各取音渠道实际可得档位 → 用最高档位覆盖旧文件。
	// 四个动作都接在拦截层上（取音计划与自动下载共用同一套，见 pkg/intercept/quality.go）。
	//
	// ⚠️ 必须判 `ic != nil`：拦截层只在**接管生效**时才建（见上面的
	// `if takeover.Enabled()`）—— 没接管时 ic 是 nil，直接取方法值会拿到
	// 「nil 接收者」的方法，一调用就 panic（2026-10-21 真机踩过：
	// dev 后端没开接管，点一下扫描接口就是 500 + 一段 nil dereference）。
	if ic != nil {
		// 订阅/注入歌单显示完整清单：推送时把「曲库里没有 / 版本不同」的
		// 曲目写成在线条目（共享桶，按歌单 guid 分区），拦截层读歌单时并进官方段。
		// 没接管时 ic 是 nil —— 此时不写在线条目，推送照常只写曲库命中的曲目。
		server.SetPushOnlineSink(ic.AddSharedPlaylistTracks)

		server.SetQuality(
			ic.StartQualityScan,
			ic.QualityScanStatus,
			ic.StopQualityScan,
			func(r *http.Request, paths []string) (any, error) {
				done, failed, err := ic.ReplaceQuality(r.Context(), paths)
				if err != nil {
					return nil, err
				}
				return map[string]any{"done": done, "failed": failed}, nil
			},
		)

		// 歌曲修复（v2.35.0）：扫坏文件（读容器魔数/时长，纯本地）+ 用搜索挑中的
		// 候选覆盖坏文件（原地落盘，前后各读一次文件身体验证）。
		server.SetRepair(
			func(r *http.Request, dir string) (intercept.RepairScanResult, error) {
				return ic.ScanRepairIssues(r.Context(), dir)
			},
			func(r *http.Request, req intercept.TrackReplaceRequest) (intercept.TrackReplaceResult, error) {
				return ic.ReplaceTrackFromCandidate(r.Context(), req)
			},
		)

		// 候选可用性预检（v2.37.0）：只走解析池，不下载不写盘。
		// 与替换接口同一份拦截层（同一个 pool），所以预检命中的解析结果会被
		// 池的 5 分钟缓存接住，用户随后点替换不会重复打上游。
		server.SetRepairProbe(
			func(r *http.Request, items []intercept.TrackProbeItem) []intercept.TrackProbeResult {
				return ic.ProbeCandidates(r.Context(), items)
			},
		)

		// 补全整理页头的常驻进度（v2.37.0）：音频/音质两类的结论都在拦截层的
		// 落盘缓存里（repair_scan.json / quality_scan.json），索引口径走 API 层自己。
		server.SetTidyProgress(ic)

		// 洛雪音源进「换版本」候选：`/api/search?include=lx`（v2.36.0）。
		//
		// 为什么放在 `if ic != nil` 里面，而不是像 musicdl 那样无条件注册：
		// 洛雪候选**要靠拦截层的解析池才能取到直链**（池里 `lx:<src>` 的解析器由
		// lxCandidates 顺手注册，见 pkg/intercept/lxresolve.go）。没有拦截层时给出
		// 洛雪候选只会让用户选中一条注定解析失败的结果 —— 而且没有拦截层时
		// 「换版本」接口本身也是关的（见上面 SetRepair），候选再多也没处用。
		//
		// musicdl 不需要在这里注册：它是**按平台**覆盖的搜索器，早就并进
		// /api/search 了（见 pkg/search/provider.go）。
		search.RegisterExtraSource("lx", ic.SearchLxCandidates)
		// 后台「音质补强」的设置面（v2.22）。三件事：
		//   status —— 把「内存里的配置 + 进程里的活状态（这一轮派了几首、
		//             下次什么时候跑、还剩多少欠账）」合成一份给界面；
		//   reload —— 设置改完让轮子按新间隔重排（开关变开要重新起循环）；
		//   run    —— 立即补一轮（界面上的按钮）。
		server.SetQualityAutoUpgrade(
			func() map[string]any {
				c := cfgMgr.Get()
				pending, cooling := ic.UpgradePendingCount()
				st := ic.UpgradeSweepStatus()
				chans := c.DownloadChannels()
				return map[string]any{
					"enabled":          c.UpgradeSweepOn(),
					"running":          ic.UpgradeSweeperRunning(),
					"interval_minutes": config.NormalizeUpgradeSweepInterval(c.UpgradeSweepIntervalMinutes),
					"batch":            config.NormalizeUpgradeSweepBatch(c.UpgradeSweepBatch),
					"ignore_cooldown":  c.UpgradeSweepIgnoreCooldownOn(),
					"pending":          pending,
					"cooling":          cooling,
					"channels":         chans,
					"quality":          config.QualityModeTarget(c.AutoDownloadQuality, c.DownloadQualitySetting()),
					"last_run_at":      st.LastRunAt,
					"last_dispatched":  st.LastDispatched,
					"next_run_at":      st.NextRunAt,
					"round":            st.Round,
					// 契约上限给界面画选项用，免得前端再抄一份数字。
					"max_batch":    config.UpgradeSweepMaxBatch,
					"min_interval": config.UpgradeSweepMinIntervalMinutes,
					"max_interval": config.UpgradeSweepMaxIntervalMinutes,
				}
			},
			ic.ReloadUpgradeSweeper,
			ic.UpgradeSweepNow,
		)
		// 每日推荐预构建的设置面（v2.38.0）：保存开关/钟点后让常驻循环重排，
		// 并把「循环在不在跑」一并汇报给界面。
		server.SetDailyPrebuild(ic.ReloadDailyPrebuild, ic.DailyPrebuildRunning)
		// 洛雪取音的按源冷却快照：只读，给排障用（「这批歌为什么取不到音」）。
		server.SetLxCool(ic.LxCoolSnapshot)
		server.SetLxScripts(ic.LxScriptSnapshot)
		// Live 替换的候选列表要能看见洛雪 / 外挂池里的同一份录音（2026-12-01 用户要求
		// 「加候选行」）。只喂检索，不碰核验 —— 核验仍走网易云 credit。
		server.SetSameRecordingSearch(ic.SameRecordingCandidates)
	}

	// 服务端洛雪宿主（goal-a5eb2a23 ⑤ 方案 b）—— 缺省关。
	// 它与 musicdl 的 sidecar 是两回事：那个跑的是 Python 音乐平台客户端，
	// 这个跑的是用户自己的洛雪音源脚本。同样是「挂了不影响曲率」：Resolve 只返回错误。
	//
	// 起停收在一个闭包里（2026-10-30）：开机调一次、配置一变再调一次、
	// 界面开关也能直接调它 —— 三处共用同一条「落盘脚本 + Apply」的路径，
	// 不会出现「开机那套」和「运行时那套」各写一遍、口径慢慢分叉。
	applyLXHost := func() {
		c := cfgMgr.Get()
		// 先把用户脚本正文落盘 —— 宿主是 Node 子进程，只会读 `<Dir>/*.js`，
		// 而脚本正文存在配置里（前端要拿它去浏览器执行）。
		// ⚠️ 少了这一步，宿主起来也是**零脚本**（2026-10-08 实测确认过），
		// 洛雪那条路静默不可用 —— 见 pkg/lxnode/sync.go 顶部。
		// 只落**启用中**的那些：池里该出现的是用户勾选过的源。
		// 文件名由 AssignScriptFiles 统一分配：同名的两个源会被错开成两个文件
		// （2026-12-02 用户报「导入的音源，更新后就消失了」—— 根因是按名字建 map，
		// 同名后一份覆盖前一份，6 个源只落成 5 个脚本）。
		files := lxnode.AssignScriptFiles(lxScriptEntries(c))
		lxDir := filepath.Join(*dataDir, "lx_sources")
		if err := lxnode.SyncScriptFiles(lxDir, files); err != nil {
			// 落盘失败**不让应用起不来**：洛雪那条路用不了而已，
			// 其余功能（含 musicdl 那条腿）照常。
			log.Printf("[LXHOST] 洛雪脚本落盘失败（服务端洛雪将不可用）：%v", err)
		} else {
			log.Printf("[LXHOST] 服务端洛雪脚本已同步 %d 个 → %s", len(files), lxDir)
		}
		lxn.Apply(lxnode.Config{
			Enabled: c.LXServerOn(),
			NodeBin: "node",
			// 复用 sidecarSourceDir 的定位逻辑（生产在可执行文件旁、开发在仓库根），
			// 它给的是 sidecar/musicdl_service，取其父目录再进 lx_host。
			Script: filepath.Join(filepath.Dir(sidecarSourceDir()), "lx_host", "server.mjs"),
			Dir:    lxDir,
			Port:   c.LXServerPort,
		})
		// 宿主起来没有、为什么没起来 —— **必须记一笔**。
		// 这个能力的失败以前是静默的（只写进 lxnode 的 stderr），于是
		// 「洛雪源一次都没参与过下载」查不到根因。现在起停后立刻问一次状态。
		if st := lxn.Status(); st["state"] != lxnode.StateReady {
			log.Printf("[LXHOST] 服务端洛雪宿主未就绪：state=%v err=%v（脚本目录 %s）",
				st["state"], st["error"], lxDir)
		} else {
			log.Printf("[LXHOST] 服务端洛雪宿主就绪：%v", st["base"])
			// ⚠️ 脚本刚才是**照着配置重新落盘**的，宿主必须跟着重扫一遍。
			// Apply 在配置没变时是幂等的（不重建进程），而宿主只在启动那一刻
			// loadAll() 一次 —— 少了这一步，「新加/改名的洛雪源」永远进不去宿主，
			// 表现就是界面测速全绿、下载却一律「选中的洛雪音源在宿主里不存在」
			// （issue #11）。这行就是那个缺了很久的调用方。
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			n, err := lxn.Reload(ctx)
			cancel()
			if err != nil {
				log.Printf("[LXHOST] 宿主脚本重载失败（新加/改名的洛雪源可能不生效）：%v", err)
			} else {
				log.Printf("[LXHOST] 宿主脚本已重载：%d 个（目录 %s）", n, lxDir)
			}
		}
	}
	applyLXHost() // 开机按配置决定起不起
	// 配置一变就跟着动：宿主的开关是个「点了就该生效」的开关（用户 2026-10-30），
	// 不能改完还要重启应用。Apply 幂等，配置没变时不重建。
	cfgMgr.OnUpdate(func(config.AppConfig) { applyLXHost() })
	// 界面开关走 /api/lx/host：写配置会触发上面的 OnUpdate（含落盘脚本），
	// 这里再补一次 Apply 只是兜底 —— 真正的语义以 OnUpdate 那条为准。
	server.SetLxHost(
		func() map[string]any { return lxn.Status() },
		func(enabled bool, port int) error {
			// 先落配置（持久化 + 触发 OnUpdate 热起停），端口为 0 时沿用现有值
			// （0 在 ConfigManager.Update 里语义是「不改」）。
			patch := config.AppConfig{LXServerEnabled: &enabled}
			if port > 0 {
				patch.LXServerPort = port
			}
			if err := cfgMgr.Update(patch); err != nil {
				return err
			}
			applyLXHost() // OnUpdate 已经调过一次；再调一次幂等无害（配置没变不重建）
			return nil
		},
	)
	defer lxn.Stop()

	// 测速宿主：独立进程 / 独立端口 / 独立脚本目录。下载与搜索仍只认用户启用的
	// 那些脚本（上面的 lxn）；这里把**所有**音源脚本都装进去，让服务端测速能覆盖
	// 没被套用的源。两个宿主的端口不同，各自的陈旧进程清理互不影响。
	applyProbeHost := func() {
		c := cfgMgr.Get()
		entries := make([]lxnode.ScriptEntry, 0, len(c.CustomSources))
		for _, cs := range c.CustomSources {
			if strings.TrimSpace(cs.Script) == "" || strings.TrimSpace(cs.Name) == "" {
				continue
			}
			entries = append(entries, lxnode.ScriptEntry{ID: cs.ID, Name: cs.Name, Body: cs.Script})
		}
		probeDir := filepath.Join(*dataDir, "probe_sources")
		if err := lxnode.SyncScriptFiles(probeDir, lxnode.AssignScriptFiles(entries)); err != nil {
			log.Printf("[LXPROBE] 测速脚本落盘失败：%v", err)
		} else {
			log.Printf("[LXPROBE] 测速脚本已同步 %d 个 → %s", len(entries), probeDir)
		}
		basePort := c.LXServerPort
		if basePort <= 0 {
			basePort = 8920
		}
		probePort := basePort + 1
		if probePort > 65535 {
			probePort = basePort - 1
		}
		probeLxn.Apply(lxnode.Config{
			Enabled: c.LXServerOn() && c.AutoProbeOn(),
			NodeBin: "node",
			Script:  filepath.Join(filepath.Dir(sidecarSourceDir()), "lx_host", "server.mjs"),
			Dir:     probeDir,
			Port:    probePort,
		})
		// 脚本目录每次配置变更都会重落；宿主只在启动时 loadAll 一次，
		// 所以改完脚本必须 Reload（与 applyLXHost 同一条理由）。
		if probeLxn.Status()["state"] == lxnode.StateReady {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, err := probeLxn.Reload(ctx)
			cancel()
			if err != nil {
				log.Printf("[LXPROBE] 测速宿主脚本重载失败：%v", err)
			}
		}
	}
	applyProbeHost()
	cfgMgr.OnUpdate(func(config.AppConfig) { applyProbeHost() })
	defer probeLxn.Stop()

	// 后端托管的下载队列：**唯一**的下载执行者（见 pkg/backenddl 包注释）。
	//
	// 浏览器关掉也照下 —— 取链（原生 / musicdl / 洛雪宿主）与落盘（本机
	// /api/download/song）全在服务端完成。前端只提交任务、轮询状态。
	//
	// 能力一律现取（函数而不是值）：用户可能在运行中开关洛雪宿主、调渠道顺序，
	// 抓一份就等于永远停在启动那一刻。
	//
	// bq 提到块外：创建在服务监听**之前**（API 要能立刻回答 status），
	// 但 Start 要等监听就绪后才执行（见下方「先建监听再开跑」）。
	var bq *backenddl.Queue
	// 音源健康表（冷却）。放在 bq 之前建：取音计划在第一条任务到来时就要用它。
	// 冷却时长现取配置（0 = 默认 60 秒，负数 = 关掉冷却），设置页改完立刻生效。
	health := backenddl.NewSourceHealth(func() (time.Duration, bool) {
		return cfgMgr.Get().SourceCooldown()
	})
	{
		bcfg := backenddl.FetcherConfig{
			Pool: pool,
			Lx:   lxn,
			Channels: func() []string {
				return cfgMgr.Get().DownloadChannels()
			},
			DownloadSources: func() []string {
				// 与拦截层同一口径：外挂平台总开关关着时，池里一个源都不该用。
				if !cfgMgr.Get().MusicDLOn() {
					return nil
				}
				return cfgMgr.Get().MusicDLActiveSources()
			},
			// 洛雪脚本白名单：按用户勾选的顺序（顺序就是轮询顺序）。只给
			// **启用中**的脚本名 —— 名字→文件名的转换必须走 lxnode.ScriptFileName
			// 这一处口径，否则和落盘的文件名对不上，宿主会找不到脚本。
			Scripts: func() []string {
				c := cfgMgr.Get()
				files := lxnode.AssignScriptFiles(lxScriptEntries(c))
				names := make([]string, 0, len(files))
				for _, f := range files {
					names = append(names, f.File)
				}
				return names
			},
			// musicdl 渠道的候选曲目搜索：与界面搜索同一套（同一份平台开关）。
			Searcher: func(keyword, platform string) []search.UnifiedSong {
				return search.Search(keyword, platform, 1, 3)
			},
			LocalAPI: fmt.Sprintf("http://127.0.0.1:%d", *port),
			// authMode=token 时本机回环也要带 Token，否则队列自己调落盘接口 401。
			Token: api.APIToken(),
			// 落盘目录的唯一定义在 /api/download/song（系统设置里那份），
			// 队列自己只读来回报，避免两处各记一份、改了一处另一处还显示旧值。
			SavedDir: func() string {
				c := cfgMgr.Get() // Get 返回的是值拷贝，不能对它直接调指针方法
				return c.LibraryDir()
			},
			// 「下载音质」模式：跟随页面 / 仅下载最高 / 自动降档。
			// 现取（函数）：用户在设置里改完，下一条任务就生效，不用重启服务。
			// 抓一份就等于永远停在启动那一刻。
			QualityMode: func() string {
				c := cfgMgr.Get()
				return c.DownloadQualitySetting()
			},
			// 下载调度策略（轮询 / 随机 / 负载均衡 / 顺序）。同样是「现取」：
			// 设置页改完下一首就生效，不用重启。
			Strategy: func() string {
				return cfgMgr.Get().DownloadStrategySetting()
			},
			Health: health,
			Logf:   log.Printf,
		}
		bq = backenddl.New(*dataDir, backenddl.NewFetcher(bcfg), log.Printf)
		// 进度回调：下载器边搬字节边报，队列算百分比/速度/剩余。
		// 放在队列建好之后 —— 回调签名要绑到具体队列实例上。
		downloader.SetProgressReporter(bq.SetProgress)
		// 「此刻在打哪条源」：取音计划每次切候选上报一次，正在下载的行显示渠道。
		backenddl.SetAttemptReporter(bq.SetProgressSource)
		// ⚠️ Start 必须等 HTTP 已 listen（见下方「先建监听再开跑」）——
		// 队列取音后要回调本机 /api/download/song 落盘；服务没起来第一批
		// 恢复任务会全部 connection refused，而失败会写进任务状态。
		defer bq.Close()
		server.EnableBackendDownload(bq, bcfg)
		if av := bcfg.Availability(); !av.Ready {
			log.Printf("[INIT] 后端下载队列已创建，但当前没有可用取音渠道：%s", av.Reason)
		} else {
			log.Printf("[INIT] 后端下载队列已创建（将在服务监听后开始执行）")
		}
	}

	server.SetTakeover(tk)
	server.SetTakeoverError(tkErr)
	// 启动歌单监控调度（轮询式，重启后状态天然正确，不会因错过时刻丢任务）
	server.StartScheduler()

	// 把生效的鉴权模式说清楚：「没设 Token = 完全放开」这件事以前是静默的，
	// 端口被映射到公网也不会有人知道。见 pkg/api/middleware.go 顶部的「鉴权模式」。
	log.Printf("[AUTH] %s", server.AuthSummary())

	httpServer := &http.Server{
		Handler: server.Router(),
		// 防御 Slowloris：限制读取请求头的耗时
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		// 写超时置 0：本地音频串流是长连接，整体写超时会中断正在播放的音频。
		// 连接回收由 IdleTimeout 与请求上下文负责。
		WriteTimeout:   0,
		IdleTimeout:    120 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}

	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		// Fallback to IPv4 if dual-stack failed
		listener, err = net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", *port))
		if err != nil {
			log.Fatalf("[FATAL] Failed to bind to port %d: %v", *port, err)
		}
	}

	// 飞牛统一网关（微应用）通道：同一个 httpServer 再挂一个 Unix socket。
	//
	// 为什么 TCP 必须留着，不是「网关上线后就能删」：
	//   · `service_port=8898` 是 manifest 声明，应用中心的探活与「打开应用」的
	//     端口直连入口都还在用它；
	//   · 更硬的一条：队列取音→落盘是**从进程里打回自己** `http://127.0.0.1:8898/api/download/song`
	//     （见下面 bq.Start 的注释），只有 TCP 监听能满足。
	// 所以这里是「TCP + Unix socket 并行」，不是替换。
	//
	// 启动前必须清残留：上一次进程被 kill -9 时 socket 文件会留在盘上，而
	// `net.Listen("unix", ...)` 遇到已存在的文件会直接 `bind: address already in use`，
	// 表现成「应用重启后一直起不来、日志只有一行 bind 失败」。
	var unixListener net.Listener
	if strings.TrimSpace(*socketPath) != "" {
		if err := os.MkdirAll(filepath.Dir(*socketPath), 0o755); err != nil {
			log.Printf("[GATEWAY] 创建 socket 目录失败（继续只用 TCP）：%v", err)
		} else {
			if _, statErr := os.Stat(*socketPath); statErr == nil {
				_ = os.Remove(*socketPath)
			}
			ul, uerr := net.Listen("unix", *socketPath)
			if uerr != nil {
				// socket 起不来不该拦住整个应用：TCP 还在，端口直连照旧可用。
				log.Printf("[GATEWAY] 监听 Unix socket 失败（继续只用 TCP）：%v", uerr)
			} else {
				// 0666：网关进程（trim_http_cgi，root）要能连上；同机普通用户也只在本机
				// 内网信任模型下才有意义。文件权限本身就是这层的边界。
				if cerr := os.Chmod(*socketPath, 0o666); cerr != nil {
					log.Printf("[GATEWAY] chmod socket 失败（不影响连接）：%v", cerr)
				}
				unixListener = ul
				log.Printf("[GATEWAY] 已监听 Unix socket %s（飞牛统一网关入口）", *socketPath)
			}
		}
	}

	// 先建监听再开跑：队列的取音→落盘要回调本机 /api/download/song，
	// 服务没 listen 就 Start，重启恢复的第一批任务会全部 connection refused。
	if bq != nil {
		bq.Start()
	}

	// 后台「音质补强」轮：把「收藏时各渠道都没给无损」的那批歌，按用户设的节奏
	// （默认 4 小时一轮、一轮 3 首）重试。
	//
	// ⚠️ 必须放在 `httpServer.Serve` **之后**启动（虽然它第一轮要等一个间隔才动手）：
	// 补强最终会走 autoDownload → postDownload，那是**从进程里打回自己 HTTP 接口**的
	// 一条路（`localAPI`）。服务还没 listen 就起循环，第一轮的自调用会全部连不上，
	// 而这些失败是记冷却位的 —— 等于白等一轮。
	//
	// v2.22：是否启动由用户配置决定（UpgradeSweepOn）。StartUpgradeSweeper 自身是幂等的，
	// 关着就不起 —— 这样「用户在设置里关掉补强」在**重启后**也不会偷偷跑起来
	// （以前是：循环照起，每轮在 deps 里判 favAutoDownload，改开关都得重启）。
	if ic != nil && cfgMgr.Get().UpgradeSweepOn() {
		ic.StartUpgradeSweeper()
	}
	// 每日推荐预构建（v2.38.0，缺省关）。放在 Serve **之后**起：
	// 它第一件事可能是「启动补做」，要现算一遍今日推荐（搜索 + 解析），
	// 与补强轮同一个理由 —— 服务没 listen 时打自己的接口会全失败。
	if ic != nil && cfgMgr.Get().DailyPrebuildOn() {
		ic.StartDailyPrebuild()
	}

	// 每日测速重排（2026-12-02，缺省开）：每天 DailyTopHour 点把启用池按最近
	// DailyTopDays 天的成功率重写成前 DailyTopLimit 个（池顺序即取链优先级）。
	// 没有样本时它什么都不做 —— 不会因为「今天没测过」把用户的池清空。
	stopDailyRank := sourcesMgr.StartDailyRank(sources.DailyRankOptions{
		Enabled: func() bool { return cfgMgr.Get().DailyTopOn() },
		TopN:    func() int { return cfgMgr.Get().DailyTopLimit() },
		Hour:    func() int { return cfgMgr.Get().DailyTopHour() },
		Days:    func() int { return cfgMgr.Get().DailyTopDays() },
		// 到点先测一遍所有源，再按刚拿到的成绩选前 N 个（自动测速关着时是空操作）。
		BeforeRank: func() { sourcesMgr.RunAutoProbeOnce(time.Now()) },
	})

	// 服务端自动测速（2026-12-06 用户：「前面说的自动测试，后段不能测试吗？
	// 页面不可能一直挂着啊」）。v2.41.0 的巡检定时器活在音源页里，关掉标签页就停，
	// 成绩单于是停在最后一次开页那天 —— 每日重排读的还是那个旧桶，池子永远不动。
	// 洛雪宿主本来就跑在本进程里（测速专用的 probeLxn），取链根本不需要浏览器，
	// 所以搬过来：每 AutoProbeEvery 小时按脚本逐个源取一次 128k 直链，
	// 结果记进同一本账。目标覆盖**所有**音源，不只启用池里的那几个。
	stopAutoProbe := sourcesMgr.StartAutoProbe(sources.AutoProbeOptions{
		Enabled: func() bool { return cfgMgr.Get().AutoProbeOn() },
		Every: func() time.Duration {
			return time.Duration(cfgMgr.Get().AutoProbeEvery()) * time.Hour
		},
		Targets: func() []sources.ProbeTarget {
			return sources.ProbeTargetsForConfig(cfgMgr.Get(), filepath.Join(*dataDir, "probe_sources"))
		},
		Resolver: probeLxn,
	})

	serveErr := make(chan error, 1)
	go func() {
		log.Printf("[READY] Server running and listening on http://0.0.0.0:%d", *port)
		if err := httpServer.Serve(listener); err != nil && err != http.ErrServerClosed {
			serveErr <- err
		}
	}()

	// Unix socket 走同一个 handler：Serve 返回时（Shutdown/Close）也只是
	// 把这条腿收掉，不当成致命错误 —— TCP 那条腿的错误才由 serveErr 上报。
	if unixListener != nil {
		go func() {
			if err := httpServer.Serve(unixListener); err != nil && err != http.ErrServerClosed {
				log.Printf("[GATEWAY] Unix socket 服务退出：%v", err)
			}
		}()
	}

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serveErr:
		if tk != nil {
			// 进程要退出了，先把官方 socket 交还回去，再谈错误上报。
			if cerr := tk.Close(); cerr != nil {
				log.Printf("[TAKEOVER] 还原官方 socket 失败: %v", cerr)
			}
		}
		log.Fatalf("[FATAL] HTTP server error: %v", err)
	case <-quit:
	}

	log.Println("[SHUTDOWN] Stopping 曲率...")

	server.StopScheduler()

	// 先停下载队列再关 HTTP：队列在途任务会继续回调本机落盘接口，
	// 等 Shutdown 之后才停，会把「回调被拒」写成任务失败。
	// Close 会取消在途取音，被中断的任务按「进程退出」口径保留为可恢复。
	if bq != nil {
		bq.Close()
	}

	// 收掉「边听边下」在途的后台续传：取消 + 等它们把半截删掉（最多几秒）。
	// 不调也能退（进程会带走 goroutine），但会留下一堆 `.part`，要等下次启动
	// 清扫而且只在超过 1 小时之后才会被清 —— 见 pkg/intercept/tee.go 的 CloseTee。
	// 放在还 socket 之前：它是纯本地动作，不依赖官方 daemon 还在不在。
	if ic != nil {
		// 先停补强轮：它会在途起 goroutine 打自己的接口，服务已经开始收尾时别再加活。
		ic.CloseUpgradeSweeper()
		// 预构建循环同理（它可能正在算一份每日推荐）。
		ic.CloseDailyPrebuild()
		ic.CloseTee()
	}
	// 每日重排的定时器与测速账本：停掉并落盘（账本平时是节流写的，
	// 最后几秒的上报还在内存里）。
	stopDailyRank()
	stopAutoProbe()
	probeStats.Flush()

	// 先还 socket，再关 HTTP。
	//
	// 顺序很重要：接管层的 Close 会停掉自己的监听并把官方挪回原位。
	// 如果先关 HTTP 再还 socket，中间那段时间官方音乐仍然是打不开的
	// （socket 还被我们占着，但我们的服务已经不响应了）。
	if tk != nil {
		if err := tk.Close(); err != nil {
			log.Printf("[TAKEOVER] 还原官方 socket 失败: %v", err)
		} else {
			log.Println("[TAKEOVER] 已交还官方音乐入口")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("[SHUTDOWN] Graceful shutdown timed out, forcing close: %v", err)
		_ = httpServer.Close()
	} else {
		log.Println("[SHUTDOWN] All connections drained, bye.")
	}

	// 收尾：删掉自己的网关 socket 文件。
	// 不删也不致命（下次启动会先 Remove），但留着会让 `ls target/` 看到一条
	// 指向死进程的 socket，排查时容易误判成「应用还在跑」。
	if unixListener != nil && strings.TrimSpace(*socketPath) != "" {
		_ = unixListener.Close()
		if err := os.Remove(*socketPath); err != nil && !os.IsNotExist(err) {
			log.Printf("[GATEWAY] 删除 socket 失败：%v", err)
		}
	}
}

// lxScriptEntries 把「启用中的洛雪源」整理成落盘条目（顺序 = 池顺序）。
//
// 落盘（applyLXHost）、前端脚本名单（LxSourceNames）、下载取链白名单（Scripts）
// 三处必须用**同一份**条目，否则文件名对不上 —— 见 lxnode.AssignScriptFiles。
// 放在包级而不是闭包里：LxSourceNames 在 main() 里定义得更早，闭包无法前向引用。
func lxScriptEntries(c config.AppConfig) []lxnode.ScriptEntry {
	active := map[string]bool{}
	for _, id := range c.ActiveIDs() {
		active[id] = true
	}
	entries := make([]lxnode.ScriptEntry, 0, len(c.CustomSources))
	for _, cs := range c.CustomSources {
		// active 为空（老配置没这个字段）时全算选中 —— 与「没设置过 = 全用」同口径。
		if len(active) > 0 && !active[cs.ID] {
			continue
		}
		if strings.TrimSpace(cs.Script) == "" || strings.TrimSpace(cs.Name) == "" {
			continue
		}
		entries = append(entries, lxnode.ScriptEntry{ID: cs.ID, Name: cs.Name, Body: cs.Script})
	}
	return entries
}
