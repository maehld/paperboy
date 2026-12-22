package paperboy

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// TestHintsAreBoundedLRU keeps the notice cache small and drops the page used
// longest ago (ADR 0139).
func TestHintsAreBoundedLRU(t *testing.T) {
	s, _ := testServer(t)
	now := time.Now()
	s.mu.Lock()
	for i := range maxHints + 10 {
		key := fmt.Sprintf("%03d", i)
		s.hints[key] = hintPage{data: []byte("png"), at: now, used: now.Add(time.Duration(i) * time.Second)}
	}
	s.pruneHintsLocked()
	s.mu.Unlock()
	if len(s.hints) != maxHints {
		t.Fatalf("hints after the prune: %d, want %d", len(s.hints), maxHints)
	}
	if _, ok := s.hints["000"]; ok {
		t.Error("the least recently used hint survived")
	}
	if _, ok := s.hints[fmt.Sprintf("%03d", maxHints+9)]; !ok {
		t.Error("the most recently used hint was dropped")
	}
}

// TestRenderedCacheIsBounded drops stale renders and the oldest above the cap
// (ADR 0139); the hash index follows.
func TestRenderedCacheIsBounded(t *testing.T) {
	s, _ := testServer(t)
	now := time.Now()
	s.mu.Lock()
	for i := range maxRendered + 10 {
		key := fmt.Sprintf("small/%03d", i)
		rp := &renderedPage{data: []byte{byte(i)}, hash: fmt.Sprintf("%03d", i),
			at: now.Add(time.Duration(i) * time.Second)}
		s.rendered[key] = rp
		s.renderedHash[rp.hash] = rp
	}
	stale := &renderedPage{data: []byte("old"), hash: "stale", at: now.Add(-renderedTTL - time.Hour)}
	s.rendered["small/stale"] = stale
	s.renderedHash[stale.hash] = stale
	s.pruneRenderedLocked(now)
	rendered, hashes := len(s.rendered), len(s.renderedHash)
	_, staleLeft := s.renderedHash["stale"]
	s.mu.Unlock()
	if rendered != maxRendered || hashes != maxRendered {
		t.Fatalf("rendered %d, hashes %d, want %d", rendered, hashes, maxRendered)
	}
	if staleLeft {
		t.Error("a render older than the TTL survived")
	}
}

// TestPageKeyNotesAreBounded caps the map that suppresses repeated refusal
// logs (ADR 0139).
func TestPageKeyNotesAreBounded(t *testing.T) {
	s, _ := testServer(t)
	for i := range maxPageKeyNotes + 20 {
		s.notePageKey(fmt.Sprintf("/pages/small/%d.png", i), "no valid device key")
	}
	s.mu.Lock()
	notes := len(s.pageKeyNotes)
	s.mu.Unlock()
	if notes > maxPageKeyNotes {
		t.Fatalf("page key notes: %d, cap %d", notes, maxPageKeyNotes)
	}
}

// TestReusedRenderedPageRefreshesTimestamp checks that an unchanged page keeps
// its download available: reusing the render refreshes its timestamp before
// the prune, so a page in use does not age out after 24 hours (ADR 0139).
func TestReusedRenderedPageRefreshesTimestamp(t *testing.T) {
	s, _ := planServer(t, fastPlan)
	dev := planDevice(t, s)
	dev.req.Power = powerMains
	first := displayPage(t, s, dev)
	path := pagePath(first)
	staleAt := time.Now().Add(-renderedTTL - time.Hour)
	s.mu.Lock()
	rp := s.rendered["small/eins"]
	if rp != nil {
		rp.at = staleAt
	}
	s.mu.Unlock()
	if rp == nil {
		t.Fatal("the first render is missing from the cache")
	}
	second := displayPage(t, s, dev)
	if pagePath(second) != path {
		t.Fatalf("unchanged page path changed: %q -> %q", path, pagePath(second))
	}
	s.mu.Lock()
	again := s.rendered["small/eins"]
	at := time.Time{}
	if again != nil {
		at = again.at
	}
	s.mu.Unlock()
	if again != rp {
		t.Fatal("a reused render was not kept in the cache")
	}
	if !at.After(staleAt) {
		t.Fatalf("reused render kept its stale timestamp: %v", at)
	}
	if rec := fetchImage(t, s, path); rec.Code != http.StatusOK {
		t.Fatalf("download after reuse: %d %s", rec.Code, rec.Body)
	}
}
