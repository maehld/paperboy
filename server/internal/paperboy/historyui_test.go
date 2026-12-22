package paperboy

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The stamps of the tests look like the Unix nanosecond names Paperboy writes,
// so the version order matches the file order (ADR 0183).
const (
	versionOld = "1700000000000000001"
	versionNew = "1700000000000000002"
)

// recordVersion writes one history version of an object, the way an editor
// would (ADR 0183).
func recordVersion(t *testing.T, s *Server, kind, label, stamp, content string, when time.Time) {
	t.Helper()
	if err := writeHistoryVersion(s.config(), kind, label, stamp, []byte(content), historySourceUI, when); err != nil {
		t.Fatal(err)
	}
}

// TestHistoryListsEveryKind groups the versions by kind and names each object
// with its file, its version count and its newest version (ADR 0187).
func TestHistoryListsEveryKind(t *testing.T) {
	s, now := planServer(t, testPlan)
	recordVersion(t, s, historyPages, "eins", versionOld, textPage("first"), now.Add(-2*time.Hour))
	recordVersion(t, s, historyPages, "eins", versionNew, textPage("second"), now.Add(-time.Hour))
	recordVersion(t, s, historyPlans, "zimmer", versionOld, testPlan, now.Add(-3*time.Hour))
	recordVersion(t, s, historyConfig, manifestHistoryLabel, versionOld, "format: 5\n", now.Add(-4*time.Hour))

	rec := htmlRequest(t, s, "/ui/system/maintenance/history")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("page: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	for _, want := range []string{
		"/ui/system/maintenance/history/pages/eins",
		"/ui/system/maintenance/history/plans/zimmer",
		"/ui/system/maintenance/history/config/paperboy",
		"config/pages/eins.yaml",
		"config/plans/zimmer.yaml",
		"config/paperboy.yaml",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the list lacks %q:\n%s", want, body)
		}
	}
}

// TestHistoryObjectShowsVersions shows the versions newest first and one
// version read-only, never the current file.
func TestHistoryObjectShowsVersions(t *testing.T) {
	s, now := planServer(t, testPlan)
	recordVersion(t, s, historyPages, "eins", versionOld, textPage("first"), now.Add(-2*time.Hour))
	recordVersion(t, s, historyPages, "eins", versionNew, textPage("second"), now.Add(-time.Hour))

	body := htmlRequest(t, s, "/ui/system/maintenance/history/pages/eins").Body.String()
	if !strings.Contains(body, "the file exists") || !strings.Contains(body, "eins") {
		t.Fatalf("the object page misses the file state:\n%s", body)
	}
	newest, older := strings.Index(body, ">"+versionNew+"<"), strings.Index(body, ">"+versionOld+"<")
	if newest < 0 || older < 0 || newest > older {
		t.Fatalf("the versions are not newest first:\n%s", body)
	}

	rec := htmlRequest(t, s, "/ui/system/maintenance/history/pages/eins?version="+versionOld)
	if rec.Code != http.StatusOK {
		t.Fatalf("version: %d %s", rec.Code, rec.Body)
	}
	body = rec.Body.String()
	if !strings.Contains(body, "first") {
		t.Fatalf("the version content is missing:\n%s", body)
	}
	if strings.Contains(body, `text: "eins"`) {
		t.Fatalf("the page shows the current file instead of the version:\n%s", body)
	}
}

// TestHistoryRestoreWritesVersion restores an older version, keeps the content
// it replaces as a new version and names the result.
func TestHistoryRestoreWritesVersion(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	path := filepath.Join(cfg.Pages, "eins.yaml")
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	recordVersion(t, s, historyPages, "eins", versionOld, textPage("first"), now.Add(-2*time.Hour))
	recordVersion(t, s, historyPages, "eins", versionNew, textPage("second"), now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/eins",
		url.Values{"version": {versionOld}, "hash": {fileHash(current)}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if loc := rec.Header().Get("Location"); loc != "/ui/system/maintenance/history/pages/eins?restored="+versionOld {
		t.Fatalf("restore redirect: %q", loc)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != textPage("first") {
		t.Fatalf("the file still reads %q", written)
	}
	// The replaced content is a version of its own, newest.
	rows := historyVersionRows(cfg, historyPages, "eins", time.UTC)
	if len(rows) != 3 || rows[0].Hash != fileHash(current) || rows[0].Source != historySourceUI {
		t.Fatalf("the replaced content is not the newest version: %+v", rows)
	}
	body := htmlRequest(t, s, "/ui/system/maintenance/history/pages/eins?restored="+versionOld).Body.String()
	if !strings.Contains(body, "Restored the version of") {
		t.Fatalf("no confirmation:\n%s", body)
	}
}

// TestHistoryRestoreRefusesBrokenVersion keeps the file when the version does
// not read as its kind (ADR 0184).
func TestHistoryRestoreRefusesBrokenVersion(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	path := filepath.Join(cfg.Pages, "eins.yaml")
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	recordVersion(t, s, historyPages, "eins", versionOld, "not: a page\n", now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/eins",
		url.Values{"version": {versionOld}, "hash": {fileHash(current)}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a broken version answers 400: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "does not read as a page") {
		t.Fatalf("no parser hint:\n%s", rec.Body)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(current) {
		t.Fatalf("the file changed: %v %q", err, after)
	}
}

// TestHistoryRestoreRefusesStaleHash leaves the file when it changed after the
// page rendered (ADR 0066).
func TestHistoryRestoreRefusesStaleHash(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	path := filepath.Join(cfg.Pages, "eins.yaml")
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	recordVersion(t, s, historyPages, "eins", versionOld, textPage("first"), now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/eins",
		url.Values{"version": {versionOld}, "hash": {"0000"}})
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale hash: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "changed on disk") {
		t.Fatalf("no conflict hint:\n%s", rec.Body)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(current) {
		t.Fatalf("the file changed: %v %q", err, after)
	}
}

// TestHistoryRestoreCreatesDeletedFile brings back a page whose file is gone,
// because a delete keeps its versions (ADR 0066, 0183).
func TestHistoryRestoreCreatesDeletedFile(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	recordVersion(t, s, historyPages, "weg", versionOld, textPage("restored"), now.Add(-time.Hour))

	list := htmlRequest(t, s, "/ui/system/maintenance/history").Body.String()
	if !strings.Contains(list, "/ui/system/maintenance/history/pages/weg") || !strings.Contains(list, "(deleted)") {
		t.Fatalf("the list does not mark the deleted page:\n%s", list)
	}
	page := htmlRequest(t, s, "/ui/system/maintenance/history/pages/weg").Body.String()
	if !strings.Contains(page, "the file is gone") {
		t.Fatalf("the object page does not say the file is gone:\n%s", page)
	}

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/weg",
		url.Values{"version": {versionOld}, "hash": {historyMissing}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	written, err := os.ReadFile(filepath.Join(cfg.Pages, "weg.yaml"))
	if err != nil || string(written) != textPage("restored") {
		t.Fatalf("the page was not created: %v %q", err, written)
	}
}

// TestHistoryRestorePluginFile validates a plugin file with the plugin parser
// and creates a deleted one.
func TestHistoryRestorePluginFile(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	recordVersion(t, s, historyPlugins, "weather", versionOld, "version: v1.2.3\n", now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/plugins/weather",
		url.Values{"version": {versionOld}, "hash": {historyMissing}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	written, err := os.ReadFile(filepath.Join(cfg.PluginConfigDir, "weather.yaml"))
	if err != nil || string(written) != "version: v1.2.3\n" {
		t.Fatalf("the plugin file was not created: %v %q", err, written)
	}
}

// TestHistoryRestoreReadOnly answers a restore on a read-only tree with 403
// and never with 500 (ADR 0184, 0187). The test skips as root, which can write
// anyway.
func TestHistoryRestoreReadOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no directory write permission bit")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores the permission of the directory")
	}
	s, now := planServer(t, testPlan)
	cfg := s.config()
	path := filepath.Join(cfg.Pages, "eins.yaml")
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	recordVersion(t, s, historyPages, "eins", versionOld, textPage("first"), now.Add(-time.Hour))
	if err := os.Chmod(cfg.Pages, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(cfg.Pages, 0o755)

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/eins",
		url.Values{"version": {versionOld}, "hash": {fileHash(current)}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a read-only tree answers 403: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "read-only") {
		t.Fatalf("no read-only hint:\n%s", rec.Body)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(current) {
		t.Fatalf("the file changed: %v %q", err, after)
	}
}

// TestHistoryRestoreRefusesMissingFileWhenTheFormSawOne answers 409 when the
// file is gone although the page showed it.
func TestHistoryRestoreRefusesMissingFileWhenTheFormSawOne(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	path := filepath.Join(cfg.Pages, "eins.yaml")
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	recordVersion(t, s, historyPages, "eins", versionOld, textPage("first"), now.Add(-time.Hour))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/eins",
		url.Values{"version": {versionOld}, "hash": {fileHash(current)}})
	if rec.Code != http.StatusConflict {
		t.Fatalf("a removed file: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the restore created the file anyway")
	}
}

// TestHistoryRestoreDisplayValidatesTheProfile refuses a display type the
// loader would reject, like the editor does (ADR 0184).
func TestHistoryRestoreDisplayValidatesTheProfile(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	recordVersion(t, s, historyDisplays, "neu", versionOld, "kind: image\nsize: [800, 480]\n", now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/displays/neu",
		url.Values{"version": {versionOld}, "hash": {historyMissing}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "ppi is required") {
		t.Fatalf("display without ppi: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(cfg.DisplaysDir, "neu.yaml")); !os.IsNotExist(err) {
		t.Fatal("the restore wrote the display type anyway")
	}
}

// TestHistoryRestoreDeviceChecksTheMAC refuses a device whose MAC another
// device already uses, like the editor does (ADR 0066).
func TestHistoryRestoreDeviceChecksTheMAC(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	recordVersion(t, s, historyDevices, "zwei", versionOld,
		"display_type: small\nmac: AA:BB:CC:DD:EE:01\n", now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/devices/zwei",
		url.Values{"version": {versionOld}, "hash": {historyMissing}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "already used by test") {
		t.Fatalf("duplicate MAC: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(cfg.DevicesDir, "zwei.yaml")); !os.IsNotExist(err) {
		t.Fatal("the restore wrote the device anyway")
	}
}

// TestHistoryRestoreDeviceAndPlan covers the remaining kinds: a device with a
// free MAC and a plan are written.
func TestHistoryRestoreDeviceAndPlan(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	recordVersion(t, s, historyDevices, "zwei", versionOld,
		"display_type: small\nmac: AA:BB:CC:DD:EE:09\n", now.Add(-time.Hour))
	recordVersion(t, s, historyPlans, "zimmer", versionOld, testPlan, now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/devices/zwei",
		url.Values{"version": {versionOld}, "hash": {historyMissing}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("device restore: %d %s", rec.Code, rec.Body)
	}
	written, err := os.ReadFile(filepath.Join(cfg.DevicesDir, "zwei.yaml"))
	if err != nil {
		t.Fatalf("the device was not created: %v", err)
	}
	if f, err := parseDeviceFile(written); err != nil || f.MAC != "AA:BB:CC:DD:EE:09" {
		t.Fatalf("the device does not read back: %v %q", err, written)
	}

	planPath := filepath.Join(cfg.Plans, "zimmer.yaml")
	current, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	older := "pages: [eins, zwei]\nrefresh: {default: 1h}\n"
	recordVersion(t, s, historyPlans, "zimmer", versionNew, older, now.Add(-time.Minute))
	rec = formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/plans/zimmer",
		url.Values{"version": {versionNew}, "hash": {fileHash(current)}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("plan restore: %d %s", rec.Code, rec.Body)
	}
	if restored, err := os.ReadFile(planPath); err != nil || string(restored) != older {
		t.Fatalf("the plan does not read back: %v %q", err, restored)
	}
}

// TestHistoryRestoreManifest writes the manifest back through the manifest
// check.
func TestHistoryRestoreManifest(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	manifest := "format: 5\ntimezone: UTC\n"
	recordVersion(t, s, historyConfig, manifestHistoryLabel, versionOld, manifest, now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/config/paperboy",
		url.Values{"version": {versionOld}, "hash": {historyMissing}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("manifest restore: %d %s", rec.Code, rec.Body)
	}
	written, err := os.ReadFile(cfg.ManifestPath())
	if err != nil || string(written) != manifest {
		t.Fatalf("the manifest was not written: %v %q", err, written)
	}
}

// TestHistoryVersionStatus separates a missing version from one that exists
// but does not read: 404 against 500, on GET and POST alike.
func TestHistoryVersionStatus(t *testing.T) {
	s, _ := planServer(t, testPlan)
	cfg := s.config()
	recordVersion(t, s, historyPages, "eins", versionOld, textPage("first"), time.Now().Add(-time.Hour))
	// A metadata file without content: the version lists, but does not read.
	broken := filepath.Join(historyDir(cfg, historyPages, "eins"), versionNew+".json")
	if err := os.WriteFile(broken, []byte(`{"time":"2026-10-21T06:00:00Z","source":"ui"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if rec := htmlRequest(t, s, "/ui/system/maintenance/history/pages/eins?version=1700000000000000099"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing version: %d", rec.Code)
	}
	if rec := htmlRequest(t, s, "/ui/system/maintenance/history/pages/eins?version="+versionNew); rec.Code != http.StatusInternalServerError {
		t.Fatalf("unreadable version: %d", rec.Code)
	}
	if rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/eins",
		url.Values{"version": {"1700000000000000099"}, "hash": {historyMissing}}); rec.Code != http.StatusNotFound {
		t.Fatalf("missing version on POST: %d", rec.Code)
	}
	if rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/eins",
		url.Values{"version": {versionNew}, "hash": {historyMissing}}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("unreadable version on POST: %d", rec.Code)
	}
}

// TestHistoryRestoreRefusesAnAppearedFile answers 409 when the page showed a
// missing file and the file exists at the restore.
func TestHistoryRestoreRefusesAnAppearedFile(t *testing.T) {
	s, now := planServer(t, testPlan)
	recordVersion(t, s, historyPages, "eins", versionOld, textPage("first"), now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/eins",
		url.Values{"version": {versionOld}, "hash": {historyMissing}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "changed on disk") {
		t.Fatalf("an appeared file: %d %s", rec.Code, rec.Body)
	}
}

// TestHistoryRestorePageVariant parses a variant with the variant parser.
func TestHistoryRestorePageVariant(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	variant := "kind: image\ngrid: [1, 1]\ncells: [{widget: paperboy/text, args: {text: x}}]\n"
	recordVersion(t, s, historyPages, "eins.gross", versionOld, variant, now.Add(-time.Hour))

	rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/history/pages/eins.gross",
		url.Values{"version": {versionOld}, "hash": {historyMissing}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(cfg.Pages, "eins.gross.yaml")); err != nil {
		t.Fatalf("the variant was not created: %v", err)
	}
}

// TestHistoryRejectsUnknownTarget refuses a kind or a label that is not a
// history object, so no path leaves state/history/.
func TestHistoryRejectsUnknownTarget(t *testing.T) {
	s, _ := planServer(t, testPlan)
	for _, path := range []string{
		"/ui/system/maintenance/history/pages/..%2F..%2Fpaperboy",
		"/ui/system/maintenance/history/unknown/thing",
		"/ui/system/maintenance/history/config/other",
	} {
		rec := htmlRequest(t, s, path)
		if rec.Code != http.StatusSeeOther {
			t.Errorf("%s: %d, want a redirect", path, rec.Code)
		}
		if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "/ui/system/maintenance/history?error=") {
			t.Errorf("%s: redirect %q", path, loc)
		}
	}
}

// TestMaintenanceLinksOrphanVersions opens the versions of a deleted object
// from the cleanup card (ADR 0154).
func TestMaintenanceLinksOrphanVersions(t *testing.T) {
	s, now := planServer(t, testPlan)
	recordVersion(t, s, historyPages, "gone", versionOld, textPage("old"), now.Add(-time.Hour))

	body := htmlRequest(t, s, "/ui/system/maintenance?preview=backups").Body.String()
	if !strings.Contains(body, "/ui/system/maintenance/history/pages/gone") {
		t.Fatalf("the orphan has no versions link:\n%s", body)
	}
	if !strings.Contains(body, "/ui/system/maintenance/history") {
		t.Fatalf("the card does not link the history:\n%s", body)
	}
}
