package plugin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"reflect"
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
	enc.Encode(Request{ID: "3", Action: ActionRender, Levels: 4, Widgets: []WidgetRequest{{Widget: "ok", Layout: Layout{Cell: CellSize{Width: 3, Height: 2}}}, {Widget: "bad", Layout: Layout{Cell: CellSize{Width: 3, Height: 2}}}}})
	m := next()
	if m.ID != "3" || len(m.Widgets) != 2 || len(m.Widgets[0].PNG) == 0 || m.Widgets[1].Error != "bad widget" || m.MaxAge != 60 {
		t.Fatalf("render: %+v", m)
	}
	enc.Encode(Request{ID: "4", Action: "text", Widgets: []WidgetRequest{{Widget: "pv", Layout: Layout{Cell: CellSize{Width: 6, Height: 1}}}}})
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

func TestRequestLocation(t *testing.T) {
	req := &Request{Timezone: "Europe/Berlin"}
	loc, err := req.LoadLocation()
	if err != nil || loc.String() != "Europe/Berlin" {
		t.Fatalf("LoadLocation = %v, %v", loc, err)
	}
	if got := req.Location(); got.String() != loc.String() {
		t.Fatalf("Location = %v, want %v", got, loc)
	}
	bad := &Request{Action: ActionDescribe, Timezone: "Nowhere/Unknown"}
	if _, err := bad.LoadLocation(); err == nil || !strings.Contains(err.Error(), "Nowhere/Unknown") {
		t.Fatalf("LoadLocation for an unknown zone = %v", err)
	}
	if m := Handle(&testHandler{}, bad); m.Error == "" || !strings.Contains(m.Error, "timezone") {
		t.Fatalf("Handle accepted an unknown timezone: %+v", m)
	}
}

type enumHandler struct{ testHandler }

func (enumHandler) Describe() Description {
	return Description{Widgets: []WidgetInfo{{Widget: "w", Args: map[string]Arg{
		"align":   {Type: "string", Enum: []any{"left", "right"}},
		"columns": {Type: "int", Enum: []any{2, 4}},
	}}}}
}

func TestRenderLevels(t *testing.T) {
	h := &testHandler{}
	for _, levels := range []int{1, 2, 3, 4, 16, 256} {
		m := Handle(h, &Request{Action: ActionRender, Levels: levels, Widgets: []WidgetRequest{{Widget: "ok", Layout: Layout{Cell: CellSize{Width: 3, Height: 2}}}}})
		if m.Error != "" || len(m.Widgets) != 1 || len(m.Widgets[0].PNG) == 0 {
			t.Errorf("%d levels: %+v", levels, m)
		}
	}
	for _, levels := range []int{0, -1, 257} {
		if m := Handle(h, &Request{Action: ActionRender, Levels: levels, Widgets: []WidgetRequest{{Widget: "ok", Layout: Layout{Cell: CellSize{Width: 3, Height: 2}}}}}); m.Error == "" {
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
		{Widget: "w", Layout: Layout{Cell: CellSize{Width: 2, Height: 2}}, Args: map[string]any{"align": "right"}},
		{Widget: "w", Layout: Layout{Cell: CellSize{Width: 2, Height: 2}}, Args: map[string]any{"columns": float64(3)}}}})
	if len(m.Widgets) != 2 || m.Widgets[0].Error != "" || m.Widgets[1].Error != "columns: 3 is not one of 2, 4" {
		t.Fatalf("handle: %+v", m)
	}
}

func TestDependentEnums(t *testing.T) {
	known := map[string]Arg{
		"stop": {Type: "string", Default: "A", Enum: []any{"A", "B"}},
		"direction": {Type: "list", DependsOn: "stop",
			Enum: []any{"a1", "a2", "b1"},
			EnumBy: map[string][]any{
				"A": {"a1", "a2"},
				"B": {"b1"},
			}},
	}
	for _, ok := range []Values{
		{},
		{"stop": "A"},
		{"direction": []any{"a1", "a2"}},
		{"stop": "B", "direction": []any{"b1"}},
		{"direction": []any{}},
		{"stop": "B", "direction": []any{}},
	} {
		if err := ok.CheckEnums(known); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for _, bad := range []Values{
		{"direction": []any{"b1"}},
		{"stop": "B", "direction": []any{"a1"}},
		{"stop": "A", "direction": []any{"missing"}},
	} {
		if err := bad.CheckEnums(known); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	// A dependency without a default and without a value has no choices.
	noDefault := map[string]Arg{
		"stop": {Type: "string"},
		"direction": {Type: "list", DependsOn: "stop",
			EnumBy: map[string][]any{"A": {"a1"}}},
	}
	if err := (Values{"direction": []any{"a1"}}).CheckEnums(noDefault); err == nil {
		t.Error("a direction without a selected stop was accepted")
	}
	// A declared but empty map is constrained too, unlike a nil map.
	emptyMap := map[string]Arg{
		"stop": {Type: "string", Default: "A"},
		"direction": {Type: "list", DependsOn: "stop",
			Enum:   []any{"a1"},
			EnumBy: map[string][]any{}},
	}
	if err := (Values{"direction": []any{"a1"}}).CheckEnums(emptyMap); err == nil {
		t.Error("an empty enum_by map still allowed a value")
	}
	if err := (Values{"direction": []any{}}).CheckEnums(emptyMap); err != nil {
		t.Errorf("an empty list was rejected by an empty enum_by map: %v", err)
	}
	m := Handle(&dependentEnumHandler{}, &Request{Action: ActionRender, Levels: 2, Widgets: []WidgetRequest{
		{Widget: "w", Layout: Layout{Cell: CellSize{Width: 2, Height: 2}}, Args: map[string]any{"stop": "B", "direction": []any{"a1"}}},
		{Widget: "w", Layout: Layout{Cell: CellSize{Width: 2, Height: 2}}, Args: map[string]any{"stop": "B", "direction": []any{"b1"}}},
	}})
	if len(m.Widgets) != 2 || m.Widgets[0].Error == "" || m.Widgets[1].Error != "" {
		t.Errorf("handle dependent enums: %+v", m)
	}
}

type dependentEnumHandler struct{ testHandler }

func (dependentEnumHandler) Describe() Description {
	return Description{Widgets: []WidgetInfo{{Widget: "w", Args: map[string]Arg{
		"stop": {Type: "string", Default: "A", Enum: []any{"A", "B"}},
		"direction": {Type: "list", DependsOn: "stop", Enum: []any{"a1", "b1"},
			EnumBy: map[string][]any{"A": {"a1"}, "B": {"b1"}}},
	}}}}
}

func TestVersion(t *testing.T) {
	if Version != 19 {
		t.Fatalf("protocol version = %d", Version)
	}
}

func TestWidgetInfoPreferredSize(t *testing.T) {
	b, err := json.Marshal(WidgetInfo{Widget: "w", PreferredWidth: 320, PreferredHeight: 160})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"preferred_width":320`, `"preferred_height":160`} {
		if !strings.Contains(string(b), field) {
			t.Errorf("widget JSON %s misses %s", b, field)
		}
	}
	b, err = json.Marshal(WidgetInfo{Widget: "w"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "preferred") {
		t.Errorf("widget without a preference carries preferred fields: %s", b)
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

// TestNextChangeHints covers the optional protocol 16 hint on a value and a
// widget result, including the parsing helpers (ADR 0265).
func TestNextChangeHints(t *testing.T) {
	at := time.Date(2026, 12, 23, 10, 15, 0, 0, time.UTC)
	v := EnumValue("soon").WithNextChange(at)
	if v.Type() != ValueEnum || *v.Enum != "soon" || v.NextChange == nil || *v.NextChange != at.Format(time.RFC3339) {
		t.Fatalf("value with hint: %+v", v)
	}
	got, ok := v.NextChangeTime()
	if !ok || !got.Equal(at) {
		t.Fatalf("NextChangeTime = %v, %v", got, ok)
	}
	if plain := EnumValue("soon").WithNextChange(time.Time{}); plain.NextChange != nil {
		t.Fatalf("zero time attached a hint: %+v", plain)
	}
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"enum":"soon","next_change":"2026-12-23T10:15:00Z"}`; string(data) != want {
		t.Fatalf("value JSON = %s, want %s", data, want)
	}
	bad := "not-a-time"
	if _, ok := (Value{NextChange: &bad}).NextChangeTime(); ok {
		t.Error("a malformed value hint was accepted")
	}
	if _, ok := (Result{NextChange: &bad}).NextChangeTime(); ok {
		t.Error("a malformed result hint was accepted")
	}
	r := Result{NextChange: v.NextChange}
	if got, ok := r.NextChangeTime(); !ok || !got.Equal(at) {
		t.Fatalf("result NextChangeTime = %v, %v", got, ok)
	}
}

type hintHandler struct {
	testHandler
	at time.Time
}

func (h hintHandler) NextChange(_ *Request, w WidgetRequest) time.Time {
	if w.Widget == "ok" {
		return h.at
	}
	return time.Time{}
}

// TestRenderNextChanger checks that Handle asks a NextChanger for each
// successful widget and leaves errors and zero hints alone (ADR 0265).
func TestRenderNextChanger(t *testing.T) {
	at := time.Date(2026, 12, 23, 10, 15, 0, 0, time.UTC)
	m := Handle(&hintHandler{at: at}, &Request{ID: "1", Action: ActionRender, Levels: 2, Widgets: []WidgetRequest{
		{Widget: "ok", Layout: Layout{Cell: CellSize{Width: 2, Height: 2}}},
		{Widget: "none", Layout: Layout{Cell: CellSize{Width: 2, Height: 2}}},
		{Widget: "bad", Layout: Layout{Cell: CellSize{Width: 2, Height: 2}}},
	}})
	if m.Error != "" || len(m.Widgets) != 3 {
		t.Fatalf("render: %+v", m)
	}
	if got, ok := m.Widgets[0].NextChangeTime(); !ok || !got.Equal(at) {
		t.Fatalf("first widget hint = %v, %v", got, ok)
	}
	if m.Widgets[1].NextChange != nil {
		t.Fatalf("zero hint was attached: %+v", m.Widgets[1])
	}
	if m.Widgets[2].Error == "" || m.Widgets[2].NextChange != nil {
		t.Fatalf("failed widget: %+v", m.Widgets[2])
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
	order   []string
	started chan struct{}
}

func (h *stateStartHandler) LoadState(state json.RawMessage, blobs map[string][]byte) error {
	h.order = append(h.order, "load")
	return h.stateHandler.LoadState(state, blobs)
}

func (h *stateStartHandler) Start(context.Context, func(...string)) {
	h.order = append(h.order, "start")
	close(h.started)
}

// TestServeIOMaximumState round-trips the largest state and blobs the protocol
// allows through the SDK scanner (ADR 0081).
func TestServeIOMaximumState(t *testing.T) {
	const stateSize = 256 << 10
	state := json.RawMessage(`{"d":"` + strings.Repeat("a", stateSize-8) + `"}`)
	if len(state) != stateSize {
		t.Fatalf("state is %d bytes, want %d", len(state), stateSize)
	}
	blobs := make(map[string][]byte, 4)
	for _, name := range []string{"a.png", "b.png", "c.png", "d.png"} {
		data := bytes.Repeat([]byte{byte(name[0])}, 1<<20)
		blobs[name] = data
	}
	h := &stateHandler{
		testHandler: testHandler{started: make(chan func(...string), 1)},
		state:       state,
		blobs:       blobs,
	}
	var in bytes.Buffer
	enc := json.NewEncoder(&in)
	if err := enc.Encode(Request{ID: "1", Action: ActionLoadState, State: state, Blobs: blobs}); err != nil {
		t.Fatal(err)
	}
	if in.Len() >= maxLine {
		t.Fatalf("maximum request line is %d bytes, maxLine is %d", in.Len(), maxLine)
	}
	var out bytes.Buffer
	if err := ServeIO(context.Background(), h, &in, &out); err != nil {
		t.Fatal(err)
	}
	if len(h.loaded) != stateSize || !bytes.Equal(h.loaded, state) {
		t.Fatalf("loaded state is %d bytes, want %d", len(h.loaded), stateSize)
	}
	if len(h.loadedBlobs) != len(blobs) {
		t.Fatalf("loaded %d blobs, want %d", len(h.loadedBlobs), len(blobs))
	}
	for name, want := range blobs {
		if got := h.loadedBlobs[name]; !bytes.Equal(got, want) {
			t.Fatalf("loaded blob %q differs: %d bytes, want %d", name, len(got), len(want))
		}
	}
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	if !sc.Scan() {
		t.Fatalf("no answer: %v", sc.Err())
	}
	var m Message
	if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.Error != "" || m.ID != "1" {
		t.Fatalf("answer: %+v", m)
	}
	if m.State == nil || !bytes.Equal(*m.State, state) {
		t.Fatalf("answer state is missing or differs")
	}
	if len(m.Blobs) != len(blobs) {
		t.Fatalf("answer has %d blobs, want %d", len(m.Blobs), len(blobs))
	}
	for name, want := range blobs {
		if got := m.Blobs[name]; !bytes.Equal(got, want) {
			t.Fatalf("answer blob %q differs: %d bytes, want %d", name, len(got), len(want))
		}
	}
}

// TestStartAfterState checks that a plugin with state starts its background
// work only after the state request, so the work sees the restored state
// (ADR 0081).
func TestStartAfterState(t *testing.T) {
	h := &stateStartHandler{started: make(chan struct{})}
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
	select {
	case <-h.started:
	case <-time.After(time.Second):
		t.Fatal("Start was not called after the state answer")
	}
	if got := strings.Join(h.order, ","); got != "load,start" {
		t.Fatalf("order = %s, want load,start", got)
	}
}

type notifyStartHandler struct{ testHandler }

func (notifyStartHandler) Start(_ context.Context, notify func(...string)) { notify("agenda") }

// TestAnswerBeforeStart checks that the configure answer reaches the host
// before Start can send its first changed event (issue #836).
func TestAnswerBeforeStart(t *testing.T) {
	h := &notifyStartHandler{}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- ServeIO(context.Background(), h, inR, outW) }()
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
	if m := next(); m.ID != "1" || m.Error != "" {
		t.Fatalf("first message is not the configure answer: %+v", m)
	}
	if m := next(); m.Event != EventChanged || len(m.Changed) != 1 || m.Changed[0] != "agenda" {
		t.Fatalf("second message is not the changed event: %+v", m)
	}
	inW.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("ServeIO did not stop after stdin closed")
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

// validateHandler answers validate_config and would attach state if Handle
// asked it to (ADR 0267).
type validateHandler struct {
	stateHandler
	cfg   Values
	calls int
	err   error
}

func (h *validateHandler) ValidateConfig(cfg Values, _ *Request) error {
	h.calls++
	h.cfg = cfg
	return h.err
}

// TestValidateConfig checks the validate_config request: keyed messages travel
// in config_errors, a plain error becomes a form-level message, state stays
// off the answer and a plugin without the interface says so.
func TestValidateConfig(t *testing.T) {
	state := json.RawMessage(`{"n":1}`)
	h := &validateHandler{
		stateHandler: stateHandler{state: state, blobs: map[string][]byte{"render.png": []byte("png")}},
		err: ConfigErrors{
			{Key: "password", Message: "required when email is set"},
			{Message: "one source is required"},
		},
	}
	req := &Request{ID: "7", Action: ActionValidateConfig, Config: map[string]any{"email": "a@example.com"}}
	m := Handle(h, req)
	if m.ID != "7" || m.Version != Version || m.Error != "" {
		t.Fatalf("answer: %+v", m)
	}
	if h.calls != 1 || h.cfg.String("email", "") != "a@example.com" {
		t.Fatalf("validator call: %d %v", h.calls, h.cfg)
	}
	want := []ConfigError{{Key: "password", Message: "required when email is set"}, {Message: "one source is required"}}
	if !reflect.DeepEqual(m.ConfigErrors, want) {
		t.Fatalf("config_errors = %+v, want %+v", m.ConfigErrors, want)
	}
	if m.State != nil || m.Blobs != nil {
		t.Fatalf("validate_config attached state or blobs: %+v", m)
	}

	h.err = errors.New("base: not a URL")
	m = Handle(h, req)
	if m.Error != "" || len(m.ConfigErrors) != 1 || m.ConfigErrors[0].Key != "" || m.ConfigErrors[0].Message != "base: not a URL" {
		t.Fatalf("plain error: %+v", m)
	}

	h.err = nil
	m = Handle(h, req)
	if m.Error != "" || len(m.ConfigErrors) != 0 {
		t.Fatalf("valid config: %+v", m)
	}

	if m := Handle(&testHandler{}, req); m.Error == "" || len(m.ConfigErrors) != 0 {
		t.Fatalf("plugin without ConfigValidator: %+v", m)
	}
}

// TestCheckConfig checks the shared declaration rules: unknown keys, missing
// required keys and enum violations are keyed.
func TestCheckConfig(t *testing.T) {
	known := map[string]Arg{
		"email":    {Type: "string"},
		"password": {Type: "string", Required: true},
		"region":   {Type: "string", Enum: []any{"eu", "us"}},
	}
	errs := CheckConfig(Values{"email": "a@example.com", "region": "de", "extra": true}, known)
	if len(errs) != 3 {
		t.Fatalf("errors: %+v", errs)
	}
	if errs[0].Key != "extra" || errs[1].Key != "password" || errs[2].Key != "region" {
		t.Fatalf("keys: %+v", errs)
	}
	if errs[1].Message != "is required" || !strings.Contains(errs[2].Message, "not one of eu, us") {
		t.Fatalf("messages: %+v", errs)
	}
	if err := (ConfigErrors{{Key: "password", Message: "empty"}}).Error(); err != "password: empty" {
		t.Fatalf("Error() = %q", err)
	}
	// An enum failure does not echo the value, even for a secret key.
	errs = CheckConfig(Values{"secret": "leak"}, map[string]Arg{"secret": {Type: "string", Secret: true, Enum: []any{"ok"}}})
	if len(errs) != 1 || errs[0].Key != "secret" || strings.Contains(errs[0].Message, "leak") {
		t.Fatalf("secret enum error = %+v", errs)
	}
}

// TestCheckConfigSchema checks the recursive element schema of protocol 18
// (ADR 0269): list items, map values, object fields and one-of choices.
func TestCheckConfigSchema(t *testing.T) {
	entry := Arg{
		Type: "one_of",
		OneOf: []Arg{
			{Type: "string", Title: "URL"},
			{Type: "object", Title: "Named entry", Fields: map[string]Arg{
				"name": {Type: "string"},
				"url":  {Type: "string", Required: true},
			}},
		},
	}
	known := map[string]Arg{
		"feeds": {Type: "list", Items: &entry},
		"children": {Type: "map", Values: &Arg{Type: "object", Fields: map[string]Arg{
			"periods":  {Type: "list", Required: true, Items: &Arg{Type: "string", Enum: []any{"08:00", "08:45"}}},
			"duration": {Type: "duration", Default: "45m"},
		}}},
	}
	valid := Values{
		"feeds": []any{
			"https://example.com/feed",
			map[string]any{"name": "local", "url": "https://example.com/rss"},
		},
		"children": map[string]any{
			"anna": map[string]any{
				"periods":  []any{"08:00", "08:45"},
				"duration": "45m",
			},
		},
	}
	if errs := CheckConfig(valid, known); len(errs) != 0 {
		t.Fatalf("valid schema config: %+v", errs)
	}
	// The legacy list type accepts one plain string as its single item.
	if errs := CheckConfig(Values{"feeds": "https://example.com/feed"}, known); len(errs) != 0 {
		t.Fatalf("single string list: %+v", errs)
	}
	for _, test := range []struct {
		name string
		cfg  Values
		key  string
		want string
	}{
		{"list item type", Values{"feeds": []any{1}}, "feeds", "entry 1: expected one of"},
		{"object required field", Values{"feeds": []any{map[string]any{"name": "x"}}}, "feeds", "url: is required"},
		{"object unknown field", Values{"feeds": []any{map[string]any{"url": "u", "extra": true}}}, "feeds", `unknown key "extra"`},
		{"map value type", Values{"children": map[string]any{"anna": "x"}}, "children", `entry "anna": expected an object`},
		{"nested list item", Values{"children": map[string]any{"anna": map[string]any{"periods": []any{true}}}}, "children", "periods: entry 1: expected a string"},
		{"nested list enum", Values{"children": map[string]any{"anna": map[string]any{"periods": []any{"09:00"}}}}, "children", "periods: entry 1: is not one of"},
		{"wrong container", Values{"children": []any{}}, "children", "expected a map"},
	} {
		t.Run(test.name, func(t *testing.T) {
			errs := CheckConfig(test.cfg, known)
			if len(errs) != 1 || errs[0].Key != test.key || !strings.Contains(errs[0].Message, test.want) {
				t.Fatalf("errors = %+v, want key %q with %q", errs, test.key, test.want)
			}
		})
	}
}
