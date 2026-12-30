package paperboy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/stats"
	"github.com/maehld/paperboy/server/internal/widget"
)

// TestServerSamplerRollsUpTiers checks that each tick writes one minute row
// and that the five-minute and hourly rows close from the buffered minute rows
// at interval end with at at the start of the interval (ADR 0288).
func TestServerSamplerRollsUpTiers(t *testing.T) {
	s, _ := planServer(t, testPlan)
	p := s.sampler
	base := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	for i := 0; i <= 6; i++ {
		if err := p.tick(base.Add(time.Duration(i) * time.Minute)); err != nil {
			t.Fatalf("tick %d: %v", i, err)
		}
	}
	minutes := s.readAllServerSamples(serverMinutesStream)
	if len(minutes) != 7 {
		t.Fatalf("minute rows = %d, want 7", len(minutes))
	}
	for i, row := range minutes {
		want := base.Add(time.Duration(i) * time.Minute)
		if !row.At.Equal(want) {
			t.Fatalf("minute %d at = %v, want %v", i, row.At, want)
		}
		if row.Plugins == nil {
			t.Fatalf("minute %d has no plugins object", i)
		}
	}
	five := s.readAllServerSamples(serverFiveMinutesStream)
	if len(five) != 1 || !five[0].At.Equal(base) {
		t.Fatalf("five-minute rows after 7 minutes = %+v", five)
	}
	if five[0].Work != minutes[4].Work || five[0].Events != minutes[4].Events ||
		five[0].Process.GOMAXPROCS != minutes[4].Process.GOMAXPROCS {
		t.Fatalf("five-minute row does not carry the interval's fields: %+v", five[0])
	}
	// The next hour closes the five-minute bucket at 12:05 and the hourly
	// bucket at 12:00.
	if err := p.tick(base.Add(time.Hour)); err != nil {
		t.Fatalf("hour tick: %v", err)
	}
	if minutes := s.readAllServerSamples(serverMinutesStream); len(minutes) != 8 {
		t.Fatalf("minute rows after hour tick = %d, want 8", len(minutes))
	}
	five = s.readAllServerSamples(serverFiveMinutesStream)
	if len(five) != 2 || !five[0].At.Equal(base) || !five[1].At.Equal(base.Add(5*time.Minute)) {
		t.Fatalf("five-minute rows after hour tick = %+v", five)
	}
	hours := s.readAllServerSamples(serverHoursStream)
	if len(hours) != 1 || !hours[0].At.Equal(base) {
		t.Fatalf("hourly rows = %+v", hours)
	}
	if hours[0].Plugins == nil {
		t.Fatal("hourly row has no plugins object")
	}
	// The files use the metric store's modes and compact JSONL.
	path := filepath.Join(s.metrics.root, serverMetricDir, serverMinutesStream, "2026-12-30.jsonl")
	requireFileMode(t, path, 0o600)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\n ") || !strings.HasSuffix(string(raw), "\n") {
		t.Fatalf("minute file is not compact JSONL: %q", raw)
	}
}

// writeMetricDay writes one fake day file of a server tier.
func writeMetricDay(t *testing.T, s *Server, stream, day string) string {
	t.Helper()
	dir := filepath.Join(s.metrics.root, serverMetricDir, stream)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, day+metricFileSuffix)
	if err := os.WriteFile(path, []byte(`{"at":"`+day+`T00:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestServerSamplerRetentionOnNewDayFile checks the 7, 28 and 366 day windows
// and that old files go only when a new UTC day file opens (ADR 0288).
func TestServerSamplerRetentionOnNewDayFile(t *testing.T) {
	s, _ := planServer(t, testPlan)
	p := s.sampler
	minutesOld := writeMetricDay(t, s, serverMinutesStream, "2027-01-01")
	minutesRecent := writeMetricDay(t, s, serverMinutesStream, "2027-01-09")
	fiveOld := writeMetricDay(t, s, serverFiveMinutesStream, "2026-12-01")
	fiveRecent := writeMetricDay(t, s, serverFiveMinutesStream, "2026-12-20")
	hourOld := writeMetricDay(t, s, serverHoursStream, "2026-01-01")
	hourRecent := writeMetricDay(t, s, serverHoursStream, "2026-02-01")

	base := time.Date(2027, time.January, 10, 12, 0, 0, 0, time.UTC)
	if err := p.tick(base); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(minutesOld); !os.IsNotExist(err) {
		t.Fatalf("minutes file older than 7 days survived: %v", err)
	}
	if _, err := os.Stat(minutesRecent); err != nil {
		t.Fatalf("recent minutes file was pruned: %v", err)
	}
	// The five-minute and hourly files do not open yet, so their old files stay.
	for _, path := range []string{fiveOld, hourOld} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("a tier pruned before its new day file opened: %v", err)
		}
	}
	// A same-day append is not a new day file, so a leftover old day stays.
	leftover := writeMetricDay(t, s, serverMinutesStream, "2027-01-02")
	if err := p.tick(base.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(leftover); err != nil {
		t.Fatalf("same-day append pruned an old minutes file: %v", err)
	}
	if err := p.tick(base.Add(5 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fiveOld); !os.IsNotExist(err) {
		t.Fatalf("five-minute file older than 28 days survived: %v", err)
	}
	if _, err := os.Stat(fiveRecent); err != nil {
		t.Fatalf("recent five-minute file was pruned: %v", err)
	}
	if err := p.tick(base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(hourOld); !os.IsNotExist(err) {
		t.Fatalf("hourly file older than 366 days survived: %v", err)
	}
	if _, err := os.Stat(hourRecent); err != nil {
		t.Fatalf("recent hourly file was pruned: %v", err)
	}
}

// TestServerSamplerRestartVisible checks that a plugin restart changes the
// generation and started_at and carries the last exit, so reset counters do
// not read as lost traffic (ADR 0288).
func TestServerSamplerRestartVisible(t *testing.T) {
	p := &serverSampler{pluginCPU: map[string]*pluginCPUState{}}
	t1 := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	t2 := t1.Add(10 * time.Minute)
	before := p.pluginSample(widget.PluginStat{
		Name: "weather", Running: true, PID: 101, Starts: 1, Generation: 1, Started: t1,
		Requests: 12, Errors: 0, CacheHits: 5, CacheMisses: 2, CacheMissMissing: 1, CacheMissExpired: 1,
		Answer: stats.Timing{P50: 10 * time.Millisecond, P95: 50 * time.Millisecond},
	}, t1)
	after := p.pluginSample(widget.PluginStat{
		Name: "weather", Running: true, PID: 202, Starts: 2, Generation: 2, Started: t2,
		Requests: 1, Errors: 1, LastError: "boom",
		Answer:   stats.Timing{P50: 20 * time.Millisecond, P95: 80 * time.Millisecond},
		LastExit: &widget.ExitInfo{Code: -1, Signal: "SIGKILL", At: t2, Error: "signal: killed", Stderr: []string{"last words"}},
	}, t2)
	if after.Generation <= before.Generation || !after.StartedAt.Equal(t2) || !before.StartedAt.Equal(t1) {
		t.Fatalf("restart not visible: before %+v after %+v", before, after)
	}
	if after.Restarts != 1 || after.Starts != 2 {
		t.Fatalf("start counters: %+v", after)
	}
	if after.Requests != 1 || after.Errors != 1 || before.Requests != 12 || before.CacheHits != 5 {
		t.Fatalf("counters: before %+v after %+v", before, after)
	}
	if after.LastExit == nil || after.LastExit.Code != -1 || after.LastExit.Signal != "SIGKILL" ||
		len(after.LastExit.Stderr) != 1 || after.LastExit.Stderr[0] != "last words" {
		t.Fatalf("last exit: %+v", after.LastExit)
	}
	data, err := json.Marshal(after)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"generation":2`, `"started_at"`, `"restarts":1`, `"last_exit"`} {
		if !strings.Contains(string(data), field) {
			t.Fatalf("plugin row misses %s: %s", field, data)
		}
	}
}

// TestServerSamplerGapWritesNoFakeRows checks that a missed interval produces
// no invented five-minute row (ADR 0288).
func TestServerSamplerGapWritesNoFakeRows(t *testing.T) {
	s, _ := planServer(t, testPlan)
	p := s.sampler
	base := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	for _, offset := range []time.Duration{0, time.Minute, 12 * time.Minute, 13 * time.Minute, 15 * time.Minute} {
		if err := p.tick(base.Add(offset)); err != nil {
			t.Fatal(err)
		}
	}
	minutes := s.readAllServerSamples(serverMinutesStream)
	var ats []time.Time
	for _, row := range minutes {
		ats = append(ats, row.At)
	}
	want := []time.Time{base, base.Add(time.Minute), base.Add(12 * time.Minute), base.Add(13 * time.Minute), base.Add(15 * time.Minute)}
	if len(ats) != len(want) {
		t.Fatalf("minute rows = %v, want %v", ats, want)
	}
	for i := range want {
		if !ats[i].Equal(want[i]) {
			t.Fatalf("minute row %d = %v, want %v", i, ats[i], want[i])
		}
	}
	five := s.readAllServerSamples(serverFiveMinutesStream)
	if len(five) != 2 || !five[0].At.Equal(base) || !five[1].At.Equal(base.Add(10*time.Minute)) {
		t.Fatalf("five-minute rows = %+v, want 12:00 and 12:10 only", five)
	}
	if hours := s.readAllServerSamples(serverHoursStream); len(hours) != 0 {
		t.Fatalf("unfinished hour wrote rows: %+v", hours)
	}
}

// TestServerSamplerFailureLogsOnceAndContinues checks that a failing writer
// logs once and that sampling resumes after the writer recovers (ADR 0288).
func TestServerSamplerFailureLogsOnceAndContinues(t *testing.T) {
	logs := captureLog(t)
	s, _ := planServer(t, testPlan)
	p := s.sampler
	p.write = func(string, int, time.Time, any) error { return errors.New("disk full") }
	base := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if err := p.tick(base.Add(time.Duration(i) * time.Minute)); err == nil {
			t.Fatal("failing writer returned no error")
		}
	}
	if lines := logLines(logs(), "server metric sample failed"); len(lines) != 1 {
		t.Fatalf("failing writer logged %d times: %q", len(lines), logs())
	}
	p.write = nil
	if err := p.tick(base.Add(3 * time.Minute)); err != nil {
		t.Fatalf("sampler did not recover: %v", err)
	}
	if lines := logLines(logs(), "server metric sample failed"); len(lines) != 1 {
		t.Fatalf("recovery logged again: %q", logs())
	}
	if rows := s.readAllServerSamples(serverMinutesStream); len(rows) != 1 || !rows[0].At.Equal(base.Add(3*time.Minute)) {
		t.Fatalf("rows after recovery = %+v", rows)
	}
	if rec := htmlRequest(t, s, "/ui/system/stats"); rec.Code != http.StatusOK {
		t.Fatalf("server did not continue after sampling errors: %d", rec.Code)
	}
}

// TestServerSamplerDoesNotBlockServer checks that the sampler holds neither
// the state lock nor the host lock while it writes a row (ADR 0288).
func TestServerSamplerDoesNotBlockServer(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	p := s.sampler
	entered := make(chan struct{})
	release := make(chan struct{})
	var enterOnce, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	p.write = func(string, int, time.Time, any) error {
		enterOnce.Do(func() { close(entered) })
		<-release
		return nil
	}
	tickDone := make(chan error, 1)
	go func() { tickDone <- p.tick(*now) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("sampler did not reach the writer")
	}
	body, err := json.Marshal(dev.req)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		s.mu.Lock()
		_ = len(s.state)
		s.mu.Unlock()
		_, _ = s.widgets.Stats(*now)
		req := httptest.NewRequest(http.MethodPost, "/api/device/sync", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+dev.key)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		done <- rec.Code
	}()
	select {
	case code := <-done:
		if code != http.StatusOK {
			t.Fatalf("sync while sampler writes = %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server request blocked while the sampler wrote a row")
	}
	unblock()
	select {
	case err := <-tickDone:
		if err != nil {
			t.Fatalf("tick: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tick did not finish after the writer was released")
	}
}

// TestServerSamplerBoundsPluginStrings checks that long errors, signals and
// stderr tails stay bounded in a plugin row (ADR 0288).
func TestServerSamplerBoundsPluginStrings(t *testing.T) {
	p := &serverSampler{pluginCPU: map[string]*pluginCPUState{}}
	long := strings.Repeat("x", 10_000)
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = fmt.Sprintf("line-%03d-%s", i, long)
	}
	row := p.pluginSample(widget.PluginStat{
		Name: "p", Program: long, Version: long, LastError: long,
		Running: true, PID: 1, Starts: 1, Generation: 1, Started: time.Unix(1, 0).UTC(),
		LastExit: &widget.ExitInfo{Code: 1, Signal: long, Error: long, At: time.Unix(2, 0).UTC(), Stderr: lines},
	}, time.Unix(3, 0).UTC())
	if len(row.Program) > maxProgramBytes || len(row.Version) > maxProgramBytes {
		t.Fatalf("program/version not bounded: %d/%d", len(row.Program), len(row.Version))
	}
	if len(row.LastError) > maxPluginErrorBytes {
		t.Fatalf("last error not bounded: %d", len(row.LastError))
	}
	if row.LastExit == nil {
		t.Fatal("last exit missing")
	}
	if len(row.LastExit.Signal) > maxSignalBytes || len(row.LastExit.Error) > maxPluginErrorBytes {
		t.Fatalf("last exit strings not bounded: %d/%d", len(row.LastExit.Signal), len(row.LastExit.Error))
	}
	if len(row.LastExit.Stderr) > maxStderrLines {
		t.Fatalf("stderr lines = %d, limit %d", len(row.LastExit.Stderr), maxStderrLines)
	}
	last := row.LastExit.Stderr[len(row.LastExit.Stderr)-1]
	if !strings.HasPrefix(last, "line-099-") {
		t.Fatalf("stderr tail lost the newest line: %q", last)
	}
	for _, line := range row.LastExit.Stderr {
		if len(line) > maxStderrLineBytes {
			t.Fatalf("stderr line not bounded: %d", len(line))
		}
	}
	data, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 8<<10 {
		t.Fatalf("bounded plugin row grew to %d bytes", len(data))
	}
}
