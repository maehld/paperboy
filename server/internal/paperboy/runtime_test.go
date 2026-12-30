package paperboy

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

var runtimeStart = time.Date(2026, time.October, 1, 8, 0, 0, 0, time.UTC)

// history builds samples with one percentage per step.
func history(step time.Duration, percents ...float64) []batterySample {
	samples := make([]batterySample, 0, len(percents))
	for i, percent := range percents {
		value := percent
		samples = append(samples, batterySample{
			Time:    runtimeStart.Add(time.Duration(i) * step),
			Percent: &value,
			Volts:   "3.90",
		})
	}
	return samples
}

// capacity builds samples with one remaining capacity per step, the scale a
// fuel gauge reports.
func capacity(step time.Duration, values ...float64) []batterySample {
	samples := make([]batterySample, 0, len(values))
	for i, value := range values {
		mah := value
		samples = append(samples, batterySample{Time: runtimeStart.Add(time.Duration(i) * step), MAH: &mah})
	}
	return samples
}

// voltage builds samples with one cell voltage per step, for hardware without
// a fuel gauge.
func voltage(step time.Duration, values ...string) []batterySample {
	samples := make([]batterySample, 0, len(values))
	for i, value := range values {
		samples = append(samples, batterySample{Time: runtimeStart.Add(time.Duration(i) * step), Volts: value})
	}
	return samples
}

// flatPercent builds hourly samples whose percentage stays at 90-91 while the
// voltage falls by drop volts in total: the E1001 on the top of its curve.
func flatPercent(hours int, drop float64) []batterySample {
	samples := make([]batterySample, 0, hours+1)
	for i := 0; i <= hours; i++ {
		percent := 91.0
		if i%48 == 0 {
			percent = 90
		}
		volts := 3.99 - drop*float64(i)/float64(hours)
		samples = append(samples, batterySample{
			Time:    runtimeStart.Add(time.Duration(i) * time.Hour),
			Percent: &percent,
			Volts:   strconv.FormatFloat(volts, 'f', 3, 64),
		})
	}
	return samples
}

// gauge builds ten hourly samples whose capacity falls by one mAh and whose
// percentage falls by two points in the same time, so the two scales would say
// different things.
func gauge(step time.Duration, mah, percent float64) []batterySample {
	samples := make([]batterySample, 0, 11)
	for i := 0; i <= 10; i++ {
		m, p := mah-float64(i), percent-0.2*float64(i)
		samples = append(samples, batterySample{Time: runtimeStart.Add(time.Duration(i) * step), MAH: &m, Percent: &p})
	}
	return samples
}

// closeTo compares an estimate, so the float arithmetic of the fit cannot fail
// a test by a second.
func closeTo(t *testing.T, name string, got, want time.Duration) {
	t.Helper()
	if want == 0 {
		if got != 0 {
			t.Errorf("%s: %v, want no estimate", name, got)
		}
		return
	}
	if diff := got - want; diff < -time.Minute || diff > time.Minute {
		t.Errorf("%s: %v, want %v", name, got, want)
	}
}

// TestBatteryEstimate checks the projection: which scale it follows, when the
// series gives none and how the fit behaves.
func TestBatteryEstimate(t *testing.T) {
	hour := time.Hour
	for _, c := range []struct {
		name    string
		samples []batterySample
		want    time.Duration
	}{
		{"no history", nil, 0},
		{"one sample", history(hour, 60), 0},
		// One point per ten hours, 58 points left: 290 h.
		{"percent", history(hour, 60, 59.8, 59.6, 59.4, 59.2, 59, 58.8, 58.6, 58.4, 58.2, 58), 290 * hour},
		{"flat", history(hour, 50, 50, 50), 0},
		{"rising", history(hour, 50, 51, 52), 0},
		// A capacity is the finer scale and wins over the percentage next to it.
		{"capacity", gauge(hour, 3000, 60), 2990 * hour},
		// 3.90 V to 3.80 V in ten hours, 0.80 V above the empty cell.
		{"voltage", voltage(hour, "3.90", "3.89", "3.88", "3.87", "3.86", "3.85", "3.84", "3.83", "3.82", "3.81", "3.80"), 80 * hour},
		// A projection beyond a year says nothing.
		{"beyond a year", capacity(24*hour, 3000, 2998), 0},
	} {
		got := estimateBattery(deviceState{BatteryHistory: c.samples})
		closeTo(t, c.name, got.Runtime, c.want)
	}
}

// TestBatteryEstimateWait checks when the series shows its first estimate: the
// drop has to leave the noise of the scale, and a promise beyond two days says
// nothing.
func TestBatteryEstimateWait(t *testing.T) {
	hour := time.Hour
	for _, c := range []struct {
		name    string
		samples []batterySample
		want    time.Duration
	}{
		// 0.1 points per hour: the missing 0.9 points take another 9 h.
		{"percent", history(hour, 60, 59.9), 9 * hour},
		// A hundredth of a point per hour fills the point only after 99 h.
		{"too far", history(hour, 60, 59.98), 0},
		{"rising", history(hour, 50, 51), 0},
		{"one sample", history(hour, 60), 0},
	} {
		if got := estimateBattery(deviceState{BatteryHistory: c.samples}).Wait; got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestBatteryEstimateFallsBackToVoltage checks that a flat percentage does not
// hide the discharge the voltage still shows, the E1001 on the top of its
// curve, and that a projection beyond a year is named instead of hidden.
func TestBatteryEstimateFallsBackToVoltage(t *testing.T) {
	got := estimateBattery(deviceState{BatteryHistory: flatPercent(167, 0.04)})
	if got.Runtime <= 0 || got.OverYear {
		t.Fatalf("a flat percentage must fall back to the voltage: %+v", got)
	}
	got = estimateBattery(deviceState{BatteryHistory: flatPercent(167, 0.014)})
	if !got.OverYear || got.Runtime != 0 {
		t.Fatalf("a slow voltage discharge must say over a year: %+v", got)
	}
}

// TestBatteryEstimateVoltageNoise checks that a small trend under a wide
// sample noise is not a discharge.
func TestBatteryEstimateVoltageNoise(t *testing.T) {
	samples := make([]batterySample, 0, 168)
	for i := 0; i <= 167; i++ {
		volts := 3.99 - 0.02*float64(i)/167
		if i%2 == 1 {
			volts += 0.05
		}
		samples = append(samples, batterySample{
			Time:  runtimeStart.Add(time.Duration(i) * time.Hour),
			Volts: strconv.FormatFloat(volts, 'f', 3, 64),
		})
	}
	got := estimateBattery(deviceState{BatteryHistory: samples})
	if got.Runtime != 0 || got.OverYear {
		t.Fatalf("noise must not become a discharge: %+v", got)
	}
}

// TestBatteryEstimateShortVoltageSeries checks that a series shorter than four
// samples keeps the coarser voltage threshold.
func TestBatteryEstimateShortVoltageSeries(t *testing.T) {
	if got := estimateBattery(deviceState{BatteryHistory: voltage(time.Hour, "3.99", "3.97")}); got.Runtime != 0 {
		t.Fatalf("two close samples are noise: %+v", got)
	}
	if got := estimateBattery(deviceState{BatteryHistory: voltage(time.Hour, "3.99", "3.93")}); got.Runtime == 0 {
		t.Fatalf("two samples with a clear drop: %+v", got)
	}
}

// TestRuntimeText checks the day and hour forms of the estimate.
func TestRuntimeText(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		lang string
		want string
	}{
		{0, "en", ""},
		{-time.Hour, "en", ""},
		{18 * time.Hour, "en", "about 18 h"},
		{18 * time.Hour, "de", "ca. 18 Stunden"},
		{47 * time.Hour, "de", "ca. 47 Stunden"},
		{48 * time.Hour, "en", "about 2 d"},
		{48 * time.Hour, "de", "ca. 2 Tage"},
		{12*24*time.Hour + 11*time.Hour, "en", "about 12 d"},
		{12*24*time.Hour + 11*time.Hour, "de", "ca. 12 Tage"},
	} {
		if got := runtimeText(c.d, c.lang); got != c.want {
			t.Errorf("%v in %s: %q, want %q", c.d, c.lang, got, c.want)
		}
	}
}

// TestSpanText checks the data line of the tooltip.
func TestDataSpanText(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{0, "under an hour"},
		{30 * time.Minute, "under an hour"},
		{time.Hour, "1 h"},
		{6 * time.Hour, "6 h"},
		{47 * time.Hour, "47 h"},
		{48 * time.Hour, "2 d"},
		{6 * 24 * time.Hour, "6 d"},
	} {
		if got := dataSpanText(c.d); got != c.want {
			t.Errorf("%v: %q, want %q", c.d, got, c.want)
		}
	}
}

// TestBatteryHistorySamplesOncePerHour checks that only the first sync of an
// hour adds a sample and that a local day closes once after it ends.
func TestBatteryHistorySamplesOncePerHour(t *testing.T) {
	now := runtimeStart
	st := &deviceState{}
	ma, percent := 0.0, 60.0
	var samples []batterySample
	closed := 0
	for i := 0; i < 40*24; i++ {
		for _, at := range []time.Time{now, now.Add(30 * time.Minute)} {
			pending := trackBattery(st, &syncBattery{Volts: 3.9, Percent: &percent, MA: &ma}, at, time.UTC)
			if pending.sample != nil {
				samples = append(samples, batterySampleFromRow(*pending.sample))
			}
			if pending.closeDay != "" {
				closed++
			}
		}
		now = now.Add(time.Hour)
		percent -= 0.01
	}
	if len(samples) != 40*24 {
		t.Fatalf("%d samples, want one per hour", len(samples))
	}
	first, last := samples[0], samples[len(samples)-1]
	if span := last.Time.Sub(first.Time); span != (40*24-1)*time.Hour {
		t.Fatalf("sample span %v", span)
	}
	if closed != 40 {
		t.Fatalf("%d closed days, want 40", closed)
	}
}

// TestBatteryEstimateAfterCharge checks that a charge stays in the history for
// the curve, while the estimate follows only the samples after it.
func TestBatteryEstimateAfterCharge(t *testing.T) {
	now := runtimeStart
	st := &deviceState{}
	ma, percent := 0.0, 60.0
	var samples []batterySample
	track := func(at time.Time) {
		pending := trackBattery(st, &syncBattery{Volts: 3.9, Percent: &percent, MA: &ma}, at, time.UTC)
		if pending.sample != nil {
			samples = append(samples, batterySampleFromRow(*pending.sample))
		}
	}
	for i := 0; i < 4; i++ {
		track(now)
		now = now.Add(time.Hour)
		percent--
	}
	if estimateBatteryFrom(*st, samples).Runtime == 0 {
		t.Fatal("four hours of discharge must give an estimate")
	}

	before := len(samples)
	ma = 568
	track(now)
	if len(samples) != before+1 {
		t.Fatalf("a charge must stay in the history: %+v", samples)
	}
	if got := estimateBatteryFrom(*st, samples); !got.Charging || got.Runtime != 0 {
		t.Fatalf("a charging cell has no runtime: %+v", got)
	}

	ma = 0
	percent = 70
	now = now.Add(2 * time.Hour)
	track(now)
	if st.LastCharge == nil {
		t.Fatal("the charge did not close")
	}
	if got := estimateBatteryFrom(*st, samples); got.Charging || got.Runtime != 0 || got.Samples != 1 {
		t.Fatalf("one sample after a charge is no estimate: %+v", got)
	}

	for i := 0; i < 4; i++ {
		now = now.Add(time.Hour)
		percent -= 0.5
		track(now)
	}
	got := estimateBatteryFrom(*st, samples)
	if got.Charging || got.Runtime == 0 || got.Samples != 5 {
		t.Fatalf("the estimate must follow the post-charge series: %+v", got)
	}
}

// TestLastRise finds the newest charge of a gaugeless series: the newest rise
// wins, a small rise is no charge and a rise that reaches the newest sample may
// still run (issue #630).
func TestLastRise(t *testing.T) {
	hour := time.Hour
	// 40 → 60, then flat: the charge ends at the 60 sample.
	rise := history(hour, 40, 48, 56, 60, 60)
	if got, ok := lastRise(rise); !ok || !got.End.Equal(runtimeStart.Add(3*hour)) {
		t.Fatalf("rise: %+v %v", got, ok)
	}
	// A second charge replaces the first.
	two := history(hour, 40, 48, 56, 60, 52, 50, 58, 66, 66)
	if got, ok := lastRise(two); !ok || !got.End.Equal(runtimeStart.Add(7*hour)) {
		t.Fatalf("newest rise: %+v %v", got, ok)
	}
	// A rise up to the newest sample may still run.
	if _, ok := lastRise(history(hour, 40, 48, 56)); ok {
		t.Fatal("an unfinished rise must give no charge")
	}
	// A rise below the threshold is no charge.
	if _, ok := lastRise(history(hour, 40, 44, 46)); ok {
		t.Fatal("a small rise is no charge")
	}
	// A long rest at the trough does not hide the charge that follows.
	rest := make([]float64, 30, 33)
	for i := range rest {
		rest[i] = 40
	}
	rest = append(rest, 48, 56, 56)
	if got, ok := lastRise(history(hour, rest...)); !ok || !got.End.Equal(runtimeStart.Add(31*hour)) {
		t.Fatalf("rest then rise: %+v %v", got, ok)
	}
	// Without a percentage the voltage leads.
	volts := voltage(hour, "3.60", "3.70", "3.80", "3.80")
	if got, ok := lastRise(volts); !ok || !got.End.Equal(runtimeStart.Add(2*hour)) {
		t.Fatalf("voltage rise: %+v %v", got, ok)
	}
	// A top-up at the flat top of the E1001 curve moves only the voltage.
	percent := 90.0
	flat := []batterySample{
		{Time: runtimeStart, Percent: &percent, Volts: "3.96"},
		{Time: runtimeStart.Add(hour), Percent: &percent, Volts: "4.04"},
		{Time: runtimeStart.Add(2 * hour), Percent: &percent, Volts: "4.10"},
		{Time: runtimeStart.Add(3 * hour), Percent: &percent, Volts: "4.10"},
	}
	if got, ok := lastRise(flat); !ok || !got.End.Equal(runtimeStart.Add(2*hour)) {
		t.Fatalf("voltage top-up: %+v %v", got, ok)
	}
}

// TestBatteryEstimateFollowsInferredCharge checks that the runtime estimate
// drops the samples before a charge the series shows, like it does for a
// reported episode (issue #630).
func TestBatteryEstimateFollowsInferredCharge(t *testing.T) {
	hour := time.Hour
	// A steep discharge, a charge to 95, then a slow discharge.
	whole := history(hour, 90, 85, 80, 88, 95, 94, 93, 92, 91, 90, 89)
	post := whole[4:]
	got := estimateBattery(deviceState{BatteryHistory: whole})
	want := estimateBattery(deviceState{BatteryHistory: post})
	if got.Runtime == 0 || got.Runtime != want.Runtime {
		t.Fatalf("the estimate must follow the charge: %v, want %v", got.Runtime, want.Runtime)
	}
	closeTo(t, "inferred charge", got.Runtime, 89*hour)
}

// TestBatteryDayIncludesBothSidesOfCharge keeps the daily average whole when a
// charge splits the day.
func TestBatteryDayIncludesBothSidesOfCharge(t *testing.T) {
	now := runtimeStart
	st := &deviceState{}
	ma, percent := 0.0, 60.0
	var samples []batterySample
	track := func(at time.Time) {
		pending := trackBattery(st, &syncBattery{Volts: 3.9, Percent: &percent, MA: &ma}, at, time.UTC)
		if pending.sample != nil {
			samples = append(samples, batterySampleFromRow(*pending.sample))
		}
	}
	track(now)
	now = now.Add(2 * time.Hour)
	ma, percent = 568, 50
	track(now)
	now = now.Add(2 * time.Hour)
	ma, percent = 0, 70
	track(now)
	day, ok := batteryDayFromSamples(runtimeStart.Format(metricDayLayout), samples, time.UTC)
	if !ok || day.Percent == nil || *day.Percent != 60 {
		t.Fatalf("daily average: %+v %v", day, ok)
	}
}

// TestRuntimeCard checks the Runtime row of a card: the collecting state, the
// early and the settled estimate and the devices that get no row at all.
func TestRuntimeCard(t *testing.T) {
	hour := time.Hour
	battery := deviceState{BatteryVoltage: "3.90"}
	with := func(st deviceState) (string, string, string) { return runtimeCard(powerBattery, st) }

	if value, note, hint := with(deviceState{BatteryVoltage: "3.90"}); value != "still collecting" || note != "" || hint != "waiting for the second sample" {
		t.Fatalf("no samples: %q %q %q", value, note, hint)
	}
	if value, note, hint := with(deviceState{BatteryVoltage: "3.90", Charge: &chargeEpisode{Start: runtimeStart}}); value != "charging" || note != "" || hint != "the runtime waits until the charge ends" {
		t.Fatalf("charging: %q %q %q", value, note, hint)
	}

	// Five hours with two points: that is not a day of data.
	st := battery
	st.BatteryHistory = history(hour, 60, 59.6, 59.2, 58.8, 58.4, 58)
	if value, note, hint := with(st); value != "about 6 d" || note != "early estimate" || hint != "5 h of data" {
		t.Fatalf("early estimate: %q %q %q", value, note, hint)
	}

	// A day of data makes the estimate a settled one: two points a day, 58
	// points left.
	var percents []float64
	for i := 0; i <= 24; i++ {
		percents = append(percents, 60-2*float64(i)/24)
	}
	st = battery
	st.BatteryHistory = history(hour, percents...)
	if value, note, hint := with(st); value != "about 29 d" || note != "estimated" || hint != "24 h of data" {
		t.Fatalf("settled estimate: %q %q %q", value, note, hint)
	}

	// No measurable discharge yet: the tooltip names the data only.
	st = battery
	st.BatteryHistory = history(hour, 60, 59.98)
	if value, note, hint := with(st); value != "still collecting" || note != "" || hint != "1 h of data · no discharge yet" {
		t.Fatalf("collecting: %q %q %q", value, note, hint)
	}

	// A measurable discharge that projects beyond a year says so.
	st = battery
	st.BatteryHistory = flatPercent(167, 0.014)
	if value, note, hint := with(st); value != "over a year" || note != "estimated" || hint != "7 d of data" {
		t.Fatalf("over a year: %q %q %q", value, note, hint)
	}

	// A device on mains and hardware without a battery reading get no row.
	if value, _, _ := runtimeCard(powerMains, st); value != "" {
		t.Fatalf("a mains device must not show the runtime: %q", value)
	}
	if value, _, _ := with(deviceState{}); value != "" {
		t.Fatalf("a device without a battery reading must not show the runtime: %q", value)
	}
}

// TestDeviceCardRuntime checks that the card names the estimate and its data,
// and that a fresh device says that it is still collecting.
func TestDeviceCardRuntime(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	ma, percent := 0.0, 60.0
	dev.req.Battery = &syncBattery{Volts: 3.9, Percent: &percent, MA: &ma}
	displayPage(t, s, dev)
	body := htmlRequest(t, s, "/ui/devices/test").Body.String()
	for _, want := range []string{"<dt>Runtime</dt>", "still collecting", "waiting for the second sample"} {
		if !strings.Contains(body, want) {
			t.Fatalf("device card misses %q: %s", want, body)
		}
	}

	for i := 0; i < 48; i++ {
		*now = now.Add(time.Hour)
		dev.req.Battery = &syncBattery{Volts: 3.9, Percent: &percent, MA: &ma}
		displayPage(t, s, dev)
		percent -= 1.0 / 24
	}
	body = htmlRequest(t, s, "/ui/devices/test").Body.String()
	for _, want := range []string{"<dt>Runtime</dt>", "about 58 d", "estimated", "2 d of data"} {
		if !strings.Contains(body, want) {
			t.Fatalf("device card misses %q after two days: %s", want, body)
		}
	}
}
