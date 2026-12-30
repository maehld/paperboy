package paperboy

import (
	"crypto/md5"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/semver"
)

func TestFirmwareVersions(t *testing.T) {
	a, _ := semver.Parse("0.10.0")
	b, _ := semver.Parse("0.9.2")
	if semver.Compare(a, b) <= 0 {
		t.Fatal("0.10.0 must be higher than 0.9.2")
	}
	c, _ := semver.Parse("1.2")
	d, _ := semver.Parse("1.2.0")
	if semver.Compare(c, d) != 0 {
		t.Fatal("missing parts count as zero")
	}
	// A prerelease is lower than the image it precedes (ADR 0089).
	if rc, _ := semver.Parse("0.10.0-rc.1"); semver.Compare(rc, a) >= 0 {
		t.Fatal("0.10.0-rc.1 must be lower than 0.10.0")
	}
	for _, name := range []string{
		"sticky-0.4.0.ota.bin", "sticky-1..2.bin", "sticky-1.0.bin.txt", "sticky-v1.0.bin.old",
		"sticky-other-v1.0.0.bin", "sticky-idf-v.bin", "sticky-esphome-v.bin",
		"sticky-esphome-v0.10.0.bin", "sticky-esphome-0.10.0.bin", "sticky-v0.10.0.bin", "sticky-0.10.0.bin",
	} {
		if _, _, ok := parseFirmwareName("sticky", firmwareFamilyIDF, name); ok {
			t.Fatalf("%s must be rejected", name)
		}
	}
	// Own firmware images carry the family segment (ADR 0232).
	for _, name := range []string{"sticky-idf-v0.4.0.bin", "sticky-idf-0.4.0.bin"} {
		info, ok := parseFirmwareFileName(name)
		if !ok || info.Hardware != "sticky" || info.Family != firmwareFamilyIDF || info.Version != "0.4.0" {
			t.Fatalf("%s: %+v %v", name, info, ok)
		}
	}
	if v, _, ok := parseFirmwareName("sticky", firmwareFamilyIDF, "sticky-idf-v0.4.0.bin"); !ok || v != "0.4.0" {
		t.Fatalf("family parse: %q %v", v, ok)
	}
	if _, _, ok := parseFirmwareName("sticky", "esphome", "sticky-idf-v0.4.0.bin"); ok {
		t.Fatal("an idf image is no esphome image")
	}
	if _, _, ok := parseFirmwareName("sticky", firmwareFamilyIDF, "sticky-esphome-v0.10.0.bin"); ok {
		t.Fatal("an esphome image is no IDF image")
	}
	if info, ok := parseFirmwareFileName("notes.txt"); ok {
		t.Fatalf("notes.txt is no image: %+v", info)
	}
	// A pin names the version with or without the v, a prerelease included.
	for _, pin := range []string{"v0.10.0", "0.10.0"} {
		if p, ok := pinVersion(pin); !ok || semver.Compare(p, a) != 0 {
			t.Fatalf("pin %q: %v", pin, p)
		}
	}
	if p, ok := pinVersion("v0.10.0-rc.1"); !ok || p.String() != "0.10.0-rc.1" {
		t.Fatalf("prerelease pin: %v %v", p, ok)
	}
	if _, ok := pinVersion(""); ok {
		t.Fatal("an empty pin is no pin")
	}
	if _, ok := pinVersion("nope"); ok {
		t.Fatal("an invalid pin must be ignored")
	}
}

// firmwareBaseServer is a plan server with updates on and no firmware files.
func firmwareBaseServer(t *testing.T) (*Server, *testDevice) {
	t.Helper()
	s, _ := planServer(t, testPlan)
	s.config().Firmware = FirmwareConfig{Update: firmwareAuto}
	dev := planDevice(t, s)
	dev.req.Battery = &syncBattery{Volts: 3.9}
	return s, dev
}

// firmwareServer is a plan server with updates on and three files in the flat
// firmware directory: two images and one ignored name.
func firmwareServer(t *testing.T) (*Server, *testDevice) {
	t.Helper()
	s, dev := firmwareBaseServer(t)
	dir := s.config().FirmwareDir
	priv := testOTAKey(t)
	writeSignedIDFImage(t, dir, "sticky", "0.9.2", "old image", priv)
	writeSignedIDFImage(t, dir, "sticky", "0.10.0", "new image", priv)
	writePageFile(t, filepath.Join(dir, "notes.txt"), "not an image")
	return s, dev
}

func offerOf(out map[string]any) map[string]any {
	offer, _ := out["firmware"].(map[string]any)
	return offer
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestFirmwareOfferAndDownload(t *testing.T) {
	logs := captureLog(t)
	s, dev := firmwareServer(t)
	offer := offerOf(displayPage(t, s, dev))
	if offer == nil || offer["version"] != "0.10.0" || offer["path"] != "/firmware/sticky-idf-v0.10.0.bin" ||
		offer["md5"] != md5Hex("new image") || offer["family"] != firmwareFamilyIDF {
		t.Fatalf("offer: %v", offer)
	}
	if _, ok := offer["manifest"].(map[string]any); !ok {
		t.Fatalf("offer lacks manifest: %v", offer)
	}
	rec := fetchImage(t, s, offer["path"].(string))
	if rec.Code != 200 || rec.Body.String() != "new image" {
		t.Fatalf("download: %d %q", rec.Code, rec.Body)
	}
	for _, path := range []string{"/firmware/notes.txt", "/firmware/sticky-idf-v9.9.bin",
		"/firmware/Sticky-idf-v0.10.0.bin", "/firmware/..%2fsticky-idf-v0.10.0.bin"} {
		if rec := fetchImage(t, s, path); rec.Code != 404 {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}
	info := deviceInfoOf(t, s)
	if info["firmware_status"] != fwOffered || info["firmware_available"] != "0.10.0" || info["firmware"] != "0.4.0" {
		t.Fatalf("devices API: %v", info)
	}
	if body := htmlRequest(t, s, "/ui/system/firmware").Body.String(); !strings.Contains(body, "notes.txt") {
		t.Fatalf("downloads page: %s", body)
	}
	if body := htmlRequest(t, s, "/ui/devices/test").Body.String(); !strings.Contains(body, "0.4.0 → 0.10.0 · offered") {
		t.Fatalf("device card: %s", body)
	}
	if !strings.Contains(logs(), "firmware file ignored") {
		t.Fatal("ignored file must be logged")
	}

	// The device reboots into the new version: the offer is settled.
	dev.req.Firmware = "0.10.0"
	if offer := offerOf(displayPage(t, s, dev)); offer != nil {
		t.Fatalf("no offer for the current version: %v", offer)
	}
	if info := deviceInfoOf(t, s); info["firmware_status"] != fwCurrent || info["firmware_pending"] != nil {
		t.Fatalf("after the update: %v", info)
	}
	if !strings.Contains(logs(), "firmware updated") {
		t.Fatal("successful update must be logged")
	}
}

// TestFirmwareIgnoresESPhomeAndLegacyNames keeps esphome and legacy names out
// of offers, downloads and the image list.
func TestFirmwareIgnoresESPhomeAndLegacyNames(t *testing.T) {
	logs := captureLog(t)
	s, dev := firmwareServer(t)
	dir := s.config().FirmwareDir
	writePageFile(t, filepath.Join(dir, "sticky-esphome-v0.11.0.bin"), "esphome image")
	writePageFile(t, filepath.Join(dir, "sticky-v0.12.0.bin"), "legacy image")
	offer := offerOf(displayPage(t, s, dev))
	if offer == nil || offer["version"] != "0.10.0" || offer["path"] != "/firmware/sticky-idf-v0.10.0.bin" ||
		offer["family"] != firmwareFamilyIDF {
		t.Fatalf("offer must ignore esphome and legacy files: %v", offer)
	}
	for _, path := range []string{"/firmware/sticky-esphome-v0.11.0.bin", "/firmware/sticky-v0.12.0.bin"} {
		if rec := fetchImage(t, s, path); rec.Code != 404 {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}
	body := htmlRequest(t, s, "/ui/system/firmware").Body.String()
	if strings.Contains(body, "sticky-esphome-v0.11.0.bin</td>") || strings.Contains(body, "sticky-v0.12.0.bin</td>") {
		t.Fatalf("ignored images must not be listed: %s", body)
	}
	if !strings.Contains(body, "sticky-esphome-v0.11.0.bin") || !strings.Contains(logs(), "firmware file ignored") {
		t.Fatal("ignored files must be reported")
	}
}

// TestFirmwareOldLayout verifies that an instance with firmware/<hardware>/
// keeps working and that a flat file wins the same version (ADR 0060).
func TestFirmwareOldLayout(t *testing.T) {
	s, dev := firmwareServer(t)
	dir := s.config().FirmwareDir
	priv := testOTAKey(t)
	writeSignedIDFImage(t, filepath.Join(dir, "sticky"), "sticky", "0.11.0", "nested image", priv)
	if offer := offerOf(displayPage(t, s, dev)); offer == nil || offer["version"] != "0.11.0" ||
		offer["path"] != "/firmware/sticky-idf-v0.11.0.bin" {
		t.Fatalf("nested image must be offered: %v", offer)
	}
	if rec := fetchImage(t, s, "/firmware/sticky-idf-v0.11.0.bin"); rec.Code != 200 || rec.Body.String() != "nested image" {
		t.Fatalf("nested download: %d %q", rec.Code, rec.Body)
	}
	// The same version flat wins.
	writeSignedIDFImage(t, dir, "sticky", "0.11.0", "flat image", priv)
	if offer := offerOf(displayPage(t, s, dev)); offer == nil || offer["md5"] != md5Hex("flat image") {
		t.Fatalf("flat file must win the tie: %v", offer)
	}
	if body := htmlRequest(t, s, "/ui/system/firmware").Body.String(); !strings.Contains(body, "sticky/ (old layout)") {
		t.Fatal("the old directory must be reported")
	}
}

// TestFirmwarePin verifies that a pinned version is offered even when a higher
// image lies in the directory: the pin is the rollback switch (ADR 0188).
func TestFirmwarePin(t *testing.T) {
	s, dev := firmwareServer(t)
	s.config().Devices[0].FirmwarePin = "v0.9.2"
	if offer := offerOf(displayPage(t, s, dev)); offer == nil || offer["version"] != "0.9.2" {
		t.Fatalf("pinned offer: %v", offer)
	}
	if info := deviceInfoOf(t, s); info["firmware_available"] != "0.9.2" {
		t.Fatalf("pinned availability: %v", info)
	}
	// A pinned image the device already runs offers nothing.
	dev.req.Firmware = "0.9.2"
	if offer := offerOf(displayPage(t, s, dev)); offer != nil {
		t.Fatalf("no offer for the pinned version: %v", offer)
	}
}

// TestFirmwareImagesOfUnknownHardwareAreValid verifies that an image of a
// hardware type without a display type of that name is not reported as ignored:
// the download installs every image of a bundle (ADR 0061), and the file name
// follows the hardware a device reports, not the display type's label.
func TestFirmwareImagesOfUnknownHardwareAreValid(t *testing.T) {
	s, _ := firmwareServer(t)
	writeSignedIDFImage(t, s.config().FirmwareDir, "esp32-lcd2004", "1.0.0", "image", testOTAKey(t))
	body := htmlRequest(t, s, "/ui/system/firmware").Body.String()
	if !strings.Contains(body, "esp32-lcd2004-idf-v1.0.0.bin") {
		t.Fatalf("a valid image is not listed: %s", body)
	}
	// Only the file that is no image is reported as ignored.
	_, issues, ok := strings.Cut(body, "Ignored firmware files")
	if !ok || !strings.Contains(issues, "notes.txt") || strings.Contains(issues, "esp32-lcd2004-idf-v1.0.0.bin") {
		t.Fatalf("ignored files: %s", body)
	}
}

func TestFirmwareStopsAfterFailures(t *testing.T) {
	logs := captureLog(t)
	s, dev := firmwareServer(t)
	for attempt := 1; attempt <= firmwareFailureLimit; attempt++ {
		if offerOf(displayPage(t, s, dev)) == nil {
			t.Fatalf("attempt %d: offer expected", attempt)
		}
	}
	// The third offer is answered with the old version again: three failures.
	if offer := offerOf(displayPage(t, s, dev)); offer != nil {
		t.Fatalf("offer after %d failures: %v", firmwareFailureLimit, offer)
	}
	info := deviceInfoOf(t, s)
	if info["firmware_status"] != fwFailed || info["firmware_failures"] != float64(firmwareFailureLimit) {
		t.Fatalf("failed status: %v", info)
	}
	if !strings.Contains(logs(), "firmware update failed") || !strings.Contains(logs(), "failed 3 times") {
		t.Fatalf("failures must be logged: %s", logs())
	}
	// A changed image is offered again.
	path := writeSignedIDFImage(t, s.config().FirmwareDir, "sticky", "0.10.0", "fixed image", testOTAKey(t))
	stamp := time.Now().Add(time.Minute)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if offer := offerOf(displayPage(t, s, dev)); offer == nil || offer["md5"] != md5Hex("fixed image") {
		t.Fatalf("changed image must be offered: %v", offer)
	}
}

func TestFirmwareOfferConditions(t *testing.T) {
	s, dev := firmwareServer(t)

	s.config().Firmware.Update = firmwareOff
	if offerOf(displayPage(t, s, dev)) != nil {
		t.Fatal("no offer with updates off")
	}
	if info := deviceInfoOf(t, s); info["firmware_status"] != fwAvailable {
		t.Fatalf("updates off: %v", info)
	}
	s.config().Firmware.Update = firmwareAuto

	s.config().Devices[0].Hold = true
	if offerOf(displayPage(t, s, dev)) != nil {
		t.Fatal("no offer for a held device")
	}
	if info := deviceInfoOf(t, s); info["firmware_status"] != fwHeld {
		t.Fatalf("held: %v", info)
	}
	s.config().Devices[0].Hold = false

	dev.req.Battery = &syncBattery{Volts: 3.5}
	if offerOf(displayPage(t, s, dev)) != nil {
		t.Fatal("no offer below min_battery_volts")
	}
	dev.req.Battery = nil
	if offerOf(displayPage(t, s, dev)) != nil {
		t.Fatal("no offer without a battery reading")
	}
	warning := 15.0
	dev.req.Battery = &syncBattery{Volts: 3.9, Percent: &warning}
	if offerOf(displayPage(t, s, dev)) != nil {
		t.Fatal("no offer at battery warning level")
	}
	full := 40.0
	dev.req.Battery = &syncBattery{Volts: 3.9, Percent: &full}
	if offerOf(displayPage(t, s, dev)) == nil {
		t.Fatal("offer once every condition holds")
	}

	// A lower version is a deliberate rollback and offered as well.
	for _, ext := range []string{"", ".manifest"} {
		if err := os.Remove(filepath.Join(s.config().FirmwareDir, "sticky-idf-v0.10.0.bin"+ext)); err != nil {
			t.Fatal(err)
		}
	}
	dev.req.Firmware = "0.10.0"
	if offer := offerOf(displayPage(t, s, dev)); offer == nil || offer["version"] != "0.9.2" {
		t.Fatalf("rollback offer: %v", offer)
	}
	// Hardware without images offers nothing.
	for _, ext := range []string{"", ".manifest"} {
		if err := os.Remove(filepath.Join(s.config().FirmwareDir, "sticky-idf-v0.9.2.bin"+ext)); err != nil {
			t.Fatal(err)
		}
	}
	if offerOf(displayPage(t, s, dev)) != nil {
		t.Fatal("no offer without images")
	}
	if info := deviceInfoOf(t, s); info["firmware_status"] != fwNone {
		t.Fatalf("no images: %v", info)
	}
}

// TestFirmwareGateUsesCurrentBatteryReading verifies that a stored high
// percentage does not open the update gate when the sync reports no battery.
func TestFirmwareGateUsesCurrentBatteryReading(t *testing.T) {
	s, dev := firmwareServer(t)
	high := 80.0
	dev.req.Battery = &syncBattery{Volts: 3.9, Percent: &high}
	if offerOf(displayPage(t, s, dev)) == nil {
		t.Fatal("a fresh high battery reading must allow an offer")
	}
	// The state keeps the last percentage, but the gate must not use it.
	dev.req.Battery = nil
	if offer := offerOf(displayPage(t, s, dev)); offer != nil {
		t.Fatalf("a sync without battery must not offer an update: %v", offer)
	}
	// A fresh low voltage blocks as well, whatever the stored percentage says.
	dev.req.Battery = &syncBattery{Volts: 3.5}
	if offer := offerOf(displayPage(t, s, dev)); offer != nil {
		t.Fatalf("a fresh low battery reading must block the offer: %v", offer)
	}
}

// TestSyncInvalidKeyDoesNotReadFirmware rejects an unknown key before the
// firmware directory is scanned.
func TestSyncInvalidKeyDoesNotReadFirmware(t *testing.T) {
	logs := captureLog(t)
	s, _ := firmwareServer(t)
	rec := syncRaw(t, s, "bogus-key", `{"reason":"timer","hardware":"sticky","firmware":"0.4.0","family":"idf"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sync with unknown key: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(logs(), "firmware file ignored") {
		t.Fatalf("unknown key scanned the firmware directory:\n%s", logs())
	}
	if !strings.Contains(logs(), "sync with unknown key") {
		t.Fatalf("the unknown key is not logged:\n%s", logs())
	}
}

// TestFirmwarePinWithoutImage offers nothing and names the pin once in the log
// (ADR 0188). A typo in the device file must not disable updates silently.
func TestFirmwarePinWithoutImage(t *testing.T) {
	logs := captureLog(t)
	s, dev := firmwareServer(t)
	s.config().Devices[0].FirmwarePin = "v9.9.9"
	if offer := offerOf(displayPage(t, s, dev)); offer != nil {
		t.Fatalf("a pin without an image offers nothing: %v", offer)
	}
	displayPage(t, s, dev)
	if n := strings.Count(logs(), "firmware pin has no image"); n != 1 {
		t.Fatalf("the log names the pin %d times:\n%s", n, logs())
	}
	// The note clears once the image exists, and the pin offers it.
	writeSignedIDFImage(t, s.config().FirmwareDir, "sticky", "9.9.9", "pinned image", testOTAKey(t))
	if offer := offerOf(displayPage(t, s, dev)); offer == nil || offer["version"] != "9.9.9" {
		t.Fatalf("the pin must offer its image once it exists: %v", offer)
	}
}
