package paperboy

import (
	"testing"
	"time"
)

// TestNormalizeWakeEvent checks the sleep clamp and the awake time that belongs
// to the previous phase (ADR 0282, ADR 0288).
func TestNormalizeWakeEvent(t *testing.T) {
	base := wakeEvent{At: time.Unix(100, 0), Reason: "timer", SleepMS: 300000}
	event := normalizeWakeEvent(base, 12000)
	if event.PrevAwakeMS != 12000 {
		t.Fatalf("prev awake = %d, want 12000", event.PrevAwakeMS)
	}
	resync := normalizeWakeEvent(wakeEvent{At: base.At, Reason: "button", SleepMS: 300}, 9000)
	if resync.PrevAwakeMS != 0 {
		t.Fatalf("a resync took the awake time: %+v", resync)
	}
	if resync.SleepMS != 300 {
		t.Fatalf("resync sleep = %d", resync.SleepMS)
	}
	bad := normalizeWakeEvent(base, maxAwakeMS+1)
	if bad.PrevAwakeMS != 0 {
		t.Fatalf("an implausible awake time was kept: %+v", bad)
	}
	negative := normalizeWakeEvent(wakeEvent{At: base.At, SleepMS: -5}, 0)
	if negative.SleepMS != 0 {
		t.Fatalf("negative sleep was kept: %+v", negative)
	}
}

// TestAttachAwakeWalksBackToPhaseStart checks that resyncs carry no sleep and
// the phase start gets the measured awake time.
func TestAttachAwakeWalksBackToPhaseStart(t *testing.T) {
	events := []wakeEvent{
		{At: time.Unix(100, 0), SleepMS: 300000},
		{At: time.Unix(100, 0).Add(300 * time.Millisecond), SleepMS: 300},
	}
	attachAwake(events, 12000)
	if events[0].AwakeMS != 12000 || events[1].AwakeMS != 0 {
		t.Fatalf("awake attachment: %+v", events)
	}
}

// TestWakeEventStoreAndReaderAttachAwake drives three syncs through the device
// API and reads the store back (issue #1013).
func TestWakeEventStoreAndReaderAttachAwake(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev)

	*now = now.Add(5 * time.Minute)
	dev.req.AwakeMS = 9000
	displayPage(t, s, dev)

	*now = now.Add(5 * time.Minute)
	dev.req.AwakeMS = 12000
	displayPage(t, s, dev)

	events := s.readWakeEvents("AABBCCDDEE01")
	if len(events) != 3 {
		t.Fatalf("%d events, want 3: %+v", len(events), events)
	}
	if got := events[1].SleepMS; got != int64((5 * time.Minute).Milliseconds()) {
		t.Fatalf("second sleep %d ms", got)
	}
	if got := events[1].AwakeMS; got != 12000 {
		t.Fatalf("second awake %d ms, want 12000", got)
	}
	if events[2].AwakeMS != 0 {
		t.Fatalf("the newest event took the awake time: %+v", events[2])
	}
	if events[2].Reason != "timer" || events[2].Kind == "" || events[2].TimerSource == "" {
		t.Fatalf("newest event: %+v", events[2])
	}
}
