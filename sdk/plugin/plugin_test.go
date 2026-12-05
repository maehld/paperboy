package plugin

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"strings"
	"testing"
	"time"
)

type testHandler struct {
	started chan func(...string)
	events  chan Event
}

func (h *testHandler) Describe() Description { return Description{Title: "t"} }
func (h *testHandler) Configure(cfg Values, _ *Request) error {
	return cfg.Check(map[string]Arg{"name": {Type: "string", Required: true}})
}
func (h *testHandler) Render(_ *Request, w WidgetRequest, img *image.Paletted) error {
	if w.Widget == "bad" {
		return errors.New("bad widget")
	}
	return nil
}
func (h *testHandler) Event(ev Event) {
	if h.events != nil {
		h.events <- ev
	}
}
func (h *testHandler) Start(_ context.Context, notify func(...string)) { h.started <- notify }
func (h *testHandler) MaxAge(*Request) time.Duration                   { return time.Minute }

func TestServeIO(t *testing.T) {
	h := &testHandler{started: make(chan func(...string), 1), events: make(chan Event, 1)}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go ServeIO(context.Background(), h, inR, outW)
	enc := json.NewEncoder(inW)
	dec := bufio.NewScanner(outR)
	next := func() Message {
		if !dec.Scan() {
			t.Fatal("no answer")
		}
		var m Message
		if err := json.Unmarshal(dec.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	enc.Encode(Request{ID: "1", Action: ActionConfigure, Config: map[string]any{"nme": "x"}})
	if m := next(); m.ID != "1" || m.Error == "" || m.Version != Version {
		t.Fatalf("bad config accepted: %+v", m)
	}
	enc.Encode(Request{ID: "2", Action: ActionConfigure, Config: map[string]any{"name": "x"}})
	if m := next(); m.Error != "" {
		t.Fatalf("configure: %+v", m)
	}
	notify := <-h.started
	enc.Encode(Request{ID: "3", Action: ActionRender, Levels: 4, Widgets: []WidgetRequest{{Widget: "ok", Width: 3, Height: 2}, {Widget: "bad", Width: 3, Height: 2}}})
	m := next()
	if m.ID != "3" || len(m.Widgets) != 2 || len(m.Widgets[0].PNG) == 0 || m.Widgets[1].Error != "bad widget" || m.MaxAge != 60 {
		t.Fatalf("render: %+v", m)
	}
	enc.Encode(Request{ID: "4", Action: "text", Widgets: []WidgetRequest{{Widget: "pv", Width: 6, Height: 1}}})
	if m := next(); m.Error == "" {
		t.Fatalf("a removed text action was accepted: %+v", m)
	}
	// A schedule event carries no id and gets no answer. The next answer is
	// the describe request that follows it.
	nextAt := time.Date(2026, 11, 16, 18, 0, 0, 0, time.UTC)
	enc.Encode(Event{Event: EventSchedule, NextRefresh: &nextAt})
	enc.Encode(Request{ID: "5", Action: ActionDescribe})
	if m := next(); m.ID != "5" || m.Error != "" || m.Description == nil {
		t.Fatalf("describe after a schedule: %+v", m)
	}
	if ev := <-h.events; ev.Event != EventSchedule || ev.NextRefresh == nil || !ev.NextRefresh.Equal(nextAt) {
		t.Fatalf("schedule event: %+v", ev)
	}
	go notify("agenda")
	if m := next(); m.Event != EventChanged || m.Changed[0] != "agenda" {
		t.Fatalf("event: %+v", m)
	}
	inW.Close()
}

func TestCheckVersion(t *testing.T) {
	for _, ok := range []Message{{Version: Version}, {Version: Version, Error: "failed"}, {Version: Version + 1}} {
		if err := ok.CheckVersion(); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
	if err := (Message{}).CheckVersion(); err == nil {
		t.Error("a plugin without a version was accepted")
	}
	// Version 5 is the cut; older plugins are refused (ADR 0081).
	if err := (Message{Version: MinVersion - 1}).CheckVersion(); err == nil {
		t.Error("an older plugin was accepted")
	}
}

type enumHandler struct{ testHandler }

func (enumHandler) Describe() Description {
	return Description{Widgets: []WidgetInfo{{Widget: "w", Args: map[string]Arg{
		"align":   {Type: "string", Enum: []any{"left", "right"}},
		"columns": {Type: "int", Enum: []any{2, 4}},
	}}}}
}

type layoutHandler struct{ testHandler }

func (layoutHandler) RenderLayout(_ *Request, w WidgetRequest, _ *image.Paletted) (*Fit, error) {
	if w.Layout == nil {
		return nil, nil
	}
	return &Fit{Level: w.Layout.Level, Truncated: true, Needed: [2]float64{10, 6}}, nil
}

func TestRenderLayoutFit(t *testing.T) {
	h := &layoutHandler{}
	m := Handle(h, &Request{Action: ActionRender, Levels: 4, Widgets: []WidgetRequest{{
		Widget: "ok", Width: 3, Height: 2,
		Layout: &LayoutInfo{Slot: "weather", Level: "compact", Units: SizeF{Width: 6, Height: 4}},
	}}})
	if m.Error != "" || len(m.Widgets) != 1 || m.Widgets[0].Fit == nil {
		t.Fatalf("render: %+v", m)
	}
	if fit := m.Widgets[0].Fit; fit.Level != "compact" || !fit.Truncated || fit.Needed != [2]float64{10, 6} {
		t.Fatalf("fit = %+v", fit)
	}
}

func TestRenderLevels(t *testing.T) {
	h := &testHandler{}
	for _, levels := range []int{1, 2, 3, 4, 16, 256} {
		m := Handle(h, &Request{Action: ActionRender, Levels: levels, Widgets: []WidgetRequest{{Widget: "ok", Width: 3, Height: 2}}})
		if m.Error != "" || len(m.Widgets) != 1 || len(m.Widgets[0].PNG) == 0 {
			t.Errorf("%d levels: %+v", levels, m)
		}
	}
	for _, levels := range []int{0, -1, 257} {
		if m := Handle(h, &Request{Action: ActionRender, Levels: levels, Widgets: []WidgetRequest{{Widget: "ok", Width: 3, Height: 2}}}); m.Error == "" {
			t.Errorf("%d levels were accepted", levels)
		}
	}
}

func TestEnums(t *testing.T) {
	known := enumHandler{}.Describe().Widgets[0].Args
	for _, ok := range []Values{{}, {"align": "left"}, {"columns": float64(4)}, {"other": "x"}} {
		if err := ok.CheckEnums(known); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for _, bad := range []Values{{"align": "middle"}, {"columns": 3}} {
		if err := bad.CheckEnums(known); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	if err := (Values{"align": "up"}).Check(known); err == nil || err.Error() != "align: up is not one of left, right" {
		t.Errorf("check: %v", err)
	}
	m := Handle(&enumHandler{}, &Request{Action: ActionRender, Levels: 2, Widgets: []WidgetRequest{
		{Widget: "w", Width: 2, Height: 2, Args: map[string]any{"align": "right"}},
		{Widget: "w", Width: 2, Height: 2, Args: map[string]any{"columns": float64(3)}}}})
	if len(m.Widgets) != 2 || m.Widgets[0].Error != "" || m.Widgets[1].Error != "columns: 3 is not one of 2, 4" {
		t.Fatalf("handle: %+v", m)
	}
}

type actionHandler struct{ testHandler }

var modeArgs = map[string]Arg{"mode": {Type: "string", Required: true, Enum: []any{"now", "off"}}}

func (actionHandler) Describe() Description {
	return Description{
		Title: "a",
		Actions: []ActionSpec{
			{Name: "mode", Title: "Charge mode", Args: modeArgs, Confirm: &Confirm{Required: true, Text: "Change the mode?"}},
			{Name: "refresh", Title: "Refresh"},
		},
	}
}

func (actionHandler) Actions(req *Request) ([]ActionState, error) {
	out := make([]ActionState, len(req.Actions))
	for i, c := range req.Actions {
		out[i] = ActionState{Title: c.Action}
		if c.Action == "mode" {
			if err := c.Arg().Check(modeArgs); err != nil {
				out[i].Disabled = err.Error()
			}
		}
	}
	return out, nil
}

func (actionHandler) ActionOptions(req *Request) ([]ActionOptions, error) {
	out := make([]ActionOptions, len(req.Actions))
	for i, c := range req.Actions {
		out[i].Title = c.Action
		switch c.Action {
		case "mode":
			out[i].Options = []ActionOption{
				{Args: map[string]any{"mode": "now"}, Title: "Now", Active: true},
				{Args: map[string]any{"mode": "off"}, Title: "Off", Disabled: "already off"},
			}
		case "refresh":
			out[i].Options = []ActionOption{{Title: "Refresh"}}
		default:
			out[i].Disabled = fmt.Sprintf("unknown action %q", c.Action)
		}
	}
	return out, nil
}

func (actionHandler) Invoke(_ *Request, call ActionCall) (ActionOutcome, error) {
	switch call.Action {
	case "fail":
		return ActionOutcome{}, errors.New("boom")
	case "no":
		return ActionOutcome{Message: "not now"}, nil
	}
	return ActionOutcome{OK: true, Message: "done", Changed: true}, nil
}

func TestActions(t *testing.T) {
	h := &actionHandler{}
	if d := h.Describe(); len(d.Actions) != 2 || d.Actions[0].Confirm == nil || !d.Actions[0].Confirm.Required {
		t.Fatalf("describe: %+v", d)
	}
	m := Handle(h, &Request{Action: ActionList, Device: &DeviceInfo{ID: "kueche"},
		Actions: []ActionCall{{Action: "mode", Args: map[string]any{"mode": "now"}}, {Action: "refresh"}}})
	if m.Error != "" || len(m.Actions) != 2 || m.Actions[0].Disabled != "" || m.Actions[1].Title != "refresh" || m.MaxAge != 60 {
		t.Fatalf("actions: %+v", m)
	}
	m = Handle(h, &Request{Action: ActionList,
		Actions: []ActionCall{{Action: "mode", Args: map[string]any{"mode": "later"}}}})
	if m.Error != "" || len(m.Actions) != 1 || m.Actions[0].Disabled == "" {
		t.Fatalf("invalid args must disable the action: %+v", m)
	}
	m = Handle(h, &Request{Action: ActionInvoke, Actions: []ActionCall{{Action: "refresh"}}})
	if m.Error != "" || m.Result == nil || !m.Result.OK || !m.Result.Changed || m.Result.Message != "done" {
		t.Fatalf("invoke: %+v", m)
	}
	m = Handle(h, &Request{Action: ActionInvoke, Actions: []ActionCall{{Action: "no"}}})
	if m.Error != "" || m.Result == nil || m.Result.OK || m.Result.Message != "not now" {
		t.Fatalf("failed action: %+v", m)
	}
	m = Handle(h, &Request{Action: ActionInvoke, Actions: []ActionCall{{Action: "fail"}}})
	if m.Error != "boom" || m.Result != nil {
		t.Fatalf("plugin error: %+v", m)
	}
	if m = Handle(h, &Request{Action: ActionInvoke}); m.Error == "" {
		t.Fatal("an action request must carry exactly one action")
	}
	if m = Handle(h, &Request{Action: ActionList}); m.Error != "" || len(m.Actions) != 0 {
		t.Fatalf("empty actions request: %+v", m)
	}
	// A plugin without an Actioner offers no actions.
	if m = Handle(&testHandler{}, &Request{Action: ActionList}); m.Error == "" {
		t.Fatal("a plugin without actions must be rejected")
	}
}

func TestActionStateCount(t *testing.T) {
	m := Handle(&actionFewerStates{}, &Request{Action: ActionList, Actions: []ActionCall{{Action: "a"}, {Action: "b"}}})
	if m.Error == "" || len(m.Actions) != 0 {
		t.Fatalf("state count mismatch: %+v", m)
	}
}

type actionFewerStates struct{ actionHandler }

func (actionFewerStates) Actions(*Request) ([]ActionState, error) {
	return []ActionState{{Title: "a"}}, nil
}

func TestActionOptions(t *testing.T) {
	h := &actionHandler{}
	m := Handle(h, &Request{Action: ActionOptionList, Device: &DeviceInfo{ID: "kueche"},
		Actions: []ActionCall{{Action: "mode", Args: map[string]any{"index": 0}}, {Action: "refresh"}}})
	if m.Error != "" || len(m.Options) != 2 {
		t.Fatalf("action options: %+v", m)
	}
	mode := m.Options[0]
	if mode.Title != "mode" || len(mode.Options) != 2 ||
		mode.Options[0].Title != "Now" || !mode.Options[0].Active || mode.Options[0].Disabled != "" ||
		mode.Options[1].Title != "Off" || mode.Options[1].Active || mode.Options[1].Disabled != "already off" {
		t.Fatalf("mode options: %+v", mode)
	}
	if m.Options[1].Title != "refresh" || len(m.Options[1].Options) != 1 || m.Options[1].Options[0].Title != "Refresh" {
		t.Fatalf("trigger options: %+v", m.Options[1])
	}
	m = Handle(h, &Request{Action: ActionOptionList,
		Actions: []ActionCall{{Action: "missing"}}})
	if m.Error != "" || len(m.Options) != 1 || !strings.Contains(m.Options[0].Disabled, "unknown action") {
		t.Fatalf("unknown action: %+v", m)
	}
	if m = Handle(&testHandler{}, &Request{Action: ActionOptionList}); m.Error == "" {
		t.Fatal("a plugin without action options must be rejected")
	}
	if m = Handle(h, &Request{Action: ActionOptionList, Actions: []ActionCall{{}}}); m.Error == "" {
		t.Fatal("an option request must name its actions")
	}
}

func TestActionOptionCount(t *testing.T) {
	m := Handle(&actionOptionsFewer{}, &Request{Action: ActionOptionList,
		Actions: []ActionCall{{Action: "mode"}, {Action: "refresh"}}})
	if m.Error == "" || len(m.Options) != 0 {
		t.Fatalf("option count mismatch: %+v", m)
	}
}

type actionOptionsFewer struct{ actionHandler }

func (actionOptionsFewer) ActionOptions(*Request) ([]ActionOptions, error) {
	return []ActionOptions{{Title: "mode"}}, nil
}

func TestVersion(t *testing.T) {
	if Version != 11 {
		t.Fatalf("protocol version = %d", Version)
	}
}

type valueHandler struct {
	testHandler
	prepared bool
	args     Values
}

func (valueHandler) Describe() Description {
	return Description{Values: []ValueSpec{{Name: "pv", Title: "PV", Type: ValueNumber, Unit: "kW", Precision: 1}}}
}

func (h *valueHandler) Prepare(*Request) error {
	h.prepared = true
	return nil
}

func (h *valueHandler) Values(req *Request) (map[string]Value, error) {
	h.args = req.ValueArgs
	out := map[string]Value{}
	for _, name := range req.Values {
		if name != "pv" {
			return nil, fmt.Errorf("%w %q", ErrUnknownValue, name)
		}
		out[name] = NumberValue(12.5)
	}
	return out, nil
}

func TestValuesActionArguments(t *testing.T) {
	h := &valueHandler{}
	m := Handle(h, &Request{Action: ActionValues, Values: []string{"pv"}, ValueArgs: Values{"unit": "W"}})
	if m.Error != "" {
		t.Fatalf("values with arguments: %s", m.Error)
	}
	if h.args.String("unit", "") != "W" {
		t.Errorf("plugin read value args %v, want unit W", h.args)
	}
}

func TestValuesAction(t *testing.T) {
	h := &valueHandler{}
	m := Handle(h, &Request{Action: ActionValues, Values: []string{"pv"}})
	if m.Error != "" || m.Version != Version || m.MaxAge != 60 {
		t.Fatalf("values: %+v", m)
	}
	v, ok := m.Values["pv"]
	if !ok || v.Number == nil || *v.Number != 12.5 || v.Type() != ValueNumber {
		t.Fatalf("value: %+v", v)
	}
	if !h.prepared {
		t.Error("a values request did not prepare the plugin, so it read an old snapshot")
	}
	if m := Handle(h, &Request{Action: ActionValues}); m.Error == "" {
		t.Error("a request without names was accepted")
	}
	if m := Handle(h, &Request{Action: ActionValues, Values: []string{"nope"}}); m.Error == "" {
		t.Error("an unknown value was accepted")
	}
	if m := Handle(&testHandler{}, &Request{Action: ActionValues, Values: []string{"pv"}}); m.Error == "" {
		t.Error("a plugin without values was accepted")
	}
}

// A value declaration carries the progression of its unit, and protocol 7
// grows additively (ADR 0122).
func TestValueSpecProgressionJSON(t *testing.T) {
	spec := ValueSpec{Name: "pv", Title: "PV", Type: ValueNumber, Unit: "W",
		Progression: []UnitStep{{Unit: "kW", Factor: 1000, Precision: 1}}}
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"name":"pv","title":"PV","type":"number","unit":"W","progression":[{"unit":"kW","factor":1000,"precision":1}]}`
	if string(data) != want {
		t.Fatalf("spec: %s, want %s", data, want)
	}
}

func TestValueJSON(t *testing.T) {
	cases := map[string]Value{
		`{"number":0}`:      NumberValue(0),
		`{"text":""}`:       TextValue(""),
		`{"duration":3600}`: DurationValue(time.Hour),
		`{"direction":-1}`:  DirectionValue(-1),
		`{"enum":"low"}`:    EnumValue("low"),
		`{"timestamp":"2026-11-15T12:00:00+01:00"}`: TimestampValue(time.Date(2026, 11, 15, 12, 0, 0, 0, time.FixedZone("", 3600))),
	}
	for want, v := range cases {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Errorf("marshal %v: %s, want %s", v.Type(), data, want)
		}
		var back Value
		if err := json.Unmarshal([]byte(want), &back); err != nil || back.Type() != v.Type() {
			t.Errorf("unmarshal %s: %+v %v", want, back, err)
		}
	}
	if (Value{}).Type() != "" {
		t.Error("an empty value has a type")
	}
}

type stateHandler struct {
	testHandler
	state       json.RawMessage
	blobs       map[string][]byte
	loaded      json.RawMessage
	loadedBlobs map[string][]byte
}

func (h *stateHandler) LoadState(state json.RawMessage, blobs map[string][]byte) error {
	h.loaded, h.loadedBlobs = state, blobs
	return nil
}
func (h *stateHandler) State() json.RawMessage   { return h.state }
func (h *stateHandler) Blobs() map[string][]byte { return h.blobs }

type stateStartHandler struct {
	stateHandler
	order []string
}

func (h *stateStartHandler) LoadState(state json.RawMessage, blobs map[string][]byte) error {
	h.order = append(h.order, "load")
	return h.stateHandler.LoadState(state, blobs)
}

func (h *stateStartHandler) Start(context.Context, func(...string)) {
	h.order = append(h.order, "start")
}

// TestStartAfterState checks that a plugin with state starts its background
// work only after the state request, so the work sees the restored state
// (ADR 0081).
func TestStartAfterState(t *testing.T) {
	h := &stateStartHandler{}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go ServeIO(context.Background(), h, inR, outW)
	enc := json.NewEncoder(inW)
	dec := bufio.NewScanner(outR)
	next := func() Message {
		if !dec.Scan() {
			t.Fatal("no answer")
		}
		var m Message
		if err := json.Unmarshal(dec.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	enc.Encode(Request{ID: "1", Action: ActionConfigure, Config: map[string]any{"name": "x"}})
	if m := next(); m.Error != "" {
		t.Fatalf("configure: %+v", m)
	}
	if len(h.order) != 0 {
		t.Fatalf("started before the state request: %v", h.order)
	}
	enc.Encode(Request{ID: "2", Action: ActionLoadState, State: json.RawMessage(`{"n":1}`)})
	if m := next(); m.Error != "" {
		t.Fatalf("state: %+v", m)
	}
	if got := strings.Join(h.order, ","); got != "load,start" {
		t.Fatalf("order = %s, want load,start", got)
	}
}

// TestStateTravelsWithEveryAnswer checks the protocol fields of ADR 0081: the
// state is its own field, a plugin answers with what should be stored, and a
// plugin without state adds nothing.
func TestStateTravelsWithEveryAnswer(t *testing.T) {
	h := &stateHandler{state: json.RawMessage(`{"n":1}`), blobs: map[string][]byte{"render.png": []byte("png")}}
	m := Handle(h, &Request{ID: "1", Action: ActionDescribe})
	if m.State == nil || string(*m.State) != `{"n":1}` {
		t.Fatalf("state: %v", m.State)
	}
	if string(m.Blobs["render.png"]) != "png" {
		t.Fatalf("blobs: %v", m.Blobs)
	}
	if m := Handle(&testHandler{}, &Request{ID: "2", Action: ActionDescribe}); m.State != nil || m.Blobs != nil {
		t.Fatalf("a plugin without state must not add fields: %+v", m)
	}
	// The state request hands the stored object and blobs to the plugin once
	// after configure (ADR 0081).
	var req Request
	if err := json.Unmarshal([]byte(`{"id":"3","action":"state","state":{"vin":"x"},"blobs":{"render.png":"cG5n"}}`), &req); err != nil {
		t.Fatal(err)
	}
	if string(req.State) != `{"vin":"x"}` || string(req.Blobs["render.png"]) != "png" {
		t.Fatalf("request state: %s %v", req.State, req.Blobs)
	}
	m = Handle(h, &req)
	if string(h.loaded) != `{"vin":"x"}` || string(h.loadedBlobs["render.png"]) != "png" {
		t.Fatalf("loaded state: %s %v", h.loaded, h.loadedBlobs)
	}
	if m.ID != "3" || m.Error != "" {
		t.Fatalf("state answer: %+v", m)
	}
}
