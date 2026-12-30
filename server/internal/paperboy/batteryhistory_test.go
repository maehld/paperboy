package paperboy

import (
	"testing"
	"time"
)

func TestBatteryDayAverage(t *testing.T) {
	day := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	first, second := 60.0, 50.0
	samples := []batterySample{
		{Time: day.Add(-4 * time.Hour), Percent: &first, Volts: "3.90"},
		{Time: day.Add(4 * time.Hour), Percent: &second, Volts: "3.80"},
	}
	got, ok := batteryDayFromSamples("2026-12-03", samples, time.UTC)
	if !ok {
		t.Fatal("no daily average")
	}
	if got.Day != "2026-12-03" || got.Percent == nil || *got.Percent != 55 || got.Volts != "3.85" {
		t.Fatalf("day: %+v", got)
	}
}

func TestBatteryDayRowUsesLocalMidnight(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	percent := 50.0
	sample := batterySample{Time: time.Date(2026, time.December, 3, 1, 0, 0, 0, loc), Percent: &percent}
	row, ok := batteryDayRowFromSamples("2026-12-03", []batterySample{sample}, loc)
	if !ok {
		t.Fatal("no daily row")
	}
	if !row.At.Equal(time.Date(2026, time.December, 2, 22, 0, 0, 0, time.UTC)) {
		t.Fatalf("at = %s, want local midnight in UTC", row.At)
	}
}
