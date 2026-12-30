package widget

import (
	"image"
	"maps"
	"path/filepath"
	"sort"
	"time"

	"github.com/maehld/paperboy/server/internal/stats"
)

// ageBounds are the upper bounds of the cache age buckets, oldest bucket last:
// the runtime page answers how many images of which age the cache holds
// (ADR 0104).
var ageBounds = []time.Duration{time.Minute, 5 * time.Minute, time.Hour, 24 * time.Hour}

// AgeBucket counts the cached widgets and images of one age range. Within is
// the upper bound; zero marks the last bucket, which holds everything older
// than the previous bounds.
type AgeBucket struct {
	Within  time.Duration
	Entries int
	Images  int
	Bytes   int64
}

// PluginStat is one row of the runtime page: what a configured plugin costs,
// how its requests went and what it keeps in the cache (ADR 0104).
type PluginStat struct {
	Name                 string
	Version              string // downloaded version from the program name, empty for a hand-built one
	Program              string // file name of the resolved program, empty for a built-in plugin
	Builtin              bool   // runs in the Paperboy process, no PID, not cached
	PID                  int
	Running              bool
	Started              time.Time
	Failing              bool
	RetryAt              time.Time
	Requests             int64
	Errors               int64
	LastError            string
	Generation           int // number of process starts; a restart changes it
	Starts               int // how often the host started the program
	CacheEntries         int
	CacheBytes           int64
	CacheStale           int
	CacheHits            int64
	CacheMisses          int64
	CacheMissMissing     int64
	CacheMissExpired     int64
	CacheMissChanged     int64
	CacheMissDeclaration int64
	LastUsed             time.Time
	Proc                 stats.Proc // what the operating system reports, zero where it cannot
	Wait                 stats.Timing
	Answer               stats.Timing

	// Stage 0 of issue #306: what the plugin opened and where it talks to.
	// Stderr is the tail of the running process, or of the last one that ended.
	Stderr   []string  // at most stderrLines lines
	LastExit *ExitInfo // how the last process of this plugin ended
}

// ExitInfo is how one plugin process ended (issue #306). Signal names a
// signal that killed it; SIGSYS means the kernel denied a system call.
type ExitInfo struct {
	Code   int       // exit code; -1 when a signal ended the process
	Signal string    // signal name, empty for a normal exit
	At     time.Time // when the process ended
	Error  string    // the error text, e.g. "exit status 1"
	Stderr []string  // the last stderrLines lines of that process
}

// CacheStat is the widget cache as a whole, its current contents and the
// event counters since the process started (ADR 0104, issue #717).
type CacheStat struct {
	Entries int
	Images  int
	Bytes   int64
	Stale   int
	Expired int // past their expiry, waiting for the background loop
	Oldest  time.Time
	Newest  time.Time
	Ages    []AgeBucket

	Hits              int64
	Misses            int64
	MissMissing       int64
	MissExpired       int64
	MissChanged       int64
	MissDeclaration   int64
	Created           int64
	CreatedRequest    int64
	CreatedBackground int64
	Expiries          int64
	IdleEvicted       int64
	CapacityEvicted   int64
	Dropped           int64
}

// Stats snapshots the plugins and the cache of the host for the runtime page
// (ADR 0104). It reads the operating system's process numbers outside the
// host lock, because a /proc read must not hold up a widget request.
func (h *Host) Stats(now time.Time) ([]PluginStat, CacheStat) {
	h.mu.Lock()
	rows := make(map[string]*PluginStat, len(h.specs)+len(h.Builtin))
	for name, spec := range h.specs {
		row := &PluginStat{Name: name, Version: spec.Version}
		if len(spec.Command) > 0 {
			row.Program = filepath.Base(spec.Command[0])
		}
		rows[name] = row
	}
	for name := range h.Builtin {
		row, ok := rows[name]
		if !ok {
			row = &PluginStat{Name: name}
			rows[name] = row
		}
		row.Builtin, row.Running = true, true
	}
	procs := make(map[string]*process, len(h.procs))
	for name, p := range h.procs {
		procs[name] = p
	}
	requests := maps.Clone(h.requests)
	failures := maps.Clone(h.failures)
	lastErr := maps.Clone(h.lastErr)
	starts := maps.Clone(h.starts)
	pluginCounts := make(map[string]pluginCacheCounts, len(h.pluginCounts))
	for name, c := range h.pluginCounts {
		if c != nil {
			pluginCounts[name] = *c
		}
	}
	failing := make(map[string]time.Time, len(h.failing))
	for name, at := range h.failing {
		failing[name] = at
	}
	exits := make(map[string]ExitInfo, len(h.lastExit))
	for name, info := range h.lastExit {
		exits[name] = info
	}
	cache := h.countCacheLocked(now, rows)
	h.mu.Unlock()

	for name, row := range rows {
		if at, ok := failing[name]; ok {
			row.Failing, row.RetryAt = true, at
		}
		row.Requests, row.Errors, row.LastError = requests[name], failures[name], lastErr[name]
		row.Starts = starts[name]
		row.Generation = row.Starts
		if c, ok := pluginCounts[name]; ok {
			row.CacheHits = c.Hits
			row.CacheMisses = c.Misses
			row.CacheMissMissing = c.MissMissing
			row.CacheMissExpired = c.MissExpired
			row.CacheMissChanged = c.MissChanged
			row.CacheMissDeclaration = c.MissDeclaration
		}
		if p := procs[name]; p != nil && p.cmd.Process != nil {
			row.PID = p.cmd.Process.Pid
			row.Running = !p.exited()
			row.Started = p.started
			if row.Running {
				row.Stderr = p.stderr.lines(stderrLines)
			}
		}
		if info, ok := exits[name]; ok {
			exit := info
			row.LastExit = &exit
			if !row.Running {
				row.Stderr = exit.Stderr
			}
		}
		row.Wait = h.registry().Timing("plugin." + name + ".wait")
		row.Answer = h.registry().Timing("plugin." + name + ".answer")
	}
	list := make([]PluginStat, 0, len(rows))
	for _, row := range rows {
		if row.PID != 0 && row.Running {
			row.Proc, _ = stats.Process(row.PID)
		}
		list = append(list, *row)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, cache
}

// CacheStats snapshots only the widget cache, without the plugin processes.
// A page that shows only the cache does not read /proc for every plugin
// (issue #1002).
func (h *Host) CacheStats(now time.Time) CacheStat {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.countCacheLocked(now, nil)
}

// countCacheLocked counts the cache and, when rows is not nil, fills the cache
// columns of every plugin row. Callers hold h.mu.
func (h *Host) countCacheLocked(now time.Time, rows map[string]*PluginStat) CacheStat {
	cache := CacheStat{
		Hits:              h.counts.Hits,
		Misses:            h.counts.Misses,
		MissMissing:       h.counts.MissMissing,
		MissExpired:       h.counts.MissExpired,
		MissChanged:       h.counts.MissChanged,
		MissDeclaration:   h.counts.MissDeclaration,
		Created:           h.counts.Created,
		CreatedRequest:    h.counts.CreatedRequest,
		CreatedBackground: h.counts.CreatedBackground,
		Expiries:          h.counts.Expiries,
		IdleEvicted:       h.counts.IdleEvicted,
		CapacityEvicted:   h.counts.CapacityEvicted,
		Dropped:           h.counts.Dropped,
		Ages:              make([]AgeBucket, len(ageBounds)+1),
	}
	for i, within := range ageBounds {
		cache.Ages[i].Within = within
	}
	for _, e := range h.cache {
		size := entryBytes(e)
		if rows != nil {
			if row := rows[e.job.plugin]; row != nil {
				row.CacheEntries++
				row.CacheBytes += size
				if e.stale {
					row.CacheStale++
				}
				if e.lastUsed.After(row.LastUsed) {
					row.LastUsed = e.lastUsed
				}
			}
		}
		cache.Entries++
		cache.Bytes += size
		if e.img != nil {
			cache.Images++
		}
		if e.stale {
			cache.Stale++
		}
		if !e.expires.IsZero() && e.expires.Before(now) {
			cache.Expired++
		}
		created := e.created
		if created.IsZero() {
			created = e.lastUsed
		}
		if cache.Oldest.IsZero() || created.Before(cache.Oldest) {
			cache.Oldest = created
		}
		if created.After(cache.Newest) {
			cache.Newest = created
		}
		b := ageBucketIndex(now.Sub(created))
		cache.Ages[b].Entries++
		cache.Ages[b].Bytes += size
		if e.img != nil {
			cache.Ages[b].Images++
		}
	}
	return cache
}

// ageBucketIndex picks the bucket of one age; the last bucket takes everything
// older than the last bound.
func ageBucketIndex(age time.Duration) int {
	for i, within := range ageBounds {
		if age < within {
			return i
		}
	}
	return len(ageBounds)
}

// entryBytes is the memory one cached widget holds: its image.
func entryBytes(e *entry) int64 {
	var n int64
	if e.img != nil {
		n += imageBytes(e.img)
	}
	return n
}

// imageBytes is the pixel memory of a decoded widget image.
func imageBytes(img image.Image) int64 {
	switch v := img.(type) {
	case *image.Paletted:
		return int64(len(v.Pix))
	case *image.RGBA:
		return int64(len(v.Pix))
	case *image.NRGBA:
		return int64(len(v.Pix))
	case *image.Gray:
		return int64(len(v.Pix))
	}
	b := img.Bounds()
	return int64(b.Dx()) * int64(b.Dy()) * 4
}

// slot takes the request slot of a plugin and records how long the request
// waited for another request of the same plugin, which is where a sync spends
// time without the plugin working (ADR 0104).
func (h *Host) slot(name string) func() {
	lock := h.pluginLock(name)
	start := time.Now()
	lock.Lock()
	h.registry().Observe("plugin."+name+".wait", time.Since(start))
	return lock.Unlock
}

// registry returns the timers of the host, creating them on first use so that a
// host built as a struct literal still collects timings.
func (h *Host) registry() *stats.Registry {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reg == nil {
		h.reg = stats.NewRegistry()
	}
	return h.reg
}

// note counts one request of a plugin and remembers its last error for the
// runtime page. A successful request clears the error; a caller cancellation or
// a configuration change that invalidated the request does not count as a
// failure.
func (h *Host) note(name string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.requests == nil {
		h.requests, h.failures, h.lastErr = map[string]int64{}, map[string]int64{}, map[string]string{}
	}
	h.requests[name]++
	if err == nil {
		delete(h.lastErr, name)
		return
	}
	if ignoredError(err) {
		return
	}
	h.failures[name]++
	h.lastErr[name] = err.Error()
}
