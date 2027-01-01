package paperboy

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func readJSONLFile(t *testing.T, path string, fn func([]byte)) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		fn([]byte(line))
		count++
	}
	return count
}

// TestBatterySyncStoresHourlySamples checks the hourly stream, the state
// continuity fields and that the legacy state history stays empty.
func TestBatterySyncStoresHourlySamples(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	percent, mah, ma := 60.0, 1800.0, -10.0
	charging := false
	dev.req.Battery = &syncBattery{Volts: 3.9, Percent: &percent, MAH: &mah, MA: &ma, Charging: &charging}
	displayPage(t, s, dev)

	// A second sync within the same hour adds no sample.
	*now = now.Add(30 * time.Minute)
	percent = 59
	displayPage(t, s, dev)
	key := "AABBCCDDEE01"
	if samples := s.readBatterySamples(key); len(samples) != 1 {
		t.Fatalf("%d samples after 30 minutes, want 1", len(samples))
	}
	s.mu.Lock()
	st := *s.state[key]
	s.mu.Unlock()
	if st.BatteryHistory != nil || st.BatteryDays != nil {
		t.Fatalf("legacy battery history stayed in the state: %+v %+v", st.BatteryHistory, st.BatteryDays)
	}
	if !st.BatterySampleAt.Equal(time.Date(2026, time.October, 21, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("sample time = %s", st.BatterySampleAt)
	}

	// A sync one hour after the first adds the second sample.
	*now = now.Add(30 * time.Minute)
	percent = 58
	mah = 1790
	displayPage(t, s, dev)
	samples := s.readBatterySamples(key)
	if len(samples) != 2 {
		t.Fatalf("%d samples after one hour, want 2", len(samples))
	}
	if samples[1].Percent == nil || *samples[1].Percent != 58 || samples[1].MAH == nil || *samples[1].MAH != 1790 {
		t.Fatalf("second sample: %+v", samples[1])
	}
	path := filepath.Join(s.config().StateDir, stateMetricsDirName, metricDeviceDir, key, "battery", batteryHoursStream, "2026-10-21.jsonl")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{`"at":"2026-10-21T08:00:00Z"`, `"percent":60`, `"mah":1800`, `"ma":-10`, `"charging":false`} {
		if !strings.Contains(text, want) {
			t.Fatalf("hour file misses %q: %s", want, text)
		}
	}
	requireFileMode(t, path, 0o600)
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(filepath.Dir(path)); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("hour dir mode: %v %v", fi, err)
		}
	}
}

// TestBatteryDayClosesOnceAfterLocalMidnight checks the daily average row and
// that the current day comes from the hourly rows.
func TestBatteryDayClosesOnceAfterLocalMidnight(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	ma := 0.0
	percent := 60.0
	dev.req.Battery = &syncBattery{Volts: 3.9, Percent: &percent, MA: &ma}
	displayPage(t, s, dev)

	*now = time.Date(2026, time.October, 22, 9, 0, 0, 0, time.UTC)
	percent = 50
	displayPage(t, s, dev)
	*now = time.Date(2026, time.October, 22, 10, 0, 0, 0, time.UTC)
	percent = 48
	displayPage(t, s, dev)

	key := "AABBCCDDEE01"
	dir := filepath.Join(s.config().StateDir, stateMetricsDirName, metricDeviceDir, key, "battery", batteryDaysStream)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "2026-10-21.jsonl" {
		t.Fatalf("day files: %+v", entries)
	}
	rows := 0
	readJSONLFile(t, filepath.Join(dir, "2026-10-21.jsonl"), func(line []byte) {
		rows++
		var row batteryDayRow
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		if row.Day != "2026-10-21" || !row.At.Equal(time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC)) ||
			row.Percent == nil || *row.Percent != 60 {
			t.Fatalf("day row: %+v", row)
		}
	})
	if rows != 1 {
		t.Fatalf("day rows = %d, want 1", rows)
	}
	days := s.readBatteryDays(key, time.UTC, *now)
	if len(days) != 2 || days[0].Day != "2026-10-21" || days[0].Percent == nil || *days[0].Percent != 60 ||
		days[1].Day != "2026-10-22" || days[1].Percent == nil || *days[1].Percent != 49 {
		t.Fatalf("days: %+v", days)
	}
	s.mu.Lock()
	closed := s.state[key].BatteryClosedDay
	s.mu.Unlock()
	if closed != "2026-10-21" {
		t.Fatalf("closed day marker = %q", closed)
	}
}

// TestBatteryChargeRows checks that a finished charging episode appends one
// row with its source.
func TestBatteryChargeRows(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	yes, no := true, false
	percent := 41.0
	dev.req.Battery = &syncBattery{Volts: 3.72, Percent: &percent, Charging: &yes}
	displayPage(t, s, dev)
	start := *now
	*now = now.Add(2 * time.Hour)
	percent = 50
	dev.req.Battery = &syncBattery{Volts: 4.02, Percent: &percent, Charging: &no}
	displayPage(t, s, dev)
	key := "AABBCCDDEE01"
	rows := s.readBatteryCharges(key)
	if len(rows) != 1 {
		t.Fatalf("charge rows: %+v", rows)
	}
	row := rows[0]
	if !row.Start.Equal(start) || !row.End.Equal(*now) || !row.At.Equal(*now) || row.Source != "charger" {
		t.Fatalf("charge row: %+v", row)
	}
	if row.From == nil || row.From.Percent == nil || *row.From.Percent != 41 ||
		row.To == nil || row.To.Percent == nil || *row.To.Percent != 50 {
		t.Fatalf("charge ends: %+v %+v", row.From, row.To)
	}
	path := filepath.Join(s.config().StateDir, stateMetricsDirName, metricDeviceDir, key, "battery", batteryChargesStream, "2026-10-21.jsonl")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

// TestBatteryGaugeChargeRow checks the reported gauge path stores a gauge row.
func TestBatteryGaugeChargeRow(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	percent := 41.0
	ma := 568.0
	dev.req.Battery = &syncBattery{Volts: 3.72, Percent: &percent, MA: &ma}
	displayPage(t, s, dev)
	*now = now.Add(2 * time.Hour)
	percent, ma = 50, 0
	dev.req.Battery = &syncBattery{Volts: 4.02, Percent: &percent, MA: &ma}
	displayPage(t, s, dev)
	rows := s.readBatteryCharges("AABBCCDDEE01")
	if len(rows) != 1 || rows[0].Source != "gauge" {
		t.Fatalf("gauge charge rows: %+v", rows)
	}
}

// TestReadBatteryChargesKeepsLegacySeriesRow checks that old files stay
// readable even when a stored row carries the former series source.
func TestReadBatteryChargesKeepsLegacySeriesRow(t *testing.T) {
	store := metricTestStore(t)
	s := &Server{metrics: store}
	key := "AABBCCDDEE01"
	dir := filepath.Join(store.root, batteryRelDir(key, batteryChargesStream))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"at":"2026-12-20T13:00:00Z","start":"2026-12-20T12:00:00Z","end":"2026-12-20T13:00:00Z","source":"series"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "2026-12-20.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := s.readBatteryCharges(key)
	if len(rows) != 1 || rows[0].Source != "series" {
		t.Fatalf("legacy series row: %+v", rows)
	}
}

// TestBatteryInferredChargeCreatesNoRow checks that a rise of the hourly
// series stays derived on read and never appends to the charge stream (ADR
// 0293).
func TestBatteryInferredChargeCreatesNoRow(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	for i, percent := range []float64{40, 48, 56, 60, 60} {
		if i > 0 {
			*now = now.Add(time.Hour)
		}
		p := percent
		dev.req.Battery = &syncBattery{Volts: 3.9, Percent: &p}
		displayPage(t, s, dev)
	}
	key := "AABBCCDDEE01"
	if rows := s.readBatteryCharges(key); len(rows) != 0 {
		t.Fatalf("inferred charge appended rows: %+v", rows)
	}
	if samples := s.readBatterySamples(key); len(samples) != 5 {
		t.Fatalf("hourly samples = %d, want 5", len(samples))
	}
	s.mu.Lock()
	st := *s.state[key]
	s.mu.Unlock()
	if st.Charge != nil || st.LastCharge != nil {
		t.Fatalf("inferred charge changed state episodes: %+v %+v", st.Charge, st.LastCharge)
	}
	if got, _ := chargeTextFrom(st, s.readBatterySamples(key), *now); got != "1 h ago" {
		t.Fatalf("inferred charge text = %q", got)
	}
}

// TestBatteryMigrationSeedsStoreAndClearsState checks the startup seed, skipped
// today's row, kept continuity and no secret in the store.
func TestBatteryMigrationSeedsStoreAndClearsState(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, stateDirName, devicesStateDirName)
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	today := now.Format(metricDayLayout)
	yesterday := now.AddDate(0, 0, -1).Format(metricDayLayout)
	older := now.AddDate(0, 0, -10).Format(metricDayLayout)
	p1, p2 := 60.0, 50.0
	old := &deviceState{
		APIKey: "battery-secret-key",
		BatteryHistory: []batterySample{
			{Time: now.Add(-2 * time.Hour), Percent: &p1, Volts: "3.90"},
			{Time: now.Add(-1 * time.Hour), Percent: &p2, Volts: "3.80"},
		},
		BatteryDays: []batteryDay{
			{Day: today, Percent: &p1},
			{Day: yesterday, Percent: &p2, Volts: "3.85"},
			{Day: older, Percent: &p1, Volts: "3.95"},
		},
		LastCharge: &chargeEpisode{Start: now.Add(-48 * time.Hour), End: now.Add(-24 * time.Hour),
			Source: "gauge"},
		WakeDays: []wakeDay{{Day: yesterday, Wakes: 4}},
	}
	data, err := json.MarshalIndent(old, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	statePath := deviceStateFile(stateDir, "AABBCCDDEE01")
	if err := os.WriteFile(statePath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	// Wake rows and a partial battery seed must survive or be replaced
	// separately.
	deviceMetrics := filepath.Join(dir, stateDirName, stateMetricsDirName, metricDeviceDir, "AABBCCDDEE01")
	wakePath := filepath.Join(deviceMetrics, "wake", "2026-12-30.jsonl")
	if err := os.MkdirAll(filepath.Dir(wakePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wakePath, []byte(`{"at":"2026-12-30T12:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(deviceMetrics, "battery", "hours", "2026-12-30.jsonl")
	if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial, []byte("partial\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{Dir: dir, Timezone: time.UTC,
		Profiles: map[string]Profile{"small": {Width: 40, Height: 20, PPI: 125}},
		Devices:  []Device{{ID: "test", MAC: planDeviceMAC, Profile: "small"}}}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if samples := s.readBatterySamples("AABBCCDDEE01"); len(samples) != 2 {
		t.Fatalf("seeded hours: %+v", samples)
	}
	if _, err := os.Stat(wakePath); err != nil {
		t.Fatalf("battery seed removed wake rows: %v", err)
	}
	if data, err := os.ReadFile(partial); err == nil && strings.Contains(string(data), "partial") {
		t.Fatalf("partial battery seed stayed: %s", data)
	}
	var dayRows []batteryDayRow
	s.metrics.readAll(batteryRelDir("AABBCCDDEE01", batteryDaysStream), func(line []byte) {
		var row batteryDayRow
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		dayRows = append(dayRows, row)
	})
	if len(dayRows) != 2 {
		t.Fatalf("seeded days = %+v", dayRows)
	}
	for _, row := range dayRows {
		if row.Day == today || (row.Day != yesterday && row.Day != older) {
			t.Fatalf("unexpected seeded day %q", row.Day)
		}
	}
	saved, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(saved)
	if strings.Contains(text, "battery_history") || strings.Contains(text, "battery_days") {
		t.Fatalf("state still carries battery history: %s", text)
	}
	if !strings.Contains(text, "battery_sample_at") || !strings.Contains(text, "battery_closed_day") ||
		!strings.Contains(text, "battery-secret-key") || !strings.Contains(text, "last_charge") {
		t.Fatalf("state lost continuity: %s", text)
	}
	err = filepath.WalkDir(filepath.Join(deviceMetrics, "battery"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), "battery-secret-key") {
			t.Fatalf("secret reached the metric file %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A second start is idempotent.
	reopened, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if samples := reopened.readBatterySamples("AABBCCDDEE01"); len(samples) != 2 {
		t.Fatalf("second start duplicated hours: %+v", samples)
	}
}

// TestBatteryReadsFromStoreForRuntimeHistoryAndAPI checks that the runtime,
// editor and API read the store outside the state lock.
func TestBatteryReadsFromStoreForRuntimeHistoryAndAPI(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	key := "AABBCCDDEE01"
	var hours []batteryMetricRow
	for i := 11; i >= 0; i-- {
		percent := 50.0 + float64(i)*0.5
		hours = append(hours, batteryMetricRow{At: now.Add(-time.Duration(i) * time.Hour), Percent: &percent, Volts: "3.90"})
	}
	if err := s.metrics.seedBatteryStreams(key, hours, nil); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	st := s.state[key]
	if st == nil {
		st = &deviceState{}
		s.state[key] = st
	}
	st.BatteryVoltage = "3.90"
	s.mu.Unlock()

	samples := s.readBatterySamples(key)
	if len(samples) != len(hours) {
		t.Fatalf("%d samples from store, want %d", len(samples), len(hours))
	}
	if e := estimateBatteryFrom(deviceState{BatteryVoltage: "3.90"}, samples); e.Runtime == 0 {
		t.Fatalf("runtime estimate from store: %+v", e)
	}
	history := s.deviceHistoryOf(s.config(), "test", *now)
	if history.Battery == nil {
		t.Fatalf("device editor misses stored battery chart: %s", history.BatteryNote)
	}
	infos := s.deviceInfos()
	if len(infos) != 1 || len(infos[0].api().BatteryHistory) != len(hours) {
		t.Fatalf("API battery history: %+v", infos)
	}
	if got := s.readBatterySamples("AABBCCDDEE99"); len(got) != 0 {
		t.Fatalf("missing battery file returned %+v", got)
	}
	if days := s.readBatteryDays("AABBCCDDEE99", time.UTC, *now); len(days) != 0 {
		t.Fatalf("missing battery days returned %+v", days)
	}
	// Days covered by hourly rows are computed on read, including yesterday.
	days := s.readBatteryDays(key, time.UTC, *now)
	if len(days) < 2 || days[0].Day != "2026-10-20" || days[len(days)-1].Day != "2026-10-21" {
		t.Fatalf("days computed from hourly rows: %+v", days)
	}
}

// TestBatteryStreamRetention checks old day files go only when a new day opens.
func TestBatteryStreamRetention(t *testing.T) {
	store := metricTestStore(t)
	s := &Server{metrics: store}
	dir := filepath.Join(store.root, batteryRelDir("AABBCCDDEE01", batteryHoursStream))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "2026-10-01.jsonl")
	if err := os.WriteFile(old, []byte(`{"at":"2026-10-01T12:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	today := filepath.Join(dir, day.Format(metricDayLayout)+metricFileSuffix)
	if err := os.WriteFile(today, []byte(`{"at":"2026-12-30T11:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.appendBatterySample("AABBCCDDEE01", batteryMetricRow{At: day, Volts: "3.9"})
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("same-day battery append pruned old file: %v", err)
	}
	s.appendBatterySample("AABBCCDDEE01", batteryMetricRow{At: day.AddDate(0, 0, 1), Volts: "3.9"})
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("new-day battery append kept old file: %v", err)
	}
}

// TestBatteryDayAndChargeStreamRetention checks the same rule for the daily
// average and finished charge streams, with their 366-day retention.
func TestBatteryDayAndChargeStreamRetention(t *testing.T) {
	key := "AABBCCDDEE01"
	for _, tc := range []struct {
		name      string
		stream    string
		appendRow func(*Server, time.Time)
	}{
		{"days", batteryDaysStream, func(s *Server, at time.Time) {
			s.appendBatteryDay(key, batteryDayRow{At: at, Day: at.Format(metricDayLayout), Volts: "3.9"})
		}},
		{"charges", batteryChargesStream, func(s *Server, at time.Time) {
			s.appendBatteryCharge(key, batteryChargeRow{At: at, Start: at.Add(-time.Hour), End: at, Source: "charger"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := metricTestStore(t)
			s := &Server{metrics: store}
			dir := filepath.Join(store.root, batteryRelDir(key, tc.stream))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			day := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
			// The new-day append opens 2026-12-31, so its 366-day cutoff is
			// 2025-12-31. That day stays, the day before is pruned.
			keptDay := time.Date(2025, time.December, 31, 12, 0, 0, 0, time.UTC)
			kept := filepath.Join(dir, keptDay.Format(metricDayLayout)+metricFileSuffix)
			if err := os.WriteFile(kept, []byte(`{"at":"2025-12-31T12:00:00Z"}`+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			oldDay := keptDay.AddDate(0, 0, -1)
			old := filepath.Join(dir, oldDay.Format(metricDayLayout)+metricFileSuffix)
			if err := os.WriteFile(old, []byte(`{"at":"2025-12-30T12:00:00Z"}`+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			today := filepath.Join(dir, day.Format(metricDayLayout)+metricFileSuffix)
			if err := os.WriteFile(today, []byte(`{"at":"2026-12-30T11:00:00Z"}`+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			tc.appendRow(s, day)
			for _, path := range []string{old, kept} {
				if _, err := os.Stat(path); err != nil {
					t.Fatalf("same-day %s append pruned old file %s: %v", tc.stream, path, err)
				}
			}
			tc.appendRow(s, day.AddDate(0, 0, 1))
			if _, err := os.Stat(old); !os.IsNotExist(err) {
				t.Fatalf("new-day %s append kept old file: %v", tc.stream, err)
			}
			if _, err := os.Stat(kept); err != nil {
				t.Fatalf("new-day %s append pruned boundary file: %v", tc.stream, err)
			}
		})
	}
}

// TestBatteryStreamsSkipMalformedAndRepairTornTail checks that a malformed
// line is skipped on read and a truncated trailing line is replaced before the
// next append in every battery stream.
func TestBatteryStreamsSkipMalformedAndRepairTornTail(t *testing.T) {
	key := "AABBCCDDEE01"
	day := time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)
	dayStart := time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC)
	percent := 60.0
	setup := func(t *testing.T, stream string, valid any, torn string) (*Server, string) {
		t.Helper()
		store := metricTestStore(t)
		line, err := json.Marshal(valid)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(store.root, batteryRelDir(key, stream))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, day.Format(metricDayLayout)+metricFileSuffix)
		content := string(line) + "\n" + "{broken\n" + torn
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return &Server{metrics: store}, path
	}
	assertRepaired := func(t *testing.T, path, torn string) {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), torn) {
			t.Fatalf("torn tail was kept in %s: %q", path, raw)
		}
		if got := strings.Count(string(raw), "\n"); got != 3 {
			t.Fatalf("%s has %d complete lines after repair, want 3: %q", path, got, raw)
		}
	}

	t.Run("hours", func(t *testing.T) {
		s, path := setup(t, batteryHoursStream,
			batteryMetricRow{At: day, Percent: &percent, Volts: "3.90"},
			`{"at":"2026-12-20T13:00:00Z","torn":"hours"`)
		if samples := s.readBatterySamples(key); len(samples) != 1 || samples[0].Volts != "3.90" {
			t.Fatalf("hourly rows from broken file: %+v", samples)
		}
		s.appendBatterySample(key, batteryMetricRow{At: day.Add(time.Hour), Volts: "3.80"})
		assertRepaired(t, path, `"torn":"hours"`)
		if samples := s.readBatterySamples(key); len(samples) != 2 || samples[1].Volts != "3.80" {
			t.Fatalf("hourly rows after repair: %+v", samples)
		}
	})

	t.Run("days", func(t *testing.T) {
		s, path := setup(t, batteryDaysStream,
			batteryDayRow{At: dayStart, Day: "2026-12-20", Percent: &percent, Volts: "3.90"},
			`{"at":"2026-12-21T00:00:00Z","torn":"days"`)
		// Read with a later "now" so the stored day is not treated as today.
		now := dayStart.AddDate(0, 0, 5)
		if days := s.readBatteryDays(key, time.UTC, now); len(days) != 1 || days[0].Day != "2026-12-20" {
			t.Fatalf("day rows from broken file: %+v", days)
		}
		s.appendBatteryDay(key, batteryDayRow{At: dayStart, Day: "2026-12-20", Percent: &percent, Volts: "3.70"})
		assertRepaired(t, path, `"torn":"days"`)
		if days := s.readBatteryDays(key, time.UTC, now); len(days) != 1 || days[0].Volts != "3.70" {
			t.Fatalf("day rows after repair: %+v", days)
		}
	})

	t.Run("charges", func(t *testing.T) {
		s, path := setup(t, batteryChargesStream,
			batteryChargeRow{At: day, Start: day.Add(-time.Hour), End: day, Source: "charger"},
			`{"at":"2026-12-20T13:00:00Z","torn":"charges"`)
		if charges := s.readBatteryCharges(key); len(charges) != 1 || charges[0].Source != "charger" {
			t.Fatalf("charge rows from broken file: %+v", charges)
		}
		s.appendBatteryCharge(key, batteryChargeRow{At: day.Add(time.Hour), Start: day, End: day.Add(time.Hour), Source: "gauge"})
		assertRepaired(t, path, `"torn":"charges"`)
		if charges := s.readBatteryCharges(key); len(charges) != 2 || charges[1].Source != "gauge" {
			t.Fatalf("charge rows after repair: %+v", charges)
		}
	})
}

// TestCurrentDayComesFromHourlyRowsAcrossLocalMidnight checks that the current
// local day is computed from hourly samples near local midnight and a stored
// row for that day is ignored.
func TestCurrentDayComesFromHourlyRowsAcrossLocalMidnight(t *testing.T) {
	store := metricTestStore(t)
	s := &Server{metrics: store}
	key := "AABBCCDDEE01"
	loc := time.FixedZone("UTC+2", 2*3600)
	yesterday, today := 40.0, 50.0
	s.appendBatterySample(key, batteryMetricRow{
		At: time.Date(2026, time.December, 3, 23, 30, 0, 0, loc), Percent: &yesterday, Volts: "3.80",
	})
	s.appendBatterySample(key, batteryMetricRow{
		At: time.Date(2026, time.December, 4, 0, 10, 0, 0, loc), Percent: &today, Volts: "3.90",
	})
	stale := 99.0
	todayStart := time.Date(2026, time.December, 4, 0, 0, 0, 0, loc)
	s.appendBatteryDay(key, batteryDayRow{At: todayStart, Day: "2026-12-04", Percent: &stale, Volts: "4.10"})
	now := time.Date(2026, time.December, 4, 0, 15, 0, 0, loc)
	days := s.readBatteryDays(key, loc, now)
	if len(days) != 2 || days[0].Day != "2026-12-03" || days[1].Day != "2026-12-04" {
		t.Fatalf("days around local midnight: %+v", days)
	}
	if days[0].Percent == nil || *days[0].Percent != 40 || days[1].Percent == nil || *days[1].Percent != 50 {
		t.Fatalf("local day averages: %+v", days)
	}
}
