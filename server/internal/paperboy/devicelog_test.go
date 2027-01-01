package paperboy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func deviceLogStoreServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	stateDir := filepath.Join(dir, stateDirName)
	return &Server{deviceLogs: newDeviceLogStore(stateDir)}, stateDir
}

// TestDeviceLogStoreAppendFormatAndPermissions checks the path, compact JSONL
// row fields, UTC day, newline, file mode 0600 and directory mode 0700.
func TestDeviceLogStoreAppendFormatAndPermissions(t *testing.T) {
	s, stateDir := deviceLogStoreServer(t)
	key := "AABBCCDDEE01"
	loc := time.FixedZone("UTC+1", 3600)
	received := time.Date(2027, time.January, 1, 0, 30, 0, 0, loc)
	s.appendDeviceLog(key, []deviceLogEntry{
		{Time: received.Unix(), ID: 7, Level: "warn", Message: "image download failed", Source: "http"},
	}, received)
	dir := filepath.Join(stateDir, stateLogsDirName, metricDeviceDir, key)
	path := filepath.Join(dir, "2026-12-31.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "\n") || strings.Count(string(data), "\n") != 1 ||
		strings.Contains(string(data), "\n ") {
		t.Fatalf("not compact JSONL: %q", data)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &raw); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"at", "time", "level", "message", "source", "id"} {
		if _, ok := raw[field]; !ok {
			t.Fatalf("row lacks %q: %s", field, data)
		}
	}
	if len(raw) != 6 {
		t.Fatalf("row has unexpected fields: %s", data)
	}
	var row deviceLogLine
	if err := json.Unmarshal(data, &row); err != nil {
		t.Fatal(err)
	}
	if !row.At.Equal(received.UTC()) || row.At.Location() != time.UTC ||
		row.Time != received.Unix() || row.ID != 7 || row.Level != "warn" ||
		row.Source != "http" || row.Message != "image download failed" {
		t.Fatalf("row: %+v", row)
	}
	if !strings.Contains(string(data), `"at":"2026-12-31T23:30:00Z"`) {
		t.Fatalf("at is not UTC: %s", data)
	}
	requireFileMode(t, path, 0o600)
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode: %v %v", fi, err)
		}
	}
}

// TestDeviceLogRepeatedDeliveryDedup checks that an entry with an ID or time
// is stored once across batches, retries and a restart, while anonymous
// entries stay appended.
func TestDeviceLogRepeatedDeliveryDedup(t *testing.T) {
	s, stateDir := deviceLogStoreServer(t)
	key := "AABBCCDDEE01"
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	entry := deviceLogEntry{Time: at.Unix(), ID: 7, Level: "warn", Message: "image download failed", Source: "http"}
	// Duplicate within one delivery and across a repeated sync.
	s.appendDeviceLog(key, []deviceLogEntry{entry, entry}, at)
	s.appendDeviceLog(key, []deviceLogEntry{entry}, at.Add(time.Minute))
	// An entry without time and ID cannot be told apart and stays appended.
	anon := deviceLogEntry{Level: "warn", Message: "anonymous"}
	s.appendDeviceLog(key, []deviceLogEntry{anon}, at)
	s.appendDeviceLog(key, []deviceLogEntry{anon}, at.Add(time.Minute))

	// A new server over the same store hydrates dedup from the newest rows.
	restarted := &Server{deviceLogs: newDeviceLogStore(filepath.Join(filepath.Dir(stateDir), stateDirName))}
	restarted.appendDeviceLog(key, []deviceLogEntry{entry}, at.Add(2*time.Minute))
	rows := restarted.readDeviceLog(key, 0)
	var numbered, anonymous int
	for _, row := range rows {
		switch row.Message {
		case "image download failed":
			numbered++
		case "anonymous":
			anonymous++
		}
	}
	if numbered != 1 || anonymous != 2 {
		t.Fatalf("numbered=%d anonymous=%d rows=%+v", numbered, anonymous, rows)
	}
}

// TestDeviceLogRetentionOnNewDayFile checks that old day files survive a
// same-day append and vanish only when a new UTC day file opens.
func TestDeviceLogRetentionOnNewDayFile(t *testing.T) {
	s, stateDir := deviceLogStoreServer(t)
	key := "AABBCCDDEE01"
	dir := filepath.Join(stateDir, stateLogsDirName, metricDeviceDir, key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(dir, "2026-11-01.jsonl")
	if err := os.WriteFile(oldPath, []byte(`{"at":"2026-11-01T12:00:00Z","time":0,"level":"info","message":"old","source":"","id":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	todayPath := filepath.Join(dir, "2026-12-30.jsonl")
	if err := os.WriteFile(todayPath, []byte(`{"at":"2026-12-30T11:00:00Z","time":0,"level":"info","message":"today","source":"","id":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Reading and appending on an existing day must not prune.
	if rows := s.readDeviceLog(key, 0); len(rows) != 2 {
		t.Fatalf("read rows: %+v", rows)
	}
	s.appendDeviceLog(key, []deviceLogEntry{{ID: 2, Time: today.Unix(), Message: "same day"}}, today)
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("same-day append pruned the old file: %v", err)
	}
	s.appendDeviceLog(key, []deviceLogEntry{{ID: 3, Time: today.AddDate(0, 0, 1).Unix(), Message: "next"}}, today.AddDate(0, 0, 1))
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("the old file must be pruned on a new day file: %v", err)
	}
	if _, err := os.Stat(todayPath); err != nil {
		t.Fatalf("the previous kept day vanished: %v", err)
	}
}

// TestDeviceLogMigrationSeedsStoreAndClearsState checks the startup seed, a
// replaced partial seed, idempotence and that no state secret reaches the log.
func TestDeviceLogMigrationSeedsStoreAndClearsState(t *testing.T) {
	dir := t.TempDir()
	dirState := filepath.Join(dir, stateDirName, devicesStateDirName)
	if err := os.MkdirAll(dirState, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	legacy := &deviceState{
		APIKey: "secret-device-key",
		Page:   2,
		Log: []deviceLogLine{
			{At: now.Add(-10 * time.Minute), Time: now.Add(-10 * time.Minute).Unix(), ID: 1, Level: "info", Message: "timing boot", Source: "firmware"},
			{At: now, Time: now.Unix(), ID: 2, Level: "warn", Message: "image download failed", Source: "http"},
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
	// A leftover partial seed must be replaced, not merged.
	partial := filepath.Join(dir, stateDirName, stateLogsDirName, metricDeviceDir, "AABBCCDDEE01")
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
	rows := s.readDeviceLog("AABBCCDDEE01", 0)
	if len(rows) != 2 {
		t.Fatalf("seeded rows: %+v", rows)
	}
	if rows[0].Message != "timing boot" || rows[0].ID != 1 || rows[1].Source != "http" || rows[1].Level != "warn" {
		t.Fatalf("seeded rows lost fields: %+v", rows)
	}
	saved, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), `"log"`) {
		t.Fatalf("state still has the log ring: %s", saved)
	}
	if !strings.Contains(string(saved), "secret-device-key") || !strings.Contains(string(saved), `"page": 2`) {
		t.Fatalf("state lost continuity: %s", saved)
	}
	storeDir := filepath.Join(dir, stateDirName, stateLogsDirName, metricDeviceDir, "AABBCCDDEE01")
	storePath := filepath.Join(storeDir, "2026-12-30.jsonl")
	stored, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "secret-device-key") || strings.Contains(string(stored), "partial") {
		t.Fatalf("log file has a secret or partial seed: %s", stored)
	}
	requireFileMode(t, storePath, 0o600)
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(storeDir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("store dir mode: %v %v", fi, err)
		}
	}
	// A second start is idempotent and adds no rows.
	reopened, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if rows := reopened.readDeviceLog("AABBCCDDEE01", 0); len(rows) != 2 {
		t.Fatalf("second start duplicated rows: %+v", rows)
	}
}

// TestDeviceLogMissingAndBrokenStore checks that a missing store reads empty
// and malformed or torn lines are skipped.
func TestDeviceLogMissingAndBrokenStore(t *testing.T) {
	s := editorServer(t)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"aa:bb:cc:dd:ee:01\"\n")
	s.config().Timezone = time.UTC
	key := s.config().Devices[0].stateKey()
	if rows := s.readDeviceLog(key, 0); len(rows) != 0 {
		t.Fatalf("missing store returned rows: %+v", rows)
	}
	body := request(t, s, http.MethodGet, "/ui/system/logs?device=test", nil, nil).Body.String()
	if !strings.Contains(body, "No device log lines yet.") {
		t.Fatalf("missing store must show the empty state:\n%s", body)
	}
	dir := filepath.Join(s.config().StateDir, stateLogsDirName, metricDeviceDir, key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	content := "{broken\n" +
		`{"at":"2026-12-30T12:00:00Z","time":0,"level":"warn","message":"valid after broken","source":"firmware","id":3}` + "\n" +
		`{"at":"2026-12-30T12:01:00Z"` // torn tail without newline
	if err := os.WriteFile(filepath.Join(dir, "2026-12-30.jsonl"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := s.readDeviceLog(key, 0)
	if len(rows) != 1 || rows[0].Message != "valid after broken" {
		t.Fatalf("broken store rows: %+v", rows)
	}
	body = request(t, s, http.MethodGet, "/ui/system/logs?device=test", nil, nil).Body.String()
	if !strings.Contains(body, "valid after broken") || strings.Contains(body, "{broken") {
		t.Fatalf("logs page did not skip the broken lines:\n%s", body)
	}
}

// TestDeviceEditorNewest100FromStore checks that the editor renders the newest
// 100 lines from the store, newest first, without the legacy state ring and
// without taking the state lock.
func TestDeviceEditorNewest100FromStore(t *testing.T) {
	s := editorServer(t)
	writeDeviceFile(t, s.config().Dir, "test", "display_type: small\nmac: \"aa:bb:cc:dd:ee:01\"\n")
	s.config().Timezone = time.UTC
	key := s.config().Devices[0].stateKey()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	entries := make([]deviceLogEntry, 0, 105)
	for i := 1; i <= 105; i++ {
		entries = append(entries, deviceLogEntry{ID: i, Time: at.Unix() + int64(i), Level: "info",
			Message: fmt.Sprintf("line %d", i)})
	}
	s.appendDeviceLog(key, entries, at)
	s.state[key] = &deviceState{Log: []deviceLogLine{{ID: 999, At: at, Message: "from legacy state"}}}

	cfg := s.config()
	s.mu.Lock()
	done := make(chan []deviceLogRow, 1)
	go func() { done <- s.deviceLogRows(cfg, "test") }()
	var rows []deviceLogRow
	select {
	case rows = <-done:
	case <-time.After(2 * time.Second):
		s.mu.Unlock()
		t.Fatal("deviceLogRows must not take the state lock")
	}
	s.mu.Unlock()
	if len(rows) != deviceLogLimit || rows[0].Message != "line 105" || rows[len(rows)-1].Message != "line 6" {
		t.Fatalf("editor rows: %d %q ... %q", len(rows), rows[0].Message, rows[len(rows)-1].Message)
	}

	body := request(t, s, http.MethodGet, "/ui/system/logs?device=test", nil, nil).Body.String()
	if !strings.Contains(body, "line 105") || !strings.Contains(body, "line 6") ||
		strings.Contains(body, "line 5<") || strings.Contains(body, "line 5 ") ||
		strings.Contains(body, "from legacy state") {
		t.Fatalf("logs page must show the newest 100 store lines:\n%s", body)
	}
	if strings.Index(body, "line 105") > strings.Index(body, "line 6") {
		t.Fatalf("the log must show the newest line first:\n%s", body)
	}
}

// TestDeviceLogVirtualDisplayRecordsNothing checks that a virtual sync writes
// no device log rows.
func TestDeviceLogVirtualDisplayRecordsNothing(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	cfg := s.config()
	key := cfg.Devices[0].stateKey()
	st := s.state[key]
	s.serveSync(cfg, &cfg.Devices[0], st,
		&syncRequest{Reason: "timer", Family: firmwareFamilyIDF, Log: []deviceLogEntry{
			{Time: now.Unix(), ID: 5, Level: "warn", Message: "virtual line", Source: "firmware"},
		}}, *now, syncOptions{virtual: true, generation: st.Generation, clientIP: "127.0.0.1"})
	if rows := s.readDeviceLog(key, 0); len(rows) != 0 {
		t.Fatalf("a virtual display entered the device log store: %+v", rows)
	}
	dir := filepath.Join(cfg.StateDir, stateLogsDirName, metricDeviceDir, key)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("a virtual display created a log directory: %v", err)
	}
}
