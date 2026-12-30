package paperboy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Daily metric files live under state/metrics/ (ADR 0288). A stream is a
// directory of UTC day files; each line is one compact JSON object with an at
// field. The writer appends complete lines and never rewrites an earlier one.
const (
	stateMetricsDirName = "metrics"
	stateLogsDirName    = "logs"

	metricDayLayout  = "2006-01-02"
	metricFileSuffix = ".jsonl"
	metricFileMode   = 0o600
	metricDirMode    = 0o700
	metricTailChunk  = 32 * 1024
	wakeStorageDays  = 28
	metricDeviceDir  = "devices"
	metricWakeStream = "wake"
)

// metricStore owns the append-only daily files of one instance. Readers open
// their own file handles and take no lock here, so a UI read never waits for a
// sync.
type metricStore struct {
	root string // state/metrics

	mu      sync.Mutex
	streams map[string]*sync.Mutex
	logged  map[string]bool
}

func newMetricStore(stateDir string) *metricStore {
	return newDailyStore(filepath.Join(stateDir, stateMetricsDirName))
}

// newDeviceLogStore opens the device log store under state/logs (ADR 0288).
func newDeviceLogStore(stateDir string) *metricStore {
	return newDailyStore(filepath.Join(stateDir, stateLogsDirName))
}

func newDailyStore(root string) *metricStore {
	return &metricStore{
		root:    root,
		streams: map[string]*sync.Mutex{},
		logged:  map[string]bool{},
	}
}

func (m *metricStore) streamLock(relDir string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	lock := m.streams[relDir]
	if lock == nil {
		lock = &sync.Mutex{}
		m.streams[relDir] = lock
	}
	return lock
}

// noteOnce logs a broken file once until the process restarts (ADR 0288).
func (m *metricStore) noteOnce(key, message string, err error) {
	m.mu.Lock()
	if m.logged[key] {
		m.mu.Unlock()
		return
	}
	m.logged[key] = true
	m.mu.Unlock()
	slog.Warn(message, "error", err)
}

// append writes one compact JSON line to the UTC day file of relDir. The
// caller passes the at value of value in UTC. The retention days delete old
// day files only when a new day file opens.
func (m *metricStore) append(relDir string, retentionDays int, at time.Time, value any) error {
	line, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return m.appendLines(relDir, retentionDays, at, [][]byte{append(line, '\n')})
}

// appendLines writes complete JSON lines to the UTC day file of relDir in one
// append handle. Each line already ends with a newline.
func (m *metricStore) appendLines(relDir string, retentionDays int, at time.Time, lines [][]byte) error {
	if len(lines) == 0 {
		return nil
	}
	lock := m.streamLock(relDir)
	lock.Lock()
	defer lock.Unlock()
	dir := filepath.Join(m.root, relDir)
	if err := os.MkdirAll(dir, metricDirMode); err != nil {
		return err
	}
	day := at.UTC().Format(metricDayLayout)
	path := filepath.Join(dir, day+metricFileSuffix)
	_, statErr := os.Stat(path)
	newFile := errors.Is(statErr, fs.ErrNotExist)
	if statErr != nil && !newFile {
		return statErr
	}
	if !newFile {
		if err := repairMetricTail(path); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE, metricFileMode)
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := f.Chmod(metricFileMode); err != nil {
			f.Close()
			return err
		}
	}
	var writeErr error
	for _, line := range lines {
		if _, writeErr = f.Write(line); writeErr != nil {
			break
		}
	}
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if newFile {
		m.prune(dir, at, retentionDays)
	}
	return nil
}

// repairMetricTail drops an incomplete trailing line of a crashed write, so
// the next append starts on a clean line. It opens the file without O_APPEND,
// because Windows does not allow SetEndOfFile on an append-only handle.
func repairMetricTail(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, metricFileMode)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	if size == 0 {
		return nil
	}
	var last [1]byte
	if _, err := f.ReadAt(last[:], size-1); err != nil {
		return err
	}
	if last[0] == '\n' {
		return nil
	}
	buf := make([]byte, metricTailChunk)
	for end := size; end > 0; {
		start := end - int64(len(buf))
		if start < 0 {
			start = 0
		}
		n, readErr := f.ReadAt(buf[:int(end-start)], start)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return readErr
		}
		if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
			return f.Truncate(start + int64(i) + 1)
		}
		end = start
	}
	return f.Truncate(0)
}

// prune removes day files older than the retention window. It runs after a
// new day file was created, never at startup.
func (m *metricStore) prune(dir string, now time.Time, retentionDays int) {
	if retentionDays <= 0 {
		return
	}
	cutoff := now.UTC().AddDate(0, 0, -(retentionDays - 1)).Format(metricDayLayout)
	entries, err := os.ReadDir(dir)
	if err != nil {
		m.noteOnce("prune:"+dir, "failed to read metric directory", err)
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), metricFileSuffix) {
			continue
		}
		day := strings.TrimSuffix(entry.Name(), metricFileSuffix)
		if _, err := time.Parse(metricDayLayout, day); err != nil || day >= cutoff {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			m.noteOnce("remove:"+path, "failed to remove old metric file", err)
		}
	}
}

// readRange scans the UTC day files covering [from, to) and passes each valid
// line to fn. A missing directory reads as empty; a malformed or torn line is
// skipped; an unreadable file logs once and reads as empty.
func (m *metricStore) readRange(relDir string, from, to time.Time, fn func([]byte)) {
	m.scan(relDir, from, to, true, fn)
}

// readAll scans every retained day file of a stream.
func (m *metricStore) readAll(relDir string, fn func([]byte)) {
	m.scan(relDir, time.Time{}, time.Time{}, false, fn)
}

func (m *metricStore) scan(relDir string, from, to time.Time, bounded bool, fn func([]byte)) {
	dir := filepath.Join(m.root, relDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			m.noteOnce("read:"+dir, "failed to read metric directory", err)
		}
		return
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	startDay, endDay := "", ""
	if bounded {
		startDay = from.UTC().Format(metricDayLayout)
		endDay = to.UTC().Format(metricDayLayout)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), metricFileSuffix) {
			continue
		}
		day := strings.TrimSuffix(entry.Name(), metricFileSuffix)
		if _, err := time.Parse(metricDayLayout, day); err != nil {
			continue
		}
		if bounded && (day < startDay || day > endDay) {
			continue
		}
		m.scanFile(filepath.Join(dir, entry.Name()), from, to, bounded, fn)
	}
}

func (m *metricStore) scanFile(path string, from, to time.Time, bounded bool, fn func([]byte)) {
	f, err := os.Open(path)
	if err != nil {
		m.noteOnce("open:"+path, "failed to open metric file", err)
		return
	}
	defer f.Close()
	reader := bufio.NewReaderSize(f, 64*1024)
	bad := 0
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			line = line[:len(line)-1]
			if len(line) > 0 {
				var mark struct {
					At time.Time `json:"at"`
				}
				if err := json.Unmarshal(line, &mark); err != nil || mark.At.IsZero() {
					bad++
				} else if !bounded || (!mark.At.Before(from) && mark.At.Before(to)) {
					fn(line)
				}
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				m.noteOnce("read:"+path, "failed to read metric file", readErr)
			}
			break
		}
	}
	if bad > 0 {
		m.noteOnce("malformed:"+path, fmt.Sprintf("skipped %d malformed metric lines", bad),
			fmt.Errorf("%s: %d malformed lines", path, bad))
	}
}

func wakeRelDir(key string) string {
	return filepath.Join(metricDeviceDir, strings.ToUpper(key), metricWakeStream)
}

// appendWakeEvent appends one sync to the wake stream of a device. Callers
// hold the per-device state lock, not the global state lock.
func (s *Server) appendWakeEvent(key string, event wakeEvent) {
	if s.metrics == nil {
		return
	}
	event.At = event.At.UTC()
	if err := s.metrics.append(wakeRelDir(key), wakeStorageDays, event.At, event); err != nil {
		slog.Error("failed to store wake event", "device", key, "error", err)
	}
}

// readWakeEvents returns all retained wake events of a device in time order.
// The awake time reported with a later sync is attached to the phase start
// when the rows are read.
func (s *Server) readWakeEvents(key string) []wakeEvent {
	if s.metrics == nil {
		return nil
	}
	var events []wakeEvent
	s.metrics.readAll(wakeRelDir(key), func(line []byte) {
		var event wakeEvent
		if err := json.Unmarshal(line, &event); err != nil {
			return
		}
		if event.PrevAwakeMS != 0 {
			if event.PrevAwakeMS > 0 {
				attachAwake(events, event.PrevAwakeMS)
			}
			event.PrevAwakeMS = 0
		}
		events = append(events, event)
	})
	sort.SliceStable(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	return events
}

// seedWakeEvents builds a temporary device directory with the migrated wake
// rows, replaces the device directory and leaves the state file untouched.
// The caller clears and saves the state after this succeeds.
func (m *metricStore) seedWakeEvents(key string, events []wakeEvent) error {
	files := map[string][]byte{}
	for _, event := range events {
		event.At = event.At.UTC()
		day := event.At.Format(metricDayLayout)
		line, err := json.Marshal(event)
		if err != nil {
			return err
		}
		files[day] = append(files[day], append(line, '\n')...)
	}
	return m.replaceDeviceFiles(key, metricWakeStream, files)
}

// replaceDeviceFiles builds a temporary device directory with the given day
// files under stream (empty for the device log root), then replaces the
// device directory atomically. A partial earlier seed is replaced.
func (m *metricStore) replaceDeviceFiles(key, stream string, files map[string][]byte) error {
	parent := filepath.Join(m.root, metricDeviceDir)
	if err := os.MkdirAll(parent, metricDirMode); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, "."+strings.ToUpper(key)+"-")
	if err != nil {
		return err
	}
	moved := false
	defer func() {
		if !moved {
			_ = os.RemoveAll(tmp)
		}
	}()
	dir := tmp
	if stream != "" {
		dir = filepath.Join(tmp, stream)
		if err := os.MkdirAll(dir, metricDirMode); err != nil {
			return err
		}
	}
	days := make([]string, 0, len(files))
	for day := range files {
		days = append(days, day)
	}
	sort.Strings(days)
	for _, day := range days {
		path := filepath.Join(dir, day+metricFileSuffix)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, metricFileMode)
		if err != nil {
			return err
		}
		if runtime.GOOS != "windows" {
			if err := f.Chmod(metricFileMode); err != nil {
				f.Close()
				return err
			}
		}
		if _, err := f.Write(files[day]); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	target := filepath.Join(parent, strings.ToUpper(key))
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	moved = true
	return nil
}

// removeDevice deletes the metric directory of one MAC.
func (m *metricStore) removeDevice(key string) error {
	if m == nil {
		return nil
	}
	return os.RemoveAll(filepath.Join(m.root, metricDeviceDir, strings.ToUpper(key)))
}

// migrateWakeEvents seeds the wake stream from the legacy ring in the state
// files and removes the ring after a successful seed (ADR 0288).
func (s *Server) migrateWakeEvents() {
	if s.metrics == nil {
		return
	}
	var keys []string
	s.mu.Lock()
	for key, st := range s.state {
		if len(st.WakeEvents) > 0 {
			keys = append(keys, key)
		}
	}
	s.mu.Unlock()
	sort.Strings(keys)
	for _, key := range keys {
		s.mu.Lock()
		st := s.state[key]
		var events []wakeEvent
		if st != nil {
			events = append([]wakeEvent(nil), st.WakeEvents...)
		}
		s.mu.Unlock()
		if len(events) == 0 {
			continue
		}
		sort.SliceStable(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
		if err := s.metrics.seedWakeEvents(key, events); err != nil {
			slog.Error("failed to seed wake events from state", "device", key, "error", err)
			continue
		}
		s.mu.Lock()
		st = s.state[key]
		if st != nil {
			st.WakeEvents = nil
		}
		data := s.stateSnapshotLocked(st)
		s.mu.Unlock()
		if err := writeStateFile(deviceStateFile(s.devicesDir, key), data); err != nil {
			slog.Error("failed to save state after wake seed", "device", key, "error", err)
		}
	}
}

// oldestDay returns the UTC start of the oldest day file that has a valid
// metric row. It feeds the no-data band of the wake timeline.
func (m *metricStore) oldestDay(relDir string) (time.Time, bool) {
	dir := filepath.Join(m.root, relDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			m.noteOnce("oldest:"+dir, "failed to read metric directory", err)
		}
		return time.Time{}, false
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), metricFileSuffix) {
			continue
		}
		day := strings.TrimSuffix(entry.Name(), metricFileSuffix)
		if _, err := time.Parse(metricDayLayout, day); err != nil {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		f, err := os.Open(path)
		if err != nil {
			m.noteOnce("open:"+path, "failed to open metric file", err)
			continue
		}
		reader := bufio.NewReaderSize(f, 64*1024)
		found := false
		for {
			line, readErr := reader.ReadBytes('\n')
			if len(line) > 0 && line[len(line)-1] == '\n' {
				line = line[:len(line)-1]
				var mark struct {
					At time.Time `json:"at"`
				}
				if len(line) > 0 && json.Unmarshal(line, &mark) == nil && !mark.At.IsZero() {
					found = true
					break
				}
			}
			if readErr != nil {
				if !errors.Is(readErr, io.EOF) {
					m.noteOnce("read:"+path, "failed to read metric file", readErr)
				}
				break
			}
		}
		f.Close()
		if found {
			at, err := time.Parse(metricDayLayout, day)
			if err == nil {
				return at.UTC(), true
			}
		}
	}
	return time.Time{}, false
}

func (s *Server) oldestWakeDay(key string) time.Time {
	if s.metrics == nil {
		return time.Time{}
	}
	day, _ := s.metrics.oldestDay(wakeRelDir(key))
	return day
}
