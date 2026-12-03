package paperboy

import (
	"sort"
	"strconv"
	"time"
)

// batteryDay is the daily average of the hourly samples. The device editor
// draws a year of them after the hourly month (issue #558).
type batteryDay struct {
	Day     string   `json:"day"`               // local date, e.g. "2026-12-03"
	Percent *float64 `json:"percent,omitempty"` // mean state of charge, if the gauge reports one
	Volts   string   `json:"volts,omitempty"`   // mean cell voltage
}

// dailyRetention is how far the daily archive reaches back.
const dailyRetention = 365 * 24 * time.Hour

// condenseBatteryDays folds the hourly samples into one average per local day
// and trims the archive to the last year. It runs before the hourly samples
// that left the month are dropped, so no day is lost.
func condenseBatteryDays(st *deviceState, now time.Time, loc *time.Location) {
	if loc == nil {
		loc = time.UTC
	}
	type accumulator struct {
		percentSum float64
		percentN   int
		voltsSum   float64
		voltsN     int
	}
	byDay := map[string]*accumulator{}
	var order []string
	for _, sample := range st.BatteryHistory {
		day := sample.Time.In(loc).Format("2006-01-02")
		acc := byDay[day]
		if acc == nil {
			acc = &accumulator{}
			byDay[day] = acc
			order = append(order, day)
		}
		if sample.Percent != nil {
			acc.percentSum += *sample.Percent
			acc.percentN++
		}
		if volts, ok := parseVoltage(sample.Volts); ok {
			acc.voltsSum += volts
			acc.voltsN++
		}
	}
	index := make(map[string]int, len(st.BatteryDays))
	for i := range st.BatteryDays {
		index[st.BatteryDays[i].Day] = i
	}
	today := now.In(loc).Format("2006-01-02")
	for _, day := range order {
		// A finished day keeps the average it had. Only the current day follows
		// its new samples; an old entry would lose the samples the trim drops.
		if _, ok := index[day]; ok && day != today {
			continue
		}
		acc := byDay[day]
		entry := batteryDay{Day: day}
		if acc.percentN > 0 {
			mean := acc.percentSum / float64(acc.percentN)
			entry.Percent = &mean
		}
		if acc.voltsN > 0 {
			entry.Volts = strconv.FormatFloat(acc.voltsSum/float64(acc.voltsN), 'f', 2, 64)
		}
		if i, ok := index[day]; ok {
			st.BatteryDays[i] = entry
			continue
		}
		st.BatteryDays = append(st.BatteryDays, entry)
		index[day] = len(st.BatteryDays) - 1
	}
	sort.Slice(st.BatteryDays, func(i, j int) bool { return st.BatteryDays[i].Day < st.BatteryDays[j].Day })
	cutoff := now.In(loc).Add(-dailyRetention).Format("2006-01-02")
	first := 0
	for first < len(st.BatteryDays) && st.BatteryDays[first].Day < cutoff {
		first++
	}
	if first > 0 {
		st.BatteryDays = append([]batteryDay(nil), st.BatteryDays[first:]...)
	}
}
