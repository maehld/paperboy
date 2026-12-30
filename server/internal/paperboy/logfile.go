package paperboy

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The server log is plain text in daily UTC files under state/logs/server
// (ADR 0288). Rotation and retention follow the metric store: at most eight
// 1 MiB files per UTC day and seven UTC days in total. The base file counts
// among the eight files of its day.
const (
	serverLogPartSize      = 1 << 20
	serverLogPartsPerDay   = 8
	serverLogRetentionDays = 7
	serverLogTailLines     = 500
	serverLogTailChunk     = 32 << 10
	serverLogTailBytes     = 1 << 20
)

var logFileNamePattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})(?:\.(\d+))?\.log$`)

// LogWriter appends formatted log lines to the daily server log. Writes use
// O_APPEND without a per-line fsync; the writer rotates by size within a day
// and by UTC date, and prunes old days only when it opens a new day file.
type LogWriter struct {
	mu   sync.Mutex
	dir  string
	now  func() time.Time
	day  string
	part int
	file *os.File
	size int64

	// The limits are fields so focused tests can use small parts.
	maxPartSize int64
	maxParts    int
	retention   int
}

// OpenLogWriter opens the daily log directory and resumes the newest file of
// the current UTC day. It never prunes old day files at startup.
func OpenLogWriter(dir string, now func() time.Time) (*LogWriter, error) {
	if now == nil {
		now = time.Now
	}
	if err := ensureLogDir(dir); err != nil {
		return nil, err
	}
	w := &LogWriter{
		dir:         dir,
		now:         now,
		maxPartSize: serverLogPartSize,
		maxParts:    serverLogPartsPerDay,
		retention:   serverLogRetentionDays,
	}
	day := now().UTC().Format("2006-01-02")
	if err := w.openDayLocked(day, false); err != nil {
		return nil, err
	}
	return w, nil
}

func ensureLogDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	parent := filepath.Dir(dir)
	if filepath.Base(parent) == logsDirName {
		if err := os.Chmod(parent, 0o700); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.Chmod(dir, 0o700)
}

// Close closes the current day file.
func (w *LogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// Write appends one or more complete lines, rolling to a new UTC day or a new
// part when needed.
func (w *LogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return 0, errors.New("log writer is closed")
	}
	day := w.now().UTC().Format("2006-01-02")
	if day != w.day {
		if err := w.openDayLocked(day, true); err != nil {
			return 0, err
		}
	}
	if w.size > 0 && w.size+int64(len(p)) > w.maxPartSize {
		if err := w.rotateLocked(day); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

// logPart is one dated file of the server log.
type logPart struct {
	path string
	day  string
	part int
}

// openDayLocked closes the current file and opens the newest part of day,
// creating the base file when the day has none. With prune set, old day files
// are removed first.
func (w *LogWriter) openDayLocked(day string, prune bool) error {
	if w.file != nil {
		if err := w.file.Close(); err != nil {
			w.file = nil
			return err
		}
		w.file = nil
	}
	if prune {
		w.pruneOldDaysLocked(day)
	}
	parts, err := dayLogParts(w.dir, day)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		return w.openNewPartLocked(day, 0)
	}
	last := parts[len(parts)-1]
	f, err := os.OpenFile(last.path, os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	size, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	newSize, err := truncateTornLine(f, size.Size())
	if err != nil {
		f.Close()
		return err
	}
	w.day, w.part, w.file, w.size = day, last.part, f, newSize
	return nil
}

// rotateLocked opens the next part of day. When the day already has maxParts
// files, the oldest part goes first, so the base file counts among the limit.
func (w *LogWriter) rotateLocked(day string) error {
	parts, err := dayLogParts(w.dir, day)
	if err != nil {
		return err
	}
	next := w.part + 1
	for _, p := range parts {
		if p.part >= next {
			next = p.part + 1
		}
	}
	for len(parts) >= w.maxParts && len(parts) > 0 {
		// A failed unlink must not lose the new line; the next new day file
		// tries the retention cleanup again.
		_ = os.Remove(parts[0].path)
		parts = parts[1:]
	}
	if w.file != nil {
		if err := w.file.Close(); err != nil {
			w.file = nil
			return err
		}
		w.file = nil
	}
	return w.openNewPartLocked(day, next)
}

func (w *LogWriter) openNewPartLocked(day string, part int) error {
	path := filepath.Join(w.dir, logFileName(day, part))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	w.day, w.part, w.file, w.size = day, part, f, info.Size()
	return nil
}

func (w *LogWriter) pruneOldDaysLocked(day string) {
	now, err := time.Parse("2006-01-02", day)
	if err != nil {
		return
	}
	cutoff := now.AddDate(0, 0, -(w.retention - 1))
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fileDay, _, ok := parseLogFileName(entry.Name())
		if !ok {
			continue
		}
		t, err := time.Parse("2006-01-02", fileDay)
		if err != nil || !t.Before(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(w.dir, entry.Name()))
	}
}

func logFileName(day string, part int) string {
	if part == 0 {
		return day + ".log"
	}
	return day + "." + strconv.Itoa(part) + ".log"
}

func parseLogFileName(name string) (day string, part int, ok bool) {
	m := logFileNamePattern.FindStringSubmatch(name)
	if m == nil {
		return "", 0, false
	}
	part = 0
	if m[2] != "" {
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return "", 0, false
		}
		part = n
	}
	return m[1], part, true
}

func dayLogParts(dir, day string) ([]logPart, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var parts []logPart
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		d, p, ok := parseLogFileName(entry.Name())
		if !ok || d != day {
			continue
		}
		parts = append(parts, logPart{path: filepath.Join(dir, entry.Name()), day: d, part: p})
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].part < parts[j].part })
	return parts, nil
}

// truncateTornLine drops a trailing line without a newline, so a crash never
// joins the next record onto a torn one (ADR 0288).
func truncateTornLine(f *os.File, size int64) (int64, error) {
	if size == 0 {
		return 0, nil
	}
	var last [1]byte
	if _, err := f.ReadAt(last[:], size-1); err != nil {
		return size, err
	}
	if last[0] == '\n' {
		return size, nil
	}
	const chunk = 4096
	buf := make([]byte, chunk)
	end := size
	for end > 0 {
		start := end - chunk
		if start < 0 {
			start = 0
		}
		n := int(end - start)
		if _, err := f.ReadAt(buf[:n], start); err != nil && !errors.Is(err, io.EOF) {
			return size, err
		}
		for i := n - 1; i >= 0; i-- {
			if buf[i] != '\n' {
				continue
			}
			cut := start + int64(i) + 1
			if err := f.Truncate(cut); err != nil {
				return size, err
			}
			if _, err := f.Seek(0, io.SeekEnd); err != nil {
				return size, err
			}
			return cut, nil
		}
		end = start
	}
	if err := f.Truncate(0); err != nil {
		return size, err
	}
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		return size, err
	}
	return 0, nil
}

// readRecentLogLines reads the newest lines of the server log, newest part
// first. It seeks backwards in bounded chunks and never reads a whole part into
// memory. A missing directory is empty.
func readRecentLogLines(dir string, maxLines int) ([]string, error) {
	if maxLines <= 0 {
		maxLines = serverLogTailLines
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	type fileEntry struct {
		path string
		day  string
		part int
	}
	var files []fileEntry
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		day, part, ok := parseLogFileName(entry.Name())
		if !ok {
			continue
		}
		files = append(files, fileEntry{path: filepath.Join(dir, entry.Name()), day: day, part: part})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].day != files[j].day {
			return files[i].day > files[j].day
		}
		return files[i].part > files[j].part
	})
	lines := []string{}
	var firstErr error
	for _, f := range files {
		if len(lines) >= maxLines {
			break
		}
		tail, err := tailFileLines(f.path, maxLines-len(lines))
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if len(tail) > 0 {
			lines = append(append([]string{}, tail...), lines...)
		}
	}
	return lines, firstErr
}

func tailFileLines(path string, need int) ([]string, error) {
	if need <= 0 {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size == 0 {
		return nil, nil
	}
	var buf []byte
	newlines := 0
	end := size
	readBytes := int64(0)
	for end > 0 && newlines <= need && readBytes < serverLogTailBytes {
		start := end - serverLogTailChunk
		if start < 0 {
			start = 0
		}
		n := int(end - start)
		chunk := make([]byte, n)
		if _, err := f.ReadAt(chunk, start); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		next := make([]byte, 0, len(chunk)+len(buf))
		next = append(next, chunk...)
		next = append(next, buf...)
		buf = next
		newlines += bytes.Count(chunk, []byte{'\n'})
		readBytes += int64(n)
		end = start
	}
	lines := strings.Split(string(buf), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > need {
		lines = lines[len(lines)-need:]
	}
	return lines, nil
}
