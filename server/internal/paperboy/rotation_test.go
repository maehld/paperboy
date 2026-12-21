package paperboy

import (
	"path/filepath"
	"testing"
	"time"
)

// TestRotationInheritance: a device overrides the rotation of its display
// type, and an explicit 0 is an override too (ADR 0102).
func TestRotationInheritance(t *testing.T) {
	cfg := &Config{Profiles: map[string]Profile{"portrait": {Width: 480, Height: 800, PPI: 236, Rotation: 90}}}
	d := &Device{Profile: "portrait"}
	if got := cfg.rotation(d); got != 90 {
		t.Fatalf("inherited rotation: %d, want 90", got)
	}
	override := 270
	d.Rotation = &override
	if got := cfg.rotation(d); got != 270 {
		t.Fatalf("device rotation: %d, want 270", got)
	}
	zero := 0
	d.Rotation = &zero
	if got := cfg.rotation(d); got != 0 {
		t.Fatalf("explicit 0: %d, want 0", got)
	}
}

// TestSyncAnswersRotation verifies that the sync carries the effective
// rotation of the device file for the firmware to apply (ADR 0102).
func TestSyncAnswersRotation(t *testing.T) {
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "eins.yaml"), textPage("eins"))
	writePageFile(t, filepath.Join(dir, configDirName, plansDirName, "zimmer.yaml"), "fallback: eins\n")
	override := 270
	cfg := &Config{Dir: dir, Timezone: time.UTC,
		Profiles: map[string]Profile{"small": {Width: 480, Height: 800, PPI: 236, Rotation: 90}},
		Devices: []Device{{ID: "test", MAC: planDeviceMAC, Profile: "small", Plan: "zimmer",
			Refresh: Duration(10 * time.Minute), Rotation: &override}}}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := displayPage(t, s, planDevice(t, s))
	if got := out["rotation"]; got != float64(270) {
		t.Fatalf("sync rotation: %v, want 270", got)
	}
}

// TestSyncAnswersDeviceSettings verifies the additive settings object of the
// sync answer (ADR 0241): only configured fields appear, and an explicit false
// survives next to an unset field.
func TestSyncAnswersDeviceSettings(t *testing.T) {
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "eins.yaml"), textPage("eins"))
	writePageFile(t, filepath.Join(dir, configDirName, plansDirName, "zimmer.yaml"), "fallback: eins\n")
	falseValue := false
	trueValue := true
	cfg := &Config{Dir: dir, Timezone: time.UTC,
		Profiles: map[string]Profile{"small": {Width: 480, Height: 800, PPI: 236}},
		Devices: []Device{{ID: "test", MAC: planDeviceMAC, Profile: "small", Plan: "zimmer",
			Refresh: Duration(10 * time.Minute), PanelInvert: &falseValue,
			PanelGray4Waveform: waveformOtp, PanelMonoWaveform: waveformRegister, TouchWake: &trueValue,
			MotionWake: &trueValue}}}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := displayPage(t, s, planDevice(t, s))
	settings, ok := out["settings"].(map[string]any)
	if !ok {
		t.Fatalf("sync lacks settings: %v", out)
	}
	if got, ok := settings["panel_invert"]; !ok || got != false {
		t.Fatalf("panel_invert false: %v", settings)
	}
	if settings["panel_gray4_waveform"] != waveformOtp || settings["panel_mono_waveform"] != waveformRegister {
		t.Fatalf("waveforms: %v", settings)
	}
	if got, ok := settings["touch_wake"]; !ok || got != true {
		t.Fatalf("touch_wake true: %v", settings)
	}
	if got, ok := settings["motion_wake"]; !ok || got != true {
		t.Fatalf("motion_wake true: %v", settings)
	}
	// A device without overrides carries no settings object.
	cfg.Devices[0].PanelInvert, cfg.Devices[0].TouchWake = nil, nil
	cfg.Devices[0].MotionWake = nil
	cfg.Devices[0].PanelGray4Waveform, cfg.Devices[0].PanelMonoWaveform = "", ""
	s, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out = displayPage(t, s, planDevice(t, s))
	if _, ok := out["settings"]; ok {
		t.Fatalf("a device without settings must omit the object: %v", out)
	}
}
