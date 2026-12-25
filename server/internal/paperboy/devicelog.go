package paperboy

import (
	"fmt"
	"log/slog"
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

// deviceLogLine is one firmware log line kept in the device state (ADR 0171).
// Time comes from the device clock and stays 0 while the clock is unset; At is
// when Paperboy received the line, so the editor can always show a time.
type deviceLogLine struct {
	Time    int64     `json:"time,omitempty"`
	At      time.Time `json:"at"`
	Level   string    `json:"level,omitempty"`
	Message string    `json:"message"`
	Source  string    `json:"source,omitempty"`
	ID      int       `json:"id,omitempty"`
}

// deviceLogLimit bounds the lines kept per device. The firmware sends the
// newest lines first, and an old entry must not grow the state file without
// end (ADR 0171).
const deviceLogLimit = 100

// addDeviceLog appends the lines of one sync and keeps the newest
// deviceLogLimit. A repeated delivery is dropped when the line carries an ID or
// a time; entries without both cannot be told apart, like in the journal.
func (st *deviceState) addDeviceLog(entries []deviceLogEntry, now time.Time) {
	for _, e := range entries {
		if (e.ID > 0 || e.Time > 0) && st.hasDeviceLog(e) {
			continue
		}
		st.Log = append(st.Log, deviceLogLine{Time: e.Time, At: now, Level: e.Level, Message: e.Message,
			Source: e.Source, ID: e.ID})
	}
	if len(st.Log) > deviceLogLimit {
		st.Log = append([]deviceLogLine(nil), st.Log[len(st.Log)-deviceLogLimit:]...)
	}
}

// hasDeviceLog reports whether the state already holds this entry.
func (st *deviceState) hasDeviceLog(e deviceLogEntry) bool {
	for _, line := range st.Log {
		if line.ID == e.ID && line.Time == e.Time && line.Message == e.Message {
			return true
		}
	}
	return false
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
