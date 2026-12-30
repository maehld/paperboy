package paperboy

import (
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/stats"
	"github.com/maehld/paperboy/server/internal/widget"
)

// TestStatsPages checks the three Stats pages (ADR 0104, issue #1002): Server
// has Paperboy's own numbers, the log switch, the timings and the syncs of the
// sync the test just ran. Each page carries only its own cards and marks its
// own rail entry.
func TestStatsPages(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)

	rec := htmlRequest(t, s, "/ui/system/stats")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("stats server page: %d %v", rec.Code, rec.Header())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Paperboy <span",
		"Resident memory",
		"Logging",
		`id="log-console"`,
		`id="log-file"`,
		`action="/ui/system/log-level"`,
		"Timings",
		"Sync, whole request",
		"Syncs and polls",
		`<td class="name">test</td>`,
		`hx-get="/ui/system/stats"`,
		`hx-trigger="every 10s`,
		`id="live"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("stats server page misses %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"Widget cache", "What the plugins open", `<h2>Plugins`} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("stats server page carries %q:\n%s", unwanted, body)
		}
	}
	if label, active := railEntry(body, "/ui/system/stats"); !active || label != "Server" {
		t.Fatalf("the rail does not mark Server:\n%s", body)
	}
	if !strings.Contains(body, `<h1>Server</h1>`) {
		t.Fatalf("the title line does not name the page:\n%s", body)
	}

	// The sync was measured as a whole and per device.
	if got := s.stats.Timing("sync.total"); got.Count != 1 || got.Last <= 0 {
		t.Fatalf("sync.total = %+v", got)
	}
	if got := s.stats.Timing("sync.device:test"); got.Count != 1 {
		t.Fatalf("sync.device:test = %+v", got)
	}
	if got := s.stats.Timing("render.page"); got.Count == 0 {
		t.Fatalf("render.page was not measured: %+v", got)
	}

	// Cache has the widget cache, its age buckets and the Paperboy caches.
	rec = htmlRequest(t, s, "/ui/system/stats/cache")
	if rec.Code != 200 {
		t.Fatalf("stats cache page: %d %v", rec.Code, rec.Header())
	}
	body = rec.Body.String()
	for _, want := range []string{
		"Widget cache", "Hits", "Misses", "Created", "Expiries", "Evicted",
		"Dropped", "Age", "Paperboy caches", "Page renders", "Rendered pages",
		"Page files", `hx-get="/ui/system/stats/cache"`, `id="live"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("stats cache page misses %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"Paperboy <span", "What the plugins open", "Syncs and polls", "Logging"} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("stats cache page carries %q:\n%s", unwanted, body)
		}
	}
	if label, active := railEntry(body, "/ui/system/stats/cache"); !active || label != "Cache" {
		t.Fatalf("the rail does not mark Cache:\n%s", body)
	}
	if !strings.Contains(body, `<h1>Cache</h1>`) {
		t.Fatalf("the title line does not name the page:\n%s", body)
	}

	// Plugins has the plugin table with the built-in plugin and what the
	// plugin processes open.
	rec = htmlRequest(t, s, "/ui/system/stats/plugins")
	if rec.Code != 200 {
		t.Fatalf("stats plugins page: %d %v", rec.Code, rec.Header())
	}
	body = rec.Body.String()
	for _, want := range []string{
		`<td class="name">paperboy</td>`,
		"built-in",
		"What the plugins open",
		"Last exit",
		"Disk",
		"runs in the Paperboy process",
		`hx-get="/ui/system/stats/plugins"`, `id="live"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("stats plugins page misses %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"Widget cache", "Syncs and polls", "Logging", "Resident memory"} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("stats plugins page carries %q:\n%s", unwanted, body)
		}
	}
	if label, active := railEntry(body, "/ui/system/stats/plugins"); !active || label != "Plugins" {
		t.Fatalf("the rail does not mark the Stats Plugins entry:\n%s", body)
	}
	if label, active := railEntry(body, "/ui/config/plugins"); active || label != "Plugins" {
		t.Fatalf("the rail marks the Configuration Plugins entry too:\n%s", body)
	}
	if !strings.Contains(body, `<h1>Plugins</h1>`) {
		t.Fatalf("the title line does not name the page:\n%s", body)
	}
}

// TestPluginObservation covers the observation rows of the runtime page
// (stage 0 of issue #306): the lists are cut, the exit names its signal and the
// stderr tail travels along.
func TestPluginObservation(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	files := []string{"/a", "/b", "/c", "/d", "/e", "/f", "/g", "/h", "/i", "/j"}
	p := widget.PluginStat{
		Name: "evcc", Running: true, Proc: stats.Proc{Files: files, ReadBytes: 2048, WriteBytes: 4096},
		Stderr: []string{"one", "two"},
	}
	obs := pluginObservation(p, now)
	if obs.State != "running" || obs.Disk != "read 2.0 KiB · wrote 4.0 KiB" {
		t.Fatalf("observation: %+v", obs)
	}
	if len(obs.Files) != obsFiles || obs.FilesMore != len(files)-obsFiles {
		t.Fatalf("files = %d, more = %d", len(obs.Files), obs.FilesMore)
	}
	if obs.LastExit != "–" || obs.Note != "" {
		t.Fatalf("a running plugin without an exit: %+v", obs)
	}
	if got := strings.Join(obs.Stderr, ","); got != "one,two" {
		t.Fatalf("stderr = %q", got)
	}

	p.LastExit = &widget.ExitInfo{Code: -1, Signal: "SIGSYS", At: now.Add(-2 * time.Minute), Stderr: []string{"denied"}}
	obs = pluginObservation(p, now)
	if obs.LastExit != "SIGSYS · 2 min ago" {
		t.Fatalf("last exit = %q", obs.LastExit)
	}

	// A stopped plugin without system numbers says why the block is empty.
	p = widget.PluginStat{Name: "old", Proc: stats.Proc{}, Running: false}
	obs = pluginObservation(p, now)
	if obs.State != "stopped" || obs.Files != nil || obs.Conns != nil {
		t.Fatalf("stopped plugin: %+v", obs)
	}
}

// TestStatsPageEmptyInstance checks that an instance without devices and
// without plugins still renders the page.
func TestStatsPageEmptyInstance(t *testing.T) {
	cfg := &Config{Dir: t.TempDir(), Timezone: time.UTC,
		Profiles: map[string]Profile{"small": {Width: 40, Height: 20, PPI: 125}}}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	body := htmlRequest(t, s, "/ui/system/stats").Body.String()
	if !strings.Contains(body, "No device has synced") || !strings.Contains(body, "Nothing measured yet") {
		t.Fatalf("empty instance page:\n%s", body)
	}
	plugins := htmlRequest(t, s, "/ui/system/stats/plugins").Body.String()
	if !strings.Contains(plugins, `<td class="name">paperboy</td>`) {
		t.Fatal("the built-in plugin must be listed")
	}
	cache := htmlRequest(t, s, "/ui/system/stats/cache").Body.String()
	if !strings.Contains(cache, "Widget cache") || !strings.Contains(cache, "Paperboy caches") {
		t.Fatalf("empty instance cache page:\n%s", cache)
	}
}

// TestTotalMemoryFact checks the total memory on the Paperboy card: Paperboy
// plus the running plugin processes, and no row without a plugin figure.
func TestTotalMemoryFact(t *testing.T) {
	fact, ok := totalMemoryFact(40<<20, 80<<20)
	if !ok {
		t.Fatal("a known plugin figure must produce a total")
	}
	if fact.Label != "Including plugins" || fact.Value != "120.0 MiB" {
		t.Fatalf("total = %+v", fact)
	}
	if _, ok := totalMemoryFact(40<<20, 0); ok {
		t.Fatal("no plugin figure, no total")
	}
	if _, ok := totalMemoryFact(0, 80<<20); ok {
		t.Fatal("no Paperboy figure, no total")
	}
}

// TestStatsTextHelpers checks the units of the page: sizes, latencies and the
// age buckets.
func TestStatsTextHelpers(t *testing.T) {
	if got := bytesText(0); got != "0 B" {
		t.Fatalf("bytesText(0) = %q", got)
	}
	if got := bytesText(1536); got != "1.5 KiB" {
		t.Fatalf("bytesText(1536) = %q", got)
	}
	if got := bytesText(5 << 20); got != "5.0 MiB" {
		t.Fatalf("bytesText(5 MiB) = %q", got)
	}
	if got := latencyText(0); got != "–" {
		t.Fatalf("latencyText(0) = %q", got)
	}
	if got := latencyText(2500 * time.Microsecond); got != "2.5 ms" {
		t.Fatalf("latencyText(2.5ms) = %q", got)
	}
	if got := latencyText(1500 * time.Millisecond); got != "1.50 s" {
		t.Fatalf("latencyText(1.5s) = %q", got)
	}
	if got := spanText(90 * time.Minute); got != "90 min" {
		t.Fatalf("spanText(90m) = %q", got)
	}
	if got := percentText(3.25); got != "3.2 %" {
		t.Fatalf("percentText(3.25) = %q", got)
	}
	buckets := []widget.AgeBucket{{Within: time.Minute}, {Within: 5 * time.Minute}, {}}
	for i, want := range []string{"< 1 min", "1 min – 5 min", "≥ 5 min"} {
		if got := ageRange(i, buckets); got != want {
			t.Fatalf("ageRange(%d) = %q, want %q", i, got, want)
		}
	}
}
