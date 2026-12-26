package paperboy

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/maehld/paperboy/server/internal/page"
)

// TestEditorOverview lists one row per page with its kind, layout and title.
func TestEditorOverview(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithLayout)
	s.warmExposePreviews(context.Background())

	rec := request(t, s, http.MethodGet, "/ui/pages", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<div class="view-switch" role="group" aria-label="Pages view">`,
		`href="/ui/pages?view=cards" data-page-view="cards" title="Cards" aria-label="Cards" class="active" aria-current="true"`,
		`href="/ui/pages?view=list" data-page-view="list" title="List" aria-label="List"`,
		`<div class="page-cards" id="page-cards">`,
		`<a class="page-card" href="/ui/pages/solar?display=small">`,
		`<img class="page-thumb" src="/ui/previews/small/solar" alt="" loading="lazy">`,
		`<span class="page-name">solar</span>`,
		`<span class="page-meta">image · 2 cells</span>`,
		`<span class="page-title">Solar</span>`,
		"New page",
		`data-dialog="new-page"`, `id="new-page"`, `action="/ui/pages/new"`,
		`<select name="kind" id="new-kind">`, `<option value="text">text</option>`,
		`<label id="new-grid-label">Character grid <select name="display" id="new-grid">`,
		`20×4 (lcd)`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("overview lacks %q:\n%s", want, body)
		}
	}
	if label, active := railEntry(body, "/ui/pages"); !active || label != "Pages" {
		t.Fatalf("the rail does not mark Pages:\n%s", body)
	}
	for href, want := range map[string]string{"/ui/plans": "Plans", "/ui/devices": "Devices"} {
		if label, _ := railEntry(body, href); label != want {
			t.Fatalf("the rail names %s as %q:\n%s", want, label, body)
		}
	}
	for _, unwanted := range []string{"Display type:", "data-delete=", ">Variants<", "shared page", "Variants"} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("the pages tab still carries %q:\n%s", unwanted, body)
		}
	}
	if strings.Contains(body, "A plan is <code>plans/") {
		t.Fatalf("the pages tab carries the plan list:\n%s", body)
	}

	// A broken file is listed with its error.
	writePage(t, s, "broken", "", "kind: image\nnope: 1\n")
	body = request(t, s, http.MethodGet, "/ui/pages", nil, nil).Body.String()
	if !strings.Contains(body, `config/pages/broken.yaml: yaml: unmarshal errors`) {
		t.Fatalf("overview lacks the broken page error:\n%s", body)
	}
}

// TestEditorTextRows opens a text page with rows: the editor gets the rows,
// the list counts them and the no-JS view renders their fields (ADR 0111).
func TestEditorTextRows(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "werte", "", textVariant)

	var doc editorPage
	if rec := request(t, s, http.MethodGet, "/api/pages/werte", nil, &doc); rec.Code != http.StatusOK {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if doc.Template == nil || doc.Template.Kind != page.KindText || len(doc.Template.Cells) != 4 ||
		doc.Template.Cells[0].Value != "paperboy/title" || doc.Template.Cells[0].Span[0] != 20 {
		t.Fatalf("text page cells: %+v", doc.Template)
	}
	body := request(t, s, http.MethodGet, "/ui/pages/werte?display=lcd", nil, nil).Body.String()
	for _, want := range []string{
		`"kind":"text"`,
		`<noscript>`,
		`<h3>Text cells</h3>`,
		`value="paperboy/title" readonly`,
		`value="0,0" readonly`,
		`value="20×1" readonly`,
		`.cell.text`,
		`.drop-marker`,
		`Filter values…`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("text page editor lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "board-caption") {
		t.Fatal("the editor still carries a caption below the board")
	}
	s.warmExposePreviews(context.Background())
	list := request(t, s, http.MethodGet, "/ui/pages", nil, nil).Body.String()
	if !strings.Contains(list, `<span class="page-meta">text · 4 rows</span>`) || !strings.Contains(list, `<pre class="page-lcd">`) {
		t.Fatalf("the pages list does not count the rows or show the saved text preview:\n%s", list)
	}
	for _, want := range []string{"renderTextInspector", "textCellFields", "renderValuePalette",
		"placeTextAt", "pickTextValue", "pickTextLiteral", "startPaletteDrag", "startDrag",
		"cellAtPointer", "setPointerCapture", "showDropMarker", "drop-marker", "removeCell"} {
		if !strings.Contains(string(editorJS), want) {
			t.Fatalf("the editor script lacks %q", want)
		}
	}
}

// TestEditorVariants opens a page with an inline variant: the display switch
// marks the type, and a text variant shows its own cells without JavaScript
// (ADR 0264).
func TestEditorVariants(t *testing.T) {
	s := editorServer(t)
	s.config().Profiles["wide"] = Profile{Width: 80, Height: 40, PPI: 125, Levels: 4}
	writePage(t, s, "solar", "", `
title: Solar
kind: image
layout: { widget: paperboy/text }
variants:
  small:
    layout: { widget: paperboy/blank }
`)
	body := request(t, s, http.MethodGet, "/ui/pages/solar?display=small", nil, nil).Body.String()
	if !strings.Contains(body, `data-display="small" class="active">small<svg class="variant-mark"`) {
		t.Fatalf("the display switch does not mark the variant type:\n%s", body)
	}
	body = request(t, s, http.MethodGet, "/ui/pages/solar?display=wide", nil, nil).Body.String()
	if !strings.Contains(body, `data-display="wide" class="active">wide<svg class="variant-mark"`) {
		t.Fatalf("the display switch lost the base type:\n%s", body)
	}
	if !strings.Contains(body, `id="variant-toggle"`) {
		t.Fatalf("the page editor has no variant toggle:\n%s", body)
	}

	writePage(t, s, "werte", "", `
title: Werte
kind: text
cells:
  - { at: [0, 0], span: [20, 1], text: "Base text" }
variants:
  lcd:
    cells:
      - { at: [0, 0], span: [20, 1], text: "Variant text" }
`)
	body = request(t, s, http.MethodGet, "/ui/pages/werte?display=lcd", nil, nil).Body.String()
	if !strings.Contains(body, `value="Variant text" readonly`) || strings.Contains(body, `value="Base text" readonly`) {
		t.Fatalf("the no-JS text view did not show the active variant:\n%s", body)
	}
}

// TestEditorPageRows shows one row per page and opens a text page for the
// text display type.
func TestEditorPageRows(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithLayout)
	writePage(t, s, "clock", "", "title: Clock\nkind: text\ncells:\n  - { at: [0, 0], span: [20, 1], value: paperboy/title }\n  - { at: [0, 1], span: [20, 1], value: paperboy/time }\n")

	body := request(t, s, http.MethodGet, "/ui/pages", nil, nil).Body.String()
	for _, want := range []string{
		`<a class="page-card" href="/ui/pages/solar?display=small">`,
		`<a class="page-card" href="/ui/pages/clock?display=lcd">`,
		`<span class="page-meta">text · 2 rows</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("pages tab lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "data-delete=") || strings.Contains(body, "Variants") {
		t.Fatalf("the pages tab still acts on files or carries variants:\n%s", body)
	}
	if other := request(t, s, http.MethodGet, "/ui/pages?display=lcd", nil, nil).Body.String(); other != body {
		t.Fatalf("the list follows a display type from the link:\n%s", other)
	}
}

// TestEditorTabs shows one object type per sub-tab, with its own filter.
func TestEditorTabs(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", previewTemplate)
	writePlanFile(t, s, "zimmer", testPlan)
	writeDeviceFile(t, s.config().Dir, "wohnzimmer", "display_type: small\nmac: aa:bb:cc:dd:ee:02\nplan: zimmer\n")

	tab := func(name string) string {
		path := map[string]string{
			"plans":    "/ui/plans",
			"devices":  "/ui/devices",
			"displays": "/ui/display-types",
		}[name]
		if path == "" {
			path = "/ui/pages"
		}
		return request(t, s, http.MethodGet, path, nil, nil).Body.String()
	}
	plans := tab("plans")
	if !strings.Contains(plans, `id="plan-table"`) || !strings.Contains(plans, `<a href="/ui/plans/zimmer">zimmer</a>`) {
		t.Fatalf("plans tab:\n%s", plans)
	}
	if strings.Contains(plans, `id="page-table"`) {
		t.Fatalf("plans tab carries the page list:\n%s", plans)
	}
	devices := tab("devices")
	if !strings.Contains(devices, `id="device-table"`) || !strings.Contains(devices, `<a href="/ui/devices/wohnzimmer">wohnzimmer</a>`) ||
		!strings.Contains(devices, "New device") || !strings.Contains(devices, `data-dialog="new-device"`) {
		t.Fatalf("devices tab:\n%s", devices)
	}
	// An unknown tab falls back to the pages.
	if body := tab("nope"); !strings.Contains(body, `id="page-cards"`) {
		t.Fatalf("unknown tab:\n%s", body)
	}
}

// TestEditorDeleteWarnings keeps the reference warnings in the editors (ADR
// 0073) and keeps the list a list of links (ADR 0084).
func TestEditorDeleteWarnings(t *testing.T) {
	s := planEditorServer(t)
	s.config().Devices[0].Plan = "tour"

	plans := request(t, s, http.MethodGet, "/ui/plans", nil, nil).Body.String()
	for _, want := range []string{
		"New plan", `action="/ui/plans/new"`,
		`class="rowlink" data-href="/ui/plans/tour"`,
	} {
		if !strings.Contains(plans, want) {
			t.Fatalf("plans tab lacks %q:\n%s", want, plans)
		}
	}
	if strings.Contains(plans, "data-delete=") || strings.Contains(plans, "data-rename=") {
		t.Fatalf("the plans tab acts on files:\n%s", plans)
	}
	body := request(t, s, http.MethodGet, "/ui/pages?display=small&view=list", nil, nil).Body.String()
	if !strings.Contains(body, `class="rowlink" data-href="/ui/pages/solar?display=small"`) {
		t.Fatalf("pages tab lacks the row link:\n%s", body)
	}

	// The page editor knows the plans that name its page and the plan editor
	// its devices.
	page := request(t, s, http.MethodGet, "/ui/pages/solar?display=small", nil, nil).Body.String()
	if !strings.Contains(page, `"usedBy":["tour"]`) {
		t.Fatalf("page editor warning:\n%s", page)
	}
	plan := request(t, s, http.MethodGet, "/ui/plans/tour", nil, nil).Body.String()
	if !strings.Contains(plan, `"devices":[{"id":"test","display":"small"}]`) {
		t.Fatalf("plan editor devices:\n%s", plan)
	}
	display := request(t, s, http.MethodGet, "/ui/display-types/small?new=1", nil, nil).Body.String()
	if !strings.Contains(display, `id="delete"`) {
		t.Fatalf("display editor warning:\n%s", display)
	}
}

// TestEditorPage opens one page file with a preview display type and starts a
// new page from the type (ADR 0110).
func TestEditorPage(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithLayout)

	rec := request(t, s, http.MethodGet, "/ui/pages/solar?display=small", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor page: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"name":"solar","display":"small","kind":"image","width":40,"height":20,"text_scale":1,"new":false,"page_hash":`,
		`"page_exists":true`,
		`"displays":[{"name":"lcd","kind":"text","width":20,"height":4,"scroll_step":300},{"name":"small","kind":"image","width":40,"height":20,"text_scale":1}]`,
		`"rename":{"url":"/api/pages/solar/rename"}`,
		`<script src="/ui/editor.js"></script>`, `<script src="/ui/args.js"></script>`, `id="board"`, `id="palette"`, `id="palette-filter"`, `id="layout-card"`, `id="inspector"`,
		`id="show-cells" class="icon-button"`, `aria-pressed="true"`, `id="i-cells"`, `id="render-hint"`, `id="preview-error"`, `id="undo"`, `id="redo"`,
		`class="icon-button" title="Undo (Ctrl+Z)" aria-label="Undo"`, `id="i-split-row"`, `id="i-split-column"`,
		`id="show-status-bar"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("editor page lacks %q:\n%s", want, body)
		}
	}
	// The board carries the display type switch for the page's kind; it has no
	// coverage table with an action per row (ADR 0110, 0262).
	for _, want := range []string{`id="display-switch"`, `data-display="small"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("the page editor lacks %q:\n%s", want, body)
		}
	}
	// The status bar belongs to the display type; the page editor only shows
	// whether the page shows it (ADR 0168).
	for _, unwanted := range []string{"data-display=\"lcd\"", `id="file-toggle"`, `id="specialize"`, "Save as ", "data-variant=", `id="status-bar-height"`, `id="header-add"`, `id="header-remove"`, `id="header-save"`, `id="header-add-part"`} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("the page editor still carries %q:\n%s", unwanted, body)
		}
	}
	// The board carries the preview itself, so the page editor has no separate
	// preview panel (ADR 0074); the widgets page keeps it.
	if strings.Contains(body, `id="preview-img"`) {
		t.Fatalf("the page editor still has a preview panel:\n%s", body)
	}

	// A new page starts with the kind and the character grid of the display
	// type, and its state names the page file the first save writes.
	body = request(t, s, http.MethodGet, "/ui/pages/neu?display=lcd&new=1", nil, nil).Body.String()
	if !strings.Contains(body, `"name":"neu","display":"lcd","kind":"text","width":20,"height":4,"text_scale":0,"new":true`) {
		t.Fatalf("new text page:\n%s", body)
	}

	// A display type of the other kind falls back to one that fits the page.
	rec = request(t, s, http.MethodGet, "/ui/pages/solar?display=lcd", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"display":"small"`) ||
		strings.Contains(rec.Body.String(), `data-display="lcd"`) {
		t.Fatalf("wrong display kind for an image page: %d %s", rec.Code, rec.Body)
	}

	// Without a display type the preview is one the file can render; a text
	// page opens for the text type.
	writePage(t, s, "clock", "", textVariant)
	if body := request(t, s, http.MethodGet, "/ui/pages/clock", nil, nil).Body.String(); !strings.Contains(body, `"display":"lcd"`) {
		t.Fatalf("default preview of a text page:\n%s", body)
	}

	for _, path := range []string{
		"/ui/pages/Nope?display=small", // invalid name
		"/ui/pages/solar?display=nope", // unknown display type
		"/ui/pages/x_y?display=small",
	} {
		if rec := request(t, s, http.MethodGet, path, nil, nil); rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec := request(t, s, http.MethodGet, "/ui/pages/solar?display=nope", nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown display type: %d %s", rec.Code, rec.Body)
	}
}

// TestEditorGridFromDisplayType checks the default grid of a display type
// (ADR 0128): a new page starts there, the Playground previews a cell at the
// page's grid, and the widget endpoint divides the page by it.
func TestEditorGridFromDisplayType(t *testing.T) {
	s := editorServer(t)
	s.config().Profiles["wide"] = Profile{Width: 800, Height: 480, PPI: 125, Levels: 2}

	// A new image page starts with a single cell, independent of the display
	// shape (ADR 0261).
	body := request(t, s, http.MethodGet, "/ui/pages/neu?kind=image&display=wide&new=1", nil, nil).Body.String()
	for _, want := range []string{`"kind":"image","width":800,"height":480,"text_scale":0,"new":true`} {
		if !strings.Contains(body, want) {
			t.Fatalf("new page on the wide type lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `"grid":`) || strings.Contains(body, `"reference":`) {
		t.Fatalf("a new page still carries a grid:\n%s", body)
	}
	if !strings.Contains(body, `"name":"wide","kind":"image","width":800,"height":480`) {
		t.Fatalf("the type list lacks the wide type:\n%s", body)
	}

	// A Playground link carries a pixel preview size.
	body = request(t, s, http.MethodGet, "/ui/playground?display=wide&widget=paperboy/clock&width=400&height=240", nil, nil).Body.String()
	for _, want := range []string{`"display":"wide"`, `"size":[400,240]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("the widgets page lacks %q:\n%s", want, body)
		}
	}

	// The endpoint renders the requested pixel size.
	rec := preview(t, s, "/api/widget/paperboy/clock?display=wide&width=400&height=240")
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || img.Bounds().Dx() != 400 || img.Bounds().Dy() != 240 {
		t.Fatalf("widget preview: %v %v", img.Bounds(), err)
	}
	// Without a size the preview is half the display.
	rec = preview(t, s, "/api/widget/paperboy/clock?display=wide")
	if img, err := png.Decode(bytes.NewReader(rec.Body.Bytes())); err != nil || img.Bounds().Dx() != 400 || img.Bounds().Dy() != 240 {
		t.Fatalf("default cell: %v %v", img.Bounds(), err)
	}
}

// TestDisplayStatusBarPreview renders the status bar of a display type as a draft, so
// the display type editor shows the parts before a save (ADR 0168).
func TestDisplayStatusBarPreview(t *testing.T) {
	s := editorServer(t)
	body := `{"status_bar":{"height":2,"temperature":true,"clock":"time","battery":true}}`
	rec := request(t, s, http.MethodPost, "/api/displays/small/status-bar-preview", body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status bar preview: %d %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content type: %q", ct)
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	// 2 base px at 100 % are 2 px; the strip is the panel width.
	if img.Bounds().Dx() != 40 || img.Bounds().Dy() != 2 {
		t.Fatalf("status bar is %v, want 40x2", img.Bounds())
	}
	// A status bar that leaves no room, a type without one, a missing status_bar and
	// the old free part list are refused with the answer the editor shows.
	for _, tc := range []struct {
		name, path, body string
		code             int
	}{
		{"too tall", "/api/displays/small/status-bar-preview", `{"status_bar":{"height":24}}`, http.StatusUnprocessableEntity},
		{"text type", "/api/displays/lcd/status-bar-preview", body, http.StatusBadRequest},
		{"unknown type", "/api/displays/nope/status-bar-preview", body, http.StatusNotFound},
		{"no status_bar", "/api/displays/small/status-bar-preview", `{}`, http.StatusBadRequest},
		{"old parts", "/api/displays/small/status-bar-preview", `{"status_bar":{"height":2,"parts":[{"widget":"paperboy/title","fill":true}]}}`, http.StatusBadRequest},
		{"bad clock", "/api/displays/small/status-bar-preview", `{"status_bar":{"height":2,"clock":"hourly"}}`, http.StatusBadRequest},
	} {
		if rec := request(t, s, http.MethodPost, tc.path, tc.body, nil); rec.Code != tc.code {
			t.Fatalf("%s: %d, want %d (%s)", tc.name, rec.Code, tc.code, rec.Body)
		}
	}
}

// TestEditorNewPageCreatesFromType starts a new page as exactly the page file
// with the kind the dialog asks for; a text page takes its character grid from
// a text display type (ADR 0110, issue #238).
func TestEditorNewPageCreatesFromType(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "wetter", "", otherPage)

	body := request(t, s, http.MethodGet, "/ui/pages/wetter-neu?kind=text&display=lcd&new=1", nil, nil).Body.String()
	if !strings.Contains(body, `"name":"wetter-neu","display":"lcd","kind":"text","width":20,"height":4,"text_scale":0,"new":true`) {
		t.Fatalf("new text page:\n%s", body)
	}
	body = request(t, s, http.MethodGet, "/ui/pages/wetter-neu?kind=text&new=1", nil, nil).Body.String()
	if !strings.Contains(body, `"kind":"text"`) {
		t.Fatalf("new text page without a chosen grid:\n%s", body)
	}
	body = request(t, s, http.MethodGet, "/ui/pages/wetter-bild?kind=image&display=lcd&new=1", nil, nil).Body.String()
	if !strings.Contains(body, `"name":"wetter-bild","display":"small","kind":"image","width":40,"height":20,"text_scale":1,"new":true`) {
		t.Fatalf("new image page:\n%s", body)
	}
	if rec := request(t, s, http.MethodGet, "/ui/pages/wetter-neu?kind=led&new=1", nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown kind: %d %s", rec.Code, rec.Body)
	}
	body = request(t, s, http.MethodGet, "/ui/pages/wetter-neu2?display=lcd&new=1", nil, nil).Body.String()
	if !strings.Contains(body, `"kind":"text"`) {
		t.Fatalf("new page from a display type:\n%s", body)
	}
	// A page file that exists opens as it is, &new=1 or not.
	writePage(t, s, "solar", "", pageWithLayout)
	for _, path := range []string{"/ui/pages/solar?display=small", "/ui/pages/solar?display=small&new=1"} {
		if body := request(t, s, http.MethodGet, path, nil, nil).Body.String(); !strings.Contains(body, `"new":false`) {
			t.Fatalf("%s does not open the existing file:\n%s", path, body)
		}
	}
}

// TestEditorPageWithoutDisplayTypes explains a configuration that has no
// display type instead of drawing an empty editor.
func TestEditorPageWithoutDisplayTypes(t *testing.T) {
	cfg := &Config{Dir: t.TempDir()}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if body := request(t, s, http.MethodGet, "/ui/pages", nil, nil).Body.String(); !strings.Contains(body, "No display types configured") {
		t.Fatalf("overview lacks the hint:\n%s", body)
	}
	rec := request(t, s, http.MethodGet, "/ui/pages/solar?new=1", nil, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "no display type is configured") {
		t.Fatalf("editor page: %d %s", rec.Code, rec.Body)
	}
}

// TestEditorScript is served from the binary, so the editor needs no separate
// file next to it.
func TestEditorScript(t *testing.T) {
	s, _ := testServer(t)
	rec := request(t, s, http.MethodGet, "/ui/editor.js", nil, nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("script: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, want := range []string{"/api/pages/", "/api/plugins", "/api/preview/", "previewBody()", "normalizeLayout", "pushUndo", "startDividerDrag", "renderSplitFields", "PUT", "pointerdown", "handle-xy", "firstWidget",
		"renderTextInspector", "textCellFields(box, c)", "where.className = 'muted'", "placeTextAt", "startPaletteDrag", "startWidgetDrag"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("script lacks %q", want)
		}
	}
	// The text inspector is a panel like the image one: no nested box and no
	// leftover wrapper it could return.
	for _, unwanted := range []string{"text-cell", "return wrap"} {
		if strings.Contains(rec.Body.String(), unwanted) {
			t.Fatalf("the text inspector still carries %q", unwanted)
		}
	}
}

// TestTextPreviewFont serves the vendored pixel font and names it in the
// shared stylesheet and the text board (ADR 0116).
func TestTextPreviewFont(t *testing.T) {
	s := editorServer(t)
	rec := request(t, s, http.MethodGet, "/ui/fonts/dotgothic16-latin.woff2", nil, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "font/woff2" {
		t.Fatalf("font: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if body := rec.Body.Bytes(); len(body) < 1000 || string(body[:4]) != "wOF2" {
		t.Fatalf("font body: %d bytes, not woff2", len(body))
	}
	css := request(t, s, http.MethodGet, "/ui/ui.css", nil, nil).Body.String()
	if !strings.Contains(css, `@font-face`) || !strings.Contains(css, `/ui/fonts/dotgothic16-latin.woff2`) ||
		!strings.Contains(css, `font-family: "DotGothic16"`) {
		t.Fatal("the stylesheet does not load the vendored font")
	}
	pageBody := request(t, s, http.MethodGet, "/ui/pages/solar?display=small", nil, nil).Body.String()
	if !strings.Contains(pageBody, `font-family: "DotGothic16"`) {
		t.Fatal("the board does not use the pixel font")
	}
	virtual := request(t, s, http.MethodGet, "/ui/virtual?plan=standard&display=lcd", nil, nil).Body.String()
	if !strings.Contains(virtual, `data-cols="20"`) || !strings.Contains(virtual, `#text .cell`) {
		t.Fatalf("the virtual display does not lay out one slot per character:\n%s", virtual)
	}
}

// TestEditorNavigation links the editor from the other views.
func TestEditorNavigation(t *testing.T) {
	s, _ := testServer(t)
	for _, path := range []string{"/ui", "/ui/playground?", "/ui/devices/test/plan"} {
		rec := request(t, s, http.MethodGet, path, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		if !strings.Contains(rec.Body.String(), `href="/ui/pages"`) {
			t.Fatalf("%s does not link the editor", path)
		}
	}
}
