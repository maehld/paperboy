package paperboy

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pageSnapshot reads every page file of the instance, keyed by file name, so a
// refused copy can prove that it changed nothing.
func pageSnapshot(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = data
	}
	return out
}

// sameSnapshot reports whether the directory still holds exactly these files.
func sameSnapshot(t *testing.T, dir string, want map[string][]byte) bool {
	t.Helper()
	got := pageSnapshot(t, dir)
	if len(got) != len(want) {
		return false
	}
	for name, data := range want {
		if !bytes.Equal(got[name], data) {
			return false
		}
	}
	return true
}

// TestCopyPageWithVariants copies a page file and every variant file under a
// new name (ADR 0185). The page file keeps its title and its variants map, the
// copy serves the same display types through files of its own, and the source
// stays unchanged.
func TestCopyPageWithVariants(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithVariant)
	writePage(t, s, "solar", "hochkant", variantPage)
	pagePath := filepath.Join(s.config().Pages, "solar.yaml")
	variantPath := filepath.Join(s.config().Pages, "solar.hochkant.yaml")
	pageBefore, err := os.ReadFile(pagePath)
	if err != nil {
		t.Fatal(err)
	}
	variantBefore, err := os.ReadFile(variantPath)
	if err != nil {
		t.Fatal(err)
	}

	var answer map[string]any
	rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "solar-kopie", Hash: fileHash(pageBefore)}, &answer)
	if rec.Code != http.StatusOK {
		t.Fatalf("copy: %d %s", rec.Code, rec.Body)
	}
	if answer["name"] != "solar-kopie" {
		t.Fatalf("answer: %v", answer)
	}
	files, _ := answer["files"].([]any)
	for _, want := range []string{"config/pages/solar-kopie.yaml", "config/pages/solar-kopie.hochkant.yaml"} {
		found := false
		for _, f := range files {
			if f == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("the answer misses %q: %v", want, files)
		}
	}

	// The copy is byte for byte the source, so the title and the variants map
	// stay as they are.
	copied, err := os.ReadFile(filepath.Join(s.config().Pages, "solar-kopie.yaml"))
	if err != nil || !bytes.Equal(copied, pageBefore) {
		t.Fatalf("copied page: %s %v", copied, err)
	}
	copiedVariant, err := os.ReadFile(filepath.Join(s.config().Pages, "solar-kopie.hochkant.yaml"))
	if err != nil || !bytes.Equal(copiedVariant, variantBefore) {
		t.Fatalf("copied variant: %s %v", copiedVariant, err)
	}

	var read editorPage
	request(t, s, http.MethodGet, "/api/pages/solar-kopie", nil, &read)
	if read.Template == nil || read.Template.Title != "Solar" || read.Variants["small"] != "hochkant" {
		t.Fatalf("copied page model: %+v", read)
	}
	if c := coverageOf(t, read, "small"); c.File != "hochkant" {
		t.Fatalf("the copy serves small through %q", c.File)
	}

	// The source is not touched, and no history version appears for it.
	if now, _ := os.ReadFile(pagePath); !bytes.Equal(now, pageBefore) {
		t.Fatal("the copy changed the source page")
	}
	if now, _ := os.ReadFile(variantPath); !bytes.Equal(now, variantBefore) {
		t.Fatal("the copy changed the source variant")
	}
	if versions, _ := filepath.Glob(filepath.Join(s.config().Dir, "state", "history", "pages", "solar", "*.yaml")); len(versions) != 0 {
		t.Fatalf("the copy kept a version of the source: %v", versions)
	}
}

// TestCopyPageWithoutVariants copies a page that has no variant file.
func TestCopyPageWithoutVariants(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithVariant)
	before, err := os.ReadFile(filepath.Join(s.config().Pages, "solar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "allein", Hash: fileHash(before)}, nil); rec.Code != http.StatusOK {
		t.Fatalf("copy: %d %s", rec.Code, rec.Body)
	}
	copied, err := os.ReadFile(filepath.Join(s.config().Pages, "allein.yaml"))
	if err != nil || !bytes.Equal(copied, before) {
		t.Fatalf("copied page: %s %v", copied, err)
	}
	if others, _ := filepath.Glob(filepath.Join(s.config().Pages, "allein.*.yaml")); len(others) != 0 {
		t.Fatalf("the copy wrote a variant: %v", others)
	}
}

// textPage is a text page file for the LCD of editorServer: a character grid of
// values, no pixel grid (ADR 0111, 0185).
const textPageFile = `
title: LCD
kind: text
cells:
  - { at: [0, 0], span: [20, 1], value: paperboy/title }
  - { at: [0, 1], span: [20, 1], value: paperboy/time, align: right }
`

// TestCopyPageText copies a text page and keeps its kind and character grid, so
// the copy renders on the LCD like the source (ADR 0185).
func TestCopyPageText(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "lcd", "", textPageFile)
	before, err := os.ReadFile(filepath.Join(s.config().Pages, "lcd.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if rec := request(t, s, http.MethodPost, "/api/pages/lcd/copy",
		pageCopy{Name: "lcd-kopie", Hash: fileHash(before)}, nil); rec.Code != http.StatusOK {
		t.Fatalf("copy: %d %s", rec.Code, rec.Body)
	}
	copied, err := os.ReadFile(filepath.Join(s.config().Pages, "lcd-kopie.yaml"))
	if err != nil || !bytes.Equal(copied, before) {
		t.Fatalf("copied text page: %s %v", copied, err)
	}
	var read editorPage
	request(t, s, http.MethodGet, "/api/pages/lcd-kopie", nil, &read)
	if read.Template == nil || read.Template.Kind != "text" {
		t.Fatalf("the copy is not a text page: %+v", read.Template)
	}
	if len(read.Template.Cells) != 2 || read.Template.Cells[0].Span != [2]int{20, 1} {
		t.Fatalf("the copy lost its character grid: %+v", read.Template.Cells)
	}
	if c := coverageOf(t, read, "lcd"); c.Missing || c.Error != "" {
		t.Fatalf("the copy cannot render the LCD: %+v", c)
	}
}

// TestCopyPageRefused covers the checks before the first write: a taken target,
// a taken name with an orphan variant, an invalid name, a missing hash, a stale
// hash, a broken source and a missing source. Each leaves every file in place
// (ADR 0185).
func TestCopyPageRefused(t *testing.T) {
	s := editorServer(t)
	dir := s.config().Pages
	writePage(t, s, "solar", "", pageWithVariant)
	writePage(t, s, "solar", "hochkant", variantPage)
	source, err := os.ReadFile(filepath.Join(dir, "solar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	hash := fileHash(source)

	// A target page file that already exists refuses the copy.
	writePage(t, s, "belegt", "", pageWithVariant)
	before := pageSnapshot(t, dir)
	if rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "belegt", Hash: hash}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("taken target: %d %s", rec.Code, rec.Body)
	}
	if !sameSnapshot(t, dir, before) {
		t.Fatal("a refused copy changed files")
	}

	// A taken variant target refuses the whole set, so the page file is not
	// written either (ADR 0113, 0185).
	writePage(t, s, "solar-kopie", "hochkant", variantPage)
	before = pageSnapshot(t, dir)
	if rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "solar-kopie", Hash: hash}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("taken variant target: %d %s", rec.Code, rec.Body)
	}
	if !sameSnapshot(t, dir, before) {
		t.Fatal("a refused copy changed files")
	}
	if _, err := os.Stat(filepath.Join(dir, "solar-kopie.yaml")); !os.IsNotExist(err) {
		t.Fatal("the copy wrote the page file of a refused set")
	}

	// A variant file under the new name that no page names refuses the copy
	// too: the stray file would attach to the copy (ADR 0185).
	writePage(t, s, "waise", "lcd", textVariant)
	before = pageSnapshot(t, dir)
	if rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "waise", Hash: hash}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("orphan variant target: %d %s", rec.Code, rec.Body)
	}
	if !sameSnapshot(t, dir, before) || fileExists(t, filepath.Join(dir, "waise.yaml")) {
		t.Fatal("a copy to an orphan variant name changed files")
	}

	// An invalid page name never becomes a file name.
	if rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "Kein Name", Hash: hash}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid name: %d %s", rec.Code, rec.Body)
	}
	if !sameSnapshot(t, dir, before) {
		t.Fatal("an invalid name changed files")
	}

	// The same name is not a copy.
	if rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "solar", Hash: hash}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("same name: %d %s", rec.Code, rec.Body)
	}

	// The hash is required: a copy never guesses the version it reads.
	if rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "ohne-hash"}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty hash: %d %s", rec.Code, rec.Body)
	}
	if !sameSnapshot(t, dir, before) {
		t.Fatal("a missing hash changed files")
	}

	// A stale hash refuses the copy and names the current content.
	rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "neu", Hash: "veraltet"}, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale hash: %d %s", rec.Code, rec.Body)
	}
	var conflict conflictAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil || conflict.Hash != hash {
		t.Fatalf("stale hash answer: %s %v", rec.Body, err)
	}
	if !sameSnapshot(t, dir, before) {
		t.Fatal("a stale hash changed files")
	}

	// A broken page file opens read-only in the editor, so the server refuses
	// to copy it too (ADR 0185).
	writePage(t, s, "kaputt", "", "title: [\n")
	broken, err := os.ReadFile(filepath.Join(dir, "kaputt.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	before = pageSnapshot(t, dir)
	if rec := request(t, s, http.MethodPost, "/api/pages/kaputt/copy",
		pageCopy{Name: "kaputte-kopie", Hash: fileHash(broken)}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("broken source: %d %s", rec.Code, rec.Body)
	}
	if !sameSnapshot(t, dir, before) || fileExists(t, filepath.Join(dir, "kaputte-kopie.yaml")) {
		t.Fatal("a broken source was copied")
	}

	// A missing source is a 404, not an empty page.
	if rec := request(t, s, http.MethodPost, "/api/pages/fehlt/copy",
		pageCopy{Name: "neu"}, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing source: %d %s", rec.Code, rec.Body)
	}
}

// TestCopyPageRollback fails the write of the second variant file. The page
// file and the first variant that were already written must go again, and the
// source must stay as it was (ADR 0185).
func TestCopyPageRollback(t *testing.T) {
	s := editorServer(t)
	dir := s.config().Pages
	writePage(t, s, "solar", "", pageWithVariant)
	writePage(t, s, "solar", "hochkant", variantPage)
	writePage(t, s, "solar", "quer", variantPage)
	source, err := os.ReadFile(filepath.Join(dir, "solar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	before := pageSnapshot(t, dir)
	targetPage := filepath.Join(dir, "solar-kopie.yaml")
	firstVariant := filepath.Join(dir, "solar-kopie.hochkant.yaml")
	blockedVariant := filepath.Join(dir, "solar-kopie.quer.yaml")

	oldWrite := atomicWrite
	var written []string
	atomicWrite = func(path string, data []byte, dirPerm, perm fs.FileMode) error {
		if path == blockedVariant {
			return errors.New("variant write blocked")
		}
		written = append(written, path)
		return oldWrite(path, data, dirPerm, perm)
	}
	defer func() { atomicWrite = oldWrite }()

	rec := request(t, s, http.MethodPost, "/api/pages/solar/copy",
		pageCopy{Name: "solar-kopie", Hash: fileHash(source)}, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed variant write: %d %s", rec.Code, rec.Body)
	}
	// The test must have written the earlier variant, or it proves no rollback.
	earlier := false
	for _, path := range written {
		if path == firstVariant {
			earlier = true
		}
	}
	if !earlier {
		t.Fatalf("the test did not copy the earlier variant before the failure: %v", written)
	}
	if fileExists(t, targetPage) {
		t.Fatal("the page file of a failed copy stayed")
	}
	if fileExists(t, firstVariant) {
		t.Fatal("the first copied variant of a failed copy stayed")
	}
	if fileExists(t, blockedVariant) {
		t.Fatal("the blocked variant file appeared")
	}
	if !sameSnapshot(t, dir, before) {
		t.Fatal("a failed copy changed the source or left a file behind")
	}
	noTemporaryFiles(t, dir)
}

// noTemporaryFiles fails when the directory holds a temporary file of an atomic
// write or of a move preflight. Both names start with a dot, so no page file
// matches them.
func noTemporaryFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
}

// TestEditorCopyAction: the page file offers Copy page…, a variant and a new
// page do not (ADR 0185).
func TestEditorCopyAction(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithVariant)
	writePage(t, s, "solar", "hochkant", variantPage)

	body := request(t, s, http.MethodGet, "/ui/pages/solar?display=small", nil, nil).Body.String()
	if !strings.Contains(body, `id="copy"`) {
		t.Fatal("the page editor has no copy button")
	}
	if !strings.Contains(body, `"copy":{"url":"/api/pages/solar/copy"}`) {
		t.Fatalf("the page editor state has no copy endpoint: %s", body)
	}
	copyAt, renameAt, deleteAt := strings.Index(body, `id="copy"`), strings.Index(body, `id="rename"`), strings.Index(body, `id="delete"`)
	if copyAt < 0 || renameAt < copyAt || deleteAt < renameAt {
		t.Fatal("Copy page… is not before Rename and Delete")
	}

	// The copy names its source and says once whether a plan uses it (ADR 0185).
	writePage(t, s, "solar-kopie", "", pageWithVariant)
	copied := request(t, s, http.MethodGet, "/ui/pages/solar-kopie?display=small&copied=solar", nil, nil).Body.String()
	if !strings.Contains(copied, `id="copy-notice"`) || !strings.Contains(copied, "The copy is in no plan") {
		t.Fatal("the copy does not name its source and its missing plan")
	}
	writePlanFile(t, s, "tour", "pages: [solar-kopie]\n")
	listed := request(t, s, http.MethodGet, "/ui/pages/solar-kopie?display=small&copied=solar", nil, nil).Body.String()
	if !strings.Contains(listed, "Plans that already name it: tour.") || strings.Contains(listed, "in no plan") {
		t.Fatal("a copy names no plan although a plan names it")
	}
	for _, url := range []string{
		"/ui/pages/solar?display=small&file=hochkant",
		"/ui/pages/frisch?display=small&new=1",
	} {
		body := request(t, s, http.MethodGet, url, nil, nil).Body.String()
		if strings.Contains(body, `"copy":`) {
			t.Fatalf("%s offers a copy of a file that has no page", url)
		}
	}
}
