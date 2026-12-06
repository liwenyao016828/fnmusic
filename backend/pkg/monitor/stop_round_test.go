package monitor

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleStopKeepsSubscriptionEnabled(t *testing.T) {
	store := NewStore(t.TempDir())
	mon := &Monitor{ID: "m1", Name: "可停止本轮", Kind: KindPlaylist, Enabled: true}
	if _, err := store.CreateMonitor(mon); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(store, nil)
	h.mu.Lock()
	h.active["m1"] = true
	h.mu.Unlock()

	rec := httptest.NewRecorder()
	h.HandleStop(rec, httptest.NewRequest(http.MethodPost, "/api/monitors/m1/stop", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stop status=%d body=%s", rec.Code, rec.Body.String())
	}
	got, ok := store.GetMonitor("m1")
	if !ok || !got.Enabled {
		t.Fatal("stop must not disable subscription")
	}
	if !h.stopRequested("m1") {
		t.Fatal("stop request was not recorded")
	}
}

func TestHandleStopRejectsIdleRound(t *testing.T) {
	store := NewStore(t.TempDir())
	mon := &Monitor{ID: "m1", Name: "空闲订阅", Kind: KindPlaylist, Enabled: true}
	if _, err := store.CreateMonitor(mon); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(store, nil)
	rec := httptest.NewRecorder()
	h.HandleStop(rec, httptest.NewRequest(http.MethodPost, "/api/monitors/m1/stop", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("idle stop status=%d body=%s", rec.Code, rec.Body.String())
	}
}
