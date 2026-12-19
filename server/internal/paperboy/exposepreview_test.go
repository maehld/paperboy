package paperboy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maehld/paperboy/server/internal/page"
)

// TestWarmExposePreviewsRendersVisiblePlanPages checks that the startup pass
// saves previews of visible plan pages without touching the rendered cache.
func TestWarmExposePreviewsRendersVisiblePlanPages(t *testing.T) {
	s, _, _ := exposeServer(t, true, "pages: [eins, zwei, {page: alarm, visible: never}]\n")
	s.warmExposePreviews(context.Background())
	for _, name := range []string{"eins", "zwei"} {
		if _, err := os.Stat(s.exposePreviewPath("small", name)); err != nil {
			t.Fatalf("preview of %s was not saved: %v", name, err)
		}
		img := s.lastRenderedPage("small", name, "test", false, 4)
		if img == nil || img.Bounds() != image.Rect(0, 0, 400, 300) {
			t.Fatalf("preview of %s: %v", name, img)
		}
	}
	if _, err := os.Stat(s.exposePreviewPath("small", "alarm")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a never-visible page must not get a preview: %v", err)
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
	writePageFile(t, filepath.Join(s.config().Pages, "broken.yaml"), "title: Broken\nkind: image\ngrid: [\n")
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
		"title: Scoped\nkind: image\ngrid: [1, 1]\ncells:\n  - { widget: paperboy/battery }\n")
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
	}, "startup expose preview")
	if img := s.lastRenderedPage("small", "eins", "test", false, 4); img == nil {
		t.Fatal("the warm pass must make the preview available")
	}
}
