package paperboy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/maehld/paperboy/server/internal/stats"
	"github.com/maehld/paperboy/server/internal/widget"
)

// Server metric samples live under state/metrics/server/ in three UTC-day
// tiers (ADR 0288). The minute tier keeps 7 days, the five-minute tier 28 days
// and the hourly tier 366 days. Each row is one compact JSON object.
const (
	serverMetricDir            = "server"
	serverMinutesStream        = "minutes"
	serverFiveMinutesStream    = "five-minutes"
	serverHoursStream          = "hours"
	serverMinutesRetention     = 7
	serverFiveMinutesRetention = 28
	serverHoursRetention       = 366
	serverFiveMinuteStep       = 5 * time.Minute
)

// Limits keep one plugin row bounded when a plugin writes long errors or a
// long stderr tail (ADR 0288).
const (
	maxPluginErrorBytes = 512
	maxProgramBytes     = 256
	maxSignalBytes      = 64
	maxStderrLines      = 20
	maxStderrLineBytes  = 256
)

// serverEventCounters are the events the sampler reports besides the numbers
// of the two Stats snapshots. They are atomic because handlers update them
// without the state lock.
type serverEventCounters struct {
	failedSyncs    atomic.Int64
	configReloads  atomic.Int64
	firmwareOffers atomic.Int64
}

// serverSample is one row of a server metric tier. The five-minute and hourly
// tiers carry the same fields with At at the start of their interval.
type serverSample struct {
	At      time.Time                     `json:"at"`
	Process serverProcessSample           `json:"process"`
	Storage serverStorageSample           `json:"storage"`
	Work    serverWorkSample              `json:"work"`
	Events  serverEventSample             `json:"events"`
	Plugins map[string]serverPluginSample `json:"plugins"`
}

// serverProcessSample is what Paperboy itself reports.
type serverProcessSample struct {
	RSSBytes       uint64  `json:"rss_bytes"`
	HeapBytes      uint64  `json:"heap_bytes"`
	HeapAllocBytes uint64  `json:"heap_alloc_bytes"`
	Goroutines     int     `json:"goroutines"`
	GOMAXPROCS     int     `json:"gomaxprocs"`
	GCCycles       uint32  `json:"gc_cycles"`
	GCPauseTotalMS float64 `json:"gc_pause_total_ms"`
	GCPauseLastMS  float64 `json:"gc_pause_last_ms"`
	CPUSeconds     float64 `json:"cpu_seconds"`
	CPUPercent     float64 `json:"cpu_percent"`
}

// serverStorageSample reports the in-memory caches and the size of the
// download cache under cache/releases/ and of state/.
type serverStorageSample struct {
	WidgetCacheEntries int   `json:"widget_cache_entries"`
	WidgetCacheBytes   int64 `json:"widget_cache_bytes"`
	PageCacheEntries   int   `json:"page_cache_entries"`
	PageCacheBytes     int64 `json:"page_cache_bytes"`
	DownloadCacheBytes int64 `json:"download_cache_bytes"`
	StateBytes         int64 `json:"state_bytes"`
}

// serverWorkSample reports the cumulative work counters since the server
// started and how many configured devices are online now.
type serverWorkSample struct {
	Syncs         int   `json:"syncs"`
	Renders       int   `json:"renders"`
	PluginCalls   int64 `json:"plugin_calls"`
	FailedSyncs   int64 `json:"failed_syncs"`
	DevicesOnline int   `json:"devices_online"`
}

// serverEventSample reports the server start time and cumulative event counts
// since the server started.
type serverEventSample struct {
	ServerStartedAt time.Time `json:"server_started_at"`
	PluginStarts    int64     `json:"plugin_starts"`
	PluginRestarts  int64     `json:"plugin_restarts"`
	ConfigReloads   int64     `json:"config_reloads"`
	FirmwareOffers  int64     `json:"firmware_offers"`
	CacheEvictions  int64     `json:"cache_evictions"`
}

// serverPluginSample is one plugin row. Its cumulative counters survive a
// plugin process restart, while generation and started_at name the restart.
type serverPluginSample struct {
	Version              string            `json:"version,omitempty"`
	Program              string            `json:"program,omitempty"`
	Generation           int               `json:"generation"`
	StartedAt            time.Time         `json:"started_at,omitzero"`
	Running              bool              `json:"running"`
	Builtin              bool              `json:"builtin,omitempty"`
	Starts               int               `json:"starts"`
	Restarts             int               `json:"restarts"`
	Requests             int64             `json:"requests"`
	Errors               int64             `json:"errors"`
	LastError            string            `json:"last_error,omitempty"`
	LatencyP50MS         float64           `json:"latency_p50_ms"`
	LatencyP95MS         float64           `json:"latency_p95_ms"`
	WaitP50MS            float64           `json:"wait_p50_ms"`
	WaitP95MS            float64           `json:"wait_p95_ms"`
	RSSBytes             uint64            `json:"rss_bytes"`
	CPUSeconds           float64           `json:"cpu_seconds"`
	CPUPercent           float64           `json:"cpu_percent"`
	CacheEntries         int               `json:"cache_entries"`
	CacheBytes           int64             `json:"cache_bytes"`
	CacheHits            int64             `json:"cache_hits"`
	CacheMisses          int64             `json:"cache_misses"`
	CacheMissMissing     int64             `json:"cache_miss_missing"`
	CacheMissExpired     int64             `json:"cache_miss_expired"`
	CacheMissChanged     int64             `json:"cache_miss_changed"`
	CacheMissDeclaration int64             `json:"cache_miss_declaration"`
	LastExit             *serverPluginExit `json:"last_exit,omitempty"`
}

// serverPluginExit is the bounded last exit of one plugin process.
type serverPluginExit struct {
	Code   int       `json:"code"`
	Signal string    `json:"signal,omitempty"`
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
	Stderr []string  `json:"stderr,omitempty"`
}

// pluginCPUState keeps one CPU gauge per plugin and resets it when a process
// restart changes the generation.
type pluginCPUState struct {
	generation int
	gauge      stats.Gauge
}

// serverSampler buffers one minute interval and flushes each completed minute
// row. It closes five-minute and hourly rows from the buffered minute rows
// when their interval ends. A gap leaves no fake row.
type serverSampler struct {
	server *Server
	store  *metricStore
	// write is the store append function; tests replace it to inject failures
	// or block while writing.
	write func(relDir string, retentionDays int, at time.Time, value any) error

	mu           sync.Mutex
	lastMinute   time.Time
	fiveStart    time.Time
	fiveRows     []serverSample
	hourStart    time.Time
	hourRows     []serverSample
	procCPU      stats.Gauge
	pluginCPU    map[string]*pluginCPUState
	failedLogged bool
}

func newServerSampler(s *Server) *serverSampler {
	return &serverSampler{
		server:    s,
		store:     s.metrics,
		pluginCPU: map[string]*pluginCPUState{},
	}
}

// run samples once per minute until ctx ends. A sampling error is logged once
// and never stops the loop.
func (p *serverSampler) run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.safeTick(p.server.now())
		}
	}
}

// safeTick turns a panic in a snapshot or writer into a logged sampling error
// instead of ending the server.
func (p *serverSampler) safeTick(at time.Time) {
	defer func() {
		if r := recover(); r != nil {
			p.mu.Lock()
			if !p.failedLogged {
				p.failedLogged = true
				slog.Error("server metric sample failed", "error", fmt.Errorf("panic: %v", r))
			}
			p.mu.Unlock()
		}
	}()
	_ = p.tick(at)
}

// tick samples one minute and flushes the completed rows. The caller passes
// the tick time; At is its UTC minute start. Tests call tick directly with a
// deterministic clock.
func (p *serverSampler) tick(at time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	minute := at.UTC().Truncate(time.Minute)
	if !p.lastMinute.IsZero() && !minute.After(p.lastMinute) {
		return nil
	}
	sample := p.sample(minute)
	var firstErr error
	record := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	fiveStart := minute.Truncate(serverFiveMinuteStep)
	hourStart := minute.Truncate(time.Hour)
	if !p.fiveStart.IsZero() && !fiveStart.Equal(p.fiveStart) {
		if len(p.fiveRows) > 0 {
			record(p.writeRow(serverFiveMinutesStream, serverFiveMinutesRetention, p.fiveStart,
				aggregateServerSamples(p.fiveStart, p.fiveRows)))
		}
		p.fiveRows = nil
	}
	p.fiveStart = fiveStart
	if !p.hourStart.IsZero() && !hourStart.Equal(p.hourStart) {
		if len(p.hourRows) > 0 {
			record(p.writeRow(serverHoursStream, serverHoursRetention, p.hourStart,
				aggregateServerSamples(p.hourStart, p.hourRows)))
		}
		p.hourRows = nil
	}
	p.hourStart = hourStart
	record(p.writeRow(serverMinutesStream, serverMinutesRetention, minute, sample))
	p.fiveRows = append(p.fiveRows, sample)
	p.hourRows = append(p.hourRows, sample)
	p.lastMinute = minute
	if firstErr != nil {
		if !p.failedLogged {
			p.failedLogged = true
			slog.Error("server metric sample failed", "error", firstErr)
		}
	} else {
		p.failedLogged = false
	}
	return firstErr
}

// writeRow appends one row to a tier outside every server and host lock.
func (p *serverSampler) writeRow(stream string, retentionDays int, at time.Time, row serverSample) error {
	row.At = at.UTC()
	relDir := filepath.Join(serverMetricDir, stream)
	if p.write != nil {
		return p.write(relDir, retentionDays, row.At, row)
	}
	if p.store == nil {
		return errors.New("metric store is unavailable")
	}
	return p.store.append(relDir, retentionDays, row.At, row)
}

// aggregateServerSamples closes an interval from its buffered minute rows. It
// keeps the last sample of the interval, so cumulative counters report their
// value at interval end, and stamps the row with the interval start.
func aggregateServerSamples(at time.Time, rows []serverSample) serverSample {
	row := rows[len(rows)-1]
	row.At = at.UTC()
	return row
}

// sample builds one snapshot. It reads the state lock only for the in-memory
// page cache and device status, and Host.Stats reads the host lock inside its
// own call; no lock stays held while the row is written.
func (p *serverSampler) sample(at time.Time) serverSample {
	s := p.server
	now := at.UTC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	var proc stats.Proc
	procOK := false
	if pID := os.Getpid(); pID != 0 {
		proc, procOK = stats.Process(pID)
	}
	cpuPercent := 0.0
	if procOK && proc.CPUSeconds > 0 {
		if percent, _, ok := p.procCPU.Observe(proc.CPUSeconds, now); ok {
			cpuPercent = percent
		}
	}
	process := serverProcessSample{
		RSSBytes:       proc.RSS,
		HeapBytes:      mem.HeapInuse,
		HeapAllocBytes: mem.HeapAlloc,
		Goroutines:     runtime.NumGoroutine(),
		GOMAXPROCS:     runtime.GOMAXPROCS(0),
		GCCycles:       mem.NumGC,
		GCPauseTotalMS: durationMS(time.Duration(mem.PauseTotalNs)),
		GCPauseLastMS:  durationMS(lastPause(mem)),
		CPUSeconds:     proc.CPUSeconds,
		CPUPercent:     cpuPercent,
	}

	var pluginRows []widget.PluginStat
	var cache widget.CacheStat
	if s.widgets != nil {
		pluginRows, cache = s.widgets.Stats(now)
	}
	cfg := s.config()
	s.mu.Lock()
	var renderedEntries, hintEntries int
	var renderedBytes, hintBytes int64
	for _, rp := range s.rendered {
		renderedEntries++
		renderedBytes += int64(len(rp.data) + len(rp.pix))
	}
	for _, h := range s.hints {
		hintEntries++
		hintBytes += int64(len(h.data))
	}
	online := 0
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		if st := s.state[d.stateKey()]; st != nil && deviceStatus(*d, *st, now) == "ok" {
			online++
		}
	}
	s.mu.Unlock()

	storage := serverStorageSample{
		WidgetCacheEntries: cache.Entries,
		WidgetCacheBytes:   cache.Bytes,
		PageCacheEntries:   renderedEntries + hintEntries,
		PageCacheBytes:     renderedBytes + hintBytes,
		DownloadCacheBytes: dirTreeBytes(cfg.ReleasesDir),
		StateBytes:         dirTreeBytes(cfg.StateDir),
	}
	var pluginCalls int64
	var pluginStarts, pluginRestarts int64
	plugins := make(map[string]serverPluginSample, len(pluginRows))
	seen := make(map[string]bool, len(pluginRows))
	for _, row := range pluginRows {
		pc := p.pluginSample(row, now)
		plugins[row.Name] = pc
		seen[row.Name] = true
		pluginCalls += row.Requests
		pluginStarts += int64(row.Starts)
		if row.Starts > 1 {
			pluginRestarts += int64(row.Starts - 1)
		}
	}
	for name := range p.pluginCPU {
		if !seen[name] {
			delete(p.pluginCPU, name)
		}
	}
	work := serverWorkSample{
		Syncs:         s.stats.Timing("sync.total").Count,
		Renders:       s.stats.Timing("render.page").Count,
		PluginCalls:   pluginCalls,
		FailedSyncs:   s.events.failedSyncs.Load(),
		DevicesOnline: online,
	}
	events := serverEventSample{
		ServerStartedAt: s.started.UTC(),
		PluginStarts:    pluginStarts,
		PluginRestarts:  pluginRestarts,
		ConfigReloads:   s.events.configReloads.Load(),
		FirmwareOffers:  s.events.firmwareOffers.Load(),
		CacheEvictions:  cache.IdleEvicted + cache.CapacityEvicted,
	}
	return serverSample{At: now, Process: process, Storage: storage, Work: work, Events: events, Plugins: plugins}
}

// pluginSample converts one host snapshot row and updates its CPU gauge.
func (p *serverSampler) pluginSample(row widget.PluginStat, now time.Time) serverPluginSample {
	generation := row.Generation
	if generation == 0 {
		generation = row.Starts
	}
	starts := row.Starts
	restarts := 0
	if starts > 1 {
		restarts = starts - 1
	}
	cpuPercent := 0.0
	if row.Running && row.PID != 0 && row.Proc.CPUSeconds > 0 {
		state := p.pluginCPU[row.Name]
		if state == nil || state.generation != generation {
			state = &pluginCPUState{generation: generation}
			p.pluginCPU[row.Name] = state
		}
		if percent, _, ok := state.gauge.Observe(row.Proc.CPUSeconds, now); ok {
			cpuPercent = percent
		}
	}
	out := serverPluginSample{
		Version:              clipMetricText(row.Version, maxProgramBytes),
		Program:              clipMetricText(row.Program, maxProgramBytes),
		Generation:           generation,
		Running:              row.Running,
		Builtin:              row.Builtin,
		Starts:               starts,
		Restarts:             restarts,
		Requests:             row.Requests,
		Errors:               row.Errors,
		LastError:            clipMetricText(row.LastError, maxPluginErrorBytes),
		LatencyP50MS:         durationMS(row.Answer.P50),
		LatencyP95MS:         durationMS(row.Answer.P95),
		WaitP50MS:            durationMS(row.Wait.P50),
		WaitP95MS:            durationMS(row.Wait.P95),
		RSSBytes:             row.Proc.RSS,
		CPUSeconds:           row.Proc.CPUSeconds,
		CPUPercent:           cpuPercent,
		CacheEntries:         row.CacheEntries,
		CacheBytes:           row.CacheBytes,
		CacheHits:            row.CacheHits,
		CacheMisses:          row.CacheMisses,
		CacheMissMissing:     row.CacheMissMissing,
		CacheMissExpired:     row.CacheMissExpired,
		CacheMissChanged:     row.CacheMissChanged,
		CacheMissDeclaration: row.CacheMissDeclaration,
	}
	if !row.Started.IsZero() {
		out.StartedAt = row.Started.UTC()
	}
	if info := row.LastExit; info != nil {
		out.LastExit = &serverPluginExit{
			Code:   info.Code,
			Signal: clipMetricText(info.Signal, maxSignalBytes),
			At:     info.At.UTC(),
			Error:  clipMetricText(info.Error, maxPluginErrorBytes),
			Stderr: boundedStderr(info.Stderr),
		}
	}
	return out
}

func durationMS(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

// clipText bounds a string in bytes and keeps valid UTF-8.
func clipMetricText(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	cut := max
	suffix := ""
	if max > 3 {
		cut = max - 3
		suffix = "..."
	}
	b := s[:cut]
	for len(b) > 0 && !utf8.ValidString(b) {
		b = b[:len(b)-1]
	}
	return b + suffix
}

// boundedStderr keeps the last maxStderrLines lines and clips each line.
func boundedStderr(lines []string) []string {
	if len(lines) > maxStderrLines {
		lines = lines[len(lines)-maxStderrLines:]
	}
	if len(lines) == 0 {
		return nil
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, clipMetricText(line, maxStderrLineBytes))
	}
	return out
}

// dirTreeBytes sums the regular files below dir; a missing directory is zero.
func dirTreeBytes(dir string) int64 {
	if dir == "" {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// serverRelDir maps a tier name to its directory below state/metrics.
func serverRelDir(tier string) string {
	switch tier {
	case serverMinutesStream, serverFiveMinutesStream, serverHoursStream:
		return filepath.Join(serverMetricDir, tier)
	default:
		return ""
	}
}

// readServerSamples returns the retained rows of one server tier in [from, to)
// in time order. A missing directory or file reads as empty.
func (s *Server) readServerSamples(tier string, from, to time.Time) []serverSample {
	if s.metrics == nil {
		return nil
	}
	rel := serverRelDir(tier)
	if rel == "" {
		return nil
	}
	var rows []serverSample
	s.metrics.readRange(rel, from, to, func(line []byte) {
		var row serverSample
		if err := json.Unmarshal(line, &row); err != nil || row.At.IsZero() {
			return
		}
		rows = append(rows, row)
	})
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].At.Before(rows[j].At) })
	return rows
}

// readAllServerSamples returns every retained row of one server tier.
func (s *Server) readAllServerSamples(tier string) []serverSample {
	if s.metrics == nil {
		return nil
	}
	rel := serverRelDir(tier)
	if rel == "" {
		return nil
	}
	var rows []serverSample
	s.metrics.readAll(rel, func(line []byte) {
		var row serverSample
		if err := json.Unmarshal(line, &row); err != nil || row.At.IsZero() {
			return
		}
		rows = append(rows, row)
	})
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].At.Before(rows[j].At) })
	return rows
}
