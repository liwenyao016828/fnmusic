package api

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Param 接口参数说明
type Param struct {
	Name     string `json:"name"`
	In       string `json:"in"` // query | body | path
	Required bool   `json:"required"`
	Desc     string `json:"desc"`
}

// Endpoint 一个对外接口的描述
type Endpoint struct {
	Method   string  `json:"method"`
	Path     string  `json:"path"`
	Summary  string  `json:"summary"`
	Category string  `json:"category"`
	Params   []Param `json:"params,omitempty"`
	Example  string  `json:"example,omitempty"`
	Notes    string  `json:"notes,omitempty"`
	Requires string  `json:"requires,omitempty"` // browser / source-script / none
	// Role 区分「外部 AI 会用的编排路径」与「纯界面自用」。
	// 只有 internalEndpoints 名单推导出来，**不要在条目里手写**（散着写必然漂移）。
	Role string `json:"role,omitempty"`
	// Hidden 为 true 时不在前端「开放接口」抽屉里展示。由 Role 推导，保持与 Role 一致。
	// 接口本身完全保留：/api/catalog 仍会返回它，AI 加一个参数就能看到全部。
	Hidden bool `json:"hidden,omitempty"`
}

const (
	// roleCore：AI 替用户操作这个应用时会走到的接口（默认）。
	roleCore = "core"
	// roleInternal：纯界面自用、或调用方不该主动碰的（写队列副本、脚本内部协议、整体配置写入…）。
	//
	// 判定口径只有一条：**AI 调它是帮用户干活，还是根本不该调**。
	// 撤下的是「界面内部状态」与「危险的整体写操作」，不是「我不常用」。
	roleInternal = "internal"
)

// internalEndpoints 是 internal 的**唯一名单**（键 = "METHOD /path"）。
//
// 为什么不按分类整块折叠（旧做法是 hiddenCategories，把「AI 大模型」「飞牛集成」全折起来）：
// 分类粒度太粗 —— 「整理与去重」16 条里既有 AI 要用的补全，也有纯界面的命名规则；
// 「飞牛集成」里 rescan 是补全后要做的，token 手工写入则绝不该被外部调。
//
// 改这张表就是改折叠范围；`catalog_test.go` 会校验每个键都对得上真实条目。
var internalEndpoints = map[string]bool{
	// 系统：窗口记忆与日志是界面自己的事
	"GET /api/ui-prefs":  true,
	"POST /api/ui-prefs": true,
	"GET /api/logs":      true,
	"POST /api/logs":     true, // 网页端上报前端错误
	"DELETE /api/logs":   true,
	// 日志存储位置（2026-10-26）：设置页的目录读写，界面自己的事
	"GET /api/logs/config":  true,
	"POST /api/logs/config": true,
	// 平台健康度：GET 留给 AI（「为什么这首歌搜不到」就该查它），清空是界面维护动作
	"DELETE /api/diagnostics/platforms": true,
	"POST /api/config":                  true, // 整体写配置太危险；读配置（GET）留给 AI 看当前设置

	// 音乐入口接管：开关本身要改环境变量 + 重启应用，不是 AI 能自行完成的动作。
	// 更重要的是 POST restore 会改变官方音乐的可用性 —— 这种能力不该由外部调用触发。
	// 自动下载记录：读留给 AI（「我收藏的歌怎么没下下来」就该查它），
	// 清空是界面维护动作 —— AI 不该自己去删用户的记录。
	"DELETE /api/auto-download/records": true,
	// 推送执行历史：读留给 AI（「这次推送为什么失败」就该查它），
	// 清空是界面维护动作。
	"DELETE /api/push/runs": true,

	"GET /api/takeover/status":   true,
	"POST /api/takeover/restore": true,

	// 音源脚本的批量维护（导入一堆脚本是界面维护动作，AI 不该自行扩面）
	"POST /api/sources/import_url":      true,
	"POST /api/sources/import_batch":    true,
	"POST /api/sources/batch_delete":    true,
	"GET /api/sources/export":           true,
	"POST /api/sources/cleanup":         true,
	"POST /api/sources/custom":          true, // 直接提交脚本正文，与 import_url 同族
	"DELETE /api/sources/custom/delete": true,
	// 启用池整批替换 / 测速上报：都是界面自己的维护动作（AI 想改池子应该逐个
	// /api/sources/active 说清楚为什么）。成绩单（GET stats）留给 AI。
	"POST /api/sources/pool":         true,
	"POST /api/sources/probe/report": true,

	// 下载队列的副本由网页端整体写回，外部写会打乱界面
	"PUT /api/download/queue": true,

	// 解析桥：pending 是网页端脚本领任务用的，claim/result 连目录都不进（见 routes.go 的 undocumentedRoutes）
	"GET /api/bridge/pending": true,

	// 监控调度与「补下载完成」回写都是页面侧闭环
	"GET /api/monitor/due":          true,
	"POST /api/monitor/tracks/mark": true,

	// 命名解析规则：界面里调正则用的，AI 用不到（补全会自动判名）
	"GET /api/library/name-rules":    true,
	"POST /api/library/name-rules":   true,
	"DELETE /api/library/name-rules": true,

	// 索引明细与首屏快照：给界面表格用的，AI 要缺口看 /api/library/gaps
	"GET /api/library/index/list":  true,
	"GET /api/library/index/stats": true,

	// 大模型配置与用量属于本应用自己的设置；AI 生成接口是给界面按钮用的
	"GET /api/ai/config":       true,
	"POST /api/ai/config":      true,
	"GET /api/ai/usage":        true,
	"POST /api/ai/usage/reset": true, // 清计数是界面维护动作
	"POST /api/ai/test":        true,
	"POST /api/ai/complete":    true,
	"GET /api/ai/models":       true, // AI 助手的模型下拉

	// AI 助手（2026-10-26 新增）：对话流式接口、能力目录、设置、操作确认
	"POST /api/assistant/chat":        true,
	"GET /api/assistant/capabilities": true,
	"GET /api/assistant/settings":     true,
	"POST /api/assistant/settings":    true,
	"POST /api/assistant/confirm":     true,
	"GET /api/assistant/sessions":     true,
	"POST /api/assistant/clear":       true,
	"GET /api/assistant/models":       true,
	"GET /api/assistant/session":      true, // 读单个会话历史
	"POST /api/assistant/session":     true, // 新建会话
	"DELETE /api/assistant/session":   true, // 删除会话

	// 飞牛令牌手工写入与连通性自检是故障排查动作
	"POST /api/fnos/check": true,
	"POST /api/fnos/token": true,

	// 代理是给音源脚本跨域用的，不是通用抓取出口
	"POST /api/proxy/http": true,

	// 外部直链转音频流：播放由界面做，AI 要落盘走 /api/download/song
	"GET /api/player/stream": true,
}

const (
	catSystem   = "系统"
	catSearch   = "搜索与发现"
	catCharts   = "榜单与歌单"
	catSources  = "音源管理"
	catDownload = "下载"
	catNAS      = "本地曲库"
	catBridge   = "AI 解析桥"
	// 「推送」是一件事的两个目标，见 HANDOVER §3.2：
	//   catMonitor = 订阅来源 → 下载落盘到本地曲库
	//   catPush    = 订阅来源 → 匹配飞牛曲库 → 写入飞牛音乐歌单（缺的可补下载）
	catMonitor  = "推送 · 下载到曲库"
	catTidy     = "整理与去重"
	catAI       = "AI 大模型"
	catFnos     = "飞牛集成"
	catAccount  = "账号连接"
	catPush     = "推送 · 飞牛歌单"
	catProxy    = "网络代理"
	catTakeover = "音乐入口接管"
	catMusicDL  = "外挂音源（musicdl）"
)

// Workflow 一条「你说一句，AI 把整件事做完」的食谱。
//
// 目录的主要读者是**代替用户操作本应用的 AI**，不是翻接口手册的人。
// 光给 111 条平铺接口，它得自己猜该串哪几条 —— 而最容易猜错的地方恰好是最要紧的
// 那一步（在线取直链必须有开着的应用页面）。所以「怎么做」写在结构里，不藏在 notes 里。
type Workflow struct {
	Task      string   `json:"task"`
	Summary   string   `json:"summary,omitempty"`
	Steps     []string `json:"steps"`
	Endpoints []string `json:"endpoints"`           // "METHOD /path"，必须能在目录里找到
	WatchOut  string   `json:"watch_out,omitempty"` // 这一步最容易失败/最贵的坑
}

// Guide 是 /api/catalog 的「先告诉 AI 这是干嘛的、该怎么做」那段。
type Guide struct {
	What      []string   `json:"what"`
	Prereq    []string   `json:"prereq"`
	Workflows []Workflow `json:"workflows"`
	Rules     []string   `json:"rules"`
}

// APICatalog 返回全部对外接口描述。
//
// 这是「接口文档」的单一数据源：既通过 GET /api/catalog 提供给外部 AI 发现，
// 也被前端「开放接口」抽屉直接渲染。接口**一条都不删**，
// 纯界面自用的那批标成 role=internal（抽屉默认不展示，AI 加看 internal 仍能用）。
//
// ⚠️ 新增接口必须同步登记到这里，否则 AI 发现不了这个能力；
// 对账分两层：源码层是 `catalog_routes_test.go` 的「路由 ↔ 目录」双向比对（路由表在 `routes.go`）；
// 线上层跑 `node .dev/catalog-audit.mjs [baseURL]`，只核「跑着的那个进程是不是源码这一版」。
func APICatalog(baseURL string) []Endpoint {
	if baseURL == "" {
		baseURL = "http://<NAS-IP>:8899"
	}

	list := []Endpoint{
		// ── 系统 ──
		{
			Method: http.MethodGet, Path: "/api/health", Summary: "健康检查与运行状态", Category: catSystem,
			Example: "curl " + baseURL + "/api/health",
			Notes:   "不需要鉴权，可用于探活。`auth_mode` 报 none / lan / token：lan 表示本机与内网免 Token、其它来源会被拒（只认 TCP 对端地址）。",
		},
		{
			Method: http.MethodGet, Path: "/api/catalog", Summary: "获取本接口目录（供 AI 自动发现）", Category: catSystem,
			Example: "curl " + baseURL + "/api/catalog",
			Notes:   "返回结构化的接口清单，AI 可先读它再决定调用哪些接口。`auth_mode` 含义同 /api/health。",
		},
		{
			Method: http.MethodGet, Path: "/api/app/version", Summary: "获取应用版本", Category: catSystem,
			Example: "curl " + baseURL + "/api/app/version",
		},
		{
			Method: http.MethodGet, Path: "/api/app/update/check", Summary: "检查 GitHub 上是否有新版本（?refresh=1 跳过 10 分钟缓存）", Category: catSystem,
			Params:  []Param{{Name: "refresh", In: "query", Desc: "1/true 跳过 10 分钟缓存强制重新检查"}},
			Example: "curl " + baseURL + "/api/app/update/check",
			Notes:   "结果缓存 10 分钟。`error` 非空表示检查失败（网络/限速/无 fpk），此时 `current` 仍有效；`has_update` 由语义化版本比较得出，预发布后缀不视为更新。",
		},
		{
			Method: http.MethodPost, Path: "/api/app/update/download", Summary: "下载新版 fpk 安装包（后台，幂等）", Category: catSystem,
			Example: "curl -X POST " + baseURL + "/api/app/update/download",
			Notes:   "立即返回，下载在后台继续；进度用 GET /api/app/update/state 轮询。已下载完成（含进程重启前下好的包）时直接复用磁盘上的 fpk，返回 ready 与已有路径。落盘位置：<数据目录>/updates/。",
		},
		{
			Method: http.MethodGet, Path: "/api/app/update/state", Summary: "查看更新下载与安装状态", Category: catSystem,
			Example: "curl " + baseURL + "/api/app/update/state",
			Notes:   "`status` 取值 idle / downloading / ready / installing / error；`progress` 为 0~100，`size` 为已下载字节。",
		},
		{
			Method: http.MethodPost, Path: "/api/app/update/install", Summary: "安装已下载的新版（会重启应用）", Category: catSystem,
			Example: "curl -X POST " + baseURL + "/api/app/update/install",
			Notes:   "脚本写在 /tmp/yinshu-update/apply-update.sh 并脱离本进程执行（需 root 或免密 sudo），会就地替换程序文件并重启本应用，因此请求可能中断。403=没有安装权限（请到飞牛应用中心手动安装 fpk）；409=安装包未就绪；日志见 /tmp/yinshu-update/install.log。",
		},
		{
			Method: http.MethodGet, Path: "/api/app/update/install/log", Summary: "读安装脚本日志尾部（排障用）", Category: catSystem,
			Example: "curl " + baseURL + "/api/app/update/install/log?lines=40",
			Notes:   "`ok=false` 表示还没有安装日志；`tail` 是最后 N 行（`lines` 1~200，默认 40）。日志在 /tmp 里，应用重启后仍可读。",
		},
		{
			Method: http.MethodGet, Path: "/api/app/update/proxy/probe", Summary: "测试已配置网络代理的可用性（通了优先走代理，不通回退官方源）", Category: catSystem,
			Example: "curl " + baseURL + "/api/app/update/proxy/probe",
			Notes: "只读，不改配置。返回 {configured,url,ok,latency_ms,version,error,checked_at,preferred_proxy}；" +
				"`configured=false` 表示没配代理（不是错误）。检查更新时后端会自动做同样的探测，这个接口供界面手动重测。" +
				"探测上限 8 秒，超时即判不通并回退官方源。",
		},
		{
			Method: http.MethodGet, Path: "/api/app/update/notice", Summary: "读取「更新完成」提示（版本号变化时提示一次）", Category: catSystem,
			Example: "curl " + baseURL + "/api/app/update/notice",
			Notes: "应用启动后前端调一次：返回 {show,version,from_version,direction,notes}。" +
				"判据是**版本号变了**（不只是走完应用内安装），所以手动装 fpk、应用中心升级同样会提示；" +
				"首次运行（没有 last_run.json）不提示。不联网，不会去查 GitHub。" +
				"前端展示过之后要调 notice/ack，否则下次启动还会提示。",
		},
		{
			Method: http.MethodPost, Path: "/api/app/update/notice/ack", Summary: "把「更新完成」提示标记为已展示", Category: catSystem,
			Example: "curl -X POST " + baseURL + "/api/app/update/notice/ack -H 'Content-Type: application/json' -d '{\"version\":\"2.21.1\"}'",
			Notes:   "body.version 必须等于当前版本号，否则返回 {ok:false}（旧页面拿着旧版本号点确认，不能把新版本的提示作废）。不读到就作废：提示要先渲染出来再 ack。",
		},
		{
			Method: http.MethodGet, Path: "/api/config", Summary: "读取应用配置（含主力平台 preferred_platforms）", Category: catSystem,
			Example: "curl " + baseURL + "/api/config",
			Notes:   "改任何设置前**先 GET 拿全量**，改完再整份 POST 回去 —— 见下一条的警告。",
		},
		{
			Method: http.MethodPost, Path: "/api/config", Summary: "更新应用配置", Category: catSystem,
			Params: []Param{
				{Name: "default_nas_dir", In: "body", Desc: "默认曲库目录"},
				{Name: "download_dir", In: "body", Desc: "下载保存目录"},
				{Name: "cache_dir", In: "body", Desc: "缓存/暂存目录（边听边存的暂存档与滚动试听缓存都放这里）；传空串 = 回到默认位置"},
				{Name: "filename_format", In: "body", Desc: "曲库文件命名格式：artist-title（默认，『歌手 - 歌名』）或 title-artist（『歌名 - 歌手』）"},
				{Name: "preferred_platforms", In: "body", Desc: "主力平台有序数组，默认 [wy,tx]；其余平台只在主力没有时兜底"},
				{Name: "update_proxy", In: "body", Desc: "应用内更新的出站代理（http/https/socks5），如 http://192.168.1.3:7890；只影响检查更新与下载安装包，内网地址始终直连"},
				{Name: "update_clear_proxy", In: "body", Desc: "传 true 清空更新代理（因为 update_proxy 带 omitempty，空串分不出「没传」和「清空」）"},
				{Name: "update_github_token", In: "body", Desc: "GitHub 个人访问令牌（只写不读，读接口只回 update_token_set 布尔）"},
				{Name: "update_token_clear", In: "body", Desc: "传 true 清空 GitHub 令牌"},
				{Name: "chart_size", In: "body", Desc: "榜单显示首数（10–300，0/缺省 = 默认 100）"},
				{Name: "chart_sizes", In: "body", Desc: "按榜单覆盖首数，如 {\"wy_19723756\":50}"},
				{Name: "chart_size_overwrite", In: "body", Desc: "与 chart_sizes_overwrite 一起用于「改回默认」：带这两个键时按整体覆盖处理，0 / 空表才会真的写进去"},
				{Name: "update_mirrors", In: "body", Desc: "更新镜像清单（有序数组，整体替换）：[{\"name\":\"gh-proxy\",\"url\":\"https://gh-proxy.com\",\"disabled\":false}]；url 可以是前缀（拼在原地址前），也可以含 {repo} 占位当「更新源」；空数组 = 只用官方源"},
				{Name: "update_mirrors_reset", In: "body", Desc: "传 true 把镜像清单恢回内置默认（只留 gh-proxy.com）。因为 update_mirrors 是指针，空数组代表「不要镜像」，两者得分清"},
				{Name: "update_mirrors_disabled", In: "body", Desc: "可选：传 true 时连同官方源一起停用（等价于清单里放一条 {url:\"github://official\",disabled:true}）；默认官方源永远兜底"},
			},
			Example: "curl -X POST " + baseURL + "/api/config -H 'Content-Type: application/json' -d '{\"download_dir\":\"/vol1/Music\"}'",
			Notes: "⚠️ 这是**选择性合并**：只有非空字段会写入（nil 切片表示不动）。" +
				"想改一项就先 GET 全量、改完整份送回，别只发一个键 —— 免得踩到没被 patch 覆盖的设置。",
		},
		{
			Method: http.MethodGet, Path: "/api/ui-prefs", Summary: "读取全部窗口记忆（各页面点击状态）", Category: catSystem,
			Example: "curl " + baseURL + "/api/ui-prefs",
			Notes:   "返回前端各页面的选中状态（发现页 Tab、榜单/搜索平台、NAS 目录、播放模式等），持久化在服务端 ui_prefs.json，跨浏览器共享。",
		},
		{
			Method: http.MethodPost, Path: "/api/ui-prefs", Summary: "合并写入窗口记忆", Category: catSystem,
			Params: []Param{
				{Name: "key", In: "body", Desc: "记忆键名，如 discover_tab / search_platform / nas_dir / play_mode"},
				{Name: "value", In: "body", Desc: "任意 JSON 值（字符串 / 数字 / 布尔 / 对象）"},
			},
			Example: "curl -X POST " + baseURL + "/api/ui-prefs -H 'Content-Type: application/json' -d '{\"search_platform\":\"wy\"}'",
			Notes:   "body 为 {key: value, ...} 的扁平对象，逐键合并；非法键名（含路径分隔符/空格/超长）会被拒绝。",
		},
		{
			Method: http.MethodGet, Path: "/api/logs", Summary: "读取后端运行日志", Category: catSystem,
			Params: []Param{
				{Name: "limit", In: "query", Desc: "返回条数，默认 200，最大 2000"},
				{Name: "format", In: "query", Desc: "传 zip 时改为**打包下载**（日志 + 环境信息 + 脱敏配置），用于反馈问题"},
			},
			Example: "curl '" + baseURL + "/api/logs?limit=100'",
			Notes: "内存里留最近 2000 条，**默认同时落盘**到 `<数据目录>/logs/qulv.log`（可在设置里换目录或关掉）。" +
				"关掉落盘时只留内存、重启即清空。`log_file` 字段回当前落盘路径，空 = 未落盘。" +
				"`source` 区分 `backend` / `frontend`。" +
				"`?format=zip` 打包下载日志+环境信息+脱敏配置，可安全外发。",
		},
		{
			Method: http.MethodDelete, Path: "/api/logs", Summary: "清空后端运行日志缓冲", Category: catSystem,
			Example: "curl -X DELETE '" + baseURL + "/api/logs'",
			Notes:   "只清内存里的记录，不影响任何文件与配置。",
		},
		{
			Method: http.MethodPost, Path: "/api/logs", Summary: "网页端上报前端错误到运行日志", Category: catSystem,
			Example: "curl -X POST '" + baseURL + "/api/logs' -H 'Content-Type: application/json' -d '{\"level\":\"error\",\"message\":\"导出歌单失败\"}'",
			Notes: "**给网页端自己用的**：界面提示只留一句人话，完整信息（接口路径、堆栈）经这里进日志。" +
				"body 为 `{source, level, message}`：`level` 只认 `info` / `warn` / `error`（其他按 `info` 处理），" +
				"`message` 必填、超 2000 字符截断，`source` 省略时按 `frontend` 记。",
		},
		{
			Method: http.MethodGet, Path: "/api/logs/config", Summary: "读取日志落盘设置", Category: catSystem,
			Example: "curl '" + baseURL + "/api/logs/config'",
			Notes: "返回 `{enabled, log_dir, effective_dir, log_file}`：`enabled` 落盘开没开（默认开）；" +
				"`log_dir` 为用户自定义目录（空串 = 用默认位置）；`effective_dir` 实际生效目录（关闭时为空）；" +
				"`log_file` 当前实际写入的文件路径（关闭时为空）。",
		},
		{
			Method: http.MethodPost, Path: "/api/logs/config", Summary: "设置日志落盘（开关 / 目录）", Category: catSystem,
			Example: "curl -X POST '" + baseURL + "/api/logs/config' -H 'Content-Type: application/json' -d '{\"enabled\":true,\"log_dir\":\"/vol1/Logs\"}'",
			Notes: "body `{enabled?, log_dir?}`：`enabled` 开/关落盘（默认开，落盘到 `<数据目录>/logs`）；" +
				"`log_dir` 传路径 = 换目录，空串 = 回默认位置。即时生效、跨重启保留。" +
				"自定义目录须为绝对路径且在 NAS 存储卷内。文件按 20MB 轮转，只留两代。",
		},
		{
			Method: http.MethodGet, Path: "/api/diagnostics/platforms", Summary: "查看各平台请求健康度（失败计数与最近明细）", Category: catSystem,
			Params:  []Param{{Name: "limit", In: "query", Desc: "最近明细条数，默认 20，最大 200"}},
			Example: "curl '" + baseURL + "/api/diagnostics/platforms'",
			Notes: "平台接口悄悄改版时，界面往往只表现为「搜到 0 条」。这里把失败摊开：`failed` = 请求没成功" +
				"（HTTP 非 200 / 网络错误，确定是故障）；`empty` = 请求成功但 0 条结果（**不算失败**，是平台退化的第一信号）。" +
				"统计从进程启动开始，重启清零；不含历史。",
		},
		{
			Method: http.MethodDelete, Path: "/api/diagnostics/platforms", Summary: "清空平台请求健康度统计", Category: catSystem,
			Example: "curl -X DELETE '" + baseURL + "/api/diagnostics/platforms'",
			Notes:   "只清内存里的计数与明细，不影响任何文件与配置。",
		},

		// ── 搜索与发现 ──
		{
			Method: http.MethodGet, Path: "/api/search", Summary: "全网搜索歌曲（多平台聚合去噪）", Category: catSearch,
			Params: []Param{
				{Name: "q", In: "query", Required: true, Desc: "关键词，如「周杰伦 夜曲」"},
				{Name: "source", In: "query", Desc: "平台 wy/tx/kg/kw 或 musicdl 源名（mg/bq/bi…），默认 all 聚合"},
				{Name: "page", In: "query", Desc: "页码，默认 1"},
				{Name: "page_size", In: "query", Desc: "每页条数，默认 20，上限 50"},
				{Name: "include", In: "query", Desc: "额外来源，逗号分隔，目前支持 lx（洛雪音源脚本）。缺省不含"},
				{Name: "budget_ms", In: "query", Desc: "最多等多久（毫秒，上限 120000），到点只返回已经回来的平台结果。缺省 0 = 等全"},
				{Name: "credits", In: "query", Desc: "填 1 时补取原唱/翻唱证据（version_type / original_artist）。缺省不补"},
			},
			Example: "curl '" + baseURL + "/api/search?q=周杰伦%20夜曲&source=all&include=lx'",
			Notes: "不需要浏览器（`include=lx` 要洛雪宿主在跑）。`include=lx` 的 source 形如 `lx:wy`，可直接喂给 /api/library/repair/replace 的 platform，" +
				"quality / file_size 可能为空（脚本不给，不编造）。`budget_ms=12000` 避开 30s 超时；`budget_hit=true` 即到点截断。",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/search/stream", Summary: "全网搜索歌曲（NDJSON 流式，逐平台推送）", Category: catSearch,
			Params: []Param{
				{Name: "q", In: "query", Required: true, Desc: "关键词，如「周杰伦 夜曲」"},
				{Name: "source", In: "query", Desc: "平台 wy/tx/kg/kw，默认 all 聚合"},
				{Name: "page", In: "query", Desc: "页码，默认 1"},
			},
			Example: "curl -N '" + baseURL + "/api/search/stream?q=周杰伦%20夜曲&source=all'",
			Notes: "与 /api/search 同数据源，但响应为 NDJSON 事件流：meta（平台清单）→ 每个源一条 " +
				"partial（list 可为空）或 platform_timeout → done（total/timeout_platforms/elapsed_ms）。" +
				"整体 20s 封顶：慢源不再拖死整个请求，先到的结果先返回。适合界面渐进展示与长尾源超时的场景。",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/music/qualities", Summary: "查询某首歌在指定平台真实可用的音质档位", Category: catSearch,
			Params: []Param{
				{Name: "source", In: "query", Required: true, Desc: "平台 wy/tx/kg/kw"},
				{Name: "id", In: "query", Required: true, Desc: "平台歌曲标识（也可传 songmid / hash）"},
				{Name: "name", In: "query", Desc: "曲名。缺省时无法搜索，将直接返回空音质列表"},
				{Name: "singer", In: "query", Desc: "歌手，提高匹配准确度"},
			},
			Example: "curl '" + baseURL + "/api/music/qualities?source=wy&id=186016&name=晴天&singer=周杰伦'",
			Notes: "实现方式为「搜索 + 按 ID 匹配」：各平台详情接口实测普遍不可用（网易不返回音质、" +
				"QQ 缺无损、酷狗返回空壳、酷我要 token），故改用与 /api/search 同一数据源。" +
				"返回 qualitys 按档位从高到低排列，best 为最高可用档位；" +
				"matched_by 说明匹配方式（id / name_singer / none），none 时 qualitys 为空 —— 绝不臆造档位。",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/search/lyric", Summary: "按歌曲信息抓取 LRC 歌词（含翻译）", Category: catSearch,
			Params: []Param{
				{Name: "source", In: "query", Desc: "wy/tx/kg/kw"},
				{Name: "songmid", In: "query", Desc: "平台歌曲 ID"},
				{Name: "title", In: "query", Desc: "歌名（无 songmid 时用于检索）"},
				{Name: "singer", In: "query", Desc: "歌手"},
				{Name: "duration", In: "query", Desc: "时长（秒），用于匹配校验"},
			},
			Example:  "curl '" + baseURL + "/api/search/lyric?source=wy&songmid=186016&title=夜曲&singer=周杰伦'",
			Notes:    "返回 data.lyric 原文与 data.tlyric 翻译。",
			Requires: "none",
		},

		// ── 榜单与歌单 ──
		{
			Method: http.MethodGet, Path: "/api/charts/toplists", Summary: "获取排行榜列表", Category: catCharts,
			Params:   []Param{{Name: "source", In: "query", Desc: "平台，默认 kw"}},
			Example:  "curl '" + baseURL + "/api/charts/toplists?source=kw'",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/charts/detail", Summary: "获取排行榜详情（歌曲列表）", Category: catCharts,
			Params: []Param{
				{Name: "id", In: "query", Required: true, Desc: "榜单 ID（来自 toplists）"},
				{Name: "source", In: "query", Desc: "平台"},
			},
			Example:  "curl '" + baseURL + "/api/charts/detail?id=93&source=kw'",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/charts/playlists", Summary: "获取分类歌单列表", Category: catCharts,
			Params: []Param{
				{Name: "category", In: "query", Desc: "分类，默认「全部」"},
				{Name: "page", In: "query", Desc: "页码"},
				{Name: "limit", In: "query", Desc: "每页数量，默认 24"},
				{Name: "source", In: "query", Desc: "平台"},
			},
			Example:  "curl '" + baseURL + "/api/charts/playlists?category=全部&limit=24'",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/charts/playlist/categories", Summary: "获取某平台的歌单分类（供前端快捷筛选）", Category: catCharts,
			Params: []Param{
				{Name: "source", In: "query", Desc: "平台 wy/tx/kg/kw，默认 wy"},
			},
			Example: "curl '" + baseURL + "/api/charts/playlist/categories?source=tx'",
			Notes: "**各平台能力不同**：网易云有固定分类表；QQ 从它的分类配置接口**动态拉取**" +
				"（不写死 id 映射，避免它调整后静默失效）；酷狗 / 酷我当前的歌单接口不吃分类参数，" +
				"返回**空数组**（而不是报错），前端据此隐藏筛选条。" +
				"拉取失败同样返回空数组并附 warning，不阻塞页面。",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/charts/playlist/detail", Summary: "获取歌单详情（歌曲列表）", Category: catCharts,
			Params: []Param{
				{Name: "url", In: "query", Desc: "歌单**分享链接**（推荐）。支持网易云 / QQ / 酷狗 / 酷我，会自动识别平台并抽出 id"},
				{Name: "id", In: "query", Desc: "歌单 ID（不传 url 时使用）"},
				{Name: "source", In: "query", Desc: "平台 wy/tx/kg/kw，默认 wy"},
			},
			Example: "curl '" + baseURL + "/api/charts/playlist/detail?url=https%3A%2F%2Fmusic.163.com%2F%23%2Fplaylist%3Fid%3D123456'",
			Notes: "用户从平台 App「复制链接」拿到的是分享链接而不是裸 id，所以这里支持直接传 url。" +
				"**App 短链也能直接传**（163cn.tv / c6.y.qq.com/… / t1.kugou.com 等）—— " +
				"短码里不是 id，后端会跟随重定向或解析其 JSON 拿到真实地址再识别。" +
				"认不出平台、或短码已失效时返回 400 + 中文指引，不会静默当成搜索关键词。",
			Requires: "none",
		},

		// ── 音源管理 ──
		{
			Method: http.MethodGet, Path: "/api/sources/api", Summary: "列出「按服务地址」接入的 API 音源", Category: catSources,
			Example: "curl " + baseURL + "/api/sources/api",
			Notes:   "返回**不回显 token**，只给 has_token 布尔值。协议 label 为中文说明。",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/api", Summary: "新增 / 更新一个 API 音源（按服务地址）", Category: catSources,
			Params: []Param{
				{Name: "base_url", In: "body", Required: true, Desc: "服务地址，如 http://192.168.1.10:8080"},
				{Name: "token", In: "body", Desc: "鉴权令牌（可选）。更新时留空表示不修改"},
				{Name: "protocol", In: "body", Desc: "协议 lx_script / lx_server / lx_api；留空则自动探测"},
				{Name: "name", In: "body", Desc: "显示名，默认用服务地址"},
				{Name: "id", In: "body", Desc: "传入则更新已有项"},
			},
			Example: "curl -X POST " + baseURL + "/api/sources/api -H 'Content-Type: application/json' -d '{\"base_url\":\"http://192.168.1.10:8080\"}'",
			Notes: "这是**服务型**音源：后端直接请求该地址拿直链，**不执行任何第三方 JS**。" +
				"与脚本型音源（/api/sources/import_url，浏览器执行）互补。" +
				"同地址重复添加视为更新，不会堆重复项。" +
				"支持内网/本机地址（如 http://192.168.1.10:8080、http://127.0.0.1:3000），无需额外配置。",
		},
		{
			Method: http.MethodDelete, Path: "/api/sources/api", Summary: "删除一个 API 音源", Category: catSources,
			Params:  []Param{{Name: "id", In: "query", Required: true, Desc: "音源 ID"}},
			Example: "curl -X DELETE '" + baseURL + "/api/sources/api?id=api_xxx'",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/api/detect", Summary: "探测服务地址属于哪种音源协议（不保存）", Category: catSources,
			Params: []Param{
				{Name: "base_url", In: "body", Required: true, Desc: "服务地址"},
				{Name: "token", In: "body", Desc: "鉴权令牌（可选）"},
			},
			Example: "curl -X POST " + baseURL + "/api/sources/api/detect -H 'Content-Type: application/json' -d '{\"base_url\":\"http://192.168.1.10:8080\"}'",
			Notes: "依次尝试三种协议（路由互不相同，不会互相误判）：" +
				"私有 REST（GET /url）→ 标准 LX Server（GET /api/music/url）→ 自建中转 API（POST /music/url）。" +
				"404 视为该协议不存在；返回 JSON 且含 url/code/data 即视为匹配 —— " +
				"探针歌曲本身解析失败也算匹配，避免「歌下架」被误判成「音源坏了」。",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/api/resolve", Summary: "用指定的 API 音源取一条可播直链", Category: catSources,
			Params: []Param{
				{Name: "id", In: "body", Required: true, Desc: "API 音源 ID"},
				{Name: "platform", In: "body", Required: true, Desc: "平台 wy / tx / kg / kw"},
				{Name: "song_id", In: "body", Required: true, Desc: "平台内的歌曲 ID"},
				{Name: "quality", In: "body", Desc: "音质档位，默认 320k"},
			},
			Example: "curl -X POST " + baseURL + "/api/sources/api/resolve -H 'Content-Type: application/json' -d '{\"id\":\"api_xxx\",\"platform\":\"wy\",\"song_id\":\"421423808\"}'",
			Notes:   "前端播放/下载时调用它取直链，因此**无需在浏览器里执行任何第三方代码**。",
		},
		{
			Method: http.MethodGet, Path: "/api/protocols", Summary: "列出音源协议（官方协议 / LX 协议）及各自能力与就绪状态", Category: catSources,
			Notes: "官方协议由后端内置，免脚本即可搜索 / 逛榜单 / 看歌词；" +
				"LX 协议是浏览器沙箱执行的用户脚本，负责取直链。二者互补，不是替代关系。",
			Example:  "curl " + baseURL + "/api/protocols",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/lx/host", Summary: "服务端洛雪宿主状态（是否开启 / 启动中 / 已就绪 / 失败原因）", Category: catSources,
			Example: "curl " + baseURL + "/api/lx/host",
			Notes: "state：off（没开，默认）/ starting / ready（base 是它的本地地址）/ " +
				"failed（error 写原因）/ stopped。宿主是 Node 子进程，跑用户自己的洛雪音源脚本，" +
				"给后端下载队列提供一条「平台直链取不到时再兜一层」的取音渠道。",
			Requires: "none",
		},
		{
			Method: http.MethodPost, Path: "/api/lx/host", Summary: "开启 / 关闭服务端洛雪宿主（当场起停，不用重启应用）", Category: catSources,
			Params: []Param{
				{Name: "enabled", In: "body", Required: true, Desc: "true=开启宿主，false=关闭"},
				{Name: "port", In: "body", Desc: "宿主本地端口，0 或不传 = 默认 8920"},
			},
			Example: "curl -X POST " + baseURL + "/api/lx/host -H 'Content-Type: application/json' -d '{\"enabled\":true}'",
			Notes: "会同时把启用中音源的脚本正文重新落盘并起停子进程，" +
				"所以返回的 data 是**切换之后**的新状态（可能还是 starting，刷新 GET 看最终结果）。" +
				"它跟在配置里的 lx_server_enabled 是同一个开关，改配置后不重启也能用这条接口生效。",
		},
		{
			Method: http.MethodGet, Path: "/api/lx/cool", Summary: "洛雪取音的按源冷却状态（哪个源被限流 / 还剩多久 / 最后失败原因）", Category: catSources,
			Example: "curl " + baseURL + "/api/lx/cool",
			Notes: "只读。一个源连续 2 次传输层失败就冷却 30s 起、翻倍封顶 5 分钟，" +
				"按源隔离（别的源照常取音）。items 为空 = 现在没有源在冷却。" +
				"「这首不行」这类真结论不触发冷却，也不写负缓存。",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/lx/scripts", Summary: "洛雪音源脚本的成功率（每个脚本被问了几轮、交回几次）", Category: catSources,
			Example: "curl " + baseURL + "/api/lx/scripts",
			Notes: "只读。取链时按「平滑成功率」自动挑前 N 个脚本（缺省 8，" +
				"配置键 lx_scripts_auto / lx_scripts_limit），不再把勾选的全部挨个问。" +
				"rate 是平滑后的百分比（从没问过显示 50）；items 按成功率降序。" +
				"记账只在内存里，重启后重新累积。",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/sources", Summary: "列出已导入音源与当前激活音源", Category: catSources,
			Example:  "curl " + baseURL + "/api/sources",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/sources/script", Summary: "读取某条音源的脚本正文", Category: catSources,
			Params:  []Param{{Name: "id", In: "query", Required: true, Desc: "音源 ID（也可用 /api/sources/{id}/script 路径写法）"}},
			Example: "curl '" + baseURL + "/api/sources/script?id=custom_1700000000'",
			Notes:   "返回原始 JS 正文，用于排查音源问题或导出单条脚本；要备份全部音源用 /api/sources/export。",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/active", Summary: "启用 / 停用音源（多选激活）", Category: catSources,
			Params: []Param{
				{Name: "id", In: "body", Required: true, Desc: "音源 ID"},
				{Name: "active", In: "body", Desc: "true=加入启用池（追加到池尾，池有序 = 取链优先级）；false=从池里摘掉；**不传**=旧语义「池里只留它」"},
			},
			Notes: "启用池可以同时有多个音源：取链按池内顺序试，第一个失败自动换下一个。池为空是合法状态（用户有权一个都不启用）。" +
				"响应里的 active_source_id 恒等于池首（给只认单值的旧调用方），完整池见 active_source_ids。",
			Example: "curl -X POST " + baseURL + "/api/sources/active -H 'Content-Type: application/json' -d '{\"id\":\"custom_1700000000\",\"active\":true}'",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/pool", Summary: "整批写启用池（顺序即取链优先级）", Category: catSources,
			Params: []Param{
				{Name: "ids", In: "body", Required: true, Desc: "音源 ID 数组，按优先级从高到低排列；空数组 = 一个都不启用"},
			},
			Example: "curl -X POST " + baseURL + "/api/sources/pool -H 'Content-Type: application/json' -d '{\"ids\":[\"custom_a\",\"custom_b\"]}'",
			Notes: "与 /api/sources/active 的区别是**一次给全**：那条只能追加到池尾或摘掉一个，" +
				"要做「按成功率重排」必须整批写。未知 ID 会被丢弃（响应 data.dropped 是丢弃数）。",
		},
		{
			Method: http.MethodGet, Path: "/api/sources/probe/stats", Summary: "音源测速成绩单（按天记账）", Category: catSources,
			Params: []Param{
				{Name: "days", In: "query", Desc: "统计窗口，缺省 1（只看今天），最多 14 天"},
				{Name: "top", In: "query", Desc: "推荐名单取几个，缺省 5"},
			},
			Example: "curl '" + baseURL + "/api/sources/probe/stats?days=7'",
			Notes: "rate 是**平滑后**的成功率（(ok+1)/(ok+fail+2)，0–100），只含有样本的音源：" +
				"测一次成功不会立刻顶到 100%，一次失败也不会直接归零。data.recommend 是最近窗口的前若干名，" +
				"每日重排就是把启用池写成这一串（见配置 source_daily_top / source_daily_top_n / source_daily_top_at）。",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/probe/report", Summary: "上报测速结果（网页端调用）", Category: catSources,
			Params: []Param{
				{Name: "items", In: "body", Desc: "[{id, ok, fail}]，ok/fail 是次数不是布尔"},
			},
			Example: "curl -X POST " + baseURL + "/api/sources/probe/report -H 'Content-Type: application/json' -d '{\"items\":[{\"id\":\"custom_a\",\"ok\":1,\"fail\":0}]}'",
			Notes:   "由音源页在每次真实取链测速后上报；账本落 &lt;数据目录&gt;/probe_stats.json，只留最近 14 天。",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/import_url", Summary: "通过 URL 导入第三方音源脚本", Category: catSources,
			Params: []Param{
				{Name: "url", In: "body", Required: true, Desc: "脚本 raw 链接"},
				{Name: "name", In: "body", Desc: "音源别名"},
			},
			Example: "curl -X POST " + baseURL + "/api/sources/import_url -H 'Content-Type: application/json' -d '{\"url\":\"https://example.com/latest.js\",\"name\":\"我的音源\"}'",
			Notes:   "仅允许 http/https 公网地址，禁止内网与回环地址（SSRF 防护）。",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/import_batch", Summary: "批量导入音源（在线 URL + 本地脚本，自动去重）", Category: catSources,
			Params: []Param{
				{Name: "urls", In: "body", Desc: "在线脚本地址数组，如 [\"https://a.js\",\"https://b.js\"]"},
				{Name: "scripts", In: "body", Desc: "本地脚本数组，每项 {filename, content, name?}"},
			},
			Example: "curl -X POST " + baseURL + "/api/sources/import_batch -H 'Content-Type: application/json' -d '{\"urls\":[\"https://example.com/a.js\"],\"scripts\":[{\"filename\":\"mine.js\",\"content\":\"/*! @name 我的音源 */\"}]}'",
			Notes: "两类可混用，单次合计上限 50 条。ID 由脚本内容哈希生成，因此：① 批量导入不会 ID 冲突；" +
				"② 重复导入同一脚本自动跳过（结果里 status=skipped），不会产生副本。" +
				"元数据（@name/@version/@author/@description）自动从脚本头部注释提取，无需手工填写。" +
				"在线地址同样受 SSRF 防护约束。",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/custom", Summary: "新增自定义音源（直接提交脚本正文）", Category: catSources,
			Params: []Param{
				{Name: "script", In: "body", Required: true, Desc: "脚本正文"},
				{Name: "name", In: "body", Desc: "音源别名"},
				{Name: "description", In: "body", Desc: "描述"},
				{Name: "version", In: "body", Desc: "版本"},
				{Name: "author", In: "body", Desc: "作者"},
				{Name: "filename", In: "body", Desc: "原始文件名（仅作展示）"},
			},
			Example: "curl -X POST " + baseURL + "/api/sources/custom -H 'Content-Type: application/json' -d '{\"name\":\"我的音源\",\"script\":\"/*! @name 我的音源 */\"}'",
			Notes: "ID 是时间戳（custom_<unix>），与 import_batch 的内容哈希 ID 不同：" +
				"同一条脚本重复提交会产生副本，要幂等导入请用 /api/sources/import_batch 或 POST /api/sources/cleanup 去重。",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/batch_delete", Summary: "批量删除音源", Category: catSources,
			Params:  []Param{{Name: "ids", In: "body", Required: true, Desc: "音源 ID 数组"}},
			Example: "curl -X POST " + baseURL + "/api/sources/batch_delete -H 'Content-Type: application/json' -d '{\"ids\":[\"custom_ab12\"]}'",
			Notes:   "删除激活中的音源会自动改选剩余的第一个；返回 not_found 便于核对传错的 ID。",
		},
		{
			Method: http.MethodDelete, Path: "/api/sources/custom/delete", Summary: "删除单条自定义音源", Category: catSources,
			Params:  []Param{{Name: "id", In: "query", Required: true, Desc: "音源 ID（界面用 POST + body 的 id / source_id，两种方法等价）"}},
			Example: "curl -X DELETE '" + baseURL + "/api/sources/custom/delete?id=custom_1700000000'",
			Notes:   "删除激活中的音源会自动改选剩余的第一个；删除 API 型音源请用 DELETE /api/sources/api。",
		},
		{
			Method: http.MethodGet, Path: "/api/sources/export", Summary: "导出全部音源（备份 / 迁移到其他设备）", Category: catSources,
			Example: "curl " + baseURL + "/api/sources/export",
			Notes:   "返回的 data.scripts 可直接作为 POST /api/sources/import_batch 的 body，在新设备一键还原。",
		},
		{
			Method: http.MethodPost, Path: "/api/sources/cleanup", Summary: "清理重复音源（内容相同者只留最早一条）", Category: catSources,
			Params:  []Param{{Name: "dry_run", In: "body", Desc: "默认 true 只报告；传 false 才真删"}},
			Example: "curl -X POST " + baseURL + "/api/sources/cleanup -H 'Content-Type: application/json' -d '{\"dry_run\":true}'",
			Notes:   "兼容历史数据：早期导入用时间戳 ID，可能与后来导入的同内容脚本并存。默认干跑，避免误删。",
		},

		// ── 下载 ──
		{
			Method: http.MethodPost, Path: "/api/download/song", Summary: "下载单曲到 NAS（需先拿到直链）", Category: catDownload,
			Params: []Param{
				{Name: "name", In: "body", Required: true, Desc: "歌名"},
				{Name: "singer", In: "body", Required: true, Desc: "歌手"},
				{Name: "album", In: "body", Desc: "专辑"},
				{Name: "cover", In: "body", Desc: "封面 URL，会写入标签"},
				{Name: "url", In: "body", Required: true, Desc: "音频直链"},
				{Name: "referer", In: "body", Desc: "防盗链 Referer"},
				{Name: "quality", In: "body", Desc: "实际音质，用于决定落盘扩展名"},
				{Name: "embed_lyric", In: "body", Desc: "是否把歌词内嵌进音频标签"},
				{Name: "write_lrc", In: "body", Desc: "是否同时写出同名 .lrc"},
				{Name: "embed_cover", In: "body", Desc: "是否内嵌封面（字段缺失＝内嵌；只有显式 false 才不抓）"},
			},
			Example:  "curl -X POST " + baseURL + "/api/download/song -H 'Content-Type: application/json' -d '{\"name\":\"夜曲\",\"singer\":\"周杰伦\",\"url\":\"https://.../a.flac\",\"embed_lyric\":true,\"write_lrc\":true}'",
			Notes:    "直链需由调用方提供（通常来自 /api/bridge/resolve 或已在播放器解析过的链接）。",
			Requires: "none",
		},
		{
			Method: http.MethodPost, Path: "/api/download/enrich", Summary: "给已落盘的文件补标签（不重下音频）", Category: catDownload,
			Params: []Param{
				{Name: "path", In: "body", Required: true, Desc: "已落盘音频的绝对路径，必须在下载目录内"},
				{Name: "name", In: "body", Required: true, Desc: "歌名"},
				{Name: "singer", In: "body", Required: true, Desc: "歌手"},
				{Name: "album", In: "body", Desc: "专辑"},
				{Name: "cover", In: "body", Desc: "封面 URL，会写入标签"},
				{Name: "embed_lyric", In: "body", Desc: "是否把歌词内嵌进音频标签"},
				{Name: "write_lrc", In: "body", Desc: "是否同时写出同名 .lrc"},
				{Name: "embed_cover", In: "body", Desc: "是否内嵌封面（字段缺失＝内嵌）"},
			},
			Example:  "curl -X POST " + baseURL + "/api/download/enrich -H 'Content-Type: application/json' -d '{\"path\":\"/vol1/Music/a.mp3\",\"name\":\"夜曲\",\"singer\":\"周杰伦\",\"embed_lyric\":true,\"write_lrc\":true}'",
			Notes:    "给**已经存在**的文件补标签，不重新下载音频 —— 「边听边下」提升出来的文件正是靠它补上标题/歌手/封面/歌词。path 必须在下载目录内（这个接口会写盘）。",
			Requires: "none",
		},
		{
			Method: http.MethodPost, Path: "/api/download/batch", Summary: "批量下载（服务端后台并发队列）", Category: catDownload,
			Params:  []Param{{Name: "songs", In: "body", Required: true, Desc: "SongPayload 数组"}},
			Example: "curl -X POST " + baseURL + "/api/download/batch -H 'Content-Type: application/json' -d '{\"songs\":[{...}]}'",
		},
		{
			Method: http.MethodGet, Path: "/api/download/batch/status", Summary: "查询批量下载任务进度", Category: catDownload,
			Params:  []Param{{Name: "task_id", In: "query", Required: true, Desc: "批量任务 ID"}},
			Example: "curl '" + baseURL + "/api/download/batch/status?task_id=task_123'",
		},
		{
			Method: http.MethodPost, Path: "/api/download/check", Summary: "批量检查歌曲是否已下载", Category: catDownload,
			Params:  []Param{{Name: "songs", In: "body", Required: true, Desc: "待检查歌曲数组"}},
			Example: "curl -X POST " + baseURL + "/api/download/check -H 'Content-Type: application/json' -d '{\"songs\":[{\"id\":\"1\",\"name\":\"夜曲\",\"singer\":\"周杰伦\"}]}'",
		},
		{
			Method: http.MethodPost, Path: "/api/download/library/lookup", Summary: "批量查询曲库里是否已有这些歌", Category: catDownload,
			Params:  []Param{{Name: "songs", In: "body", Required: true, Desc: "待查询歌曲数组（id/name/singer/album/duration）"}},
			Example: "curl -X POST " + baseURL + "/api/download/library/lookup -H 'Content-Type: application/json' -d '{\"songs\":[{\"id\":\"1\",\"name\":\"晴天\",\"singer\":\"周杰伦\"}]}'",
			Notes:   "只读查询，回答「盘上有没有」：命中时返回 hit（path/score/tier/duration/upgradable），未命中 hit=null；与 /api/download/check 的 exists（要不要下载）区分。",
		},
		{
			Method: http.MethodGet, Path: "/api/download/queue", Summary: "读取下载队列（持久化在 NAS 上）", Category: catDownload,
			Example: "curl " + baseURL + "/api/download/queue",
		},
		{
			Method: http.MethodPut, Path: "/api/download/queue", Summary: "整体替换下载队列", Category: catDownload,
			Params:  []Param{{Name: "tasks", In: "body", Required: true, Desc: "完整队列数组（整体替换，不是追加）"}},
			Example: "curl -X PUT " + baseURL + "/api/download/queue -H 'Content-Type: application/json' -d '{\"tasks\":[]}'",
		},
		{
			Method: http.MethodPost, Path: "/api/download/backend/submit", Summary: "提交下载任务到后端队列（关网页也照下）", Category: catDownload,
			Params: []Param{
				{Name: "items", In: "body", Required: true, Desc: "任务数组：client_id/name/singer/album/duration/cover/platform/platform_id/quality"},
				{Name: "force", In: "body", Desc: "true=已结束的同 client_id 任务原地重排（重新下载）"},
				{Name: "migrate", In: "body", Desc: "true=旧本地队列一次性迁移：保留 items[].status/error/path/actual_quality/size/added_at，success 只作历史记录、绝不重下"},
			},
			Example: "curl -X POST " + baseURL + "/api/download/backend/submit -H 'Content-Type: application/json' -d '{\"items\":[{\"client_id\":\"t1\",\"name\":\"夜曲\",\"singer\":\"周杰伦\",\"platform\":\"wy\",\"platform_id\":\"186016\",\"quality\":\"highest\"}]}'",
			Notes:   "client_id 幂等：同 id 已在队列里就回原任务确认（existing=true），不重复下载；缺歌名 → skipped(invalid)；没有任何可用音源渠道 → skipped(no_channel)；整批逐条处理。",
		},
		{
			Method: http.MethodGet, Path: "/api/download/backend/queue", Summary: "读取后端下载队列", Category: catDownload,
			Example: "curl " + baseURL + "/api/download/backend/queue",
			Notes:   "状态枚举：pending / downloading / paused / success / failed / stopped；返回 stats 与整队暂停位 paused；最新加入的在前。pending 带 queue_pos（1 = 下一条被领走的），downloading 带 progress（百分比 / 速度 / 剩余秒 / 当前源）。",
		},
		{
			Method: http.MethodPost, Path: "/api/download/backend/actions", Summary: "控制后端下载队列（暂停/继续/停止/重试/删除）", Category: catDownload,
			Params: []Param{
				{Name: "action", In: "body", Required: true, Desc: "pause / resume / stop / cancel / retry / retry_failed / remove / clear_done / clear_all"},
				{Name: "ids", In: "body", Desc: "任务 id 数组；pause/resume 不带 ids 时为整队暂停/继续"},
			},
			Example: "curl -X POST " + baseURL + "/api/download/backend/actions -H 'Content-Type: application/json' -d '{\"action\":\"stop\",\"ids\":[\"bd-1\"]}'",
			Notes:   "stop 会取消在途取音（半文件保留为可续传的 .part，绝不标 success）；remove 对 downloading 无效（先 stop）；clear_all 只清 success/failed/stopped。",
		},
		{
			Method: http.MethodGet, Path: "/api/download/backend/status", Summary: "后端下载能力探测（可用渠道 / 是否已接管订阅）", Category: catDownload,
			Example: "curl " + baseURL + "/api/download/backend/status",
			Notes:   "ready=false 时 reason 说明原因；channels 列出 native/dl/lx 可用状态；subscriptions.managed=true 表示订阅已交给后端队列。sources 是各音源成绩与冷却（cooling / remain_ms），active_source 是正在用于下载的源，cooldown 是当前冷却设置。",
		},
		{
			Method: http.MethodGet, Path: "/api/download/config", Summary: "读取下载目录配置", Category: catDownload,
			Example: "curl " + baseURL + "/api/download/config",
		},
		{
			Method: http.MethodPost, Path: "/api/download/config", Summary: "设置下载保存目录与缓存目录", Category: catDownload,
			Params: []Param{
				{Name: "download_dir", In: "body", Desc: "绝对路径，如 /vol1/Music（与 cache_dir 至少给一个）"},
				{Name: "cache_dir", In: "body", Desc: "缓存/暂存目录，绝对路径；传空串 = 回到默认位置。与 download_dir 不得相同、不得互为父子"},
			},
			Example: "curl -X POST " + baseURL + "/api/download/config -H 'Content-Type: application/json' -d '{\"download_dir\":\"/vol1/Music\",\"cache_dir\":\"/vol2/qulv-cache\"}'",
			Notes:   "缓存目录与下载目录**不得相同、也不得互为父子**（清理缓存会把成品一起删掉）——校验不通过返回 400 与中文原因。",
		},

		// ── 本地曲库 ──
		{
			Method: http.MethodGet, Path: "/api/nas/folders", Summary: "列出可用的曲库根目录", Category: catNAS,
			Example: "curl " + baseURL + "/api/nas/folders",
		},
		{
			Method: http.MethodGet, Path: "/api/nas/browse", Summary: "浏览目录（含音频数量统计）", Category: catNAS,
			Params: []Param{
				{Name: "path", In: "query", Desc: "目录绝对路径"},
				{Name: "files", In: "query", Desc: "传 1 时额外返回普通文件列表（默认不返回，避免放大 JSON）"},
				{Name: "ext", In: "query", Desc: "配合 files=1 过滤扩展名，逗号分隔，如 js,mjs"},
				{Name: "hidden", In: "query", Desc: "传 1 时连 `.`/`$`/`@` 开头的隐藏目录一起列出来（默认藏着，如 .dev、@eaDir）"},
			},
			Example: "curl '" + baseURL + "/api/nas/browse?path=/vol1/Music&files=1&ext=js'",
			Notes: "仅允许访问配置的曲库根目录，越权路径会被拒绝。" +
				"响应里的 `hidden_count` / `hidden_dirs` 是「被折叠掉的隐藏子目录」的数量与前几个名字 —— " +
				"默认不给 hidden=1 时，调用方可以据此提示用户「还有 N 个隐藏目录」，而不是让 `.dev/music` 这种路径凭空消失。",
		},
		{
			Method: http.MethodGet, Path: "/api/nas/read", Summary: "读取文本文件（从 NAS 选音源脚本用）", Category: catNAS,
			Params:  []Param{{Name: "path", In: "query", Required: true, Desc: "文件绝对路径"}},
			Example: "curl '" + baseURL + "/api/nas/read?path=/vol1/scripts/source.js'",
			Notes: "三道约束：路径必须过 ResolveSafePath、扩展名白名单（.js/.mjs/.cjs/.json/.txt）、体积上限 2MB；" +
				"非 UTF-8 内容也会被拒。**这不是通用文件读取接口**，别拿它读配置或密钥。",
		},
		{
			Method: http.MethodGet, Path: "/api/nas/songs", Summary: "扫描并列出目录下的歌曲", Category: catNAS,
			Params: []Param{
				{Name: "dir", In: "query", Desc: "目录绝对路径"},
				{Name: "refresh", In: "query", Desc: "传 1 强制重新扫描"},
			},
			Example: "curl '" + baseURL + "/api/nas/songs?dir=/vol1/Music'",
			Notes:   "与 /api/library/index 同一套枚举规则（排除 @eaDir 等目录、深度上限 12 层、软链接环剪枝）。单次最多 1000 首；被截断或目录读不全都如实返回 truncated/warnings，命中缓存也照样带着。",
		},
		{
			Method: http.MethodGet, Path: "/api/nas/health/scan", Summary: "体检曲库目录里的非法文件名（修「文件夹未知错误」）", Category: catNAS,
			Params:  []Param{{Name: "dir", In: "query", Desc: "目录绝对路径；留空用第一个允许根目录"}},
			Example: "curl '" + baseURL + "/api/nas/health/scan?dir=/vol1/Music'",
			Notes:   "只读，不改动任何文件。查 GBK 脏字节／控制字符／Windows 保留名／超长名（这些会让 fnOS 文件管理与官方音乐 App 整层目录报错），顺带数 0 字节音频与 .part 残留。上限 20 万条目 / 500 条问题。",
		},
		{
			Method: http.MethodPost, Path: "/api/nas/health/fix", Summary: "修复非法文件名（按 scan 返回的 id）", Category: catNAS,
			Params:  []Param{{Name: "body", In: "body", Desc: "{\"dir\":\"/vol1/Music\",\"ids\":[\"...\"],\"dry_run\":false}；ids 取 /health/scan 每条 issue 的 id"}},
			Example: "curl -X POST '" + baseURL + "/api/nas/health/fix' -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\",\"ids\":[\"L3ZvbDEvTXVzaWMv...\"]}'",
			Notes:   "只收 id 不收路径（非法 UTF-8 的名字过不了 JSON 往返；id 是路径字节的 base64url，服务端在最近 8 次扫描缓存里回查，重启后返回 409 要你重扫）。rename 冲突时加序号、绝不覆盖；dry_run=true 只回报 would_fix 且不改文件。",
		},
		{
			Method: http.MethodPost, Path: "/api/nas/delete", Summary: "删除曲库里的文件（默认挪进回收站，可恢复）", Category: catNAS,
			Params: []Param{
				{Name: "paths", In: "body", Desc: "文件绝对路径数组（最多 200 个）"},
				{Name: "mode", In: "body", Desc: "trash（默认，挪进曲库根目录的 .tidy_trash）/ delete（真删）"},
				{Name: "dry_run", In: "body", Desc: "传 true 只回报将删哪些，不改文件"},
			},
			Example: "curl -X POST '" + baseURL + "/api/nas/delete' -H 'Content-Type: application/json' -d '{\"paths\":[\"/vol1/Music/a.flac\"]}'",
			Notes: "**默认是回收站，不是真删** —— 误触代价是用户的歌没了，所以危险动作不能做默认值。\n\n" +
				"两种模式都会先把原文件整份备份到 `<dataDir>/ai_backup/<时间戳>/`，删错了可以在「补全整理 → 数据快照」里恢复。" +
				"路径必须过 ResolveSafePath（越权整批拒绝，不做一半）；删完会顺带从曲库索引里摘掉并通知飞牛重扫。",
		},
		{
			Method: http.MethodGet, Path: "/api/nas/stream", Summary: "流式播放本地音频（支持 Range 拖动）", Category: catNAS,
			Params:  []Param{{Name: "path", In: "query", Required: true, Desc: "音频文件绝对路径"}},
			Example: "curl -I '" + baseURL + "/api/nas/stream?path=/vol1/Music/a.flac'",
			Notes:   "可直接作为 <audio src> 使用。",
		},
		{
			Method: http.MethodGet, Path: "/api/nas/cover", Summary: "提取音频内嵌封面或同目录封面图", Category: catNAS,
			Params:  []Param{{Name: "path", In: "query", Required: true, Desc: "音频文件路径"}},
			Example: "curl -o cover.jpg '" + baseURL + "/api/nas/cover?path=/vol1/Music/a.flac'",
		},
		{
			Method: http.MethodGet, Path: "/api/nas/lyric", Summary: "读取本地歌词（外挂 .lrc 或内嵌标签）", Category: catNAS,
			Params:  []Param{{Name: "path", In: "query", Required: true, Desc: "音频文件路径"}},
			Example: "curl '" + baseURL + "/api/nas/lyric?path=/vol1/Music/a.flac'",
		},
		{
			Method: http.MethodGet, Path: "/api/nas/tags", Summary: "读取音频标签（标题/歌手/专辑/风格/年份/曲序/光盘 + 有无歌词封面）", Category: catNAS,
			Params:  []Param{{Name: "path", In: "query", Required: true, Desc: "MP3 / FLAC 文件路径"}},
			Example: "curl '" + baseURL + "/api/nas/tags?path=/vol1/Music/a.flac'",
			Notes: "回 `title/artist/album/genre/year/track/disc/has_lyric/has_cover/lyric_length/format`；" +
				"没写的数字字段回 0、文本字段回空串。想知道「刚才那次写入到底成没成」，读这里而不是信提交参数。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/lyric/gaps", Summary: "列出缺歌词的文件（分页）", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "body", Desc: "曲库目录（必须在允许根目录内）；省略时用配置里生效的曲库目录"},
				{Name: "offset/limit", In: "body", Desc: "分页，limit 缺省 200、上限 1000"},
			},
			Example: "curl -X POST " + baseURL + "/api/library/lyric/gaps -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\",\"limit\":200}'",
			Notes:   "判据与曲库管家的「缺歌词」完全一致（内嵌 + 同名外挂 .lrc 都算有词）。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/lyric/fetch", Summary: "给一批文件找歌词（只预览，不写盘）", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "body", Desc: "曲库目录（用于范围校验）"},
				{Name: "paths", In: "body", Required: true, Desc: "文件绝对路径数组"},
			},
			Example: "curl -X POST " + baseURL + "/api/library/lyric/fetch -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\",\"paths\":[\"/vol1/Music/a.flac\"]}'",
			Notes:   "并发 4、整批墙钟预算 45s；超时报 timed_out，找不到报 not_found（网络尽力而为）。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/lyric/write", Summary: "给一批文件找歌词并写入（内嵌 + .lrc）", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "body", Desc: "曲库目录（用于范围校验）"},
				{Name: "paths", In: "body", Required: true, Desc: "文件绝对路径数组，一次最多 200"},
				{Name: "embed", In: "body", Desc: "是否内嵌进音频标签，缺省 true；外挂 .lrc 总是写"},
			},
			Example: "curl -X POST " + baseURL + "/api/library/lyric/write -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\",\"paths\":[\"/vol1/Music/a.flac\"]}'",
			Notes:   "已有歌词的文件不会被覆盖。",
		},
		{
			Method: http.MethodPost, Path: "/api/nas/tags", Summary: "写入标签：内嵌歌词 / 封面 / 标题歌手专辑风格", Category: catNAS,
			Params: []Param{
				{Name: "path", In: "body", Required: true, Desc: "MP3 / FLAC 文件路径"},
				{Name: "lyric", In: "body", Desc: "LRC 歌词文本"},
				{Name: "fetch", In: "body", Desc: "为 true 且未提供 lyric 时联网抓取"},
				{Name: "title/artist/album", In: "body", Desc: "元数据"},
				{Name: "genre", In: "body", Desc: "风格（飞牛「风格」页读的就是这个内嵌字段）"},
				{Name: "cover", In: "body", Desc: "封面图片 URL"},
				{Name: "write_lrc", In: "body", Desc: "同时写出同名 .lrc"},
			},
			Example: "curl -X POST " + baseURL + "/api/nas/tags -H 'Content-Type: application/json' -d '{\"path\":\"/vol1/Music/a.flac\",\"fetch\":true,\"write_lrc\":true}'",
			Notes: "只支持 MP3 / FLAC，原子替换，失败不损坏原文件。⚠️ **合并语义**：没传的字段保留文件原值 —— " +
				"只传 `path + cover` 换封面不会抹掉标题/歌手/歌词。封面失败看返回里的 `cover_error`。",
		},

		// ── AI 解析桥 ──
		{
			Method: http.MethodPost, Path: "/api/bridge/resolve", Summary: "提交歌曲直链解析任务（由网页端音源脚本完成）", Category: catBridge,
			Params: []Param{
				{Name: "platform", In: "body", Required: true, Desc: "平台 wy/tx/kg/kw"},
				{Name: "songmid", In: "body", Desc: "平台歌曲 ID（与 id/hash 至少一个）"},
				{Name: "name", In: "body", Desc: "歌名"},
				{Name: "singer", In: "body", Desc: "歌手"},
				{Name: "quality", In: "body", Desc: "highest / flac / 320k / 128k"},
				{Name: "download", In: "body", Desc: "true 表示网页端解析后顺带加入下载队列"},
			},
			Example:  "curl -X POST " + baseURL + "/api/bridge/resolve -H 'Content-Type: application/json' -d '{\"platform\":\"wy\",\"songmid\":\"186016\",\"name\":\"夜曲\",\"singer\":\"周杰伦\",\"quality\":\"highest\",\"download\":true}'",
			Notes:    "返回 job_id。解析依赖曲率 页面保持打开（音源脚本只能在浏览器执行），建议轮询 /api/bridge/jobs/{job_id}。",
			Requires: "browser",
		},
		{
			Method: http.MethodGet, Path: "/api/bridge/jobs/{job_id}", Summary: "查询解析任务结果", Category: catBridge,
			Params:   []Param{{Name: "job_id", In: "path", Required: true, Desc: "任务 ID"}},
			Example:  "curl " + baseURL + "/api/bridge/jobs/job_abc123",
			Notes:    "status: pending/claimed/done/failed/expired。done 时 data.url 为音频直链。",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/bridge/pending", Summary: "【网页端内部使用】列出待处理解析任务", Category: catBridge,
			Example:  "curl " + baseURL + "/api/bridge/pending",
			Requires: "browser",
		},
		{
			Method: http.MethodGet, Path: "/api/bridge/stats", Summary: "解析桥队列概况", Category: catBridge,
			Example: "curl " + baseURL + "/api/bridge/stats",
		},

		// ── 歌单监控 ──
		{
			Method: http.MethodGet, Path: "/api/monitors", Summary: "列出全部监控与运行状态", Category: catMonitor,
			Example: "curl " + baseURL + "/api/monitors",
			Notes:   "返回 monitors（配置）、running（正在跑的 ID）、stats（曲目状态统计）。",
		},
		{
			Method: http.MethodPost, Path: "/api/monitors", Summary: "新建监控（榜单/歌单/收藏夹）", Category: catMonitor,
			Params: []Param{
				{Name: "name", In: "body", Required: true, Desc: "监控名称"},
				{Name: "kind", In: "body", Required: true, Desc: "chart / playlist / favorites"},
				{Name: "target", In: "body", Desc: "目标：{charts:[], playlists:[], playlist_ids:[]}"},
				{Name: "quality", In: "body", Desc: "standard / high / lossless / hires，默认 lossless"},
				{Name: "fallback", In: "body", Desc: "best_effort（默认）/ skip"},
				{Name: "auto_download", In: "body", Desc: "是否自动下载，默认 true"},
				{Name: "interval_minutes", In: "body", Desc: "检查间隔（分钟），默认 360"},
				{Name: "max_downloads", In: "body", Desc: "单轮下载上限，默认 30"},
				{Name: "include_kw", In: "body", Desc: "必含关键词（逗号/空格分隔）"},
				{Name: "exclude_kw", In: "body", Desc: "排除关键词"},
			},
			Example: "curl -X POST " + baseURL + "/api/monitors -H 'Content-Type: application/json' -d '{\"name\":\"每周新歌\",\"kind\":\"playlist\",\"target\":{\"playlists\":[{\"link\":\"https://music.163.com/playlist?id=123\"}]},\"quality\":\"lossless\"}'",
			Notes:   "首次执行会先建立基线（只登记曲目、不批量下载），第二轮才开始下载新增曲目。",
		},
		{
			Method: http.MethodGet, Path: "/api/monitors/{id}", Summary: "监控详情（含最近运行历史与统计）", Category: catMonitor,
			Params:  []Param{{Name: "id", In: "path", Required: true, Desc: "监控 ID"}},
			Example: "curl " + baseURL + "/api/monitors/mon_123",
		},
		{
			Method: http.MethodPatch, Path: "/api/monitors/{id}", Summary: "更新监控配置", Category: catMonitor,
			Params:  []Param{{Name: "id", In: "path", Required: true, Desc: "监控 ID"}},
			Example: "curl -X PATCH " + baseURL + "/api/monitors/mon_123 -H 'Content-Type: application/json' -d '{\"enabled\":false}'",
		},
		{
			Method: http.MethodDelete, Path: "/api/monitors/{id}", Summary: "删除监控（级联删除曲目记录）", Category: catMonitor,
			Params:  []Param{{Name: "id", In: "path", Required: true, Desc: "监控 ID"}},
			Example: "curl -X DELETE " + baseURL + "/api/monitors/mon_123",
		},
		{
			Method: http.MethodPost, Path: "/api/monitors/{id}/discover", Summary: "提交抓取到的曲目列表（由网页端或 AI 提供）", Category: catMonitor,
			Params: []Param{
				{Name: "id", In: "path", Required: true, Desc: "监控 ID"},
				{Name: "songs", In: "body", Required: true, Desc: "曲目数组，每项含 source/id/name/artist/album/duration/cover/url"},
			},
			Example:  "curl -X POST " + baseURL + "/api/monitors/mon_123/discover -H 'Content-Type: application/json' -d '{\"songs\":[{\"source\":\"wy\",\"id\":\"186016\",\"name\":\"夜曲\",\"artist\":\"周杰伦\",\"duration\":227,\"url\":\"https://.../a.flac\"}]}'",
			Notes:    "歌单/收藏类无需上报：后端会用已登录账号自抓（v2.1.10 起）。上报仅用于榜单类或酷狗/酷我等只有浏览器能抓的来源，或想直接带 url 让后端下载时。",
			Requires: "browser",
		},
		{
			Method: http.MethodPost, Path: "/api/monitors/{id}/run", Summary: "手动执行一轮监控", Category: catMonitor,
			Params:  []Param{{Name: "id", In: "path", Required: true, Desc: "监控 ID"}},
			Example: "curl -X POST " + baseURL + "/api/monitors/mon_123/run",
			Notes:   "异步执行，立即返回；用 GET /api/monitor/runs 查看结果。",
		},
		{
			Method: http.MethodPost, Path: "/api/monitors/{id}/stop", Summary: "停止当前监控轮次（不关闭订阅）", Category: catMonitor,
			Params:  []Param{{Name: "id", In: "path", Required: true, Desc: "监控 ID"}},
			Example: "curl -X POST " + baseURL + "/api/monitors/mon_123/stop",
			Notes:   "只阻止尚未处理的曲目；已经提交给下载队列的任务可能仍会完成。订阅 Enabled 状态不变。",
		},
		{
			Method: http.MethodPost, Path: "/api/monitor/preview", Summary: "干跑：只做发现与过滤，不下载不写库", Category: catMonitor,
			Params: []Param{
				{Name: "monitor_id", In: "body", Desc: "已有监控 ID（二选一）"},
				{Name: "monitor", In: "body", Desc: "草稿配置（二选一），可先验证规则再创建"},
			},
			Example: "curl -X POST " + baseURL + "/api/monitor/preview -H 'Content-Type: application/json' -d '{\"monitor_id\":\"mon_123\"}'",
			Notes:   "返回通过过滤的曲目与被剔除的曲目及原因，是验证过滤规则最有效的工具。",
		},
		{
			Method: http.MethodGet, Path: "/api/monitor/tracks", Summary: "查询曲目记录", Category: catMonitor,
			Params: []Param{
				{Name: "monitor_id", In: "query", Desc: "按监控过滤"},
				{Name: "status", In: "query", Desc: "pending / downloaded / skipped / failed / missing"},
				{Name: "limit", In: "query", Desc: "默认 100，上限 500"},
				{Name: "offset", In: "query", Desc: "分页偏移"},
			},
			Example: "curl '" + baseURL + "/api/monitor/tracks?status=failed&limit=50'",
		},
		{
			Method: http.MethodPost, Path: "/api/monitor/tracks/mark", Summary: "回写曲目状态（网页端补下载完成后标记已下载）", Category: catMonitor,
			Params: []Param{
				{Name: "monitor_id", In: "body", Required: true, Desc: "监控 ID"},
				{Name: "status", In: "body", Desc: "downloaded（默认）/ pending / failed"},
				{Name: "items", In: "body", Required: true, Desc: "数组，每项 {source, song_id, file_path?}"},
			},
			Example: "curl -X POST " + baseURL + "/api/monitor/tracks/mark -H 'Content-Type: application/json' -d '{\"monitor_id\":\"mon_123\",\"items\":[{\"source\":\"wy\",\"song_id\":\"186016\"}]}'",
			Notes:   "后端自抓的曲目没有音源直链，只能登记为 pending；网页端「补下载」成功后调本接口回写，避免下一轮重复登记。",
		},
		{
			Method: http.MethodGet, Path: "/api/monitor/runs", Summary: "查询运行历史与日志", Category: catMonitor,
			Params: []Param{
				{Name: "monitor_id", In: "query", Desc: "按监控过滤"},
				{Name: "limit", In: "query", Desc: "默认 30，上限 200"},
			},
			Example: "curl '" + baseURL + "/api/monitor/runs?limit=10'",
		},
		{
			Method: http.MethodGet, Path: "/api/monitor/due", Summary: "查看当前到点的监控", Category: catMonitor,
			Example: "curl " + baseURL + "/api/monitor/due",
		},

		// ── 整理与去重 ──
		{
			Method: http.MethodPost, Path: "/api/tidy", Summary: "批量整理：补歌词 / 封面 / 元数据", Category: catTidy,
			Params: []Param{
				{Name: "items", In: "body", Desc: "数组，每项 {path,title,artist,album,lyric,cover_url}"},
				{Name: "paths", In: "body", Desc: "简化用法：只给路径数组"},
				{Name: "options", In: "body", Desc: "{embed_lyric,write_lrc,embed_cover,overwrite_lyric,overwrite_cover,write_metadata}"},
			},
			Example: "curl -X POST " + baseURL + "/api/tidy -H 'Content-Type: application/json' -d '{\"items\":[{\"path\":\"/vol1/Music/a.flac\",\"title\":\"夜曲\",\"artist\":\"周杰伦\",\"lyric\":\"[00:01.00]歌词\"}]}'",
			Notes: "仅支持 MP3 / FLAC；写入采用原子替换，失败不会损坏原文件；默认不覆盖已有歌词封面。\n\n" +
				"⚠️ 这是**被动**接口：歌词与封面要由调用方自己提供。网页端用户请用 " +
				"`POST /api/library/complete`（会自动去平台搜索并取回歌词/封面）。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/complete", Summary: "按字段补全曲库（歌词/封面/风格/年份/曲序/光盘，异步任务）", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "body", Required: true, Desc: "曲库目录"},
				{Name: "limit", In: "body", Desc: "本次最多处理几首，默认 30，上限 200"},
				{Name: "fields", In: "body", Desc: "要补哪些字段：lyric / cover / genre / year / track / disc，或 all；**不传则只补 lyric+cover**（老口径）"},
				{Name: "only", In: "body", Desc: "老参数：lyric / cover。仅当 fields 缺失时生效"},
				{Name: "platforms", In: "body", Desc: "搜索平台顺序，默认 [wy,tx,kg,wu]"},
				{Name: "overwrite", In: "body", Desc: "已有歌词/封面是否覆盖，默认 false"},
				{Name: "use_ai_genre", In: "body", Desc: "风格拿不到时是否允许 AI 推断（默认不允许，AI 只兜底）"},
				{Name: "dry_run", In: "body", Desc: "**只出预览、不写文件**，返回 plan_id 与逐条对照"},
				{Name: "plan_id", In: "body", Desc: "执行某份已确认的计划（由 dry_run 返回）"},
			},
			Example: "curl -X POST " + baseURL + "/api/library/complete -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\",\"limit\":30,\"fields\":[\"year\",\"track\",\"genre\"]}'",
			Notes: "**/api/tidy 的主动版**：自己挑出缺字段的曲目、去平台搜索、把结果写进文件。" +
				"值只来自**匹配上的那条命中**，匹配不上就跳过；未勾选的字段不改写。\n\n" +
				"推荐先 `dry_run` 拿 `plan_id` 再执行；写前自动备份，可 undo；" +
				"跑太久可 `POST /api/library/complete/cancel` 叫停；写不了标签的格式在 `unsupported` 里单列。",
		},
		{
			Method: http.MethodGet, Path: "/api/library/complete", Summary: "读补全任务的进度与结果", Category: catTidy,
			Example: "curl '" + baseURL + "/api/library/complete'",
			Notes: "返回**最近一次**补全任务：`running` / `done` / `total` / `current` 与完成后的 " +
				"`summary`（匹配数、补上的字段数、逐条结果）。\n\n" +
				"`cancelled:true` = 这次被 `/api/library/complete/cancel` 停了；" +
				"`summary.cancelled` 是**没处理的曲目数**（不是失败）。只保留最近一次。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/complete/cancel", Summary: "停止正在跑的补全任务（不再派发新曲目）", Category: catTidy,
			Example: "curl -X POST " + baseURL + "/api/library/complete/cancel",
			Notes: "补全一批最多 200 首、每首都要打外网并改写文件，跑起来是分钟级；这个接口是唯一的叫停方式。\n\n" +
				"停止 = **不再开始新的曲目**：已写入的保留（可用 `/api/library/complete/undo` 回退），" +
				"正在写的那一首会写完（半途中断会留下半个标签块）。\n" +
				"没在跑时如实返回「没有正在跑的补全任务」，不假装成功。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/complete/preview/stream", Summary: "流式预览补全计划（NDJSON 逐条下发）", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "body", Required: true, Desc: "曲库目录"},
				{Name: "limit", In: "body", Desc: "本次最多预览几首，默认 30，上限 200"},
				{Name: "fields", In: "body", Desc: "要补哪些字段：lyric / cover / genre / year / track / disc，或 all"},
				{Name: "platforms", In: "body", Desc: "搜索平台顺序，默认 [wy,tx,kg,wu]"},
				{Name: "overwrite", In: "body", Desc: "已有歌词/封面是否视为要覆盖"},
				{Name: "use_ai_genre", In: "body", Desc: "风格拿不到时是否允许 AI 推断"},
			},
			Example: "curl -N -X POST " + baseURL + "/api/library/complete/preview/stream -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\",\"limit\":30,\"fields\":[\"year\"]}'",
			Notes: "与 `dry_run` 同一套匹配逻辑，结果按行推：`start` / `item`（每首一条，边跑边出）/ " +
				"`progress` / `done`（带 `plan_id`）/ `cancelled` / `error`。停止 = 断开连接，此时**没有** `plan_id`。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/complete/undo", Summary: "撤销最近一次补全（把改过的文件还原）", Category: catTidy,
			Example: "curl -X POST " + baseURL + "/api/library/complete/undo",
			Notes: "把上一次补全改过的文件还原成补全前的样子（改写前都在 `<dataDir>/ai_backup/<时间戳>/` 留了备份）。\n\n" +
				"**只做一次、只还原最近一次**：还原成功就删掉备份目录，没有「重做」；有文件失败则备份保留、可重试。" +
				"只会删**本次新建**的 `.lrc` / `.jpg`，用户本来就有的同名文件不碰。" +
				"还原后曲库索引会按实际文件重判，不需要你再扫一遍。",
		},
		{
			Method: http.MethodDelete, Path: "/api/library/complete/undo", Summary: "丢弃补全备份（不还原，只释放空间）", Category: catTidy,
			Example: "curl -X DELETE " + baseURL + "/api/library/complete/undo",
			Notes:   "确认不需要还原了，只删备份目录释放磁盘。**不会改任何音频文件。**",
		},
		{
			Method: http.MethodGet, Path: "/api/library/complete/records", Summary: "补全记录：每次都补了什么，逐首前后对照", Category: catTidy,
			Params: []Param{
				{Name: "id", In: "query", Desc: "记录 id（备份目录名，如 20261024-153012）；带上就返回这次的逐条明细"},
			},
			Example: "curl '" + baseURL + "/api/library/complete/records'",
			Notes: "不带 id 返回 `records` 数组（每次补全一条：id / 时间 / 首数 / 占用空间，最新在前）；" +
				"带 id 返回 `entries` 明细，每条含 `path` / `title` / `artist` / `fields`（写了哪些字段）与备份体积。\n\n" +
				"记录就是补全时的整文件备份清单，所以「记录还在」= 「还能撤回」。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/complete/records", Summary: "撤回勾选的补全条目，或修正其中某条的标题/歌手", Category: catTidy,
			Params: []Param{
				{Name: "id", In: "body", Required: true, Desc: "记录 id"},
				{Name: "items", In: "body", Required: true, Desc: "要处理的文件绝对路径数组（必须是这条记录里的）"},
				{Name: "op", In: "body", Desc: "restore（默认，撤回）/ edit（改写标题歌手）"},
				{Name: "title/artist", In: "body", Desc: "op=edit 时的新值；留空表示该字段不改"},
			},
			Example: "curl -X POST '" + baseURL + "/api/library/complete/records' -H 'Content-Type: application/json' -d '{\"id\":\"20261024-153012\",\"items\":[\"/vol1/Music/a.flac\"],\"op\":\"restore\"}'",
			Notes: "比 `/api/library/complete/undo` 更细：那个是整批还原，这个是**只动勾选的几首**。" +
				"撤回成功的条目会从记录里移除，剩下的还能再撤。\n\n" +
				"`op=edit` 只改标题/歌手这类文本标签（歌词和封面是整块二进制，要改就重新补一次）；" +
				"改写成功会顺带刷新曲库索引并通知飞牛重扫。",
		},
		{
			Method: http.MethodGet, Path: "/api/library/title-fix/scan", Summary: "扫出歌名可疑的曲目（没有歌名 / 歌名就是文件名）", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "query", Desc: "目录绝对路径；留空扫全库"}},
			Example: "curl '" + baseURL + "/api/library/title-fix/scan?dir=/vol1/Music'",
			Notes: "只读曲库索引（不开文件，秒回），上限 200 条。判据是「空标题 / 占位词 / 标题等于文件名 / " +
				"混着文件名符号 / 异常长 / 只是曲序号」。返回值里的 `ai_ready` 说明 AI 是否配好了 —— " +
				"没配也能扫，只是修不了。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/title-fix/fix", Summary: "交给 AI 修正歌名并写回标签", Category: catTidy,
			Params: []Param{
				{Name: "paths", In: "body", Desc: "要修的文件绝对路径数组（最多 50 个）"},
				{Name: "dry_run", In: "body", Desc: "传 true 只给建议、不写文件"},
			},
			Example: "curl -X POST '" + baseURL + "/api/library/title-fix/fix' -H 'Content-Type: application/json' -d '{\"paths\":[\"/vol1/Music/01 - 未知.flac\"]}'",
			Notes: "AI 只在「文件名 + 现有标签」之间给结论，**新歌名必须能在文件名里找到**（忽略空格标点），" +
				"否则退回规则层结果或干脆不改 —— 宁可漏修，也不把模型编的名字写进文件。\n\n" +
				"写回前整文件备份，改完在「数据快照」里可以单条撤回。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/title-fix/audit", Summary: "手动歌名体检：随机抽 N 首让 AI 判断能否修", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "body", Desc: "目录绝对路径；留空抽全库"},
				{Name: "count", In: "body", Desc: "抽多少首，默认 10，上限 20"},
			},
			Example: "curl -X POST '" + baseURL + "/api/library/title-fix/audit' -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\",\"count\":10}'",
			Notes: "**只读**：不写标签、不留快照，只回答「AI 在这批样本上靠不靠谱」。" +
				"与 scan 不同，这里抽的是**随机样本**（含歌名正常的曲目）—— 只挑可疑样本会得出「AI 全对」的假象。\n\n" +
				"每首一行：原歌名 / 是否需要修 / 能否修好 / 新歌名 / 结论来源（`ai` 大模型、`rule` 文件名规则、`none` 都没把握）。" +
				"未配置 AI 时直接 400，不会拿规则层冒充 AI。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/title-fix/apply", Summary: "把用户手写的歌名写回标签", Category: catTidy,
			Params: []Param{
				{Name: "items", In: "body", Required: true, Desc: "`[{path,title,artist}]`，最多 50 条"},
			},
			Example: "curl -X POST '" + baseURL + "/api/library/title-fix/apply' -H 'Content-Type: application/json' -d '{\"items\":[{\"path\":\"/vol1/Music/a.flac\",\"title\":\"晴天\"}]}'",
			Notes: "走的是和 AI 修复同一套写回路径：写前整文件备份、写后进补全记录（所以「数据快照」里能撤回）。" +
				"区别是**不做「新歌名必须能在文件名里找到」的校验** —— 手写值是用户说了算；也不需要 AI 可用。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/snapshots", Summary: "定时快照开关（兼容旧路径）", Category: catTidy,
			Params: []Param{
				{Name: "op", In: "body", Required: true, Desc: "固定 schedule"},
				{Name: "enabled", In: "body", Desc: "是否开启定时快照"},
				{Name: "interval_hours", In: "body", Desc: "每隔几小时拍一次"},
				{Name: "keep", In: "body", Desc: "保留最近几份"},
			},
			Example: "curl -X POST " + baseURL + "/api/library/snapshots -H 'Content-Type: application/json' -d '{\"op\":\"schedule\",\"enabled\":true}'",
			Notes: "只为兼容老前端保留：数据快照已改为「曲库元数据快照」，建/恢复/删请走 `/api/library/meta-snapshots`。" +
				"这里只处理 `op=schedule`，其余 op 会明确报错指路。",
		},
		{
			Method: http.MethodGet, Path: "/api/library/meta-snapshots", Summary: "曲库元数据快照：列表 / 看明细", Category: catTidy,
			Params: []Param{
				{Name: "id", In: "query", Desc: "快照 id；带上就返回这份快照的曲目标签与和现在的差异"},
			},
			Example: "curl '" + baseURL + "/api/library/meta-snapshots'",
			Notes: "**存的是歌曲元数据（标签），不是音频文件** —— 快照的目的就是「曲库数据被误操作后能改回来」，" +
				"而误操作改的只有标签。一库几万首也只有几 MB。\n\n" +
				"`kind`：`manual` 手动 / `scheduled` 定时 / `pre-restore` 恢复前自动留的。" +
				"明细里带 `diff`：这份快照与当前曲库标签不一致的曲目（最多 500 条）。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/meta-snapshots", Summary: "建快照 / 恢复标签 / 删除快照", Category: catTidy,
			Params: []Param{
				{Name: "op", In: "body", Required: true, Desc: "create 立即快照；restore 恢复到某份；delete 删除"},
				{Name: "id", In: "body", Desc: "op=restore/delete 的快照 id"},
				{Name: "dir", In: "body", Desc: "op=create 只快照某个目录；留空整库"},
			},
			Example: "curl -X POST " + baseURL + "/api/library/meta-snapshots -H 'Content-Type: application/json' -d '{\"op\":\"create\"}'",
			Notes: "`restore` 只把标签写回文件：可写格式只有 mp3/flac（其余计入 `skipped`）；" +
				"文件大小与快照不一致的曲目会跳过（多半是换过文件）。恢复前自动拍一份 `pre-restore` 快照，恢复本身也能撤回。",
		},
		{
			Method: http.MethodGet, Path: "/api/library/name-rules", Summary: "列出用户自定义的命名解析规则", Category: catTidy,
			Example: "curl '" + baseURL + "/api/library/name-rules'",
			Notes: "命名解析规则用于把「歌手 - 歌名.mp3」这类文件名拆成结构化字段。" +
				"内置启发式只覆盖常见命名，遇到用户特有的命名习惯（`【无损】Jay_Chou_晴天_2003`）" +
				"可以自定义一条正则。\n\n" +
				"**用户规则优先于内置启发式**。返回里带 `allowed_fields`，说明正则可用的命名分组。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/name-rules", Summary: "生成 / 校验 / 保存命名解析规则", Category: catTidy,
			Params: []Param{
				{Name: "sample", In: "body", Desc: "文件名样例"},
				{Name: "desc", In: "body", Desc: "对该命名方式的一句解释（生成模式用）"},
				{Name: "regex", In: "body", Desc: "要保存的正则；给了它就进入校验/保存模式"},
				{Name: "dry_run", In: "body", Desc: "只校验不保存"},
				{Name: "id", In: "body", Desc: "更新已有规则时传"},
				{Name: "disabled", In: "body", Desc: "停用该规则"},
			},
			Example: "curl -X POST " + baseURL + "/api/library/name-rules -H 'Content-Type: application/json' " +
				"-d '{\"sample\":\"【无损】Jay_Chou_晴天_2003.mp3\",\"desc\":\"方括号是音质标记，下划线分隔歌手和歌名\"}'",
			Notes: "**三种用法**，靠 body 里有没有 `regex` 区分：① `{sample, desc}` 让 AI 生成正则，" +
				"**只返回建议不保存**（`valid:false` = 没通过回测）；② `{regex, sample, dry_run:true}` 只回测；" +
				"③ `{regex, sample, ...}` 校验通过才落盘。校验不过会返回中文原因。",
		},
		{
			Method: http.MethodDelete, Path: "/api/library/name-rules", Summary: "删除一条命名解析规则", Category: catTidy,
			Params:  []Param{{Name: "id", In: "query", Required: true, Desc: "规则 ID"}},
			Example: "curl -X DELETE '" + baseURL + "/api/library/name-rules?id=rule_xxx'",
		},
		{
			Method: http.MethodGet, Path: "/api/library/cover-candidates", Summary: "搜封面候选图（手动换封面用）", Category: catTidy,
			Params: []Param{
				{Name: "keyword", In: "query", Desc: "搜索词（优先；不传则用 name + artist 拼）"},
				{Name: "name", In: "query", Desc: "歌曲名（与 artist 二选一组合，keyword 为空时使用）"},
				{Name: "artist", In: "query", Desc: "歌手（带上更准）"},
				{Name: "limit", In: "query", Desc: "最多返回几张，默认 8，上限 20"},
			},
			Example: "curl '" + baseURL + "/api/library/cover-candidates?name=夜曲&artist=周杰伦'",
			Notes: "多平台搜索后按封面地址去重，只返回候选、不下载图片。" +
				"选定后 POST /api/nas/tags 携带 cover（图片地址）即可内嵌；只有 MP3 / FLAC 支持内嵌封面。",
		},
		{
			Method: http.MethodGet, Path: "/api/library/audit", Summary: "曲库体检：统计缺歌词/缺封面的曲目", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "query", Desc: "曲库目录；省略时用配置里生效的曲库目录"},
				{Name: "sample", In: "query", Desc: "缺失样本数量，默认 50"},
			},
			Example: "curl '" + baseURL + "/api/library/audit?dir=/vol1/Music'",
			Notes:   "只读操作；返回 missing_sample 可直接喂给 POST /api/tidy 批量补齐。",
		},
		{
			Method: http.MethodGet, Path: "/api/library/index", Summary: "曲库增量扫描（返回相对上次的增删改）", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "query", Desc: "曲库目录；省略时用配置里生效的曲库目录"}},
			Example: "curl '" + baseURL + "/api/library/index?dir=/vol1/Music'",
			Notes: "大曲库友好：只对比 (size,mtime)，仅新增/变化的文件需要读标签。" +
				"枚举不完整时（权限失败/深度截断/数量上限）会跳过删除判定并告警，避免误清索引。",
		},
		{
			Method: http.MethodGet, Path: "/api/library/index/list", Summary: "查看曲库索引内容", Category: catTidy,
			Params:  []Param{{Name: "limit", In: "query", Desc: "默认 100，上限 2000"}},
			Example: "curl '" + baseURL + "/api/library/index/list?limit=20'",
		},
		{
			Method: http.MethodGet, Path: "/api/library/index/stats", Summary: "曲库管家：读取上次整理快照（持久化索引概况）", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "query", Desc: "曲库目录；省略时用配置里生效的曲库目录"}},
			Example: "curl '" + baseURL + "/api/library/index/stats?dir=/vol1/Music'",
			Notes: "读取持久化的 library_index.json 统计：已索引/已有歌词/缺歌词/缺封面。" +
				"歌词与封面判定与 NAS 扫描同口径（内嵌 + 同名外挂文件，不认目录级封面）。" +
				"未富化过的记录会算入 missing，需先跑一次 /api/library/index 才会落标签数据。",
		},
		{
			Method: http.MethodGet, Path: "/api/library/gaps", Summary: "曲库管家：各字段缺口统计（补全前先看缺什么）", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "query", Desc: "曲库目录；省略时用配置里生效的曲库目录"}},
			Example: "curl '" + baseURL + "/api/library/gaps?dir=/vol1/Music'",
			Notes: "只读索引、不开文件，所以秒回。返回 `{dir,unread,gaps{...},writable_formats}`；gaps 里 `unsupported`/`unsupported_exts` 是**写不了标签的格式**（只有 MP3/FLAC 能写），不算缺口。\n\n" +
				"`unread`=**还没读过标签**的条数，先跑 `GET /api/library/index` 再看这里才准。",
		},
		{
			Method: http.MethodGet, Path: "/api/duplicates", Summary: "查找重复曲目", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "query", Desc: "曲库目录；省略时用配置里生效的曲库目录"},
				{Name: "name", In: "query", Desc: "传 0 关闭「同名同歌手」通道，只查内容完全相同"},
			},
			Example: "curl '" + baseURL + "/api/duplicates?dir=/vol1/Music'",
			Notes: "双通道：content（SHA-1 相同）与 name（同名同歌手但内容不同）。" +
				"保留优先级：无损 > 已整理（有词有封面）> 体积更大。",
		},
		{
			Method: http.MethodPost, Path: "/api/duplicates/resolve", Summary: "执行去重（默认移入回收站）", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "body", Desc: "曲库目录（自动查找重复）"},
				{Name: "groups", In: "body", Desc: "也可直接传入待处理的重复组"},
				{Name: "mode", In: "body", Desc: "trash（默认，可恢复）/ delete"},
				{Name: "dry_run", In: "body", Desc: "true 只估算不执行"},
			},
			Example: "curl -X POST " + baseURL + "/api/duplicates/resolve -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\",\"mode\":\"trash\",\"dry_run\":true}'",
			Notes:   "默认移入 .tidy_trash 而不是直接删除，误判可恢复；同名歌词与封面会一起搬走。",
		},

		{
			Method: http.MethodPost, Path: "/api/library/live/scan", Summary: "扫描有现场版本标记的曲库文件", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "body", Desc: "已授权的曲库目录；省略时使用默认曲库目录"}},
			Example: "curl -X POST " + baseURL + "/api/library/live/scan -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\"}'",
			Notes:   "只读扫描。返回 `{dir,scanned,tracks[],truncated,skipped_unreadable}`。候选接口使用 tracks 中的 path。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/live/candidates", Summary: "查找同曲目、由原唱发行的非现场录音", Category: catTidy,
			Params:  []Param{{Name: "path", In: "body", Required: true, Desc: "扫描返回的现场文件绝对路径"}},
			Example: "curl -X POST " + baseURL + "/api/library/live/candidates -H 'Content-Type: application/json' -d '{\"path\":\"/vol1/Music/Singer - Song (Live).mp3\"}'",
			Notes:   "返回 `{revision,list[],before}`。依据网易云的原唱标注和曲目身份核验；没有可靠候选时 list 为空。revision 有效期 15 分钟。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/live/replace", Summary: "确认以一首核验过的原唱录音替换现场版", Category: catTidy,
			Params: []Param{
				{Name: "path", In: "body", Required: true, Desc: "获取候选时使用的现场文件路径"},
				{Name: "revision", In: "body", Required: true, Desc: "候选接口返回的 revision"},
				{Name: "platform", In: "body", Required: true, Desc: "选中候选的 source"},
				{Name: "platform_id", In: "body", Required: true, Desc: "选中候选的 songmid"},
			},
			Notes: "写操作。原版下载和文件校验完成后才安装；现场原文件保留在同目录下的 .tidy_trash。" +
				"返回 `{ok,path,backup_path,before,after,tier,note}`，目标文件变化或候选过期时需重新查询。",
		},

		// ── 歌曲修复（v2.35.0）──
		{
			Method: http.MethodPost, Path: "/api/library/repair/scan", Summary: "曲库管家：扫出音频不对的文件（格式不符 / 时长过短 / 假无损）", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "body", Desc: "曲库目录；省略时用配置里生效的曲库目录"}},
			Example: "curl -X POST " + baseURL + "/api/library/repair/scan -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\"}'",
			Notes: "**只读文件头**判定（不信扩展名与标签）：`ext_mismatch`=扩展名与真实容器不符，" +
				"`too_short`=时长不足 30 秒，`fake_lossless`=无损容器但等效码率低于 200kbps。" +
				"返回 `{dir,scanned,issues[],elapsed_ms}`。纯本地操作，几百首要几秒。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/repair/replace", Summary: "曲库管家：用搜索到的另一个版本覆盖掉坏文件", Category: catTidy,
			Params: []Param{
				{Name: "path", In: "body", Required: true, Desc: "要覆盖的本地文件绝对路径"},
				{Name: "platform", In: "body", Required: true, Desc: "音源平台短码，如 wy / tx / kg / kw / lx:wy / musicdl 源名"},
				{Name: "platform_id", In: "body", Required: true, Desc: "该平台内的曲目 id（搜索接口返回的 songmid）"},
				{Name: "title", In: "body", Desc: "曲名（省略则取文件名）"},
				{Name: "artist", In: "body", Desc: "歌手"},
				{Name: "album", In: "body", Desc: "专辑"},
				{Name: "duration", In: "body", Desc: "时长（秒），用于校验候选是否对得上"},
				{Name: "quality", In: "body", Desc: "期望档位，如 flac / 320k"},
				{Name: "cover_url", In: "body", Desc: "封面地址（顺手写进标签）"},
			},
			Example: "curl -X POST " + baseURL + "/api/library/repair/replace -H 'Content-Type: application/json' -d '{\"path\":\"/vol1/Music/a.flac\",\"platform\":\"wy\",\"platform_id\":\"186016\",\"title\":\"夜曲\",\"artist\":\"周杰伦\"}'",
			Notes: "**覆盖文件本体**（不另存旧文件），与「替换音质」不同：这里不看档位比较 ——" +
				"坏文件即使同档位也要换。重新落盘后会用 audioprobe 复核新文件，新文件为空或时长异常短则报错并保留旧的。" +
				"返回 `{path,ok,note,before,after,tier}`，before/after 是替换前后的 `{container,duration_sec,size,kbps}`。",
		},

		{
			Method: http.MethodPost, Path: "/api/library/repair/probe", Summary: "曲库管家：批量预检候选能不能取到直链（不下载）", Category: catTidy,
			Params: []Param{
				{Name: "items", In: "body", Required: true, Desc: "候选数组，每项 `{platform, platform_id}`（搜索接口返回的 source / songmid）"},
			},
			Example: "curl -X POST " + baseURL + "/api/library/repair/probe -H 'Content-Type: application/json' -d '{\"items\":[{\"platform\":\"wy\",\"platform_id\":\"186016\"}]}'",
			Notes: "只走解析层，**不下载不写盘**，可对前 40 条并发跑（每条约 5 秒上限）。" +
				"`ok=false` 且 `transient=false` 是稳定判死（无解析器 / 不可播放），`transient=true` 只是这次没拿到。" +
				"解析结果进池的 5 分钟缓存，随后替换不会重复打上游。",
		},
		{
			Method: http.MethodGet, Path: "/api/library/repair/progress", Summary: "曲库管家：各类修复项的完成进度（已修复 / 已评估）", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "query", Desc: "曲库目录；省略时用配置里生效的曲库目录"}},
			Example: "curl '" + baseURL + "/api/library/repair/progress?dir=/vol1/Music'",
			Notes: "返回 `{dir,total,items[{id,label,pending,done,covered,known,at,note}]}`，items 固定三类 meta/audio/quality。" +
				"分母是**已评估**的歌而不是全库：音质扫描一次只探一部分，按全库算会把没查过的歌算成已完成。" +
				"`known=false` = 这一类还没扫过，先跑对应的扫描接口。",
		},

		{
			Method: http.MethodGet, Path: "/api/daily/prebuild", Summary: "每日推荐：读预构建开关与钟点", Category: catCharts,
			Example: "curl '" + baseURL + "/api/daily/prebuild'",
			Notes:   "返回 `{enabled,hour,running}`。`running` 是常驻循环在不在跑（与开关分开：改完钟点要重排）。缺省关。",
		},
		{
			Method: http.MethodPost, Path: "/api/daily/prebuild", Summary: "每日推荐：打开/关闭预构建并改钟点", Category: catCharts,
			Params: []Param{
				{Name: "enabled", In: "body", Desc: "是否开启；省略 = 不改"},
				{Name: "hour", In: "body", Desc: "每天几点算（1–23，本地时区）；省略 = 不改"},
			},
			Example: "curl -X POST " + baseURL + "/api/daily/prebuild -H 'Content-Type: application/json' -d '{\"enabled\":true,\"hour\":5}'",
			Notes:   "保存后立刻重排常驻循环，不用重启。预构建会提前打上游（搜索/解析），所以缺省关，由用户显式打开。",
		},

		{
			Method: http.MethodPost, Path: "/api/organize/audio-audit", Summary: "曲库管家：检查本地音频格式、体积和码率", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "body", Desc: "曲库目录，省略则用配置目录"}},
			Example: "curl -X POST " + baseURL + "/api/organize/audio-audit -H 'Content-Type: application/json' -d '{}'",
			Notes:   "只读曲库索引中的本地文件。异常是筛查提示，不代表听感结论。",
		},
		{
			Method: http.MethodPost, Path: "/api/library/repair/duration", Summary: "曲库管家：读取所选本地音频的时长", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "body", Desc: "曲库目录"}, {Name: "path", In: "body", Required: true, Desc: "音频绝对路径"}},
			Example: "curl -X POST " + baseURL + "/api/library/repair/duration -H 'Content-Type: application/json' -d '{\"path\":\"/vol1/Music/a.flac\"}'",
			Notes:   "只读文件头。缺少时长表示无法测量；MP3 无帧数信息时为估算。",
		},

		{
			Method: http.MethodPost, Path: "/api/library/repair/version-audit", Summary: "曲库管家：比较本地文件时长与同名平台版本", Category: catTidy,
			Params:  []Param{{Name: "dir", In: "body", Desc: "曲库目录"}, {Name: "paths", In: "body", Required: true, Desc: "待核对的本地音频绝对路径，最多 20 条"}},
			Example: "curl -X POST " + baseURL + "/api/library/repair/version-audit -H 'Content-Type: application/json' -d '{\"paths\":[\"/vol1/Music/a.flac\"]}'",
			Notes:   "只按歌名搜索并比较时长；时长差异是提示，不证明版本相同。平台无候选或时长未知时不作结论。",
		},

		// ── 文件夹整理（v2.32.0）──
		{
			Method: http.MethodGet, Path: "/api/organize/presets", Summary: "文件夹整理的内置结构样式与当前模板", Category: catTidy,
			Example: "curl " + baseURL + "/api/organize/presets",
			Notes: "返回内置样式（歌手/专辑/曲目等 5 种）、生效中的模板、模板占位符说明，" +
				"以及上次整理能否撤销。",
		},
		{
			Method: http.MethodPost, Path: "/api/organize/sample", Summary: "按指定样式渲染一条示例路径（只算不动盘）", Category: catTidy,
			Params: []Param{
				{Name: "dir_template", In: "body", Desc: "目录模板；空串=平铺"},
				{Name: "file_template", In: "body", Desc: "文件名模板"},
			},
			Example: "curl -X POST " + baseURL + "/api/organize/sample -H 'Content-Type: application/json' -d '{\"dir_template\":\"{artist}/{album}\",\"file_template\":\"{track:02d} {title}\"}'",
			Notes: "把模板套到一条示例歌曲上，返回 周杰伦/范特西/01 双截棍.flac 这样的成品路径；" +
				"界面改模板时用它即时显示效果，不扫盘也不动文件。",
		},
		{
			Method: http.MethodPost, Path: "/api/organize/template", Summary: "保存文件夹整理的结构样式", Category: catTidy,
			Params: []Param{
				{Name: "dir_template", In: "body", Desc: "目录模板；空串=平铺（**空串是合法值**）"},
				{Name: "file_template", In: "body", Desc: "文件名模板"},
				{Name: "number_unknown", In: "body", Desc: "给没有曲序的歌补序号"},
			},
			Example: "curl -X POST " + baseURL + "/api/organize/template -H 'Content-Type: application/json' -d '{\"dir_template\":\"{artist}/{album}\",\"file_template\":\"{track:02d} {title}\"}'",
			Notes: "存进配置，下次打开还是这套样式。与 POST /api/config 的差别：" +
				"这里空串会照存（平铺样式），那边空串视为没传。",
		},
		{
			Method: http.MethodPost, Path: "/api/organize/plan", Summary: "预演整理方案（只读，不动文件）", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "body", Desc: "整理根目录；省略时用配置里生效的曲库目录"},
				{Name: "dir_template", In: "body", Desc: "目录模板，如 {artist}/{album}；空串=平铺"},
				{Name: "file_template", In: "body", Desc: "文件名模板，如 {track:02d} {title}"},
				{Name: "number_unknown", In: "body", Desc: "给没有曲序的歌按出现顺序补序号"},
				{Name: "max_depth", In: "body", Desc: "扫描深度，默认 12"},
			},
			Example: "curl -X POST " + baseURL + "/api/organize/plan -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\"}'",
			Notes: "只算不搬：返回每首歌的目标路径、冲突（目标已被占用）与跳过原因。" +
				"明细最多回 500 条，统计是全量。",
		},
		{
			Method: http.MethodPost, Path: "/api/organize/apply", Summary: "执行文件夹整理（真实移动文件）", Category: catTidy,
			Params: []Param{
				{Name: "dir", In: "body", Desc: "整理根目录"},
				{Name: "dir_template", In: "body", Desc: "目录模板"},
				{Name: "file_template", In: "body", Desc: "文件名模板"},
				{Name: "number_unknown", In: "body", Desc: "给没有曲序的歌补序号"},
			},
			Example: "curl -X POST " + baseURL + "/api/organize/apply -H 'Content-Type: application/json' -d '{\"dir\":\"/vol1/Music\"}'",
			Notes: "服务器按当前配置重算一遍再搬（不信任客户端传来的旧方案）。" +
				"同名 .jpg/.lrc 跟着一起改名同目录；执行后可撤销，并自动触发曲库重扫。",
		},
		{
			Method: http.MethodPost, Path: "/api/organize/undo", Summary: "撤销最近一次文件夹整理", Category: catTidy,
			Example: "curl -X POST " + baseURL + "/api/organize/undo",
			Notes:   "逆序搬回原位（后搬的先回）。撤销记录用一次即清空，不能反复回放。",
		},
		{
			Method: http.MethodGet, Path: "/api/organize/journal", Summary: "查询可撤销的整理记录", Category: catTidy,
			Example: "curl " + baseURL + "/api/organize/journal",
			Notes:   "available=false 表示没有可撤销的整理；有记录时给出时间、根目录、模板与移动条数。",
		},

		// ── AI 大模型 ──
		{
			Method: http.MethodGet, Path: "/api/ai/config", Summary: "读取 AI 配置（密钥已脱敏）", Category: catAI,
			Example: "curl " + baseURL + "/api/ai/config",
		},
		{
			Method: http.MethodPost, Path: "/api/ai/config", Summary: "配置 AI（OpenAI 兼容接口）", Category: catAI,
			Params: []Param{
				{Name: "enabled", In: "body", Desc: "是否启用"},
				{Name: "base_url", In: "body", Desc: "接口地址，如 https://api.deepseek.com"},
				{Name: "api_key", In: "body", Desc: "密钥；传空或含 **** 表示沿用旧值"},
				{Name: "model", In: "body", Desc: "模型名"},
				{Name: "timeout", In: "body", Desc: "超时秒数，默认 20"},
			},
			Example: "curl -X POST " + baseURL + "/api/ai/config -H 'Content-Type: application/json' -d '{\"enabled\":true,\"base_url\":\"https://api.deepseek.com\",\"api_key\":\"sk-xxx\",\"model\":\"deepseek-chat\"}'",
			Notes:   "兼容 /chat/completions 与 /v1/chat/completions 两种 base 形式；密钥落盘权限为 0600。",
		},
		{
			Method: http.MethodGet, Path: "/api/ai/usage", Summary: "AI 用量统计（按用途分类）", Category: catAI,
			Params:  []Param{{Name: "recent", In: "query", Desc: "最近记录条数，默认 20"}},
			Example: "curl " + baseURL + "/api/ai/usage",
			Notes:   "上游未返回 usage 明细时也会单独计入 missing_usage，避免漏记调用。",
		},
		{
			Method: http.MethodPost, Path: "/api/ai/usage/reset", Summary: "清空 AI 用量统计", Category: catAI,
			Example: "curl -X POST " + baseURL + "/api/ai/usage/reset",
			Notes:   "只清计数，不动模型配置；只认 POST。",
		},
		{
			Method: http.MethodPost, Path: "/api/ai/test", Summary: "AI 连通性测试", Category: catAI,
			Example: "curl -X POST " + baseURL + "/api/ai/test",
		},
		{
			Method: http.MethodPost, Path: "/api/ai/complete", Summary: "AI 生成 / 文件名语义解析", Category: catAI,
			Params: []Param{
				{Name: "kind", In: "body", Desc: "name_parse 走结构化解析；留空为自由生成"},
				{Name: "filename", In: "body", Desc: "kind=name_parse 时必填"},
				{Name: "prompt", In: "body", Desc: "自由生成时的用户要求"},
				{Name: "content", In: "body", Desc: "自由生成时的输入内容"},
			},
			Example: "curl -X POST " + baseURL + "/api/ai/complete -H 'Content-Type: application/json' -d '{\"kind\":\"name_parse\",\"filename\":\"【无损】周杰伦 - 晴天.flac\"}'",
			Notes:   "未配置 AI 时静默降级返回空结果，不会报错影响主流程。",
		},

		// ── AI 助手（2026-10-26 新增）──
		{
			Method: http.MethodPost, Path: "/api/assistant/chat", Summary: "AI 助手对话（SSE 流式，含工具调用与操作确认）", Category: catAI,
			Params: []Param{
				{Name: "session_id", In: "body", Desc: "会话 ID（留空用 default）"},
				{Name: "message", In: "body", Desc: "用户消息"},
			},
			Example: "curl -N -X POST " + baseURL + "/api/assistant/chat -H 'Content-Type: application/json' -d '{\"message\":\"下载周杰伦的晴天\"}'",
			Notes:   "SSE 事件流：meta / role / text / tool / action / error / done。写入类操作需前端调 confirm 接口确认后才真正执行。",
		},
		{
			Method: http.MethodGet, Path: "/api/assistant/capabilities", Summary: "助手能力目录（可调用的 API 清单与暴露策略）", Category: catAI,
			Example: "curl " + baseURL + "/api/assistant/capabilities",
		},
		{
			Method: http.MethodGet, Path: "/api/assistant/settings", Summary: "助手设置（总开关 / 执行模式 / 能力开关）", Category: catAI,
			Example: "curl " + baseURL + "/api/assistant/settings",
		},
		{
			Method: http.MethodPost, Path: "/api/assistant/settings", Summary: "更新助手设置", Category: catAI,
			Params: []Param{
				{Name: "enabled", In: "body", Desc: "助手总开关"},
				{Name: "mode", In: "body", Desc: "read_only / confirm_writes（默认）/ full_auto"},
				{Name: "disabled", In: "body", Desc: "能力名 → 是否关闭"},
			},
			Example: "curl -X POST " + baseURL + "/api/assistant/settings -H 'Content-Type: application/json' -d '{\"mode\":\"confirm_writes\"}'",
		},
		{
			Method: http.MethodPost, Path: "/api/assistant/confirm", Summary: "确认 / 拒绝助手发起的写入操作", Category: catAI,
			Params: []Param{
				{Name: "action_id", In: "body", Desc: "待确认操作 ID（chat 事件流里的 action.data.action_id）"},
				{Name: "approved", In: "body", Desc: "true 执行，false 拒绝"},
			},
			Example: "curl -X POST " + baseURL + "/api/assistant/confirm -H 'Content-Type: application/json' -d '{\"action_id\":\"act_123\",\"approved\":true}'",
		},
		{
			Method: http.MethodGet, Path: "/api/assistant/sessions", Summary: "助手会话列表（新→旧，含标题）", Category: catAI,
			Example: "curl " + baseURL + "/api/assistant/sessions",
		},
		{
			Method: http.MethodGet, Path: "/api/assistant/session", Summary: "读单个会话的完整历史", Category: catAI,
			Params:  []Param{{Name: "id", In: "query", Desc: "会话 ID（sessions 列表里的 id）"}},
			Example: "curl " + baseURL + "/api/assistant/session?id=s20261027-210000-ab12",
			Notes:   "不存在返回 404。会话持久化在数据目录 assistant_sessions.json，重启不丢。",
		},
		{
			Method: http.MethodPost, Path: "/api/assistant/session", Summary: "新建会话", Category: catAI,
			Example: "curl -X POST " + baseURL + "/api/assistant/session",
			Notes:   "返回 {session:{id}}；之后 chat 时带上这个 session_id 即可在新会话里聊。",
		},
		{
			Method: http.MethodDelete, Path: "/api/assistant/session", Summary: "删除会话", Category: catAI,
			Params:  []Param{{Name: "id", In: "query", Desc: "要删除的会话 ID"}},
			Example: "curl -X DELETE " + baseURL + "/api/assistant/session?id=s20261027-210000-ab12",
		},
		{
			Method: http.MethodGet, Path: "/api/ai/models", Summary: "列出模型网关的可用模型（AI 助手下拉）", Category: catAI,
			Example: "curl " + baseURL + "/api/ai/models",
			Notes:   "失败也回 200：data.models 为空 + data.error 说明原因（未启用 / 未配置 / 网关连不上）。",
		},
		{
			Method: http.MethodPost, Path: "/api/assistant/clear", Summary: "清空助手会话消息", Category: catAI,
			Params:  []Param{{Name: "session_id", In: "body", Desc: "要清空的会话 ID"}},
			Example: "curl -X POST " + baseURL + "/api/assistant/clear -H 'Content-Type: application/json' -d '{\"session_id\":\"default\"}'",
		},
		{
			Method: http.MethodGet, Path: "/api/assistant/models", Summary: "助手推荐模型列表", Category: catAI,
			Example: "curl " + baseURL + "/api/assistant/models",
		},
		{
			Method: http.MethodPost, Path: "/api/assistant/command", Summary: "指令条：一句话 → 结果卡片（注入面板专用）", Category: catAI,
			Params: []Param{
				{Name: "text", In: "body", Desc: "一句自然语言，如「关掉收藏自动下载」「状态」"},
				{Name: "key", In: "body", Desc: "开关 key（与 text 二选一，面板点开关时用）"},
				{Name: "on", In: "body", Desc: "目标状态 true / false（配合 key 使用）"},
			},
			Example: "curl -X POST " + baseURL + "/api/assistant/command -H 'Content-Type: application/json' -d '{\"text\":\"状态\"}'",
			Notes:   "本地规则匹配，不依赖大模型；规则接不住时才走一次 AI 兜底，AI 未配置时退化为帮助卡片。",
		},

		// ── 飞牛集成 ──
		{
			Method: http.MethodGet, Path: "/api/fnos/status", Summary: "飞牛集成状态（开放 API / 音乐接口可用性）", Category: catFnos,
			Example: "curl " + baseURL + "/api/fnos/status",
			Notes:   "非飞牛环境（如本地开发）两个 available 均为 false，属正常，其余功能不受影响。",
		},
		{
			Method: http.MethodGet, Path: "/api/fnos/auth-status", Summary: "文件访问授权状态（未授权时界面显示提示条）", Category: catFnos,
			Example: "curl " + baseURL + "/api/fnos/auth-status",
			Notes: "飞牛要求用户显式授权目录，应用才看得到文件；未授权时 authorized=false，" +
				"并带一句可直接展示的 hint 与 hint_action=grant。" +
				"路径字段（roots / fnos_roots）只对回环来源返回，其它来源只给布尔与计数。",
		},
		{
			Method: http.MethodPost, Path: "/api/fnos/auth-refresh", Summary: "让后端立刻重新读取飞牛授权目录", Category: catFnos,
			Example: "curl -X POST " + baseURL + "/api/fnos/auth-refresh",
			Notes:   "用户在页面上完成授权后调用，跳过 30 秒授权目录缓存，避免界面看起来「授权没生效」。",
		},
		{
			Method: http.MethodGet, Path: "/api/fnos/folders", Summary: "管理员授权给本应用的目录（官方开放 API）", Category: catFnos,
			Example: "curl " + baseURL + "/api/fnos/folders",
			Notes:   "需应用声明 api-scope: trim.file.sharedAccess，且系统版本 >= 1.2.0401。",
		},
		{
			Method: http.MethodPost, Path: "/api/fnos/rescan", Summary: "触发飞牛音乐曲库重扫", Category: catFnos,
			Example: "curl -X POST " + baseURL + "/api/fnos/rescan",
			Notes: "飞牛音乐**不会自己发现**音乐目录里的新文件，它的曲库索引靠 scan-all 刷新。" +
				"下载与整理完成后会自动触发，这个接口用于**手动**触发" +
				"（例如你从别处拷了歌进来）。" +
				"⚠️ scan-all 是**全量扫描**，所以走合并调度器：约 30 秒 debounce + " +
				"两次实际扫描至少间隔 3 分钟；接口**立即返回**，不等待扫描完成。",
			Requires: "fnos",
		},
		{
			Method: http.MethodPost, Path: "/api/fnos/check", Summary: "真实探一次飞牛音乐连接（调 /user/me）", Category: catFnos,
			Example: "curl -X POST " + baseURL + "/api/fnos/check",
			Notes: "与 GET /api/fnos/status 的区别：status 是「看状态」（读本地文件/环境即可），" +
				"这个会**真的调一次飞牛接口**，用来回答「现在到底通不通」。" +
				"返回里带 token_source（manual / env / db / none），便于排障时确认用的是哪个令牌。",
			Requires: "fnos",
		},
		{
			Method: http.MethodPost, Path: "/api/fnos/token", Summary: "保存 / 清除手工飞牛令牌（故障排查）", Category: catFnos,
			Params: []Param{
				{Name: "token", In: "body", Desc: "飞牛音乐令牌；传空串表示清除、回到自动读取"},
			},
			Example: "curl -X POST " + baseURL + "/api/fnos/token -H 'Content-Type: application/json' -d '{\"token\":\"xxx\"}'",
			Notes: "优先级：**手工令牌 > 环境变量 FNOS_TOKEN > 飞牛数据库自动读取**。" +
				"手工排最前，因为它的用途就是「自动读不到时先顶上」。" +
				"⚠️ 通常**不需要**用它：令牌每次调用都从飞牛数据库现读，" +
				"飞牛自己刷新后我们自动跟随，**天然就是自动续期**。保存后立即生效，不用重启。",
			Requires: "fnos",
		},
		{
			Method: http.MethodGet, Path: "/api/fnos/playlists", Summary: "飞牛音乐的歌单列表", Category: catFnos,
			Example: "curl " + baseURL + "/api/fnos/playlists",
			Notes:   "令牌取自飞牛音乐本地数据库，也可用环境变量 FNOS_TOKEN 覆盖。",
		},
		{
			Method: http.MethodPost, Path: "/api/fnos/push", Summary: "把曲目推送为飞牛音乐歌单", Category: catFnos,
			Params: []Param{
				{Name: "title", In: "body", Required: true, Desc: "歌单名称"},
				{Name: "tracks", In: "body", Required: true, Desc: "待推送曲目数组 [{name,artist,album,duration}]"},
				{Name: "description", In: "body", Desc: "歌单描述"},
				{Name: "cover_url", In: "body", Desc: "封面图 URL，配合 sync_cover=true 使用"},
				{Name: "fnos_guid", In: "body", Desc: "已推送歌单的 guid，传入后复用之（避免重名建新单）"},
				{Name: "sync_cover", In: "body", Desc: "是否同步封面，默认 false"},
				{Name: "dry_run", In: "body", Desc: "true 时只返回匹配结果，不写入歌单"},
			},
			Example: "curl -X POST " + baseURL + "/api/fnos/push -H 'Content-Type: application/json' -d '{\"title\":\"我的歌单\",\"dry_run\":true,\"tracks\":[{\"name\":\"晴天\",\"artist\":\"周杰伦\"}]}'",
			Notes:   "在飞牛曲库中按歌名与「歌手+歌名」两次检索，相似度低于阈值视为未命中，不写入。建议先用 dry_run 预览匹配情况。曲库里没有或版本不同的曲目，若带 platform/platform_id，会以在线条目补进歌单（返回 online/online_items 字段）。",
		},

		// ── 账号连接 ──
		{
			Method: http.MethodGet, Path: "/api/accounts", Summary: "列出已连接的音乐平台账号（不含 Cookie）", Category: catAccount,
			Example: "curl " + baseURL + "/api/accounts",
			Notes:   "凭据只保存在本机（文件权限 0600），接口不会返回 Cookie 本身。",
		},
		{
			Method: http.MethodDelete, Path: "/api/accounts", Summary: "断开某个平台的账号", Category: catAccount,
			Params:  []Param{{Name: "provider", In: "query", Required: true, Desc: "平台标识，如 netease"}},
			Example: "curl -X DELETE '" + baseURL + "/api/accounts?provider=netease'",
		},
		{
			Method: http.MethodPost, Path: "/api/accounts/netease/qr", Summary: "申请网易云扫码登录二维码", Category: catAccount,
			Example: "curl -X POST " + baseURL + "/api/accounts/netease/qr",
			Notes:   "返回 {key, url}：url 为二维码承载内容，前端据此生成二维码图片。随后轮询下面的 check 接口。",
		},
		{
			Method: http.MethodGet, Path: "/api/accounts/netease/qr/check", Summary: "轮询扫码状态（成功后自动保存账号）", Category: catAccount,
			Params:  []Param{{Name: "key", In: "query", Required: true, Desc: "上一步返回的 key"}},
			Example: "curl '" + baseURL + "/api/accounts/netease/qr/check?key=xxx'",
			Notes: "建议每 2 秒轮询一次。code: 800 二维码过期 / 801 等待扫码 / 802 已扫码待确认 / 803 授权成功。" +
				"成功时会自动校验凭据并落盘，返回 saved=true 与昵称头像（不回显 Cookie）。",
		},
		{
			Method: http.MethodGet, Path: "/api/accounts/tracks", Summary: "拉取账号某个来源（日推/歌单）的曲目，已归一化为可播放形状", Category: catAccount,
			Params: []Param{
				{Name: "provider", In: "query", Desc: "netease（默认）/ qq"},
				{Name: "kind", In: "query", Desc: "daily（默认）/ playlist"},
				{Name: "id", In: "query", Desc: "kind=playlist 时必填，歌单 ID"},
				{Name: "limit", In: "query", Desc: "返回条数上限，默认 200，最大 1000"},
			},
			Example: "curl '" + baseURL + "/api/accounts/tracks?provider=netease&kind=daily'",
			Notes: "与 /api/accounts/{provider}/daily 的区别：那个返回平台**原始**对象，" +
				"这个返回带 source/songmid 的**归一化**曲目，可直接交给播放器或下载队列" +
				"（与「推送同步」同一套字段映射）。音质档位不在这里查，下载时走 /api/music/qualities。",
			Requires: "none",
		},
		{
			Method: http.MethodGet, Path: "/api/accounts/netease/daily", Summary: "网易云每日推荐（需先扫码登录）", Category: catAccount,
			Example: "curl " + baseURL + "/api/accounts/netease/daily",
			Notes:   "未登录时返回 503 并提示先扫码。返回歌曲结构与 /api/search 的 UnifiedSong 不同，为网易原始字段。",
		},
		{
			Method: http.MethodGet, Path: "/api/accounts/netease/playlists", Summary: "账号的歌单列表（需先扫码登录）", Category: catAccount,
			Params: []Param{
				{Name: "uid", In: "query", Desc: "目标用户 uid，默认当前登录账号"},
				{Name: "limit", In: "query", Desc: "数量，默认 100，上限 1000"},
			},
			Example: "curl " + baseURL + "/api/accounts/netease/playlists",
		},
		{
			Method: http.MethodPost, Path: "/api/accounts/qq/qr", Summary: "申请 QQ 音乐扫码登录二维码", Category: catAccount,
			Example: "curl -X POST " + baseURL + "/api/accounts/qq/qr",
			Notes:   "直接返回可用的 data URL 图片（上游本就返回图片字节），前端无需自行生成二维码。",
		},
		{
			Method: http.MethodGet, Path: "/api/accounts/qq/qr/check", Summary: "轮询 QQ 扫码状态（成功后自动保存账号）", Category: catAccount,
			Params:  []Param{{Name: "key", In: "query", Required: true, Desc: "上一步返回的 key（qrsig）"}},
			Example: "curl '" + baseURL + "/api/accounts/qq/qr/check?key=xxx'",
			Notes: "建议每 2 秒轮询一次。state: waiting 待扫 / scanned 已扫（返回昵称）/ expired 过期 / success 成功。" +
				"成功后自动完成「换 p_skey → OAuth 取 code → 换音乐凭据」并落盘，返回 saved=true。",
		},
		{
			Method: http.MethodGet, Path: "/api/accounts/qq/daily", Summary: "QQ 音乐每日推荐（需先扫码登录）", Category: catAccount,
			Example: "curl " + baseURL + "/api/accounts/qq/daily",
			Notes:   "走网页版网关（music.srfDissInfo.DissInfo），需账号已登录；未登录返回 503。",
		},
		{
			Method: http.MethodGet, Path: "/api/accounts/qq/playlists", Summary: "QQ 音乐歌单列表（自建 + 收藏）", Category: catAccount,
			Example: "curl " + baseURL + "/api/accounts/qq/playlists",
			Notes:   "kind=created 为自建歌单，kind=collected 为收藏歌单。单侧接口失败不影响另一侧返回。",
		},
		{
			Method: http.MethodGet, Path: "/api/accounts/qq/playlist", Summary: "QQ 音乐歌单详情（含曲目）", Category: catAccount,
			Params:  []Param{{Name: "id", In: "query", Required: true, Desc: "歌单 ID（来自 /api/accounts/qq/playlists）"}},
			Example: "curl '" + baseURL + "/api/accounts/qq/playlist?id=xxx'",
			Notes:   "返回 items 为统一结构的曲目数组（song_id/title/artist/album/duration_ms/cover_url）。",
		},

		// ── 推送同步 ──
		{
			Method: http.MethodGet, Path: "/api/push/sources", Summary: "列出可作为推送来源的账号歌单（含日推）", Category: catPush,
			Params:  []Param{{Name: "provider", In: "query", Required: true, Desc: "netease / qq"}},
			Example: "curl '" + baseURL + "/api/push/sources?provider=netease'",
			Notes:   "返回的 kind 与 id 可直接填入 POST /api/push/tasks 建立同步任务。",
		},
		{
			Method: http.MethodGet, Path: "/api/push/tasks", Summary: "列出全部推送任务", Category: catPush,
			Example: "curl " + baseURL + "/api/push/tasks",
			Notes:   "interval_minutes>0 且 enabled=true 的任务由后端定时执行（每分钟检查一次）。",
		},
		{
			Method: http.MethodPost, Path: "/api/push/tasks", Summary: "新建 / 更新推送任务", Category: catPush,
			Params: []Param{
				{Name: "id", In: "body", Desc: "传入则更新已有任务，留空为新建"},
				{Name: "name", In: "body", Required: true, Desc: "任务名称"},
				{Name: "provider", In: "body", Required: true, Desc: "netease / qq"},
				{Name: "source_kind", In: "body", Required: true, Desc: "daily（日推）/ playlist（歌单）"},
				{Name: "source_id", In: "body", Desc: "歌单 ID（source_kind=playlist 时必填）"},
				{Name: "target_title", In: "body", Desc: "目标飞牛歌单名，默认同任务名"},
				{Name: "fnos_guid", In: "body", Desc: "已推送歌单的 guid，传入后复用之（避免重名建新单）"},
				{Name: "sync_cover", In: "body", Desc: "是否同步封面"},
				{Name: "interval_minutes", In: "body", Desc: "定时间隔（分钟），0 表示只手动执行"},
				{Name: "enabled", In: "body", Desc: "是否启用，新建默认 true"},
				{Name: "retention_mode", In: "body", Desc: "保留期：keep（默认，永久保留）/ days（按天清理）"},
				{Name: "retention_days", In: "body", Desc: "retention_mode=days 时生效，超过该天数的曲目自动从歌单移除"},
			},
			Example: "curl -X POST " + baseURL + "/api/push/tasks -H 'Content-Type: application/json' -d '{\"name\":\"网易日推\",\"provider\":\"netease\",\"source_kind\":\"daily\",\"target_title\":\"网易日推\",\"interval_minutes\":1440,\"retention_mode\":\"days\",\"retention_days\":7}'",
			Notes: "这是「订阅」模型：只需指定来源与目标，后端自己拉取曲目、在飞牛曲库中匹配、写入歌单。" +
				"首次执行成功后会自动记住飞牛歌单 guid，后续复用，避免重名建出新歌单。" +
				"**保留期**适合「每日推荐」这类天天变的内容：不清理的话歌单会一直膨胀。" +
				"清理**只针对本任务推送过的曲目**（后端持久化了一份推送清单），" +
				"用户手动加进同一歌单的歌不会被删；执行结果里的 expired 字段报告本轮清掉了几首。",
		},
		{
			Method: http.MethodDelete, Path: "/api/push/tasks", Summary: "删除推送任务", Category: catPush,
			Params:  []Param{{Name: "id", In: "query", Required: true, Desc: "任务 ID"}},
			Example: "curl -X DELETE '" + baseURL + "/api/push/tasks?id=push_xxx'",
		},
		{
			Method: http.MethodPost, Path: "/api/push/run", Summary: "立即执行一个推送任务", Category: catPush,
			Params:  []Param{{Name: "id", In: "query", Required: true, Desc: "任务 ID"}},
			Example: "curl -X POST '" + baseURL + "/api/push/run?id=push_xxx'",
			Notes:   "同步执行并返回结果；无论成败都会写入执行历史（见 /api/push/runs）。",
		},
		{
			Method: http.MethodPost, Path: "/api/push/preview", Summary: "干跑预览：拉取来源并匹配，但不写入", Category: catPush,
			Params: []Param{
				{Name: "task_id", In: "body", Desc: "已有任务 ID（二选一）"},
				{Name: "provider", In: "body", Desc: "临时配置：netease / qq（二选一）"},
				{Name: "source_kind", In: "body", Desc: "临时配置：daily / playlist"},
				{Name: "source_id", In: "body", Desc: "临时配置：歌单 ID"},
			},
			Example: "curl -X POST " + baseURL + "/api/push/preview -H 'Content-Type: application/json' -d '{\"provider\":\"netease\",\"source_kind\":\"daily\"}'",
			Notes:   "建立任务前先用它确认匹配情况，避免推送一堆匹配不上的曲目。返回里的 online/online_items 是会以在线条目补进飞牛歌单的曲目（曲库没有 / 版本不同），真跑时它们也会显示在飞牛页面歌单里。",
		},
		{
			Method: http.MethodGet, Path: "/api/auto-download/records",
			Summary: "查询自动下载记录（飞牛页面里收藏/加歌单/点下载触发的那批）", Category: catDownload,
			Params: []Param{
				{Name: "limit", In: "query", Desc: "默认 200，上限 500"},
			},
			Example: "curl '" + baseURL + "/api/auto-download/records?limit=50'",
			Notes: "这些下载发生在**飞牛官方页面**上，网页端的下载队列看不到它们，所以由后端记流水（成功与失败都记）。" +
				"`available=false` 表示记录功能本次没起来（数据目录不可写）—— 与「确实还没下过」不是一回事，别混。",
		},
		{
			Method: http.MethodDelete, Path: "/api/auto-download/records",
			Summary: "清除自动下载记录（可只清指定的几条）", Category: catDownload,
			Example: "curl -X DELETE " + baseURL + "/api/auto-download/records -H 'Content-Type: application/json' -d '{\"ids\":[\"1791262424-1-ab12cd34\"]}'",
			Notes:   "不带 `ids`（或空数组）= **全清**。返回 `removed` 为实际删掉的条数。",
		},

		{
			Method: http.MethodDelete, Path: "/api/push/runs",
			Summary: "清除推送执行历史（可只清指定的几条）", Category: catPush,
			Example: "curl -X DELETE " + baseURL + "/api/push/runs -H 'Content-Type: application/json' -d '{\"ids\":[\"12\",\"13\"]}'",
			Notes:   "不带 `ids`（或空数组）= **全清**。只删历史，**不动任务本身**的最近状态与下次执行时间。返回 `removed` 为实际删掉的条数。",
		},
		{
			Method: http.MethodGet, Path: "/api/push/runs", Summary: "查询推送执行历史", Category: catPush,
			Params: []Param{
				{Name: "task_id", In: "query", Desc: "按任务过滤，留空为全部"},
				{Name: "limit", In: "query", Desc: "默认 50，上限 200"},
			},
			Example: "curl '" + baseURL + "/api/push/runs?limit=20'",
			Notes:   "记录每次执行的状态、耗时、匹配与写入数量，便于排查。最多保留 200 条。",
		},

		// ── 替换音质（v2.17）──
		{
			Method: http.MethodPost, Path: "/api/quality/scan",
			Summary: "扫描曲库：逐首列出各取音渠道**实际**能拿到的音质档位", Category: catDownload,
			Params: []Param{
				{Name: "action", In: "body", Desc: "start（缺省）/ status / stop"},
				{Name: "mode", In: "body", Desc: "lossy（缺省，只扫有损）/ all"},
				{Name: "limit", In: "body", Desc: "最多扫几首，缺省 200、上限 2000"},
			},
			Example: "curl -X POST " + baseURL + "/api/quality/scan -H 'Content-Type: application/json' -d '{\"action\":\"start\",\"mode\":\"lossy\",\"limit\":200}'",
			Notes: "异步任务：起一次后用 `{\"action\":\"status\"}` 轮询。" +
				"`entries[].channels[]` 是各渠道**实际**可得档位，`best` 是最高那条，" +
				"`upgradeable` = 严格高于当前文件（按容器判无损）。`truncated` = 曲库比 limit 大。",
		},
		{
			Method: http.MethodPost, Path: "/api/quality/replace",
			Summary: "把选中的文件按各渠道实际可得最高档位重新取音并覆盖", Category: catDownload,
			Params: []Param{
				{Name: "paths", In: "body", Desc: "曲库内文件路径，数组，一次最多 50 条"},
			},
			Example: "curl -X POST " + baseURL + "/api/quality/replace -H 'Content-Type: application/json' -d '{\"paths\":[\"/vol3/1000/音乐/测试下载/Beyond - 真的爱你.mp3\"]}'",
			Notes: "走的是与自动下载同一条取音链（同渠道顺序、同档位判据），落盘时带上" +
				"`upgrade_if_better` —— 只有拿到**更高**档位才会覆盖旧文件，绝不降级。" +
				"`done[].ok=false` 配 `note` 表示「拿到的是同档位文件，没有覆盖」（不是失败）；" +
				"真正的失败在 `failed[]` 里。逐条独立，一条失败不影响后续。" +
				"**注意**：这会在磁盘上产生新文件并删掉旧文件，属于写操作。",
		},
		{
			Method: http.MethodGet, Path: "/api/quality/auto-upgrade",
			Summary: "读后台「音质补强」的设置与活状态", Category: catDownload,
			Notes: "自动补强 = 把「收藏时各渠道都没给无损」的那批歌按节奏重试。" +
				"`pending/cooling` 是欠账总数与其中还在 24h 冷却里的条数；" +
				"`channels/quality` 复用「自动下载源 / 下载音质」那套键。",
		},
		{
			Method: http.MethodPost, Path: "/api/quality/auto-upgrade",
			Summary: "改后台「音质补强」的设置（选择性合并，只传要改的键）", Category: catDownload,
			Params: []Param{
				{Name: "enabled", In: "body", Desc: "补强总开关（独立于「收藏自动下载」）"},
				{Name: "interval_minutes", In: "body", Desc: "两轮间隔，15~1440，0 = 回到默认 240"},
				{Name: "batch", In: "body", Desc: "一轮最多派几首，1~10，0 = 回到默认 3"},
				{Name: "ignore_cooldown", In: "body", Desc: "是否无视失败后的 24 小时冷却位"},
				{Name: "channels", In: "body", Desc: "取音渠道允许集与顺序（同「自动下载源」）"},
				{Name: "quality", In: "body", Desc: "下载音质档位（同「下载音质」）"},
			},
			Notes: "改完立刻热生效（间隔重排、开关起停循环），不需要重启应用。" +
				"⚠️ 用户把档位点名成 320k/192k/128k 时，补强轮**不会**在后台追无损" +
				"（那是逆着他的选择花流量）。",
		},
		{
			Method: http.MethodPost, Path: "/api/quality/auto-upgrade/run",
			Summary: "立刻补一轮（不必等到下个间隔）", Category: catDownload,
			Params: []Param{
				{Name: "now", In: "body", Desc: "true = 先清掉冷却位再补（「再试一次」）；缺省只看本来就该补的"},
			},
			Notes: "同步返回 `dispatched`（这次派出去几首）与 `pending`（还欠多少）；" +
				"真正的下载在后台跑，结果会进 `/api/quality/records` 那本账。" +
				"一次最多派 `batch×2` 首，不会把一整个曲库一口气甩出去。",
		},

		// ── 网络代理 ──
		{
			Method: http.MethodPost, Path: "/api/proxy/http", Summary: "服务端 HTTP 代理（供音源脚本跨域取数）", Category: catProxy,
			Params: []Param{
				{Name: "url", In: "body", Required: true, Desc: "目标 URL（仅公网 http/https）"},
				{Name: "method", In: "body", Desc: "GET / POST / HEAD"},
				{Name: "headers", In: "body", Desc: "请求头对象"},
				{Name: "body", In: "body", Desc: "请求体"},
			},
			Example: "curl -X POST " + baseURL + "/api/proxy/http -H 'Content-Type: application/json' -d '{\"url\":\"https://example.com/api\",\"method\":\"GET\"}'",
			Notes:   "已启用 SSRF 防护：仅允许公网地址，禁止访问内网/回环/云元数据地址。",
		},

		// ── 外挂音源（musicdl sidecar）──
		{
			Method: http.MethodGet, Path: "/api/musicdl/status", Summary: "musicdl sidecar 状态（外挂音源进程）", Category: catMusicDL,
			Example: "curl " + baseURL + "/api/musicdl/status",
			Notes: "state: off / preparing（建 venv 装依赖，首次约 1-2 分钟）/ starting / " +
				"ready / failed（原因见 error）/ stopped。打开后多出咪咕 / 千千 / B站 三个平台" +
				"（酷狗 / 酷我 可选）。开关 musicdl_enabled 默认关；sidecar 掉线时曲率照常工作。",
		},

		{
			Method: http.MethodGet, Path: "/api/musicdl/sources", Summary: "musicdl 注册的全部音源与启用状态", Category: catMusicDL,
			Example: "curl " + baseURL + "/api/musicdl/sources",
			Notes: "registered 是 musicdl 报出的源总数（真机 56 个）；sources 每项含 " +
				"id（曲率短码）/ label / client / enabled / native。" +
				"native=true 表示与曲率原生平台重叠（wy/tx/kg/kw）—— 启用它会**换掉原生实现**。" +
				"外挂音源没开时返回 code 502。",
		},
		{
			Method: http.MethodPost, Path: "/api/musicdl/restart", Summary: "重试启动外挂进程（sidecar 挂掉后不用重启应用）", Category: catMusicDL,
			Example: "curl -X POST " + baseURL + "/api/musicdl/restart",
			Notes:   "拿当前配置再 Apply 一次：配置没变时不会重建，只把挂掉的进程重新拉起。sidecar 会因为瞬时原因挂掉（被 OOM 杀掉、装依赖时断网、端口被占），界面此前只能显示「启动失败」而没有重试入口。",
		},
		{
			Method: http.MethodPost, Path: "/api/musicdl/probe", Summary: "逐个源做一次真实搜索（耗时 + 条数）", Category: catMusicDL,
			Example: "curl -X POST " + baseURL + "/api/musicdl/probe -H 'Content-Type: application/json' -d '{\"sources\":[\"mg\"]}'",
			Notes: "「注册了」不代表「能用」—— 56 个源里一大半在国内出不了结果。" +
				"body 可省略（用当前启用的源 + 默认关键词）。耗时秒级到十几秒（单源预算），" +
				"建议只测几个或分批。",
		},
		{
			Method: http.MethodPost, Path: "/api/musicdl/preview", Summary: "试运行一个未启用的源（临时拉起，不写配置）", Category: catMusicDL,
			Example: "curl -X POST " + baseURL + "/api/musicdl/preview -H 'Content-Type: application/json' -d '{\"source\":\"bq\"}'",
			Notes: "「先试、不生效」的窗口：**不写配置、不注册解析器/搜索器、不影响搜索结果**，" +
				"TTL（默认 300 秒）内没保存就自动回收（进程也停）。源已正式启用时不会另起进程。" +
				"之后用 GET 看状态、DELETE 手动停。",
		},
		{
			Method: http.MethodGet, Path: "/api/musicdl/preview", Summary: "试运行状态（预览中的源 + 剩余秒数 + 进程状态）", Category: catMusicDL,
			Example: "curl " + baseURL + "/api/musicdl/preview",
			Notes: "active=false 表示没有在试运行。active 时给 source / seconds_left / ttl / " +
				"state（sidecar 的 off|preparing|starting|ready|failed）与 own_process" +
				"（true = 这个进程是试运行自己拉起来的，回收时会停掉）。",
		},
		{
			Method: http.MethodDelete, Path: "/api/musicdl/preview", Summary: "手动结束试运行（等于立刻到期回收）", Category: catMusicDL,
			Example: "curl -X DELETE " + baseURL + "/api/musicdl/preview",
			Notes: "只收试运行自己拉起的进程；正式启用的源与它的解析器/搜索器一概不动。" +
				"返回里 stopped 是被收回的源短码。",
		},

		// ── 音乐入口接管 ──
		{
			Method: http.MethodGet, Path: "/api/takeover/status", Summary: "音乐入口接管状态（谁在监听官方 socket）", Category: catTakeover,
			Example: "curl " + baseURL + "/api/takeover/status",
			Notes: "target/upstream 各自形态：official（官方在听）/ ours（本应用接管中）/ " +
				"other-proxy（别的扩展在代理）/ stale（文件在但没人听）/ absent / unknown。" +
				"默认关闭，.env 里设 QULV_TAKEOVER=1 开启；别的扩展已接管时自动让路，" +
				"此时多返回 yielded 字段说明原因。",
			Requires: "none",
		},
		{
			Method: http.MethodPost, Path: "/api/takeover/restore", Summary: "还原官方直连（把 socket 还给飞牛音乐）", Category: catTakeover,
			Example: "curl -X POST " + baseURL + "/api/takeover/restore",
			Notes: "把官方 socket 挪回原位并停止接管。上游不是官方时**拒绝执行**（409），" +
				"以免把别人的代理当成官方挪回去、导致官方音乐彻底打不开。停止应用时也会自动还原。",
			Requires: "none",
		},

		// ── 播放与直链校验 ──
		{
			Method: http.MethodGet, Path: "/api/player/check", Summary: "探一条直链是否真的可取（只拉 2 字节）", Category: catDownload,
			Params: []Param{
				{Name: "url", In: "query", Required: true, Desc: "待验证的直链"},
				{Name: "referer", In: "query", Desc: "防盗链需要的 Referer"},
			},
			Example: "curl '" + baseURL + "/api/player/check?url=https://...'",
			Notes:   "返回 {ok,status,content_type,note}。平台常返回 200 但内容是错误页，下载前先过这一道更稳。",
		},
		{
			Method: http.MethodGet, Path: "/api/player/stream", Summary: "把外部直链转成可播音频流（界面播放用）", Category: catDownload,
			Params: []Param{
				{Name: "url", In: "query", Required: true, Desc: "直链地址"},
				{Name: "referer", In: "query", Desc: "防盗链 Referer"},
			},
			Example: "curl -o out.mp3 '" + baseURL + "/api/player/stream?url=https://...'",
			Notes:   "播放走这条；要把歌**存进曲库**请走 POST /api/download/song（带标签内嵌与去重）。",
		},
	}

	// role 只由 internalEndpoints 名单推导；hidden 跟着 role 走，
	// 保证「抽屉里看到的」和「AI 按 role 分流的」是同一份判断。
	for i := range list {
		key := list[i].Method + " " + list[i].Path
		if internalEndpoints[key] {
			list[i].Role = roleInternal
			list[i].Hidden = true
		} else {
			list[i].Role = roleCore
		}
	}
	return list
}

// CatalogGuide 是「先说清这是干嘛的、该怎么做」那段。
//
// 目录的主要读者是替用户操作本应用的外部 AI，所以按**任务**组织：
// 每条食谱给出步骤串与用到的接口，最容易失败的那一步单独写在 watch_out 里。
func CatalogGuide() Guide {
	return Guide{
		What: []string{
			"曲率 是装在飞牛 NAS 上的音乐播放器 + 曲库管家。对 AI 来说它是执行后端：" +
				"你说「把这首下了」「这个歌单订上，以后新歌自动下」「曲库缺封面的补一下」，它做完并回报进度。",
			"能力面：多平台搜索与榜单歌单、下载落盘到 NAS 曲库、订阅增量发现、" +
				"曲库补全（歌词/封面/年份/曲序/光盘/风格）、查重整理、同步进飞牛音乐歌单、平台账号连接。",
			"先读 workflows 决定串哪几条接口，再按需查 endpoints 细节；不要把 100 多条全读一遍。",
		},
		Prereq: []string{
			"⚠️ **下载请优先用后端下载队列**：POST /api/download/backend/submit 提交后由 NAS 进程执行，" +
				"提交完就可以走人 —— 关掉网页也会继续下。进度读 GET /api/download/backend/queue，" +
				"暂停/继续/停止/重试/删除用 POST /api/download/backend/actions。",
			"后端目前能用哪几条取音渠道（原生平台直链 / 外挂源池 / 服务端洛雪宿主）要读 " +
				"GET /api/download/backend/status 的 channels —— 服务端洛雪宿主默认关闭，别假设它在跑。",
			"老路仍在但用途变了：POST /api/bridge/resolve 的解析任务**必须有开着的应用页面**" +
				"（第三方音源脚本跑在浏览器），没人开着页面时就一直 pending —— 那不是接口坏了。" +
				"只有页面内播放、或必须借浏览器脚本取链时才走它。",
			"要往曲库目录读写文件，目录必须在应用允许的根目录内（环境变量 FN_ALLOWED_ROOTS），否则一律 403。" +
				"可写的曲库根目录用 GET /api/nas/folders 看。",
			"拉账号歌单/日推要先扫码连上平台账号；二维码必须由用户手机扫，AI 自己过不去这一步。",
			"设了 FN_API_TOKEN 时，除 /api/health、/api/catalog、/api/app/version 外都要带 X-API-Token。",
		},
		Workflows: []Workflow{
			{
				Task:      "下载一首指定的歌到 NAS 曲库",
				Summary:   "搜索 → 提交后端队列 → 轮询结果（关掉网页也会继续）",
				Steps:     []string{"1. GET /api/search 找到曲目，记下平台与 id/songmid", "2. 需要特定音质时 GET /api/music/qualities", "3. POST /api/download/backend/submit 提交（带 client_id，可批量一次传多首）", "4. GET /api/download/backend/queue 轮询到该 client_id 变 success / failed", "5. POST /api/download/check 复查是否已在库里"},
				Endpoints: []string{"GET /api/search", "GET /api/music/qualities", "POST /api/download/backend/submit", "GET /api/download/backend/queue", "POST /api/download/check"},
				WatchOut:  "提交后任务在 NAS 上跑，别傻等页面 —— 关掉网页也会继续。取音渠道不通时任务会以 failed 落地并写明原因，先看 GET /api/download/backend/status 的 channels。已经下过的歌直接跳第 5 步会秒回 already_exists。",
			},
			{
				Task:      "批量下载 / 一整个歌单",
				Summary:   "先列清单，整批提交给后端下载队列，别自己一首首取链",
				Steps:     []string{"1. GET /api/charts/playlist/detail 或 /api/charts/detail 拿到曲目数组", "2. POST /api/download/backend/submit 一次提交整批（每首带 client_id，服务端排队 + 失败自动换源）", "3. GET /api/download/backend/queue 轮询进度与每首结果（失败用 POST /api/download/backend/actions 重试）"},
				Endpoints: []string{"GET /api/charts/playlist/detail", "GET /api/charts/detail", "POST /api/download/backend/submit", "GET /api/download/backend/queue", "POST /api/download/backend/actions"},
				WatchOut:  "不要再走「浏览器逐首取链」那条老路：批量任务交给后端队列后，关掉网页也会继续下完。可用渠道以 status.channels 为准。",
			},
			{
				Task:      "订阅一个歌单，以后有新歌就自动下",
				Summary:   "建监控 → 首轮建基线 → 之后每轮自动发现新歌",
				Steps:     []string{"1. 先 POST /api/monitor/preview 干跑，确认过滤规则不会漏抓或抓一堆改编版", "2. POST /api/monitors 建监控（enabled=true，自动下载按能力位开）", "3. 等定时或 POST /api/monitors/{id}/run 手动跑一轮", "4. GET /api/monitors/{id} 与 GET /api/monitor/tracks 看结果"},
				Endpoints: []string{"POST /api/monitor/preview", "POST /api/monitors", "GET /api/monitors", "POST /api/monitors/{id}/run", "GET /api/monitors/{id}", "GET /api/monitor/tracks"},
				WatchOut:  "**首轮只建基线不下歌**，别因为「跑了一轮没下」判断功能坏了。榜单类或酷狗/酷我来源需要浏览器上报曲目，走 POST /api/monitors/{id}/discover。",
			},
			{
				Task:      "停掉一个订阅或正在跑的任务",
				Summary:   "停止是真停止：整轮会中断，不会再自动复活",
				Steps:     []string{"1. PATCH /api/monitors/{id} 传 enabled=false（或推送任务同样字段）", "2. GET /api/monitors/{id} 确认状态", "3. 要彻底清掉记录用 DELETE /api/monitors/{id}"},
				Endpoints: []string{"GET /api/monitors", "PATCH /api/monitors/{id}", "DELETE /api/monitors/{id}", "POST /api/push/tasks"},
				WatchOut:  "停止订阅后手动再点执行会被 409 拒绝（先 enabled=true）。下载队列的暂停/继续只在界面里，接口层没有这个开关。",
			},
			{
				Task:      "把账号歌单同步进飞牛音乐歌单",
				Summary:   "建推送任务 → 干跑看匹配 → 执行 → 看历史",
				Steps:     []string{"1. GET /api/push/sources 看可推的来源（日推/自建/收藏歌单）", "2. POST /api/push/preview 干跑，看匹配率", "3. POST /api/push/tasks 建任务", "4. POST /api/push/run 立即执行", "5. GET /api/push/runs 看结果"},
				Endpoints: []string{"GET /api/push/sources", "POST /api/push/preview", "POST /api/push/tasks", "POST /api/push/run", "GET /api/push/runs"},
				WatchOut:  "推送是「匹配飞牛库里已有的歌」，匹配不上的可以顺带补下载 —— 建任务时用能力位决定要不要下。",
			},
			{
				Task:      "补全曲库缺的信息（歌词/封面/年份/曲序/光盘/风格）",
				Summary:   "看缺什么 → 勾字段 → 预览 → 确认写入 →（要反悔）撤销",
				Steps:     []string{"1. GET /api/library/index?dir= 先增量扫描（补全靠曲库索引挑活）", "2. GET /api/library/gaps?dir= 看各字段缺多少", "3. POST /api/library/complete 带 dry_run=true 出预览与 plan_id", "4. 看着没问题再 POST /api/library/complete 带 plan_id 执行", "5. GET /api/library/complete 轮询进度", "6. 要回滚：POST /api/library/complete/undo"},
				Endpoints: []string{"GET /api/library/index", "GET /api/library/gaps", "POST /api/library/complete", "GET /api/library/complete", "POST /api/library/complete/undo", "GET /api/library/audit"},
				WatchOut: "值只来自**已匹配的搜索结果**，匹配不上就跳过该字段（宁缺毋滥）。" +
					"命中酷狗/酷我这类不带年份/曲序/专辑标识的响应时，会自动按「主力平台」再认一次、**只借元数据**" +
					"（歌词封面直链仍用原命中），借不到就在结果里逐条说明 —— 跳过不是失败。" +
					"改文件前自动备份，撤销只做一次。不传 fields 时只补歌词+封面。",
			},
			{
				Task:      "只换某一首歌的封面",
				Summary:   "搜候选 → 挑一张 → 写进文件",
				Steps:     []string{"1. GET /api/library/cover-candidates?name=&artist= 拿候选图", "2. POST /api/nas/tags 带 path 与 cover（图片地址）"},
				Endpoints: []string{"GET /api/library/cover-candidates", "POST /api/nas/tags", "GET /api/nas/tags"},
				WatchOut:  "只有 MP3 / FLAC 能内嵌封面（飞牛只认内嵌）。写标签是合并语义，没传的字段不动；失败原因看返回里的 cover_error。",
			},
			{
				Task:      "查重并清理重复曲目",
				Summary:   "先干跑看要动哪些，再移入回收站",
				Steps:     []string{"1. GET /api/duplicates?dir= 找重复（内容相同 + 同名同歌手两个通道）", "2. POST /api/duplicates/resolve 带 dry_run=true 预览", "3. 确认后同样的请求去掉 dry_run，mode=trash 移入回收站"},
				Endpoints: []string{"GET /api/duplicates", "POST /api/duplicates/resolve"},
				WatchOut:  "保留优先级：无损 > 已整理 > 体积更大。默认进 .tidy_trash 回收站，不是真删。",
			},
			{
				Task:      "连平台账号（网易云 / QQ 音乐）",
				Summary:   "申请二维码 → 交给用户扫 → 轮询状态",
				Steps:     []string{"1. POST /api/accounts/netease/qr 或 /api/accounts/qq/qr 拿二维码", "2. 把图给用户扫，AI 自己过不了这步", "3. GET .../qr/check 轮询，成功即自动保存账号", "4. GET /api/accounts 确认已连接"},
				Endpoints: []string{"POST /api/accounts/netease/qr", "GET /api/accounts/netease/qr/check", "POST /api/accounts/qq/qr", "GET /api/accounts/qq/qr/check", "GET /api/accounts", "GET /api/accounts/tracks"},
				WatchOut:  "凭据只存服务端（0600），任何接口都不会回传 Cookie。",
			},
		},
		Rules: []string{
			"响应统一 {code,message,data}；错误用 HTTP 状态码 + 中文 message。⚠️ 只有 /api/catalog 例外：endpoints/guide/usage 在**顶层**。",
			"凡是可能跑几分钟的（补全、批量下载、推送、监控执行）都是**立即返回 + 轮询状态接口**，不要同步等，也别重复提交（同一时间只允许一个，重复返回 409）。",
			"会改用户文件的动作都有干跑/预览（dry_run、preview）且写前备份或进回收站：先看再动手。",
			"失败原因在状态接口的逐条结果里（results[].error / note / skipped），不在 HTTP 码里 —— 只看状态码会以为「成功但其实一首没下」。",
			"别并发扫大库：/api/library/index、/api/duplicates、GET /api/nas/songs 都是全目录扫描。",
		},
	}
}

// usageFromGuide 从 guide 生成顶层 usage 列表。
//
// 为什么生成而不另写一份：这里原来手写 6 条「使用建议」，
// 加了补全、换封面、推送之后一条都没同步 —— 两份必然漂移。
// 现在 usage 只是 workflows + rules 的扁平视图，给人看的抽屉直接用，AI 也读得到。
func usageFromGuide(g Guide) []string {
	out := make([]string, 0, len(g.Workflows)+len(g.Rules))
	for _, wf := range g.Workflows {
		out = append(out, "【"+wf.Task+"】"+strings.Join(wf.Endpoints, " → "))
	}
	return append(out, g.Rules...)
}

// CatalogResponse 目录响应
type CatalogResponse struct {
	Code      int        `json:"code"`
	Message   string     `json:"message"`
	App       string     `json:"app"`
	Version   string     `json:"version"`
	BaseURL   string     `json:"base_url"`
	AuthMode  string     `json:"auth_mode"`
	Endpoints []Endpoint `json:"endpoints"`
	Guide     Guide      `json:"guide"`
	Usage     []string   `json:"usage"` // 由 Guide 生成，别手写第二份
}

// HandleCatalog GET /api/catalog
func (s *Server) HandleCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	base := "http://" + r.Host
	// 与 /api/health 用同一个来源：none（不校验）/ lan（内网免校验） / token（一律校验）
	authMode := s.effectiveAuthMode()

	guide := CatalogGuide()
	endpoints := APICatalog(base)
	// ?filter=keyword：只返回路径或说明里含该词的接口。
	// AI 助手用它从 181 条里精确找某一类能力（曲库/下载/榜单…），
	// 否则只能按位置截断，排在后面的接口根本到不了模型手里。
	if q := strings.TrimSpace(r.URL.Query().Get("filter")); q != "" {
		terms := strings.Fields(strings.ToLower(q))
		hit := make([]Endpoint, 0, len(endpoints))
		for _, e := range endpoints {
			hay := strings.ToLower(e.Method + " " + e.Path + " " + e.Summary + " " + e.Category)
			for _, t := range terms {
				if strings.Contains(hay, t) {
					hit = append(hit, e)
					break
				}
			}
		}
		endpoints = hit
	}
	resp := CatalogResponse{
		Code:      200,
		Message:   "ok",
		App:       "qulv (yinshu-ai)",
		Version:   CurrentVersion,
		BaseURL:   base,
		AuthMode:  authMode,
		Endpoints: endpoints,
		Guide:     guide,
		Usage:     usageFromGuide(guide),
	}
	_ = json.NewEncoder(w).Encode(resp)
}
