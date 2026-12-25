package paperboy

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/plan"
)

// editorServer has an image and a text display type, for the draft preview.
func editorServer(t *testing.T) *Server {
	t.Helper()
	cfg := &Config{Dir: t.TempDir(), Profiles: map[string]Profile{
		"small": {Width: 40, Height: 20, PPI: 125, Levels: 4},
		"lcd":   {Kind: kindText, Charset: "ascii", Width: 20, Height: 4},
	}, Devices: []Device{{ID: "test", MAC: "aa:bb:cc:dd:ee:01", Profile: "small", Refresh: Duration(10 * time.Minute)}}}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.Local)
	s.now = func() time.Time { return now }
	return s
}

// request calls the API and decodes a JSON answer into out, if given.
func request(t *testing.T, s *Server, method, path string, body any, out any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	switch b := body.(type) {
	case nil:
		reader = bytes.NewReader(nil)
	case string:
		reader = bytes.NewReader([]byte(b))
	default:
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if out != nil && rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v (%s)", method, path, err, rec.Body)
		}
	}
	return rec
}

// pageWithLayout is a single-page file with a two-child split layout.
const pageWithLayout = `
title: Solar
kind: image
layout:
  split: column
  children:
    - { widget: paperboy/text, args: {text: x} }
    - { widget: paperboy/text, args: { text: "4,2 kW" } }
`

// otherPage is a single-widget page.
const otherPage = `
title: Klein
kind: image
layout:
  widget: paperboy/text
  args: { text: hochkant }
`

const textVariant = `
kind: text
cells:
  - { at: [0, 0], span: [20, 1], value: paperboy/title }
  - { at: [0, 1], span: [20, 1], value: paperboy/time, align: right }
  - { at: [0, 2], span: [20, 1], value: paperboy/date }
  - { at: [0, 3], span: [20, 1], value: paperboy/now, align: decimal }
`

func TestPagesListAndRead(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithLayout)
	writePage(t, s, "klein", "", otherPage)

	var list struct{ Pages []editorPageFile }
	if rec := request(t, s, http.MethodGet, "/api/pages", nil, &list); rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if len(list.Pages) != 2 {
		t.Fatalf("pages: %+v", list.Pages)
	}
	byName := map[string]editorPageFile{}
	for _, f := range list.Pages {
		byName[f.Name] = f
	}
	if f := byName["solar"]; f.Title != "Solar" || f.Kind != "image" || f.Layout == nil || f.Layout.LeafCount() != 2 || f.Hash == "" {
		t.Fatalf("page file: %+v", f)
	}
	if f := byName["klein"]; f.Title != "Klein" || f.Layout == nil || f.Layout.LeafCount() != 1 {
		t.Fatalf("second page: %+v", f)
	}

	var one editorPage
	if rec := request(t, s, http.MethodGet, "/api/pages/solar", nil, &one); rec.Code != http.StatusOK {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if one.Template == nil || one.Template.Title != "Solar" || one.Hash != byName["solar"].Hash {
		t.Fatalf("read page file: %+v", one)
	}
	for _, path := range []string{"/api/pages/unknown", "/api/pages/..%2Fx"} {
		if rec := request(t, s, http.MethodGet, path, nil, nil); rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}
}

func TestSavePage(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithLayout)

	var read editorPage
	request(t, s, http.MethodGet, "/api/pages/solar", nil, &read)

	edited := *read.Template
	edited.Title = "Sonne"
	rec := request(t, s, http.MethodPut, "/api/pages/solar", pageSave{Hash: read.Hash, Template: &edited}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	data, err := os.ReadFile(filepath.Join(s.config().Pages, "solar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "title: Sonne") {
		t.Fatalf("file: %s", data)
	}
	if _, err := page.Parse(bytes.NewReader(data)); err != nil {
		t.Fatalf("written page: %v", err)
	}

	// The old version is kept under state/history.
	backups, err := filepath.Glob(filepath.Join(s.config().Dir, "state", "history", "pages", "solar", "*.yaml"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups: %v %v", backups, err)
	}
	if old, err := os.ReadFile(backups[0]); err != nil || !strings.Contains(string(old), "title: Solar") {
		t.Fatalf("backup content: %s %v", old, err)
	}

	// An outdated hash is a conflict and leaves the file alone.
	if rec := request(t, s, http.MethodPut, "/api/pages/solar",
		pageSave{Hash: read.Hash, Template: &edited}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("stale hash: %d %s", rec.Code, rec.Body)
	}
	if now, _ := os.ReadFile(filepath.Join(s.config().Pages, "solar.yaml")); !bytes.Equal(now, data) {
		t.Fatal("a conflicted save changed the file")
	}

	// Invalid templates never reach the file.
	bad := *read.Template
	bad.Layout = nil
	if rec := request(t, s, http.MethodPut, "/api/pages/solar",
		pageSave{Template: &bad}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid template: %d %s", rec.Code, rec.Body)
	}
	if now, _ := os.ReadFile(filepath.Join(s.config().Pages, "solar.yaml")); !bytes.Equal(now, data) {
		t.Fatal("an invalid save changed the file")
	}
	// Unknown body fields fail instead of being dropped.
	if rec := request(t, s, http.MethodPut, "/api/pages/solar",
		`{"hash":"`+read.Hash+`","template":{"kind":"image"},"nope":1}`, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", rec.Code)
	}

	// A file that disappeared since it was read is a conflict too, so a delete
	// by hand is not undone by a stale save.
	os.Remove(filepath.Join(s.config().Pages, "solar.yaml"))
	if rec := request(t, s, http.MethodPut, "/api/pages/solar",
		pageSave{Hash: read.Hash, Template: &edited}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("removed file: %d %s", rec.Code, rec.Body)
	}
}

// TestSavePageVariantsRule enforces the configured display type rules for
// inline variants (ADR 0264).
func TestSavePageVariantsRule(t *testing.T) {
	s := editorServer(t)
	s.config().Profiles["wide"] = Profile{Width: 80, Height: 40, PPI: 125, Levels: 4}
	cfg := s.config()
	text := "base"
	small := "small"
	tmpl := &page.Template{
		Title:  "Variant",
		Kind:   page.KindImage,
		Layout: &page.LayoutNode{Widget: "paperboy/text", Args: map[string]any{"text": text}},
		Variants: map[string]*page.Variant{
			"small": {Layout: &page.LayoutNode{Widget: "paperboy/text", Args: map[string]any{"text": small}}},
		},
	}
	if rec := request(t, s, http.MethodPut, "/api/pages/variant", pageSave{Template: tmpl}, nil); rec.Code != http.StatusOK {
		t.Fatalf("save with one variant: %d %s", rec.Code, rec.Body)
	}
	resolved, err := s.pages.get(cfg.Pages, "variant", "small")
	if err != nil || resolved.Layout.Args["text"] != "small" {
		t.Fatalf("small variant not resolved: %+v %v", resolved, err)
	}
	resolved, err = s.pages.get(cfg.Pages, "variant", "wide")
	if err != nil || resolved.Layout.Args["text"] != "base" {
		t.Fatalf("wide base not resolved: %+v %v", resolved, err)
	}

	// Covering every configured image type leaves the base unreachable.
	tmpl.Variants["wide"] = &page.Variant{Layout: &page.LayoutNode{Widget: "paperboy/text", Args: map[string]any{"text": "wide"}}}
	if rec := request(t, s, http.MethodPut, "/api/pages/variant", pageSave{Template: tmpl}, nil); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "at least one display type must use the base layout") {
		t.Fatalf("all variants: %d %s", rec.Code, rec.Body)
	}

	// A variant cannot cross the page kind.
	cross := &page.Template{
		Title: "Cross", Kind: page.KindImage,
		Layout:   &page.LayoutNode{Widget: "paperboy/text"},
		Variants: map[string]*page.Variant{"lcd": {Layout: &page.LayoutNode{Widget: "paperboy/text"}}},
	}
	if rec := request(t, s, http.MethodPut, "/api/pages/cross", pageSave{Template: cross}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("image page text variant: %d %s", rec.Code, rec.Body)
	}
	textPage := &page.Template{
		Title: "Text", Kind: page.KindText,
		Cells:    []page.Cell{{At: [2]int{0, 0}, Span: [2]int{20, 1}, Text: "base"}},
		Variants: map[string]*page.Variant{"small": {Cells: []page.Cell{{At: [2]int{0, 0}, Span: [2]int{20, 1}, Text: "small"}}}},
	}
	if rec := request(t, s, http.MethodPut, "/api/pages/text-variant", pageSave{Template: textPage}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("text page image variant: %d %s", rec.Code, rec.Body)
	}
	// A text variant for the only text display type leaves no base.
	textPage.Variants = map[string]*page.Variant{"lcd": {Cells: []page.Cell{{At: [2]int{0, 0}, Span: [2]int{20, 1}, Text: "lcd"}}}}
	if rec := request(t, s, http.MethodPut, "/api/pages/text-variant", pageSave{Template: textPage}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("text page all variants: %d %s", rec.Code, rec.Body)
	}
}

// TestDraftPreviewUsesVariant checks the draft preview resolves the variant of
// the preview display type, like the runtime does (ADR 0264).
func TestDraftPreviewUsesVariant(t *testing.T) {
	s := editorServer(t)
	tmpl := map[string]any{
		"title": "Preview", "kind": "text",
		"cells": []any{map[string]any{"at": []int{0, 0}, "span": []int{20, 1}, "text": "BASE"}},
		"variants": map[string]any{
			"lcd": map[string]any{
				"cells": []any{map[string]any{"at": []int{0, 0}, "span": []int{20, 1}, "text": "VARIANT"}},
			},
		},
	}
	rec := request(t, s, http.MethodPost, "/api/preview/lcd", map[string]any{"template": tmpl}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "VARIANT") || strings.Contains(rec.Body.String(), "BASE") {
		t.Fatalf("draft preview did not use the lcd variant:\n%s", rec.Body)
	}
}

// TestSavePageCreatesAndBacksUp verifies that a new page needs no hash and
// that only the newest backups survive.
func TestSavePageCreatesAndBacksUp(t *testing.T) {
	s, _ := testServer(t)
	tmpl, err := page.Parse(strings.NewReader(previewTemplate))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.config().Pages, "neu.yaml")
	if rec := request(t, s, http.MethodPut, "/api/pages/neu", pageSave{Template: tmpl}, nil); rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("created page: %v", err)
	}
	for i := 0; i < historyRetention+3; i++ {
		tmpl.Title = strings.Repeat("x", i+1)
		if rec := request(t, s, http.MethodPut, "/api/pages/neu", pageSave{Template: tmpl}, nil); rec.Code != http.StatusOK {
			t.Fatalf("save %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	backups, err := filepath.Glob(filepath.Join(s.config().Dir, "state", "history", "pages", "neu", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != historyRetention {
		t.Fatalf("backups: %d, want %d", len(backups), historyRetention)
	}
}

func TestPlansListReadAndSave(t *testing.T) {
	s, _ := testServer(t)
	if err := os.MkdirAll(s.config().Plans, 0o755); err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(s.config().Plans, "tour.yaml")
	if err := os.WriteFile(planPath, []byte("pages: [solar]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var list struct{ Plans []editorPlanFile }
	if rec := request(t, s, http.MethodGet, "/api/plans", nil, &list); rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if len(list.Plans) != 1 || list.Plans[0].Name != "tour" || len(list.Plans[0].Pages) != 1 || list.Plans[0].Hash == "" {
		t.Fatalf("plans: %+v", list.Plans)
	}

	var read editorPlan
	if rec := request(t, s, http.MethodGet, "/api/plans/tour", nil, &read); rec.Code != http.StatusOK || read.Plan == nil {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	changed := *read.Plan
	changed.OnRefresh = plan.RefreshFirst
	rec := request(t, s, http.MethodPut, "/api/plans/tour", planSave{Hash: read.Hash, Plan: &changed}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	data, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "on_refresh: first") {
		t.Fatalf("file:\n%s", data)
	}
	if _, err := plan.Parse(bytes.NewReader(data), nil); err != nil {
		t.Fatalf("written plan: %v", err)
	}
	if rec := request(t, s, http.MethodPut, "/api/plans/tour", planSave{Hash: read.Hash, Plan: &changed}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("stale hash: %d", rec.Code)
	}
	invalid := plan.Plan{Pages: []plan.Page{{Name: "solar"}, {Name: "solar"}}}
	if rec := request(t, s, http.MethodPut, "/api/plans/tour", planSave{Plan: &invalid}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid plan: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodGet, "/api/plans/unknown", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown plan: %d", rec.Code)
	}
}

// TestDeleteFiles removes a page, a plan, a device and a display type file. A
// hash that no longer matches refuses the delete, and every removed file stays
// under state/history/ (ADR 0073).
// TestDeleteKeepsTheFileWhenTheBackupFails checks that a delete is not
// destructive without a copy: a state directory that cannot be written leaves
// the file in place.
func TestDeleteKeepsTheFileWhenTheBackupFails(t *testing.T) {
	s := editorServer(t)
	writePlanFile(t, s, "tour", testEditablePlan)
	blocker := filepath.Join(s.config().Dir, "state", "history", "plans", "tour")
	if err := os.MkdirAll(filepath.Dir(blocker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, s, http.MethodDelete, "/api/plans/tour", nil, nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("delete without a backup: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(s.config().Plans, "tour.yaml")); err != nil {
		t.Fatalf("the plan is gone although its backup failed: %v", err)
	}
}

func TestDeleteFiles(t *testing.T) {
	s := editorServer(t)
	backups := func(kind, label string) []string {
		t.Helper()
		files, err := filepath.Glob(filepath.Join(s.config().Dir, "state", "history", kind, label, "*.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return files
	}

	// A page: the stale hash is a conflict, the right one removes the file.
	writePage(t, s, "solar", "", otherPage)
	var read editorPage
	request(t, s, http.MethodGet, "/api/pages/solar", nil, &read)
	pagePath := filepath.Join(s.config().Pages, "solar.yaml")
	if rec := request(t, s, http.MethodDelete, "/api/pages/solar?hash=stale", nil, nil); rec.Code != http.StatusConflict {
		t.Fatalf("stale hash: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(pagePath); err != nil {
		t.Fatalf("a conflicted delete removed the page: %v", err)
	}
	var deleted struct{ Deleted string }
	rec := request(t, s, http.MethodDelete, "/api/pages/solar?hash="+read.Hash, nil, &deleted)
	if rec.Code != http.StatusOK || deleted.Deleted != "config/pages/solar.yaml" {
		t.Fatalf("delete page: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(pagePath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("page still there: %v", err)
	}
	if files := backups("pages", "solar"); len(files) != 1 {
		t.Fatalf("page backup: %v", files)
	}
	if rec := request(t, s, http.MethodDelete, "/api/pages/solar", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted page again: %d", rec.Code)
	}

	// A plan: no hash deletes it deliberately, like an overwrite without one.
	writePlanFile(t, s, "tour", testEditablePlan)
	if rec := request(t, s, http.MethodDelete, "/api/plans/tour", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete plan: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(s.config().Plans, "tour.yaml")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("plan still there: %v", err)
	}
	if files := backups("plans", "tour"); len(files) != 1 {
		t.Fatalf("plan backup: %v", files)
	}

	// A device.
	model := &deviceFile{DisplayType: "small", MAC: "aa:bb:cc:dd:ee:09", Refresh: Duration(5 * time.Minute)}
	var created editorDevice
	if rec := request(t, s, http.MethodPut, "/api/devices/kueche", deviceSave{Device: model}, &created); rec.Code != http.StatusOK {
		t.Fatalf("create device: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodDelete, "/api/devices/kueche?hash="+created.Hash, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete device: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(s.config().DevicesDir, "kueche.yaml")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("device still there: %v", err)
	}
	if files := backups("devices", "kueche"); len(files) != 1 {
		t.Fatalf("device backup: %v", files)
	}

	// A display type.
	disp := &displayFile{Kind: kindImage, Size: [2]int{40, 20}, GrayLevels: 4, PPI: 125}
	var made editorDisplayType
	if rec := request(t, s, http.MethodPut, "/api/displays/extra", displaySave{Display: disp}, &made); rec.Code != http.StatusOK {
		t.Fatalf("create display type: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodDelete, "/api/displays/extra?hash="+made.Hash, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete display type: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(s.config().DisplaysDir, "extra.yaml")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("display type still there: %v", err)
	}
	if files := backups("displays", "extra"); len(files) != 1 {
		t.Fatalf("display type backup: %v", files)
	}
}

// TestDraftPreview renders a page that is not saved, for image and text
// displays.
func TestDraftPreview(t *testing.T) {
	s := editorServer(t)
	tmpl, err := page.Parse(strings.NewReader(previewTemplate))
	if err != nil {
		t.Fatal(err)
	}
	rec := request(t, s, http.MethodPost, "/api/preview/small", map[string]any{"template": tmpl}, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("draft image: %d %s %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 40 || img.Bounds().Dy() != 20 {
		t.Fatalf("draft size %v", img.Bounds())
	}
	// The draft endpoint writes no file.
	if files, _ := filepath.Glob(filepath.Join(s.config().Pages, "*.yaml")); len(files) != 0 {
		t.Fatalf("draft wrote files: %v", files)
	}

	text, err := page.Parse(strings.NewReader("kind: text\ncells:\n  - { at: [0, 0], span: [20, 1], value: paperboy/title }\n  - { at: [0, 1], span: [20, 1], value: paperboy/time }\n  - { at: [0, 2], span: [20, 1], value: paperboy/date }\n  - { at: [0, 3], span: [20, 1], value: paperboy/now }\n"))
	if err != nil {
		t.Fatal(err)
	}
	rec = request(t, s, http.MethodPost, "/api/preview/lcd", map[string]any{"template": text}, nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("draft text: %d %s", rec.Code, rec.Body)
	}
	if lines := strings.Count(rec.Body.String(), "\n"); lines != 4 {
		t.Fatalf("draft text lines: %d (%q)", lines, rec.Body)
	}
	// The draft keeps its title, so the title value and the header show it in
	// the preview as on the device.
	titled, err := page.Parse(strings.NewReader("title: Solar\nkind: text\ncells:\n  - { at: [0, 0], span: [20, 1], value: paperboy/title }\n"))
	if err != nil {
		t.Fatal(err)
	}
	rec = request(t, s, http.MethodPost, "/api/preview/lcd", map[string]any{"template": titled}, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Solar") {
		t.Fatalf("draft title: %d %q", rec.Code, rec.Body)
	}
	// A text page does not fit an image display.
	if rec := request(t, s, http.MethodPost, "/api/preview/small", map[string]any{"template": text}, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("wrong display kind: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodPost, "/api/preview/nope", map[string]any{"template": tmpl}, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown display: %d", rec.Code)
	}
	if rec := request(t, s, http.MethodPost, "/api/preview/small", map[string]any{"template": &page.Template{Kind: page.KindImage}}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid draft: %d", rec.Code)
	}
}
