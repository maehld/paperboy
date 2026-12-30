package paperboy

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// deviceLogEntry is one firmware log entry delivered with a sync (ADR 0042).
// The firmware may buffer entries it could not deliver and send them with a
// later sync, so an entry can be hours old.
type deviceLogEntry struct {
	Time    int64  `json:"time"` // Unix seconds on the device clock; 0 = unknown
	ID      int    `json:"id"`   // optional sequence number, used to drop repeated deliveries
	Level   string `json:"level"`
	Message string `json:"message"`
	Source  string `json:"source"` // firmware component or file
}

// deviceLogLine is one firmware log row in state/logs/devices/<MAC>/ (ADR 0288).
// Time comes from the device clock and stays 0 while the clock is unset; At is
// when Paperboy received the line, so the editor can always show a time.
type deviceLogLine struct {
	At      time.Time `json:"at"`
	Time    int64     `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
	Source  string    `json:"source"`
	ID      int       `json:"id"`
}

// deviceLogLimit is the number of newest lines the device editor shows and the
// bound of the in-memory delivery deduplication.
const deviceLogLimit = 100

// deviceLogStorageDays is the retention of the device log stream (ADR 0288).
const deviceLogStorageDays = 28

// deviceLogRelDir is the daily file directory of one device under state/logs.
func deviceLogRelDir(key string) string {
	return filepath.Join(metricDeviceDir, strings.ToUpper(key))
}

// deviceLogLineKey identifies a row across repeated deliveries, like the old
// state ring did. Entries without a time and an ID cannot be told apart.
func deviceLogLineKey(line deviceLogLine) string {
	if line.Time <= 0 && line.ID <= 0 {
		return ""
	}
	return fmt.Sprintf("%d|%d|%s", line.ID, line.Time, line.Message)
}

// deviceLogEntryKey identifies a delivered entry before it becomes a row.
func deviceLogEntryKey(e deviceLogEntry) string {
	return deviceLogLineKey(deviceLogLine{Time: e.Time, ID: e.ID, Message: e.Message})
}

// appendDeviceLog appends the delivered lines of one sync to the daily device
// log store (ADR 0288). It runs outside the global state lock; the per-device
// state lock keeps the order. A repeated delivery of an entry with an ID or a
// time is dropped.
func (s *Server) appendDeviceLog(key string, entries []deviceLogEntry, now time.Time) {
	if s.deviceLogs == nil || key == "" || len(entries) == 0 {
		return
	}
	now = now.UTC()
	relDir := deviceLogRelDir(key)
	s.deviceLogMu.Lock()
	defer s.deviceLogMu.Unlock()
	if s.deviceLogRecent == nil {
		s.deviceLogRecent = map[string][]string{}
	}
	recent, ok := s.deviceLogRecent[key]
	if !ok {
		recent = s.loadRecentDeviceLogKeys(relDir)
	}
	contains := func(list []string, want string) bool {
		for _, have := range list {
			if have == want {
				return true
			}
		}
		return false
	}
	var lines [][]byte
	var added []string // one key (or empty for an anonymous row) per appended row
	for _, e := range entries {
		entryKey := deviceLogEntryKey(e)
		if entryKey != "" && (contains(recent, entryKey) || contains(added, entryKey)) {
			continue
		}
		line := deviceLogLine{At: now, Time: e.Time, Level: e.Level, Message: e.Message,
			Source: e.Source, ID: e.ID}
		data, err := json.Marshal(line)
		if err != nil {
			continue
		}
		lines = append(lines, append(data, '\n'))
		added = append(added, entryKey)
	}
	if len(added) == 0 {
		s.deviceLogRecent[key] = recent
		return
	}
	if err := s.deviceLogs.appendLines(relDir, deviceLogStorageDays, now, lines); err != nil {
		slog.Error("failed to store device log", "device", key, "error", err)
		return
	}
	recent = append(recent, added...)
	if len(recent) > deviceLogLimit {
		recent = append([]string(nil), recent[len(recent)-deviceLogLimit:]...)
	}
	s.deviceLogRecent[key] = recent
}

// loadRecentDeviceLogKeys hydrates the delivery deduplication from the newest
// rows of the store, so a retry after a restart is still dropped.
func (s *Server) loadRecentDeviceLogKeys(relDir string) []string {
	var keys []string
	s.deviceLogs.readAll(relDir, func(raw []byte) {
		var line deviceLogLine
		if err := json.Unmarshal(raw, &line); err != nil {
			return
		}
		keys = append(keys, deviceLogLineKey(line))
	})
	if len(keys) > deviceLogLimit {
		keys = append([]string(nil), keys[len(keys)-deviceLogLimit:]...)
	}
	return keys
}

// readDeviceLog returns up to the newest limit rows of one device in time
// order (oldest first). It reads the daily files without the state lock; a
// missing or broken store reads as empty.
func (s *Server) readDeviceLog(key string, limit int) []deviceLogLine {
	if s.deviceLogs == nil || key == "" {
		return nil
	}
	var lines []deviceLogLine
	s.deviceLogs.readAll(deviceLogRelDir(key), func(raw []byte) {
		var line deviceLogLine
		if err := json.Unmarshal(raw, &line); err != nil {
			return
		}
		if limit <= 0 || len(lines) < limit {
			lines = append(lines, line)
			return
		}
		copy(lines, lines[1:])
		lines[len(lines)-1] = line
	})
	return lines
}

// seedDeviceLogs writes the migrated state rows as daily files, replacing a
// partial earlier seed (ADR 0288).
func (m *metricStore) seedDeviceLogs(key string, lines []deviceLogLine) error {
	files := map[string][]byte{}
	for _, line := range lines {
		line.At = line.At.UTC()
		day := line.At.Format(metricDayLayout)
		data, err := json.Marshal(line)
		if err != nil {
			return err
		}
		files[day] = append(files[day], append(data, '\n')...)
	}
	return m.replaceDeviceFiles(key, "", files)
}

// migrateDeviceLogs seeds the device log store from the legacy state ring and
// removes the ring after a successful seed (ADR 0288). The server runs this
// before it serves requests.
func (s *Server) migrateDeviceLogs() {
	if s.deviceLogs == nil {
		return
	}
	var keys []string
	s.mu.Lock()
	for key, st := range s.state {
		if st != nil && len(st.Log) > 0 {
			keys = append(keys, key)
		}
	}
	s.mu.Unlock()
	sort.Strings(keys)
	for _, key := range keys {
		s.mu.Lock()
		st := s.state[key]
		var lines []deviceLogLine
		if st != nil {
			lines = append([]deviceLogLine(nil), st.Log...)
		}
		s.mu.Unlock()
		if len(lines) == 0 {
			continue
		}
		sort.SliceStable(lines, func(i, j int) bool { return lines[i].At.Before(lines[j].At) })
		if err := s.deviceLogs.seedDeviceLogs(key, lines); err != nil {
			slog.Error("failed to seed device logs from state", "device", key, "error", err)
			continue
		}
		s.mu.Lock()
		st = s.state[key]
		var data []byte
		if st != nil {
			st.Log = nil
			data = s.stateSnapshotLocked(st)
		}
		s.mu.Unlock()
		if len(data) > 0 {
			if err := writeStateFile(deviceStateFile(s.devicesDir, key), data); err != nil {
				slog.Error("failed to save state after device log seed", "device", key, "error", err)
			}
		}
		s.deviceLogMu.Lock()
		delete(s.deviceLogRecent, key)
		s.deviceLogMu.Unlock()
	}
}

// forgetDeviceLogSeen drops the in-memory deduplication of one device after
// its store is removed.
func (s *Server) forgetDeviceLogSeen(key string) {
	s.deviceLogMu.Lock()
	delete(s.deviceLogRecent, key)
	s.deviceLogMu.Unlock()
}

// key identifies an entry across repeated deliveries. Entries without a time
// and an ID cannot be told apart and are always logged.
func (e deviceLogEntry) key(device string) (string, bool) {
	if e.Time == 0 && e.ID == 0 {
		return "", false
	}
	return fmt.Sprintf("%s|%d|%d|%s", device, e.ID, e.Time, e.Message), true
}

// firmwareLevel maps the firmware level names onto the shorter names used in
// the journal attribute.
func (e deviceLogEntry) firmwareLevel() string {
	switch strings.ToLower(e.Level) {
	case "debug", "verbose":
		return "debug"
	case "warn", "warning":
		return "warn"
	case "error", "critical":
		return "error"
	default:
		return "info"
	}
}

// logDevice writes one line per delivered entry at debug level. The lines are
// stored per device and shown in the device editor, so the journal carries
// them only when the operator asks for debug output.
func (s *Server) logDevice(device string, entries []deviceLogEntry) {
	now := s.now()
	for _, entry := range entries {
		// A sync that failed is repeated with the same entries.
		if key, ok := entry.key(device); ok && !s.logs.first(key, now) {
			continue
		}
		attrs := []any{"device", device, "firmware_level", entry.firmwareLevel(), "message", entry.Message}
		if entry.Source != "" {
			attrs = append(attrs, "source", entry.Source)
		}
		// Times come from the device clock: a positive distance means the entry
		// waited in the device buffer, a negative one a clock ahead of ours.
		if entry.Time > 0 {
			switch age := now.Sub(time.Unix(entry.Time, 0)); {
			case age >= time.Minute:
				attrs = append(attrs, "age", age.Round(time.Minute))
			case age <= -time.Minute:
				attrs = append(attrs, "skew", (-age).Round(time.Minute))
			}
		}
		slog.Debug("display log", attrs...)
	}
}

// logSeen remembers delivered entries so a repeated delivery is logged only once.
type logSeen struct {
	mu    sync.Mutex
	seen  map[string]time.Time
	limit int
	ttl   time.Duration
}

func newLogSeen() *logSeen {
	return &logSeen{seen: map[string]time.Time{}, limit: 1024, ttl: 24 * time.Hour}
}

// first reports whether key is new and remembers it for the next calls.
func (l *logSeen) first(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, at := range l.seen {
		if now.Sub(at) > l.ttl {
			delete(l.seen, k)
		}
	}
	if _, ok := l.seen[key]; ok {
		return false
	}
	// A full bookkeeping must not swallow messages.
	if len(l.seen) >= l.limit {
		return true
	}
	l.seen[key] = now
	return true
}
