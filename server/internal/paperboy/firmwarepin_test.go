package paperboy

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/maehld/paperboy/server/internal/semver"
)

// pinManifest carries the instance-wide pin of ADR 0060, which ADR 0188 moved
// to the device files.
const pinManifest = `# the manifest
format: 6
timezone: UTC
firmware:
  update: auto
  version: v0.9.2
`

// pinServer builds an instance with one unpinned device, one held device and
// one device with its own pin.
func pinServer(t *testing.T) *Server {
	t.Helper()
	return configEditorServer(t, pinManifest, map[string]string{
		"devices/a.yaml": "display_type: small\nmac: \"AA:BB:CC:DD:EE:0A\"\n",
		"devices/b.yaml": "display_type: small\nmac: \"AA:BB:CC:DD:EE:0B\"\nfirmware: hold\n",
		"devices/c.yaml": "display_type: small\nmac: \"AA:BB:CC:DD:EE:0C\"\nfirmware: v1.0.0\n",
	})
}

// TestFirmwarePinHintMatchesHardware checks that a device pin marks only the
// image of the device's hardware and family (ADR 0188), not every image of
// that version.
func TestFirmwarePinHintMatchesHardware(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"devices/e1003.yaml":  "display_type: small\nmac: \"AA:BB:CC:DD:EE:01\"\nfirmware: v0.5.11\n",
		"devices/sticky.yaml": "display_type: small\nmac: \"AA:BB:CC:DD:EE:02\"\nfirmware: v0.5.11\n",
	})
	dir := s.config().FirmwareDir
	priv := testOTAKey(t)
	for _, hw := range []string{"e1001", "e1003", "esp32-lcd2004", "sticky"} {
		writeSignedIDFImage(t, dir, hw, "0.5.11", "image", priv)
	}
	for mac, hardware := range map[string]string{
		"AA:BB:CC:DD:EE:01": "e1003",
		"AA:BB:CC:DD:EE:02": "sticky",
	} {
		key, err := deviceStateKey(mac)
		if err != nil {
			t.Fatal(err)
		}
		writeDeviceState(t, s, key, &deviceState{Hardware: hardware, FirmwareFamily: firmwareFamilyIDF})
	}
	body := htmlRequest(t, s, "/ui/system/firmware").Body.String()
	row := func(hardware string) string {
		marker := `<td data-label="Hardware">` + hardware + `</td>`
		_, rest, ok := strings.Cut(body, marker)
		if !ok {
			t.Fatalf("firmware page lacks %s: %s", hardware, body)
		}
		row, _, _ := strings.Cut(rest, "</tr>")
		return marker + row
	}
	if got := row("e1003"); !strings.Contains(got, "(pinned by e1003)") {
		t.Fatalf("e1003 row lacks its pin: %s", got)
	}
	if got := row("sticky"); !strings.Contains(got, "(pinned by sticky)") || strings.Contains(got, "e1003") {
		t.Fatalf("sticky row: %s", got)
	}
	for _, hardware := range []string{"e1001", "esp32-lcd2004"} {
		if got := row(hardware); strings.Contains(got, "pinned by") {
			t.Fatalf("%s row must not be pinned: %s", hardware, got)
		}
	}
}

// TestDevicesPinningMatchesFamily keeps an image of another family unmarked.
func TestDevicesPinningMatchesFamily(t *testing.T) {
	const mac = "AA:BB:CC:DD:EE:01"
	cfg := &Config{Devices: []Device{{ID: "e1003", MAC: mac, FirmwarePin: "v0.5.11"}}}
	key, err := deviceStateKey(mac)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]*deviceState{key: {Hardware: "e1003", FirmwareFamily: firmwareFamilyIDF}}
	ver, ok := semver.Parse("0.5.11")
	if !ok {
		t.Fatal("invalid test version")
	}
	other := &firmwareImage{Hardware: "e1003", Family: "esphome", Version: "0.5.11", ver: ver}
	if ids := devicesPinning(cfg, states, other); len(ids) != 0 {
		t.Fatalf("wrong family pinned: %v", ids)
	}
	own := &firmwareImage{Hardware: "e1003", Family: firmwareFamilyIDF, Version: "0.5.11", ver: ver}
	if ids := devicesPinning(cfg, states, own); len(ids) != 1 || ids[0] != "e1003" {
		t.Fatalf("own family pin: %v", ids)
	}
}

// TestPinDevicesMovesTheInstancePin moves the pin to the unpinned device, keeps
// hold and an own pin, and removes the key from the manifest (ADR 0188).
func TestPinDevicesMovesTheInstancePin(t *testing.T) {
	s := pinServer(t)
	cfg := s.config()
	body := htmlRequest(t, s, "/ui/config").Body.String()
	if !strings.Contains(body, "has no effect any more") || !strings.Contains(body, "/ui/config/pin-devices") {
		t.Fatalf("the editor does not offer the move:\n%s", body)
	}

	rec := formRequest(t, s, http.MethodPost, "/ui/config/pin-devices",
		url.Values{"hash": {fileHash([]byte(mustReadFile(t, cfg.ManifestPath())))}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/config?pinned=1" {
		t.Fatalf("move: %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	a := mustReadFile(t, filepath.Join(cfg.DevicesDir, "a.yaml"))
	if !strings.Contains(a, "firmware: v0.9.2") {
		t.Fatalf("the unpinned device did not get the pin:\n%s", a)
	}
	b := mustReadFile(t, filepath.Join(cfg.DevicesDir, "b.yaml"))
	if !strings.Contains(b, "firmware: hold") || strings.Contains(b, "v0.9.2") {
		t.Fatalf("hold must stay:\n%s", b)
	}
	c := mustReadFile(t, filepath.Join(cfg.DevicesDir, "c.yaml"))
	if !strings.Contains(c, "firmware: v1.0.0") {
		t.Fatalf("an own pin must stay:\n%s", c)
	}
	manifest := mustReadFile(t, cfg.ManifestPath())
	if strings.Contains(manifest, "version") || !strings.Contains(manifest, "update: auto") {
		t.Fatalf("manifest:\n%s", manifest)
	}
	if !strings.Contains(manifest, "# the manifest") {
		t.Fatalf("comments must survive:\n%s", manifest)
	}
	for _, dir := range []string{
		filepath.Join(cfg.HistoryDir, "devices", "a"),
		filepath.Join(cfg.HistoryDir, "config"),
	} {
		if files, _ := filepath.Glob(filepath.Join(dir, "*.yaml")); len(files) != 1 {
			t.Fatalf("%s: history versions %v", dir, files)
		}
	}
	// The page no longer offers a move.
	if body := htmlRequest(t, s, "/ui/config").Body.String(); strings.Contains(body, "/ui/config/pin-devices") {
		t.Fatalf("the move is still offered:\n%s", body)
	}
}

// TestPinDevicesRefusesAStaleHash leaves every file when the manifest changed
// after the page rendered (ADR 0066).
func TestPinDevicesRefusesAStaleHash(t *testing.T) {
	s := pinServer(t)
	cfg := s.config()
	before := mustReadFile(t, filepath.Join(cfg.DevicesDir, "a.yaml"))

	rec := formRequest(t, s, http.MethodPost, "/ui/config/pin-devices", url.Values{"hash": {"0000"}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "changed on disk") {
		t.Fatalf("stale hash: %d %s", rec.Code, rec.Body)
	}
	if after := mustReadFile(t, filepath.Join(cfg.DevicesDir, "a.yaml")); after != before {
		t.Fatalf("a refused move changed the device:\n%s", after)
	}
}

// TestPinDevicesReadOnly answers 403 before the first write. The test skips as
// root, which can write anyway.
func TestPinDevicesReadOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no directory write permission bit")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores the permission of the directory")
	}
	s := pinServer(t)
	cfg := s.config()
	before := mustReadFile(t, filepath.Join(cfg.DevicesDir, "a.yaml"))
	if err := os.Chmod(cfg.DevicesDir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(cfg.DevicesDir, 0o755)

	rec := formRequest(t, s, http.MethodPost, "/ui/config/pin-devices",
		url.Values{"hash": {fileHash([]byte(mustReadFile(t, cfg.ManifestPath())))}})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "read-only") {
		t.Fatalf("read-only: %d %s", rec.Code, rec.Body)
	}
	if after := mustReadFile(t, filepath.Join(cfg.DevicesDir, "a.yaml")); after != before {
		t.Fatalf("a refused move changed the device:\n%s", after)
	}
}

// TestDeviceEditorListsFirmwareVersions offers the images on disk, newest
// first, and marks a version without an image for the reported hardware
// (ADR 0188).
func TestDeviceEditorListsFirmwareVersions(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"devices/a.yaml": "display_type: small\nmac: \"AA:BB:CC:DD:EE:0A\"\n",
	})
	dir := s.config().FirmwareDir
	priv := testOTAKey(t)
	writeSignedIDFImage(t, dir, "sticky", "1.2.0", "image", priv)
	writeSignedIDFImage(t, dir, "e1001", "1.3.0", "image", priv)
	key, err := deviceStateKey("AA:BB:CC:DD:EE:0A")
	if err != nil {
		t.Fatal(err)
	}
	writeDeviceState(t, s, key, &deviceState{Hardware: "sticky", FirmwareFamily: firmwareFamilyIDF})

	var doc editorDevice
	rec := request(t, s, http.MethodGet, "/api/devices/a", nil, &doc)
	if rec.Code != http.StatusOK {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if len(doc.FirmwareVersions) != 2 || doc.FirmwareVersions[0].Version != "1.3.0" ||
		doc.FirmwareVersions[1].Version != "1.2.0" {
		t.Fatalf("versions: %+v", doc.FirmwareVersions)
	}
	if doc.FirmwareVersions[0].Image || !doc.FirmwareVersions[1].Image {
		t.Fatalf("image flags for sticky: %+v", doc.FirmwareVersions)
	}
	if doc.Hardware != "sticky" {
		t.Fatalf("hardware: %q", doc.Hardware)
	}
}
