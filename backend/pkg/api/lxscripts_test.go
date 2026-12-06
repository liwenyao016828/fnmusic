package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fn-lx-player/pkg/intercept"
)

// ── /api/lx/scripts ──────────────────────────────────────────────────────
//
// 与 /api/lx/cool 同一条约定：没接快照 / 没记录时回**空数组**而不是 null，
// 且只收 GET。

func TestLxScriptsEmptyIsArrayNotNull(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleLxScripts(rec, httptest.NewRequest(http.MethodGet, "/api/lx/scripts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET 应 200，实际 %d：%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"items":[]`) {
		t.Fatalf("没有记录时应回空数组，实际 %s", body)
	}
	if strings.Contains(body, `"items":null`) {
		t.Fatalf("不该回 null，实际 %s", body)
	}
}

func TestLxScriptsReportsItems(t *testing.T) {
	s := &Server{}
	s.SetLxScripts(func() []intercept.LxScriptInfo {
		return []intercept.LxScriptInfo{
			{Script: "全豆要.js", Asked: 4, Delivered: 4, Rate: 83, LastOK: 1764100000},
			{Script: "野草.js", Asked: 4, Delivered: 0, Rate: 16},
		}
	})
	rec := httptest.NewRecorder()
	s.handleLxScripts(rec, httptest.NewRequest(http.MethodGet, "/api/lx/scripts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET 应 200，实际 %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`"script":"全豆要.js"`, `"asked":4`, `"delivered":4`, `"rate":83`, `"count":2`} {
		if !strings.Contains(body, want) {
			t.Fatalf("响应缺少 %s，实际 %s", want, body)
		}
	}
}

func TestLxScriptsRejectsNonGet(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleLxScripts(rec, httptest.NewRequest(http.MethodPost, "/api/lx/scripts", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST 应 405，实际 %d", rec.Code)
	}
}
