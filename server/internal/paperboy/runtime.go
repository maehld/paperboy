package paperboy

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/maehld/paperboy/server/internal/format"
)

// The runtime estimate (issue #207, issue #236) learns the discharge rate from
// the device itself: one battery sample per hour and the slope of the series
// while the device is discharging. A model of the cell would be guessing: sleep
// current, the panel's refresh energy and the gauge itself differ per hardware.
const (
	// sampleInterval is the spacing of the samples: the sync's reading, at most
	// once an hour. Hourly samples show a discharge within hours instead of
	// days, and they still average the daily rhythm of the display.
	sampleInterval = time.Hour
	// retention is how long the hourly samples stay in the state file: a month,
	// which is at most 720 samples. The device editor draws them.
	retention = 30 * 24 * time.Hour
	// estimateWindow is the part of the history the runtime estimate follows.
	// Older samples stay for the curve, but a month-old discharge must not
	// decide today's estimate.
	estimateWindow = 7 * 24 * time.Hour
	// emptyVolts is the cell voltage the estimate counts down to. A Li-ion cell
	// is empty around 3.0 V; hardware without a fuel gauge has no better anchor.
	emptyVolts = 3.0
	// The minDrop values are the drop that counts as a discharge rather than as
	// gauge resolution or noise. Capacities and percentages are coulomb counts
	// and move early. The voltage is noisier, so a fit of at least four samples
	// also has to clear voltageSigma standard errors; a shorter series keeps
	// the old, coarser threshold.
	minDropMAH      = 2
	minDropPercent  = 1
	minDropVolts    = 0.01
	minDropVoltsFew = 0.05
	voltageSamples  = 4
	voltageSigma    = 3
	// settledAfter is the data a full estimate needs: a day covers the daily
	// rhythm of the display, so anything shorter is marked as an early one.
	settledAfter = 24 * time.Hour
	// maxRuntime is the longest precise projection. Beyond it the card says
	// "over a year": the series still shows a discharge, but a linear
	// projection says more about the curve than about the cell.
	maxRuntime = 365 * 24 * time.Hour
	// maxWait hides an expected estimate beyond it: two days of collecting is
	// no promise worth naming.
	maxWait = 48 * time.Hour
	// chargeRisePercent and chargeRiseVolts are the rise that counts as a charge
	// on hardware without a charger state or a fuel gauge (issue #630). The
	// thresholds sit well above the discharge noise, so a wandering reading does
	// not read as a charge.
	chargeRisePercent = 8.0
	chargeRiseVolts   = 0.08
	// chargeWindow bounds how fast a charge lifts the series. A charge takes
	// hours, a discharge falls slowly.
	chargeWindow = 24 * time.Hour
)

// batterySample is one hourly reading for the runtime estimate.
type batterySample struct {
	Time    time.Time `json:"time"`
	MAH     *float64  `json:"mah,omitempty"`     // remaining capacity from the fuel gauge
	Percent *float64  `json:"percent,omitempty"` // state of charge from the fuel gauge
	Volts   string    `json:"volts,omitempty"`   // cell voltage, for hardware without a gauge
}

// addSample keeps one reading per sampleInterval and names the local day that
// just ended, if the new sample opens a new local day. The rows go to the store
// after the state lock is released (ADR 0288).
func addSample(st *deviceState, b *syncBattery, now time.Time, loc *time.Location) (*batteryMetricRow, string) {
	if loc == nil {
		loc = time.UTC
	}
	if !st.BatterySampleAt.IsZero() && now.Sub(st.BatterySampleAt) < sampleInterval {
		return nil, ""
	}
	closeDay := ""
	if !st.BatterySampleAt.IsZero() {
		prevDay := st.BatterySampleAt.In(loc).Format(metricDayLayout)
		curDay := now.In(loc).Format(metricDayLayout)
		if prevDay != curDay && prevDay != st.BatteryClosedDay {
			closeDay = prevDay
			st.BatteryClosedDay = prevDay
		}
	}
	st.BatterySampleAt = now
	row := batteryMetricRow{
		At:       now.UTC(),
		MAH:      copyFloat(b.MAH),
		Percent:  copyFloat(b.Percent),
		Volts:    strconv.FormatFloat(b.Volts, 'f', 2, 64),
		MA:       copyFloat(b.MA),
		Charging: copyBool(b.Charging),
	}
	return &row, closeDay
}

// recentHistory is the part of the series within window up to the newest
// sample. The runtime estimate and the devices API use different windows.
func recentHistory(samples []batterySample, window time.Duration) []batterySample {
	if len(samples) == 0 {
		return nil
	}
	cutoff := samples[len(samples)-1].Time.Add(-window)
	first := 0
	for first < len(samples) && samples[first].Time.Before(cutoff) {
		first++
	}
	return samples[first:]
}

// seriesCharge is a charge the hourly series shows as a rise.
type seriesCharge struct {
	End time.Time
}

// lastRise finds the newest charge of the hourly series. Hardware without a
// charger state or a fuel gauge reports no current, so a charge stays visible
// only as a rise of the percentage or of the voltage (issue #630). It answers
// the newest rise of either scale, so a top-up at the flat top of the E1001
// curve still counts.
func lastRise(samples []batterySample) (seriesCharge, bool) {
	percent, pok := lastRiseOn(samples, func(s batterySample) (float64, bool) {
		return floatOr(s.Percent)
	}, chargeRisePercent, minDropPercent)
	volts, vok := lastRiseOn(samples, func(s batterySample) (float64, bool) {
		if s.Volts == "" {
			return 0, false
		}
		return parseVoltage(s.Volts)
	}, chargeRiseVolts, minDropVolts)
	switch {
	case pok && (!vok || !volts.End.After(percent.End)):
		return percent, true
	case vok:
		return volts, true
	}
	return seriesCharge{}, false
}

// lastRiseOn follows one scale of the series and answers its newest rise. The
// end is the sample that first reached the top of the rise. A plateau keeps
// that time, so the age grows while the cell holds its level.
func lastRiseOn(samples []batterySample, pick func(batterySample) (float64, bool), rise, tolerance float64) (seriesCharge, bool) {
	var charge seriesCharge
	var rising bool
	var low, peak float64
	var lowAt, newest time.Time
	for _, sample := range samples {
		value, ok := pick(sample)
		if !ok {
			continue
		}
		newest = sample.Time
		if !rising {
			switch {
			case lowAt.IsZero() || value < low:
				low, lowAt = value, sample.Time
			case value <= low+tolerance:
				// The value rests at the trough: the rise starts from here.
				lowAt = sample.Time
			}
			if value-low >= rise && sample.Time.Sub(lowAt) <= chargeWindow {
				rising, peak = true, value
				charge = seriesCharge{End: sample.Time}
			}
			continue
		}
		switch {
		case value > peak+tolerance:
			peak = value
			charge.End = sample.Time
		case value < peak-tolerance:
			// The rise is over. The decline sets the trough of the next charge.
			rising = false
			low, lowAt = value, sample.Time
		}
	}
	// A rise up to the newest sample may still run: it counts once a later
	// sample shows the top.
	if charge.End.IsZero() || charge.End.Equal(newest) {
		return seriesCharge{}, false
	}
	return charge, true
}

// batteryEstimate is the state of the runtime estimate for one device: the
// projection, the data behind it and, while there is none, how long until the
// series can give one.
type batteryEstimate struct {
	Samples  int           // readings of the series the estimate follows
	Runtime  time.Duration // how long the battery lasts; 0 while there is no estimate
	Span     time.Duration // the time the samples cover
	Wait     time.Duration // until the drop is measurable; 0 when unknown
	OverYear bool          // a measurable discharge, but a projection beyond maxRuntime
	Charging bool          // the cell takes charge; the runtime waits
}

// sampleSeries is one scale the samples can be followed on and its trend.
type sampleSeries struct {
	samples int
	span    time.Duration
	drop    float64 // value lost per hour, negative while rising
	left    float64 // value left above empty
	enough  float64 // drop that counts as a discharge on this scale
	noise   float64 // standard error of the fitted drop over the span, 0 when unused
}

// measurable reports whether the fitted drop leaves the resolution of the scale
// and, for a voltage fit, its noise.
func (s sampleSeries) measurable() bool {
	drop := s.drop * s.span.Hours()
	if s.drop <= 0 || drop < s.enough {
		return false
	}
	return s.noise <= 0 || drop >= voltageSigma*s.noise
}

// estimateBattery projects how long the battery lasts at the rate the samples
// show. It follows the first scale that shows a measurable discharge; a flat
// percentage therefore does not hide a discharge that the voltage still shows.
// It answers no estimate while every series is flat or rising, and it marks a
// projection beyond maxRuntime as over a year.
func estimateBattery(st deviceState) batteryEstimate {
	return estimateBatteryFrom(st, st.BatteryHistory)
}

func estimateBatteryFrom(st deviceState, samples []batterySample) batteryEstimate {
	if st.Charge != nil || (st.BatteryCharging != nil && *st.BatteryCharging) {
		return batteryEstimate{Samples: len(samples), Charging: true}
	}
	if charge, ok := lastChargeOfFrom(st, samples); ok {
		first := 0
		for first < len(samples) && samples[first].Time.Before(charge.End) {
			first++
		}
		samples = samples[first:]
	}
	samples = recentHistory(samples, estimateWindow)
	series := runtimeSeries(samples)
	if len(series) == 0 {
		e := batteryEstimate{Samples: len(samples)}
		if n := len(samples); n > 1 {
			e.Span = samples[n-1].Time.Sub(samples[0].Time)
		}
		return e
	}
	for _, s := range series {
		if !s.measurable() {
			continue
		}
		e := batteryEstimate{Samples: s.samples, Span: s.span}
		if s.left <= 0 {
			return e
		}
		estimate := time.Duration(s.left / s.drop * float64(time.Hour))
		if estimate <= maxRuntime {
			e.Runtime = estimate
		} else {
			e.OverYear = true
		}
		return e
	}
	// No scale shows a measurable discharge yet: name the one that will show
	// it first, so the tooltip can say when to expect an estimate.
	best := series[0]
	var wait time.Duration
	for _, s := range series {
		if s.drop <= 0 || s.drop*s.span.Hours() >= s.enough {
			continue
		}
		if w := waitForDrop(s.enough-s.drop*s.span.Hours(), s.drop); w > 0 && (wait == 0 || w < wait) {
			best, wait = s, w
		}
	}
	return batteryEstimate{Samples: best.samples, Span: best.span, Wait: wait}
}

// runtimeSeries builds the scales the estimate can follow, in the order it
// prefers them: the fuel gauge's remaining capacity, its percentage, then the
// voltage. A capacity and a percentage are the same coulomb count, just finer
// and coarser. The voltage is the only scale of hardware without a fuel gauge;
// its percentage is a quantised image of the same voltage.
func runtimeSeries(samples []batterySample) []sampleSeries {
	series := make([]sampleSeries, 0, 3)
	if s, ok := trend(samples, func(s batterySample) (float64, bool) {
		return floatOr(s.MAH)
	}); ok {
		s.enough = minDropMAH
		s.noise = 0
		series = append(series, s)
	}
	if s, ok := trend(samples, func(s batterySample) (float64, bool) {
		return floatOr(s.Percent)
	}); ok {
		s.enough = minDropPercent
		s.noise = 0
		series = append(series, s)
	}
	if s, ok := trend(samples, func(s batterySample) (float64, bool) {
		if s.Volts == "" {
			return 0, false
		}
		return parseVoltage(s.Volts)
	}); ok {
		s.left -= emptyVolts
		s.enough = minDropVolts
		if s.samples < voltageSamples {
			s.enough, s.noise = minDropVoltsFew, 0
		}
		series = append(series, s)
	}
	return series
}

// trend fits a straight line through the values that pick answers and reports
// its slope, the value that is left and the data it used. Least squares over
// every sample instead of first minus last: hourly readings carry the gauge's
// noise, and one wandering value must not decide the estimate.
func trend(samples []batterySample, pick func(batterySample) (float64, bool)) (sampleSeries, bool) {
	var times, values []float64
	start := time.Time{}
	for _, sample := range samples {
		value, ok := pick(sample)
		if !ok {
			continue
		}
		if start.IsZero() {
			start = sample.Time
		}
		times = append(times, sample.Time.Sub(start).Hours())
		values = append(values, value)
	}
	if len(times) < 2 {
		return sampleSeries{}, false
	}
	var meanTime, meanValue float64
	for i := range times {
		meanTime += times[i]
		meanValue += values[i]
	}
	meanTime /= float64(len(times))
	meanValue /= float64(len(values))
	var covariance, variance float64
	for i := range times {
		covariance += (times[i] - meanTime) * (values[i] - meanValue)
		variance += (times[i] - meanTime) * (times[i] - meanTime)
	}
	if variance == 0 {
		return sampleSeries{}, false
	}
	last := len(times) - 1
	span := times[last]
	drop := -covariance / variance
	// The standard error of the whole fitted drop: the residual spread of the
	// samples divided over the time they cover. A slow discharge in a noisy
	// voltage series is only real when the drop clears this band.
	var noise float64
	if n := len(times); n > 2 {
		var residual float64
		for i := range times {
			predicted := meanValue - drop*(times[i]-meanTime)
			residual += (values[i] - predicted) * (values[i] - predicted)
		}
		noise = math.Sqrt(residual/float64(n-2)/variance) * span
	}
	return sampleSeries{
		samples: len(times),
		span:    time.Duration(span * float64(time.Hour)),
		drop:    drop,
		left:    values[last],
		noise:   noise,
	}, true
}

// floatOr answers the value behind an optional reading.
func floatOr(v *float64) (float64, bool) {
	if v == nil {
		return 0, false
	}
	return *v, true
}

// waitForDrop estimates how long the series needs to show a drop of missing at
// rate, rounded up to a whole hour. Beyond maxWait it answers 0: an estimate
// that far away is no promise.
func waitForDrop(missing, rate float64) time.Duration {
	if rate <= 0 {
		return 0
	}
	wait := time.Duration(missing / rate * float64(time.Hour))
	if wait > maxWait {
		return 0
	}
	return ((wait + time.Hour - 1) / time.Hour) * time.Hour
}

// runtimeText formats the estimate as "about 12 d" or, below two days,
// "about 18 h". A German page reads "ca. 12 Tage" and "ca. 18 Stunden".
func runtimeText(d time.Duration, lang string) string { return format.Runtime(d, lang) }

// spanText names the data behind the estimate: "under an hour", "6 h" or "3 d".
func dataSpanText(d time.Duration) string {
	switch {
	case d < time.Hour:
		return "under an hour"
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Round(time.Hour)/time.Hour))
	}
	return fmt.Sprintf("%d d", int(d.Round(24*time.Hour)/(24*time.Hour)))
}
