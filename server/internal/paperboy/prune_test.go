package paperboy

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFiles creates empty files in dir.
func writeFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// pruneServer builds an instance with a pinned plugin, a second plugin, two
// hardware types and a device that reports the oldest e1001 image.
func pruneServer(t *testing.T) *Server {
	t.Helper()
	s := testDownloadServer(t, downloadConfig(t, "https://example.invalid", "    version: v1.0.0\n", ""))
	cfg := s.config()
	writeFiles(t, cfg.PluginsDir,
		"testplugin-v1.0.0", "testplugin-v1.1.0", "testplugin-v1.2.0",
		"other-v1.0.0", "other-v1.1.0", "other-v1.2.0",
		"handmade")
	writeFiles(t, cfg.FirmwareDir,
		"e1001-v1.0.0.bin", "e1001-v1.1.0.bin", "e1001-v1.2.0.bin",
		"sticky-esphome-v1.0.0.bin", "sticky-esphome-v1.1.0.bin", "sticky-esphome-v1.2.0.bin")
	dev := planDevice(t, s)
	dev.req.Hardware = "e1001"
	dev.req.Firmware = "1.0.0"
	dev.req.Battery = &syncBattery{Volts: 3.9}
	displayPage(t, s, dev)
	return s
}

// TestPrunePlanKeepsWhatIsInUse verifies the rule table of ADR 0090: the pinned
// and the newest versions stay, a reported image stays, and a hand-built program
// is never a candidate.
func TestPrunePlanKeepsWhatIsInUse(t *testing.T) {
	s := pruneServer(t)
	cfg := s.config()
	remove, kept := s.prunePlan(cfg)
	var names []string
	for _, f := range remove {
		names = append(names, f.File)
	}
	want := []string{"other-v1.0.0", "sticky-esphome-v1.0.0.bin"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("prune plan: %v", names)
	}
	if kept != 11 {
		t.Fatalf("kept %d files, want 11", kept)
	}
	for _, f := range remove {
		if f.Version == "" {
			t.Fatalf("%s: no version in the preview", f.File)
		}
		if f.Train == "" {
			t.Fatalf("%s: no train", f.File)
		}
	}
}

// TestPruneDeletesWhatThePreviewListed walks the dialog: the preview names the
// files, the button deletes exactly them, and nothing else (ADR 0090).
func TestPruneDeletesWhatThePreviewListed(t *testing.T) {
	s := pruneServer(t)
	cfg := s.config()

	if body := htmlRequest(t, s, "/ui/system/maintenance").Body.String(); !strings.Contains(body, "preview=inventory") {
		t.Fatalf("the page does not offer the preview: %s", body)
	}
	body := htmlRequest(t, s, "/ui/system/maintenance?preview=inventory").Body.String()
	for _, want := range []string{"Delete 2 files", "other-v1.0.0", "sticky-esphome-v1.0.0.bin"} {
		if !strings.Contains(body, want) {
			t.Fatalf("preview lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "Delete 3 files") {
		t.Fatalf("the preview counts a file it keeps: %s", body)
	}

	token := maintenanceTokenFromBody(t, body)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/ui/system/maintenance/delete", strings.NewReader("kind=inventory&token="+token))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 303 {
		t.Fatalf("prune: %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/ui/system/maintenance?done=inventory&removed=2&failed=0" {
		t.Fatalf("prune redirect: %q", loc)
	}
	for _, gone := range []string{"other-v1.0.0", "sticky-esphome-v1.0.0.bin"} {
		dir := cfg.PluginsDir
		if strings.HasSuffix(gone, ".bin") {
			dir = cfg.FirmwareDir
		}
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s must be deleted", gone)
		}
	}
	for _, stay := range []string{"handmade", "testplugin-v1.0.0", "other-v1.1.0"} {
		if _, err := os.Stat(filepath.Join(cfg.PluginsDir, stay)); err != nil {
			t.Fatalf("%s must stay: %v", stay, err)
		}
	}
	if _, err := os.Stat(filepath.Join(cfg.FirmwareDir, "e1001-v1.0.0.bin")); err != nil {
		t.Fatalf("the reported image must stay: %v", err)
	}
	// The page confirms the result and nothing is left to prune.
	body = htmlRequest(t, s, "/ui/system/maintenance?done=inventory&removed=2&failed=0").Body.String()
	if !strings.Contains(body, "Removed 2 files.") {
		t.Fatalf("no confirmation: %s", body)
	}
	if remove, _ := s.prunePlan(cfg); len(remove) != 0 {
		t.Fatalf("a second prune has work to do: %v", remove)
	}
}

// TestPruneWithoutDownloadSection cleans an inventory that was unpacked by hand.
func TestPruneWithoutDownloadSection(t *testing.T) {
	s, _ := testServer(t)
	writeFiles(t, s.config().PluginsDir, "weather-v1.0.0", "weather-v1.1.0", "weather-v1.2.0")
	body := htmlRequest(t, s, "/ui/system/maintenance?preview=inventory").Body.String()
	if !strings.Contains(body, "weather-v1.0.0") {
		t.Fatalf("the preview needs no download section: %s", body)
	}
}

// TestPruneKeepsAPinnedImage keeps an image a device pins, even when it is not
// one of the newest two (ADR 0188).
func TestPruneKeepsAPinnedImage(t *testing.T) {
	s := pruneServer(t)
	cfg := s.config()
	cfg.Devices[0].FirmwarePin = "v1.0.0"
	remove, _ := s.prunePlan(cfg)
	for _, f := range remove {
		if f.File == "sticky-esphome-v1.0.0.bin" {
			t.Fatal("a pinned image must stay")
		}
	}
}

// TestMaintenanceRejectsStalePreview verifies that a file change between
// preview and confirmation deletes nothing and lists the new preview.
func TestMaintenanceRejectsStalePreview(t *testing.T) {
	s := pruneServer(t)
	cfg := s.config()
	body := htmlRequest(t, s, "/ui/system/maintenance?preview=inventory").Body.String()
	token := maintenanceTokenFromBody(t, body)
	writeFiles(t, cfg.PluginsDir, "other-v0.9.0")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/ui/system/maintenance/delete",
		strings.NewReader("kind=inventory&token="+token))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("stale delete: %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "preview=inventory") || !strings.Contains(loc, "error=") ||
		strings.Contains(loc, "done=") {
		t.Fatalf("stale delete redirect: %q", loc)
	}
	for _, stay := range []string{"other-v0.9.0", "other-v1.0.0", "sticky-esphome-v1.0.0.bin"} {
		dir := cfg.PluginsDir
		if strings.HasSuffix(stay, ".bin") {
			dir = cfg.FirmwareDir
		}
		if _, err := os.Stat(filepath.Join(dir, stay)); err != nil {
			t.Fatalf("stale delete removed %s: %v", stay, err)
		}
	}

	// The fresh preview names the new list, and its token deletes that list.
	body = htmlRequest(t, s, "/ui/system/maintenance?preview=inventory").Body.String()
	for _, want := range []string{"Delete 3 files", "other-v0.9.0", "other-v1.0.0", "sticky-esphome-v1.0.0.bin"} {
		if !strings.Contains(body, want) {
			t.Fatalf("fresh preview lacks %q: %s", want, body)
		}
	}
	token = maintenanceTokenFromBody(t, body)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/ui/system/maintenance/delete",
		strings.NewReader("kind=inventory&token="+token))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	s.Handler().ServeHTTP(rec, req)
	if loc := rec.Header().Get("Location"); loc != "/ui/system/maintenance?done=inventory&removed=3&failed=0" {
		t.Fatalf("fresh delete redirect: %q", loc)
	}
	for _, gone := range []string{"other-v0.9.0", "other-v1.0.0", "sticky-esphome-v1.0.0.bin"} {
		dir := cfg.PluginsDir
		if strings.HasSuffix(gone, ".bin") {
			dir = cfg.FirmwareDir
		}
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s must be deleted: %v", gone, err)
		}
	}
}
