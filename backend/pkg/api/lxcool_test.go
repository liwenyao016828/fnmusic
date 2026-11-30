package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fn-lx-player/pkg/intercept"
)

// ── /api/lx/cool ─────────────────────────────────────────────────────────
//
// 只读排障面。两条约定要钉住：
//  1. 没接快照 / 没记录时必须回**空数组**，不能是 null（否则调用方还要判两种空）；
//  2. 只收 GET。

func TestLxCoolEmptyIsArrayNotNull(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleLxCool(rec, httptest.NewRequest(http.MethodGet, "/api/lx/cool", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET 应 200，实际 %d：%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"items":[]`) {
		t.Fatalf("没有冷却记录时应回空数组，实际 %s", body)
	}
	if strings.Contains(body, `"items":null`) {
		t.Fatalf("不该回 null，实际 %s", body)
	}
}

func TestLxCoolReportsItems(t *testing.T) {
	s := &Server{}
	s.SetLxCool(func() []intercept.LxCoolInfo {
		return []intercept.LxCoolInfo{{
			Source:   "tx",
			Fails:    2,
			Openings: 1,
			RemainMs: 21000,
			Reason:   "宿主没有交回任何候选",
			LastAt:   time.Unix(1764100000, 0).UTC(),
		}}
	})
	rec := httptest.NewRecorder()
	s.handleLxCool(rec, httptest.NewRequest(http.MethodGet, "/api/lx/cool", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET 应 200，实际 %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`"source":"tx"`, `"fails":2`, `"remain_ms":21000`, `"count":1`} {
		if !strings.Contains(body, want) {
			t.Fatalf("响应缺少 %s，实际 %s", want, body)
		}
	}
}

func TestLxCoolRejectsNonGet(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleLxCool(rec, httptest.NewRequest(http.MethodPost, "/api/lx/cool", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST 应 405，实际 %d", rec.Code)
	}
}
