package paperboy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// deadlineRecorder captures the write deadline a handler sets through
// http.ResponseController.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
	calls    int
}

func (w *deadlineRecorder) SetWriteDeadline(t time.Time) error {
	w.calls++
	w.deadline = t
	return nil
}

func checkDeadline(t *testing.T, w *deadlineRecorder, before time.Time, want time.Duration) {
	t.Helper()
	if w.calls == 0 || w.deadline.IsZero() {
		t.Fatalf("route did not set a write deadline (calls=%d)", w.calls)
	}
	got := w.deadline.Sub(before)
	if got < want-2*time.Second || got > want+2*time.Second {
		t.Fatalf("write deadline %v after request, want about %v", got, want)
	}
}

// TestFirmwareDownloadExtendsWriteDeadline checks that a slow OTA download is
// not cut off by the server fallback of 30 seconds.
func TestFirmwareDownloadExtendsWriteDeadline(t *testing.T) {
	s, _ := firmwareServer(t)
	before := time.Now()
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest(http.MethodGet, "/firmware/sticky-idf-v0.10.0.bin", nil)
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Body.String() != "new image" {
		t.Fatalf("firmware download: %d %q", w.Code, w.Body.String())
	}
	checkDeadline(t, w, before, streamWriteTimeout)
}

// TestPluginRouteExtendsWriteDeadline checks that a route waiting for plugins
// gets more than the default timeout. The budget covers the configured plugin
// timeout for both phases: plan values and the page render.
func TestPluginRouteExtendsWriteDeadline(t *testing.T) {
	s, _ := planServer(t, testPlan)
	s.config().Plugins = []Plugin{{Name: "slow", Timeout: Duration(45 * time.Second)}}
	dev := planDevice(t, s)
	before := time.Now()
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest(http.MethodPost, "/api/device/sync",
		strings.NewReader(`{"firmware":"0.4.0","hardware":"sticky","family":"idf","reason":"timer"}`))
	req.Header.Set("Authorization", "Bearer "+dev.key)
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("sync: %d %s", w.Code, w.Body.String())
	}
	checkDeadline(t, w, before, 2*45*time.Second+writeMargin)
}

// TestDefaultRouteKeepsServerFallback checks that a route without a plugin or
// stream keeps the server-wide WriteTimeout, without an override.
func TestDefaultRouteKeepsServerFallback(t *testing.T) {
	s, _ := testServer(t)
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/devices", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("devices: %d %s", w.Code, w.Body.String())
	}
	if w.calls != 0 {
		t.Fatalf("default route set its own deadline: %v", w.deadline)
	}
}
