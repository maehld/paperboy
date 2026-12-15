package paperboy

import (
	"context"
	"log/slog"
	"time"

	"github.com/maehld/paperboy/server/internal/page"
)

// syncTrace measures one device sync from the moment the request enters the
// handler. The clock starts at ingest, not at the render, because a device
// waits for everything between those two points.
type syncTrace struct {
	start   time.Time
	phases  map[string]time.Duration // nil while debug logging is off
	device  string
	reason  string
	page    string
	virtual bool
	hits    int64
	misses  int64
}

// syncTraceOrder is the order a sync can run through. Nested phases such as
// widgets and encode are part of render; apply contains lock and plan.
var syncTraceOrder = []string{
	"decode", "config", "device_lock", "firmware", "preflight", "values",
	"resolve", "lock", "apply", "plan", "persist", "action", "render",
	"widgets", "encode", "finish", "state_write", "write",
}

func newSyncTrace() *syncTrace {
	t := &syncTrace{start: time.Now()}
	if debugLogging() {
		t.phases = map[string]time.Duration{}
	}
	return t
}

func (t *syncTrace) add(name string, d time.Duration) {
	if t == nil || t.phases == nil {
		return
	}
	t.phases[name] += d
}

// addCache records the widget and value cache hits and misses of a page render.
func (t *syncTrace) addCache(counts page.CacheCounts) {
	if t == nil {
		return
	}
	t.hits += counts.Hits
	t.misses += counts.Misses
}

func (t *syncTrace) phase(name string) func() {
	if t == nil {
		return func() {}
	}
	start := time.Now()
	return func() { t.add(name, time.Since(start)) }
}

// phaseTimer measures one phase into both the per-sync trace and the named
// runtime timer of the Stats page.
func (s *Server) phaseTimer(t *syncTrace, statName, traceName string) func() {
	start := time.Now()
	return func() {
		d := time.Since(start)
		if t != nil {
			t.add(traceName, d)
		}
		if s != nil && s.stats != nil && statName != "" {
			s.stats.Observe(statName, d)
		}
	}
}

// log writes the hot-path breakdown at debug level after the answer is written.
func (t *syncTrace) log(outcome string) {
	if t == nil || t.phases == nil || !slog.Default().Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	attrs := []any{"device", t.device, "outcome", outcome}
	if t.virtual {
		attrs = append(attrs, "virtual", true)
	}
	if t.reason != "" {
		attrs = append(attrs, "reason", t.reason)
	}
	if t.page != "" {
		attrs = append(attrs, "page", t.page)
	}
	attrs = append(attrs, "started", t.start, "hits", t.hits, "misses", t.misses)
	for _, name := range syncTraceOrder {
		attrs = append(attrs, name, t.phases[name])
	}
	attrs = append(attrs, "total", time.Since(t.start))
	slog.Debug("sync timing", attrs...)
}
