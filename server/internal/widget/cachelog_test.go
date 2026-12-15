package widget

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// captureCacheLog redirects the default logger to a buffer at debug level.
func captureCacheLog(t *testing.T) func() string {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return func() string { return buf.String() }
}

// TestCacheLogsHitsMissesAndCreation checks the per-entry log events and the
// aggregate counters of the widget cache (issue #717).
func TestCacheLogsHitsMissesAndCreation(t *testing.T) {
	logs := captureCacheLog(t)
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	b := batch(w("fake", "a", 10, 5))
	for range 2 {
		if out := h.Fetch(context.Background(), b); len(out) != 1 || out[0].Err != nil {
			t.Fatalf("fetch: %+v", out)
		}
	}
	rows, cache := h.Stats(time.Now())
	if len(rows) != 1 || rows[0].CacheEntries != 1 {
		t.Fatalf("plugin cache: %+v", rows)
	}
	if cache.Hits != 1 || cache.Misses != 1 || cache.MissMissing != 1 || cache.MissExpired != 0 {
		t.Fatalf("cache counters: %+v", cache)
	}
	if cache.Created != 1 || cache.CreatedRequest != 1 || cache.CreatedBackground != 0 {
		t.Fatalf("creation counters: %+v", cache)
	}
	out := logs()
	for _, want := range []string{
		"widget cache miss", "reason=missing", "widget=a", "widget created", "reason=request",
		"max_age=1m0s", "widget cache hit", "uses=1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("cache log misses %q:\n%s", want, out)
		}
	}
}

// TestCacheCountsExpiryAndPreservesUses checks that an expired entry is
// counted once, logs why it is rebuilt and keeps its lifetime use count.
func TestCacheCountsExpiryAndPreservesUses(t *testing.T) {
	logs := captureCacheLog(t)
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	b := batch(w("fake", "a", 10, 5))
	for range 2 {
		h.Fetch(context.Background(), b) // miss, then one fresh hit
	}
	h.mu.Lock()
	for _, e := range h.cache {
		e.expires = time.Now().Add(-time.Second)
	}
	h.mu.Unlock()
	if out := h.Fetch(context.Background(), b); len(out) != 1 || out[0].Err != nil {
		t.Fatalf("expired fetch: %+v", out)
	}
	_, cache := h.Stats(time.Now())
	if cache.Expiries != 1 || cache.MissExpired != 1 || cache.Misses != 2 || cache.Hits != 1 {
		t.Fatalf("counters after expiry: %+v", cache)
	}
	if cache.Created != 2 || cache.CreatedRequest != 2 {
		t.Fatalf("creation counters after expiry: %+v", cache)
	}
	out := logs()
	for _, want := range []string{"widget cache expired", "uses=1", "reason=expired"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expiry log misses %q:\n%s", want, out)
		}
	}
	// The refreshed entry keeps the use count of the previous generation.
	h.Fetch(context.Background(), b)
	h.mu.Lock()
	for _, e := range h.cache {
		if e.uses != 2 {
			t.Errorf("uses after third use = %d, want 2", e.uses)
		}
	}
	h.mu.Unlock()
}

// TestCacheCountsBackgroundAndIdleEviction checks the background refresh
// origin and the idle eviction counter and log line.
func TestCacheCountsBackgroundAndIdleEviction(t *testing.T) {
	logs := captureCacheLog(t)
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	b := batch(w("fake", "a", 10, 5))
	h.Fetch(context.Background(), b)
	h.Fetch(context.Background(), b) // one use
	h.mu.Lock()
	for _, e := range h.cache {
		e.expires = time.Now().Add(-time.Second)
		e.lastUsed = time.Now().Add(-2 * time.Hour)
	}
	h.mu.Unlock()
	h.Demand = func() map[string]time.Time { return map[string]time.Time{"fake": time.Now().Add(10 * time.Second)} }
	h.maintain(context.Background())
	_, cache := h.Stats(time.Now())
	if cache.IdleEvicted != 1 || cache.CapacityEvicted != 0 || cache.Entries != 0 {
		t.Fatalf("idle eviction counters: %+v", cache)
	}
	out := logs()
	for _, want := range []string{"widget cache evicted", "reason=idle", "uses=1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("idle log misses %q:\n%s", want, out)
		}
	}

	// A background refresh creates a new result with its own origin.
	h.Fetch(context.Background(), b)
	h.mu.Lock()
	for _, e := range h.cache {
		e.expires = time.Now().Add(-time.Second)
		e.lastUsed = time.Now()
	}
	h.mu.Unlock()
	h.maintain(context.Background())
	_, cache = h.Stats(time.Now())
	if cache.CreatedBackground != 1 {
		t.Fatalf("background creation count: %+v", cache)
	}
	if !strings.Contains(logs(), "widget created") || !strings.Contains(logs(), "reason=background") {
		t.Fatalf("background creation log:\n%s", logs())
	}
}

// TestCacheChangedEventAndCapacityEviction covers the changed invalidation
// reason and the capacity eviction counter and log line.
func TestCacheChangedEventAndCapacityEviction(t *testing.T) {
	logs := captureCacheLog(t)
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	b := batch(w("fake", "a", 10, 5))
	h.Fetch(context.Background(), b)
	h.Fetch(context.Background(), b) // one use
	h.expire("fake", nil)
	if out := h.Fetch(context.Background(), b); len(out) != 1 || out[0].Err != nil {
		t.Fatalf("fetch after changed event: %+v", out)
	}
	_, cache := h.Stats(time.Now())
	if cache.MissChanged != 1 || cache.Misses != 2 {
		t.Fatalf("changed counters: %+v", cache)
	}
	if !strings.Contains(logs(), "reason=changed") {
		t.Fatalf("changed miss log missing:\n%s", logs())
	}

	now := time.Now()
	h.mu.Lock()
	h.cache = map[string]*entry{}
	for i := range maxEntries + 1 {
		j := job{plugin: "fake", action: plugin.ActionRender, widget: plugin.WidgetRequest{Widget: "a"}}
		h.cache["k"+string(rune('0'+i%10))+fmt.Sprint(i)] = &entry{job: j, created: now, expires: now.Add(time.Hour),
			lastUsed: now.Add(time.Duration(i) * time.Second)}
	}
	events := h.evict()
	h.mu.Unlock()
	emitCacheLogs(events)
	_, cache = h.Stats(time.Now())
	if cache.CapacityEvicted != 1 || cache.Entries != maxEntries {
		t.Fatalf("capacity eviction: %+v", cache)
	}
	if !strings.Contains(logs(), "reason=capacity") {
		t.Fatalf("capacity eviction log missing:\n%s", logs())
	}
}
