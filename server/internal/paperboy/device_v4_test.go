package paperboy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// sendEvents posts a sync body with the given events and reason.
func sendEvents(t *testing.T, s *Server, dev *testDevice, reason string, events ...syncEvent) map[string]any {
	t.Helper()
	body := syncRequest{Reason: reason, Shown: dev.req.Shown, Events: events, Session: dev.req.Session,
		Firmware: dev.req.Firmware, Hardware: dev.req.Hardware, Family: dev.req.Family}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := syncRaw(t, s, dev.key, string(data))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("sync: %d %s", rec.Code, rec.Body)
	}
	// A stale session answers without an image; keep the last shown hash.
	if img, ok := out["image"].(map[string]any); ok {
		dev.req.Shown = img["hash"].(string)
	}
	return out
}

func TestSyncEventIDsAreDeduplicated(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	out := displayPage(t, s, dev)
	if !strings.Contains(pagePath(out), "/eins/") {
		t.Fatalf("first page: %q", pagePath(out))
	}
	next := syncEvent{ID: 1, Type: "button", Button: buttonNext}
	// A retried sync carries the same ID and must not page again.
	sendEvents(t, s, dev, "button", next)
	if st := s.state["AABBCCDDEE01"]; st.Page != 1 || st.LastEventID != 1 {
		t.Fatalf("first press: %+v", st)
	}
	sendEvents(t, s, dev, "button", next)
	if st := s.state["AABBCCDDEE01"]; st.Page != 1 {
		t.Fatalf("a repeated event moved the page: %+v", st)
	}
	// A retry may also bundle the event with the next one.
	out = sendEvents(t, s, dev, "button", next, syncEvent{ID: 2, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 2 || st.LastEventID != 2 {
		t.Fatalf("second press: %+v", st)
	}
	if out["wake"] != nil {
		t.Fatalf("no menu open, no wake: %v", out["wake"])
	}
	// An event without an ID is applied as before.
	sendEvents(t, s, dev, "button", syncEvent{Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 3 {
		t.Fatalf("legacy event: %+v", st)
	}
	// A power cycle restarts the firmware's counter, so the server forgets the
	// last ID and accepts a small one again.
	sendEvents(t, s, dev, "powercycle", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 0 || st.LastEventID != 1 {
		t.Fatalf("after a power cycle: %+v", st)
	}
	// A retry of the powercycle request carries the stored ID. It must not
	// reset the counter again and page a second time.
	sendEvents(t, s, dev, "powercycle", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 0 || st.LastEventID != 1 {
		t.Fatalf("a repeated powercycle event moved the page: %+v", st)
	}
}

// TestSyncRecoversFromARestartedEventCounter covers a device that loses power
// while its powercycle sync is lost, e.g. because it booted without Wi-Fi or a
// touch named the wake. Its IDs start below the stored high-water mark again,
// and the server must apply them instead of dropping all input (issue #666).
func TestSyncRecoversFromARestartedEventCounter(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	for id := int64(1); id <= 3; id++ {
		sendEvents(t, s, dev, "button", syncEvent{ID: id, Type: "button", Button: buttonNext})
	}
	if st := s.state["AABBCCDDEE01"]; st.Page != 3 || st.LastEventID != 3 {
		t.Fatalf("before the restart: %+v", st)
	}
	// A retry of the applied request carries the stored ID and stays a repeat.
	sendEvents(t, s, dev, "button", syncEvent{ID: 3, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 3 || st.LastEventID != 3 {
		t.Fatalf("a repeated event moved the page: %+v", st)
	}
	// The restarted counter sends ID 1 with a reason that is not powercycle.
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 0 || st.LastEventID != 1 {
		t.Fatalf("after the restarted counter: %+v", st)
	}
	// The counter continues from there.
	sendEvents(t, s, dev, "button", syncEvent{ID: 2, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 1 || st.LastEventID != 2 {
		t.Fatalf("after the restarted counter: %+v", st)
	}
}

// TestSyncKeepsARepeatWhoseIDEqualsTheStoredOne pins the one event a restarted
// counter can lose: its highest ID equals the stored one, so the server cannot
// tell it from a retry. The following event recovers.
func TestSyncKeepsARepeatWhoseIDEqualsTheStoredOne(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 1 || st.LastEventID != 1 {
		t.Fatalf("first session: %+v", st)
	}
	// The restarted counter starts at the stored ID, so this is a repeat.
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 1 || st.LastEventID != 1 {
		t.Fatalf("the repeat moved the page: %+v", st)
	}
	// Its next event is above the stored ID and applies.
	sendEvents(t, s, dev, "button", syncEvent{ID: 2, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 2 || st.LastEventID != 2 {
		t.Fatalf("the next event did not recover: %+v", st)
	}
}

// TestSyncSessionResetsTheEventCounter covers a firmware that names its RTC
// run. A new run resets the counter even when the IDs look like repeats, a
// stale request from a lower run changes nothing, and the same run keeps the
// deduplication (ADR 0211).
func TestSyncSessionResetsTheEventCounter(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)

	// An older firmware sends no session: the fallback builds a high-water mark.
	for id := int64(1); id <= 3; id++ {
		sendEvents(t, s, dev, "button", syncEvent{ID: id, Type: "button", Button: buttonNext})
	}
	if st := s.state["AABBCCDDEE01"]; st.Page != 3 || st.LastEventID != 3 || st.EventSession != 0 {
		t.Fatalf("fallback: %+v", st)
	}

	// The first sync with a session starts the event IDs over, even when the
	// old state carries a higher mark.
	dev.req.Session = 111
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 0 || st.LastEventID != 1 || st.EventSession != 111 {
		t.Fatalf("first session: %+v", st)
	}
	for id := int64(2); id <= 3; id++ {
		sendEvents(t, s, dev, "button", syncEvent{ID: id, Type: "button", Button: buttonNext})
	}
	if st := s.state["AABBCCDDEE01"]; st.Page != 2 || st.LastEventID != 3 {
		t.Fatalf("same session: %+v", st)
	}

	// A late request from the same run carries a lower ID. The session proves
	// that this is no restart, so it must not reset or move the page.
	sendEvents(t, s, dev, "button", syncEvent{ID: 2, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 2 || st.LastEventID != 3 {
		t.Fatalf("a late retry moved the page: %+v", st)
	}

	// A new run resets the counter and pages from its first event.
	st := s.state["AABBCCDDEE01"]
	dev.req.Session = 222
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 3 || st.LastEventID != 1 || st.EventSession != 222 {
		t.Fatalf("new session: %+v", st)
	}

	// A late request from a run before the current one is stale: it must
	// neither reset the counter nor move the cursor.
	dev.req.Session = 111
	sendEvents(t, s, dev, "button", syncEvent{ID: 3, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 3 || st.LastEventID != 1 || st.EventSession != 222 {
		t.Fatalf("a stale session moved the page: %+v", st)
	}

	// An unseen lower run is stale as well: the counter only grows.
	dev.req.Session = 100
	sendEvents(t, s, dev, "button", syncEvent{ID: 4, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 3 || st.LastEventID != 1 || st.EventSession != 222 {
		t.Fatalf("an unseen old session moved the page: %+v", st)
	}

	// A stale request changes no telemetry and no firmware.
	st = s.state["AABBCCDDEE01"]
	st.Firmware, st.Hardware = "current", "sticky"
	dev.req.Session = 100
	dev.req.Firmware, dev.req.Hardware = "old", "oldhw"
	sendEvents(t, s, dev, "button", syncEvent{ID: 5, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 3 || st.LastEventID != 1 || st.EventSession != 222 ||
		st.Firmware != "current" || st.Hardware != "sticky" {
		t.Fatalf("a stale request changed the state: %+v", st)
	}

	// The current run continues.
	dev.req.Session = 222
	dev.req.Firmware, dev.req.Hardware = "0.4.0", "sticky"
	sendEvents(t, s, dev, "button", syncEvent{ID: 2, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 0 || st.LastEventID != 2 {
		t.Fatalf("after the stale requests: %+v", st)
	}
}

// TestSyncWithoutSessionKeepsTheSession covers a firmware whose NVS counter is
// unavailable: it sends no session, the server keeps the stored floor and
// falls back to the IDs. A recovered lower counter stays stale until the state
// is forgotten (ADR 0211).
func TestSyncWithoutSessionKeepsTheSession(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	dev.req.Session = 111
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 1 || st.EventSession != 111 {
		t.Fatalf("with a session: %+v", st)
	}
	dev.req.Session = 0
	sendEvents(t, s, dev, "button", syncEvent{ID: 2, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 2 || st.LastEventID != 2 || st.EventSession != 111 {
		t.Fatalf("fallback after a session: %+v", st)
	}
	dev.req.Session = 7
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 2 || st.LastEventID != 2 || st.EventSession != 111 {
		t.Fatalf("a lower recovered counter: %+v", st)
	}
}

// TestSyncStaleGenerationLeavesTheStateAlone covers a pairing that changed the
// state while a sync was in flight (ADR 0211).
func TestSyncStaleGenerationLeavesTheStateAlone(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	cfg := s.config()
	d := &cfg.Devices[0]
	st := s.state["AABBCCDDEE01"]
	st.Generation = 1
	req := syncRequest{Reason: "button", Hardware: "sticky", Firmware: "0.4.0", Family: firmwareFamilyIDF,
		Events: []syncEvent{{ID: 1, Type: "button", Button: buttonNext}}}
	resp := s.serveSync(cfg, d, st, &req, *now, syncOptions{generation: 0, clientIP: "127.0.0.1"})
	if resp.Image == nil || resp.Image.Hash != st.LastPageHash {
		t.Fatalf("a stale generation did not answer with the last page: %+v", resp.Image)
	}
	if st.Page != 0 || st.LastEventID != 0 || st.EventSession != 0 {
		t.Fatalf("a stale generation changed the state: %+v", st)
	}
}

// TestRegisterAfterPairingResetsTheEventSession covers a reflashed display:
// its NVS run counter is gone, and the server starts the runs over after the
// pairing (ADR 0211).
func TestRegisterAfterPairingResetsTheEventSession(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	dev.req.Session = 111
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.EventSession != 111 || st.LastEventID != 1 {
		t.Fatalf("before the pairing: %+v", st)
	}
	pair(t, s, planDeviceMAC)
	rec := register(t, s, `{"mac":"`+planDeviceMAC+`","hardware":"sticky","firmware":"0.4.0"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register after pairing: %d %s", rec.Code, rec.Body)
	}
	if st := s.state["AABBCCDDEE01"]; st.EventSession != 0 || st.LastEventID != 0 || st.SessionFloor != 111 {
		t.Fatalf("after the pairing: %+v", st)
	}
	// A late request from the old run stays at the floor and is stale.
	dev.req.Session = 111
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 1 || st.LastEventID != 0 || st.SessionFloor != 111 {
		t.Fatalf("a late old run after the pairing: %+v", st)
	}
	// The reflashed display starts below the floor and begins a new run.
	dev.req.Session = 1
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 2 || st.LastEventID != 1 || st.EventSession != 1 || st.SessionFloor != 0 {
		t.Fatalf("the reflashed run: %+v", st)
	}
}

// TestRegisterAfterPairingResetsAReusedSession covers a reflash whose fresh
// NVS counter starts at the same value as the old run. The session cannot
// order these runs, so the pairing itself resets the event high-water mark
// (ADR 0238).
func TestRegisterAfterPairingResetsAReusedSession(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	dev.req.Session = 111
	for id := int64(1); id <= 3; id++ {
		sendEvents(t, s, dev, "button", syncEvent{ID: id, Type: "button", Button: buttonNext})
	}
	if st := s.state["AABBCCDDEE01"]; st.Page != 3 || st.EventSession != 111 || st.LastEventID != 3 {
		t.Fatalf("before the pairing: %+v", st)
	}
	pair(t, s, planDeviceMAC)
	rec := register(t, s, `{"mac":"`+planDeviceMAC+`","hardware":"sticky","firmware":"0.4.0","session":111}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register after pairing: %d %s", rec.Code, rec.Body)
	}
	if st := s.state["AABBCCDDEE01"]; st.EventSession != 111 || st.LastEventID != 0 || st.SessionFloor != 0 {
		t.Fatalf("after the pairing: %+v", st)
	}
	sendEvents(t, s, dev, "button", syncEvent{ID: 1, Type: "button", Button: buttonNext})
	if st := s.state["AABBCCDDEE01"]; st.Page != 0 || st.LastEventID != 1 {
		t.Fatalf("the first event after the reflash did not apply: %+v", st)
	}
}

// TestLockDeviceSerializesOneState keeps a second request of one device states
// waiting for the first (ADR 0211).
func TestLockDeviceSerializesOneState(t *testing.T) {
	s, _ := planServer(t, testPlan)
	dev := planDevice(t, s)
	req := httptest.NewRequest(http.MethodPost, "/api/device/sync", nil)
	req.Header.Set("Authorization", "Bearer "+dev.key)
	unlock, _ := s.lockDevice(s.config(), req)
	done := make(chan struct{})
	go func() {
		u, _ := s.lockDevice(s.config(), req)
		u()
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("the second request did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the second request did not continue")
	}
	if len(s.deviceLocks) != 0 {
		t.Fatalf("the lock entry stayed: %d", len(s.deviceLocks))
	}
}

func TestSyncAcceptsMenuAndResultReasons(t *testing.T) {
	for _, reason := range []string{"menu", "result", "motion"} {
		if err := (&syncRequest{Reason: reason, Family: firmwareFamilyIDF}).validate(); err != nil {
			t.Fatalf("%s: %v", reason, err)
		}
	}
	if err := (&syncRequest{Reason: "wakeup", Family: firmwareFamilyIDF}).validate(); err == nil {
		t.Fatal("unknown reason accepted")
	}
	if err := (&syncRequest{Reason: "timer", Family: firmwareFamilyIDF, Events: []syncEvent{{ID: -1, Type: "button", Button: buttonNext}}}).validate(); err == nil {
		t.Fatal("negative event id accepted")
	}
	for _, direction := range []string{swipeLeft, swipeRight} {
		if err := (&syncRequest{Reason: "touch", Family: firmwareFamilyIDF, Swipes: []syncSwipe{{ID: 1, Direction: direction}}}).validate(); err != nil {
			t.Fatalf("swipe %s: %v", direction, err)
		}
	}
	if err := (&syncRequest{Reason: "touch", Family: firmwareFamilyIDF, Swipes: []syncSwipe{{ID: -1, Direction: swipeLeft}}}).validate(); err == nil {
		t.Fatal("negative swipe id accepted")
	}
	if err := (&syncRequest{Reason: "touch", Family: firmwareFamilyIDF, Swipes: []syncSwipe{{ID: 1, Direction: "up"}}}).validate(); err == nil {
		t.Fatal("unknown swipe direction accepted")
	}
}
