package api

import (
	"net/http"

	"fn-lx-player/pkg/intercept"
)

// 洛雪取音的按源冷却状态（GET /api/lx/cool）。
//
// # 为什么把这件事单独摊出来
//
// 冷却生效时用户看到的现象是「这批歌突然取不到音」，而界面上什么提示都没有 ——
// 分不清是「这个源被限流了」还是「应用坏了」。有了这条只读接口，
// 排查路径变成一句话：看一眼是哪个源在冷却、还剩多久、最后一次失败是什么。
//
// 只读、GET、无参数；没有冷却记录时返回空数组（不是 null，免得调用方还要判两种空）。

// SetLxCool 注入冷却快照。没接线时返回空数组（缺省就是「没有任何源在冷却」）。
func (s *Server) SetLxCool(snapshot func() []intercept.LxCoolInfo) {
	s.lxCoolSnapshot = snapshot
}

// handleLxCool GET 读冷却状态。
func (s *Server) handleLxCool(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"code": 405, "msg": "只支持 GET"})
		return
	}
	items := []intercept.LxCoolInfo{}
	if s.lxCoolSnapshot != nil {
		if got := s.lxCoolSnapshot(); got != nil {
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
