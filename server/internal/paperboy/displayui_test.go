package paperboy

import (
	"net/http"
	"strings"
	"testing"
)

// TestEditorDisplaysTab lists the display type files with their fields and the
// form for a new one (ADR 0071).
func TestEditorDisplaysTab(t *testing.T) {
	s := editorServer(t)
	writeDisplayFile(t, s.config().Dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\ngray_levels: 4\n")
	writeDisplayFile(t, s.config().Dir, "lcd", "kind: text\nsize: [20, 4]\ncharset: ascii\n")
	writeDisplayFile(t, s.config().Dir, "broken", "size: [\n")

	body := request(t, s, http.MethodGet, "/ui/display-types", nil, nil).Body.String()
	for _, want := range []string{
		`id="display-table"`, `<a href="/ui/display-types/small">small</a>`, ">40 × 20</td>", "125 ppi", ">4</td>",
		">20 × 4</td>", "<td data-label=\"Density\">ascii</td>", "New display type",
		"/ui/display-types/small",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("displays tab lacks %q:\n%s", want, body)
		}
	}
	if label, active := railEntry(body, "/ui/display-types"); !active || label != "Display types" {
		t.Fatalf("the rail does not mark Display types:\n%s", body)
	}
	if strings.Contains(body, "/ui/display-types/broken") {
		t.Fatalf("a file that does not parse is offered:\n%s", body)
	}
	if !strings.Contains(body, "class=\"error\"") {
		t.Fatalf("the broken file is not reported:\n%s", body)
	}
	// The other tabs do not carry the display type list.
	if other := request(t, s, http.MethodGet, "/ui/pages", nil, nil).Body.String(); strings.Contains(other, `id="display-table"`) {
		t.Fatalf("pages tab carries the display type list:\n%s", other)
	}
}

// TestDisplayEditor opens one display type file, lists what references it and
// starts a new type when there is no file yet.
func TestDisplayEditor(t *testing.T) {
	s := editorServer(t)
	writeDisplayFile(t, s.config().Dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\n")
	writePage(t, s, "solar", "", pageWithVariant)
	writePage(t, s, "solar", "hochkant", variantPage)
	writeDeviceFile(t, s.config().Dir, "flur", "display_type: small\nmac: \"AA:BB:CC:DD:EE:02\"\n")

	rec := request(t, s, http.MethodGet, "/ui/display-types/small", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("display editor: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="kind"`, `id="width"`, `id="height"`, `id="gray"`, `id="ppi"`, `id="charset"`,
		`id="text-scale"`, `id="text-scale-note"`, `id="text-scale-calculator"`, `id="text-scale-dialog"`,
		`id="text-scale-form"`, `id="text-scale-facts"`, `id="text-scale-value"`, `id="text-scale-error"`, `id="text-scale-apply"`,
		`id="row-density"`, `id="column-density"`, `Row density`, `Column density`,
		`rows per 100 base px`, `characters per 100 base px`,
		`id="ppi-calculator"`, `id="ppi-dialog"`, `id="ppi-form"`, `id="ppi-measure"`, `id="ppi-value"`, `id="ppi-result"`, `id="ppi-error"`, `id="ppi-apply"`,
		`id="min_refresh"`, `id="power"`, `<script src="/ui/display-editor.js"></script>`,
		`id="status-bar-height"`, `id="status-bar-page-indicator"`, `id="status-bar-temperature"`, `id="status-bar-humidity"`, `id="status-bar-clock"`, `id="status-bar-battery"`, `id="status-bar-preview-img"`,
		// The page names this display type: the editor links the variant.
		`href="/ui/pages/solar?display=small&amp;file=hochkant"`, `href="/ui/devices/flur"`,
		`"pages":["solar"]`,
		"<h1>Display type small</h1>",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("display editor lacks %q:\n%s", want, body)
		}
	}
	// The inline calculators are gone: a button opens each dialog (issue #632).
	for _, old := range []string{`id="use-text-scale"`, `id="use-diagonal"`, `id="use-width"`, `id="use-height"`, `class="from-panel`} {
		if strings.Contains(body, old) {
			t.Fatalf("display editor still carries the inline calculator %q", old)
		}
	}
	// The raw file left the editor: the API and the history keep the text
	// (ADR 0191).
	for _, gone := range []string{`id="yaml"`, `<h3>File</h3>`} {
		if strings.Contains(body, gone) {
			t.Fatalf("the display editor must not carry %q:\n%s", gone, body)
		}
	}

	// A new type needs &new=1; without it the page explains the missing file.
	if rec := request(t, s, http.MethodGet, "/ui/display-types/neu?new=1", nil, nil); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"new":true`) {
		t.Fatalf("new display type: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodGet, "/ui/display-types/neu", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing display type without new: %d", rec.Code)
	}
	for _, path := range []string{"/ui/display-types/Nope", "/ui/display-types/x_y"} {
		if rec := request(t, s, http.MethodGet, path, nil, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

// TestDisplayEditorScript is served from the binary and talks to the display
// type API.
func TestDisplayEditorScript(t *testing.T) {
	s := editorServer(t)
	rec := request(t, s, http.MethodGet, "/ui/display-editor.js", nil, nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("script: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, want := range []string{"/api/displays/", "PUT", "config/displays/", "Math.hypot", "25.4", "grid-cols", "suggestedGrid", "/status-bar-preview", "statusBarOut", "status-bar-preview-img", "status-bar-clock", "text-scale", "text_scale", "ppi / 72", "ppi-dialog", "text-scale-dialog", "ppi-measure", "text-scale-value", "row_density", "column_density", "row-density", "column-density"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("script lacks %q", want)
		}
	}
	// The argument fields are one script for the page editor.
	rec = request(t, s, http.MethodGet, "/ui/args.js", nil, nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("args script: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "window.pbArgs") {
		t.Fatalf("args script does not export its renderer")
	}
}
