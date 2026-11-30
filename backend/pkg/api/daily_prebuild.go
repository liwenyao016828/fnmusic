package api

import (
	"encoding/json"
	"io"
	"net/http"

	"fn-lx-player/pkg/config"
)

// 「每日推荐预构建」的设置入口。
//
// # 为什么要一个专门接口，而不是走 /api/config
//
// 开关存进配置只是一半 —— 另一半是**让常驻循环知道**：从「关」变「开」要真的
// 起循环，改钟点要重排定时器。`/api/config` 只管落盘，不碰运行态（见
// handleConfig 与 pkg/intercept/upgrade_sweeper.go 同一处口径），所以这里给
// 一条「保存 + 重排」的路径，界面与外部程序都调它。
//
// 缺省关（见 config.AppConfig.DailyPrebuildOn）：预构建是替用户提前花上游配额，
// 必须由用户显式打开。

// dailyPrebuildBody 是 POST 的请求体。两个字段都可选，但至少要有一个。
type dailyPrebuildBody struct {
	Enabled *bool `json:"enabled"`
	Hour    *int  `json:"hour"`
}

// SetDailyPrebuild 注入「保存后重排」与「循环在不在跑」两个回调。
//
// 两个都是可选能力：没注入时状态里 running 恒为 false，保存也会成功
// （只是要等重启才生效）—— 不该因为宿主没接上就让设置存不下去。
func (s *Server) SetDailyPrebuild(reload func(), running func() bool) {
	s.dailyPrebuildReload = reload
	s.dailyPrebuildRunning = running
}

// dailyPrebuildState 是给界面/外部程序看的一份状态。
func (s *Server) dailyPrebuildState() map[string]any {
	c := s.cfgMgr.Get()
	running := false
	if s.dailyPrebuildRunning != nil {
		running = s.dailyPrebuildRunning()
	}
	return map[string]any{
		"enabled": c.DailyPrebuildOn(),
		"hour":    c.DailyPrebuildAt(),
		"running": running,
	}
}

// HandleDailyPrebuild 读写「每日推荐预构建」。
//
//	GET  → {enabled, hour, running}
//	POST → {"enabled":true,"hour":5}（两个键都可选，但至少给一个）
func (s *Server) HandleDailyPrebuild(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": s.dailyPrebuildState()})

	case http.MethodPost:
		var body dailyPrebuildBody
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<10))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "读不到请求体：" + err.Error()})
			return
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "参数格式不正确：" + err.Error()})
			return
		}
		if body.Enabled == nil && body.Hour == nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "要改什么？给 enabled 或 hour"})
			return
		}

		patch := config.AppConfig{}
		if body.Enabled != nil {
			v := *body.Enabled
			patch.DailyPrebuild = &v
		}
		if body.Hour != nil {
			h := *body.Hour
			// 只收 1–23：0 在配置里是「没设过」的零值（见 DailyPrebuildAt），
			// 放进来会被静默当成默认值，用户会以为没保存成功。
			if h < 1 || h > 23 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "钟点要落在 1–23 之间"})
				return
			}
			patch.DailyPrebuildHour = h
		}
		if err := s.cfgMgr.Update(patch); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": err.Error()})
			return
		}
		// 落盘只是内存态，循环要显式重排一次（停 + 起，口径同音质补强轮）。
		if s.dailyPrebuildReload != nil {
			s.dailyPrebuildReload()
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": s.dailyPrebuildState()})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"code": 405, "msg": "只支持 GET / POST"})
	}
}
