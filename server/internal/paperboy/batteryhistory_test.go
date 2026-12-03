package paperboy

import (
	"testing"
	"time"
)

func TestBatteryDaysAverage(t *testing.T) {
	day := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	first, second := 60.0, 50.0
	st := &deviceState{BatteryHistory: []batterySample{
		{Time: day.Add(-4 * time.Hour), Percent: &first, Volts: "3.90"},
		{Time: day.Add(4 * time.Hour), Percent: &second, Volts: "3.80"},
	}}
	condenseBatteryDays(st, day, time.UTC)
	if len(st.BatteryDays) != 1 {
		t.Fatalf("days: %+v", st.BatteryDays)
	}
	got := st.BatteryDays[0]
	if got.Day != "2026-12-03" || got.Percent == nil || *got.Percent != 55 || got.Volts != "3.85" {
		t.Fatalf("day: %+v", got)
	}
}

func TestBatteryDayKeepsItsAverage(t *testing.T) {
	day := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	first, second := 60.0, 50.0
	st := &deviceState{BatteryHistory: []batterySample{
		{Time: day.Add(-4 * time.Hour), Percent: &first},
		{Time: day.Add(4 * time.Hour), Percent: &second},
	}}
	condenseBatteryDays(st, day, time.UTC)
	// The next day trims one sample. The finished average must not follow it.
	st.BatteryHistory = st.BatteryHistory[1:]
	condenseBatteryDays(st, day.AddDate(0, 0, 1), time.UTC)
	if len(st.BatteryDays) != 1 || st.BatteryDays[0].Percent == nil || *st.BatteryDays[0].Percent != 55 {
		t.Fatalf("days: %+v", st.BatteryDays)
	}
}

func TestBatteryDaysKeepOneYear(t *testing.T) {
	now := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	percent := 50.0
	st := &deviceState{BatteryDays: []batteryDay{
		{Day: "2025-11-01", Percent: &percent},
		{Day: "2026-12-02", Percent: &percent},
	}}
	condenseBatteryDays(st, now, time.UTC)
	if len(st.BatteryDays) != 1 || st.BatteryDays[0].Day != "2026-12-02" {
		t.Fatalf("days: %+v", st.BatteryDays)
	}
}
