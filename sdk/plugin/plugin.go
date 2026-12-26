// Package plugin is the protocol between Paperboy and its plugins (ADR 0049).
//
// A plugin is a long-running program that provides widgets: named pieces of a
// page such as "agenda" or "chart". Paperboy starts the plugin once and
// writes requests to its standard input, one JSON object per line; the plugin
// answers each request with one line on standard output that carries the same
// id. Between answers it may send events, such as "changed" when its data
// moved on. The plugin ends when standard input closes.
//
// Requests:
//
//   - "state": the stored state and blobs, once after configure; protocol 5
//     only (ADR 0081).
//   - "describe": the widgets the plugin offers, their arguments and the
//     plugin's configuration keys, for an editor.
//   - "render": draw widgets for an image display, each in exactly the given
//     pixel size and number of gray levels, returned as PNG.
//   - "values": the declared values a text page lays out (ADR 0111).
//
// Events: Paperboy sends {"event":"schedule","next_refresh":"..."} to tell a
// plugin when its data is next needed (ADR 0126). A plugin embeds Demand to
// receive the event and Wait to sleep until then.
//
// Plugins written in Go implement Handler, call Serve and draw with
// pkg/render, so widgets share the fonts and gray levels of Paperboy.
//
// Layout (ADR 0208): every render request carries each widget's native cell
// and a logical layout with the base text, padding and rule width. The
// request carries no ppi. Widgets size their texts relative to
// Request.TextPx(w) and draw their lines from Layout.RulePx, so two panels of
// the same size and text scale draw the same widget. A text display sends no
// layout.
//
// State (ADR 0081): a plugin keeps what it needs between restarts as JSON.
// Right after configure Paperboy sends one "state" request with the stored
// object and the declared blobs; every answer and event may return a new one
// in Message.State (missing = unchanged, null = forget it) and new
// Message.Blobs. Large values are declared in Description.Blobs and travel
// base64-coded. Paperboy stores both itself.
//
// Compatibility: the protocol changes only with a version and an ADR. Version
// 8 removed the text action; version 9 adds the schedule event, the enum value
// type and removes plan conditions; version 11 replaces the style block with
// the logical layout; version 12 adds the resolved row size; version 13 removes
// plugin actions; version 14 adds argument choices that depend on another
// argument; version 15 removes widget sizes and the Span type (ADR 0261);
// version 16 adds the optional next_change hint on a widget result and a value
// (ADR 0265). Version 17 adds validate_config, config_errors, ConfigValidator
// and Arg.secret (ADR 0267). Version 18 adds the recursive element schema of
// Arg: items, values, fields, one_of and title (ADR 0269). Version 19 adds
// preferred_width and preferred_height as editor hints (ADR 0274). Version 20
// adds the optional complete flag on a widget result and the FitRenderer
// interface (ADR 0280).
// Otherwise it grows additively. Paperboy accepts every plugin
// that speaks at least MinVersion,
// ignores fields it does not know, and a new version may add fields and
// actions without changing the meaning of the existing ones.
//
// Environment: a plugin process sees PAPERBOY_LANGUAGE and PAPERBOY_TIMEZONE,
// and it runs in the plugins directory.
package plugin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // embed IANA zones so a configured timezone needs no system tzdata

	"github.com/maehld/paperboy/sdk/render"
)

// Version is the protocol version a request carries. Version 3 (ADR 0050)
// added page.ppi and style.text_px and dropped style.text_size. Version 4
// (ADR 0057) added actions: describe.actions, the actions and action requests,
// and action results. Version 5 (ADR 0081) added the plugin state and blobs:
// the state request, Message.state, describe.blobs and the blobs of answers.
// Version 6 (ADR 0103) added conditions, which version 9 removes again in
// favour of enum values (ADR 0127). Version 7 (ADR 0111) added values:
// describe.values, the values request and Message.values, with arguments per
// value and the request's value_args (ADR 0120), and the unit progression of
// a value (ADR 0122). Version 8 (ADR 0125) removed the text action:
// ActionText, the Texter interface, Result.lines, WidgetRequest.scroll and the
// text display kind of a widget are gone. Version 9 (ADR 0126, 0127) adds the
// inbound schedule event, the enum value type and the labels a text cell may
// carry, and removes the conditions request and describe.conditions. Version
// 10 (ADR 0165) added the complete action options with an active flag; version
// 13 (ADR 0224) removes plugin actions and their requests. Version 11 (ADR
// 0208) replaces the style block with the logical layout block and removes
// page.ppi. Version 12 (ADR 0218) adds the resolved row size row_px to the
// layout, so a display type's row density decides the size instead of the
// cell. The device status inside server_status grows without a version change,
// because only the built-in plugin receives it (ADR 0115, 0163). Version 14
// (ADR 0231) adds DependsOn and EnumBy to an argument, so the choices of one
// argument follow the value of another. Version 15 (ADR 0261) removes the
// widget sizes field and the Span type. Version 16 (ADR 0265) adds the
// optional next_change hint to a widget result and a value, and the optional
// NextChanger interface for rendered widgets. Version 17 (ADR 0267) adds the
// optional validate_config request, Message.config_errors, the ConfigValidator
// interface and Arg.secret for config keys the editor must not echo. Version
// 18 (ADR 0269) adds the recursive Arg schema for list items, map values,
// object fields and one-of choices. Version 19 (ADR 0274) adds the optional
// preferred_width and preferred_height hints to a widget description. Version
// 20 (ADR 0280) adds the optional complete flag on a widget result and the
// FitRenderer interface.
// Plugins report the version in every answer (Message.Version); Paperboy
// refuses a plugin that speaks less than MinVersion (ADR 0081).
const Version = 20

// MinVersion is the oldest protocol Paperboy accepts. Version 13 removes
// plugin actions: the requests and the interfaces are gone. Rebuild every
// plugin against this SDK (ADR 0224).
const MinVersion = 13

// Actions of a request.
const (
	ActionConfigure = "configure"
	ActionLoadState = "state" // the stored state and blobs, once after configure (protocol 5)
	ActionDescribe  = "describe"
	ActionRender    = "render"
	// ActionValues asks for declared values a text page lays out (ADR 0111).
	ActionValues = "values"
	// ActionValidateConfig checks a candidate config without network, state or
	// background work (ADR 0267).
	ActionValidateConfig = "validate_config"
)

// EventChanged tells Paperboy that widgets are out of date.
const EventChanged = "changed"

// EventSchedule tells a plugin when Paperboy next needs its data (ADR 0126).
// Paperboy sends it only to a plugin that reports protocol 9 or newer.
const EventSchedule = "schedule"

// Request is one line Paperboy writes to standard input.
type Request struct {
	ID       string          `json:"id"`
	Version  int             `json:"version"`
	Action   string          `json:"action"`
	Language string          `json:"language,omitempty"` // "de" or "en"
	Timezone string          `json:"timezone,omitempty"` // IANA name
	Now      time.Time       `json:"now"`
	Config   map[string]any  `json:"config,omitempty"` // configure only
	Levels   int             `json:"levels,omitempty"` // render: gray levels of the display; the canvas falls back to 2, 4 or 16
	Page     PageInfo        `json:"page"`
	Widgets  []WidgetRequest `json:"widgets,omitempty"`
	Device   *DeviceInfo     `json:"device,omitempty"`
	// ServerStatus is Paperboy's own view of the devices: the device the
	// request is for and the devices the page names. It is a privileged
	// object, separate from the page data, and only the built-in plugin
	// receives it for now (ADR 0115).
	ServerStatus *ServerStatus `json:"server_status,omitempty"`
	// Values are the declared value keys a values request asks for; one
	// request per plugin, page and argument set covers every key of that page
	// (ADR 0111, 0120). ValueArgs carries the arguments of that set.
	Values []string `json:"values,omitempty"`
	// ValueArgs are the arguments of every value in Values (ADR 0120). A
	// values request carries one set, because its answer is keyed by name.
	// A value that declares args reads and checks them here.
	ValueArgs Values `json:"value_args,omitempty"`
	// State is the JSON object the plugin stored last time; missing when it
	// has none. It arrives with the state request, once after configure
	// (ADR 0081).
	State json.RawMessage `json:"state,omitempty"`
	// Blobs are the files a plugin keeps besides its state, base64 in JSON.
	// They arrive with the state request only, because they can be large.
	Blobs map[string][]byte `json:"blobs,omitempty"`
}

// DeviceInfo identifies the display a request is meant for.
type DeviceInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Hardware string `json:"hardware,omitempty"` // firmware target, e.g. sticky
}

// ServerStatus is Paperboy's privileged view of the devices. It reaches only
// the built-in plugin for now, so a plugin process with a cached widget
// cannot show stale rows (ADR 0115). It carries no key, MAC or address.
type ServerStatus struct {
	// CurrentDeviceStatus is the device the request is for; nil in a preview
	// without one.
	CurrentDeviceStatus *DeviceStatus `json:"current_device_status,omitempty"`
	// SelectedDevicesStatus holds only the devices a page names in its widget
	// arguments, keyed by id. It does not list every configured device.
	SelectedDevicesStatus map[string]DeviceStatus `json:"selected_devices_status,omitempty"`
}

// DeviceStatus is one device in a ServerStatus, from the dashboard's point of
// view.
type DeviceStatus struct {
	ID       string `json:"id"`
	Display  string `json:"display,omitempty"`  // display type name
	Plan     string `json:"plan,omitempty"`     // plan file
	Hardware string `json:"hardware,omitempty"` // firmware target, e.g. sticky
	Firmware string `json:"firmware,omitempty"`
	// Status is ok, late, never, unregistered or unknown. "unknown" names an
	// id a widget asked for that no device file has.
	Status   string         `json:"status"`
	LastSeen time.Time      `json:"last_seen,omitempty"`
	SeenS    int64          `json:"seen_s,omitempty"` // seconds since the last contact; -1 when unknown
	Power    string         `json:"power,omitempty"`  // battery or mains
	RSSI     string         `json:"rssi,omitempty"`
	Battery  *BatteryStatus `json:"battery,omitempty"`
	// RuntimeS is the estimated battery runtime in seconds, 0 while there is
	// no estimate or the device runs on mains.
	RuntimeS int64 `json:"runtime_s,omitempty"`
	// RuntimeSpanS is the data behind the estimate, in seconds.
	RuntimeSpanS int64  `json:"runtime_span_s,omitempty"`
	Page         string `json:"page,omitempty"`      // last page or notice
	PageKind     string `json:"page_kind,omitempty"` // page, notice or battery
	Error        string `json:"error,omitempty"`     // last render or plan error
	// Readings are the last measured values of the device, keyed by the name
	// of Paperboy's reading catalog, e.g. temperature and humidity (ADR 0134).
	// A device without a reading has no entry.
	Readings map[string]Reading `json:"readings,omitempty"`
}

// Reading is one measured value of a device: a bare number and the moment it
// was taken (ADR 0134). The reading catalog of Paperboy owns name, unit and
// precision, so the protocol carries no presentation and one value keeps one
// spelling.
type Reading struct {
	Value float64   `json:"value"`
	Taken time.Time `json:"taken,omitempty"`
}

// BatteryStatus is the last battery reading of a device.
type BatteryStatus struct {
	Volts    float64  `json:"volts,omitempty"`
	Percent  *float64 `json:"percent,omitempty"`
	MAH      *float64 `json:"mah,omitempty"`
	MA       *float64 `json:"ma,omitempty"`
	Charging bool     `json:"charging,omitempty"`
	Level    string   `json:"level,omitempty"` // "", warn or critical
}

// CellSize is the native size of a widget cell in panel pixels.
type CellSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Units is the text budget of a cell in base-text cells. A widget that wants
// to fill a cell with rows or columns reads this instead of a density.
type Units struct {
	Columns int `json:"columns"`
	Rows    int `json:"rows"`
}

// Layout carries the page's logical layout so widgets match each other
// (ADR 0208). One logical pixel is one panel pixel. The request carries no
// ppi; a widget sizes its text from BodyPx and its lines from PaddingPx and
// RulePx. RowPx is the display type's resolved row size, so every list on a
// page draws the same rows (ADR 0218).
type Layout struct {
	Cell      CellSize `json:"cell"`
	BodyPx    float64  `json:"body_px"`    // base text height, px
	RowPx     float64  `json:"row_px"`     // row text height of the display type, px
	PaddingPx int      `json:"padding_px"` // inner margin of a widget, px
	RulePx    int      `json:"rule_px"`    // separator line width, px, at least 1
	Units     Units    `json:"units"`      // text budget in base-text cells
}

// PageInfo describes the page a widget is drawn for.
type PageInfo struct {
	Title  string `json:"title,omitempty"`
	Number int    `json:"number"` // 1-based position in the plan rule
	Count  int    `json:"count"`
	Width  int    `json:"width"`  // pixels or columns of the whole display
	Height int    `json:"height"` // pixels or rows of the whole display
}

// WidgetRequest asks for one widget in an exact cell with the page's logical
// layout. The cell's native size lives in Layout.Cell.
type WidgetRequest struct {
	Widget string         `json:"widget"`
	Layout Layout         `json:"layout"`
	Args   map[string]any `json:"args,omitempty"`
}

// Message is one line a plugin prints: the answer to request ID, or an event
// when ID is empty.
type Message struct {
	ID string `json:"id,omitempty"`
	// Version is the protocol version the plugin speaks. Handle fills it; a
	// plugin written by hand must set it, and a missing version counts as one
	// from before the field existed (ADR 0058).
	Version int    `json:"version,omitempty"`
	Error   string `json:"error,omitempty"` // the request failed as a whole
	// ConfigErrors are the invalid config values an answer to validate_config
	// reports (ADR 0267). A missing key binds the message to the whole form.
	ConfigErrors []ConfigError `json:"config_errors,omitempty"`
	Widgets      []Result      `json:"widgets,omitempty"`
	// Values is the answer to a values request, keyed by the requested name
	// (ADR 0111). A missing name is an error for that cell.
	Values      map[string]Value `json:"values,omitempty"`
	MaxAge      int              `json:"max_age,omitempty"` // seconds the results stay valid; 0 = Paperboy's default
	Description *Description     `json:"description,omitempty"`
	Event       string           `json:"event,omitempty"`
	Changed     []string         `json:"changed,omitempty"` // widgets of a "changed" event; empty = all
	// State is the JSON object to store for the next start (ADR 0081). A
	// missing field means unchanged, a null value forgets the stored state.
	State *json.RawMessage `json:"state,omitempty"`
	// Blobs are changed files to store, base64 in JSON; missing = unchanged.
	Blobs map[string][]byte `json:"blobs,omitempty"`
}

// Result is one widget: a PNG, or an error.
type Result struct {
	PNG   []byte `json:"png,omitempty"` // base64 in JSON
	Error string `json:"error,omitempty"`
	// NextChange is the earliest moment the widget output may change, as an
	// RFC 3339 timestamp (ADR 0265). It is optional advice: Paperboy uses
	// it only to shorten the device sleep and never extends it.
	NextChange *string `json:"next_change,omitempty"`
	// Complete reports whether the widget drew all its content at this cell
	// size (ADR 0280). Missing means the plugin does not say.
	Complete *bool `json:"complete,omitempty"`
}

// Description is the answer to describe.
type Description struct {
	Title string `json:"title"`
	// Version is the plugin's own version, e.g. from a VERSION file next to
	// its source. Paperboy compares it with the file name of the program and
	// logs a mismatch (ADR 0075); empty means the plugin does not say.
	Version string       `json:"version,omitempty"`
	Widgets []WidgetInfo `json:"widgets"`
	// Values are the data keys a text page may lay out (ADR 0111). A page
	// asks for them with the values request.
	Values []ValueSpec    `json:"values,omitempty"`
	Config map[string]Arg `json:"config,omitempty"` // keys of the plugin's config section
	// Blobs names the files the plugin keeps besides its state, e.g.
	// "render.png" (ADR 0081). Paperboy stores them under blobs/ of the
	// plugin's directory and logs files it does not expect.
	Blobs []string `json:"blobs,omitempty"`
}

// Kinds of displays a widget supports. Every widget is for an image display;
// a text page is built from values (ADR 0111, 0125).
const (
	KindImage = "image"
)

// WidgetInfo describes one widget. ADR 0280 removed the static size hints;
// the editor measures the minimum and preferred sizes with render probes.
type WidgetInfo struct {
	Widget string         `json:"widget"`
	Title  string         `json:"title"`
	Kinds  []string       `json:"kinds"` // image
	Args   map[string]Arg `json:"args,omitempty"`
}

// Kinds of values (ADR 0111). The type is what Paperboy formats for a text
// page; a value is data, not text.
const (
	ValueNumber    = "number"
	ValueText      = "text"
	ValueDuration  = "duration" // seconds
	ValueTimestamp = "timestamp"
	ValueDirection = "direction" // 1 up, 0 flat, -1 down
	ValueEnum      = "enum"      // one key of ValueSpec.Enum (ADR 0127)
)

// Kinds of a value declaration. Only single values exist in protocol 7; list
// is reserved for the records of a later version (ADR 0111).
const (
	ValueKindValue = "value"
	ValueKindList  = "list"
)

// ValueSpec describes one value a plugin declares.
type ValueSpec struct {
	Name  string `json:"name"`  // the key in a page and in the values answer
	Title string `json:"title"` // display name for editors
	// Type is number, text, duration, timestamp, direction or enum.
	Type string `json:"type"`
	// Enum lists the allowed keys of an enum value (ADR 0127). Paperboy
	// rejects an answer that names another key. The keys carry no labels
	// here: a text cell shows its own label per key.
	Enum []string `json:"enum,omitempty"`
	// Unit is the base unit a plugin answers a number in, e.g. "W". A page
	// may override the text or hide it with "none" (ADR 0122).
	Unit string `json:"unit,omitempty"`
	// Precision is the number of decimals of the base unit.
	Precision int `json:"precision,omitempty"`
	// Progression are the larger units Paperboy may show the value in, in
	// order, e.g. kW and MW for a base unit of W (ADR 0122). Paperboy rounds
	// the value with a step's precision and takes the largest step whose
	// rounded absolute value is at least 1. Empty means the value always
	// stays in its base unit.
	Progression []UnitStep `json:"progression,omitempty"`
	// Kind is value (default) or list; protocol 7 only answers values.
	Kind string `json:"kind,omitempty"`
	// Args are the arguments the value reads, with the same shape as a
	// widget's arguments (ADR 0055, 0120). Empty means the value takes none.
	Args map[string]Arg `json:"args,omitempty"`
}

// UnitStep is one larger unit of a value's progression (ADR 0122).
type UnitStep struct {
	Unit      string  `json:"unit"`      // e.g. "kW"
	Factor    float64 `json:"factor"`    // to the base unit, e.g. 1000
	Precision int     `json:"precision"` // decimals in this step
}

// Value is one answer of a values request. Exactly one field is set; the
// matching one follows ValueSpec.Type. The pointers keep a zero number and an
// empty text apart from an absent field.
type Value struct {
	Number    *float64 `json:"number,omitempty"`
	Text      *string  `json:"text,omitempty"`
	Duration  *int64   `json:"duration,omitempty"`  // seconds
	Timestamp *string  `json:"timestamp,omitempty"` // RFC 3339
	Direction *int     `json:"direction,omitempty"` // 1 up, 0 flat, -1 down
	Enum      *string  `json:"enum,omitempty"`      // one key of ValueSpec.Enum
	// NextChange is the earliest moment the value may change, as an RFC 3339
	// timestamp (ADR 0265). It is optional advice next to the value type;
	// Paperboy uses it only to shorten the device sleep and never extends it.
	NextChange *string `json:"next_change,omitempty"`
}

// NumberValue returns a value of type number.
func NumberValue(f float64) Value { return Value{Number: &f} }

// TextValue returns a value of type text.
func TextValue(s string) Value { return Value{Text: &s} }

// DurationValue returns a value of type duration, in seconds.
func DurationValue(d time.Duration) Value {
	s := int64(d / time.Second)
	return Value{Duration: &s}
}

// TimestampValue returns a value of type timestamp.
func TimestampValue(t time.Time) Value {
	s := t.Format(time.RFC3339)
	return Value{Timestamp: &s}
}

// DirectionValue returns a trend direction: 1 up, 0 flat, -1 down.
func DirectionValue(d int) Value { return Value{Direction: &d} }

// EnumValue returns a value of type enum, one key of the declaration's Enum.
func EnumValue(key string) Value { return Value{Enum: &key} }

// WithNextChange attaches a change hint to v (ADR 0265). A zero time returns
// v unchanged.
func (v Value) WithNextChange(t time.Time) Value {
	if t.IsZero() {
		return v
	}
	s := t.Format(time.RFC3339)
	v.NextChange = &s
	return v
}

// NextChangeTime parses the optional change hint of a value answer.
func (v Value) NextChangeTime() (time.Time, bool) {
	return parseNextChange(v.NextChange)
}

// NextChangeTime parses the optional change hint of a widget result.
func (r Result) NextChangeTime() (time.Time, bool) {
	return parseNextChange(r.NextChange)
}

func parseNextChange(s *string) (time.Time, bool) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, *s)
	if err != nil || t.IsZero() {
		return time.Time{}, false
	}
	return t, true
}

// Type names the field a value carries, or "" when it carries none.
func (v Value) Type() string {
	switch {
	case v.Number != nil:
		return ValueNumber
	case v.Text != nil:
		return ValueText
	case v.Duration != nil:
		return ValueDuration
	case v.Timestamp != nil:
		return ValueTimestamp
	case v.Direction != nil:
		return ValueDirection
	case v.Enum != nil:
		return ValueEnum
	}
	return ""
}

// Time reads a timestamp value in loc.
func (v Value) Time(loc *time.Location) (time.Time, error) {
	if v.Timestamp == nil {
		return time.Time{}, errors.New("not a timestamp")
	}
	t, err := time.Parse(time.RFC3339, *v.Timestamp)
	if err != nil {
		return time.Time{}, fmt.Errorf("timestamp %q: %w", *v.Timestamp, err)
	}
	if loc != nil {
		t = t.In(loc)
	}
	return t, nil
}

// ErrUnknownValue is returned for a value name a plugin does not declare.
var ErrUnknownValue = errors.New("unknown value")

// Arg describes one argument or configuration key.
type Arg struct {
	// Type is string, int, float, bool, duration, list, map, object or one_of
	// (ADR 0269). The list, map and object types carry their element schema;
	// one_of lists alternatives in OneOf.
	Type  string `json:"type"`
	Title string `json:"title,omitempty"` // label of one choice or nested field
	// Order places a config field before keys without an order (ADR 0269).
	// Smaller values come first; equal values sort by key.
	Order   int `json:"order,omitempty"`
	Default any `json:"default,omitempty"`
	// Required marks a fixed key or object field that must be set.
	Required bool `json:"required,omitempty"`
	// Secret marks a string config key whose literal value the editor must not
	// show (ADR 0267). A pure ${VAR} reference is not a secret.
	Secret      bool   `json:"secret,omitempty"`
	Description string `json:"description,omitempty"`
	// Items describes each element of a list (ADR 0269). Without it a list
	// keeps the legacy acceptance of a single string, map or unchecked list.
	Items *Arg `json:"items,omitempty"`
	// Values describes each value of a map with arbitrary string keys.
	Values *Arg `json:"values,omitempty"`
	// Fields describes the fixed keys of an object.
	Fields map[string]Arg `json:"fields,omitempty"`
	// OneOf lists the alternatives of a one_of argument.
	OneOf []Arg `json:"one_of,omitempty"`
	// Enum lists the allowed values, if there is a fixed set (ADR 0055);
	// for a list, the allowed elements. A plugin may compute them from its
	// current data on every describe, as the calendar plugin does for its
	// calendar names. Optional: editors offer a choice,
	// Check and Handle reject other values.
	Enum []any `json:"enum,omitempty"`
	// EnumLabels names the values for the editor, keyed by fmt.Sprint of the
	// value. The stored value stays the key, so a missing or renamed label
	// never changes the page; without labels the editor shows the key.
	EnumLabels map[string]string `json:"enum_labels,omitempty"`
	// DependsOn names another scalar argument (string, int, float, bool or
	// duration) of the same widget or value. When it is set, EnumBy maps each
	// value of that argument, keyed by fmt.Sprint, to the allowed values of
	// this argument (ADR 0231). An absent dependency uses the default of its
	// declaration.
	DependsOn string `json:"depends_on,omitempty"`
	// EnumBy holds the allowed values per value of DependsOn. For a list, each
	// entry lists the allowed elements. A non-nil map without an entry for the
	// dependency value allows no value except an empty list. A nil map falls
	// back to Enum.
	EnumBy map[string][]any `json:"enum_by,omitempty"`
}

// Allows reports whether value (or, for a list, each element) is one of the
// arg's Enum values; any value is allowed without an Enum.
func (a Arg) Allows(value any) bool {
	if len(a.Enum) == 0 {
		return true
	}
	if list, ok := value.([]any); ok {
		for _, e := range list {
			if !a.Allows(e) {
				return false
			}
		}
		return true
	}
	s := fmt.Sprint(value)
	for _, e := range a.Enum {
		if fmt.Sprint(e) == s {
			return true
		}
	}
	return false
}

// choicesFor returns the choices of an argument for the sibling values v. A
// nil, false result means the arg declares no choices and any value is allowed.
func (a Arg) choicesFor(v Values, known map[string]Arg) ([]any, bool, any) {
	if a.EnumBy != nil {
		dep := a.DependsOn
		value, ok := v[dep]
		if !ok {
			if da, found := known[dep]; found && da.Default != nil {
				value, ok = da.Default, true
			}
		}
		if !ok {
			return nil, true, nil
		}
		return a.EnumBy[fmt.Sprint(value)], true, value
	}
	if len(a.Enum) > 0 {
		return a.Enum, true, nil
	}
	return nil, false, nil
}

func allowsChoices(choices []any, value any) bool {
	if list, ok := value.([]any); ok {
		for _, e := range list {
			if !allowsChoice(choices, e) {
				return false
			}
		}
		return true
	}
	return allowsChoice(choices, value)
}

func allowsChoice(choices []any, value any) bool {
	s := fmt.Sprint(value)
	for _, e := range choices {
		if fmt.Sprint(e) == s {
			return true
		}
	}
	return false
}

func choicesText(choices []any) string {
	parts := make([]string, len(choices))
	for i, e := range choices {
		parts[i] = fmt.Sprint(e)
	}
	return strings.Join(parts, ", ")
}

func (a Arg) enumText() string {
	return choicesText(a.Enum)
}

// CheckEnums rejects values outside the Enum of their arg or outside the
// EnumBy choices for the sibling value. Keys without a description are left
// alone.
func (v Values) CheckEnums(known map[string]Arg) error {
	names := make([]string, 0, len(v))
	for k := range v {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		a, ok := known[k]
		if !ok {
			continue
		}
		choices, constrained, dep := a.choicesFor(v, known)
		if !constrained || allowsChoices(choices, v[k]) {
			continue
		}
		if len(choices) == 0 && a.DependsOn != "" {
			if dep == nil {
				return fmt.Errorf("%s: %v is not available for %s", k, v[k], a.DependsOn)
			}
			return fmt.Errorf("%s: %v is not available for %s %v", k, v[k], a.DependsOn, dep)
		}
		return fmt.Errorf("%s: %v is not one of %s", k, v[k], choicesText(choices))
	}
	return nil
}

// Handler is implemented by a plugin.
type Handler interface {
	Describe() Description
	// Configure receives the plugin's config section once after the start.
	Configure(cfg Values, req *Request) error
	// Render draws one widget on a canvas of the requested size and palette.
	Render(req *Request, w WidgetRequest, canvas *image.Paletted) error
}

// Valuer is implemented by plugins whose values a text page lays out
// (ADR 0111). Values answers every name in req.Values; a name the plugin does
// not declare is an error. A value that declares args reads req.ValueArgs and
// checks them with Values.Check (ADR 0120).
type Valuer interface {
	Values(req *Request) (map[string]Value, error)
}

// NextChanger is implemented by plugins that report when a rendered widget may
// next change (ADR 0265). NextChange runs after a successful Render for that
// widget in the same request. The returned moment becomes the result's
// next_change; a zero time omits the hint. It is optional advice and never
// extends the device sleep.
type NextChanger interface {
	NextChange(req *Request, w WidgetRequest) time.Time
}

// FitRenderer is implemented by plugins that can say whether a render drew
// all content (ADR 0280). RenderFit draws like Render. known false means the
// plugin does not report completeness for that widget.
type FitRenderer interface {
	RenderFit(req *Request, w WidgetRequest, canvas *image.Paletted) (complete bool, known bool, err error)
}

// ConfigValidator is implemented by plugins that validate a candidate config
// for the editor (ADR 0267). ValidateConfig performs no network operation,
// writes no state or blob, starts no background work and changes nothing in
// the running plugin. It reads req.Config and returns ConfigErrors, or a plain
// error for a form-level message. An error meaning "invalid" is not a request
// failure; Handle copies it into Message.ConfigErrors.
type ConfigValidator interface {
	ValidateConfig(cfg Values, req *Request) error
}

// configValueTypeError checks the declared type of one config value.
func configValueTypeError(a Arg, v any) string {
	number := func() (float64, bool) {
		switch x := v.(type) {
		case int:
			return float64(x), true
		case int64:
			return float64(x), true
		case float64:
			return x, true
		case float32:
			return float64(x), true
		}
		return 0, false
	}
	switch a.Type {
	case "string":
		if _, ok := v.(string); !ok {
			return "expected a string"
		}
	case "int":
		x, ok := number()
		if !ok || math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x {
			return "expected a whole number"
		}
	case "float":
		x, ok := number()
		if !ok || math.IsNaN(x) || math.IsInf(x, 0) {
			return "expected a number"
		}
	case "bool":
		if _, ok := v.(bool); !ok {
			return "expected true or false"
		}
	case "duration":
		s, ok := v.(string)
		if !ok {
			return "expected a duration such as 15m"
		}
		if _, err := time.ParseDuration(s); err != nil {
			return "expected a duration such as 15m"
		}
	case "list":
		switch v.(type) {
		case []any, map[string]any, string:
		default:
			return "expected a list"
		}
	case "map":
		if _, ok := v.(map[string]any); !ok {
			return "expected a map"
		}
	case "object":
		if _, ok := v.(map[string]any); !ok {
			return "expected an object"
		}
	case "one_of":
		if len(a.OneOf) == 0 {
			return "expected one of the declared forms"
		}
	}
	return ""
}

// configArgError checks one value against a declaration and its nested schema.
// checkEnum is false for top-level keys, whose enum_by choices need the
// sibling values and are checked by CheckConfig.
func configArgError(a Arg, v any, checkEnum bool) string {
	if len(a.OneOf) > 0 {
		seen := map[string]bool{}
		var msgs []string
		for _, alt := range a.OneOf {
			msg := configArgError(alt, v, true)
			if msg == "" {
				return ""
			}
			if !seen[msg] {
				seen[msg] = true
				msgs = append(msgs, msg)
			}
		}
		if len(msgs) == 1 {
			return msgs[0]
		}
		return "expected one of: " + strings.Join(msgs, " or ")
	}
	if msg := configValueTypeError(a, v); msg != "" {
		return msg
	}
	switch a.Type {
	case "list":
		if a.Items != nil {
			items := []any{v}
			if list, ok := v.([]any); ok {
				items = list
			}
			for i, item := range items {
				if msg := configArgError(*a.Items, item, true); msg != "" {
					return fmt.Sprintf("entry %d: %s", i+1, msg)
				}
			}
		}
	case "map":
		if a.Values != nil {
			m := v.(map[string]any)
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if msg := configArgError(*a.Values, m[k], true); msg != "" {
					return fmt.Sprintf("entry %q: %s", k, msg)
				}
			}
		}
	case "object":
		m := v.(map[string]any)
		unknown := make([]string, 0)
		for k := range m {
			if _, ok := a.Fields[k]; !ok {
				unknown = append(unknown, k)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return fmt.Sprintf("unknown key %q", unknown[0])
		}
		names := make([]string, 0, len(a.Fields))
		for k := range a.Fields {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			field := a.Fields[k]
			value, ok := m[k]
			if !ok {
				if field.Required {
					return fmt.Sprintf("%s: is required", k)
				}
				continue
			}
			if msg := configArgError(field, value, true); msg != "" {
				return fmt.Sprintf("%s: %s", k, msg)
			}
		}
	}
	if checkEnum && len(a.Enum) > 0 && !allowsChoices(a.Enum, v) {
		return "is not one of " + choicesText(a.Enum)
	}
	return ""
}

// CheckConfig checks cfg against its declared keys: unknown keys, required
// keys, declared types and enum values. Every violation is a keyed
// ConfigError. ValidateConfig starts with it and adds the plugin's cross-field
// rules.
func CheckConfig(cfg Values, known map[string]Arg) ConfigErrors {
	var errs ConfigErrors
	unknown := make([]string, 0, len(cfg))
	for k := range cfg {
		if _, ok := known[k]; !ok {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	for _, k := range unknown {
		errs = append(errs, ConfigError{Key: k, Message: "unknown key"})
	}
	names := make([]string, 0, len(known))
	for k := range known {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		a := known[k]
		if _, ok := cfg[k]; a.Required && !ok {
			errs = append(errs, ConfigError{Key: k, Message: "is required"})
		}
	}
	for _, k := range names {
		a := known[k]
		v, ok := cfg[k]
		if !ok {
			continue
		}
		if msg := configArgError(a, v, false); msg != "" {
			errs = append(errs, ConfigError{Key: k, Message: msg})
			continue
		}
		choices, constrained, dep := a.choicesFor(cfg, known)
		if !constrained || allowsChoices(choices, v) {
			continue
		}
		if len(choices) == 0 && a.DependsOn != "" {
			if dep == nil {
				errs = append(errs, ConfigError{Key: k, Message: fmt.Sprintf("is not available for %s", a.DependsOn)})
			} else {
				errs = append(errs, ConfigError{Key: k, Message: fmt.Sprintf("is not available for %s %v", a.DependsOn, dep)})
			}
			continue
		}
		errs = append(errs, ConfigError{Key: k, Message: fmt.Sprintf("is not one of %s", choicesText(choices))})
	}
	return errs
}

// Preparer is implemented by plugins that set up shared state once per
// request, before its widgets.
type Preparer interface {
	Prepare(req *Request) error
}

// Starter is implemented by plugins with background work, such as refreshing
// their data. Start runs once after a successful configure; notify tells
// Paperboy that widgets changed (none = all).
type Starter interface {
	Start(ctx context.Context, notify func(widgets ...string))
}

// ConfigError is one message of validate_config (ADR 0267). Key names a
// config key and binds the message to its field. An empty key is a form-level
// message.
type ConfigError struct {
	Key     string `json:"key,omitempty"`
	Message string `json:"message"`
}

// String writes the key and the message for logs and errors.
func (e ConfigError) String() string {
	if e.Key == "" {
		return e.Message
	}
	if strings.HasPrefix(e.Message, e.Key+":") || strings.HasPrefix(e.Message, e.Key+" ") {
		return e.Message
	}
	return e.Key + ": " + e.Message
}

// ConfigErrors is the list of validation messages a ValidateConfig method
// returns as an error. Handle copies it into Message.ConfigErrors. Error joins
// the messages, so Configure keeps its error text.
type ConfigErrors []ConfigError

// Error implements error.
func (e ConfigErrors) Error() string {
	parts := make([]string, 0, len(e))
	for _, item := range e {
		parts = append(parts, item.String())
	}
	return strings.Join(parts, "; ")
}

// Ager is implemented by plugins that set how long Paperboy may reuse their
// results.
type Ager interface {
	MaxAge(req *Request) time.Duration
}

// Stater is implemented by plugins that keep state between restarts
// (protocol 5). LoadState receives the stored object and blobs once after
// configure; State returns the whole object to store, nil meaning "nothing
// changed" (ADR 0081). Paperboy stores it after every answer and event.
type Stater interface {
	LoadState(state json.RawMessage, blobs map[string][]byte) error
	State() json.RawMessage
}

// Blober is implemented by plugins that keep files besides their state, such
// as a downloaded image. Blobs returns the ones that changed since the last
// call, so the plugin must clear its dirty marks when it returns them; nil
// means unchanged (ADR 0081). Paperboy stores each valid name under blobs/.
type Blober interface {
	Blobs() map[string][]byte
}

// Serve answers requests from standard input until it closes and exits the
// process with status 1 on a broken stream.
func Serve(h Handler) {
	if err := ServeIO(context.Background(), h, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// maxLine is the largest protocol line ServeIO accepts. The state request
// carries up to 256 KiB of state and four 1 MiB blobs base64-coded, about
// 5.6 MiB (ADR 0081).
const maxLine = 8 << 20

// ServeIO is Serve with explicit streams. Requests are handled one at a time;
// events from Start may arrive in between.
func ServeIO(ctx context.Context, h Handler, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	enc := json.NewEncoder(out)
	send := func(m Message) error {
		mu.Lock()
		defer mu.Unlock()
		return enc.Encode(m)
	}
	started := false
	start := func() {
		if started {
			return
		}
		started = true
		if s, ok := h.(Starter); ok {
			s.Start(ctx, func(widgets ...string) {
				send(withState(h, Message{Version: Version, Event: EventChanged, Changed: widgets}))
			})
		}
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	for sc.Scan() {
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var head struct {
			ID    string `json:"id"`
			Event string `json:"event"`
		}
		if err := json.Unmarshal(line, &head); err != nil {
			if err := send(Message{Version: Version, Error: "invalid request: " + err.Error()}); err != nil {
				return err
			}
			continue
		}
		if head.ID == "" && head.Event != "" {
			var ev Event
			if err := json.Unmarshal(line, &ev); err != nil {
				continue // no id, so no answer; a broken event is ignored
			}
			if e, ok := h.(Eventer); ok {
				e.Event(ev)
			}
			continue
		}
		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
			if err := send(Message{Version: Version, Error: "invalid request: " + err.Error()}); err != nil {
				return err
			}
			continue
		}
		m := Handle(h, &req)
		// Send the answer before Start: background work can notify a change
		// at once, and the host must see the configure or state answer first.
		if err := send(m); err != nil {
			return err
		}
		if req.Action == ActionConfigure && m.Error == "" {
			// A plugin with state starts after the state request, so its
			// background work sees the restored state (ADR 0081).
			if _, ok := h.(Stater); !ok {
				start()
			}
		}
		if req.Action == ActionLoadState && m.Error == "" {
			start()
		}
	}
	return sc.Err()
}

// Handle answers one request. Serve uses it; Paperboy calls it directly for
// its built-in plugin. Every answer names the protocol version of this package,
// which is the version the plugin was built against.
func Handle(h Handler, req *Request) (m Message) {
	m.ID = req.ID
	m.Version = Version
	defer func() {
		if r := recover(); r != nil {
			m = Message{ID: req.ID, Version: Version, Error: fmt.Sprintf("panic: %v", r)}
		}
	}()
	if _, err := req.LoadLocation(); err != nil {
		m.Error = err.Error()
		return m
	}
	switch req.Action {
	case ActionConfigure:
		if err := h.Configure(Values(req.Config), req); err != nil {
			m.Error = err.Error()
		}
	case ActionLoadState:
		if s, ok := h.(Stater); ok {
			if err := s.LoadState(req.State, req.Blobs); err != nil {
				m.Error = err.Error()
			}
		}
	case ActionDescribe:
		d := h.Describe()
		m.Description = &d
	case ActionRender:
		results, err := handleWidgets(h, req)
		if err != nil {
			m.Error = err.Error()
			return m
		}
		m.Widgets = results
		if a, ok := h.(Ager); ok {
			m.MaxAge = int(a.MaxAge(req) / time.Second)
		}
	case ActionValues:
		handleValues(h, req, &m)
	case ActionValidateConfig:
		v, ok := h.(ConfigValidator)
		if !ok {
			m.Error = "plugin has no config validator"
			return m
		}
		if err := v.ValidateConfig(Values(req.Config), req); err != nil {
			var errs ConfigErrors
			if errors.As(err, &errs) && len(errs) > 0 {
				m.ConfigErrors = append([]ConfigError(nil), errs...)
			} else {
				m.ConfigErrors = []ConfigError{{Message: err.Error()}}
			}
		}
	default:
		m.Error = fmt.Sprintf("unknown action %q", req.Action)
	}
	if m.Error == "" && req.Action != ActionValidateConfig {
		m = withState(h, m)
	}
	return m
}

// withState attaches what the plugin wants stored to an answer or an event.
func withState(h Handler, m Message) Message {
	if st, ok := h.(Stater); ok {
		if data := st.State(); len(data) > 0 {
			raw := json.RawMessage(data)
			m.State = &raw
		}
	}
	if b, ok := h.(Blober); ok {
		if blobs := b.Blobs(); len(blobs) > 0 {
			m.Blobs = blobs
		}
	}
	return m
}

// CheckVersion reports whether the answering plugin speaks the protocol of
// this package. A plugin that names no version was built before the field
// existed and is refused as well, so that a stale zip fails loudly instead of
// being drawn with the wrong assumptions (ADR 0058).
func (m Message) CheckVersion() error {
	switch {
	case m.Version >= MinVersion:
		return nil
	case m.Version == 0:
		return fmt.Errorf("plugin reports no protocol version; rebuild it against protocol version %d", Version)
	default:
		return fmt.Errorf("plugin speaks protocol version %d; Paperboy needs at least %d", m.Version, MinVersion)
	}
}

func handleWidgets(h Handler, req *Request) ([]Result, error) {
	// Any tone count is accepted: render.NewCanvas falls back to the next
	// supported palette, so a display type with another count cannot fail a
	// plugin that was built before it (ADR 0107).
	if req.Levels < 1 || req.Levels > 256 {
		return nil, fmt.Errorf("levels %d: expected 1 to 256", req.Levels)
	}
	if p, ok := h.(Preparer); ok {
		if err := p.Prepare(req); err != nil {
			return nil, err
		}
	}
	out := make([]Result, 0, len(req.Widgets))
	args := map[string]map[string]Arg{}
	for _, wi := range h.Describe().Widgets {
		args[wi.Widget] = wi.Args
	}
	for _, w := range req.Widgets {
		if err := w.Arg().CheckEnums(args[w.Widget]); err != nil {
			out = append(out, Result{Error: err.Error()})
		} else {
			out = append(out, renderOne(h, req, w))
		}
	}
	return out, nil
}

// handleValues answers a values request (ADR 0111). A plugin without the
// Valuer interface has none, and a request without names is an error. Like a
// widget request it prepares the plugin first, because a values answer reads
// the same per-request snapshot a widget does.
func handleValues(h Handler, req *Request, m *Message) {
	v, ok := h.(Valuer)
	if !ok {
		m.Error = "this plugin has no values"
		return
	}
	if len(req.Values) == 0 {
		m.Error = "values: no names requested"
		return
	}
	if p, ok := h.(Preparer); ok {
		if err := p.Prepare(req); err != nil {
			m.Error = err.Error()
			return
		}
	}
	values, err := v.Values(req)
	if err != nil {
		m.Error = err.Error()
		return
	}
	if values == nil {
		values = map[string]Value{}
	}
	m.Values = values
	if a, ok := h.(Ager); ok {
		m.MaxAge = int(a.MaxAge(req) / time.Second)
	}
}

func renderOne(h Handler, req *Request, w WidgetRequest) (res Result) {
	defer func() {
		if r := recover(); r != nil {
			res = Result{Error: fmt.Sprintf("panic: %v", r)}
		}
	}()
	if w.Layout.Cell.Width < 1 || w.Layout.Cell.Height < 1 || w.Layout.Cell.Width > 4096 || w.Layout.Cell.Height > 4096 {
		return Result{Error: "invalid size"}
	}
	canvas := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, req.Levels)
	var complete *bool
	if fr, ok := h.(FitRenderer); ok {
		full, known, err := fr.RenderFit(req, w, canvas)
		if err != nil {
			return Result{Error: err.Error()}
		}
		if known {
			complete = &full
		}
	} else if err := h.Render(req, w, canvas); err != nil {
		return Result{Error: err.Error()}
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, canvas); err != nil {
		return Result{Error: err.Error()}
	}
	res = Result{PNG: buf.Bytes(), Complete: complete}
	if n, ok := h.(NextChanger); ok {
		if t := n.NextChange(req, w); !t.IsZero() {
			s := t.Format(time.RFC3339)
			res.NextChange = &s
		}
	}
	return res
}

// ErrUnknownWidget is returned for a widget name the plugin does not know.
var ErrUnknownWidget = errors.New("unknown widget")

// ErrTooSmall is returned by a widget whose cell leaves no room to draw in.
// Paperboy draws the error as the cell's hatched notice, so a widget that
// cannot draw anything says why instead of leaving the cell blank.
var ErrTooSmall = errors.New("cell too small")

// TooSmall reports that w's cell is too small for the widget.
func TooSmall(w WidgetRequest) error {
	return fmt.Errorf("%w: %dx%d", ErrTooSmall, w.Layout.Cell.Width, w.Layout.Cell.Height)
}

// LoadLocation returns the timezone of the request. An empty timezone uses
// the local one; an unknown name returns an explicit error.
func (r *Request) LoadLocation() (*time.Location, error) {
	if r.Timezone == "" {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return nil, fmt.Errorf("timezone %q: %w", r.Timezone, err)
	}
	return loc, nil
}

// Location returns the request's timezone, or the local one. Callers that
// must report an invalid timezone use LoadLocation.
func (r *Request) Location() *time.Location {
	loc, err := r.LoadLocation()
	if err != nil {
		return time.Local
	}
	return loc
}

// TextPx is the base text height in pixels for a widget, from the logical
// layout (ADR 0208). Widgets size their texts relative to it so that
// neighbouring widgets match; 16 when no layout is set (tests).
func (r *Request) TextPx(w WidgetRequest) float64 {
	if w.Layout.BodyPx <= 0 {
		return 16
	}
	return w.Layout.BodyPx
}

// RowPx is the row text height in pixels that the display type resolved from
// its row density (ADR 0218). A list draws its rows at this size so that every
// list on a page matches; an older layout without the field falls back to the
// base text.
func (r *Request) RowPx(w WidgetRequest) float64 {
	if w.Layout.RowPx > 0 {
		return w.Layout.RowPx
	}
	return r.TextPx(w)
}

// Lang returns "de" or "en".
func (r *Request) Lang() string {
	if r.Language == "de" {
		return "de"
	}
	return "en"
}

// T picks the German or English text for the request's language.
func (r *Request) T(de, en string) string {
	if r.Lang() == "de" {
		return de
	}
	return en
}

// Values reads arguments and configuration keys with defaults.
type Values map[string]any

// Arg returns the widget's arguments.
func (w WidgetRequest) Arg() Values { return Values(w.Args) }

// Int reads an integer.
func (v Values) Int(name string, def int) int {
	switch x := v[name].(type) {
	case float64:
		return int(x)
	case int:
		return x
	}
	return def
}

// Float reads a number.
func (v Values) Float(name string, def float64) float64 {
	switch x := v[name].(type) {
	case float64:
		return x
	case int:
		return float64(x)
	}
	return def
}

// Bool reads a boolean.
func (v Values) Bool(name string, def bool) bool {
	if x, ok := v[name].(bool); ok {
		return x
	}
	return def
}

// String reads a string.
func (v Values) String(name, def string) string {
	if x, ok := v[name].(string); ok {
		return x
	}
	return def
}

// Strings reads a list of strings; a single string counts as a list of one.
func (v Values) Strings(name string) []string {
	switch x := v[name].(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// Duration reads a duration such as "15m".
func (v Values) Duration(name string, def time.Duration) (time.Duration, error) {
	s, ok := v[name].(string)
	if !ok {
		if _, set := v[name]; set {
			return 0, fmt.Errorf("%s: expected a duration such as \"15m\"", name)
		}
		return def, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return d, nil
}

// Check rejects keys that are not in the description, so a typo in
// paperboy.yaml is an error instead of a silent default.
func (v Values) Check(known map[string]Arg) error {
	var unknown []string
	for k := range v {
		if _, ok := known[k]; !ok {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("unknown keys: %s", strings.Join(unknown, ", "))
	}
	for k, a := range known {
		if _, ok := v[k]; a.Required && !ok {
			return fmt.Errorf("%s is required", k)
		}
	}
	return v.CheckEnums(known)
}
