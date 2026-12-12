package sources

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ── 测速上报 / 成绩单 / 启用池整批写入（2026-12-02）────────────────────
//
// 三者是「每日排名」这条链路的三段：浏览器探测 → 上报成绩 → 服务端算账 →
// 每日重排时整批写启用池（顺序即优先级）。

// HandleProbeReport 记录测速结果。
//
//	POST /api/sources/probe/report
//	{"items":[{"id":"custom_x","ok":1,"fail":0}]}   批量（推荐）
//	{"id":"custom_x","ok":1}                        单条（兼容老格式）
//
// ok / fail 都是**次数**，不是布尔：一轮巡检里同一个源可能被测两次
// （手工点一次 + 定时轮一次），前端合并后上报比连发两条更省请求。
func (m *Manager) HandleProbeReport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Method not allowed"})
		return
	}
	type item struct {
		ID   string `json:"id"`
		OK   int    `json:"ok"`
		Fail int    `json:"fail"`
	}
	var req struct {
		Items []item `json:"items"`
		item
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid payload"})
		return
	}
	stats := m.probeStats()
	recorded := 0
	items := req.Items
	if req.ID != "" {
		items = append(items, req.item)
	}
	for _, it := range items {
		if strings.TrimSpace(it.ID) == "" || (it.OK <= 0 && it.Fail <= 0) {
			continue
		}
		stats.RecordCounts(it.ID, it.OK, it.Fail)
		recorded++
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"code": 200,
		"data": map[string]interface{}{"recorded": recorded},
	})
}

// HandleProbeStats 回成绩单。
//
//	GET /api/sources/probe/stats?days=1       最新有记录的服务端日期（每日重排默认用这个窗口）
//	GET /api/sources/probe/stats?days=7       最近七个有记录的服务端日期
func (m *Manager) HandleProbeStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Method not allowed"})
		return
	}
	days := 1
	if v := strings.TrimSpace(r.URL.Query().Get("days")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			days = n
		}
	}
	rep := m.probeStats().report(days)
	scores, latestDay := rep.Scores, rep.LatestDay
	now := time.Now()

	cfg := m.cfgMgr.Get()
	names := make(map[string]string, len(cfg.CustomSources))
	for _, cs := range cfg.CustomSources {
		names[cs.ID] = cs.Name
	}
	for i := range scores {
		if name, ok := names[scores[i].ID]; ok {
			scores[i].Name = name
		}
	}

	// 「今天该启用谁」：只推**还存在的**源（成绩单里保留已删源，只是不推荐它）。
	top := 5
	if v := strings.TrimSpace(r.URL.Query().Get("top")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 50 {
			top = n
		}
	}
	recommend := make([]string, 0, top)
	for _, s := range scores {
		if len(recommend) >= top {
			break
		}
		// 今天没测的源不参与推荐（成绩单里照样有它，见 report 的注释）。
		if s.Samples <= 0 {
			continue
		}
		if _, ok := names[s.ID]; ok {
			recommend = append(recommend, s.ID)
		}
	}

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"code": 200,
		"data": map[string]interface{}{
			"days":         days,
			"latest_day":   latestDay,
			"server_today": dayKey(now),
			"server_zone":  now.Format("UTC-07:00"),
			"items":        scores,
			"recommend":    recommend,
			// 全账累计 + 逐日总量（2026-12-11 用户：成绩单要记累计 x/y，并给控制台画图）
			"totals": map[string]interface{}{
				"ok":        rep.TotalOK,
				"fail":      rep.TotalFail,
				"samples":   rep.TotalOK + rep.TotalFail,
				"rate":      smoothedRate(rep.TotalOK, rep.TotalFail),
				"days":      len(rep.Days),
				"first_day": rep.FirstDay,
				"last_day":  rep.LastDay,
			},
			"daily":  rep.Days,
			"active": cfg.ActiveIDs(),
			// auto 是「服务端自己测速」的现场（2026-12-06）：界面上要能看出
			// 成绩单是页面测出来的还是服务端测出来的，以及上一轮什么时候跑的。
			"auto": map[string]interface{}{
				"enabled":     cfg.AutoProbeOn(),
				"every_hours": cfg.AutoProbeEvery(),
				"status":      m.AutoProbeStatus(),
			},
		},
	})
}

// HandleSetPool 整批写启用池 —— 与 HandleSetActive 的区别是**一次给全**，
// 顺序就是优先级。每日重排与前端「一键套用今日前五」都走这条。
//
//	POST /api/sources/pool  {"ids":["custom_a","custom_b"]}
//
// 只接受已存在的源（未知 id 丢掉并记数量），允许传空数组 = 一个都不启用。
func (m *Manager) HandleSetPool(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid payload"})
		return
	}

	cfg := m.cfgMgr.Get()
	known := make(map[string]bool, len(cfg.CustomSources))
	for _, cs := range cfg.CustomSources {
		known[cs.ID] = true
	}
	next := make([]string, 0, len(req.IDs))
	dropped := 0
	for _, id := range req.IDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if !known[id] {
			dropped++
			continue
		}
		next = append(next, id)
	}
	before := cfg.ActiveIDs()
	cfg.SetActiveIDs(next)
	if err := m.cfgMgr.Update(cfg); err != nil {
		log.Printf("[SOURCES] 启用池整批写盘失败（本次改动未生效）：%v", err)
	}
	activeIDs := cfg.ActiveIDs()
	log.Printf("[SOURCES] 启用池整批替换：%s → %s（丢弃未知 %d 个）",
		joinOrNone(before), joinOrNone(activeIDs), dropped)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"code":              200,
		"status":            "ok",
		"active_source_id":  cfg.ActiveSourceID,
		"active_source_ids": activeIDs,
		"data": map[string]interface{}{
			"active_id":         cfg.ActiveSourceID,
			"active_source_ids": activeIDs,
			"dropped":           dropped,
		},
	})
}
