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

// TestDeviceEditorRecentLog shows the stored log lines, newest first (ADR 0288).
func TestDeviceEditorRecentLog(t *testing.T) {
	s := editorServer(t)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"aa:bb:cc:dd:ee:01\"\n")
	s.config().Timezone = time.UTC
	key := s.config().Devices[0].stateKey()
	at := time.Date(2026, 11, 26, 20, 0, 0, 0, time.UTC)
	s.appendDeviceLog(key, []deviceLogEntry{
		{ID: 1, Level: "info", Message: "timing boot: 412 ms"},
	}, at)
	s.appendDeviceLog(key, []deviceLogEntry{
		{ID: 2, Time: time.Date(2026, 11, 26, 21, 14, 5, 0, time.UTC).Unix(), Level: "warn", Message: "image download failed"},
	}, at.Add(time.Hour))
	body := request(t, s, http.MethodGet, "/ui/devices/test", nil, nil).Body.String()
	for _, want := range []string{
		"<h3>Recent log</h3>", "image download failed", "timing boot: 412 ms",
		"2026-11-26 21:14:05", "2026-11-26 20:00:00", `class="warn"`, `class="info"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the editor lacks %q:\n%s", want, body)
		}
	}
	// The newest line comes first.
	if strings.Index(body, "image download failed") > strings.Index(body, "timing boot") {
		t.Fatalf("the log must show the newest line first:\n%s", body)
	}
}

// TestDeviceEditorHistory draws the battery curve and the wake activity next to
// the card (issue #558).
func TestDeviceEditorHistory(t *testing.T) {
	s := editorServer(t)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"aa:bb:cc:dd:ee:01\"\n")
	s.config().Timezone = time.UTC
	key := s.config().Devices[0].stateKey()
	first, second, third := 61.0, 60.0, 58.0
	start := time.Date(2026, time.October, 15, 8, 0, 0, 0, time.UTC)
	s.state[key] = &deviceState{
		BatteryHistory: []batterySample{
			{Time: start, Percent: &first, Volts: "3.90"},
			{Time: start.Add(time.Hour), Percent: &second, Volts: "3.89"},
			{Time: start.Add(2 * time.Hour), Percent: &third, Volts: "3.88"},
		},
		WakeDays: []wakeDay{
			{Day: "2026-10-15", Wakes: 2, Redraws: 1, Reasons: map[string]int{"timer": 2}},
			{Day: "2026-10-16", Wakes: 1, Reasons: map[string]int{"button": 1}},
		},
	}
	body := request(t, s, http.MethodGet, "/ui/devices/test", nil, nil).Body.String()
	for _, want := range []string{
		`<h3>Battery history</h3>`, `<polyline class="line"`, "58 %", "58–61 %",
		"<h4>Activity, last 30 days", `<a class="timeline-link" href="/ui/system/stats/devices?filter=1&amp;device=test">Devices</a>`,
		"<dt>Wakes</dt><dd>3</dd>", "<dt>Redraws</dt>",
		`<details class="activity-details">`, "<summary>Daily details</summary>",
		"timer 2", "button 1", "Thu 15 Oct", "Fri 16 Oct",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the history panel lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<summary>One year</summary>") {
		t.Fatalf("one month of data must not claim a year:\n%s", body)
	}

	// Daily averages older than the hourly month open the year chart.
	percent := 55.0
	s.state[key].BatteryDays = []batteryDay{
		{Day: "2026-08-01", Percent: &percent},
		{Day: "2026-10-16", Percent: &percent},
	}
	body = request(t, s, http.MethodGet, "/ui/devices/test", nil, nil).Body.String()
	if !strings.Contains(body, "<summary>One year</summary>") {
		t.Fatalf("the year chart is missing:\n%s", body)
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
