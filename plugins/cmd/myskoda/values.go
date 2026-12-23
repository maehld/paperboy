package main

import (
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
)

// valueEntry is one selectable row of the values widget. Its key is also the
// name of the value on a text page, except profiles which stays a text-page
// value because it has several lines.
type valueEntry struct {
	key    string
	de, en string
	text   bool
}

var valueEntries = []valueEntry{
	{"battery-soc", "Akku", "Battery", false},
	{"battery-range", "Reichweite", "Range", false},
	{"charge-state", "Ladestatus", "Charging", true},
	{"charge-power", "Ladeleistung", "Charge power", false},
	{"charge-remaining", "Restzeit", "Time left", true},
	{"charge-finish", "Fertig um", "Full at", true},
	{"charge-next", "Nächste Ladung", "Next charge", true},
	{"charge-target", "Ladeziel", "Target", false},
	{"car-name", "Fahrzeug", "Vehicle", true},
	{"license-plate", "Kennzeichen", "Plate", true},
	{"lock-state", "Türen", "Doors", true},
	{"odometer", "Kilometerstand", "Odometer", false},
	{"location", "Standort", "Location", true},
	{"latitude", "Breite", "Latitude", false},
	{"longitude", "Länge", "Longitude", false},
	{"climate-state", "Klima", "Climate", true},
	{"climate-temperature", "Klimasoll", "Climate target", false},
	{"climate-reach", "Erreicht um", "Reached at", true},
	{"captured", "Stand", "As of", true},
}

// defaultValueKeys are the rows of the values widget without an explicit
// selection.
var defaultValueKeys = []any{"battery-soc", "battery-range", "charge-state", "charge-power"}

// valueEnum lists the keys for the arg schema, so the editor offers a check
// box per value.
func valueEnum() []any {
	out := make([]any, len(valueEntries))
	for i, v := range valueEntries {
		out[i] = v.key
	}
	return out
}

// valueLabels names the keys for the editor in the configured language.
func valueLabels(lang string) map[string]string {
	out := make(map[string]string, len(valueEntries))
	for _, v := range valueEntries {
		if lang == "de" {
			out[v.key] = v.de
		} else {
			out[v.key] = v.en
		}
	}
	return out
}

var valueByKey = func() map[string]valueEntry {
	out := make(map[string]valueEntry, len(valueEntries))
	for _, v := range valueEntries {
		out[v.key] = v
	}
	return out
}()

// drawValuesWidget draws the selected values with the shared values component.
// The order of the list is the priority; the component drops the last values
// when the cell runs out of room.
func (m *myskoda) drawValuesWidget(w plugin.WidgetRequest, img *image.Paletted) error {
	keys := m.valueKeys(w)
	if len(keys) == 0 {
		return nil
	}
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	facts := make([]design.Fact, 0, len(keys))
	for _, key := range keys {
		if _, ok := valueByKey[key]; !ok {
			return fmt.Errorf("%w %q", plugin.ErrUnknownValue, key)
		}
		facts = append(facts, m.valueFact(key))
	}
	s := design.NewScale(m.req.TextPx(w), b.Dy())
	if !design.Values(img, b, facts, s, design.ValuesOptions{
		Title: w.Arg().String("title", ""),
		Rule:  max(w.Layout.RulePx, 1),
	}) {
		return plugin.TooSmall(w)
	}
	return nil
}

// valueKeys reads the selected values: an absent arg means the default set,
// while an explicit empty list stays empty.
func (m *myskoda) valueKeys(w plugin.WidgetRequest) []string {
	if keys := w.Arg().Strings("values"); len(keys) > 0 {
		return keys
	}
	if _, set := w.Arg()["values"]; set {
		return nil
	}
	out := make([]string, len(defaultValueKeys))
	for i, key := range defaultValueKeys {
		out[i] = key.(string)
	}
	return out
}

// valueFact formats one row of the values widget. A value the API did not
// report becomes a dash.
func (m *myskoda) valueFact(key string) design.Fact {
	entry := valueByKey[key]
	label := entry.en
	if m.lang == "de" {
		label = entry.de
	}
	value := "–"
	switch key {
	case "battery-soc":
		if v, ok := m.soc(); ok {
			value = fmt.Sprintf("%d %%", v)
		}
	case "battery-range":
		if v, ok := m.rangeKM(); ok {
			value = fmt.Sprintf("%d km", v)
		}
	case "charge-state":
		value = m.chargeState()
	case "charge-power":
		if v, ok := m.power(); ok {
			value = m.num(v, 1) + " kW"
		}
	case "charge-remaining":
		if v := m.remaining(); v != "" {
			value = v
		}
	case "charge-finish":
		if t, ok := m.finishAt(); ok {
			value = m.shortTime(t)
		}
	case "charge-next":
		if p := m.currentProfile(); p != nil && p.NextChargingTime != "" {
			value = p.NextChargingTime
		}
	case "charge-target":
		if v, ok := m.targetSoC(); ok {
			value = fmt.Sprintf("%d %%", v)
		}
	case "car-name":
		value = m.carName()
	case "license-plate":
		if v := strings.TrimSpace(m.cur.LicensePlate); v != "" {
			value = v
		}
	case "lock-state":
		value = m.lockState()
	case "odometer":
		if o := m.cur.Odometer; o != nil && o.KM != nil {
			value = m.thousands(*o.KM) + " km"
		}
	case "location":
		value = m.parkingText()
	case "latitude", "longitude":
		p := m.cur.ParkingPosition
		if p != nil && p.GPS != nil && p.State != "IN_MOTION" {
			v := p.GPS.Latitude
			if key == "longitude" {
				v = p.GPS.Longitude
			}
			value = m.num(v, 5) + " °"
		}
	case "climate-state":
		if m.cur.AirConditioning != nil {
			value = m.climateState()
		}
	case "climate-temperature":
		if m.cur.AirConditioning != nil {
			if temp := m.temperature(m.cur.AirConditioning.Target); temp != "" {
				value = temp
			}
		}
	case "climate-reach":
		if c := m.cur.AirConditioning; c != nil {
			if t, ok := m.time(c.ReachAt); ok {
				value = m.shortTime(t)
			}
		}
	case "captured":
		if t := m.capturedAt(); !t.IsZero() {
			value = m.shortTime(t)
		}
	}
	return design.Fact{Label: label, Value: value, Text: entry.text}
}

// shortTime formats a moment as a clock time, adding tomorrow or the date when
// it is not today.
func (m *myskoda) shortTime(t time.Time) string {
	t = t.In(m.loc)
	now := m.req.Now.In(m.loc)
	if sameDate(t, now) {
		return t.Format("15:04")
	}
	if sameDate(t, now.AddDate(0, 0, 1)) {
		return m.t("morgen ", "tomorrow ") + t.Format("15:04")
	}
	return t.Format("02.01. 15:04")
}

func sameDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// Values answers the declared values of a text page from the last vehicle
// state (ADR 0111). A value the API did not report becomes a dash.
func (m *myskoda) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	dash := plugin.TextValue("–")
	out := make(map[string]plugin.Value, len(req.Values))
	for _, name := range req.Values {
		switch name {
		case "battery-soc":
			if v, ok := m.soc(); ok {
				out[name] = plugin.NumberValue(float64(v))
				continue
			}
			out[name] = dash
		case "battery-range":
			if v, ok := m.rangeKM(); ok {
				out[name] = plugin.NumberValue(float64(v))
				continue
			}
			out[name] = dash
		case "charge-state":
			out[name] = plugin.TextValue(m.chargeState())
		case "charge-state-key":
			out[name] = plugin.EnumValue(m.chargeStateKey())
		case "charge-power":
			if v, ok := m.power(); ok {
				out[name] = plugin.NumberValue(v)
				continue
			}
			out[name] = dash
		case "charge-remaining":
			if d, ok := m.remainingDuration(); ok {
				out[name] = plugin.DurationValue(d)
				continue
			}
			out[name] = dash
		case "charge-finish":
			if t, ok := m.finishAt(); ok {
				out[name] = plugin.TimestampValue(t)
				continue
			}
			out[name] = dash
		case "charge-next":
			if p := m.currentProfile(); p != nil && p.NextChargingTime != "" {
				out[name] = plugin.TextValue(p.NextChargingTime)
				continue
			}
			out[name] = dash
		case "charge-target":
			if v, ok := m.targetSoC(); ok {
				out[name] = plugin.NumberValue(float64(v))
				continue
			}
			out[name] = dash
		case "car-name":
			out[name] = plugin.TextValue(m.carName())
		case "license-plate":
			if v := strings.TrimSpace(m.cur.LicensePlate); v != "" {
				out[name] = plugin.TextValue(v)
				continue
			}
			out[name] = dash
		case "lock-state":
			out[name] = plugin.TextValue(m.lockState())
		case "odometer":
			if o := m.cur.Odometer; o != nil && o.KM != nil {
				out[name] = plugin.NumberValue(float64(*o.KM))
				continue
			}
			out[name] = dash
		case "location":
			out[name] = plugin.TextValue(m.parkingText())
		case "latitude", "longitude":
			p := m.cur.ParkingPosition
			if p == nil || p.GPS == nil || p.State == "IN_MOTION" {
				out[name] = dash
				continue
			}
			v := p.GPS.Latitude
			if name == "longitude" {
				v = p.GPS.Longitude
			}
			out[name] = plugin.NumberValue(v)
		case "climate-state":
			if m.cur.AirConditioning == nil {
				out[name] = dash
				continue
			}
			out[name] = plugin.TextValue(m.climateState())
		case "climate-temperature":
			c := m.cur.AirConditioning
			if c == nil || c.Target.Value == nil {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(*c.Target.Value)
		case "climate-reach":
			c := m.cur.AirConditioning
			if c == nil {
				out[name] = dash
				continue
			}
			if t, ok := m.time(c.ReachAt); ok {
				out[name] = plugin.TimestampValue(t)
				continue
			}
			out[name] = dash
		case "profiles":
			out[name] = plugin.TextValue(m.profileLines())
		case "captured":
			if s := m.capturedAt(); !s.IsZero() {
				out[name] = plugin.TimestampValue(s)
				continue
			}
			out[name] = dash
		default:
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	return out, nil
}

// carName is the configured name, or the VIN when the API has none.
func (m *myskoda) carName() string {
	if m.cur.Name != "" {
		return m.cur.Name
	}
	return m.cur.VIN
}

// remainingDuration is the time until the battery is full, from the API's
// minutes or the moment it says the charge ends. It answers only while the
// car charges and ignores a moment in the past.
func (m *myskoda) remainingDuration() (time.Duration, bool) {
	if !m.chargingInProgress() {
		return 0, false
	}
	c := m.cur.Charging
	if c.Status.RemainingMin != nil && *c.Status.RemainingMin > 0 {
		return time.Duration(*c.Status.RemainingMin) * time.Minute, true
	}
	if t, ok := m.time(c.Status.FullyChargedAt); ok && t.After(m.req.Now) {
		return t.Sub(m.req.Now), true
	}
	return 0, false
}

// finishAt returns the moment the battery is full while the car charges.
func (m *myskoda) finishAt() (time.Time, bool) {
	if !m.chargingInProgress() {
		return time.Time{}, false
	}
	c := m.cur.Charging
	if c.Status.RemainingMin != nil && *c.Status.RemainingMin > 0 {
		return m.req.Now.Add(time.Duration(*c.Status.RemainingMin) * time.Minute), true
	}
	if t, ok := m.time(c.Status.FullyChargedAt); ok && t.After(m.req.Now) {
		return t, true
	}
	return time.Time{}, false
}

// finishPhrase names the full-charge moment for the car charging line.
func (m *myskoda) finishPhrase() string {
	t, ok := m.finishAt()
	if !ok {
		return ""
	}
	t = t.In(m.loc)
	now := m.req.Now.In(m.loc)
	switch {
	case sameDate(t, now):
		return m.t("fertig um ", "full at ") + t.Format("15:04")
	case sameDate(t, now.AddDate(0, 0, 1)):
		return m.t("fertig morgen ", "full tomorrow ") + t.Format("15:04")
	default:
		return m.t("fertig ", "full ") + t.Format("02.01. 15:04")
	}
}

// parkingText is the address of the parked car, or that it is moving.
func (m *myskoda) parkingText() string {
	p := m.cur.ParkingPosition
	if p == nil {
		return m.t("Keine Position", "No position")
	}
	if p.State == "IN_MOTION" {
		return m.t("Unterwegs", "In motion")
	}
	if strings.TrimSpace(p.Address) != "" {
		return strings.TrimSpace(p.Address)
	}
	return m.t("Geparkt", "Parked")
}

// capturedAt is the time the vehicle sent the newest part of its state.
func (m *myskoda) capturedAt() time.Time {
	var newest time.Time
	for _, s := range []string{m.capturedOfCharging(), m.capturedOfParking()} {
		if t, ok := m.time(s); ok && t.After(newest) {
			newest = t
		}
	}
	return newest
}

func (m *myskoda) capturedOfCharging() string {
	if m.cur.Charging == nil {
		return ""
	}
	return m.cur.Charging.Captured
}

func (m *myskoda) capturedOfParking() string {
	if m.cur.ParkingPosition == nil {
		return ""
	}
	return m.cur.ParkingPosition.Captured
}

// profileLines writes one line per charging profile: name, target and the
// times. The profile of the moment carries a star.
func (m *myskoda) profileLines() string {
	list := m.profileList(5)
	if len(list) == 0 {
		return m.t("Keine Ladepläne", "No charging plans")
	}
	current := m.currentProfile()
	lines := make([]string, 0, len(list))
	for _, p := range list {
		name := p.Name
		if current != nil && current.Name == p.Name {
			name = "* " + name
		}
		line := name
		if p.Settings.TargetSoC != nil {
			line += fmt.Sprintf(" %d %%", *p.Settings.TargetSoC)
		}
		if times := m.profileTimes(p); times != "" {
			line += " " + times
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
