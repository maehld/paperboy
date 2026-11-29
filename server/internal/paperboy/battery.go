package paperboy

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strconv"
	"strings"
)

// Battery warning stages, stored in deviceState.BatteryLevel.
const (
	batteryOK       = ""
	batteryWarn     = "warn"
	batteryCritical = "critical"
)

func batteryRank(level string) int {
	switch level {
	case batteryWarn:
		return 1
	case batteryCritical:
		return 2
	}
	return 0
}

// parseVoltage reads the Battery-Voltage header. Missing, invalid or
// non-positive values (the firmware sends -1 without a measurement) are not ok.
func parseVoltage(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v <= 0 || v > 10 {
		return 0, false
	}
	return v, true
}

// batteryProfile is the low-battery warning and the firmware update gate of one
// hardware type (ADR 0183). It lives in code: a wrong YAML value cannot brick a
// device during a firmware write.
type batteryProfile struct {
	Mains    bool // the hardware runs on mains power and has no battery
	Percent  bool // a fuel gauge reports a percentage, which wins over voltage
	Warn     float64
	Critical float64
	Gate     float64 // no firmware offer below this value
	Hyst     float64 // a stage ends this far above its threshold

	// Voltage values of a percent profile, for old firmware that reports no
	// percentage yet.
	WarnVolts     float64
	CriticalVolts float64
	GateVolts     float64
	HystVolts     float64
}

// batteryProfiles names the hardware safety behavior per firmware image type.
// A different battery pack needs a firmware or profile change, not an instance
// config value.
var batteryProfiles = map[string]batteryProfile{
	"sticky":  {Percent: true, Warn: 20, Critical: 10, Gate: 30, Hyst: 2, WarnVolts: 3.45, CriticalVolts: 3.3, GateVolts: 3.6, HystVolts: 0.1},
	"e1001":   {Percent: true, Warn: 20, Critical: 10, Gate: 30, Hyst: 2, WarnVolts: 3.45, CriticalVolts: 3.3, GateVolts: 3.6, HystVolts: 0.1},
	"e1003":   {Percent: true, Warn: 20, Critical: 10, Gate: 30, Hyst: 2, WarnVolts: 3.45, CriticalVolts: 3.3, GateVolts: 3.6, HystVolts: 0.1},
	"lcd2004": {Mains: true},
}

// unknownBatteryProfile is the safe fallback for a hardware type without a
// profile: voltage thresholds, like an old device without a fuel gauge.
var unknownBatteryProfile = batteryProfile{WarnVolts: 3.45, CriticalVolts: 3.3, GateVolts: 3.6, HystVolts: 0.1}

// batteryProfileFor returns the code profile of a hardware type.
func batteryProfileFor(hardware string) batteryProfile {
	if p, ok := batteryProfiles[hardware]; ok {
		return p
	}
	return unknownBatteryProfile
}

// BatteryProfileSummary names the thresholds of a hardware profile for the
// migration report (ADR 0183).
func BatteryProfileSummary(hardware string) string {
	p := batteryProfileFor(hardware)
	switch {
	case p.Mains:
		return "mains, no battery warning"
	case p.Percent:
		return fmt.Sprintf("%g %%/%g %% warning, %g %% update gate", p.Warn, p.Critical, p.Gate)
	default:
		return fmt.Sprintf("%.2f V/%.2f V warning, %.2f V update gate", p.WarnVolts, p.CriticalVolts, p.GateVolts)
	}
}

// limits returns the two thresholds and the hysteresis of the measurement the
// profile uses: percent when the device reports one, voltage otherwise.
func (p batteryProfile) limits(percent *float64) (warn, critical, hyst float64, byPercent bool) {
	if p.Percent && percent != nil {
		return p.Warn, p.Critical, p.Hyst, true
	}
	return p.WarnVolts, p.CriticalVolts, p.HystVolts, false
}

// rankAt returns the stage for value v when every threshold is raised by offset.
func rankAt(v, warn, critical, offset float64) int {
	switch {
	case critical > 0 && v < critical+offset:
		return 2
	case warn > 0 && v < warn+offset:
		return 1
	}
	return 0
}

// nextBatteryLevel returns the new stage. A stage starts below its threshold
// and only ends once the value is the hysteresis above it, so readings around
// a threshold do not make the warning flicker.
func nextBatteryLevel(hardware, prev, header string, percent *float64) string {
	p := batteryProfileFor(hardware)
	if p.Mains {
		return batteryOK
	}
	v, haveVolts := parseVoltage(header)
	warn, critical, hyst, byPercent := p.limits(percent)
	value := v
	if byPercent {
		value = *percent
	} else if !haveVolts {
		return prev
	}
	rank := rankAt(value, warn, critical, 0)
	if r := batteryRank(prev); rank < r {
		rank = min(r, rankAt(value, warn, critical, hyst))
	}
	return [...]string{batteryOK, batteryWarn, batteryCritical}[rank]
}

// batteryAllowsUpdate reports whether the profile's update gate is open. A
// mains device always allows an update; a device without a measurement does
// not, because the gate is a safety floor.
func batteryAllowsUpdate(hardware string, volts float64, haveVolts bool, percent *float64) bool {
	p := batteryProfileFor(hardware)
	if p.Mains {
		return true
	}
	_, _, _, byPercent := p.limits(percent)
	if byPercent {
		return *percent >= p.Gate
	}
	if !haveVolts {
		return false
	}
	return volts >= p.GateVolts
}

// voltageKey rounds the voltage to 0.1 V for image keys so that small
// fluctuations do not force a redraw on every wake-up.
func voltageKey(header string) string {
	v, ok := parseVoltage(header)
	if !ok {
		return "0"
	}
	return strconv.Itoa(int(v*10 + 0.5))
}

// criticalBatteryImage is a full-screen notice shown instead of the pages.
func criticalBatteryImage(p Profile, t texts, key string) *image.Paletted {
	img := image.NewPaletted(image.Rect(0, 0, p.Width, p.Height), monoPalette)
	draw.Draw(img, img.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	w, h := p.Width, p.Height
	// Battery outline with a small remaining charge.
	bw, bh := w*2/5, h/4
	x0, y0 := (w-bw)/2, h/5
	line := max(4, bh/12)
	fill := func(r image.Rectangle) { draw.Draw(img, r, image.NewUniform(color.Black), image.Point{}, draw.Src) }
	fill(image.Rect(x0, y0, x0+bw, y0+line))
	fill(image.Rect(x0, y0+bh-line, x0+bw, y0+bh))
	fill(image.Rect(x0, y0, x0+line, y0+bh))
	fill(image.Rect(x0+bw-line, y0, x0+bw, y0+bh))
	fill(image.Rect(x0+bw, y0+bh/3, x0+bw+line*2, y0+bh*2/3))
	fill(image.Rect(x0+line*2, y0+line*2, x0+line*2+bw/10, y0+bh-line*2))
	size := float64(h) / 10
	title, detail := t.criticalBattery(key)
	drawText(img, title, w/2, y0+bh+int(size*1.6), size, color.Black, true)
	drawText(img, detail, w/2, y0+bh+int(size*2.9), size*0.6, color.Black, true)
	return img
}
