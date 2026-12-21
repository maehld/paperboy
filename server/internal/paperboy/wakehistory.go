package paperboy

import (
	"sort"
	"time"
)

// wakeDay is one day of device activity: the syncs, the redraws and the reasons
// the device woke (issue #558). The device editor shows a month of them.
type wakeDay struct {
	Day     string         `json:"day"` // local date, e.g. "2026-12-03"
	Wakes   int            `json:"wakes"`
	Redraws int            `json:"redraws,omitempty"`
	Reasons map[string]int `json:"reasons,omitempty"`
}

// wakeMonth is the condensed activity of one month after its days left the
// month window.
type wakeMonth struct {
	Month   string         `json:"month"` // local month, e.g. "2026-11"
	Wakes   int            `json:"wakes"`
	Redraws int            `json:"redraws,omitempty"`
	Reasons map[string]int `json:"reasons,omitempty"`
}

// wakeReasons lists the reasons the firmware sends, in the order the device
// editor names them (ADR 0064).
var wakeReasons = []string{"timer", "button", "touch", "motion", "powercycle", "expose", "action", "menu", "result", "other"}

const (
	// wakeDayRetention is how many days stay at daily resolution.
	wakeDayRetention = 30
	// wakeMonthRetention is how many months the condensed year keeps.
	wakeMonthRetention = 12
)

// recordWake folds one sync into the daily activity and condenses days older
// than the window into their month. A redraw is a sync whose served page hash
// differs from the hash the device reported.
func recordWake(st *deviceState, reason string, redraw bool, now time.Time, loc *time.Location) {
	if loc == nil {
		loc = time.UTC
	}
	if !knownWakeReason(reason) || reason == "" {
		reason = "other"
	}
	day := now.In(loc).Format("2006-01-02")
	index := -1
	for i := range st.WakeDays {
		if st.WakeDays[i].Day == day {
			index = i
			break
		}
	}
	if index < 0 {
		st.WakeDays = append(st.WakeDays, wakeDay{Day: day, Reasons: map[string]int{}})
		index = len(st.WakeDays) - 1
		sort.Slice(st.WakeDays, func(i, j int) bool { return st.WakeDays[i].Day < st.WakeDays[j].Day })
		for i := range st.WakeDays {
			if st.WakeDays[i].Day == day {
				index = i
				break
			}
		}
	}
	entry := &st.WakeDays[index]
	entry.Wakes++
	if redraw {
		entry.Redraws++
	}
	if entry.Reasons == nil {
		entry.Reasons = map[string]int{}
	}
	entry.Reasons[reason]++

	cutoff := now.In(loc).AddDate(0, 0, -(wakeDayRetention - 1)).Format("2006-01-02")
	for len(st.WakeDays) > 0 && st.WakeDays[0].Day < cutoff {
		foldWakeDay(st, st.WakeDays[0])
		st.WakeDays = st.WakeDays[1:]
	}
	monthCutoff := now.In(loc).AddDate(-1, 0, 0).Format("2006-01")
	first := 0
	for first < len(st.WakeMonths) && st.WakeMonths[first].Month < monthCutoff {
		first++
	}
	if first > 0 {
		st.WakeMonths = append([]wakeMonth(nil), st.WakeMonths[first:]...)
	}
	if len(st.WakeMonths) > wakeMonthRetention {
		st.WakeMonths = append([]wakeMonth(nil), st.WakeMonths[len(st.WakeMonths)-wakeMonthRetention:]...)
	}
}

// foldWakeDay adds one day to its monthly bucket.
func foldWakeDay(st *deviceState, day wakeDay) {
	month := day.Day
	if len(month) > 7 {
		month = month[:7]
	}
	index := -1
	for i := range st.WakeMonths {
		if st.WakeMonths[i].Month == month {
			index = i
			break
		}
	}
	if index < 0 {
		st.WakeMonths = append(st.WakeMonths, wakeMonth{Month: month, Reasons: map[string]int{}})
		index = len(st.WakeMonths) - 1
		sort.Slice(st.WakeMonths, func(i, j int) bool { return st.WakeMonths[i].Month < st.WakeMonths[j].Month })
		for i := range st.WakeMonths {
			if st.WakeMonths[i].Month == month {
				index = i
				break
			}
		}
	}
	entry := &st.WakeMonths[index]
	entry.Wakes += day.Wakes
	entry.Redraws += day.Redraws
	if entry.Reasons == nil {
		entry.Reasons = map[string]int{}
	}
	for reason, count := range day.Reasons {
		entry.Reasons[reason] += count
	}
}
