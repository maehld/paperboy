package paperboy

import (
	"bytes"
	"encoding/json"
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

// TestCopyPageRefused covers the checks before the first write: a taken target,
// an invalid name, a stale hash and a missing source. Each leaves every file in
// place (ADR 0185).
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

	// A missing source is a 404, not an empty page.
	if rec := request(t, s, http.MethodPost, "/api/pages/fehlt/copy",
		pageCopy{Name: "neu"}, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing source: %d %s", rec.Code, rec.Body)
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

	// The copy names its source and says once that no plan uses it (ADR 0185).
	writePage(t, s, "solar-kopie", "", pageWithVariant)
	copied := request(t, s, http.MethodGet, "/ui/pages/solar-kopie?display=small&copied=solar", nil, nil).Body.String()
	if !strings.Contains(copied, `id="copy-notice"`) || !strings.Contains(copied, "The copy is in no plan") {
		t.Fatal("the copy does not name its source and its missing plan")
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
