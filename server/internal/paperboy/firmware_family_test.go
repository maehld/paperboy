package paperboy

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestFirmwareOfferIsIDFWithManifest checks that the offer names the idf family
// and carries the signed manifest (ADR 0232, 0234).
func TestFirmwareOfferIsIDFWithManifest(t *testing.T) {
	s, dev := firmwareServer(t)
	offer := offerOf(displayPage(t, s, dev))
	if offer == nil || offer["version"] != "0.10.0" || offer["path"] != "/firmware/sticky-idf-v0.10.0.bin" ||
		offer["family"] != firmwareFamilyIDF || offer["md5"] != md5Hex("new image") {
		t.Fatalf("idf offer: %v", offer)
	}
	if _, ok := offer["manifest"].(map[string]any); !ok {
		t.Fatalf("idf offer lacks manifest: %v", offer)
	}
	if st := s.state["AABBCCDDEE01"]; st.FirmwareFamily != firmwareFamilyIDF {
		t.Fatalf("family state: %q", st.FirmwareFamily)
	}
}

// TestFamilyMarkerValidation requires family idf on register and sync and
// rejects a missing or esphome marker.
func TestFamilyMarkerValidation(t *testing.T) {
	s, _ := planServer(t, testPlan)
	pair(t, s, planDeviceMAC)
	rec := registerRaw(t, s, `{"mac":"`+planDeviceMAC+`","hardware":"sticky","family":"idf","firmware":"0.4.0"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	if st := s.state["AABBCCDDEE01"]; st.FirmwareFamily != firmwareFamilyIDF {
		t.Fatalf("registered family: %+v", st)
	}
	for _, body := range []string{
		`{"mac":"` + planDeviceMAC + `","hardware":"sticky","firmware":"0.4.0"}`,
		`{"mac":"` + planDeviceMAC + `","hardware":"sticky","family":"esphome","firmware":"0.4.0"}`,
		`{"mac":"` + planDeviceMAC + `","hardware":"sticky","family":"other","firmware":"0.4.0"}`,
	} {
		rec = registerRaw(t, s, body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "family") {
			t.Fatalf("register %s: %d %s", body, rec.Code, rec.Body)
		}
		if st := s.state["AABBCCDDEE01"]; st.FirmwareFamily != firmwareFamilyIDF {
			t.Fatalf("rejected register changed family: %+v", st)
		}
	}
	dev := planDevice(t, s)
	for _, family := range []string{"", "esphome", "other"} {
		body, err := json.Marshal(syncRequest{Reason: "timer", Hardware: "sticky", Family: family})
		if err != nil {
			t.Fatal(err)
		}
		rec = syncRaw(t, s, dev.key, string(body))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "family") {
			t.Fatalf("sync family %q: %d %s", family, rec.Code, rec.Body)
		}
	}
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
