package main

import (
	"fmt"

	"github.com/maehld/paperboy/sdk/plugin"
)

// valueEntry is one selectable row of the values widget. Its key is also the
// name of the value on a text page.
type valueEntry struct{ key, de, en string }

var valueEntries = []valueEntry{
	{"outside", "Außen", "Outside"},
	{"room", "Raum", "Room"},
	{"room_target", "Raumsoll", "Room setpoint"},
	{"flow", "Vorlauf", "Flow"},
	{"flow_target", "Vorlauf-Soll", "Flow target"},
	{"dhw", "Warmwasser", "DHW"},
	{"dhw_target", "Warmwasser-Soll", "DHW target"},
	{"return", "Rücklauf", "Return"},
	{"boiler", "Kessel", "Boiler"},
	{"burner", "Brenner", "Burner"},
	{"program", "Programm", "Program"},
	{"state", "Status", "State"},
	{"error", "Störung", "Error"},
	{"curve_slope", "Steigung", "Slope"},
	{"curve_shift", "Verschiebung", "Shift"},
	{"model", "Anlage", "Device"},
	{"updated", "Stand", "Data"},
}

// defaultValueKeys are the rows of the values widget without an explicit
// selection: the temperatures of a circuit plus the room setpoint.
var defaultValueKeys = []any{"outside", "flow", "room", "room_target", "dhw", "return", "boiler"}

// valueEnum lists the keys for the arg schema, so the editor offers a check
// box per value.
func valueEnum() []any {
	out := make([]any, len(valueEntries))
	for i, v := range valueEntries {
		out[i] = v.key
	}
	return out
}

// valueLabels names the keys for the editor in the configured language. The
// page keeps the keys, so the labels are only display text.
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

// valueLabel names one row in the configured language.
func (v *vicare) valueLabel(entry valueEntry) string {
	if v.lang == "de" {
		return entry.de
	}
	return entry.en
}

// valueKeys reads the selected values: an absent arg means the default set,
// while an explicit empty list (the editor's "None") stays empty.
func (v *vicare) valueKeys(w plugin.WidgetRequest) []string {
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

// valueFact formats one row of the values widget. A missing value leaves the
// row out.
func (v *vicare) valueFact(key string, circuit int) (fact, bool) {
	entry, ok := valueByKey[key]
	if !ok {
		return fact{}, false
	}
	label := v.valueLabel(entry)
	c := v.circuit(circuit)
	switch key {
	case "outside":
		if v.cur.Outside == nil {
			return fact{}, false
		}
		return fact{label, v.tempText(v.cur.Outside)}, true
	case "room":
		if c == nil || c.Room == nil {
			return fact{}, false
		}
		return fact{label, v.tempText(c.Room)}, true
	case "room_target":
		if c == nil || c.RoomTarget == nil {
			return fact{}, false
		}
		return fact{label, v.tempText(c.RoomTarget)}, true
	case "flow":
		if c == nil || c.Supply == nil {
			return fact{}, false
		}
		return fact{label, v.tempText(c.Supply)}, true
	case "flow_target":
		if t := v.autoFlowTarget(c); t != nil {
			return fact{label, v.tempText(t)}, true
		}
		return fact{}, false
	case "dhw":
		if v.cur.DHW == nil || v.cur.DHW.Temp == nil {
			return fact{}, false
		}
		return fact{label, v.tempText(v.cur.DHW.Temp)}, true
	case "dhw_target":
		if v.cur.DHW == nil || v.cur.DHW.Target == nil {
			return fact{}, false
		}
		return fact{label, v.tempText(v.cur.DHW.Target)}, true
	case "return":
		if v.cur.Return == nil {
			return fact{}, false
		}
		return fact{label, v.tempText(v.cur.Return)}, true
	case "boiler":
		if v.cur.Boiler == nil {
			return fact{}, false
		}
		return fact{label, v.tempText(v.cur.Boiler)}, true
	case "burner":
		active := false
		switch {
		case v.cur.Burner != nil:
			label, active = v.t("Brenner", "Burner"), v.cur.Burner.Active
		case v.cur.Compressor != nil:
			label, active = v.t("Kompressor", "Compressor"), v.cur.Compressor.Active
		default:
			return fact{}, false
		}
		state := v.t("Aus", "Off")
		if active {
			state = v.t("An", "On")
		}
		return fact{label, state}, true
	case "program":
		if c == nil || c.Program == "" {
			return fact{}, false
		}
		return fact{label, v.programName(c.Program)}, true
	case "state":
		state := v.t("OK", "OK")
		if v.stateKey() == "error" {
			state = v.t("Fehler", "Error")
		}
		return fact{label, state}, true
	case "error":
		value := v.t("keine", "none")
		if len(v.cur.Errors) > 0 {
			e := v.cur.Errors[0]
			value = v.join(e.Code, e.Description)
		}
		return fact{label, value}, true
	case "curve_slope":
		if c == nil || c.Curve == nil {
			return fact{}, false
		}
		return fact{label, v.num(c.Curve.Slope, 1)}, true
	case "curve_shift":
		if c == nil || c.Curve == nil {
			return fact{}, false
		}
		return fact{label, v.num(c.Curve.Shift, 0) + " K"}, true
	case "model":
		if v.curModel == "" {
			return fact{}, false
		}
		return fact{label, v.curModel}, true
	case "updated":
		age := v.dataAge()
		if age == "" {
			return fact{}, false
		}
		return fact{label, age}, true
	}
	return fact{}, false
}

// textValueKeys are the values that name text rather than a number, so the
// shared values widget draws them in the detail role.
var textValueKeys = map[string]bool{
	"burner": true, "program": true, "state": true, "error": true,
	"model": true, "updated": true,
}

// Values answers the declared values of a text page from the last snapshot
// (ADR 0111). A value the device did not report becomes a dash.
func (v *vicare) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	dash := plugin.TextValue("–")
	number := func(f *float64) plugin.Value {
		if f == nil {
			return dash
		}
		return plugin.NumberValue(*f)
	}
	out := make(map[string]plugin.Value, len(req.Values))
	for _, name := range req.Values {
		c := v.circuit(0)
		switch name {
		case "outside":
			out[name] = number(v.cur.Outside)
		case "room":
			if c == nil {
				out[name] = dash
				continue
			}
			out[name] = number(c.Room)
		case "room_target":
			if c == nil {
				out[name] = dash
				continue
			}
			out[name] = number(c.RoomTarget)
		case "flow":
			if c == nil {
				out[name] = dash
				continue
			}
			out[name] = number(c.Supply)
		case "flow_target":
			if c == nil {
				out[name] = dash
				continue
			}
			if t := v.autoFlowTarget(c); t != nil {
				out[name] = plugin.NumberValue(*t)
				continue
			}
			out[name] = dash
		case "dhw":
			if v.cur.DHW == nil {
				out[name] = dash
				continue
			}
			out[name] = number(v.cur.DHW.Temp)
		case "dhw_target":
			if v.cur.DHW == nil {
				out[name] = dash
				continue
			}
			out[name] = number(v.cur.DHW.Target)
		case "return":
			out[name] = number(v.cur.Return)
		case "boiler":
			out[name] = number(v.cur.Boiler)
		case "burner":
			if s := v.burnerState(); s != "" {
				out[name] = plugin.TextValue(s)
				continue
			}
			out[name] = dash
		case "program":
			if c == nil || c.Program == "" {
				out[name] = dash
				continue
			}
			out[name] = plugin.TextValue(v.programName(c.Program))
		case "state":
			out[name] = plugin.EnumValue(v.stateKey())
		case "error":
			if len(v.cur.Errors) == 0 {
				out[name] = dash
				continue
			}
			e := v.cur.Errors[0]
			text := v.join(e.Code, e.Description)
			if text == "" {
				out[name] = dash
				continue
			}
			out[name] = plugin.TextValue(text)
		case "curve_slope":
			if c == nil || c.Curve == nil {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(c.Curve.Slope)
		case "curve_shift":
			if c == nil || c.Curve == nil {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(c.Curve.Shift)
		case "model":
			if v.curModel == "" {
				out[name] = dash
				continue
			}
			out[name] = plugin.TextValue(v.curModel)
		case "updated":
			if v.cur.Updated.IsZero() {
				out[name] = dash
				continue
			}
			out[name] = plugin.TimestampValue(v.cur.Updated)
		default:
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	return out, nil
}
