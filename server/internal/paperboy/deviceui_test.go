package paperboy

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDeviceEditorOverview lists the device files with their display type, MAC
// and plan, and offers a new device (ADR 0070).
func TestDeviceEditorOverview(t *testing.T) {
	s := editorServer(t)
	dir := s.config().Dir
	writeDeviceFile(t, dir, "kueche", "display_type: small\nmac: \"aa:bb:cc:dd:ee:02\"\nplan: tour\n")
	writeDeviceFile(t, dir, "kaputt", "display_typ: small\n")

	body := request(t, s, http.MethodGet, "/ui/devices", nil, nil).Body.String()
	for _, want := range []string{
		"<h1>Devices</h1>", `<a href="/ui/devices/kueche">kueche</a>`, "<td data-label=\"Display type\">small</td>", "<td data-label=\"Plan\">tour</td>",
		"/ui/devices/kueche", "New device", `action="/ui/devices/new"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("overview lacks %q:\n%s", want, body)
		}
	}
	// A broken device file is listed with its error and cannot be opened.
	if !strings.Contains(body, "<td class=\"name\" data-label=\"ID\">kaputt</td>") || !strings.Contains(body, "yaml: unmarshal errors") {
		t.Fatalf("broken device not reported:\n%s", body)
	}
	if strings.Contains(body, "/ui/devices/kaputt") {
		t.Fatalf("a broken device file is offered:\n%s", body)
	}
}

// TestDeviceEditorPage opens one device and starts a new one.
func TestDeviceEditorPage(t *testing.T) {
	s := editorServer(t)
	writeDeviceFile(t, s.config().Dir, "kueche", "display_type: small\nmac: \"aa:bb:cc:dd:ee:02\"\n")
	// Other files in devices/ are ignored, like in pages and plans.
	if err := os.WriteFile(filepath.Join(s.config().DevicesDir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := request(t, s, http.MethodGet, "/ui/devices/kueche", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("device editor: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<script id="device-data" type="application/json">`, `"id":"kueche"`, `"displays":["lcd","small"]`,
		`src="/ui/device-editor.js"`, `id="mac"`, `id="plan"`, `id="panel_gray4_waveform"`,
		`id="panel_mono_waveform"`, `id="touch_wake"`, `id="motion_wake"`, `id="device-settings"`,
		// The overview card with its details and actions lives here now
		// (ADR 0189), and it polls itself.
		`class="device-card" id="device-kueche"`, `id="live"`, `hx-trigger="every 30s`,
		`<summary>Details</summary>`, `action="/api/devices/kueche/alert"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("device page lacks %q:\n%s", want, body)
		}
	}
	// The battery block and the raw file left the editor: the thresholds are
	// code profiles and the card names the state (ADR 0183, 0189).
	for _, gone := range []string{`id="warn"`, `id="links"`, `id="yaml"`} {
		if strings.Contains(body, gone) {
			t.Fatalf("the editor must not carry %q:\n%s", gone, body)
		}
	}

	// A device without a file opens as a new one, but only when asked for.
	rec = request(t, s, http.MethodGet, "/ui/devices/neu?new=1", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"new":true`) {
		t.Fatalf("new device: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), `class="device-card"`) {
		t.Fatalf("a new device has no card yet:\n%s", rec.Body)
	}
	if rec := request(t, s, http.MethodGet, "/ui/devices/neu", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing device: %d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{"/ui/devices/Nope", "/ui/devices/x_y"} {
		if rec := request(t, s, http.MethodGet, path, nil, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

// TestDeviceEditorHasNoLogOrHistory keeps the device page on its config and
// control: the recent log lives under Logs and battery history under
// Stats > Devices (issue #1028).
func TestDeviceEditorHasNoLogOrHistory(t *testing.T) {
	s := editorServer(t)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"aa:bb:cc:dd:ee:01\"\n")
	s.config().Timezone = time.UTC
	key := s.config().Devices[0].stateKey()
	s.appendDeviceLog(key, []deviceLogEntry{{ID: 1, Level: "warn", Message: "image download failed"}}, time.Date(2026, 11, 26, 20, 0, 0, 0, time.UTC))
	body := request(t, s, http.MethodGet, "/ui/devices/test", nil, nil).Body.String()
	for _, gone := range []string{"<h3>Recent log</h3>", "<h3>Battery history</h3>", "image download failed"} {
		if strings.Contains(body, gone) {
			t.Fatalf("the device page still carries %q:\n%s", gone, body)
		}
	}
	// The log is under Logs instead.
	logs := request(t, s, http.MethodGet, "/ui/system/logs?device=test", nil, nil).Body.String()
	if !strings.Contains(logs, "image download failed") {
		t.Fatalf("the logs page lacks the device log:\n%s", logs)
	}
}

// TestDeviceEditorScript is served from the binary and talks to the device API.
func TestDeviceEditorScript(t *testing.T) {
	s, _ := testServer(t)
	rec := request(t, s, http.MethodGet, "/ui/device-editor.js", nil, nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("script: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, want := range []string{"/api/devices/", "PUT", "config/devices/", "panel_invert", "panel_gray4_waveform", "touch_wake", "motion_wake"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("script lacks %q", want)
		}
	}
}
