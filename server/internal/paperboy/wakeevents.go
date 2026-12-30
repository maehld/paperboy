package paperboy

import "time"

// wakeEvent is one sync in the bounded wake ring of a device (issue #995).
// At is the moment Paperboy handled the sync, Reason the input that caused it.
// SleepMS is the gap to the previous sync and stays 0 for a resync inside the
// listen window or for the first event. AwakeMS is the awake time the firmware
// measured for the phase that started with this event; older firmware sends none.
type wakeEvent struct {
	At          time.Time `json:"at"`
	Reason      string    `json:"reason,omitempty"`
	SleepMS     int64     `json:"sleep_ms,omitempty"`
	AwakeMS     int64     `json:"awake_ms,omitempty"`
	Page        string    `json:"page,omitempty"`
	Kind        string    `json:"kind,omitempty"` // page, notice, battery or expose
	Redraw      bool      `json:"redraw,omitempty"`
	RefreshS    int       `json:"refresh_s,omitempty"`    // refresh_s sent in this sync
	TimerSource string    `json:"timer_source,omitempty"` // floor, ceiling, plan_edge, plugin_hint or notice
}

// Timer sources of a sync answer. The refresh value is the smallest of the
// plan ceiling, a plan edge and a plugin hint, but never below the floor.
const (
	timerSourceFloor   = "floor"
	timerSourceCeiling = "ceiling"
	timerSourceEdge    = "plan_edge"
	timerSourceHint    = "plugin_hint"
	timerSourceNotice  = "notice"
)

const (
	// wakeEventLimit bounds the ring per device (issue #995). 600 events hold
	// about 50 hours at a five-minute plan and about 12 days at thirty minutes.
	wakeEventLimit = 600
	// wakeResyncGapMS is the gap below which a sync is a resync inside the
	// listen window, not a wake from sleep. The awake time of a phase belongs
	// to the wake that started it, so a resync must not take it.
	wakeResyncGapMS = 2000
	// maxAwakeMS bounds an awake time the firmware reports. A longer phase is
	// a clock fault, and a bad value never fails the sync (ADR 0134).
	maxAwakeMS = 24 * 60 * 60 * 1000
)

// recordWakeEvent appends one sync to the ring and keeps the newest
// wakeEventLimit. awakeMS comes from the firmware and describes the phase that
// ended before this wake: it is written to the event that started that phase.
func recordWakeEvent(st *deviceState, event wakeEvent, awakeMS int64) {
	if event.SleepMS < 0 {
		event.SleepMS = 0
	}
	if awakeMS < 0 || awakeMS > maxAwakeMS {
		awakeMS = 0
	}
	if awakeMS > 0 && event.SleepMS >= wakeResyncGapMS {
		attachAwake(st.WakeEvents, awakeMS)
	}
	st.WakeEvents = append(st.WakeEvents, event)
	if over := len(st.WakeEvents) - wakeEventLimit; over > 0 {
		copy(st.WakeEvents, st.WakeEvents[over:])
		st.WakeEvents = st.WakeEvents[:wakeEventLimit]
	}
}

// attachAwake writes the measured awake time to the event that started the
// phase that ended with the last sleep. Trailing resyncs carry no sleep of
// their own, so the search walks back to the last event that woke from sleep.
func attachAwake(events []wakeEvent, awakeMS int64) {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].SleepMS >= wakeResyncGapMS {
			events[i].AwakeMS = awakeMS
			return
		}
	}
}
