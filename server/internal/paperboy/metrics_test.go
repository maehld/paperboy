package paperboy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type metricTestRow struct {
	At    time.Time `json:"at"`
	Value string    `json:"value,omitempty"`
}

func metricTestStore(t *testing.T) *metricStore {
	t.Helper()
	return newMetricStore(filepath.Join(t.TempDir(), stateDirName))
}

// TestMetricStoreAppendFormatAndPermissions checks compact JSONL, newline,
// file mode 0600 and directory mode 0700 (ADR 0288).
func TestMetricStoreAppendFormatAndPermissions(t *testing.T) {
	store := metricTestStore(t)
	at := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	if err := store.append(filepath.Join("devices", "AABBCCDDEE01", "wake"), 28, at, metricTestRow{At: at, Value: "x"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(store.root, "devices", "AABBCCDDEE01", "wake")
	path := filepath.Join(dir, "2026-12-30.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "\n") || strings.Contains(string(data), "\n ") {
		t.Fatalf("not compact JSONL: %q", data)
	}
	var row metricTestRow
	if err := json.Unmarshal(data, &row); err != nil || row.Value != "x" {
		t.Fatalf("row: %+v %v", row, err)
	}
	requireFileMode(t, path, 0o600)
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode: %v %v", fi, err)
		}
	}
}

// TestMetricStoreReadRangeAndMissing checks a range read, missing files and a
// malformed line that is skipped.
func TestMetricStoreReadRangeAndMissing(t *testing.T) {
	store := metricTestStore(t)
	rel := filepath.Join("devices", "AABBCCDDEE01", "wake")
	day1 := time.Date(2026, time.December, 29, 23, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, time.December, 30, 1, 0, 0, 0, time.UTC)
	if err := store.append(rel, 28, day1, metricTestRow{At: day1, Value: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := store.append(rel, 28, day2, metricTestRow{At: day2, Value: "two"}); err != nil {
		t.Fatal(err)
	}
	// Insert a malformed line into the second day.
	path := filepath.Join(store.root, rel, "2026-12-30.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{broken\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	var values []string
	store.readRange(rel, day2.Add(-time.Minute), day2.Add(time.Minute), func(line []byte) {
		var row metricTestRow
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatalf("bad line passed: %q", line)
		}
		values = append(values, row.Value)
	})
	if len(values) != 1 || values[0] != "two" {
		t.Fatalf("range values: %v", values)
	}
	// The upper bound is exclusive: a range ending exactly at the row time
	// returns nothing.
	values = nil
	store.readRange(rel, day2, day2, func(line []byte) {
		values = append(values, string(line))
	})
	if len(values) != 0 {
		t.Fatalf("half-open range returned %v", values)
	}
	var all []string
	store.readAll(rel, func(line []byte) {
		var row metricTestRow
		if err := json.Unmarshal(line, &row); err == nil {
			all = append(all, row.Value)
		}
	})
	if len(all) != 2 {
		t.Fatalf("all values: %v", all)
	}
	var missing int
	store.readAll(filepath.Join("devices", "MISSING", "wake"), func([]byte) { missing++ })
	if missing != 0 {
		t.Fatalf("missing stream returned %d rows", missing)
	}
}

// TestMetricStoreRepairsTornTail checks that a crashed partial line is removed
// before the next append and never reaches a reader.
func TestMetricStoreRepairsTornTail(t *testing.T) {
	store := metricTestStore(t)
	rel := filepath.Join("devices", "AABBCCDDEE01", "wake")
	at := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	dir := filepath.Join(store.root, rel)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "2026-12-30.jsonl")
	first := `{"at":"2026-12-30T11:00:00Z","value":"ok"}` + "\n"
	if err := os.WriteFile(path, []byte(first+`{"at":"2026-12-30T11:30:00Z"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.append(rel, 28, at, metricTestRow{At: at, Value: "next"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"11:30:00Z"`) {
		t.Fatalf("torn tail was kept: %q", data)
	}
	if lines := strings.Count(string(data), "\n"); lines != 2 {
		t.Fatalf("lines after repair = %d: %q", lines, data)
	}
}

// TestMetricStoreRetentionOnNewDayFile checks that old day files survive a
// same-day append and vanish only when a new day file opens.
func TestMetricStoreRetentionOnNewDayFile(t *testing.T) {
	store := metricTestStore(t)
	rel := filepath.Join("devices", "AABBCCDDEE01", "wake")
	dir := filepath.Join(store.root, rel)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	oldPath := filepath.Join(dir, old.Format(metricDayLayout)+metricFileSuffix)
	if err := os.WriteFile(oldPath, []byte(`{"at":"2026-11-01T12:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	todayPath := filepath.Join(dir, today.Format(metricDayLayout)+metricFileSuffix)
	if err := os.WriteFile(todayPath, []byte(`{"at":"2026-12-30T11:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Today's file already exists: a same-day append is not a new day file and
	// must not prune the old file.
	if err := store.append(rel, 28, today, metricTestRow{At: today}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("same-day append pruned the old file: %v", err)
	}
	tomorrow := today.AddDate(0, 0, 1)
	if err := store.append(rel, 28, tomorrow, metricTestRow{At: tomorrow}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("the old file must be pruned on a new day file: %v", err)
	}
}

// TestMetricStoreReadWhileWriting checks that readers never wait for a writer
// and never see a partial line.
func TestMetricStoreReadWhileWriting(t *testing.T) {
	store := metricTestStore(t)
	rel := filepath.Join("devices", "AABBCCDDEE01", "wake")
	start := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	const count = 200
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < count; i++ {
			at := start.Add(time.Duration(i) * time.Second)
			if err := store.append(rel, 28, at, metricTestRow{At: at, Value: "row"}); err != nil {
				t.Errorf("append: %v", err)
				return
			}
		}
	}()
	for i := 0; i < 20; i++ {
		store.readAll(rel, func(line []byte) {
			var row metricTestRow
			if err := json.Unmarshal(line, &row); err != nil {
				t.Errorf("partial line read: %q", line)
			}
		})
	}
	wg.Wait()
	var rows int
	store.readAll(rel, func(line []byte) {
		var row metricTestRow
		if err := json.Unmarshal(line, &row); err == nil {
			rows++
		}
	})
	if rows != count {
		t.Fatalf("%d rows after writes, want %d", rows, count)
	}
}

// TestWakeStoreWritesUTC checks that a local clock writes UTC at fields and
// chooses the UTC day file (ADR 0288).
func TestWakeStoreWritesUTC(t *testing.T) {
	store := metricTestStore(t)
	s := &Server{metrics: store}
	loc := time.FixedZone("UTC+1", 3600)
	at := time.Date(2027, time.January, 1, 0, 30, 0, 0, loc)
	event := wakeEvent{At: at, Reason: "timer", Page: "eins", Kind: "page"}
	s.appendWakeEvent("AABBCCDDEE01", event)
	path := filepath.Join(store.root, wakeRelDir("AABBCCDDEE01"), "2026-12-31.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"at":"2026-12-31T23:30:00Z"`) {
		t.Fatalf("at is not UTC: %s", data)
	}
	// The seed normalizes its rows the same way.
	seedStore := metricTestStore(t)
	if err := seedStore.seedWakeEvents("AABBCCDDEE02", []wakeEvent{event}); err != nil {
		t.Fatal(err)
	}
	seedPath := filepath.Join(seedStore.root, wakeRelDir("AABBCCDDEE02"), "2026-12-31.jsonl")
	seeded, err := os.ReadFile(seedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(seeded), `"at":"2026-12-31T23:30:00Z"`) {
		t.Fatalf("seed at is not UTC: %s", seeded)
	}
}

func seedTestWakeEvents(t *testing.T, s *Server, key string, events []wakeEvent) {
	t.Helper()
	if err := s.metrics.seedWakeEvents(key, events); err != nil {
		t.Fatal(err)
	}
}

func latestWakeEvent(t *testing.T, s *Server) wakeEvent {
	t.Helper()
	events := s.readWakeEvents("AABBCCDDEE01")
	if len(events) == 0 {
		t.Fatal("no wake events in store")
	}
	return events[len(events)-1]
}

// TestWakeStoreAppendsAndKeepsPrefix checks that a second wake appends only
// bytes and keeps the first line intact.
func TestWakeStoreAppendsAndKeepsPrefix(t *testing.T) {
	store := metricTestStore(t)
	at := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	rel := wakeRelDir("AABBCCDDEE01")
	e1 := wakeEvent{At: at, Reason: "timer", SleepMS: 300000, Page: "eins", Kind: "page", RefreshS: 300, TimerSource: timerSourceCeiling}
	if err := store.append(rel, wakeStorageDays, at, e1); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.root, rel, "2026-12-30.jsonl")
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e2 := wakeEvent{At: at.Add(5 * time.Minute), Reason: "timer", SleepMS: 300000, PrevAwakeMS: 9000, Page: "eins", Kind: "page"}
	if err := store.append(rel, wakeStorageDays, e2.At, e2); err != nil {
		t.Fatal(err)
	}
	both, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(both), string(first)) {
		t.Fatalf("the first line was rewritten:\nfirst %q\nboth %q", first, both)
	}
	if len(both)-len(first) != len(mustJSONLine(t, e2)) {
		t.Fatalf("append bytes = %d, want %d", len(both)-len(first), len(mustJSONLine(t, e2)))
	}
	if len(mustJSONLine(t, e1)) > 256 {
		t.Fatalf("wake row grew beyond the measured bound: %d", len(mustJSONLine(t, e1)))
	}
}

func mustJSONLine(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return append(data, '\n')
}

// TestWakeMigrationSeedsStoreAndClearsState checks the startup seed, the kept
// aggregates and that no secret reaches the metric file.
func TestWakeMigrationSeedsStoreAndClearsState(t *testing.T) {
	dir := t.TempDir()
	dirState := filepath.Join(dir, stateDirName, devicesStateDirName)
	if err := os.MkdirAll(dirState, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	legacy := &deviceState{
		APIKey:   "secret-device-key",
		WakeDays: []wakeDay{{Day: "2026-12-30", Wakes: 4, Reasons: map[string]int{"timer": 4}}},
		WakeEvents: []wakeEvent{
			{At: now.Add(-10 * time.Minute), Reason: "timer", SleepMS: 300000, AwakeMS: 8000,
				Page: "eins", Kind: "page", Redraw: true, RefreshS: 300, TimerSource: timerSourceCeiling},
			{At: now, Reason: "button", SleepMS: 600000, Page: "zwei", Kind: "page"},
		},
	}
	data, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	statePath := deviceStateFile(dirState, "AABBCCDDEE01")
	if err := os.WriteFile(statePath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	// A leftover partial seed directory must be replaced, not merged.
	partial := filepath.Join(dir, stateDirName, stateMetricsDirName, metricDeviceDir, "AABBCCDDEE01", metricWakeStream)
	if err := os.MkdirAll(partial, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(partial, "2026-12-30.jsonl"), []byte("partial\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{Dir: dir, Profiles: map[string]Profile{"small": {Width: 40, Height: 20, PPI: 125}},
		Devices: []Device{{ID: "test", MAC: planDeviceMAC, Profile: "small"}}}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if events := s.readWakeEvents("AABBCCDDEE01"); len(events) != 2 {
		t.Fatalf("seeded events: %+v", events)
	} else if events[0].AwakeMS != 8000 || events[0].TimerSource != timerSourceCeiling {
		t.Fatalf("seeded row lost fields: %+v", events[0])
	}
	saved, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "wake_events") {
		t.Fatalf("state still has the ring: %s", saved)
	}
	if !strings.Contains(string(saved), "wake_days") || !strings.Contains(string(saved), "secret-device-key") {
		t.Fatalf("state lost aggregates or continuity: %s", saved)
	}
	storePath := filepath.Join(dir, stateDirName, stateMetricsDirName, metricDeviceDir, "AABBCCDDEE01", metricWakeStream, "2026-12-30.jsonl")
	metric, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(metric), "secret-device-key") || strings.Contains(string(metric), "partial") {
		t.Fatalf("metric file has a secret or partial seed: %s", metric)
	}
	requireFileMode(t, storePath, 0o600)
	// A second start is idempotent and adds no rows.
	reopened, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if events := reopened.readWakeEvents("AABBCCDDEE01"); len(events) != 2 {
		t.Fatalf("second start duplicated rows: %+v", events)
	}
}

// TestWakeSyncStoresEventAndSkipsVirtual checks that a real sync appends one
// row and a virtual display appends none.
func TestWakeSyncStoresEventAndSkipsVirtual(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	events := s.readWakeEvents("AABBCCDDEE01")
	if len(events) != 1 || events[0].TimerSource == "" || events[0].RefreshS == 0 {
		t.Fatalf("stored sync event: %+v", events)
	}
	cfg := s.config()
	st := s.state["AABBCCDDEE01"]
	s.serveSync(cfg, &cfg.Devices[0], st, &syncRequest{Reason: "timer"}, s.now(),
		syncOptions{virtual: true, generation: st.Generation, clientIP: "127.0.0.1"})
	if got := s.readWakeEvents("AABBCCDDEE01"); len(got) != len(events) {
		t.Fatalf("a virtual sync entered the store: %+v", got)
	}
}

// TestForgetRemovesMetricAndLogStores checks that forget removes the state
// file and both device store directories; a missing store is success.
func TestForgetRemovesMetricAndLogStores(t *testing.T) {
	s, _ := planServer(t, testPlan)
	key := "AABBCCDDEE01"
	st := &deviceState{APIKey: "key"}
	data, _ := json.Marshal(st)
	if err := os.MkdirAll(s.devicesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(deviceStateFile(s.devicesDir, key), data, 0o600); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.state[key] = st
	s.mu.Unlock()
	metricDir := filepath.Join(s.metrics.root, metricDeviceDir, key, metricWakeStream)
	logDir := filepath.Join(s.config().StateDir, stateLogsDirName, metricDeviceDir, key)
	for _, dir := range []string{metricDir, logDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "x.jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.forgetDeviceState(key); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{deviceStateFile(s.devicesDir, key), filepath.Dir(metricDir), logDir} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s still exists: %v", path, err)
		}
	}
	if err := s.forgetDeviceState(key); err != nil {
		t.Fatalf("a second forget must succeed: %v", err)
	}
}

// TestMaintenanceListsAndDeletesOrphanStores checks orphan metric and device
// log directories without a state file.
func TestMaintenanceListsAndDeletesOrphanStores(t *testing.T) {
	s, _ := planServer(t, testPlan)
	cfg := s.config()
	orphanMetric := "AABBCCDDEE99"
	orphanLog := "AABBCCDDEE98"
	configured := "AABBCCDDEE01"
	paths := []string{
		filepath.Join(cfg.StateDir, stateMetricsDirName, metricDeviceDir, orphanMetric, metricWakeStream),
		filepath.Join(cfg.StateDir, stateLogsDirName, metricDeviceDir, orphanLog),
		filepath.Join(cfg.StateDir, stateMetricsDirName, metricDeviceDir, configured, metricWakeStream),
	}
	for _, dir := range paths {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "2026-12-30.jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	body := htmlRequest(t, s, "/ui/system/maintenance?preview=devices").Body.String()
	if !strings.Contains(body, "AA:BB:CC:DD:EE:99") || !strings.Contains(body, "AA:BB:CC:DD:EE:98") {
		t.Fatalf("preview misses orphan stores: %s", body)
	}
	if strings.Contains(body, "AA:BB:CC:DD:EE:01") {
		t.Fatalf("preview lists a configured store: %s", body)
	}
	token := maintenanceTokenFromBody(t, body)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/ui/system/maintenance/delete", strings.NewReader("kind=devices&token="+token))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("delete: %d", rec.Code)
	}
	for i, dir := range paths {
		_, err := os.Stat(dir)
		if i < len(paths)-1 && !os.IsNotExist(err) {
			t.Fatalf("orphan store stays: %s %v", dir, err)
		}
		if i == len(paths)-1 && err != nil {
			t.Fatalf("configured store was removed: %s %v", dir, err)
		}
	}
}
