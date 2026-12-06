package api

import (
	"net/http"

	"fn-lx-player/pkg/intercept"
)

// 洛雪音源脚本的成功率（GET /api/lx/scripts）。
//
// # 为什么要有这条只读接口
//
// 2026-12-01 起，取链时不再把用户勾选的**全部**洛雪脚本挨个问一遍，而是按成功率
// 自动取前 N 个（缺省 8，见 pkg/intercept/lxscriptstats.go）。这件事如果只藏在
// 日志里，用户看到的现象会是「我明明勾了 12 个，怎么好像只问了 8 个」——
// 分不清是坏了还是设计如此。把记账摊出来，排查路径就变成一句话：
// 看一眼哪个脚本在拖后腿、成功率多少。
//
// 只读、GET、无参数；没有记录时 items 返回空数组（不是 null）。

// SetLxScripts 注入脚本成功率快照。没接线时返回空数组。
func (s *Server) SetLxScripts(snapshot func() []intercept.LxScriptInfo) {
	s.lxScriptsSnapshot = snapshot
}

// handleLxScripts GET 读洛雪脚本的成功率记账。
func (s *Server) handleLxScripts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"code": 405, "msg": "只支持 GET"})
		return
	}
	items := []intercept.LxScriptInfo{}
	if s.lxScriptsSnapshot != nil {
		if got := s.lxScriptsSnapshot(); got != nil {
			items = got
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"data": map[string]any{
			"items": items,
			"count": len(items),
		},
	})
}
