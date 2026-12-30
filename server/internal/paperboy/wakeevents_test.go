package paperboy

import (
	"testing"
	"time"
)

// TestWakeEventRingIsBounded checks that the ring keeps the newest events and
// does not grow with every sync (issue #995).
func TestWakeEventRingIsBounded(t *testing.T) {
	st := &deviceState{}
	start := time.Date(2026, time.December, 30, 8, 0, 0, 0, time.UTC)
	for i := 0; i < wakeEventLimit+25; i++ {
		recordWakeEvent(st, wakeEvent{At: start.Add(time.Duration(i) * time.Minute), Reason: "timer",
			SleepMS: 60000}, 0)
	}
	if len(st.WakeEvents) != wakeEventLimit {
		t.Fatalf("%d events, want %d", len(st.WakeEvents), wakeEventLimit)
	}
	if got := st.WakeEvents[0].At; !got.Equal(start.Add(25 * time.Minute)) {
		t.Fatalf("oldest event %s, want %s", got, start.Add(25*time.Minute))
	}
	if got := st.WakeEvents[len(st.WakeEvents)-1].At; !got.Equal(start.Add(time.Duration(wakeEventLimit+24) * time.Minute)) {
		t.Fatalf("newest event %s", got)
	}
}

// TestAwakeTimeBelongsToThePhaseStart checks that a resync inside the listen
// window takes no awake time and that the phase start gets it (issue #995).
func TestAwakeTimeBelongsToThePhaseStart(t *testing.T) {
	st := &deviceState{}
	earlier := wakeEvent{At: time.Unix(100, 0), Reason: "timer", SleepMS: 300000}
	resync := wakeEvent{At: time.Unix(100, 0).Add(300 * time.Millisecond), Reason: "button", SleepMS: 300}
	recordWakeEvent(st, earlier, 0)
	recordWakeEvent(st, resync, 9000)
	if st.WakeEvents[0].AwakeMS != 0 || st.WakeEvents[1].AwakeMS != 0 {
		t.Fatalf("a resync took the awake time: %+v", st.WakeEvents)
	}
	recordWakeEvent(st, wakeEvent{At: time.Unix(1600, 0), Reason: "timer", SleepMS: 300000}, 12000)
	if got := st.WakeEvents[0].AwakeMS; got != 12000 {
		t.Fatalf("phase start awake %d ms, want 12000", got)
	}
	if st.WakeEvents[1].AwakeMS != 0 {
		t.Fatalf("the resync got an awake time: %+v", st.WakeEvents[1])
	}
	// An implausible awake time must not fail the sync; it is dropped.
	recordWakeEvent(st, wakeEvent{At: time.Unix(2200, 0), Reason: "timer", SleepMS: 300000}, maxAwakeMS+1)
	if st.WakeEvents[2].AwakeMS != 0 {
		t.Fatalf("an implausible awake time was stored: %+v", st.WakeEvents[2])
	}
}

// TestWakeRingRecordsSleepAndAwake drives two syncs through the device API, so
// the ring keeps the real gap and the awake time the firmware reports.
func TestWakeRingRecordsSleepAndAwake(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)

	*now = now.Add(5 * time.Minute)
	dev.req.AwakeMS = 9000
	displayPage(t, s, dev)

	*now = now.Add(5 * time.Minute)
	dev.req.AwakeMS = 12000
	displayPage(t, s, dev)

	st := s.state["AABBCCDDEE01"]
	if len(st.WakeEvents) != 3 {
		t.Fatalf("%d events, want 3: %+v", len(st.WakeEvents), st.WakeEvents)
	}
	if got := st.WakeEvents[1].SleepMS; got != int64((5 * time.Minute).Milliseconds()) {
		t.Fatalf("second sleep %d ms", got)
	}
	if got := st.WakeEvents[1].AwakeMS; got != 12000 {
		t.Fatalf("second awake %d ms, want 12000", got)
	}
	if st.WakeEvents[2].AwakeMS != 0 {
		t.Fatalf("the newest event took the awake time: %+v", st.WakeEvents[2])
	}
	if st.WakeEvents[2].Reason != "timer" || st.WakeEvents[2].Kind == "" {
		t.Fatalf("newest event: %+v", st.WakeEvents[2])
	}
	// A virtual display never enters the ring (ADR 0091).
	before := len(st.WakeEvents)
	cfg := s.config()
	s.serveSync(cfg, &cfg.Devices[0], st, &syncRequest{Reason: "timer"}, *now,
		syncOptions{virtual: true, generation: st.Generation, clientIP: "127.0.0.1"})
	if len(st.WakeEvents) != before {
		t.Fatalf("a virtual sync entered the wake ring")
	}
}

// TestWakeEventsAreDetachedByClone checks that a reader can keep the ring after
// the state lock is released (issue #837).
func TestWakeEventsAreDetachedByClone(t *testing.T) {
	st := &deviceState{WakeEvents: []wakeEvent{{At: time.Unix(1, 0), Reason: "timer"}}}
	clone := st.clone()
	clone.WakeEvents[0].Reason = "button"
	if st.WakeEvents[0].Reason != "timer" {
		t.Fatalf("the clone shares the ring: %+v", st.WakeEvents)
	}
}
