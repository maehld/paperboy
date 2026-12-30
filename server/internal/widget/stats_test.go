package widget

import (
	"context"
	"errors"
	"image"
	"sync"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// TestStatsReportsRequestsAndCache checks what the runtime page reads from the
// host: one row per plugin, the requests it answered, the wait and answer
// timings and the widgets the cache holds with their age (ADR 0104).
func TestStatsReportsRequestsAndCache(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	ctx := context.Background()
	if res := h.Fetch(ctx, batch(w("fake", "a", 10, 10))); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("first fetch: %+v", res)
	}
	if res := h.Fetch(ctx, batch(w("fake", "a", 10, 10))); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("cached fetch: %+v", res)
	}

	now := time.Now()
	rows, cache := h.Stats(now)
	if len(rows) != 1 || rows[0].Name != "fake" {
		t.Fatalf("rows = %+v", rows)
	}
	row := rows[0]
	if !row.Running || row.PID == 0 || row.Starts != 1 {
		t.Fatalf("plugin state: %+v", row)
	}
	// The second fetch came from the cache, so the plugin answered once.
	if row.Requests != 1 || row.Errors != 0 {
		t.Fatalf("requests = %d, errors = %d", row.Requests, row.Errors)
	}
	// A fast answer can measure as zero on Windows timer resolution, so the
	// count and consistency of the snapshot prove the observation.
	if row.Answer.Count != 1 || row.Answer.Total < row.Answer.Last {
		t.Fatalf("answer timing = %+v", row.Answer)
	}
	if row.CacheEntries != 1 || row.CacheBytes == 0 || row.Generation != 1 {
		t.Fatalf("cache row = %+v", row)
	}
	if row.CacheHits != 1 || row.CacheMisses != 1 || row.CacheMissMissing != 1 {
		t.Fatalf("per-plugin cache counters = %+v", row)
	}
	if cache.Entries != 1 || cache.Images != 1 || cache.Bytes == 0 {
		t.Fatalf("cache = %+v", cache)
	}
	var entries int
	for _, b := range cache.Ages {
		entries += b.Entries
	}
	if entries != cache.Entries {
		t.Fatalf("age buckets hold %d of %d entries", entries, cache.Entries)
	}
	if cache.Oldest.IsZero() || now.Sub(cache.Oldest) > time.Minute {
		t.Fatalf("oldest entry = %v", cache.Oldest)
	}
}

// TestCacheStatsMatchesStats checks the cache-only snapshot of the Cache page
// (issue #1002): it counts the same entries, hits and ages as Stats.
func TestCacheStatsMatchesStats(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	ctx := context.Background()
	if res := h.Fetch(ctx, batch(w("fake", "a", 10, 10))); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("first fetch: %+v", res)
	}
	if res := h.Fetch(ctx, batch(w("fake", "a", 10, 10))); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("cached fetch: %+v", res)
	}
	now := time.Now()
	_, full := h.Stats(now)
	only := h.CacheStats(now)
	if only.Entries != full.Entries || only.Bytes != full.Bytes || only.Images != full.Images ||
		only.Hits != full.Hits || only.Misses != full.Misses || len(only.Ages) != len(full.Ages) {
		t.Fatalf("cache only = %+v, stats = %+v", only, full)
	}
	if only.Entries != 1 {
		t.Fatalf("entries = %d", only.Entries)
	}
}

// TestStatsCountsFailures checks that a plugin which cannot be started shows
// its error and that the host reports the plugin as failing.
func TestStatsCountsFailures(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("badconfig"))
	if res := h.Fetch(context.Background(), batch(w("fake", "a", 10, 10))); len(res) != 1 || res[0].Err == nil {
		t.Fatalf("expected a failed fetch: %+v", res)
	}
	rows, _ := h.Stats(time.Now())
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	row := rows[0]
	if row.Requests != 1 || row.Errors != 1 || row.LastError == "" {
		t.Fatalf("counters = %+v", row)
	}
	if !row.Failing || row.RetryAt.IsZero() {
		t.Fatalf("failing state = %+v", row)
	}
	if row.Running {
		t.Fatalf("a rejected plugin must not count as running: %+v", row)
	}
}

// TestStatsListsBuiltin checks that the in-process plugin appears without a
// process and without cache entries.
func TestStatsListsBuiltin(t *testing.T) {
	h := newHost(t, nil)
	h.Builtin = map[string]plugin.Handler{"paperboy": nil}
	rows, cache := h.Stats(time.Now())
	if len(rows) != 1 || rows[0].Name != "paperboy" || !rows[0].Builtin || !rows[0].Running {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].PID != 0 || rows[0].CacheEntries != 0 {
		t.Fatalf("built-in row = %+v", rows[0])
	}
	if cache.Entries != 0 {
		t.Fatalf("cache = %+v", cache)
	}
}

// TestEntryBytes checks the memory a cached widget is charged with: the pixel
// buffer of an image.
func TestEntryBytes(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 10, 10))
	if got := entryBytes(&entry{img: img}); got != int64(len(img.Pix)) {
		t.Fatalf("image bytes = %d, want %d", got, len(img.Pix))
	}
}

// TestStatsNoteClearsAndIgnoresTransientErrors checks that a successful
// request clears the last error while a caller cancellation or a stale
// configuration is not counted as a plugin failure.
func TestStatsNoteClearsAndIgnoresTransientErrors(t *testing.T) {
	h := &Host{Builtin: map[string]plugin.Handler{"fake": nil}}
	h.note("fake", context.Canceled)
	h.note("fake", errConfigChanged)
	rows, _ := h.Stats(time.Now())
	if len(rows) != 1 || rows[0].Errors != 0 || rows[0].LastError != "" {
		t.Fatalf("ignored errors: %+v", rows)
	}
	h.note("fake", errors.New("boom"))
	rows, _ = h.Stats(time.Now())
	if rows[0].Errors != 1 || rows[0].LastError != "boom" {
		t.Fatalf("real error: %+v", rows[0])
	}
	h.note("fake", context.Canceled)
	rows, _ = h.Stats(time.Now())
	if rows[0].LastError != "boom" {
		t.Fatalf("a cancel cleared the real error: %+v", rows[0])
	}
	h.note("fake", nil)
	rows, _ = h.Stats(time.Now())
	if rows[0].Errors != 1 || rows[0].LastError != "" {
		t.Fatalf("success did not clear the error: %+v", rows[0])
	}
}

// TestStatsConcurrentWithNote checks that the runtime view snapshots the
// request counters before releasing the host lock, while completing requests
// update them (issue #837). Run with -race.
func TestStatsConcurrentWithNote(t *testing.T) {
	h := &Host{Builtin: map[string]plugin.Handler{"paperboy": nil}}
	h.note("paperboy", nil)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 3000; i++ {
			var err error
			if i%2 == 1 {
				err = errors.New("request failed")
			}
			h.note("paperboy", err)
			h.mu.Lock()
			if h.starts == nil {
				h.starts = map[string]int{}
			}
			h.starts["paperboy"]++
			h.mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 3000; i++ {
			rows, _ := h.Stats(time.Now())
			if len(rows) != 1 || rows[0].Name != "paperboy" {
				t.Errorf("rows = %+v", rows)
				return
			}
		}
	}()
	close(start)
	wg.Wait()
}
