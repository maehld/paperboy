package paperboy

import (
	"reflect"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/page"
)

func ptrFloat(v float64) *float64 { return &v }

func statusTestConfig() *Config {
	return &Config{
		Profiles: map[string]Profile{"small": {Kind: kindImage, Width: 400, Height: 300, Power: powerBattery}},
		Devices: []Device{
			{ID: "kueche", MAC: "AA:BB:CC:DD:EE:01", Profile: "small", Power: powerBattery, Refresh: Duration(5 * time.Minute)},
			{ID: "wohnzimmer", MAC: "AA:BB:CC:DD:EE:02", Profile: "small", Power: powerBattery, Refresh: Duration(10 * time.Minute)},
		},
	}
}

func TestStatusSnapshot(t *testing.T) {
	now := time.Date(2026, 11, 15, 9, 5, 0, 0, time.UTC)
	cfg := statusTestConfig()
	// stateKey strips the separators; build the key the same way.
	key, err := deviceStateKey(cfg.Devices[0].MAC)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{state: map[string]*deviceState{
		key: {
			APIKey:         "k",
			LastSeen:       now.Add(-30 * time.Second),
			BatteryVoltage: "3.75",
			BatteryPercent: ptrFloat(84),
			BatteryMA:      ptrFloat(-12),
			BatteryHistory: []batterySample{
				{Time: now.Add(-48 * time.Hour), Percent: ptrFloat(80)},
				{Time: now.Add(-24 * time.Hour), Percent: ptrFloat(70)},
				{Time: now, Percent: ptrFloat(60)},
			},
			Readings: map[string]deviceReading{
				"temperature": {Value: 21.5, At: now.Add(-2 * time.Hour)},
			},
		},
	}}

	got := s.statusSnapshot(cfg, "small", "kueche", []string{"wohnzimmer", "fehlt"}, now)
	if got.CurrentDeviceStatus == nil || got.CurrentDeviceStatus.ID != "kueche" {
		t.Fatalf("current: %+v", got.CurrentDeviceStatus)
	}
	if got.CurrentDeviceStatus.SeenS != 30 || got.CurrentDeviceStatus.Status != "ok" {
		t.Errorf("current state: %+v", got.CurrentDeviceStatus)
	}
	if got.CurrentDeviceStatus.Battery == nil || got.CurrentDeviceStatus.Battery.Percent == nil ||
		*got.CurrentDeviceStatus.Battery.Percent != 84 {
		t.Errorf("battery: %+v", got.CurrentDeviceStatus.Battery)
	}
	if got.CurrentDeviceStatus.RuntimeS <= 0 {
		t.Errorf("runtime missing: %+v", got.CurrentDeviceStatus)
	}
	// The readings of the state reach the widget with the moment they were
	// taken, so a stale value stays visible (ADR 0134, 0163).
	r, ok := got.CurrentDeviceStatus.Readings["temperature"]
	if !ok || r.Value != 21.5 || !r.Taken.Equal(now.Add(-2*time.Hour)) {
		t.Errorf("readings: %+v", got.CurrentDeviceStatus.Readings)
	}
	if len(got.CurrentDeviceStatus.Readings) != 1 {
		t.Errorf("a device has only the readings it reported: %+v", got.CurrentDeviceStatus.Readings)
	}
	if len(got.SelectedDevicesStatus) != 2 {
		t.Fatalf("selected: %+v", got.SelectedDevicesStatus)
	}
	if dev := got.SelectedDevicesStatus["wohnzimmer"]; dev.Status != "unregistered" {
		t.Errorf("selected device: %+v", dev)
	}
	if dev := got.SelectedDevicesStatus["fehlt"]; dev.Status != "unknown" || dev.SeenS != -1 {
		t.Errorf("unknown device: %+v", dev)
	}
}

// TestPreviewDevice checks the sample device a preview without a device shows
// (ADR 0123): it is deterministic, reads no state and names the preview's
// display type. A preview that names an unknown id gets no current device.
func TestPreviewDevice(t *testing.T) {
	now := time.Date(2026, 11, 15, 9, 5, 0, 0, time.UTC)
	cfg := statusTestConfig()
	s := &Server{state: map[string]*deviceState{}}

	got := s.statusSnapshot(cfg, "small", "", nil, now)
	dev := got.CurrentDeviceStatus
	if dev == nil || dev.ID != "preview" || dev.Status != "ok" || dev.SeenS != 0 {
		t.Fatalf("preview device: %+v", dev)
	}
	if dev.Display != "small" || dev.Power != powerBattery {
		t.Errorf("display and power: %+v", dev)
	}
	if dev.Battery == nil || dev.Battery.Percent == nil || *dev.Battery.Percent != 78 ||
		dev.Battery.Volts != 4.05 || dev.Battery.Charging {
		t.Errorf("preview battery: %+v", dev.Battery)
	}
	if dev.RuntimeS != 12*24*3600 {
		t.Errorf("preview runtime: %d", dev.RuntimeS)
	}
	// The sample device reports the room of ADR 0134, so a preview of a
	// reading widget draws a value.
	if len(dev.Readings) != 2 {
		t.Fatalf("preview readings: %+v", dev.Readings)
	}
	if r := dev.Readings["temperature"]; r.Value != 21.5 || !r.Taken.Equal(now) {
		t.Errorf("preview temperature: %+v", r)
	}
	if r := dev.Readings["humidity"]; r.Value != 45 {
		t.Errorf("preview humidity: %+v", r)
	}
	// It is the same on every preview, and it does not touch the state.
	if again := s.statusSnapshot(cfg, "small", "", nil, now).CurrentDeviceStatus; !reflect.DeepEqual(again, dev) {
		t.Errorf("preview device is not deterministic: %+v", again)
	}
	if len(s.state) != 0 {
		t.Errorf("the preview device wrote state: %v", s.state)
	}

	// An id that names no device keeps the page without a status, so a page
	// that names an unknown device keeps its unknown row.
	if got := s.statusSnapshot(cfg, "small", "fehlt", []string{"fehlt"}, now); got.CurrentDeviceStatus != nil {
		t.Errorf("unknown device became the current one: %+v", got.CurrentDeviceStatus)
	} else if dev := got.SelectedDevicesStatus["fehlt"]; dev.Status != "unknown" {
		t.Errorf("unknown selected device: %+v", dev)
	}
}

func TestDeviceStatusOnMainsHasNoRuntime(t *testing.T) {
	now := time.Date(2026, 11, 15, 9, 5, 0, 0, time.UTC)
	cfg := statusTestConfig()
	d := &Device{ID: "kueche", MAC: "AA:BB:CC:DD:EE:01", Profile: "small", Power: powerMains, Refresh: Duration(5 * time.Minute)}
	st := deviceState{APIKey: "k", LastSeen: now, BatteryVoltage: "3.75",
		BatteryHistory: []batterySample{
			{Time: now.Add(-48 * time.Hour), Volts: "4.10"},
			{Time: now, Volts: "3.75"},
		}}
	got := statusOfDevice(cfg, d, st, now)
	if got.Power != powerMains || got.RuntimeS != 0 {
		t.Errorf("mains: %+v", got)
	}
}

func statusLayoutPage(leaves ...*page.LayoutNode) *page.Template {
	var node *page.LayoutNode
	if len(leaves) == 1 {
		node = leaves[0]
	} else {
		node = &page.LayoutNode{Split: page.SplitRow, Children: leaves}
	}
	return &page.Template{Kind: page.KindImage, Layout: node}
}

func TestSelectedDeviceIDsAndScope(t *testing.T) {
	tmpl := statusLayoutPage(
		&page.LayoutNode{Widget: "paperboy/device-status"},
		&page.LayoutNode{Widget: "paperboy/device-status", Args: map[string]any{"devices": []any{"a", "b"}}},
		&page.LayoutNode{Widget: "paperboy/battery", Args: map[string]any{"device": "c"}},
		&page.LayoutNode{Widget: "paperboy/reading", Args: map[string]any{"device": "d"}},
	)
	got := selectedDeviceIDs(tmpl, nil)
	if len(got) != 4 || got[0] != "a" || got[1] != "b" || got[2] != "c" || got[3] != "d" {
		t.Fatalf("selected ids: %v", got)
	}
	if !deviceScoped(tmpl, nil) {
		t.Error("the self-only device-status cell makes the page device-scoped")
	}

	selected := statusLayoutPage(
		&page.LayoutNode{Widget: "paperboy/device-status", Args: map[string]any{"devices": []any{"a"}}},
		&page.LayoutNode{Widget: "paperboy/battery", Args: map[string]any{"device": "a"}},
		&page.LayoutNode{Widget: "paperboy/reading", Args: map[string]any{"device": "a"}},
	)
	if deviceScoped(selected, nil) {
		t.Error("a page that names its devices is not device-scoped")
	}
	empty := statusLayoutPage(&page.LayoutNode{Widget: "paperboy/battery", Args: map[string]any{"device": ""}})
	if !deviceScoped(empty, nil) {
		t.Error("an empty device means the current device")
	}
	if got := selectedDeviceIDsFor("paperboy", "battery", map[string]any{"device": "kueche"}); len(got) != 1 || got[0] != "kueche" {
		t.Errorf("widget preview selected ids: %v", got)
	}
	ownReading := statusLayoutPage(&page.LayoutNode{Widget: "paperboy/reading"})
	if !deviceScoped(ownReading, nil) {
		t.Error("a reading of the page's own device is device-scoped")
	}
	// The fixed status bar parts read the same status as cells (ADR 0168).
	line := &page.StatusBar{Temperature: true, Battery: true}
	lineOnly := &page.Template{}
	if !deviceScoped(lineOnly, line) {
		t.Error("a reading in the status bar is device-scoped")
	}
	if got := selectedDeviceIDs(lineOnly, line); len(got) != 0 {
		t.Errorf("status bar selected ids: %v", got)
	}
	hide := page.ShowStatusBar(false)
	hidden := &page.Template{StatusBar: &hide}
	if got := selectedDeviceIDs(hidden, line); len(got) != 0 {
		t.Errorf("a hidden status bar still asks for devices: %v", got)
	}
	status := &plugin.ServerStatus{CurrentDeviceStatus: &plugin.DeviceStatus{ID: "kueche"}}
	if got := statusKey("small", "status", tmpl, nil, false, status); got != "small/status/kueche" {
		t.Errorf("device-scoped cache key: %q", got)
	}
	if got := statusKey("small", "status", selected, nil, false, status); got != "small/status" {
		t.Errorf("shared cache key: %q", got)
	}
	if got := statusKey("small", "status", selected, nil, true, status); got != "small/status/footer" {
		t.Errorf("footer cache key: %q", got)
	}
	if got := statusMessageKey("", "", nil); got != "" {
		t.Errorf("fresh page message key: %q", got)
	}
	if got := statusMessageKey("", "", []string{"calendar/agenda"}); got == "" ||
		got == statusMessageKey("", "", []string{"weather/current"}) {
		t.Errorf("stale message key: %q", got)
	}
	if got := statusMessageKey("Akku schwach", "battery", nil); got == "" {
		t.Error("battery message key is empty")
	}
}

func TestRenderedPagesByHash(t *testing.T) {
	s := &Server{rendered: map[string]*renderedPage{}, renderedHash: map[string]*renderedPage{}}
	a := &renderedPage{profile: "small", page: "eins", device: "kueche", key: "small/eins/kueche", hash: "aaa"}
	b := &renderedPage{profile: "small", page: "eins", device: "wohnzimmer", key: "small/eins/wohnzimmer", hash: "bbb"}
	s.storePage("small", "eins", a)
	s.storePage("small", "eins", b)
	if s.renderedPageLocked("small", "eins", "kueche", "aaa") != a || s.renderedPageLocked("small", "eins", "wohnzimmer", "bbb") != b {
		t.Fatal("both device renders must stay reachable by hash for their own device")
	}
	if s.renderedPageLocked("small", "eins", "wohnzimmer", "aaa") != nil {
		t.Error("another device must not reach the render by its hash")
	}
	if s.renderedPageLocked("small", "zwei", "kueche", "aaa") != nil || s.renderedPageLocked("other", "eins", "kueche", "aaa") != nil {
		t.Error("another page or display type must not reach the render by its hash")
	}
	c := &renderedPage{profile: "small", page: "eins", device: "kueche", key: "small/eins/kueche", hash: "ccc"}
	s.storePage("small", "eins", c)
	if s.renderedPageLocked("small", "eins", "kueche", "aaa") != nil {
		t.Error("the replaced render of kueche must go")
	}
	if s.renderedPageLocked("small", "eins", "wohnzimmer", "bbb") != b || s.renderedPageLocked("small", "eins", "kueche", "ccc") != c {
		t.Error("the other device's render must stay")
	}
}
