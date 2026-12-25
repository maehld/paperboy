package paperboy

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// queueForDevice posts one queued page and fails the test on a refusal.
func queueForDevice(t *testing.T, s *Server, id, page string) {
	t.Helper()
	rec := request(t, s, http.MethodPost, "/api/devices/"+id+"/queue?page="+page, nil, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/devices/"+id {
		t.Fatalf("queue %s: %d %q", page, rec.Code, rec.Header().Get("Location"))
	}
}

// TestQueuedPageOnNextSync checks the whole path: the operator queues a page,
// the next sync shows it once and the sync after that returns to the plan
// (ADR 0214).
func TestQueuedPageOnNextSync(t *testing.T) {
	logs := captureLog(t)
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/eins/") {
		t.Fatalf("first page: %q", got)
	}

	queueForDevice(t, s, "test", "vier")
	s.mu.Lock()
	queued := s.state[s.config().Devices[0].stateKey()].PendingPage
	s.mu.Unlock()
	if want := now.Add(queuedPageLifetime); queued == nil || queued.Name != "vier" || !queued.Until.Equal(want) {
		t.Fatalf("the request must name the page and last one hour: %+v", queued)
	}

	*now = now.Add(5 * time.Minute)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/vier/") {
		t.Fatalf("the next sync must show the queued page: %q", got)
	}
	s.mu.Lock()
	st := s.state[s.config().Devices[0].stateKey()]
	left, cursor := st.PendingPage, st.PageName
	s.mu.Unlock()
	if left != nil {
		t.Fatalf("the request is one-shot: %+v", left)
	}
	// The queued page is not the cursor: the cycle step advanced the rotation
	// to zwei, and the overlay did not move it.
	if cursor != "zwei" {
		t.Fatalf("the cursor must keep the rotation: %q", cursor)
	}
	if !strings.Contains(logs(), "queued page shown") {
		t.Fatalf("the log must name the queued page: %s", logs())
	}

	// The rotation continues from its own position, not from the overlay.
	*now = now.Add(5 * time.Minute)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/drei/") {
		t.Fatalf("the rotation must continue after the queued page: %q", got)
	}
}

// TestQueuedPageAppliesAfterCycle checks that a timed cycle advances first and
// the queued page applies after that step. Queueing the page the device shows
// tells the two orders apart.
func TestQueuedPageAppliesAfterCycle(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev) // eins
	queueForDevice(t, s, "test", "eins")
	*now = now.Add(5 * time.Minute)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/eins/") {
		t.Fatalf("the queue must apply after the cycle step: %q", got)
	}
}

// TestQueuedPageLosesToTrigger checks that a trigger that decides the page
// discards the queued page and names why (ADR 0214).
func TestQueuedPageLosesToTrigger(t *testing.T) {
	logs := captureLog(t)
	s, now := planServer(t, testPlan)
	withTriggerValue(t, s, "low")
	dev := planDevice(t, s)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/alarm/") {
		t.Fatalf("trigger page: %q", got)
	}
	queueForDevice(t, s, "test", "zwei")
	*now = now.Add(time.Minute)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/alarm/") {
		t.Fatalf("the trigger must win: %q", got)
	}
	s.mu.Lock()
	left := s.state[s.config().Devices[0].stateKey()].PendingPage
	s.mu.Unlock()
	if left != nil {
		t.Fatalf("a trigger must discard the request: %+v", left)
	}
	if !strings.Contains(logs(), "queued page dropped") || !strings.Contains(logs(), "reason=trigger") {
		t.Fatalf("the log must name the trigger: %s", logs())
	}
}

// TestPageButtonCancelsQueuedPage checks that a page-changing button cancels
// the request (ADR 0214).
func TestPageButtonCancelsQueuedPage(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev) // eins
	queueForDevice(t, s, "test", "drei")
	if got := pagePath(press(t, s, dev, buttonNext)); !strings.Contains(got, "/zwei/") {
		t.Fatalf("the button pages as usual: %q", got)
	}
	s.mu.Lock()
	left := s.state[s.config().Devices[0].stateKey()].PendingPage
	s.mu.Unlock()
	if left != nil {
		t.Fatalf("a page button must cancel the request: %+v", left)
	}
}

// TestQueuedPageLeftTheRotation checks that a page outside the effective
// rotation again is resolved by the refresh mode (ADR 0214).
func TestQueuedPageLeftTheRotation(t *testing.T) {
	logs := captureLog(t)
	const windowPlan = `
windows:
  day: { from: "07:00", to: "08:30" }
pages:
  - { page: eins, visible: day }
  - zwei
on_refresh: current
`
	s, now := planServer(t, windowPlan)
	dev := planDevice(t, s)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/eins/") {
		t.Fatalf("first page: %q", got)
	}
	queueForDevice(t, s, "test", "eins")
	// The page leaves the rotation at 08:30, before the request expires.
	*now = time.Date(2026, time.October, 21, 8, 35, 0, 0, time.UTC)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/zwei/") {
		t.Fatalf("on_refresh must resolve the page that left: %q", got)
	}
	if !strings.Contains(logs(), "queued page left the rotation") {
		t.Fatalf("the log must name the page that left: %s", logs())
	}
}

// TestQueuedPageExpires checks that a request the device did not collect is
// dropped instead of showing a page hours later (ADR 0214).
func TestQueuedPageExpires(t *testing.T) {
	logs := captureLog(t)
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev) // eins
	queueForDevice(t, s, "test", "drei")
	s.mu.Lock()
	st := s.state[s.config().Devices[0].stateKey()]
	st.PendingPage.Until = now.Add(-time.Second)
	s.mu.Unlock()
	*now = now.Add(5 * time.Minute)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/zwei/") {
		t.Fatalf("an expired request must not show: %q", got)
	}
	s.mu.Lock()
	left := st.PendingPage
	s.mu.Unlock()
	if left != nil {
		t.Fatalf("the expired request must be gone: %+v", left)
	}
	if !strings.Contains(logs(), "queued page expired") {
		t.Fatalf("the log must name the expiry: %s", logs())
	}
}

// TestQueuedPageRefused checks that only a page of the rotation that fits the
// display type can be queued (ADR 0214).
func TestQueuedPageRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   string
		page string
		plan string
		want string
	}{
		{"not in the plan", "test", "quatsch", "", refusePage},
		{"other kind", "test", "textseite", "pages: [eins, textseite]", refusePage},
		{"unknown device", "nope", "eins", "", refuseUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := tc.plan
			if plan == "" {
				plan = testPlan
			}
			s, _ := planServer(t, plan)
			rec := request(t, s, http.MethodPost, "/api/devices/"+tc.id+"/queue?page="+tc.page, nil, nil)
			loc := rec.Header().Get("Location")
			if rec.Code != http.StatusSeeOther || !strings.Contains(loc, "queue-refused="+tc.want) {
				t.Fatalf("refusal: %d %q, want %s", rec.Code, loc, tc.want)
			}
			for _, st := range s.state {
				if st.PendingPage != nil {
					t.Fatalf("a refused request must not queue: %+v", st.PendingPage)
				}
			}
		})
	}
}

// TestQueuePickerMarksTheServedPage checks that the picker marks the page the
// device shows, not the cursor the queued overlay left behind (ADR 0214).
func TestQueuePickerMarksTheServedPage(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev) // eins
	queueForDevice(t, s, "test", "vier")
	*now = now.Add(5 * time.Minute)
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/vier/") {
		t.Fatalf("queued page: %q", got)
	}
	s.mu.Lock()
	cursor := s.state[s.config().Devices[0].stateKey()].PageName
	s.mu.Unlock()
	if cursor != "zwei" {
		t.Fatalf("the cursor must keep the rotation: %q", cursor)
	}
	p := s.queuePickerOf(context.Background(), s.config(), "test")
	if p == nil || p.Current != "vier" {
		t.Fatalf("the picker must mark the served page: %+v", p)
	}
	if p.Default == "vier" {
		t.Fatal("the picker must not preselect the page the device shows")
	}
}

// TestDeviceEditorQueuesPage checks the card and the picker: the row, the two
// commands, the link row, the dialog and the clear action (ADR 0214).
func TestDeviceEditorQueuesPage(t *testing.T) {
	s, _ := planServer(t, testPlan)
	s.warmExposePreviews(context.Background())
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	queueForDevice(t, s, "test", "zwei")

	body := request(t, s, http.MethodGet, "/ui/devices/test", nil, nil).Body.String()
	for _, want := range []string{
		`<dt>Next page</dt>`, "zwei", "next sync", ">Next page…<", "data-queue",
		`action="/api/devices/test/queue"`, `id="queue"`, "Clear queued page",
		`src="/ui/previews/small/eins"`, `src="/ui/previews/small/zwei"`,
		"Plan preview", "Virtual display", "showing",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the editor lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `src="/api/preview/small/`) {
		t.Fatalf("the queue dialog must use saved previews, not live previews:\n%s", body)
	}

	rec := request(t, s, http.MethodPost, "/api/devices/test/queue/clear", nil, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/devices/test" {
		t.Fatalf("clear: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	s.mu.Lock()
	left := s.state[s.config().Devices[0].stateKey()].PendingPage
	s.mu.Unlock()
	if left != nil {
		t.Fatalf("clear must remove the request: %+v", left)
	}
	body = request(t, s, http.MethodGet, "/ui/devices/test", nil, nil).Body.String()
	if strings.Contains(body, "<dt>Next page</dt>") || strings.Contains(body, "Clear queued page") {
		t.Fatalf("the card must forget the cleared page:\n%s", body)
	}
}

// TestQueuedPageTextDisplay checks that a text display consumes the request at
// its next sync, not at its text poll (ADR 0214).
func TestQueuedPageTextDisplay(t *testing.T) {
	s, now := textServer(t, textPlan)
	dev := planDevice(t, s)
	out := displayPage(t, s, dev)
	if lines := strings.Join(anyStrings(out["text"].(map[string]any)["lines"]), "|"); !strings.Contains(lines, "Eins") {
		t.Fatalf("first text page: %s", lines)
	}
	queueForDevice(t, s, "lcd", "zwei")

	// The poll reads the page the cursor holds; only a sync consumes the
	// request.
	if rec := pollText(t, s, dev.key, ""); !strings.Contains(rec.Body.String(), "Eins") {
		t.Fatalf("the poll must not show the queued page: %s", rec.Body)
	}
	s.mu.Lock()
	left := s.state[s.config().Devices[0].stateKey()].PendingPage
	s.mu.Unlock()
	if left == nil {
		t.Fatal("the poll must not consume the request")
	}

	*now = now.Add(time.Second)
	out = displayPage(t, s, dev)
	if lines := strings.Join(anyStrings(out["text"].(map[string]any)["lines"]), "|"); !strings.Contains(lines, "Zwei") {
		t.Fatalf("the sync must show the queued text page: %s", lines)
	}
	s.mu.Lock()
	left = s.state[s.config().Devices[0].stateKey()].PendingPage
	s.mu.Unlock()
	if left != nil {
		t.Fatalf("the sync must consume the request: %+v", left)
	}
}
