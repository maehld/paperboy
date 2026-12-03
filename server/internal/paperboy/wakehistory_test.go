package paperboy

import (
	"testing"
	"time"
)

func TestWakeDaysCountAndCondense(t *testing.T) {
	st := &deviceState{}
	start := time.Date(2026, time.October, 1, 10, 0, 0, 0, time.UTC)
	recordWake(st, "timer", true, start, time.UTC)
	recordWake(st, "button", false, start.Add(time.Minute), time.UTC)
	if len(st.WakeDays) != 1 {
		t.Fatalf("days: %+v", st.WakeDays)
	}
	day := st.WakeDays[0]
	if day.Wakes != 2 || day.Redraws != 1 || day.Reasons["timer"] != 1 || day.Reasons["button"] != 1 {
		t.Fatalf("day: %+v", day)
	}

	// Forty days later the old day leaves the month window and folds into its
	// month, while the new day stays at daily resolution.
	later := start.AddDate(0, 0, 40)
	recordWake(st, "timer", false, later, time.UTC)
	if len(st.WakeDays) != 1 || st.WakeDays[0].Day != later.Format("2006-01-02") {
		t.Fatalf("days after condense: %+v", st.WakeDays)
	}
	if len(st.WakeMonths) != 1 {
		t.Fatalf("months: %+v", st.WakeMonths)
	}
	month := st.WakeMonths[0]
	if month.Month != "2026-10" || month.Wakes != 2 || month.Redraws != 1 ||
		month.Reasons["timer"] != 1 || month.Reasons["button"] != 1 {
		t.Fatalf("month: %+v", month)
	}
}

func TestWakeMonthsMergeAndTrim(t *testing.T) {
	st := &deviceState{}
	start := time.Date(2025, time.January, 1, 12, 0, 0, 0, time.UTC)
	// One wake per day for more than a year: the days condense into months and
	// the archive keeps only the last year of buckets.
	for i := 0; i < 420; i++ {
		recordWake(st, "timer", i%10 == 0, start.AddDate(0, 0, i), time.UTC)
	}
	if len(st.WakeDays) > wakeDayRetention+1 {
		t.Fatalf("%d days, want at most %d", len(st.WakeDays), wakeDayRetention)
	}
	if len(st.WakeMonths) > wakeMonthRetention {
		t.Fatalf("%d months, want at most %d", len(st.WakeMonths), wakeMonthRetention)
	}
	if st.WakeMonths[len(st.WakeMonths)-1].Month != "2026-01" {
		t.Fatalf("last month: %+v", st.WakeMonths[len(st.WakeMonths)-1])
	}
}
