package widget

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// scheduleWriter records the lines a fake plugin process receives.
type scheduleWriter struct {
	mu    sync.Mutex
	lines []string
}

func (w *scheduleWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lines = append(w.lines, string(p))
	return len(p), nil
}

func (w *scheduleWriter) Close() error { return nil }

func (w *scheduleWriter) events(t *testing.T) []plugin.Event {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]plugin.Event, 0, len(w.lines))
	for _, line := range w.lines {
		var ev plugin.Event
		if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &ev); err != nil {
			t.Fatalf("event line %q: %v", line, err)
		}
		out = append(out, ev)
	}
	return out
}

func TestPushSchedules(t *testing.T) {
	w := &scheduleWriter{}
	p := &process{spec: Spec{Name: "p"}, stdin: w, proto: 9}
	h := &Host{procs: map[string]*process{"p": p}, sent: map[string]*time.Time{}}
	at := time.Now().Add(10 * time.Minute).Round(time.Second)

	h.pushSchedules(map[string]time.Time{"p": at})
	events := w.events(t)
	if len(events) != 1 || events[0].Event != plugin.EventSchedule || events[0].NextRefresh == nil || !events[0].NextRefresh.Equal(at) {
		t.Fatalf("first schedule: %+v", events)
	}

	// A change within a minute is not worth a line.
	h.pushSchedules(map[string]time.Time{"p": at.Add(30 * time.Second)})
	if events = w.events(t); len(events) != 1 {
		t.Fatalf("a small change sent another event: %+v", events)
	}

	// A larger change is.
	h.pushSchedules(map[string]time.Time{"p": at.Add(2 * time.Minute)})
	if events = w.events(t); len(events) != 2 || !events[1].NextRefresh.Equal(at.Add(2*time.Minute)) {
		t.Fatalf("a larger change: %+v", events)
	}

	// No demand clears once.
	h.pushSchedules(map[string]time.Time{})
	if events = w.events(t); len(events) != 3 || events[2].NextRefresh != nil {
		t.Fatalf("cleared schedule: %+v", events)
	}
	h.pushSchedules(map[string]time.Time{})
	if events = w.events(t); len(events) != 3 {
		t.Fatalf("the clear was sent twice: %+v", events)
	}
}

type blockingWriter struct {
	closed chan struct{}
	once   sync.Once
}

func (w *blockingWriter) Write(p []byte) (int, error) {
	<-w.closed
	return 0, errors.New("closed")
}

func (w *blockingWriter) Close() error {
	w.once.Do(func() { close(w.closed) })
	return nil
}

// TestSendEventBoundsWrite checks that a schedule event write has a timeout
// and kills a process that stopped reading (issue #850).
func TestSendEventBoundsWrite(t *testing.T) {
	w := &blockingWriter{closed: make(chan struct{})}
	p := &process{spec: Spec{Name: "p", Timeout: 50 * time.Millisecond}, stdin: w, proto: 9}
	start := time.Now()
	err := p.sendEvent(plugin.Event{Event: plugin.EventSchedule})
	if !errors.Is(err, errTimeout) {
		t.Fatalf("err = %v, want timeout", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("sendEvent took %s", elapsed)
	}
	select {
	case <-w.closed:
	default:
		t.Fatal("the write timeout did not close plugin stdin")
	}
}

func TestPushSchedulesNeedsProtocolNine(t *testing.T) {
	w := &scheduleWriter{}
	p := &process{spec: Spec{Name: "p"}, stdin: w, proto: 8}
	h := &Host{procs: map[string]*process{"p": p}, sent: map[string]*time.Time{}}
	h.pushSchedules(map[string]time.Time{"p": time.Now().Add(time.Hour)})
	if events := w.events(t); len(events) != 0 {
		t.Fatalf("a protocol 8 plugin got a schedule: %+v", events)
	}
}

func TestRefreshDue(t *testing.T) {
	h := &Host{}
	now := time.Now()
	expiring := &entry{job: job{plugin: "p"}, expires: now}
	if !h.refreshDue(expiring, nil, now) {
		t.Error("without demand information the old refresh behavior must stay")
	}
	if h.refreshDue(expiring, map[string]time.Time{}, now) {
		t.Error("an empty demand refreshed an entry")
	}
	if !h.refreshDue(expiring, map[string]time.Time{"p": now.Add(20 * time.Second)}, now) {
		t.Error("a demand within refreshAhead was not refreshed")
	}
	if h.refreshDue(expiring, map[string]time.Time{"p": now.Add(40 * time.Second)}, now) {
		t.Error("a demand after refreshAhead was refreshed")
	}
	if !h.refreshDue(expiring, map[string]time.Time{"p": now.Add(-time.Minute)}, now) {
		t.Error("a past demand was not refreshed")
	}
}

func TestMaintainRefreshesOnlyWithDemand(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	b := batch(w("fake", "a", 10, 5))
	h.Fetch(context.Background(), b)
	if n := runs(f.count); n != 1 {
		t.Fatalf("first fetch: %d requests", n)
	}
	for _, e := range h.cache {
		e.expires = time.Now()
		e.lastUsed = time.Now()
	}
	h.Demand = func() map[string]time.Time {
		return map[string]time.Time{"fake": time.Now().Add(time.Hour)}
	}
	h.maintain(context.Background())
	if n := runs(f.count); n != 1 {
		t.Fatalf("a far demand refreshed the entry: %d requests", n)
	}
	h.Demand = func() map[string]time.Time {
		return map[string]time.Time{"fake": time.Now().Add(10 * time.Second)}
	}
	h.maintain(context.Background())
	if n := runs(f.count); n != 2 {
		t.Fatalf("a due demand did not refresh: %d requests", n)
	}
}

// TestMaintainRefreshesOnlyWarmPages checks that PageDemand limits the
// background refresh to entries whose warm page is named; preview and other
// entries stay untouched (issue #711).
func TestMaintainRefreshesOnlyWarmPages(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	base := time.Now()
	now := base
	h.Now = func() time.Time { return now }
	warm := batch(w("fake", "a", 10, 5))
	warm.WarmKey = "warm page"
	if out := h.Fetch(context.Background(), warm); out[0].Err != nil {
		t.Fatalf("warm fetch: %v", out[0].Err)
	}
	preview := batch(w("fake", "b", 10, 5))
	preview.WarmKey = ""
	if out := h.Fetch(context.Background(), preview); out[0].Err != nil {
		t.Fatalf("preview fetch: %v", out[0].Err)
	}
	if n := runs(f.count); n != 2 {
		t.Fatalf("seed requests = %d, want 2", n)
	}
	contact := base.Add(10 * time.Minute)
	h.Demand = func() map[string]time.Time { return map[string]time.Time{"fake": contact} }
	h.PageDemand = func() map[string]time.Time { return map[string]time.Time{"warm page": contact} }
	h.mu.Lock()
	for _, e := range h.cache {
		e.expires = now
		e.maxAge = time.Minute
		e.lastUsed = now
	}
	h.mu.Unlock()
	beforeExpiry := now
	now = contact.Add(-20 * time.Second)
	h.maintain(context.Background())
	if n := runs(f.count); n != 3 {
		t.Fatalf("requests = %d, want 3 (only the warm page refreshes)", n)
	}
	h.mu.Lock()
	for _, e := range h.cache {
		if e.job.warmKey == "" && !e.expires.Equal(beforeExpiry) {
			h.mu.Unlock()
			t.Fatalf("preview entry was refreshed: %+v", e)
		}
	}
	h.mu.Unlock()
}

// TestMaintainRefreshesShortLivedEntryOnce checks issue #719: an entry whose
// max_age is shorter than refreshAhead is refreshed at most once near the
// contact, and the refresh waits until the result stays fresh at the contact.
func TestMaintainRefreshesShortLivedEntryOnce(t *testing.T) {
	f := newFake(t)
	specs := f.spec("ok")
	spec := specs["fake"]
	spec.Env["FAKE_MAXAGE"] = "30"
	specs["fake"] = spec
	h := newHost(t, specs)
	base := time.Now()
	now := base
	h.Now = func() time.Time { return now }
	b := batch(w("fake", "a", 10, 5))
	contact := base.Add(10 * time.Minute)
	h.Demand = func() map[string]time.Time { return map[string]time.Time{"fake": contact} }

	// Seed an entry well before the contact; its result expires T-30s.
	h.Fetch(context.Background(), b)
	if n := runs(f.count); n != 1 {
		t.Fatalf("seed fetch: %d requests", n)
	}
	// At T-30s a refresh would expire exactly at the contact; wait.
	now = contact.Add(-30 * time.Second)
	h.maintain(context.Background())
	if n := runs(f.count); n != 1 {
		t.Fatalf("refresh at T-30s: %d requests, want 1", n)
	}
	// At T-25s the refreshed result stays fresh until T+5s; refresh once.
	now = contact.Add(-25 * time.Second)
	h.maintain(context.Background())
	if n := runs(f.count); n != 2 {
		t.Fatalf("refresh at T-25s: %d requests, want 2", n)
	}
	// The following ticks and the contact itself use the fresh result.
	for _, d := range []time.Duration{-20 * time.Second, -15 * time.Second, -10 * time.Second, -5 * time.Second, 0} {
		now = contact.Add(d)
		h.maintain(context.Background())
	}
	if n := runs(f.count); n != 2 {
		t.Fatalf("repeated refresh before contact: %d requests, want 2", n)
	}
	_, cache := h.Stats(now)
	if cache.CreatedBackground != 1 {
		t.Fatalf("background creations = %d, want 1", cache.CreatedBackground)
	}
}

// TestMaintainSkipsEntryFreshAtContact keeps the loop from refreshing an entry
// that is still valid when the device contacts again.
func TestMaintainSkipsEntryFreshAtContact(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	base := time.Now()
	now := base
	h.Now = func() time.Time { return now }
	b := batch(w("fake", "a", 10, 5))
	contact := base.Add(10 * time.Minute)
	h.Demand = func() map[string]time.Time { return map[string]time.Time{"fake": contact} }
	h.Fetch(context.Background(), b)
	h.mu.Lock()
	for _, e := range h.cache {
		e.expires = contact.Add(10 * time.Second)
		e.maxAge = 10 * time.Minute
		e.lastUsed = now
	}
	h.mu.Unlock()
	now = contact.Add(-20 * time.Second)
	h.maintain(context.Background())
	if n := runs(f.count); n != 1 {
		t.Fatalf("a fresh entry was refreshed: %d requests, want 1", n)
	}
}

// TestBackgroundRefreshKeepsLastUsed checks that a background refresh does not
// count as use, so an idle entry still expires an hour after its last real use
// (issue #852).
func TestBackgroundRefreshKeepsLastUsed(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	base := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	now := base
	h.Now = func() time.Time { return now }
	b := batch(w("fake", "a", 10, 5))
	b.WarmKey = "warm page"
	if out := h.Fetch(context.Background(), b); out[0].Err != nil {
		t.Fatalf("seed fetch: %v", out[0].Err)
	}
	if n := runs(f.count); n != 1 {
		t.Fatalf("seed requests: %d", n)
	}
	oldUsed := base.Add(-50 * time.Minute)
	contact := base.Add(10 * time.Second)
	h.mu.Lock()
	for _, e := range h.cache {
		e.expires = base
		e.maxAge = time.Minute
		e.lastUsed = oldUsed
	}
	h.mu.Unlock()
	h.Demand = func() map[string]time.Time { return map[string]time.Time{"fake": contact} }
	h.PageDemand = func() map[string]time.Time { return map[string]time.Time{"warm page": contact} }
	h.maintain(context.Background())
	if n := runs(f.count); n != 2 {
		t.Fatalf("background refresh requests: %d, want 2", n)
	}
	h.mu.Lock()
	for _, e := range h.cache {
		if !e.lastUsed.Equal(oldUsed) {
			t.Errorf("background refresh renewed lastUsed to %v, want %v", e.lastUsed, oldUsed)
		}
	}
	h.mu.Unlock()

	now = oldUsed.Add(idleAfter + time.Minute)
	h.PageDemand = func() map[string]time.Time { return map[string]time.Time{} }
	h.maintain(context.Background())
	_, cache := h.Stats(now)
	if cache.IdleEvicted != 1 || cache.Entries != 0 {
		t.Fatalf("idle eviction after background refresh: %+v", cache)
	}
}

// TestBackgroundRefreshSkipsRemovedCells checks that a cell that left an
// active warm page is not refreshed in the background (issue #852).
func TestBackgroundRefreshSkipsRemovedCells(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	base := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	now := base
	h.Now = func() time.Time { return now }
	warm := batch(w("fake", "a", 10, 5), w("fake", "b", 10, 5))
	warm.WarmKey = "warm page"
	if out := h.Fetch(context.Background(), warm); out[0].Err != nil || out[1].Err != nil {
		t.Fatalf("seed fetch: %v %v", out[0].Err, out[1].Err)
	}
	if n := runs(f.count); n != 1 {
		t.Fatalf("seed requests: %d", n)
	}
	keys := BatchKeys(warm, Env{Language: "de", Timezone: "UTC"})
	if len(keys) != 2 {
		t.Fatalf("batch keys: %d", len(keys))
	}
	contact := base.Add(10 * time.Second)
	h.Demand = func() map[string]time.Time { return map[string]time.Time{"fake": contact} }
	h.PageDemand = func() map[string]time.Time { return map[string]time.Time{"warm page": contact} }
	h.PageCells = func() map[string]map[string]bool {
		return map[string]map[string]bool{"warm page": {keys[0]: true}}
	}
	h.mu.Lock()
	for _, e := range h.cache {
		e.expires = base
		e.maxAge = time.Minute
		e.lastUsed = base
	}
	h.mu.Unlock()
	h.maintain(context.Background())
	if n := runs(f.count); n != 2 {
		t.Fatalf("requests: %d, want 2 (only the demanded cell refreshes)", n)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	refreshed := 0
	for _, e := range h.cache {
		switch e.job.widget.Widget {
		case "a":
			if !e.expires.Equal(base) {
				refreshed++
			}
		case "b":
			if !e.expires.Equal(base) {
				t.Error("the removed cell was refreshed")
			}
		}
	}
	if refreshed != 1 {
		t.Fatal("the demanded cell was not refreshed")
	}
}
