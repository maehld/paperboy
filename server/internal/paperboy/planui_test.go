package paperboy

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maehld/paperboy/server/internal/plan"
)

const testEditablePlan = `pages: [solar, {page: lcd, hidden: true}]
on_refresh: cycle
refresh:
  default: 30m
  windows:
    - { from: "07:00", to: "22:00", interval: 10m }
triggers:
  - when: { value: fake/state, is: [low, urgent] }
    page: lcd
    alert: once
`

func writePlanFile(t *testing.T, s *Server, name, content string) {
	t.Helper()
	if err := os.MkdirAll(s.config().Plans, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.config().Plans, name+".yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// planEditorServer has a device on the plan "tour", an image page and a text
// page, so the editor can warn about pages that do not fit.
func planEditorServer(t *testing.T) *Server {
	t.Helper()
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithVariant)
	writePage(t, s, "solar", "hochkant", variantPage)
	writePage(t, s, "lcd", "", textVariant)
	writePlanFile(t, s, "tour", testEditablePlan)
	return s
}

// TestPlanEditor opens a plan and carries the devices, the display types and
// the pages with their fit for the script (ADR 0069).
func TestPlanEditor(t *testing.T) {
	s := planEditorServer(t)
	s.config().Devices[0].Plan = "tour"

	rec := request(t, s, http.MethodGet, "/ui/plans/tour", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan editor: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<script id="plan-data" type="application/json">`,
		`"name":"tour"`,
		`"devices":[{"id":"test","display":"small"}]`,
		`"displays":["small"]`,
		`<script src="/ui/plan-editor.js"></script>`,
		`id="pages"`, `id="triggers"`, `id="devices"`, `id="window-list"`,
		`href="/ui/pages"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("plan editor lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `id="actions"`) {
		t.Fatal("the plan editor still offers actions")
	}
	// The image page fits the image display, the text page does not.
	if !strings.Contains(body, `"name":"solar","serves":["small"]`) {
		t.Fatalf("page data missing:\n%s", body)
	}
	if !strings.Contains(body, `"fits":{"small":"page is for text displays (kind: text)"}`) {
		t.Fatalf("fit warning missing:\n%s", body)
	}

	// A plan that is not there and a name that cannot be one are explained.
	if rec := request(t, s, http.MethodGet, "/ui/plans/nope", nil, nil); rec.Code != http.StatusNotFound ||
		!strings.Contains(rec.Body.String(), "no plan") {
		t.Fatalf("missing plan: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodGet, "/ui/plans/Nope", nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid name: %d", rec.Code)
	}
}

// TestPlanEditorWithoutDevices has no fit warnings when no device uses the
// plan; the page list is still there to pick from.
func TestPlanEditorWithoutDevices(t *testing.T) {
	s := planEditorServer(t)
	body := request(t, s, http.MethodGet, "/ui/plans/tour", nil, nil).Body.String()
	if !strings.Contains(body, `"devices":[]`) || !strings.Contains(body, `"displays":[]`) {
		t.Fatalf("device list:\n%s", body)
	}
	if strings.Contains(body, `"fits"`) {
		t.Fatalf("fit warnings without devices:\n%s", body)
	}
	if !strings.Contains(body, `"name":"solar"`) || !strings.Contains(body, `"name":"lcd"`) {
		t.Fatalf("pages missing:\n%s", body)
	}
}

// TestPlanEditorScript serves the plan script from the binary.
func TestPlanEditorScript(t *testing.T) {
	s, _ := testServer(t)
	rec := request(t, s, http.MethodGet, "/ui/plan-editor.js", nil, nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("script: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, want := range []string{"/api/plans/", "/api/plugins", "PUT"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("script lacks %q", want)
		}
	}
}

// TestPlanEditorCreatesPlan opens a plan that does not exist as a new one and
// writes it with the first save (ADR 0073).
func TestPlanEditorCreatesPlan(t *testing.T) {
	s := planEditorServer(t)

	rec := request(t, s, http.MethodGet, "/ui/plans/neu?new=1", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("new plan: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"name":"neu"`) || !strings.Contains(body, `"new":true`) {
		t.Fatalf("new plan data:\n%s", body)
	}
	if !strings.Contains(body, `"devices":[]`) || !strings.Contains(body, `"displays":[]`) {
		t.Fatalf("a new plan has no devices:\n%s", body)
	}
	// The pages are there to pick from even before the plan has a device.
	if !strings.Contains(body, `"name":"solar"`) || !strings.Contains(body, `"name":"lcd"`) {
		t.Fatalf("page list missing:\n%s", body)
	}

	// The first save writes the file; a plan needs one rule with a page.
	created := plan.Plan{Pages: []plan.Page{{Name: "solar"}}}
	if rec := request(t, s, http.MethodPut, "/api/plans/neu", planSave{Plan: &created}, nil); rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(s.config().Plans, "neu.yaml")); err != nil {
		t.Fatalf("created plan: %v", err)
	}
	if rec := request(t, s, http.MethodGet, "/ui/plans/neu", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("open the created plan: %d %s", rec.Code, rec.Body)
	}
	// Without &new=1 a missing plan stays an error.
	if rec := request(t, s, http.MethodGet, "/ui/plans/neu2", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing plan without new: %d", rec.Code)
	}
}

// TestEditorOverviewPlans lists the plans next to the pages (ADR 0069).
func TestEditorOverviewPlans(t *testing.T) {
	s := planEditorServer(t)
	writePlanFile(t, s, "broken", "pages: [solar]\nnope: 1\n")

	body := request(t, s, http.MethodGet, "/ui/plans", nil, nil).Body.String()
	for _, want := range []string{
		"<h1>Plans</h1>", "/ui/plans/tour", `<a href="/ui/plans/tour">tour</a>`, "<td class=\"num\" data-label=\"Triggers\">1</td>",
		"<td class=\"name\" data-label=\"Name\">broken</td>", "yaml: unmarshal errors",
		`href="/ui/pages"`, // the way back to the pages
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("overview lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "/ui/plans/broken") {
		t.Fatalf("a broken plan is offered:\n%s", body)
	}
}

// TestPlanEditorKeepsRefreshWindowMode carries the mode of a refresh row
// through the API and writes it on save (ADR 0193).
func TestPlanEditorKeepsRefreshWindowMode(t *testing.T) {
	s := planEditorServer(t)
	writePlanFile(t, s, "tour", `
windows:
  day: { from: "07:00", to: "22:00" }
pages: [solar, lcd]
on_refresh: current
refresh:
  windows:
    - { window: day, interval: 10m, on_refresh: cycle }
`)
	var read struct {
		Hash string     `json:"hash"`
		Plan *plan.Plan `json:"plan"`
	}
	rec := request(t, s, http.MethodGet, "/api/plans/tour", nil, &read)
	if rec.Code != http.StatusOK || read.Plan == nil {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if len(read.Plan.Refresh.Windows) != 1 || read.Plan.Refresh.Windows[0].OnRefresh != plan.RefreshCycle {
		t.Fatalf("refresh mode: %+v", read.Plan.Refresh.Windows)
	}
	if !strings.Contains(rec.Body.String(), `"on_refresh":"cycle"`) {
		t.Fatalf("the API lost the refresh mode: %s", rec.Body)
	}
	if rec := request(t, s, http.MethodPut, "/api/plans/tour", planSave{Hash: read.Hash, Plan: read.Plan}, nil); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	data, err := os.ReadFile(filepath.Join(s.config().Plans, "tour.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "- {window: day, interval: 10m, on_refresh: cycle}") {
		t.Fatalf("saved plan misses the refresh mode:\n%s", data)
	}
}

// TestPlanEditorKeepsShow carries show: once through the API and writes it on
// save (ADR 0200).
func TestPlanEditorKeepsShow(t *testing.T) {
	s := planEditorServer(t)
	writePlanFile(t, s, "tour", `
pages: [solar, lcd]
triggers:
  - when: { value: dexcom/state, is: low }
    page: solar
    show: once
`)
	var read struct {
		Hash string     `json:"hash"`
		Plan *plan.Plan `json:"plan"`
	}
	rec := request(t, s, http.MethodGet, "/api/plans/tour", nil, &read)
	if rec.Code != http.StatusOK || read.Plan == nil {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if read.Plan.Triggers[0].Show != plan.ShowOnce {
		t.Fatalf("show: %+v", read.Plan.Triggers)
	}
	if !strings.Contains(rec.Body.String(), `"show":"once"`) {
		t.Fatalf("the API lost the show mode: %s", rec.Body)
	}
	if rec := request(t, s, http.MethodPut, "/api/plans/tour", planSave{Hash: read.Hash, Plan: read.Plan}, nil); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	data, err := os.ReadFile(filepath.Join(s.config().Plans, "tour.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "show: once") {
		t.Fatalf("saved plan misses the show mode:\n%s", data)
	}
}

// TestPlanEditorWarnsAboutOldKeys reads the keys that visible replaces, warns
// about them and writes the new form on the next save (ADR 0192).
func TestPlanEditorWarnsAboutOldKeys(t *testing.T) {
	s := planEditorServer(t)
	var read struct {
		Hash     string     `json:"hash"`
		Plan     *plan.Plan `json:"plan"`
		Warnings []string   `json:"warnings"`
	}
	if rec := request(t, s, http.MethodGet, "/api/plans/tour", nil, &read); rec.Code != http.StatusOK || read.Plan == nil {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if len(read.Warnings) != 2 {
		t.Fatalf("warnings: %v", read.Warnings)
	}
	for _, warning := range read.Warnings {
		if !strings.Contains(warning, "hidden") && !strings.Contains(warning, "0700-2200") {
			t.Fatalf("warning: %q", warning)
		}
	}
	// The script shows the note; the page data carries the new key already.
	view := request(t, s, http.MethodGet, "/ui/plans/tour", nil, nil).Body.String()
	if !strings.Contains(view, `id="plan-note"`) {
		t.Fatalf("plan editor lacks the note: %s", view)
	}
	if rec := request(t, s, http.MethodPut, "/api/plans/tour", planSave{Hash: read.Hash, Plan: read.Plan}, nil); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	data, err := os.ReadFile(filepath.Join(s.config().Plans, "tour.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, want := range []string{
		"windows:\n  0700-2200: {from: \"07:00\", to: \"22:00\"}\n",
		"- {window: 0700-2200, interval: 10m}",
		"{page: lcd, visible: never}",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("saved plan misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "hidden") {
		t.Fatalf("saved plan still writes hidden:\n%s", out)
	}
}
