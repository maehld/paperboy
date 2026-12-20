package paperboy

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// TestFirmwareOffersByFamily checks that hardware and family key the images
// and that the offer names the image family (ADR 0232).
func TestFirmwareOffersByFamily(t *testing.T) {
	s, dev := firmwareServer(t)
	dir := s.config().FirmwareDir
	priv := testOTAKey(t)
	writeSignedIDFImage(t, dir, "sticky", "0.10.0", "own image", priv)
	writePageFile(t, filepath.Join(dir, "sticky-esphome-v0.10.0.bin"), "esphome image")

	// An ESPHome device without the marker gets the esphome image.
	offer := offerOf(displayPage(t, s, dev))
	if offer == nil || offer["version"] != "0.10.0" || offer["path"] != "/firmware/sticky-esphome-v0.10.0.bin" ||
		offer["family"] != firmwareFamilyESPHome || offer["md5"] != md5Hex("esphome image") {
		t.Fatalf("esphome offer: %v", offer)
	}
	if _, has := offer["manifest"]; has {
		t.Fatalf("esphome offer carries no manifest: %v", offer)
	}

	// Own firmware gets its own image, family and signed manifest.
	dev.req.Family = firmwareFamilyIDF
	offer = offerOf(displayPage(t, s, dev))
	if offer == nil || offer["version"] != "0.10.0" || offer["path"] != "/firmware/sticky-idf-v0.10.0.bin" ||
		offer["family"] != firmwareFamilyIDF || offer["md5"] != md5Hex("own image") {
		t.Fatalf("idf offer: %v", offer)
	}
	if _, ok := offer["manifest"].(map[string]any); !ok {
		t.Fatalf("idf offer lacks manifest: %v", offer)
	}
	if rec := fetchImage(t, s, offer["path"].(string)); rec.Code != http.StatusOK || rec.Body.String() != "own image" {
		t.Fatalf("idf download: %d %q", rec.Code, rec.Body)
	}
	if st := s.state["AABBCCDDEE01"]; st.FirmwareFamily != firmwareFamilyIDF {
		t.Fatalf("family state: %q", st.FirmwareFamily)
	}

	// A device that returns to ESPHome sends its own family and loses the idf offer.
	dev.req.Family = firmwareFamilyESPHome
	offer = offerOf(displayPage(t, s, dev))
	if offer == nil || offer["family"] != firmwareFamilyESPHome || offer["path"] != "/firmware/sticky-esphome-v0.10.0.bin" {
		t.Fatalf("back to esphome: %v", offer)
	}
	if st := s.state["AABBCCDDEE01"]; st.FirmwareFamily != firmwareFamilyESPHome {
		t.Fatalf("esphome family state: %q", st.FirmwareFamily)
	}
	// Older ESPHome firmware omits the field and still gets the same offer.
	dev.req.Family = ""
	offer = offerOf(displayPage(t, s, dev))
	if offer == nil || offer["family"] != firmwareFamilyESPHome || offer["path"] != "/firmware/sticky-esphome-v0.10.0.bin" {
		t.Fatalf("omitted family: %v", offer)
	}
}

// TestFamilyMarkerValidation checks the optional marker on register and sync.
func TestFamilyMarkerValidation(t *testing.T) {
	s, _ := planServer(t, testPlan)
	pair(t, s, planDeviceMAC)
	rec := register(t, s, `{"mac":"`+planDeviceMAC+`","hardware":"sticky","family":"idf","firmware":"0.4.0"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	if st := s.state["AABBCCDDEE01"]; st.FirmwareFamily != firmwareFamilyIDF {
		t.Fatalf("registered family: %+v", st)
	}
	pair(t, s, planDeviceMAC)
	rec = register(t, s, `{"mac":"`+planDeviceMAC+`","hardware":"sticky","family":"esphome","firmware":"0.4.0"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register esphome: %d %s", rec.Code, rec.Body)
	}
	if st := s.state["AABBCCDDEE01"]; st.FirmwareFamily != firmwareFamilyESPHome {
		t.Fatalf("registered esphome family: %+v", st)
	}
	rec = register(t, s, `{"mac":"`+planDeviceMAC+`","hardware":"sticky","family":"other","firmware":"0.4.0"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "family") {
		t.Fatalf("unknown register family: %d %s", rec.Code, rec.Body)
	}
	dev := planDevice(t, s)
	body, err := json.Marshal(syncRequest{Reason: "timer", Hardware: "sticky", Family: "other"})
	if err != nil {
		t.Fatal(err)
	}
	rec = syncRaw(t, s, dev.key, string(body))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "family") {
		t.Fatalf("unknown sync family: %d %s", rec.Code, rec.Body)
	}
	dev.req.Family = firmwareFamilyIDF
	displayPage(t, s, dev)
	if st := s.state["AABBCCDDEE01"]; st.FirmwareFamily != firmwareFamilyIDF {
		t.Fatalf("synced family: %+v", st)
	}
}

// TestSyncImageMode checks the image mode of normal pages and the expose
// overlay (ADR 0232).
func TestSyncImageMode(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	first := displayPage(t, s, dev)
	if got := first["image"].(map[string]any)["mode"]; got != imageModeGray4 {
		t.Fatalf("normal mode: %v", got)
	}
	open := press(t, s, dev, buttonHome)
	if got := open["image"].(map[string]any)["mode"]; got != imageModeMono {
		t.Fatalf("open expose mode: %v", got)
	}
	// A selection move keeps mono; with partial and buffer it carries patches.
	dev.req.Partial = true
	dev.req.Buffer = true
	dev.req.Shown = open["image"].(map[string]any)["hash"].(string)
	moved := press(t, s, dev, buttonNext)
	if got := moved["image"].(map[string]any)["mode"]; got != imageModeMono {
		t.Fatalf("moved expose mode: %v", got)
	}
	if patches, _ := moved["patches"].([]any); len(patches) == 0 {
		t.Fatalf("selection move without patches: %v", moved)
	}

	// A 16-level display type uses gray16.
	s2, _ := planServer(t, testPlan)
	s2.config().Profiles["small"] = Profile{Width: 40, Height: 20, PPI: 125, Levels: 16}
	dev2 := planDevice(t, s2)
	if got := displayPage(t, s2, dev2)["image"].(map[string]any)["mode"]; got != imageModeGray16 {
		t.Fatalf("gray16 mode: %v", got)
	}
}
