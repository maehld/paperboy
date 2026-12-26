package widget

import (
	"context"
	"testing"
	"time"
)

// Probe renders through the plugin but leaves the cache untouched (ADR 0280).
func TestProbeSkipsCache(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	b := batch(w("fake", "a", 10, 10))
	if res := h.Probe(context.Background(), b); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("probe: %+v", res)
	}
	rows, cache := h.Stats(time.Now())
	if len(rows) != 1 || rows[0].Requests != 1 || cache.Entries != 0 {
		t.Fatalf("probe touched the cache: rows=%+v cache=%+v", rows, cache)
	}
	if res := h.Fetch(context.Background(), b); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("fetch: %+v", res)
	}
	if res := h.Probe(context.Background(), b); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("second probe: %+v", res)
	}
	rows, cache = h.Stats(time.Now())
	if rows[0].Requests != 3 || cache.Entries != 1 {
		t.Fatalf("requests/cache after probe and fetch: rows=%+v cache=%+v", rows, cache)
	}
}
