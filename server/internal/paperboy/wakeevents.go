package paperboy

import "time"

// wakeEvent is one sync in the wake stream of a device (ADR 0288). At is the
// moment Paperboy handled the sync, Reason the input that caused it. SleepMS
// is the gap to the previous sync and stays 0 for a resync inside the listen
// window or for the first event. AwakeMS is the awake time of the phase that
// started with this event; ESPHome and older firmware send none.
type wakeEvent struct {
	At      time.Time `json:"at"`
	Reason  string    `json:"reason,omitempty"`
	SleepMS int64     `json:"sleep_ms,omitempty"`
	AwakeMS int64     `json:"awake_ms,omitempty"`
	// PrevAwakeMS is the awake time a sync reports for the phase that ended
	// before it. The reader attaches it to that phase's start event.
	PrevAwakeMS int64  `json:"prev_awake_ms,omitempty"`
	Page        string `json:"page,omitempty"`
	Kind        string `json:"kind,omitempty"` // page, notice, battery or expose
	Redraw      bool   `json:"redraw,omitempty"`
	RefreshS    int    `json:"refresh_s,omitempty"`    // refresh_s sent in this sync
	TimerSource string `json:"timer_source,omitempty"` // floor, ceiling, plan_edge, plugin_hint or notice

	// The battery reading of this sync, so a phase's consumption is the
	// difference between two wake rows (issue #1028). Old rows lack it.
	BatteryVolts    string   `json:"battery_volts,omitempty"`
	BatteryPercent  *float64 `json:"battery_percent,omitempty"`
	BatteryMAH      *float64 `json:"battery_mah,omitempty"`
	BatteryMA       *float64 `json:"battery_ma,omitempty"`
	BatteryCharging *bool    `json:"battery_charging,omitempty"`

	// The trigger page that decided this sync and its conditions (issue #1040).
	Trigger     string `json:"trigger,omitempty"`
	TriggerWhen string `json:"trigger_when,omitempty"`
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
	// wakeResyncGapMS is the gap below which a sync is a resync inside the
	// listen window, not a wake from sleep. The awake time of a phase belongs
	// to the wake that started it, so a resync must not take it.
	wakeResyncGapMS = 2000
	// maxAwakeMS bounds an awake time the firmware reports. A longer phase is
	// a clock fault, and a bad value never fails the sync (ADR 0134).
	maxAwakeMS = 24 * 60 * 60 * 1000
)

// normalizeWakeEvent clamps the sleep and carries a valid awake time of the
// previous phase into PrevAwakeMS. awakeMS comes from the firmware and
// describes the phase that ended before this wake.
func normalizeWakeEvent(event wakeEvent, awakeMS int64) wakeEvent {
	if event.SleepMS < 0 {
		event.SleepMS = 0
	}
	event.PrevAwakeMS = 0
	if awakeMS < 0 || awakeMS > maxAwakeMS {
		awakeMS = 0
	}
	if awakeMS > 0 && event.SleepMS >= wakeResyncGapMS {
		event.PrevAwakeMS = awakeMS
	}
	return event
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
