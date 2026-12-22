package paperboy

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestDeviceStateKey(t *testing.T) {
	for _, tc := range []struct{ mac, key string }{
		{"aa:bb:cc:dd:ee:01", "AABBCCDDEE01"},
		{"AA-BB-CC-DD-EE-01", "AABBCCDDEE01"},
		{"aa:bb:cc:dd:ee:01:02:03", "AABBCCDDEE010203"},
	} {
		key, err := deviceStateKey(tc.mac)
		if err != nil || key != tc.key {
			t.Fatalf("%q: %q, %v", tc.mac, key, err)
		}
	}
	if _, err := deviceStateKey("kueche"); err == nil {
		t.Fatal("a device id is no MAC")
	}
	if _, err := deviceStateKey("00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00"); err == nil {
		t.Fatal("a 20-byte InfiniBand address is no state key")
	}
	if got := formatStateKey("AABBCCDDEE01"); got != "AA:BB:CC:DD:EE:01" {
		t.Fatalf("formatted MAC: %q", got)
	}
}

// TestDeviceStateKeyRoundTripAcrossRestart loads one state file for every
// accepted MAC length after a restart.
func TestDeviceStateKeyRoundTripAcrossRestart(t *testing.T) {
	for _, mac := range []string{"aa:bb:cc:dd:ee:01", "aa:bb:cc:dd:ee:01:02:03"} {
		key, err := deviceStateKey(mac)
		if err != nil {
			t.Fatal(err)
		}
		if !validStateKey(key) {
			t.Fatalf("%s: key %q is rejected", mac, key)
		}
		dir := t.TempDir()
		path := deviceStateFile(dir, key)
		if err := os.WriteFile(path, []byte(`{"api_key":"key"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		state, err := loadDeviceStates(dir)
		if err != nil {
			t.Fatal(err)
		}
		if st := state[key]; st == nil || st.APIKey != "key" {
			t.Fatalf("%s: state after restart: %+v", mac, state)
		}
	}
}

func TestLoadDeviceStatesSkipsUnusableFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("AABBCCDDEE01.json", `{"api_key": "key-1", "page": 2, "page_name": "eins", "trigger_shown": true}`)
	write("aabbccddee02.json", `{"page": 3}`)
	write("broken.json", `{`)
	write("notes.txt", `hello`)
	if err := os.MkdirAll(filepath.Join(dir, "AABBCCDDEE03.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	state, err := loadDeviceStates(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(state) != 2 {
		t.Fatalf("loaded %d entries: %v", len(state), state)
	}
	if st := state["AABBCCDDEE01"]; st == nil || st.APIKey != "key-1" || st.Page != 2 || st.PageName != "eins" || !st.TriggerShown {
		t.Fatalf("first device: %+v", st)
	}
	// A lower case file name is the same key on a case-insensitive file system.
	// A file from before ADR 0133 has no page name and no one-shot flag.
	if st := state["AABBCCDDEE02"]; st == nil || st.Page != 3 || st.PageName != "" || st.TriggerShown {
		t.Fatalf("second device: %+v", st)
	}
}

func TestLoadDeviceStatesWithoutDirectory(t *testing.T) {
	state, err := loadDeviceStates(filepath.Join(t.TempDir(), "state", "devices"))
	if err != nil || len(state) != 0 {
		t.Fatalf("missing directory: %v %v", state, err)
	}
}

func TestValidStateKey(t *testing.T) {
	for _, key := range []string{"AABBCCDDEE01", "aabbccddee01", "AABBCCDDEE010203"} {
		if !validStateKey(key) {
			t.Fatalf("%q is a key", key)
		}
	}
	for _, key := range []string{"", "AABBCCDDEE0", "AABBCCDDEE0G", "kueche", "AABBCCDDEE01.json"} {
		if validStateKey(key) {
			t.Fatalf("%q is no key", key)
		}
	}
}

// TestDeviceStateClone checks that the copy read outside the state lock owns
// its maps, slices and pointers (issue #837).
func TestDeviceStateClone(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	percent, mah, ma := 50.0, 400.0, 120.0
	charging := true
	st := &deviceState{
		APIKey: "key", Page: 2, PageName: "eins",
		Expose:         &exposeState{Selected: "eins", Pages: []string{"eins", "zwei"}},
		BatteryPercent: &percent, BatteryMAH: &mah, BatteryMA: &ma, BatteryCharging: &charging,
		Readings:       map[string]deviceReading{"temperature": {Value: 21.5, At: now}},
		Charge:         &chargeEpisode{Start: now, From: &chargeReading{Percent: &percent, Volts: "3.80"}},
		LastCharge:     &chargeEpisode{End: now, To: &chargeReading{Percent: &percent, Volts: "4.00"}},
		BatteryHistory: []batterySample{{Time: now, MAH: &mah, Percent: &percent}},
		BatteryDays:    []batteryDay{{Day: "2026-12-22", Percent: &percent}},
		WakeDays:       []wakeDay{{Day: "2026-12-22", Reasons: map[string]int{"timer": 1}}},
		WakeMonths:     []wakeMonth{{Month: "2026-12", Reasons: map[string]int{"timer": 1}}},
		LastText:       []string{"line"},
		PendingAlert:   &pendingAlert{At: now, Until: now.Add(time.Hour)},
		PendingPage:    &queuedPage{Name: "zwei", At: now, Until: now.Add(time.Hour)},
		Log:            []deviceLogLine{{At: now, Message: "hi"}},
	}
	got := st.clone()
	if !reflect.DeepEqual(*st, got) {
		t.Fatalf("clone differs: %+v", got)
	}

	*st.BatteryPercent = 1
	*st.BatteryMAH = 2
	*st.BatteryMA = 3
	*st.BatteryCharging = false
	st.Expose.Pages[0] = "alarm"
	st.Readings["temperature"] = deviceReading{Value: 99}
	*st.Charge.From.Percent = 4
	st.Charge.From.Volts = "3.10"
	*st.LastCharge.To.Percent = 5
	st.LastCharge.To.Volts = "4.20"
	*st.BatteryHistory[0].Percent = 6
	*st.BatteryHistory[0].MAH = 7
	*st.BatteryDays[0].Percent = 8
	st.WakeDays[0].Reasons["timer"] = 9
	st.WakeMonths[0].Reasons["timer"] = 10
	st.LastText[0] = "changed"
	st.PendingAlert.At = now.Add(-time.Hour)
	st.PendingPage.Name = "changed"
	st.Log[0].Message = "changed"

	if got.Expose.Pages[0] != "eins" || *got.BatteryPercent != 50 || *got.BatteryMAH != 400 ||
		*got.BatteryMA != 120 || !*got.BatteryCharging || got.Readings["temperature"].Value != 21.5 ||
		*got.Charge.From.Percent != 50 || got.Charge.From.Volts != "3.80" ||
		*got.LastCharge.To.Percent != 50 || got.LastCharge.To.Volts != "4.00" ||
		*got.BatteryHistory[0].Percent != 50 || *got.BatteryHistory[0].MAH != 400 ||
		*got.BatteryDays[0].Percent != 50 || got.WakeDays[0].Reasons["timer"] != 1 ||
		got.WakeMonths[0].Reasons["timer"] != 1 || got.LastText[0] != "line" ||
		!got.PendingAlert.At.Equal(now) || got.PendingPage.Name != "zwei" || got.Log[0].Message != "hi" {
		t.Fatalf("clone shares state with the original: %+v", got)
	}
	got.Readings["humidity"] = deviceReading{Value: 45}
	if _, ok := st.Readings["humidity"]; ok {
		t.Fatal("the original shares the clone's readings map")
	}
}
