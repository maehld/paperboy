package paperboy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/page"
)

// TestWarmExposePreviewsRendersAllPages checks that the startup pass saves
// previews of every page file for a fitting display type without touching the
// rendered cache. A trigger-only page has a preview too (ADR 0266).
func TestWarmExposePreviewsRendersAllPages(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins, zwei, {page: alarm, visible: never}]\n")
	s.warmExposePreviews(context.Background())
	for _, name := range []string{"eins", "zwei", "alarm"} {
		if _, err := os.Stat(s.exposePreviewPath("small", name)); err != nil {
			t.Fatalf("preview of %s was not saved: %v", name, err)
		}
		img := s.lastRenderedPage("small", name, "test", false, 4)
		if img == nil || img.Bounds() != image.Rect(0, 0, 400, 300) {
			t.Fatalf("preview of %s: %v", name, img)
		}
	}
	if len(s.rendered) != 0 {
		t.Fatalf("the warm pass must not fill the rendered cache: %v", s.rendered)
	}
}

// TestExposePreviewSurvivesRestart checks that a new server reads the saved
// preview from cache/previews before any warm render runs.
func TestExposePreviewSurvivesRestart(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins, zwei]\n")
	s.warmExposePreviews(context.Background())
	cfg := *s.config()
	again, err := New(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	img := again.lastRenderedPage("small", "eins", "test", false, 4)
	if img == nil || img.Bounds() != image.Rect(0, 0, 400, 300) {
		t.Fatalf("the saved preview must load after a restart: %v", img)
	}
	if len(again.rendered) != 0 {
		t.Fatalf("the disk preview must stay out of the rendered cache: %v", again.rendered)
	}
}

// TestExposePreviewSkipsBrokenPage checks that one unrenderable page does not
// stop the warm pass for the remaining plan pages.
func TestExposePreviewSkipsBrokenPage(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [broken, eins]\n")
	writePageFile(t, filepath.Join(s.config().Pages, "broken.yaml"), "title: Broken\nkind: image\nlayout: [\n")
	s.warmExposePreviews(context.Background())
	if _, err := os.Stat(s.exposePreviewPath("small", "eins")); err != nil {
		t.Fatalf("the valid page must still be warmed: %v", err)
	}
	if _, err := os.Stat(s.exposePreviewPath("small", "broken")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a broken page must not leave a preview: %v", err)
	}
}

// TestExposePreviewUpdatesFromSharedRender checks that a shared page render
// saves its preview, while a device-scoped render stays out of the shared
// preview cache.
func TestExposePreviewUpdatesFromSharedRender(t *testing.T) {
	s, dev, _ := exposeServer(t, true, "pages: [eins, scoped]\n")
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/eins/") {
		t.Fatalf("first page: %q", got)
	}
	if _, err := os.Stat(s.exposePreviewPath("small", "eins")); err != nil {
		t.Fatalf("a shared page render must save its preview: %v", err)
	}
	writePageFile(t, filepath.Join(s.config().Pages, "scoped.yaml"),
		"title: Scoped\nkind: image\nlayout:\n  widget: paperboy/battery\n")
	cfg := s.config()
	d := devicesByID(cfg)["test"]
	sp := s.renderPlan(cfg, d, planChoice{name: "scoped"}, s.now(), false, "sync", nil)
	if sp.err != nil {
		t.Fatalf("scoped page: %v", sp.err)
	}
	if rp := s.rendered["small/scoped/"+d.ID]; rp == nil {
		t.Fatalf("the device-scoped page must be rendered for its device: %v", s.rendered)
	}
	if _, err := os.Stat(s.exposePreviewPath("small", "scoped")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a device-scoped render must not overwrite the shared preview: %v", err)
	}
}

// TestExposePreviewIgnoresBrokenFile checks that an invalid saved file shows
// no preview and is replaced by a successful render.
func TestExposePreviewIgnoresBrokenFile(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins]\n")
	path := s.exposePreviewPath("small", "eins")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not a PNG"), 0o644); err != nil {
		t.Fatal(err)
	}
	if img := s.lastRenderedPage("small", "eins", "test", false, 4); img != nil {
		t.Fatalf("a broken preview file must be ignored: %v", img)
	}
	s.warmExposePreviews(context.Background())
	if img := s.lastRenderedPage("small", "eins", "test", false, 4); img == nil {
		t.Fatal("the warm pass must replace the broken preview")
	}
}

// TestExposeFooterRenderLeavesSavedPreview checks that a shared footer render
// does not overwrite the saved header preview.
func TestExposeFooterRenderLeavesSavedPreview(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins]\n")
	s.warmExposePreviews(context.Background())
	path := s.exposePreviewPath("small", "eins")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.config()
	profile := cfg.Profiles["small"]
	profile.StatusBar = &page.StatusBar{Height: 24}
	cfg.Profiles["small"] = profile
	footer := *devicesByID(cfg)["test"]
	footer.ID = "footer"
	footer.StatusBar = statusBarFooter
	sp := s.renderPlan(cfg, &footer, planChoice{name: "eins"}, s.now(), false, "sync", nil)
	if sp.err != nil {
		t.Fatalf("footer render: %v", sp.err)
	}
	if s.rendered["small/eins/footer"] == nil {
		t.Fatalf("the footer render must use its own key: %v", s.rendered)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a footer render must not overwrite the saved header preview")
	}
}

// TestExposePreviewWritesOnlyChangedHash checks that saving the same render
// again does not write the file, while a new hash does.
func TestExposePreviewWritesOnlyChangedHash(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins]\n")
	oldWrite := atomicWrite
	t.Cleanup(func() { atomicWrite = oldWrite })
	writes := 0
	atomicWrite = func(path string, data []byte, dirPerm, perm fs.FileMode) error {
		writes++
		return oldWrite(path, data, dirPerm, perm)
	}
	rp := func(data, hash string, value byte) *renderedPage {
		pix := []byte{value, value, value, value}
		return &renderedPage{data: []byte(data), hash: hash, pix: pix, rect: image.Rect(0, 0, 2, 2), key: "small/eins"}
	}
	levels := s.config().Profiles["small"].Levels
	s.saveExposePreview("small", "eins", rp("one", "h1", 1), levels)
	s.saveExposePreview("small", "eins", rp("one", "h1", 1), levels)
	if writes != 1 {
		t.Fatalf("an unchanged preview was written %d times", writes)
	}
	s.saveExposePreview("small", "eins", rp("two", "h2", 2), levels)
	if writes != 2 {
		t.Fatalf("a changed preview must be written once: %d", writes)
	}
}

// TestExposePreviewCacheIsBounded checks the memory cap and LRU eviction.
func TestExposePreviewCacheIsBounded(t *testing.T) {
	s := &Server{previews: map[string]exposePreview{}}
	add := func(key string) {
		s.previewMu.Lock()
		s.storeExposePreviewLocked(key, exposePreview{source: key})
		s.previewMu.Unlock()
	}
	for i := 0; i < maxExposePreviews+5; i++ {
		add(fmt.Sprintf("small/page-%02d", i))
	}
	if len(s.previews) != maxExposePreviews {
		t.Fatalf("preview cache holds %d entries, want %d", len(s.previews), maxExposePreviews)
	}
	if _, ok := s.previews["small/page-00"]; ok {
		t.Fatal("the oldest preview must be evicted")
	}
	add("small/page-05") // touch the entry that is now the oldest
	add("small/new")
	if _, ok := s.previews["small/page-05"]; !ok {
		t.Fatal("a used preview must survive the next eviction")
	}
	if _, ok := s.previews["small/page-06"]; ok {
		t.Fatal("the least recently used preview must be evicted")
	}
}

// TestStartWarmsExposePreviews checks that the server starts the background
// warm pass with its lifecycle context.
func TestStartWarmsExposePreviews(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins]\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	waitFor(t, func() bool {
		_, err := os.Stat(s.exposePreviewPath("small", "eins"))
		return err == nil
	}, "startup page preview")
	// The startup pass renders every page file; wait for it to release its
	// scan lock before TempDir cleanup can race its remaining writes.
	s.previewScanMu.Lock()
	s.previewScanMu.Unlock()
	if img := s.lastRenderedPage("small", "eins", "test", false, 4); img == nil {
		t.Fatal("the warm pass must make the preview available")
	}
}

// TestWarmExposePreviewsSkipsFreshAndHonoursAge checks that the warm pass
// keeps a fresh saved preview, refreshes it after preview_max_age and after
// the page file changed (ADR 0266).
func TestWarmExposePreviewsSkipsFreshAndHonoursAge(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins]\n")
	s.warmExposePreviews(context.Background())
	path := s.exposePreviewPath("small", "eins")
	pagePath := filepath.Join(s.config().Pages, "eins.yaml")
	oldWrite := atomicWrite
	t.Cleanup(func() { atomicWrite = oldWrite })
	writes := 0
	atomicWrite = func(path string, data []byte, dirPerm, perm fs.FileMode) error {
		writes++
		return oldWrite(path, data, dirPerm, perm)
	}

	s.warmExposePreviews(context.Background())
	if writes != 0 {
		t.Fatalf("a fresh saved preview was rewritten %d times", writes)
	}

	// Age expiry alone: the preview is newer than its page file but older than
	// preview_max_age.
	cfg := s.config()
	cfg.PreviewMaxAge = Duration(time.Hour)
	oldPage := time.Now().Add(-3 * time.Hour)
	oldPreview := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(pagePath, oldPage, oldPage); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, oldPreview, oldPreview); err != nil {
		t.Fatal(err)
	}
	s.warmExposePreviews(context.Background())
	if writes != 1 {
		t.Fatalf("an expired saved preview was written %d times, want 1", writes)
	}

	// A changed page file invalidates the preview regardless of age.
	time.Sleep(20 * time.Millisecond)
	writePageFile(t, pagePath, exposePageFile("Neu"))
	s.warmExposePreviews(context.Background())
	if writes != 2 {
		t.Fatalf("a changed page file rewrote %d times in total, want 2", writes)
	}
}

// TestWarmExposePreviewsRendersTextPage checks that text pages have a saved
// preview with their lines (ADR 0266).
func TestWarmExposePreviewsRendersTextPage(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "clock", "", "title: Clock\nkind: text\ncells:\n  - { at: [0, 0], span: [20, 1], value: paperboy/title }\n  - { at: [0, 1], span: [20, 1], value: paperboy/time }\n")
	s.warmExposePreviews(context.Background())
	lines, ok := s.loadTextPreview("lcd", "clock")
	if !ok || len(lines) == 0 || !strings.Contains(lines[0], "Clock") {
		t.Fatalf("saved text preview: %v %v", lines, ok)
	}
	if _, err := os.Stat(s.exposePreviewPath("small", "clock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a text page must not get an image preview: %v", err)
	}
	if got := s.savedTextPagePreview(s.config(), "lcd", "clock"); len(got) == 0 || !strings.Contains(got[0], "Clock") {
		t.Fatalf("saved text page preview: %v", got)
	}
}

// TestPageSaveRefreshesSavedPreview checks that a page save removes the old
// preview and queues a new render outside the request (ADR 0266).
func TestPageSaveRefreshesSavedPreview(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithLayout)
	s.warmExposePreviews(context.Background())
	path := s.exposePreviewPath("small", "solar")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var read editorPage
	request(t, s, http.MethodGet, "/api/pages/solar", nil, &read)
	edited := *read.Template
	edited.Title = "Sonne"
	edited.Layout.Children[0].Args["text"] = "neu"
	s.running.Store(true)
	rec := request(t, s, http.MethodPut, "/api/pages/solar", pageSave{Hash: read.Hash, Template: &edited}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	waitFor(t, func() bool {
		s.previewPendingMu.Lock()
		pending := len(s.previewPending)
		s.previewPendingMu.Unlock()
		if pending != 0 {
			return false
		}
		after, err := os.ReadFile(path)
		return err == nil && !bytes.Equal(after, before)
	}, "refreshed page preview")
}

// TestUIPreviewServesSavedFiles checks the operator route for image and text
// previews and that it refuses stale or unknown files (ADR 0266).
func TestUIPreviewServesSavedFiles(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithLayout)
	writePage(t, s, "clock", "", "title: Clock\nkind: text\ncells:\n  - { at: [0, 0], span: [20, 1], value: paperboy/title }\n")
	s.warmExposePreviews(context.Background())
	image, err := os.ReadFile(s.exposePreviewPath("small", "solar"))
	if err != nil {
		t.Fatal(err)
	}
	rec := preview(t, s, "/ui/previews/small/solar")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), image) {
		t.Fatalf("image preview route: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec = preview(t, s, "/ui/previews/lcd/clock")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") || !strings.Contains(rec.Body.String(), "Clock") {
		t.Fatalf("text preview route: %d %q %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	for _, path := range []string{"/ui/previews/small/unknown", "/ui/previews/nope/solar", "/ui/previews/small/..%2Fx"} {
		if got := preview(t, s, path); got.Code == http.StatusOK {
			t.Fatalf("%s answered 200", path)
		}
	}
	if err := os.Remove(s.exposePreviewPath("small", "solar")); err != nil {
		t.Fatal(err)
	}
	if rec := preview(t, s, "/ui/previews/small/solar"); rec.Code != http.StatusNotFound {
		t.Fatalf("a missing preview must answer 404: %d", rec.Code)
	}
}

// TestPageRenameAndDeleteDropSavedPreviews checks that preview files of a page
// disappear with a rename or delete (ADR 0266).
func TestPageRenameAndDeleteDropSavedPreviews(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins]\n")
	s.warmExposePreviews(context.Background())
	old := s.exposePreviewPath("small", "eins")
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
	// An orphan preview under the target name from a hand-deleted page must
	// not survive the rename.
	orphan := s.exposePreviewPath("small", "neu")
	if err := os.MkdirAll(filepath.Dir(orphan), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(orphan, []byte("orphan"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := request(t, s, http.MethodPost, "/api/pages/eins/rename", map[string]string{"name": "neu"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	for _, stale := range []string{old, orphan} {
		if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("rename must drop the preview %s: %v", stale, err)
		}
	}
	s.warmExposePreviews(context.Background())
	if _, err := os.Stat(s.exposePreviewPath("small", "neu")); err != nil {
		t.Fatalf("the renamed page must get a preview: %v", err)
	}
	rec = request(t, s, http.MethodDelete, "/api/pages/neu", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(s.exposePreviewPath("small", "neu")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("delete must drop the preview: %v", err)
	}
}

// TestDisplaySaveRenameAndDeleteRefreshPreviews checks that display type edits
// invalidate and refresh their previews and that rename and delete move or drop
// the preview files (ADR 0266).
func TestDisplaySaveRenameAndDeleteRefreshPreviews(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	writeDisplayFile(t, s.config().Dir, "small", "kind: image\nsize: [200, 160]\nppi: 125\n")
	s.config() // reload the larger display type
	writePage(t, s, "solar", "", pageWithLayout)
	s.warmExposePreviews(context.Background())
	oldPath := s.exposePreviewPath("small", "solar")
	before, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatal(err)
	}

	var read editorDisplayType
	if rec := request(t, s, http.MethodGet, "/api/displays/small", nil, &read); rec.Code != http.StatusOK || read.Display == nil {
		t.Fatalf("read display: %d %s", rec.Code, rec.Body)
	}
	edited := *read.Display
	edited.Size = [2]int{260, 160}
	s.running.Store(true)
	rec := request(t, s, http.MethodPut, "/api/displays/small", displaySave{Hash: read.Hash, Display: &edited}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("save display: %d %s", rec.Code, rec.Body)
	}
	waitFor(t, func() bool {
		s.previewPendingMu.Lock()
		pending := len(s.previewPending)
		s.previewPendingMu.Unlock()
		if pending != 0 {
			return false
		}
		after, err := os.ReadFile(oldPath)
		if err != nil || bytes.Equal(after, before) {
			return false
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(after))
		return err == nil && cfg.Width == 260 && cfg.Height == 160
	}, "refreshed display preview")

	rec = request(t, s, http.MethodPost, "/api/displays/small/rename", map[string]string{"name": "wide"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename display: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("display rename must drop the old preview directory: %v", err)
	}
	waitFor(t, func() bool {
		s.previewPendingMu.Lock()
		pending := len(s.previewPending)
		s.previewPendingMu.Unlock()
		if pending != 0 {
			return false
		}
		_, err := os.Stat(s.exposePreviewPath("wide", "solar"))
		return err == nil
	}, "renamed display preview")
	rec = request(t, s, http.MethodDelete, "/api/displays/wide", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete display: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(s.config().PreviewsDir, "wide")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("display delete must drop the preview directory: %v", err)
	}
}

// TestPageCopyRendersPreview checks that a copied page gets its own saved
// preview (ADR 0266).
func TestPageCopyRendersPreview(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithLayout)
	s.warmExposePreviews(context.Background())
	var read editorPage
	request(t, s, http.MethodGet, "/api/pages/solar", nil, &read)
	s.running.Store(true)
	rec := request(t, s, http.MethodPost, "/api/pages/solar/copy", pageCopy{Name: "kopie", Hash: read.Hash}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("copy: %d %s", rec.Code, rec.Body)
	}
	waitFor(t, func() bool {
		s.previewPendingMu.Lock()
		pending := len(s.previewPending)
		s.previewPendingMu.Unlock()
		if pending != 0 {
			return false
		}
		_, err := os.Stat(s.exposePreviewPath("small", "kopie"))
		return err == nil
	}, "copied page preview")
}

// TestUIPreviewStaleAnswers404AndRefreshes checks the stale read path sets
// no-store and queues a refresh without rendering on the request (ADR 0266).
func TestUIPreviewStaleAnswers404AndRefreshes(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins]\n")
	s.warmExposePreviews(context.Background())
	pagePath := filepath.Join(s.config().Pages, "eins.yaml")
	time.Sleep(20 * time.Millisecond)
	writePageFile(t, pagePath, exposePageFile("Neu"))
	s.running.Store(true)
	rec := preview(t, s, "/ui/previews/small/eins")
	if rec.Code != http.StatusNotFound || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("stale preview: %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	waitFor(t, func() bool {
		s.previewPendingMu.Lock()
		pending := len(s.previewPending)
		s.previewPendingMu.Unlock()
		return pending == 0 && s.previewFresh(s.config(), "small", "eins", time.Now())
	}, "refreshed stale preview")
}

// TestConfigReloadRefreshesChangedDisplayPreview checks that the background
// reload pass re-renders a preview whose display type file changed (ADR 0266).
func TestConfigReloadRefreshesChangedDisplayPreview(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	writeDisplayFile(t, s.config().Dir, "small", "kind: image\nsize: [200, 160]\nppi: 125\n")
	s.config() // reload the larger display type
	writePage(t, s, "solar", "", pageWithLayout)
	s.warmExposePreviews(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.configLoop(ctx)
	// Let configLoop record the current configuration before the hand edit.
	time.Sleep(100 * time.Millisecond)
	displayPath := filepath.Join(s.config().DisplaysDir, "small.yaml")
	time.Sleep(20 * time.Millisecond)
	writePageFile(t, displayPath, "kind: image\nsize: [260, 160]\nppi: 125\n")
	waitFor(t, func() bool {
		data, err := os.ReadFile(s.exposePreviewPath("small", "solar"))
		if err != nil {
			return false
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		return err == nil && cfg.Width == 260
	}, "reloaded display preview")
	s.previewScanMu.Lock()
	s.previewScanMu.Unlock()
}
