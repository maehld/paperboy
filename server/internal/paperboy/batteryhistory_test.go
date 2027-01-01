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

func TestBatteryDayAverageUsesLocalBoundaries(t *testing.T) {
	loc := time.FixedZone("UTC-5", -5*3600)
	late, early := 40.0, 50.0
	samples := []batterySample{
		{Time: time.Date(2026, time.December, 3, 23, 30, 0, 0, loc), Percent: &late, Volts: "3.80"},
		{Time: time.Date(2026, time.December, 4, 0, 10, 0, 0, loc), Percent: &early, Volts: "3.90"},
	}
	day, ok := batteryDayFromSamples("2026-12-03", samples, loc)
	if !ok || day.Percent == nil || *day.Percent != 40 || day.Volts != "3.80" {
		t.Fatalf("local day before midnight: %+v %v", day, ok)
	}
	row, ok := batteryDayRowFromSamples("2026-12-04", samples, loc)
	if !ok || row.Percent == nil || *row.Percent != 50 || row.Volts != "3.90" {
		t.Fatalf("local day after midnight: %+v %v", row, ok)
	}
	if !row.At.Equal(time.Date(2026, time.December, 4, 5, 0, 0, 0, time.UTC)) {
		t.Fatalf("at = %s, want local midnight in UTC", row.At)
	}
}

func TestBatteryDayAverageAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	early, late := 40.0, 50.0
	samples := []batterySample{
		{Time: time.Date(2026, time.March, 29, 0, 30, 0, 0, loc), Percent: &early, Volts: "3.80"},
		{Time: time.Date(2026, time.March, 29, 23, 30, 0, 0, loc), Percent: &late, Volts: "3.90"},
		{Time: time.Date(2026, time.March, 30, 0, 30, 0, 0, loc), Percent: &late, Volts: "4.00"},
	}
	row, ok := batteryDayRowFromSamples("2026-03-29", samples, loc)
	if !ok || row.Percent == nil || *row.Percent != 45 || row.Volts != "3.85" {
		t.Fatalf("spring-forward day: %+v %v", row, ok)
	}
	if !row.At.Equal(time.Date(2026, time.March, 28, 23, 0, 0, 0, time.UTC)) {
		t.Fatalf("spring-forward day at = %s, want local midnight in UTC", row.At)
	}
	next, ok := batteryDayRowFromSamples("2026-03-30", samples, loc)
	if !ok || next.Percent == nil || *next.Percent != 50 || next.Volts != "4.00" {
		t.Fatalf("day after transition: %+v %v", next, ok)
	}
	if !next.At.Equal(time.Date(2026, time.March, 29, 22, 0, 0, 0, time.UTC)) {
		t.Fatalf("day after transition at = %s, want local midnight in UTC", next.At)
	}
}
