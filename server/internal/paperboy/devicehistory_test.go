package paperboy

import (
	"strings"
	"testing"
	"time"
)

func TestHourlyBatteryChartUsesPercent(t *testing.T) {
	start := time.Date(2026, time.December, 1, 8, 0, 0, 0, time.UTC)
	first, second := 60.0, 58.0
	samples := []batterySample{
		{Time: start, Percent: &first, Volts: "3.90"},
		{Time: start.Add(2 * time.Hour), Percent: &second, Volts: "3.88"},
	}
	chart, note := hourlyBatteryChart(samples, time.UTC)
	if chart == nil || note != "" {
		t.Fatalf("chart: %+v note %q", chart, note)
	}
	if chart.Scale != "Charge" || chart.Current != "58.0 %" || chart.Range != "58.0–60.0 %" {
		t.Fatalf("chart: %+v", chart)
	}
	if len(chart.Points) != 2 || len(chart.Ticks) != 3 {
		t.Fatalf("points %d ticks %d", len(chart.Points), len(chart.Ticks))
	}
	for _, point := range chart.Points {
		if point.X < chartLeft || point.X > chartWidth-chartRight ||
			point.Y < chartTop || point.Y > chartHeight-chartBottom {
			t.Fatalf("point outside the plot: %+v", point)
		}
	}
}

func TestHourlyBatteryChartFallsBackToVoltage(t *testing.T) {
	start := time.Date(2026, time.December, 1, 8, 0, 0, 0, time.UTC)
	samples := []batterySample{
		{Time: start, Volts: "3.80"},
		{Time: start.Add(time.Hour), Volts: "3.75"},
	}
	chart, _ := hourlyBatteryChart(samples, time.UTC)
	if chart == nil || chart.Scale != "Cell voltage" || chart.Current != "3.75 V" || chart.Range != "3.75–3.80 V" {
		t.Fatalf("chart: %+v", chart)
	}
}

func TestHourlyBatteryChartNeedsTwoSamples(t *testing.T) {
	percent := 50.0
	chart, note := hourlyBatteryChart([]batterySample{{Time: time.Now(), Percent: &percent}}, time.UTC)
	if chart != nil || note == "" {
		t.Fatalf("chart %+v note %q", chart, note)
	}
}

func TestDailyBatteryChartNeedsOlderData(t *testing.T) {
	now := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	var recent []batteryDay
	for i := 0; i < 20; i++ {
		percent := 60.0
		recent = append(recent, batteryDay{Day: now.AddDate(0, 0, -i).Format("2006-01-02"), Percent: &percent})
	}
	if chart := dailyBatteryChart(recent, time.UTC, now); chart != nil {
		t.Fatalf("a recent month must not repeat the hourly curve: %+v", chart)
	}
	var older []batteryDay
	for i := 0; i < 40; i++ {
		percent := 60.0
		older = append(older, batteryDay{Day: now.AddDate(0, 0, -i).Format("2006-01-02"), Percent: &percent})
	}
	if chart := dailyBatteryChart(older, time.UTC, now); chart == nil {
		t.Fatal("a month of daily history must get a year chart")
	}
}

func TestActivityViewNamesReasons(t *testing.T) {
	days := []wakeDay{
		{Day: "2026-11-29", Wakes: 2, Redraws: 1, Reasons: map[string]int{"timer": 2}},
		{Day: "2026-11-30", Wakes: 1, Reasons: map[string]int{"button": 1}},
	}
	months := []wakeMonth{{Month: "2026-10", Wakes: 4, Redraws: 2, Reasons: map[string]int{"timer": 3, "powercycle": 1}}}
	summary, daily, monthly := activityView(days, months, time.UTC)
	if summary.Wakes != "3" || summary.Redraws != "1" || summary.Share != "33 %" {
		t.Fatalf("summary: %+v", summary)
	}
	if len(summary.Reasons) != 2 || summary.Reasons[0].Label != "timer" || summary.Reasons[0].Count != "2" ||
		summary.Reasons[1].Label != "button" || summary.Reasons[1].Count != "1" {
		t.Fatalf("reasons: %+v", summary.Reasons)
	}
	if len(daily) != 2 || !strings.Contains(daily[0].Period, "30 Nov") || daily[0].Wakes != "1" {
		t.Fatalf("daily: %+v", daily)
	}
	if len(monthly) != 1 || monthly[0].Period != "Oct 2026" || monthly[0].Wakes != "4" ||
		!strings.Contains(monthly[0].Reasons, "power cycle 1") {
		t.Fatalf("monthly: %+v", monthly)
	}
}

func TestTextDisplayCountsNoRedraw(t *testing.T) {
	s, _ := planServer(t, "pages: [textseite]\nrefresh: 10m\n")
	s.config().Profiles["lcd"] = Profile{Kind: kindText, Width: 20, Height: 4, Charset: "ascii"}
	s.config().Devices[0].Profile = "lcd"
	dev := planDevice(t, s)
	displayPage(t, s, dev)

	key, err := deviceStateKey(planDeviceMAC)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	days := append([]wakeDay(nil), s.state[key].WakeDays...)
	s.mu.Unlock()
	if len(days) != 1 || days[0].Wakes != 1 || days[0].Redraws != 0 {
		t.Fatalf("text display: %+v", days)
	}
}

func TestSyncRecordsWakeActivity(t *testing.T) {
	s, now := planServer(t, fastPlan)
	dev := planDevice(t, s)
	displayPage(t, s, dev) // first sync: empty shown, so a redraw
	displayPage(t, s, dev) // same page: no redraw
	*now = now.Add(24 * time.Hour)
	dev.req.Reason = "button"
	displayPage(t, s, dev)

	key, err := deviceStateKey(planDeviceMAC)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	days := append([]wakeDay(nil), s.state[key].WakeDays...)
	s.mu.Unlock()
	if len(days) != 2 {
		t.Fatalf("days: %+v", days)
	}
	if days[0].Wakes != 2 || days[0].Redraws != 1 || days[0].Reasons["timer"] != 2 {
		t.Fatalf("first day: %+v", days[0])
	}
	if days[1].Wakes != 1 || days[1].Redraws != 0 || days[1].Reasons["button"] != 1 {
		t.Fatalf("second day: %+v", days[1])
	}
}
