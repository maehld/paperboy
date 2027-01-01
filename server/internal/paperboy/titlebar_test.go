package paperboy

import (
	"bytes"
	"net/http"
	"os"
	"strings"
	"testing"
)

// railOf returns the rail of a page, so a test can check the section it marks
// without depending on the rest of the document.
func railOf(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `<nav class="rail"`)
	if start < 0 {
		t.Fatalf("the page has no rail")
	}
	end := strings.Index(body[start:], "</nav>")
	if end < 0 {
		t.Fatalf("the rail is not closed")
	}
	return body[start : start+end]
}

// railLink returns the rail anchor at href, from its opening tag to its end.
func railLink(body, href string) (string, bool) {
	at := strings.Index(body, `<a href="`+href+`"`)
	if at < 0 {
		return "", false
	}
	link := body[at:]
	if end := strings.Index(link, "</a>"); end >= 0 {
		return link[:end+len("</a>")], true
	}
	return link, true
}

// railEntry returns the label of the rail entry at href and whether the rail
// marks it, which needs both the active class and aria-current. The type icon
// sits between the tags (issue #656), so a test names the entry through this
// helper instead of the raw markup.
func railEntry(body, href string) (label string, active bool) {
	link, ok := railLink(body, href)
	if !ok {
		return "", false
	}
	active = strings.Contains(link, `class="active"`) && strings.Contains(link, `aria-current="page"`)
	if end := strings.Index(link, "</a>"); end >= 0 {
		link = link[:end]
	}
	if tag := strings.Index(link, "</svg>"); tag >= 0 {
		return link[tag+len("</svg>"):], active
	}
	return link[strings.Index(link, ">")+1:], active
}

// TestOperatorPagesShareTheShell keeps the brand, the rail and the section from
// drifting apart between the pages (ADR 0152; issue 120 put the device into the
// h1, issue 382 replaced the flat header).
func TestOperatorPagesShareTheShell(t *testing.T) {
	s, _ := planServer(t, testPlan)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"AA:BB:CC:DD:EE:01\"\nplan: zimmer\n")
	writeDisplayFile(t, s.config().Dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\n")

	for _, page := range []struct{ path, href, active string }{
		{"/ui", "/ui", "Overview"},
		{"/ui/devices", "/ui/devices", "Devices"},
		{"/ui/devices/test", "/ui/devices", "Devices"},
		{"/ui/devices/test/plan", "/ui/devices", "Devices"},
		{"/ui/display-types", "/ui/display-types", "Display types"},
		{"/ui/display-types/small", "/ui/display-types", "Display types"},
		{"/ui/config", "/ui/config", "Server"},
		{"/ui/config/plugins", "/ui/config/plugins", "Plugins"},
		{"/ui/pages", "/ui/pages", "Pages"},
		{"/ui/pages/eins?display=small", "/ui/pages", "Pages"},
		{"/ui/plans", "/ui/plans", "Plans"},
		{"/ui/plans/zimmer", "/ui/plans", "Plans"},
		{"/ui/playground", "/ui/playground", "Playground"},
		{"/ui/system/plugins", "/ui/system/plugins", "Plugin binaries"},
		{"/ui/system/firmware", "/ui/system/firmware", "Firmware"},
		{"/ui/system/maintenance", "/ui/system/maintenance", "Maintenance"},
		{"/ui/system/about", "/ui/system/about", "About"},
		{"/ui/system/stats", "/ui/system/stats", "Server"},
		{"/ui/system/stats/cache", "/ui/system/stats/cache", "Cache"},
		{"/ui/system/stats/plugins", "/ui/system/stats/plugins", "Plugins"},
		{"/ui/system/stats/devices", "/ui/system/stats/devices", "Devices"},
	} {
		rec := htmlRequest(t, s, page.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", page.path, rec.Code, rec.Body)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `<a class="brand" href="/ui"><img src="/ui/logo.svg" alt="Paperboy"`) {
			t.Fatalf("%s: the brand does not link to the dashboard", page.path)
		}
		rail := railOf(t, body)
		if label, active := railEntry(rail, page.href); !active || label != page.active {
			t.Fatalf("%s: the rail does not mark %s: %s", page.path, page.active, rail)
		}
		if n := strings.Count(rail, `aria-current="page"`); n != 1 {
			t.Fatalf("%s: the rail marks %d sections", page.path, n)
		}
		// The title line belongs to the top bar, and the shell owns the only
		// main element: a page that styles its own main also restyles the
		// shell (issue 391).
		if title := strings.Index(body, `<nav class="titleline"`); title < 0 || title > strings.Index(body, `<div class="shell">`) {
			t.Fatalf("%s: the title line left the top bar", page.path)
		}
		if n := strings.Count(body, "<main"); n != 1 {
			t.Fatalf("%s: the page has %d main elements", page.path, n)
		}
	}

	// The rail groups its entries: the lists of the configuration and the
	// system tools carry a head, and no list hides behind another (ADR 0153).
	rail := railOf(t, htmlRequest(t, s, "/ui").Body.String())
	for _, want := range []string{
		`<span class="rail-head">Configuration</span>`,
		`<span class="rail-head">System</span>`,
		`href="/ui/devices"`, `href="/ui/display-types"`, `href="/ui/playground"`,
		`href="/ui/config"`, `href="/ui/config/plugins"`,
	} {
		if !strings.Contains(rail, want) {
			t.Fatalf("the rail misses %q: %s", want, rail)
		}
	}

	// Playground sits above Configuration, and About closes the rail after Stats.
	if pg, cfg := strings.Index(rail, `href="/ui/playground"`), strings.Index(rail, `<span class="rail-head">Configuration</span>`); pg < 0 || cfg < 0 || pg > cfg {
		t.Fatalf("Playground does not sit above Configuration: %s", rail)
	}
	if stats, about := strings.LastIndex(rail, `<span class="rail-head">Stats</span>`), strings.Index(rail, `href="/ui/system/about"`); about < 0 || stats < 0 || about < stats {
		t.Fatalf("About does not sit at the bottom after Stats: %s", rail)
	}

	body := htmlRequest(t, s, "/ui/devices/test/plan").Body.String()
	for _, want := range []string{
		"Plan zimmer · test · Paperboy",
		`<a href="/ui/devices/test">test</a>`,
		`<h1>Plan</h1>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("plan preview misses %q", want)
		}
	}
}

// TestRailEntriesCarryTheirTypeIcon keeps the icons of the rail whole: every
// entry shows the symbol of its type, the layout defines it and the two group
// heads carry none. The expected pair sits here, so a swap of two icons fails
// (issue #656).
func TestRailEntriesCarryTheirTypeIcon(t *testing.T) {
	layout, err := os.ReadFile("ui/layout.html")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := planServer(t, testPlan)
	rail := railOf(t, htmlRequest(t, s, "/ui").Body.String())

	want := []struct{ href, icon string }{
		{"/ui", "overview"},
		{"/ui/pages", "pages"},
		{"/ui/plans", "plans"},
		{"/ui/config", "manifest"},
		{"/ui/config/plugins", "plugins"},
		{"/ui/devices", "devices"},
		{"/ui/display-types", "display-types"},
		{"/ui/playground", "playground"},
		{"/ui/system/plugins", "binaries"},
		{"/ui/system/firmware", "firmware"},
		{"/ui/system/maintenance", "maintenance"},
		{"/ui/system/logs", "logs"},
		{"/ui/system/about", "about"},
		{"/ui/system/stats", "server"},
		{"/ui/system/stats/cache", "cache"},
		{"/ui/system/stats/plugins", "runtime"},
		{"/ui/system/stats/devices", "wake"},
	}
	for _, entry := range want {
		if !strings.Contains(string(layout), `<symbol id="i-`+entry.icon+`"`) {
			t.Fatalf("the layout defines no symbol %q", "i-"+entry.icon)
		}
		link, ok := railLink(rail, entry.href)
		if !ok {
			t.Fatalf("the rail has no entry %s: %s", entry.href, rail)
		}
		if !strings.Contains(link, `<use href="#i-`+entry.icon+`"/>`) {
			t.Fatalf("the rail entry %s does not show %q: %s", entry.href, entry.icon, link)
		}
	}
	if n := strings.Count(rail, `<a href="`); n != len(want) {
		t.Fatalf("the rail carries %d links, expected %d", n, len(want))
	}
	if n := strings.Count(rail, `<svg class="rail-icon"`); n != len(want) {
		t.Fatalf("the rail carries %d icons for %d links", n, len(want))
	}
	// The heads are labels without an entry and without an icon.
	for _, head := range []string{"Configuration", "System", "Stats"} {
		if !strings.Contains(rail, `<span class="rail-head">`+head+`</span>`) {
			t.Fatalf("the rail misses the group head %s: %s", head, rail)
		}
	}
	for _, item := range navFor("Overview") {
		if item.Head && item.Icon != "" {
			t.Fatalf("the head %s carries the icon %q", item.Label, item.Icon)
		}
		if !item.Head && item.Icon == "" {
			t.Fatalf("the rail entry %s names no icon", item.Label)
		}
	}
}

// TestListsNameThemselvesInTheTitle keeps the top bar honest: every page but
// the overview names where the operator is, and a list is the first step of its
// editors (ADR 0152).
func TestListsNameThemselvesInTheBreadcrumb(t *testing.T) {
	s, _ := planServer(t, testPlan)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"AA:BB:CC:DD:EE:01\"\nplan: zimmer\n")
	writeDisplayFile(t, s.config().Dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\n")

	for _, page := range []struct{ path, title string }{
		{"/ui", `<h1>Overview</h1>`},
		{"/ui/pages", `<h1>Pages</h1>`},
		{"/ui/plans", `<h1>Plans</h1>`},
		{"/ui/devices", `<h1>Devices</h1>`},
		{"/ui/display-types", `<h1>Display types</h1>`},
		{"/ui/config", `<h1>Server</h1>`},
		{"/ui/config/plugins", `<h1>Plugins</h1>`},
		{"/ui/playground?display=small", `<h1>Playground</h1>`},
		{"/ui/system/plugins", `<h1>Plugin binaries</h1>`},
		{"/ui/system/firmware", `<h1>Firmware</h1>`},
		{"/ui/system/maintenance", `<h1>Maintenance</h1>`},
		{"/ui/system/about", `<h1>About</h1>`},
		{"/ui/system/stats", `<h1>Server</h1>`},
		{"/ui/system/stats/cache", `<h1>Cache</h1>`},
		{"/ui/system/stats/plugins", `<h1>Plugins</h1>`},
		{"/ui/system/stats/devices", `<h1>Devices</h1>`},
	} {
		body := htmlRequest(t, s, page.path).Body.String()
		if !strings.Contains(body, `<nav class="titleline"`) {
			t.Fatalf("%s: the page has no title line", page.path)
		}
		if !strings.Contains(body, page.title) {
			t.Fatalf("%s: the title line does not end in %q", page.path, page.title)
		}
	}

}

// TestOperatorPagesLinkTheSharedStylesheet keeps the look in one place: every
// page links the tokens and /ui/ui.css instead of carrying its own colours and
// its own copy of the header and the buttons (ADR 0076, ADR 0152).
func TestOperatorPagesLinkTheSharedStylesheet(t *testing.T) {
	s, _ := planServer(t, testPlan)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"AA:BB:CC:DD:EE:01\"\nplan: zimmer\n")
	writeDisplayFile(t, s.config().Dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\n")

	const tokens = `<link rel="stylesheet" href="/ui/tokens.css">`
	const shared = `<link rel="stylesheet" href="/ui/ui.css">`
	for _, path := range []string{
		"/ui", "/ui/system/plugins", "/ui/playground", "/ui/playground",
		"/ui/pages", "/ui/pages/eins?display=small", "/ui/plans/zimmer",
		"/ui/devices/test", "/ui/display-types/small", "/ui/devices/test/plan",
		"/ui/system/stats",
	} {
		body := htmlRequest(t, s, path).Body.String()
		at := strings.Index(body, tokens)
		if at < 0 {
			t.Fatalf("%s: the tokens are not linked", path)
		}
		// The tokens define the values the stylesheet uses, so they come first.
		if css := strings.Index(body, shared); css < at {
			t.Fatalf("%s: the stylesheet is linked before the tokens", path)
		}
	}

	for _, path := range []string{"/ui/tokens.css", "/ui/ui.css"} {
		rec := htmlRequest(t, s, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/css") {
			t.Fatalf("%s: %d %q", path, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
}

// TestTitleActionsUseTheSharedStylesheet keeps the size of the title bar
// actions in ui.css: the list pages and the config pages carried their own
// `.new` and `a.button` rules, and the field rule of editor.html shrank only
// its own New button (ADR 0156).
func TestTitleActionsUseTheSharedStylesheet(t *testing.T) {
	css, err := os.ReadFile("ui/ui.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"button, a.button {",
		"button.primary, button.new {",
		".topbar .title-actions button, .topbar .title-actions a.button {",
	} {
		if !strings.Contains(string(css), want) {
			t.Fatalf("ui.css misses %q", want)
		}
	}

	entries, err := os.ReadDir("ui")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".html") {
			continue
		}
		body, err := os.ReadFile("ui/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, unwanted := range []string{"\na.button {", "\nbutton.new {"} {
			if strings.Contains(string(body), unwanted) {
				t.Fatalf("ui/%s carries its own title action style (%q)", entry.Name(), unwanted)
			}
		}
	}
}

// TestOperatorPagesCarryTheLogo keeps the brand from drifting apart: every page
// shows the lockup in the header and links the small cut as its icon, and both
// are served from copies of the design files in docs/logo (issue 149).
func TestOperatorPagesCarryTheLogo(t *testing.T) {
	s, _ := planServer(t, testPlan)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"AA:BB:CC:DD:EE:01\"\nplan: zimmer\n")
	writeDisplayFile(t, s.config().Dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\n")

	pages := []string{
		"/ui", "/ui/system/plugins", "/ui/playground",
		"/ui/pages", "/ui/pages/eins?display=small", "/ui/plans/zimmer",
		"/ui/devices/test", "/ui/display-types/small", "/ui/devices/test/plan",
		"/ui/system/stats",
	}
	for _, path := range pages {
		body := htmlRequest(t, s, path).Body.String()
		for _, want := range []string{
			`<a class="brand" href="/ui"><img src="/ui/logo.svg" alt="Paperboy"`,
			`<link rel="icon" type="image/svg+xml" href="/ui/favicon.svg">`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s misses %q", path, want)
			}
		}
	}

	// The served files are the design files: an embedded copy cannot drift.
	for _, asset := range []struct{ path, design string }{
		{"/ui/logo.svg", "../../../docs/logo/paperboy-lockup.svg"},
		{"/ui/favicon.svg", "../../../docs/logo/paperboy-small.svg"},
	} {
		rec := htmlRequest(t, s, asset.path)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" {
			t.Fatalf("%s: %d %q", asset.path, rec.Code, rec.Header().Get("Content-Type"))
		}
		design, err := os.ReadFile(asset.design)
		if err != nil {
			t.Fatalf("%s: %v", asset.design, err)
		}
		if !bytes.Equal(rec.Body.Bytes(), design) {
			t.Fatalf("%s differs from %s", asset.path, asset.design)
		}
	}
}

// TestEditorActionsShareThePattern verifies that every editor shows its object
// in the title line and Delete, Reload and Save in that order, so no editor
// drifts from the others (ADR 0076). The title line carries the way back since
// issue 397.
func TestEditorBarsShareThePattern(t *testing.T) {
	s, _ := planServer(t, testPlan)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"AA:BB:CC:DD:EE:01\"\nplan: zimmer\n")
	writeDisplayFile(t, s.config().Dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\n")

	for _, page := range []struct{ path, crumb, title string }{
		{"/ui/pages/eins?display=small", `<a href="/ui/pages">Pages</a>`, `<h1>Page eins</h1>`},
		{"/ui/plans/zimmer", `<a href="/ui/plans">Plans</a>`, `<h1>Plan zimmer</h1>`},
		{"/ui/devices/test", `<a href="/ui/devices">Devices</a>`, `<h1>Device test</h1>`},
		{"/ui/display-types/small", `<a href="/ui/display-types">Display types</a>`, `<h1>Display type small</h1>`},
	} {
		body := htmlRequest(t, s, page.path).Body.String()
		if strings.Count(body, `<nav class="titleline"`) != 1 {
			t.Fatalf("%s: expected exactly one title line", page.path)
		}
		for _, want := range []string{page.crumb, page.title} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s: the page misses %q", page.path, want)
			}
		}
		del, reload, save := strings.Index(body, `id="delete"`), strings.Index(body, `id="reload"`), strings.Index(body, `id="save"`)
		if del < 0 || reload < del || save < reload {
			t.Fatalf("%s: the actions are not in the order Delete, Reload, Save", page.path)
		}
	}

	// The widgets page has no object and no action of its own, so it has no
	// actions: its status sits in the title line (ADR 0076).
	body := htmlRequest(t, s, "/ui/playground").Body.String()
	for _, unwanted := range []string{`id="reload"`, `id="save"`, `id="delete"`} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("the widgets page grew an action (%s)", unwanted)
		}
	}
	if !strings.Contains(body, `id="status"`) {
		t.Fatal("the widgets page lost its status line")
	}
}
