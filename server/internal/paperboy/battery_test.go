package paperboy

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/plan"
)

func TestNextBatteryLevel(t *testing.T) {
	steps := []struct {
		volts, want string
	}{
		{"3.75", batteryOK},
		{"3.44", batteryWarn},
		{"3.50", batteryWarn}, // within hysteresis
		{"", batteryWarn},     // no reading keeps the stage
		{"-1", batteryWarn},
		{"abc", batteryWarn},
		{"3.29", batteryCritical},
		{"3.35", batteryCritical}, // within hysteresis of critical
		{"3.41", batteryWarn},
		{"3.56", batteryOK},
		{"3.20", batteryCritical}, // drops straight to critical
		{"4.10", batteryOK},       // charged
	}
	level := batteryOK
	for _, s := range steps {
		level = nextBatteryLevel("unknown", level, s.volts, nil)
		if level != s.want {
			t.Fatalf("%s V: level %q, want %q", s.volts, level, s.want)
		}
	}
}

func TestBatteryProfiles(t *testing.T) {
	percent := func(v float64) *float64 { return &v }
	// The Sticky and the current E1001/E1003 firmware report a percentage,
	// which wins over the voltage of the same sync.
	if got := nextBatteryLevel("sticky", batteryOK, "4.00", percent(15)); got != batteryWarn {
		t.Fatalf("sticky at 15 %%: %q", got)
	}
	if got := nextBatteryLevel("e1001", batteryOK, "4.00", percent(9)); got != batteryCritical {
		t.Fatalf("e1001 at 9 %%: %q", got)
	}
	// Old firmware reports no percentage; the profile falls back to voltage.
	if got := nextBatteryLevel("e1003", batteryOK, "3.40", nil); got != batteryWarn {
		t.Fatalf("e1003 without percent: %q", got)
	}
	// Mains hardware never warns, and unknown hardware uses volts even when a
	// percentage arrives.
	for _, hardware := range []string{"esp32-lcd2004"} {
		if got := nextBatteryLevel(hardware, batteryOK, "3.00", percent(1)); got != batteryOK {
			t.Fatalf("%s mains: %q", hardware, got)
		}
		if !batteryAllowsUpdate(hardware, 0, false, nil) {
			t.Fatalf("%s mains always allows an update", hardware)
		}
	}
	if got := nextBatteryLevel("unbekannt", batteryOK, "4.00", percent(1)); got != batteryOK {
		t.Fatalf("unknown hardware must use volts: %q", got)
	}
	if batteryAllowsUpdate("sticky", 4.0, true, percent(29)) {
		t.Fatal("the update gate must block below 30 %")
	}
	if !batteryAllowsUpdate("sticky", 4.0, true, percent(31)) {
		t.Fatal("the update gate must open above 30 %")
	}
	if batteryAllowsUpdate("unknown", 3.5, true, nil) {
		t.Fatal("unknown hardware gates below 3.6 V")
	}
	if batteryAllowsUpdate("e1001", 0, false, nil) {
		t.Fatal("no measurement, no update")
	}
}

// TestBatteryWarningNamesTheRuntime checks that the status bar message appends
// the estimate of the battery history (ADR 0184, 0196).
func TestBatteryWarningNamesTheRuntime(t *testing.T) {
	s, now := planServer(t, "pages: [eins, zwei]\n")
	planDevice(t, s)
	cfg := s.config()
	d := cfg.Devices[0]
	st := s.state[d.stateKey()]
	st.BatteryLevel = batteryWarn
	st.BatteryHistory = history(time.Hour, 100, 99, 98, 97, 96, 95, 94, 93, 92, 91, 90)
	res := s.resolvePlan(cfg, &d, *now, plan.Values{})
	s.mu.Lock()
	choice := s.choosePlanPage(res, cfg, &d, st, *now, false, false, nil, false, false, true, st.BatteryHistory)
	s.mu.Unlock()
	if choice.messageKind != "battery" ||
		!(strings.Contains(choice.message, "about 4 d") || strings.Contains(choice.message, "ca. 4 Tage")) {
		t.Fatalf("battery message: %q (%s)", choice.message, choice.messageKind)
	}
}

// TestCriticalBatteryUsesTheNoticeIcon checks that the notice always shows the
// same quarter icon and drops it without a percentage (ADR 0215).
func TestCriticalBatteryUsesTheNoticeIcon(t *testing.T) {
	p := Profile{Width: 200, Height: 120, PPI: 125, Levels: 2}
	low, high := 9.0, 90.0
	if !bytes.Equal(criticalBatteryImage(p, texts{}, &low).Pix, criticalBatteryImage(p, texts{}, &high).Pix) {
		t.Fatal("the notice must not depend on the percentage")
	}
	if bytes.Equal(criticalBatteryImage(p, texts{}, &low).Pix, criticalBatteryImage(p, texts{}, nil).Pix) {
		t.Fatal("a missing percentage must drop the icon")
	}
}

func TestBatteryWarningFlow(t *testing.T) {
	s, _ := planServer(t, "pages: [eins, zwei]\n")
	dev := planDevice(t, s)
	setVolts := func(v float64) { dev.req.Battery = &syncBattery{Volts: v} }
	setVolts(3.74)
	first := pagePath(displayPage(t, s, dev))
	if strings.HasPrefix(first, "/hints/") || blackRow(t, s, first) > 0 {
		t.Fatalf("full battery must show the plain page: %s", first)
	}

	// The plan server's display type has no bar. Add one before the warning, so
	// the message has the place it uses on a real image display.
	prof := s.config().Profiles["small"]
	prof.StatusBar = &page.StatusBar{Height: 6}
	s.config().Profiles["small"] = prof

	setVolts(3.40)
	warn := pagePath(displayPage(t, s, dev))
	if warn == first || !strings.Contains(warn, "/eins/") {
		t.Fatalf("warn level must add the message to the page: %s (%s)", warn, first)
	}
	if blackPixelsTop(t, s, warn, 6) < 10 {
		t.Fatal("battery message missing")
	}
	if next := pagePath(press(t, s, dev, buttonNext)); !strings.Contains(next, "/zwei/") {
		t.Fatalf("warn level must keep paging: %s", next)
	}

	setVolts(3.25)
	var critical string
	for range 2 { // buttons do not page away from the critical screen
		critical = pagePath(press(t, s, dev, buttonNext))
		if !strings.HasPrefix(critical, "/hints/") {
			t.Fatalf("critical level must show a full-screen notice: %s", critical)
		}
	}
	if blackPixels(t, s, critical) == 0 {
		t.Fatal("full screen empty")
	}
	if info := deviceInfoOf(t, s); info["last_page_kind"] != "battery" || info["battery_level"] != "critical" {
		t.Fatalf("critical level in the devices API: %v", info)
	}

	setVolts(4.12)
	if name := pagePath(displayPage(t, s, dev)); strings.HasPrefix(name, "/hints/") || !strings.Contains(name, "/eins/") {
		t.Fatalf("after charging the normal page must return: %s", name)
	}
}

// blackRow counts black pixels in the bottom row of a served image (no message).
func blackRow(t *testing.T, s *Server, imageURL string) int {
	t.Helper()
	img := decodeImage(t, s, imageURL)
	b := img.Bounds()
	black := 0
	for x := b.Min.X; x < b.Max.X; x++ {
		if r, _, _, _ := img.At(x, b.Max.Y-1).RGBA(); r == 0 {
			black++
		}
	}
	return black
}

// blackPixelsTop counts dark pixels in the top rows, where a header status bar
// draws its message.
func blackPixelsTop(t *testing.T, s *Server, imageURL string, rows int) int {
	t.Helper()
	img := decodeImage(t, s, imageURL)
	b := img.Bounds()
	black := 0
	for y := b.Min.Y; y < min(b.Max.Y, b.Min.Y+rows); y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r == 0 {
				black++
			}
		}
	}
	return black
}

func blackPixels(t *testing.T, s *Server, imageURL string) int {
	t.Helper()
	img := decodeImage(t, s, imageURL)
	b := img.Bounds()
	black := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r == 0 {
				black++
			}
		}
	}
	return black
}

func decodeImage(t *testing.T, s *Server, imageURL string) image.Image {
	t.Helper()
	rec := fetchImage(t, s, imageURL)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d", imageURL, rec.Code)
	}
	img, err := png.Decode(rec.Body)
	if err != nil {
		t.Fatalf("%s: %v", imageURL, err)
	}
	return img
}
