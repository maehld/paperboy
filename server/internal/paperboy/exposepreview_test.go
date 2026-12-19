package paperboy

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
