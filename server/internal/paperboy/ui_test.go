package paperboy

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func htmlRequest(t *testing.T, s *Server, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// TestDashboardShowsDevices checks the operator overview: the root redirects to
// it, and every card names the plan, the rule and the page it previews.
func TestDashboardShowsDevices(t *testing.T) {
	s, _ := planServer(t, testPlan)

	rec := htmlRequest(t, s, "/")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/ui" {
		t.Fatalf("root redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = htmlRequest(t, s, "/ui")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("dashboard: %d %v", rec.Code, rec.Header())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "test") || !strings.Contains(body, "zimmer") {
		t.Fatalf("device card missing: %s", body)
	}
	if !strings.Contains(body, `hx-trigger="every 30s`) || strings.Contains(body, `http-equiv="refresh"`) {
		t.Fatal("the dashboard must poll itself instead of reloading the document (ADR 0106)")
	}
	if !strings.Contains(body, `id="live"`) || !strings.Contains(body, `id="device-test"`) {
		t.Fatal("the polled region and the device card need stable ids for the morph")
	}
	if !strings.Contains(body, `src="/ui/htmx.js"`) {
		t.Fatal("the dashboard must load the vendored script")
	}

	// The overview names its two sections: the devices and the lists below
	// them, each card with its count (ADR 0153). The device name opens the
	// device file.
	for _, want := range []string{
		`<h2 class="section">Devices</h2>`,
		`<h2 class="section">Everything else</h2>`,
		`<a href="/ui/devices/test" title="Edit the device file">test</a>`,
		`<a href="/ui/pages"><svg class="rail-icon" aria-hidden="true" focusable="false"><use href="#i-pages"/></svg><span class="label">Pages</span><span class="count">`,
		`<a href="/ui/plans"><svg class="rail-icon" aria-hidden="true" focusable="false"><use href="#i-plans"/></svg><span class="label">Plans</span><span class="count">`,
		`<a href="/ui/display-types"><svg class="rail-icon" aria-hidden="true" focusable="false"><use href="#i-display-types"/></svg><span class="label">Display types</span><span class="count">1</span></a>`,
		`<a href="/ui/config/plugins"><svg class="rail-icon" aria-hidden="true" focusable="false"><use href="#i-plugins"/></svg><span class="label">Plugins</span><span class="count">`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("overview misses %q: %s", want, body)
		}
	}

	dev := planDevice(t, s)
	percent := 61.0
	dev.req.Battery = &syncBattery{Volts: 3.74, Percent: &percent}
	displayPage(t, s, dev)
	body = htmlRequest(t, s, "/ui").Body.String()
	if want := lastImagePath("test"); !strings.Contains(body, want) {
		t.Fatalf("dashboard must show the served page through %q: %s", want, body)
	}
	// The picture keeps its URL while its pixels stay: naming the hash lets the
	// browser cache it, so a tick of the self-updating page fetches no image.
	if !strings.Contains(body, lastImagePath("test")+"?h=") {
		t.Fatalf("the served image must name its hash: %s", body)
	}
	for _, want := range []string{"zimmer", "eins", "Discharging · 61 %"} {
		if !strings.Contains(body, want) {
			t.Fatalf("dashboard misses %q: %s", want, body)
		}
	}
	// The overview card is the simple form: the preview, the plan and the
	// state. The details and the actions belong to the device editor (ADR 0189).
	for _, unwanted := range []string{`<details class="more"`, "Plan preview", `action="/api/devices/test/alert"`} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("the overview card must not carry %q: %s", unwanted, body)
		}
	}

	// The device editor renders the same card with its details and its actions.
	body = htmlRequest(t, s, "/ui/devices/test").Body.String()
	for _, want := range []string{"every 5 min · next in 5 min", "3.74 V · 61 %", `small <span class="muted">(sticky)</span>`,
		`<details class="more" id="details-test">`, "<summary>Details</summary>",
		"<dt>Family</dt><dd>esphome</dd>",
		`<a href="/ui/devices/test/plan">Plan preview</a>`, `action="/api/devices/test/alert"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("device card misses %q: %s", want, body)
		}
	}
	if strings.Contains(body, "reported by firmware") {
		t.Fatalf("the power origin must not be shown: %s", body)
	}
	// The plan view and the virtual display are actions at the foot of the card
	// rather than links inside the plan row (ADR 0054, ADR 0091).
	for _, want := range []string{
		`<a href="/ui/devices/test/plan">Plan preview</a>`,
		`<a href="/ui/virtual?display=small&amp;plan=zimmer">Virtual display</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("device card misses the action %q: %s", want, body)
		}
	}

	// A render error is shown as text, never as markup.
	s.mu.Lock()
	s.state["AABBCCDDEE01"].LastError = `<b>boom</b>`
	s.mu.Unlock()
	body = htmlRequest(t, s, "/ui").Body.String()
	if !strings.Contains(body, "&lt;b&gt;boom&lt;/b&gt;") || strings.Contains(body, "<b>boom</b>") {
		t.Fatalf("error not escaped: %s", body)
	}

	if rec := htmlRequest(t, s, "/unknown"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path: %d", rec.Code)
	}
}

// TestDeviceCardShowsFirmwareFamily checks the Details row of the device card
// against the family the device reported (ADR 0232): idf in this case.
func TestDeviceCardShowsFirmwareFamily(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	dev.req.Family = firmwareFamilyIDF
	displayPage(t, s, dev)
	body := htmlRequest(t, s, "/ui/devices/test").Body.String()
	if !strings.Contains(body, "<dt>Family</dt><dd>idf</dd>") {
		t.Fatalf("device card misses the reported family: %s", body)
	}
}

// TestOverviewCounts keeps the counts of the overview in step with the lists:
// a page with two variants counts once, a plan that does not parse counts like
// the list shows it, and files the lists skip stay out (ADR 0153).
func TestOverviewCounts(t *testing.T) {
	dir := t.TempDir()
	pages := filepath.Join(dir, configDirName, pagesDirName)
	for _, name := range []string{"eins.yaml", "eins.quer.yaml", "eins.hoch.yaml", "zwei.yaml", "not readme.txt"} {
		writePageFile(t, filepath.Join(pages, name), textPage("eins"))
	}
	if n, err := pageCount(pages); err != nil || n != 2 {
		t.Fatalf("pageCount = %d, %v; want 2", n, err)
	}
	plans := filepath.Join(dir, configDirName, plansDirName)
	writePageFile(t, filepath.Join(plans, "gut.yaml"), testPlan)
	writePageFile(t, filepath.Join(plans, "kaputt.yaml"), "pages: [")
	writePageFile(t, filepath.Join(plans, "notes.txt"), "x")
	if n, err := planCount(plans); err != nil || n != 2 {
		t.Fatalf("planCount = %d, %v; want 2", n, err)
	}
	// A missing directory is empty, not an error: a new instance has no pages.
	if n, err := pageCount(filepath.Join(dir, "nope")); err != nil || n != 0 {
		t.Fatalf("pageCount of a missing directory = %d, %v; want 0", n, err)
	}
}

// TestDashboardAfterRestart checks that a stored hash without its rendered
// image never becomes a dead link: a page shows through its preview, a notice
// as a placeholder.
func TestDashboardAfterRestart(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	served := pagePath(displayPage(t, s, dev))

	s.mu.Lock()
	s.rendered = map[string]*renderedPage{}
	s.renderedHash = map[string]*renderedPage{}
	s.hints = map[string]hintPage{}
	s.mu.Unlock()
	for _, d := range s.deviceInfos() {
		if d.LastPageURL != "" {
			t.Fatalf("dead image URL after restart: %q", d.LastPageURL)
		}
	}
	body := htmlRequest(t, s, "/ui").Body.String()
	if strings.Contains(body, served) || !strings.Contains(body, `src="/api/preview/small/eins?device=test"`) {
		t.Fatalf("page must fall back to the preview of its device: %s", body)
	}

	s.mu.Lock()
	s.state["AABBCCDDEE01"].LastPageKind = "notice"
	s.state["AABBCCDDEE01"].LastPage = ""
	s.mu.Unlock()
	body = htmlRequest(t, s, "/ui").Body.String()
	if strings.Contains(body, "/hints/") || !strings.Contains(body, "waiting for the next sync") {
		t.Fatalf("notice must become a placeholder: %s", body)
	}
}

func TestDashboardPower(t *testing.T) {
	percent, lowPercent, charging, idle, discharging := 50.0, 12.0, 568.0, 0.0, -57.0
	for _, c := range []struct {
		name    string
		power   string
		st      deviceState
		want    string
		details string
	}{
		{"charging", powerMains, deviceState{BatteryVoltage: "3.83", BatteryPercent: &percent, BatteryMA: &charging},
			"Charging · 50 %", "3.83 V · 50 % · +568 mA"},
		{"connected without gauge", powerMains, deviceState{}, "Connected", ""},
		{"idle on mains", powerMains, deviceState{BatteryVoltage: "3.85", BatteryPercent: &percent, BatteryMA: &idle},
			"Connected · 50 %", "3.85 V · 50 % · 0 mA"},
		{"on battery", powerBattery, deviceState{BatteryVoltage: "3.63", BatteryPercent: &percent, BatteryMA: &discharging},
			"Discharging · 50 %", "3.63 V · 50 % · -57 mA"},
		{"voltage without a gauge", powerBattery, deviceState{BatteryVoltage: "4.03"},
			"Discharging · 4.03 V", "4.03 V"},
		{"draining on mains", powerMains, deviceState{BatteryVoltage: "3.62", BatteryPercent: &percent, BatteryMA: &discharging},
			"Discharging · 50 %", "3.62 V · 50 % · -57 mA"},
		{"low battery", powerBattery, deviceState{BatteryVoltage: "3.40", BatteryPercent: &lowPercent, BatteryLevel: batteryWarn},
			"Discharging · 12 % · low", "3.40 V · 12 %"},
	} {
		if got := powerText(c.power, c.st); got != c.want {
			t.Errorf("%s: power %q, want %q", c.name, got, c.want)
		}
		if got := batteryText(c.st); got != c.details {
			t.Errorf("%s: details %q, want %q", c.name, got, c.details)
		}
	}
}

// TestDashboardBatteryBadge checks the header badge of a weak battery and the
// error border of a critical card (ADR 0202). The power row keeps its own
// suffix.
func TestDashboardBatteryBadge(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	percent := 12.0
	s.mu.Lock()
	st := s.state["AABBCCDDEE01"]
	st.BatteryVoltage = "3.40"
	st.BatteryPercent = &percent
	st.BatteryLevel = batteryWarn
	s.mu.Unlock()

	body := htmlRequest(t, s, "/ui").Body.String()
	for _, want := range []string{
		`<span class="badges">`,
		`<span class="badge ok">ok</span>`,
		`<span class="badge warn">battery low</span>`,
		`Discharging · 12 % · low`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the low battery card misses %q: %s", want, body)
		}
	}
	if strings.Contains(body, "battery-critical") || strings.Contains(body, "battery critical") {
		t.Fatalf("a warning must not read as critical: %s", body)
	}

	s.mu.Lock()
	percent = 8
	st.BatteryPercent = &percent
	st.BatteryLevel = batteryCritical
	s.mu.Unlock()
	body = htmlRequest(t, s, "/ui").Body.String()
	for _, want := range []string{
		`<section class="device-card battery-critical" id="device-test">`,
		`<span class="badge critical">battery critical</span>`,
		`Discharging · 8 % · critical`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the critical card misses %q: %s", want, body)
		}
	}
}

// TestRefreshText keeps the interval and the sleep apart (ADR 0129): the
// dashboard names the plan's interval but the next sync from the reported
// sleep, which is the rest of the clock grid.
func TestRefreshText(t *testing.T) {
	now := time.Date(2026, time.November, 17, 8, 6, 0, 0, time.UTC)
	for _, c := range []struct {
		name    string
		st      deviceState
		polling bool
		want    string
	}{
		{"aligned sleep", deviceState{LastPageTime: now, LastRefresh: 240, LastInterval: 600},
			false, "every 10 min · next in 4 min"},
		{"due", deviceState{LastPageTime: now.Add(-time.Minute), LastRefresh: 30, LastInterval: 60},
			false, "every 1 min · due now"},
		{"state without an interval", deviceState{LastPageTime: now, LastRefresh: 240},
			false, "next in 4 min"},
		{"seconds", deviceState{LastPageTime: now, LastRefresh: 30, LastInterval: 30},
			false, "every 30 s · next in 30 s"},
		{"hours", deviceState{LastPageTime: now, LastRefresh: 3900, LastInterval: 7200},
			false, "every 2 h · next in 1 h 5 min"},
		{"text display polls", deviceState{LastRefresh: 2, LastInterval: 2},
			true, "polling every 2 s"},
		{"unknown", deviceState{}, false, ""},
	} {
		if got := refreshText(c.st, now, c.polling); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestUIServesHTMX checks the one piece of foreign code the operator UI ships
// (ADR 0106): the binary embeds it, serves it as JavaScript behind the password
// and revalidates it, so an upgrade cannot be served from the browser cache.
func TestUIServesHTMX(t *testing.T) {
	s, _ := planServer(t, testPlan)
	rec := htmlRequest(t, s, "/ui/htmx.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("htmx: %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/javascript") {
		t.Fatalf("content type %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("cache control %q", got)
	}
	body := rec.Body.String()
	if len(body) < 20000 || !strings.Contains(body, "htmx") {
		t.Fatalf("script looks wrong: %d bytes", len(body))
	}

	// A password-protected instance serves it to the page's own requests: the
	// browser sends the credentials it signed in with for a subresource.
	locked := testServerWithPassword(t, "geheim")
	req := httptest.NewRequest(http.MethodGet, "/ui/htmx.js", nil)
	req.SetBasicAuth("", "geheim")
	rec = httptest.NewRecorder()
	locked.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("htmx behind the password: %d", rec.Code)
	}
}
