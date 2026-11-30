package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fn-lx-player/pkg/config"
)

// ── /api/recommend/daily-prebuild ─────────────────────────────────────────
//
// 这条接口的契约有两处容易踩：
//  1. 保存后必须通知运行态重排（否则用户改了钟点要等重启才生效，界面看起来存了却没反应）；
//  2. hour 只收 1–23（0 在配置里是「没设过」的零值，收下来会被静默当成默认值）。

func newDailyPrebuildTestServer(t *testing.T) (*Server, *config.ConfigManager) {
	t.Helper()
	mgr, err := config.NewConfigManager(t.TempDir(), 8899)
	if err != nil {
		t.Fatalf("建配置管理器失败：%v", err)
	}
	return &Server{cfgMgr: mgr}, mgr
}

func TestDailyPrebuildDefaultsToOff(t *testing.T) {
	s, _ := newDailyPrebuildTestServer(t)

	rec := httptest.NewRecorder()
	s.HandleDailyPrebuild(rec, httptest.NewRequest(http.MethodGet, "/api/recommend/daily-prebuild", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET 应 200，实际 %d：%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data struct {
			Enabled bool `json:"enabled"`
			Hour    int  `json:"hour"`
			Running bool `json:"running"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("响应不是合法 JSON：%v；body=%s", err, rec.Body.String())
	}
	if out.Data.Enabled {
		t.Fatal("预构建替用户提前花上游配额，缺省必须是关的")
	}
	if out.Data.Hour != 5 {
		t.Fatalf("缺省钟点应为 5 点，实际 %d", out.Data.Hour)
	}
	if out.Data.Running {
		t.Fatal("没注入运行态回调时 running 应恒为 false")
	}
}

func TestDailyPrebuildPostSavesAndReloads(t *testing.T) {
	s, mgr := newDailyPrebuildTestServer(t)

	reloaded := 0
	s.SetDailyPrebuild(func() { reloaded++ }, func() bool { return true })

	body := strings.NewReader(`{"enabled":true,"hour":7}`)
	rec := httptest.NewRecorder()
	s.HandleDailyPrebuild(rec, httptest.NewRequest(http.MethodPost, "/api/recommend/daily-prebuild", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST 应 200，实际 %d：%s", rec.Code, rec.Body.String())
	}
	if reloaded != 1 {
		t.Fatalf("保存后应重排一次常驻循环，实际调用 %d 次", reloaded)
	}
	if !strings.Contains(rec.Body.String(), `"running":true`) {
		t.Fatalf("响应应带上运行态，实际 %s", rec.Body.String())
	}

	cfg := mgr.Get()
	if !cfg.DailyPrebuildOn() {
		t.Fatal("开关没存进配置")
	}
	if got := cfg.DailyPrebuildAt(); got != 7 {
		t.Fatalf("钟点应存成 7，实际 %d", got)
	}
}

func TestDailyPrebuildRejectsOutOfRangeHour(t *testing.T) {
	s, mgr := newDailyPrebuildTestServer(t)

	for _, hour := range []string{"0", "24", "-3"} {
		rec := httptest.NewRecorder()
		body := strings.NewReader(`{"hour":` + hour + `}`)
		s.HandleDailyPrebuild(rec, httptest.NewRequest(http.MethodPost, "/api/recommend/daily-prebuild", body))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("hour=%s 应 400，实际 %d：%s", hour, rec.Code, rec.Body.String())
		}
	}
	// 不该悄悄落盘。
	if got := mgr.Get().DailyPrebuildAt(); got != 5 {
		t.Fatalf("被拒的请求不该改配置，钟点实际变成 %d", got)
	}
}

func TestDailyPrebuildRejectsEmptyBody(t *testing.T) {
	s, _ := newDailyPrebuildTestServer(t)
	rec := httptest.NewRecorder()
	s.HandleDailyPrebuild(rec, httptest.NewRequest(http.MethodPost, "/api/recommend/daily-prebuild", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("空请求体应 400，实际 %d：%s", rec.Code, rec.Body.String())
	}
}

func TestDailyPrebuildRejectsOtherMethods(t *testing.T) {
	s, _ := newDailyPrebuildTestServer(t)
	rec := httptest.NewRecorder()
	s.HandleDailyPrebuild(rec, httptest.NewRequest(http.MethodDelete, "/api/recommend/daily-prebuild", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE 应 405，实际 %d：%s", rec.Code, rec.Body.String())
	}
}
