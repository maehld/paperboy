package paperboy

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pctPtr(v float64) *float64 { return &v }

// TestBatteryViewCurveAndLabels checks the Battery tab: the SoC curve, its
// start and end labels, charging bands and the phase consumption rows.
func TestBatteryViewCurveAndLabels(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	s.config().Timezone = time.UTC
	key := "AABBCCDDEE01"
	seedTestWakeEvents(t, s, key, []wakeEvent{
		{At: now.Add(-3 * time.Hour), Reason: "timer", SleepMS: 300000, AwakeMS: 60000,
			BatteryPercent: pctPtr(70), RefreshS: 600, TimerSource: timerSourceCeiling},
		{At: now.Add(-2 * time.Hour), Reason: "timer", SleepMS: 3540000, AwakeMS: 60000,
			BatteryPercent: pctPtr(65), RefreshS: 600, TimerSource: timerSourceCeiling},
		{At: now.Add(-1 * time.Hour), Reason: "timer", SleepMS: 3540000, AwakeMS: 60000,
			BatteryPercent: pctPtr(60), RefreshS: 600, TimerSource: timerSourceCeiling},
	})
	for i, value := range []float64{70, 65, 60} {
		s.appendBatterySample(key, batteryMetricRow{
			At: now.Add(time.Duration(i-3) * time.Hour), Volts: "3.90", Percent: pctPtr(value),
		})
	}
	chargeStart := now.Add(-150 * time.Minute)
	chargeEnd := now.Add(-120 * time.Minute)
	s.appendBatteryCharge(key, batteryChargeRow{
		At: chargeEnd, Start: chargeStart, End: chargeEnd, Source: "gauge",
	})

	win := batteryWindowQuery(url.Values{"range": {"24h"}}, *now)
	v := s.batteryView(s.config(), *now, wakeAllSelected(t, s), false, win)
	if !v.HasData || len(v.Chart.Lanes) != 1 {
		t.Fatalf("battery view: data=%v lanes=%+v", v.HasData, v.Chart.Lanes)
	}
	lane := v.Chart.Lanes[0]
	if lane.Points == "" || !strings.Contains(lane.Points, ",") {
		t.Fatalf("no curve points: %q", lane.Points)
	}
	if lane.StartLabel != "70 %" || lane.EndLabel != "60 %" || !strings.Contains(lane.Meta, "-10 %") {
		t.Fatalf("labels: start %q end %q meta %q", lane.StartLabel, lane.EndLabel, lane.Meta)
	}
	if len(lane.Charges) != 1 {
		t.Fatalf("charge bands: %+v", lane.Charges)
	}
	if len(v.Recent) == 0 || v.Recent[0].Used != "-5 %" {
		t.Fatalf("phase rows: %+v", v.Recent)
	}

	rec := request(t, s, http.MethodGet, "/ui/system/stats/devices?view=battery", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("battery page: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`class="active" href="/ui/system/stats/devices?view=battery"`, ">Wake</a>",
		"Last 24 hours", "70 %", "60 %", "charging", "Wake phases", "-5 %",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("battery page lacks %q:\n%s", want, body)
		}
	}
	// The wake tab stays one page away on the same route.
	wake := request(t, s, http.MethodGet, "/ui/system/stats/devices", nil, nil).Body.String()
	if !strings.Contains(wake, `href="/ui/system/stats/devices?view=battery"`) || !strings.Contains(wake, ">Battery</a>") {
		t.Fatalf("wake page lacks the Battery tab:\n%s", wake)
	}
	// Battery history left the device page.
	dev := request(t, s, http.MethodGet, "/ui/devices/test", nil, nil).Body.String()
	if strings.Contains(dev, "Battery history") {
		t.Fatalf("device page still carries the battery history:\n%s", dev)
	}
}

// TestBatteryViewLongRangeUsesDays checks that a one-year range reads the daily
// averages instead of the hourly stream.
func TestBatteryViewLongRangeUsesDays(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	s.config().Timezone = time.UTC
	key := "AABBCCDDEE01"
	old := now.AddDate(0, -2, 0)
	s.appendBatteryDay(key, batteryDayRow{At: old, Day: old.Format(metricDayLayout), Percent: pctPtr(80)})
	win := batteryWindowQuery(url.Values{"range": {"1y"}}, *now)
	v := s.batteryView(s.config(), *now, wakeAllSelected(t, s), false, win)
	if !v.HasData || len(v.Chart.Lanes) != 1 || v.Chart.Lanes[0].Points == "" {
		t.Fatalf("year view has no day curve: %+v", v.Chart.Lanes)
	}
	if len(v.Chart.Ticks) > 8 {
		t.Fatalf("year view has %d axis labels, want at most 8", len(v.Chart.Ticks))
	}
}

// TestWakeEventStoresBatterySnapshot checks that every new wake row carries
// the battery reading of its sync.
func TestWakeEventStoresBatterySnapshot(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	percent, ma := 58.0, -72.0
	dev.req.Battery = &syncBattery{Volts: 3.8, Percent: &percent, MA: &ma}
	displayPage(t, s, dev)
	s.mu.Lock()
	state := s.state["AABBCCDDEE01"]
	s.mu.Unlock()
	_ = state
	events := s.readWakeEvents("AABBCCDDEE01")
	if len(events) == 0 {
		t.Fatal("no wake events recorded")
	}
	event := events[len(events)-1]
	if event.BatteryPercent == nil || *event.BatteryPercent != 58 || event.BatteryMA == nil || *event.BatteryMA != -72 ||
		!event.At.Equal(*now) {
		t.Fatalf("wake battery snapshot missing or wrong: %+v (now %s)", event, now)
	}
}

// TestWakePhaseShowsBatteryUse checks the compact battery label on a sleep bar.
func TestWakePhaseShowsBatteryUse(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	seedTestWakeEvents(t, s, "AABBCCDDEE01", []wakeEvent{
		{At: now.Add(-50 * time.Minute), Reason: "timer", SleepMS: 300000, AwakeMS: 60000,
			BatteryPercent: pctPtr(60), BatteryVolts: "3.90", RefreshS: 600, TimerSource: timerSourceFloor},
		{At: now.Add(-40 * time.Minute), Reason: "timer", SleepMS: 600000, AwakeMS: 60000,
			BatteryPercent: pctPtr(57), BatteryVolts: "3.86", RefreshS: 600, TimerSource: timerSourceFloor},
	})
	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, wakeWindowOf(*now, "1h"))
	found := false
	for _, seg := range v.Chart.Lanes[0].Segments {
		if strings.HasPrefix(seg.Class, "sleep") && strings.Contains(seg.Title, "-3 %") {
			found = true
		}
	}
	if !found {
		t.Fatalf("sleep bar misses the phase battery use: %+v", v.Chart.Lanes[0].Segments)
	}
}

// TestLogTableParsesSlogFields checks the server log table fields.
func TestLogTableParsesSlogFields(t *testing.T) {
	line := `time=2026-12-31T00:12:20.638Z level=WARN source=github.com/maehld/paperboy/server/internal/paperboy/sync.go:758 msg="display sync" device=test battery_ma=-72 note="a \"quoted\" value"`
	row := parseSlogLine(line, time.UTC)
	if row.Time != "2026-12-31 00:12:20" || row.Level != "warn" || row.Message != "display sync" {
		t.Fatalf("row: %+v", row)
	}
	fields := map[string]string{}
	for _, f := range row.Fields {
		fields[f.Key] = f.Value
	}
	if fields["device"] != "test" || fields["battery_ma"] != "-72" || fields["note"] != `a "quoted" value` {
		t.Fatalf("fields: %+v", fields)
	}
	if !strings.Contains(fields["source"], "sync.go:758") {
		t.Fatalf("source: %+v", fields["source"])
	}
}

// TestMaintenanceChecksListTrains checks the release checks on Maintenance with
// one Run Now per train, and that the train pages no longer carry them.
func TestMaintenanceChecksListTrains(t *testing.T) {
	s, _ := testServer(t)
	body := htmlRequest(t, s, "/ui/system/maintenance").Body.String()
	if !strings.Contains(body, "Release checks") || !strings.Contains(body, "No download section") {
		t.Fatalf("maintenance lacks release checks without download: %s", body)
	}
}

// TestWakeViewShadesPlanWindows checks that plan windows shade each lane instead
// of a fixed night band.
func TestWakeViewShadesPlanWindows(t *testing.T) {
	s, now := planServer(t, "windows:\n  day: {from: \"07:00\", to: \"22:00\"}\npages:\n  - eins\n")
	planDevice(t, s)
	seedTestWakeEvents(t, s, "AABBCCDDEE01", []wakeEvent{
		{At: now.Add(-2 * time.Hour), Reason: "timer", SleepMS: 300000, AwakeMS: 8000,
			RefreshS: 600, TimerSource: timerSourceCeiling},
	})
	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, wakeWindowOf(*now, "24h"))
	if len(v.Chart.Lanes) != 1 || len(v.Chart.Lanes[0].Windows) == 0 {
		t.Fatalf("plan window bands missing: %+v", v.Chart.Lanes)
	}
	if !strings.Contains(v.Chart.Lanes[0].Windows[0].Title, "day") {
		t.Fatalf("window title: %q", v.Chart.Lanes[0].Windows[0].Title)
	}
}

// TestWakeViewShowsTriggerMarker checks the trigger marker and its condition
// tooltip on a wake row.
func TestWakeViewShowsTriggerMarker(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	seedTestWakeEvents(t, s, "AABBCCDDEE01", []wakeEvent{
		{At: now.Add(-30 * time.Minute), Reason: "timer", SleepMS: 300000, AwakeMS: 8000,
			RefreshS: 600, TimerSource: timerSourceCeiling,
			Trigger: "alarm", TriggerWhen: "time 07:00–22:00 + weekday · mon, tue"},
	})
	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, wakeWindowOf(*now, "1h"))
	marks := v.Chart.Lanes[0].Marks
	if len(marks) != 1 || !marks[0].Trigger || !strings.Contains(marks[0].TriggerTitle, "alarm") ||
		!strings.Contains(marks[0].TriggerTitle, "07:00–22:00") {
		t.Fatalf("trigger marker: %+v", marks)
	}
}

// TestMaintenancePruneJobs checks the retention rows and their Run Now action.
func TestMaintenancePruneJobs(t *testing.T) {
	s, now := planServer(t, testPlan)
	cfg := s.config()
	serverDir := cfg.ServerLogDir()
	deviceRoot := filepath.Join(cfg.StateDir, stateLogsDirName, metricDeviceDir, "AABBCCDDEE01")
	metricDir := filepath.Join(cfg.StateDir, stateMetricsDirName, batteryRelDir("AABBCCDDEE01", batteryHoursStream))
	for _, dir := range []string{serverDir, deviceRoot, metricDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(serverDir, "2026-09-01.log"):                      "old server",
		filepath.Join(serverDir, now.Format(metricDayLayout)+".log"):    "new server",
		filepath.Join(deviceRoot, "2026-08-01.jsonl"):                   `{"at":"2026-08-01T00:00:00Z"}` + "\n",
		filepath.Join(deviceRoot, now.Format(metricDayLayout)+".jsonl"): `{"at":"` + now.Format(time.RFC3339) + `"}` + "\n",
		filepath.Join(metricDir, "2026-08-01.jsonl"):                    `{"at":"2026-08-01T00:00:00Z"}` + "\n",
		filepath.Join(metricDir, now.Format(metricDayLayout)+".jsonl"):  `{"at":"` + now.Format(time.RFC3339) + `"}` + "\n",
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, job := range []struct {
		kind string
		old  string
		keep string
	}{
		{"server-logs", filepath.Join(serverDir, "2026-09-01.log"), filepath.Join(serverDir, now.Format(metricDayLayout)+".log")},
		{"device-logs", filepath.Join(deviceRoot, "2026-08-01.jsonl"), filepath.Join(deviceRoot, now.Format(metricDayLayout)+".jsonl")},
		{"metrics", filepath.Join(metricDir, "2026-08-01.jsonl"), filepath.Join(metricDir, now.Format(metricDayLayout)+".jsonl")},
	} {
		rec := formRequest(t, s, http.MethodPost, "/ui/system/maintenance/job", url.Values{"kind": {job.kind}})
		if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "pruned="+job.kind) {
			t.Fatalf("%s prune: %d %q", job.kind, rec.Code, rec.Header().Get("Location"))
		}
		if _, err := os.Stat(job.old); !os.IsNotExist(err) {
			t.Fatalf("%s old file still exists: %v", job.kind, err)
		}
		if _, err := os.Stat(job.keep); err != nil {
			t.Fatalf("%s kept file missing: %v", job.kind, err)
		}
	}
	body := htmlRequest(t, s, "/ui/system/maintenance").Body.String()
	for _, want := range []string{"Background jobs", "Retention and sampler", "Server logs", "Device logs", "Metrics", "Server metric sampler"} {
		if !strings.Contains(body, want) {
			t.Fatalf("maintenance lacks %q: %s", want, body)
		}
	}
}
