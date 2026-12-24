package paperboy

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/page"
)

// TestPluginDemandOnlyCandidatePages checks that a plan page that is not the
// cursor, successor, trigger target or queued page adds no plugin demand
// (issue #711).
func TestPluginDemandOnlyCandidatePages(t *testing.T) {
	s, now := testServer(t)
	cfg := s.config()
	cfg.Devices[0].Plan = "plan"
	writePage(t, s, "eins", "", "kind: image\nlayout:\n  split: row\n  ratio: 0.5\n  first: { widget: weather/current }\n  second: { widget: paperboy/blank }\n")
	writePage(t, s, "zwei", "", "kind: image\nlayout: {widget: rss/feed}\n")
	writePage(t, s, "alarm", "", "kind: image\nlayout: {widget: armory/character}\n")
	writePlan(t, s, "plan", `pages: [eins, zwei, {page: alarm, visible: never}]
triggers:
  - when: { value: weekday, is: [mon] }
    page: alarm
`)
	key := cfg.Devices[0].stateKey()
	s.state[key] = &deviceState{LastSeen: *now, LastRefresh: 1800, PageName: "eins"}

	demand := s.pluginDemand()
	if _, ok := demand["weather"]; !ok {
		t.Fatalf("the current page plugin is missing: %v", demand)
	}
	if _, ok := demand["rss"]; ok {
		t.Fatalf("an unshown page adds plugin demand: %v", demand)
	}
	if _, ok := demand["armory"]; !ok {
		t.Fatalf("a trigger target plugin is missing: %v", demand)
	}

	// A successor under on_refresh: cycle adds the next page's plugin.
	writePlan(t, s, "plan", "pages: [eins, zwei]\non_refresh: cycle\n")
	if demand := s.pluginDemand(); demand["rss"].IsZero() {
		t.Fatalf("the cycle successor adds no plugin demand: %v", demand)
	}

	// A queued page adds its plugin while the request is valid.
	writePlan(t, s, "plan", "pages: [eins, zwei]\n")
	s.state[key].PendingPage = &queuedPage{Name: "zwei", At: *now, Until: now.Add(time.Hour)}
	if demand := s.pluginDemand(); demand["rss"].IsZero() {
		t.Fatalf("a queued page adds no plugin demand: %v", demand)
	}
}

// warmKeyFor computes the cache warm key of one page position for the first
// device of s.
func warmKeyFor(t *testing.T, s *Server, name string, pos pagePosition) string {
	t.Helper()
	cfg := s.config()
	d := &cfg.Devices[0]
	tmpl, err := s.pages.get(cfg.Pages, name, d.Profile)
	if err != nil {
		t.Fatal(err)
	}
	prof := cfg.Profiles[d.Profile]
	display := s.displayFor(cfg, prof, d)
	pctx := page.Context{Page: pos.index + 1, Pages: pos.count}
	return warmPageKey(cfg, d.Profile, name, tmpl.PageInfo(display, pctx), nil)
}

// TestWarmCacheSelectsPredictableTriggerPages checks that the warm pass warms
// the page of a trigger that matches at the expected contact and leaves an
// unrelated hidden trigger page cold (issue #711).
func TestWarmCacheSelectsPredictableTriggerPages(t *testing.T) {
	run := func(weekday string) map[string]time.Time {
		s, now := planServer(t, `pages: [eins, {page: alarm, visible: never}]
triggers:
  - when: { value: weekday, is: [`+weekday+`] }
    page: alarm
`)
		planDevice(t, s)
		key := s.config().Devices[0].stateKey()
		s.state[key].LastSeen = now.Add(-(600 - 10) * time.Second)
		s.state[key].LastRefresh = 600
		s.state[key].PageName = "eins"
		s.warmCache(context.Background())
		return s.warmPageDemand()
	}
	// 2026-10-21 is a Wednesday: the trigger matches and alarm is warmed.
	wed := run("wed")
	key := warmKeyFor(t, mustPlanServer(t, `pages: [eins, {page: alarm, visible: never}]
triggers:
  - when: { value: weekday, is: [wed] }
    page: alarm
`), "alarm", pagePosition{index: 1, count: 2})
	if _, ok := wed[key]; !ok {
		t.Fatalf("matching trigger page was not warmed: %v", wed)
	}
	// Monday does not match: the plain cursor page is warmed and alarm stays cold.
	mon := run("mon")
	keyEins := warmKeyFor(t, mustPlanServer(t, `pages: [eins, {page: alarm, visible: never}]
triggers:
  - when: { value: weekday, is: [mon] }
    page: alarm
`), "eins", pagePosition{index: 0, count: 1})
	if _, ok := mon[keyEins]; !ok {
		t.Fatalf("the cursor page was not warmed: %v", mon)
	}
	alarmKey := warmKeyFor(t, mustPlanServer(t, `pages: [eins, {page: alarm, visible: never}]
triggers:
  - when: { value: weekday, is: [mon] }
    page: alarm
`), "alarm", pagePosition{index: 1, count: 2})
	if _, ok := mon[alarmKey]; ok {
		t.Fatalf("a non-matching trigger page was warmed: %v", mon)
	}
}

// mustPlanServer builds the same plan fixture to compute warm keys.
func mustPlanServer(t *testing.T, planYAML string) *Server {
	t.Helper()
	s, _ := planServer(t, planYAML)
	return s
}

// TestWarmCacheSeedsNextPageBeforeContact checks the integration path: the
// warm pass starts the plugin and fills the widget cache for the cycle
// successor, then the sync at the contact takes it from the cache.
func TestWarmCacheSeedsNextPageBeforeContact(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "eins.yaml"),
		"kind: image\nlayout: {widget: test/area}\n")
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "zwei.yaml"),
		"kind: image\nlayout: {widget: test/area}\n")
	writePageFile(t, filepath.Join(dir, configDirName, plansDirName, "zimmer.yaml"),
		"pages: [eins, zwei]\non_refresh: cycle\n")
	installTestPlugin(t, dir, "test")
	writeConfig(t, dir, fmt.Sprintf(timezoneConfig, "UTC"))
	writePluginConfig(t, dir, "test", "env: { PAPERBOY_TEST_PLUGIN: \"1\" }\nconfig: { black: true, secret: \"${PAPERBOY_TEST_SECRET}\" }\n")
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	writeDeviceFile(t, dir, "flur", planDeviceFile)
	s := configServer(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.widgets.Start(ctx)
	dev := planDevice(t, s)
	now := s.now()
	key := s.config().Devices[0].stateKey()
	s.mu.Lock()
	st := s.state[key]
	st.LastSeen = now.Add(-500 * time.Millisecond)
	st.LastRefresh = 1
	st.PageName = "eins"
	s.mu.Unlock()
	_ = dev

	s.warmCache(context.Background())
	warm := s.warmPageDemand()
	wantKey := warmKeyFor(t, s, "zwei", pagePosition{index: 1, count: 2})
	if _, ok := warm[wantKey]; !ok {
		t.Fatalf("next page was not warmed: %v", warm)
	}
	rows, cache := s.widgets.Stats(now)
	if len(rows) != 2 || rows[0].CacheEntries != 0 || rows[1].CacheEntries != 1 || cache.CreatedRequest != 1 {
		t.Fatalf("warm pass did not seed the cache: %+v %+v", rows, cache)
	}

	contact := now.Add(500 * time.Millisecond)
	s.now = func() time.Time { return contact }
	out := displayPage(t, s, dev)
	if got := pagePath(out); !strings.Contains(got, "/zwei/") {
		t.Fatalf("sync did not serve the warmed next page: %q", got)
	}
	_, cache = s.widgets.Stats(contact)
	if cache.Hits != 1 {
		t.Fatalf("sync missed the warmed widget cache: %+v", cache)
	}
}

// TestWarmCacheUsesLastKnownPluginValueTrigger checks that a trigger over a
// plugin enum warms its page when the last known value matches and leaves it
// cold when it does not (issue #711).
func TestWarmCacheUsesLastKnownPluginValueTrigger(t *testing.T) {
	run := func(value string) map[string]time.Time {
		s, now := planServer(t, `pages: [eins, {page: alarm, visible: never}]
triggers:
  - when: { value: fake/state, is: [low] }
    page: alarm
`)
		withTriggerValue(t, s, value)
		planDevice(t, s)
		key := s.config().Devices[0].stateKey()
		s.state[key].LastSeen = now.Add(-(600 - 10) * time.Second)
		s.state[key].LastRefresh = 600
		s.state[key].PageName = "eins"
		s.warmCache(context.Background())
		return s.warmPageDemand()
	}
	low := run("low")
	key := warmKeyFor(t, mustPlanServer(t, `pages: [eins, {page: alarm, visible: never}]
triggers:
  - when: { value: fake/state, is: [low] }
    page: alarm
`), "alarm", pagePosition{index: 1, count: 2})
	if _, ok := low[key]; !ok {
		t.Fatalf("matching plugin value trigger was not warmed: %v", low)
	}
	normal := run("normal")
	if _, ok := normal[key]; ok {
		t.Fatalf("non-matching plugin value trigger was warmed: %v", normal)
	}
}

// TestWarmDemandDropsRemovedCells checks that the warm pass publishes the cell
// keys of the current page layout and drops a cell removed by an edit
// (issue #852).
func TestWarmDemandDropsRemovedCells(t *testing.T) {
	s, now := planServer(t, "pages: [eins]\nrefresh: 10m\n")
	writePage(t, s, "eins", "", "kind: image\nlayout:\n  split: row\n  ratio: 0.5\n  first: { widget: weather/current }\n  second: { widget: rss/feed }\n")
	planDevice(t, s)
	key := s.config().Devices[0].stateKey()
	s.mu.Lock()
	s.state[key].LastSeen = now.Add(-(600 - 10) * time.Second)
	s.state[key].LastRefresh = 600
	s.state[key].PageName = "eins"
	s.mu.Unlock()
	s.warmCache(context.Background())
	pageKey := warmKeyFor(t, s, "eins", pagePosition{index: 0, count: 1})
	before := s.warmPageCells()[pageKey]
	if len(before) != 2 {
		t.Fatalf("warm cells before the edit: %v", before)
	}
	writePage(t, s, "eins", "", "kind: image\nlayout:\n  split: row\n  ratio: 0.5\n  first: { widget: weather/current }\n  second: { widget: paperboy/blank }\n")
	s.warmCache(context.Background())
	after := s.warmPageCells()[pageKey]
	if len(after) != 1 {
		t.Fatalf("warm cells after removing one cell: %v", after)
	}
	for k := range after {
		if !before[k] {
			t.Fatalf("unexpected cell key after the edit: %q", k)
		}
	}
}
