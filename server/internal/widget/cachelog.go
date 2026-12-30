package widget

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/maehld/paperboy/server/internal/page"
)

// cacheCounts are the aggregate cache events since the process started. They
// stay on the Stats page so an operator can see hits, misses, expiries and
// evictions without turning on debug logging.
type cacheCounts struct {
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

// pluginCacheCounts are the cache events of one plugin since the process
// started. They survive a plugin process restart, like the request counters.
type pluginCacheCounts struct {
	Hits            int64
	Misses          int64
	MissMissing     int64
	MissExpired     int64
	MissChanged     int64
	MissDeclaration int64
}

// countPluginHitLocked counts one fresh cache hit of one plugin. Callers hold
// h.mu.
func (h *Host) countPluginHitLocked(name string) {
	if h.pluginCounts == nil {
		h.pluginCounts = map[string]*pluginCacheCounts{}
	}
	c := h.pluginCounts[name]
	if c == nil {
		c = &pluginCacheCounts{}
		h.pluginCounts[name] = c
	}
	c.Hits++
}

// countPluginMissLocked counts one cache miss of one plugin and its reason.
// Callers hold h.mu.
func (h *Host) countPluginMissLocked(name, reason string) {
	if h.pluginCounts == nil {
		h.pluginCounts = map[string]*pluginCacheCounts{}
	}
	c := h.pluginCounts[name]
	if c == nil {
		c = &pluginCacheCounts{}
		h.pluginCounts[name] = c
	}
	c.Misses++
	switch reason {
	case "missing":
		c.MissMissing++
	case "expired":
		c.MissExpired++
	case "changed":
		c.MissChanged++
	case "declaration":
		c.MissDeclaration++
	}
}

// cacheLog is one cache event collected under h.mu and logged after the lock
// is released, so a slow log sink never blocks the plugin host.
type cacheLog struct {
	msg   string
	attrs []any
}

func debugCache(events *[]cacheLog, msg string, attrs ...any) {
	if !slog.Default().Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	*events = append(*events, cacheLog{msg: msg, attrs: attrs})
}

func emitCacheLogs(events []cacheLog) {
	for _, ev := range events {
		slog.Debug(ev.msg, ev.attrs...)
	}
}

func debugCacheEnabled() bool {
	return slog.Default().Enabled(context.Background(), slog.LevelDebug)
}

// countCacheHit counts one fresh cache hit for a page composition.
func countCacheHit(counts *page.CacheCounts) {
	if counts != nil {
		counts.Hits++
	}
}

// countCacheMiss counts one cache miss and its reason for a page composition.
func countCacheMiss(counts *page.CacheCounts, reason string) {
	if counts == nil {
		return
	}
	counts.Misses++
	switch reason {
	case "missing":
		counts.Missing++
	case "expired":
		counts.Expired++
	case "changed":
		counts.Changed++
	case "declaration":
		counts.Declaration++
	}
}

// cacheJobAttrs names the cache item in a log line: plugin, widget, action and
// the page information that is part of the cache key.
func cacheJobAttrs(j job) []any {
	attrs := []any{"plugin", j.plugin, "widget", j.widget.Widget, "action", j.action}
	if j.page.Title != "" {
		attrs = append(attrs, "page", j.page.Title)
	}
	if j.page.Count > 1 {
		attrs = append(attrs, "index", j.page.Number, "pages", j.page.Count)
	}
	if j.widget.Layout.Cell.Width > 0 && j.widget.Layout.Cell.Height > 0 {
		attrs = append(attrs, "cell", strconv.Itoa(j.widget.Layout.Cell.Width)+"x"+strconv.Itoa(j.widget.Layout.Cell.Height))
	}
	if j.levels > 0 {
		attrs = append(attrs, "levels", j.levels)
	}
	if len(j.widget.Args) > 0 {
		attrs = append(attrs, "args", j.widget.Args)
	}
	if j.device != nil && j.device.ID != "" {
		attrs = append(attrs, "device", j.device.ID)
	}
	return attrs
}

// entryCacheAttrs adds the lifetime numbers of one entry.
func entryCacheAttrs(e *entry, now time.Time) []any {
	attrs := cacheJobAttrs(e.job)
	attrs = append(attrs, "uses", e.uses)
	if !e.created.IsZero() {
		attrs = append(attrs, "age", now.Sub(e.created))
	}
	if !e.lastUsed.IsZero() {
		attrs = append(attrs, "idle", now.Sub(e.lastUsed))
	}
	return attrs
}
