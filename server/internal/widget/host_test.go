package widget

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/builtin"
	"github.com/maehld/paperboy/server/internal/page"
)

// TestMain doubles as a fake plugin: with FAKE_PLUGIN set, the test binary
// speaks the line protocol by hand, so tests can break it.
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_PLUGIN"); mode != "" {
		fakePlugin(mode)
		return
	}
	os.Exit(m.Run())
}

func fakePlugin(mode string) {
	appendFile(os.Getenv("FAKE_STARTS"))
	if mode == "noread" {
		for {
			time.Sleep(time.Hour)
		}
	}
	if mode == "fail" {
		os.Stderr.WriteString("broken")
		os.Exit(1)
	}
	// The protocol version a plugin speaks; the modes below break it on
	// purpose (ADR 0058).
	version := plugin.Version
	hint := os.Getenv("FAKE_NEXT_CHANGE")
	withHint := func(v plugin.Value) plugin.Value {
		if hint != "" {
			s := hint
			v.NextChange = &s
		}
		return v
	}
	switch mode {
	case "noversion":
		version = 0
	case "oldversion":
		version = plugin.MinVersion - 1
	case "newer":
		version = plugin.Version + 1
	case "prevversion":
		version = plugin.Version - 1
	case "novalidate":
		version = 16 // before validate_config (ADR 0267)
	}
	enc := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var head struct {
			ID    string `json:"id"`
			Event string `json:"event"`
		}
		json.Unmarshal(sc.Bytes(), &head)
		if head.ID == "" && head.Event != "" {
			continue // inbound events need no answer
		}
		var req plugin.Request
		json.Unmarshal(sc.Bytes(), &req)
		if path := os.Getenv("FAKE_CALLS"); path != "" && req.Action != "" {
			appendLine(path, req.Action)
		}
		if req.Action == plugin.ActionValidateConfig {
			if version < 17 {
				enc.Encode(plugin.Message{ID: req.ID, Version: version, Error: fmt.Sprintf("unknown action %q", req.Action)})
				continue
			}
			var errs []plugin.ConfigError
			if req.Config["ok"] != true {
				errs = append(errs, plugin.ConfigError{Key: "ok", Message: "is required"})
				errs = append(errs, plugin.ConfigError{Message: "one setting is required"})
			}
			enc.Encode(plugin.Message{ID: req.ID, Version: version, ConfigErrors: errs})
			continue
		}
		if req.Action == plugin.ActionConfigure {
			if mode == "slowconfig" {
				fakeGate()
			}
			if mode == "changedconfig" {
				// An older SDK sent Start before the configure answer, so a
				// changed event could arrive first (issue #836).
				enc.Encode(plugin.Message{Version: version, Event: plugin.EventChanged, Changed: []string{"a"}})
			}
			if mode == "badconfig" || req.Config["ok"] != true {
				enc.Encode(plugin.Message{ID: req.ID, Version: version, Error: "config rejected"})
				continue
			}
			if path := os.Getenv("FAKE_ENV"); path != "" {
				os.WriteFile(path, []byte(os.Getenv("PAPERBOY_STATE_DIR")), 0o644)
			}
			if mode == "stateonconfigure" {
				raw := json.RawMessage(`{"n":0}`)
				enc.Encode(plugin.Message{ID: req.ID, Version: version, State: &raw})
				continue
			}
			enc.Encode(plugin.Message{ID: req.ID, Version: version})
			continue
		}
		if req.Action == plugin.ActionLoadState {
			appendFile(os.Getenv("FAKE_STATE_CALLS"))
			// Record what Paperboy stored and sent (ADR 0081).
			if path := os.Getenv("FAKE_STATE"); path != "" {
				os.WriteFile(path, req.State, 0o644)
			}
			if path := os.Getenv("FAKE_BLOBS"); path != "" {
				names := make([]string, 0, len(req.Blobs))
				for name, data := range req.Blobs {
					names = append(names, name+"="+string(data))
				}
				sort.Strings(names)
				os.WriteFile(path, []byte(strings.Join(names, ",")), 0o644)
			}
			enc.Encode(plugin.Message{ID: req.ID, Version: version})
			continue
		}
		if req.Action == plugin.ActionDescribe {
			appendFile(os.Getenv("FAKE_DESC_COUNT"))
			d := plugin.Description{Title: "fake", Values: []plugin.ValueSpec{
				{Name: "a", Type: plugin.ValueNumber, Precision: 1},
				{Name: "b", Type: plugin.ValueText},
				{Name: "bad", Type: plugin.ValueText},
				{Name: "echo", Type: plugin.ValueText},
				{Name: "state", Type: plugin.ValueEnum, Enum: []string{"normal", "low", "high"}},
				{Name: "badenum", Type: plugin.ValueEnum, Enum: []string{"normal", "low"}},
				{Name: "emptyenum", Type: plugin.ValueEnum, Enum: []string{"normal", "low"}},
			}}
			// FAKE_DECL names a file with "new": the fake declares "a" with
			// another unit and precision, as a replaced program would (issue
			// #285).
			if path := os.Getenv("FAKE_DECL"); path != "" {
				if b, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(b)) == "new" {
					d.Values[0] = plugin.ValueSpec{Name: "a", Type: plugin.ValueNumber, Unit: "W"}
				}
			}
			enc.Encode(plugin.Message{ID: req.ID, Version: version, Description: &d})
			continue
		}
		if mode == "gate" {
			fakeGate()
		}
		appendFile(os.Getenv("FAKE_COUNT"))
		if (mode == "values" || mode == "rejectargs") && req.Action == plugin.ActionValues {
			if mode == "rejectargs" && req.ValueArgs["bad"] == true {
				enc.Encode(plugin.Message{ID: req.ID, Version: version, Error: "invalid arguments"})
				continue
			}
			msg := plugin.Message{ID: req.ID, Version: version, MaxAge: maxAge(), Values: map[string]plugin.Value{}}
			for _, name := range req.Values {
				switch name {
				case "a":
					msg.Values[name] = withHint(plugin.NumberValue(12.5))
				case "b":
					msg.Values[name] = withHint(plugin.TextValue("text"))
				case "echo":
					msg.Values[name] = withHint(plugin.TextValue(fmt.Sprint(req.ValueArgs)))
				case "state":
					msg.Values[name] = withHint(plugin.EnumValue("low"))
				case "badenum":
					msg.Values[name] = withHint(plugin.EnumValue("nope"))
				case "emptyenum":
					msg.Values[name] = withHint(plugin.Value{})
				default:
					msg.Values[name] = withHint(plugin.Value{})
				}
			}
			enc.Encode(msg)
			continue
		}
		if mode == "hang" {
			continue
		}
		// meet-a and meet-b only answer when both are in their request at the
		// same time: each waits for a file the other writes. Asked one after
		// the other, meet-a gives up with an error.
		if mode == "meet-a" || mode == "meet-b" {
			path := os.Getenv("FAKE_MEET")
			if mode == "meet-a" {
				os.WriteFile(path, []byte("a"), 0o644)
				waitForFile(path, func(s string) bool { return s == "ab" })
				if b, _ := os.ReadFile(path); string(b) != "ab" {
					enc.Encode(plugin.Message{ID: req.ID, Version: version, Error: "the other plugin did not arrive"})
					continue
				}
			} else {
				waitForFile(path, func(s string) bool { return s != "" })
				os.WriteFile(path, []byte("ab"), 0o644)
			}
		}
		msg := plugin.Message{ID: req.ID, Version: version, MaxAge: maxAge()}
		for _, w := range req.Widgets {
			width := w.Layout.Cell.Width
			if mode == "wrongsize" {
				width++
			}
			var buf bytes.Buffer
			png.Encode(&buf, image.NewGray(image.Rect(0, 0, width, w.Layout.Cell.Height)))
			res := plugin.Result{PNG: buf.Bytes()}
			if hint != "" {
				s := hint
				res.NextChange = &s
			}
			msg.Widgets = append(msg.Widgets, res)
		}
		switch mode {
		case "state", "stateonconfigure":
			raw := json.RawMessage(`{"n":1}`)
			msg.State = &raw
			msg.Blobs = map[string][]byte{"render.png": []byte("png")}
		case "badstate":
			raw := json.RawMessage(`[1,2]`)
			msg.State = &raw
			msg.Blobs = map[string][]byte{"../evil": []byte("x")}
		case "manyblobs":
			msg.Blobs = map[string][]byte{"a.png": []byte("a"), "b.png": []byte("b"), "c.png": []byte("c"), "d.png": []byte("d"), "e.png": []byte("e")}
		}
		enc.Encode(msg)
		if mode == "changed" {
			enc.Encode(plugin.Message{Version: version, Event: plugin.EventChanged, Changed: []string{"a"}})
		}
	}
}

// fakeGate makes a fake plugin wait for FAKE_GATE_RELEASE after it writes
// FAKE_GATE_READY, so a test can run work while a request is in flight.
func fakeGate() {
	ready, release := os.Getenv("FAKE_GATE_READY"), os.Getenv("FAKE_GATE_RELEASE")
	if ready != "" {
		os.WriteFile(ready, []byte("x"), 0o644)
	}
	if release != "" {
		waitForFile(release, func(s string) bool { return s != "" })
	}
}

// maxAge is the max_age the fake sends; FAKE_MAXAGE keeps a value valid longer
// than describeTTL for the declaration tests.
func maxAge() int {
	if v, err := strconv.Atoi(os.Getenv("FAKE_MAXAGE")); err == nil && v > 0 {
		return v
	}
	return 60
}

func appendFile(path string) {
	if path == "" {
		return
	}
	b, _ := os.ReadFile(path)
	os.WriteFile(path, append(b, 'x'), 0o644)
}

// appendLine adds one line to a log file the fake keeps for a test.
func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(line + "\n")
}

// waitForFile polls a file for up to two seconds until ok accepts its content.
// The fake plugin uses it to wait for its partner without timing math.
func waitForFile(path string, ok func(string) bool) {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && ok(string(b)) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func runs(path string) int {
	b, _ := os.ReadFile(path)
	return len(b)
}

type fake struct {
	t      *testing.T
	count  string
	starts string
}

func newFake(t *testing.T) *fake {
	dir := t.TempDir()
	return &fake{t: t, count: filepath.Join(dir, "count"), starts: filepath.Join(dir, "starts")}
}

func (f *fake) spec(mode string) map[string]Spec {
	exe, err := os.Executable()
	if err != nil {
		f.t.Fatal(err)
	}
	return map[string]Spec{"fake": {Name: "fake", Command: []string{exe}, Timeout: 10 * time.Second, Dir: f.t.TempDir(),
		Env:    map[string]string{"FAKE_PLUGIN": mode, "FAKE_COUNT": f.count, "FAKE_STARTS": f.starts},
		Config: map[string]any{"ok": true}}}
}

func newHost(t *testing.T, specs map[string]Spec) *Host {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := &Host{}
	h.Start(ctx)
	h.Configure(specs, Env{Language: "de", Timezone: "UTC"})
	return h
}

func batch(widgets ...page.WidgetRequest) page.Batch {
	return page.Batch{Levels: 4, Widgets: widgets}
}

func w(pluginName, widget string, width, height int) page.WidgetRequest {
	return page.WidgetRequest{Plugin: pluginName, Widget: widget, Layout: plugin.Layout{Cell: plugin.CellSize{Width: width, Height: height}}}
}

func TestHostCachesAndBatches(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	b := batch(w("fake", "a", 10, 5), w("fake", "b", 7, 3))
	for range 2 {
		out := h.Fetch(context.Background(), b)
		for i, r := range out {
			if r.Image == nil || r.Image.Bounds().Dx() != b.Widgets[i].Layout.Cell.Width {
				t.Fatalf("widget %d: %+v", i, r)
			}
		}
	}
	if n := runs(f.count); n != 1 {
		t.Errorf("plugin got %d requests, want 1 (one batch, then cached)", n)
	}
	b.Levels = 2 // another palette is another result
	h.Fetch(context.Background(), b)
	if n, s := runs(f.count), runs(f.starts); n != 2 || s != 1 {
		t.Errorf("requests %d (want 2), starts %d (want 1)", n, s)
	}
}

// TestHostNextChangeStopsCacheReuse checks that a next_change hint is parsed
// into the result and keeps the cached widget or value from being reused at
// or after that moment (ADR 0265).
func TestHostNextChangeStopsCacheReuse(t *testing.T) {
	f := newFake(t)
	at := time.Date(2026, 12, 23, 10, 15, 0, 0, time.UTC)
	specs := f.spec("values")
	spec := specs["fake"]
	spec.Env = maps.Clone(spec.Env)
	spec.Env["FAKE_NEXT_CHANGE"] = at.Format(time.RFC3339)
	specs["fake"] = spec
	h := newHost(t, specs)
	now := at.Add(-time.Minute)
	h.Now = func() time.Time { return now }

	b := batch(w("fake", "a", 10, 5))
	out := h.Fetch(context.Background(), b)
	if len(out) != 1 || out[0].Err != nil || !out[0].NextChange.Equal(at) {
		t.Fatalf("widget result: %+v", out)
	}
	h.Fetch(context.Background(), b)
	if n := runs(f.count); n != 1 {
		t.Fatalf("before the hint the cache was missed: %d requests", n)
	}
	now = at
	h.Fetch(context.Background(), b)
	if n := runs(f.count); n != 2 {
		t.Fatalf("at the hint the cache was reused: %d requests", n)
	}

	now = at.Add(-time.Minute)
	vb := page.ValueBatch{Values: []page.ValueRequest{{Plugin: "fake", Name: "a"}}}
	before := runs(f.count)
	vals := h.FetchValues(context.Background(), vb)
	if len(vals) != 1 || vals[0].Err != nil || !vals[0].NextChange.Equal(at) {
		t.Fatalf("value result: %+v", vals)
	}
	h.FetchValues(context.Background(), vb)
	if n := runs(f.count); n != before+1 {
		t.Fatalf("value cache missed before the hint: %d requests", n-before)
	}
	now = at
	h.FetchValues(context.Background(), vb)
	if n := runs(f.count); n != before+2 {
		t.Fatalf("value cache was reused at the hint: %d requests", n-before)
	}
}

// TestHostAsksPluginsInParallel checks that a page waits for its slowest
// plugin, not for the sum of all: two plugins that need each other answer only
// when both requests run at the same time.
func TestHostAsksPluginsInParallel(t *testing.T) {
	f := newFake(t)
	meet := filepath.Join(t.TempDir(), "meet")
	specs := map[string]Spec{}
	for name, mode := range map[string]string{"one": "meet-a", "two": "meet-b"} {
		spec := f.spec(mode)["fake"]
		spec.Name = name
		spec.Env = maps.Clone(spec.Env)
		spec.Env["FAKE_MEET"] = meet
		specs[name] = spec
	}
	h := newHost(t, specs)
	out := h.Fetch(context.Background(), batch(w("one", "a", 10, 5), w("two", "b", 10, 5)))
	for i, r := range out {
		if r.Err != nil || r.Image == nil {
			t.Fatalf("widget %d: %v", i, r.Err)
		}
	}
}

// TestHostKeepsDeclarationsWithoutAChange checks that the configuration loop,
// which runs every two seconds, does not drop the describe answers: their TTL
// of five minutes only ends early when a specification changed.
func TestHostKeepsDeclarationsWithoutAChange(t *testing.T) {
	f := newFake(t)
	specs := f.spec("values")
	count := filepath.Join(t.TempDir(), "describe")
	spec := specs["fake"]
	spec.Env = maps.Clone(spec.Env)
	spec.Env["FAKE_DESC_COUNT"] = count
	specs["fake"] = spec
	h := newHost(t, specs)
	ask := func() {
		t.Helper()
		out := h.FetchValues(context.Background(), page.ValueBatch{Values: []page.ValueRequest{{Plugin: "fake", Name: "a"}}})
		if len(out) != 1 || out[0].Err != nil {
			t.Fatalf("value: %+v", out)
		}
	}
	ask()
	h.Configure(specs, Env{Language: "de", Timezone: "UTC"})
	h.Configure(specs, Env{Language: "de", Timezone: "UTC"})
	ask()
	if n := runs(count); n != 1 {
		t.Fatalf("describe asked %d times, want 1", n)
	}
}

// TestHostProtocolReportsThePluginVersion keeps the protocol of a plugin
// that speaks the current version (ADR 0058).
func TestHostProtocolReportsThePluginVersion(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	if _, err := h.Describe(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	if got := h.Protocol("fake"); got != plugin.Version {
		t.Fatalf("protocol = %d, want %d", got, plugin.Version)
	}
}

// TestHostValidateConfigUsesAFreshProcess checks validate_config (ADR 0267):
// the request goes to a fresh process with no configure, no state directory
// and no widget request, returns keyed errors, and an older plugin reports the
// request as unsupported.
func TestHostValidateConfigUsesAFreshProcess(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	stateDir := filepath.Join(dir, "state")
	f := newFake(t)
	specs := f.spec("ok")
	spec := specs["fake"]
	spec.Env = maps.Clone(spec.Env)
	spec.Env["FAKE_CALLS"] = calls
	spec.StateDir = stateDir
	h := newHost(t, specs)

	errs, supported, err := h.ValidateConfig(context.Background(), spec, map[string]any{"ok": false})
	if err != nil || !supported {
		t.Fatalf("validate: supported %v err %v", supported, err)
	}
	want := []plugin.ConfigError{{Key: "ok", Message: "is required"}, {Message: "one setting is required"}}
	if !reflect.DeepEqual(errs, want) {
		t.Fatalf("errors = %+v, want %+v", errs, want)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("validation created the state directory: %v", err)
	}
	if got := strings.TrimSpace(mustReadFile(t, calls)); got != "validate_config" {
		t.Fatalf("calls = %q, want only validate_config", got)
	}

	errs, supported, err = h.ValidateConfig(context.Background(), spec, map[string]any{"ok": true})
	if err != nil || !supported || len(errs) != 0 {
		t.Fatalf("valid config: %+v supported %v err %v", errs, supported, err)
	}
	if n := runs(f.count); n != 0 {
		t.Fatalf("validation sent %d widget requests", n)
	}

	old := f.spec("novalidate")["fake"]
	old.Env = maps.Clone(old.Env)
	old.Env["FAKE_CALLS"] = filepath.Join(dir, "old-calls")
	errs, supported, err = h.ValidateConfig(context.Background(), old, map[string]any{"ok": false})
	if err != nil || supported || len(errs) != 0 {
		t.Fatalf("older plugin: errs %+v supported %v err %v", errs, supported, err)
	}
	if got := strings.TrimSpace(mustReadFile(t, filepath.Join(dir, "old-calls"))); got != "validate_config" {
		t.Fatalf("older plugin calls = %q", got)
	}
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestHostValues(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("values"))
	b := page.ValueBatch{Page: plugin.PageInfo{Title: "p"}, Values: []page.ValueRequest{
		{Plugin: "fake", Name: "a"}, {Plugin: "fake", Name: "b"}}}
	for range 2 {
		out := h.FetchValues(context.Background(), b)
		if len(out) != 2 || out[0].Err != nil || out[1].Err != nil {
			t.Fatalf("values: %+v", out)
		}
		if out[0].Value == nil || out[0].Value.Number == nil || *out[0].Value.Number != 12.5 ||
			out[0].Spec.Type != plugin.ValueNumber || out[0].Spec.Precision != 1 {
			t.Fatalf("number: %+v %+v", out[0].Value, out[0].Spec)
		}
		if out[1].Value == nil || out[1].Value.Text == nil || *out[1].Value.Text != "text" {
			t.Fatalf("text: %+v", out[1].Value)
		}
	}
	if n := runs(f.count); n != 1 {
		t.Errorf("plugin got %d values requests, want 1 (one batch, then cached)", n)
	}
	out := h.FetchValues(context.Background(), page.ValueBatch{Values: []page.ValueRequest{{Plugin: "fake", Name: "nope"}}})
	if len(out) != 1 || out[0].Err == nil || !strings.Contains(out[0].Err.Error(), "does not declare") {
		t.Fatalf("undeclared value: %+v", out)
	}
	out = h.FetchValues(context.Background(), page.ValueBatch{Values: []page.ValueRequest{{Plugin: "fake", Name: "bad"}}})
	if len(out) != 1 || out[0].Err == nil || !strings.Contains(out[0].Err.Error(), "no number") {
		t.Fatalf("empty value: %+v", out)
	}
}

// declSpecs configures the fake with a declaration file: while it holds "new",
// the fake declares the value "a" with another unit and precision, as a
// replaced program would (issue #285).
func declSpecs(t *testing.T, mode string) (map[string]Spec, string) {
	t.Helper()
	f := newFake(t)
	specs := f.spec(mode)
	path := filepath.Join(t.TempDir(), "decl")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := specs["fake"]
	spec.Env["FAKE_DECL"] = path
	specs["fake"] = spec
	return specs, path
}

func fetchValue(t *testing.T, h *Host, name string) page.Result {
	t.Helper()
	out := h.FetchValues(context.Background(), page.ValueBatch{Values: []page.ValueRequest{{Plugin: "fake", Name: name}}})
	if len(out) != 1 || out[0].Err != nil {
		t.Fatalf("value %s: %+v", name, out)
	}
	return out[0]
}

// TestHostDropsDeclarationsOnRestart checks that a plugin started again after
// a crash uses the declaration of the new program for a value it cached before
// (issue #285).
func TestHostDropsDeclarationsOnRestart(t *testing.T) {
	specs, decl := declSpecs(t, "values")
	h := newHost(t, specs)
	if r := fetchValue(t, h, "a"); r.Spec.Unit != "" || r.Spec.Precision != 1 {
		t.Fatalf("old declaration: %+v", r.Spec)
	}

	// The program file is replaced and the process crashes; the same command
	// starts the new program on the next request.
	if err := os.WriteFile(decl, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	for name, p := range h.procs {
		delete(h.procs, name)
		go p.stop()
	}
	h.mu.Unlock()

	// Another value starts the new process; its declarations and the results
	// of the old program go away, so the cached "a" is made again.
	fetchValue(t, h, "b")
	if r := fetchValue(t, h, "a"); r.Spec.Unit != "W" || r.Spec.Precision != 0 {
		t.Errorf("cached value kept the declaration of the old program: %+v", r.Spec)
	}
}

// TestHostDropsValuesWhenDeclarationChanges checks that a cached value is made
// again when the plugin answers describe with another declaration, before its
// max_age runs out (issue #285).
func TestHostDropsValuesWhenDeclarationChanges(t *testing.T) {
	specs, decl := declSpecs(t, "values")
	spec := specs["fake"]
	spec.Env["FAKE_MAXAGE"] = "3600"
	specs["fake"] = spec
	h := newHost(t, specs)
	base := time.Now()
	h.Now = func() time.Time { return base }
	if r := fetchValue(t, h, "a"); r.Spec.Unit != "" || r.Spec.Precision != 1 {
		t.Fatalf("old declaration: %+v", r.Spec)
	}

	// The value stays cached, but the describe answer is read again after its
	// TTL and differs.
	if err := os.WriteFile(decl, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.Now = func() time.Time { return base.Add(describeTTL + time.Second) }
	if r := fetchValue(t, h, "a"); r.Spec.Unit != "W" || r.Spec.Precision != 0 {
		t.Errorf("cached value kept an outdated declaration: %+v", r.Spec)
	}
}

// TestHostEnumValues checks the answer of an enum value (ADR 0127): a declared
// key passes, an empty answer stays empty for a missing key, and a key outside
// the declaration is an error for that cell.
func TestHostEnumValues(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("values"))
	out := h.FetchValues(context.Background(), page.ValueBatch{Values: []page.ValueRequest{
		{Plugin: "fake", Name: "state"},
		{Plugin: "fake", Name: "badenum"},
		{Plugin: "fake", Name: "emptyenum"},
	}})
	if len(out) != 3 {
		t.Fatalf("results: %+v", out)
	}
	if out[0].Err != nil || out[0].Value == nil || out[0].Value.Type() != plugin.ValueEnum || *out[0].Value.Enum != "low" {
		t.Fatalf("declared key: %+v %+v", out[0].Value, out[0].Err)
	}
	if out[1].Err == nil || !strings.Contains(out[1].Err.Error(), "not one of") {
		t.Fatalf("an undeclared key must be an error: %+v", out[1])
	}
	if out[2].Err != nil || out[2].Value == nil || out[2].Value.Type() != "" {
		t.Fatalf("an empty enum answer must stay empty: %+v %+v", out[2].Value, out[2].Err)
	}
}

func TestHostValuesGroupByArguments(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("values"))
	args := func(n float64) map[string]any { return map[string]any{"n": n} }
	b := page.ValueBatch{Values: []page.ValueRequest{
		{Plugin: "fake", Name: "echo", Args: args(1)},
		{Plugin: "fake", Name: "echo", Args: args(2)},
	}}
	out := h.FetchValues(context.Background(), b)
	if len(out) != 2 || out[0].Err != nil || out[1].Err != nil {
		t.Fatalf("values: %+v", out)
	}
	if got := *out[0].Value.Text; got != "map[n:1]" {
		t.Errorf("first value = %q, want its own arguments", got)
	}
	if got := *out[1].Value.Text; got != "map[n:2]" {
		t.Errorf("second value = %q, want its own arguments", got)
	}
	if n := runs(f.count); n != 2 {
		t.Errorf("plugin got %d values requests, want 2 (one per argument set)", n)
	}
	// The same arguments come from the cache.
	h.FetchValues(context.Background(), b)
	if n := runs(f.count); n != 2 {
		t.Errorf("plugin got %d values requests after the cache hit, want 2", n)
	}
}

func TestHostValuesNotFirst(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("values"))
	// The fake's values surround one of a plugin that is not configured, so
	// its batch indices are not its positions in jobs (issue #268).
	out := h.FetchValues(context.Background(), page.ValueBatch{Values: []page.ValueRequest{
		{Plugin: "fake", Name: "a"},
		{Plugin: "nope", Name: "x"},
		{Plugin: "fake", Name: "b"},
	}})
	if len(out) != 3 {
		t.Fatalf("results: %+v", out)
	}
	if out[0].Err != nil || out[0].Value == nil || out[0].Value.Number == nil || *out[0].Value.Number != 12.5 {
		t.Errorf("first value: %+v", out[0])
	}
	if out[1].Err == nil || !strings.Contains(out[1].Err.Error(), "not configured") {
		t.Errorf("middle value: %+v", out[1])
	}
	if out[2].Err != nil || out[2].Value == nil || out[2].Value.Text == nil || *out[2].Value.Text != "text" {
		t.Errorf("last value: %+v", out[2])
	}
	// The host is still usable, so no panic left the lock behind.
	again := h.FetchValues(context.Background(), page.ValueBatch{Values: []page.ValueRequest{
		{Plugin: "fake", Name: "b"}}})
	if len(again) != 1 || again[0].Err != nil {
		t.Fatalf("the host did not answer after the values: %+v", again)
	}
}

type builtinStub struct{}

func (builtinStub) Describe() plugin.Description { return plugin.Description{Title: "stub"} }

func (builtinStub) Configure(plugin.Values, *plugin.Request) error { return nil }

func (builtinStub) Render(*plugin.Request, plugin.WidgetRequest, *image.Paletted) error { return nil }

func TestHostBuiltinAfterPlugin(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	h.Builtin = map[string]plugin.Handler{"paperboy": builtinStub{}}
	out := h.Fetch(context.Background(), page.Batch{Levels: 2, Widgets: []page.WidgetRequest{
		{Plugin: "fake", Widget: "a", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 10, Height: 1}}},
		{Plugin: "paperboy", Widget: "status-bar", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 10, Height: 1}}},
	}})
	if len(out) != 2 || out[0].Err != nil || out[0].Image == nil {
		t.Fatalf("fake widget: %+v", out[0])
	}
	if out[1].Err != nil || out[1].Image == nil {
		t.Fatalf("builtin widget: %+v", out[1])
	}
}

// TestHostRecordsExitAndStderr checks that the runtime page can say how a
// plugin ended and show its last error output (issue #306).
func TestHostRecordsExitAndStderr(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("fail"))
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 1, 1))); out[0].Err == nil {
		t.Fatalf("a broken plugin must fail: %+v", out[0])
	}
	var row PluginStat
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := h.Stats(time.Now())
		if len(rows) == 1 && rows[0].LastExit != nil {
			row = rows[0]
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if row.LastExit == nil {
		t.Fatal("no exit recorded")
	}
	if row.LastExit.Code != 1 {
		t.Errorf("exit code = %d, want 1", row.LastExit.Code)
	}
	if row.Running {
		t.Error("the plugin is still marked running")
	}
	if got := strings.Join(row.Stderr, "\n"); !strings.Contains(got, "broken") {
		t.Errorf("stderr = %q, want the plugin's error output", got)
	}
}

func TestHostFailureKeepsStaleResult(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	b := batch(w("fake", "a", 10, 5))
	h.Fetch(context.Background(), b)
	for _, e := range h.cache {
		e.expires = time.Time{}
	}
	h.Configure(f.spec("fail"), Env{Language: "de", Timezone: "UTC"})
	// A changed configuration drops the old results.
	if out := h.Fetch(context.Background(), b); out[0].Err == nil {
		t.Fatalf("want an error after the restart failed, got %+v", out[0])
	}
	h.Configure(f.spec("ok"), Env{Language: "de", Timezone: "UTC"})
	h.mu.Lock()
	delete(h.failing, "fake")
	h.mu.Unlock()
	h.Fetch(context.Background(), b)
	for _, e := range h.cache {
		e.expires = time.Time{}
	}
	h.stopAll()
	h.mu.Lock()
	spec := h.specs["fake"]
	spec.Command = []string{"/nonexistent/plugin"}
	h.specs["fake"] = spec
	h.mu.Unlock()
	out := h.Fetch(context.Background(), b)
	if out[0].Image == nil || !out[0].Stale {
		t.Fatalf("want the stale image, got %+v", out[0])
	}
}

func TestHostRejectsWrongSizeAndUnknownPlugins(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("wrongsize"))
	out := h.Fetch(context.Background(), batch(w("fake", "a", 10, 5), w("nope", "a", 1, 1)))
	if out[0].Err == nil || !strings.Contains(out[0].Err.Error(), "requested 10x5") || out[1].Err == nil {
		t.Fatalf("want errors, got %+v", out)
	}
}

func TestHostRejectsOtherProtocolVersions(t *testing.T) {
	for mode, want := range map[string]string{
		"noversion":  "reports no protocol version",
		"oldversion": "needs at least 13",
		"ok":         "", // control: the same plugin with the right version works
	} {
		f := newFake(t)
		h := newHost(t, f.spec(mode))
		out := h.Fetch(context.Background(), batch(w("fake", "a", 1, 1)))
		if want == "" {
			if out[0].Err != nil {
				t.Errorf("%s: %v", mode, out[0].Err)
			}
			continue
		}
		if out[0].Err == nil || !strings.Contains(out[0].Err.Error(), want) {
			t.Errorf("%s: want %q, got %+v", mode, want, out[0])
		}
		h.mu.Lock()
		n := len(h.procs)
		h.mu.Unlock()
		if n != 0 {
			t.Errorf("%s: incompatible plugin still registered", mode)
		}
	}
}

func TestHostConfigureRejected(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("badconfig"))
	out := h.Fetch(context.Background(), batch(w("fake", "a", 1, 1)))
	if out[0].Err == nil || !strings.Contains(out[0].Err.Error(), "config rejected") {
		t.Fatalf("want the configure error, got %+v", out[0])
	}
}

func TestHostKeepsProcessAndRestartsOnChange(t *testing.T) {
	f := newFake(t)
	specs := f.spec("ok")
	h := newHost(t, specs)
	for i := range 3 {
		if out := h.Fetch(context.Background(), batch(w("fake", "a", 10+i, 5))); out[0].Image == nil {
			t.Fatalf("render %d: %+v", i, out[0])
		}
	}
	if n := runs(f.starts); n != 1 {
		t.Errorf("plugin started %d times, want 1", n)
	}
	changed := specs["fake"]
	changed.Config = map[string]any{"ok": true, "more": 1}
	h.Configure(map[string]Spec{"fake": changed}, Env{Language: "de", Timezone: "UTC"})
	h.Fetch(context.Background(), batch(w("fake", "a", 10, 5)))
	if n := runs(f.starts); n != 2 {
		t.Errorf("plugin started %d times after a config change, want 2", n)
	}
}

func TestHostKeepsPluginState(t *testing.T) {
	f := newFake(t)
	stateDir := filepath.Join(t.TempDir(), "state", "fake")
	seen := filepath.Join(t.TempDir(), "state")
	blobs := filepath.Join(t.TempDir(), "blobs")
	env := filepath.Join(t.TempDir(), "env")
	specs := f.spec("state")
	s := specs["fake"]
	s.StateDir = stateDir
	s.Env["FAKE_STATE"], s.Env["FAKE_BLOBS"], s.Env["FAKE_ENV"] = seen, blobs, env
	specs["fake"] = s
	h := newHost(t, specs)
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 10, 5))); out[0].Err != nil {
		t.Fatal(out[0].Err)
	}
	if fi, err := os.Stat(stateDir); err != nil || !fi.IsDir() {
		t.Fatalf("state directory: %v", err)
	}
	// The answer's state and blob are stored, readable by the owner only.
	data, err := os.ReadFile(filepath.Join(stateDir, "state.json"))
	if err != nil || string(data) != `{"n":1}` {
		t.Fatalf("state file: %q (%v)", data, err)
	}
	if fi, err := os.Stat(filepath.Join(stateDir, "state.json")); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("state file mode: %v %v", fi, err)
	}
	if data, err := os.ReadFile(filepath.Join(stateDir, "blobs", "render.png")); err != nil || string(data) != "png" {
		t.Fatalf("blob: %q (%v)", data, err)
	}
	// The plugin has no writable directory of its own.
	if data, err := os.ReadFile(env); err != nil || string(data) != "" {
		t.Fatalf("PAPERBOY_STATE_DIR: %q (%v)", data, err)
	}
	// A restart, e.g. after a config change, hands the state and the blob back.
	changed := specs["fake"]
	changed.Config = map[string]any{"ok": true, "more": 1}
	h.Configure(map[string]Spec{"fake": changed}, Env{Language: "de", Timezone: "UTC"})
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 10, 5))); out[0].Err != nil {
		t.Fatal(out[0].Err)
	}
	if data, err := os.ReadFile(seen); err != nil || string(data) != `{"n":1}` {
		t.Fatalf("state after the restart: %q (%v)", data, err)
	}
	if data, err := os.ReadFile(blobs); err != nil || string(data) != "render.png=png" {
		t.Fatalf("blobs after the restart: %q (%v)", data, err)
	}
}

func TestHostLoadsStoredStateBeforeConfigure(t *testing.T) {
	f := newFake(t)
	stateDir := filepath.Join(t.TempDir(), "state", "fake")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stored := `{"n":1}`
	if err := os.WriteFile(filepath.Join(stateDir, "state.json"), []byte(stored), 0o600); err != nil {
		t.Fatal(err)
	}
	seen := filepath.Join(t.TempDir(), "state")
	specs := f.spec("stateonconfigure")
	s := specs["fake"]
	s.StateDir = stateDir
	s.Env["FAKE_STATE"] = seen
	specs["fake"] = s
	h := newHost(t, specs)
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 10, 5))); out[0].Err != nil {
		t.Fatal(out[0].Err)
	}
	// The configure answer must not replace the stored state before it is
	// handed back in the state request (ADR 0081).
	if data, err := os.ReadFile(seen); err != nil || string(data) != stored {
		t.Fatalf("state passed to the plugin: %q (%v), want %q", data, err, stored)
	}
}

func TestHostIgnoresUnusableState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "fake")
	specs := newFake(t).spec("badstate")
	s := specs["fake"]
	s.StateDir = dir
	specs["fake"] = s
	h := newHost(t, specs)
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 10, 5))); out[0].Err != nil {
		t.Fatalf("the widget must still render: %v", out[0].Err)
	}
	if _, err := os.Stat(filepath.Join(dir, "state.json")); !os.IsNotExist(err) {
		t.Fatalf("state that is no object was stored: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "blobs")); err == nil && len(entries) > 0 {
		t.Fatalf("a blob with an unsafe name was stored: %v", entries)
	}
}

func TestHostAcceptsNewerProtocol(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("newer"))
	// A newer plugin is accepted; version 13 is the floor (ADR 0081).
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 10, 5))); out[0].Err != nil {
		t.Fatalf("a newer protocol must run: %v", out[0].Err)
	}
}

func TestHostRejectsProtocolBelowTheCut(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("oldversion"))
	out := h.Fetch(context.Background(), batch(w("fake", "a", 10, 5)))
	if out[0].Err == nil || !strings.Contains(out[0].Err.Error(), "needs at least 13") {
		t.Fatalf("protocol 12 must be refused: %+v", out[0])
	}
}

func TestHostLimitsBlobs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "fake")
	specs := newFake(t).spec("manyblobs")
	s := specs["fake"]
	s.StateDir = dir
	specs["fake"] = s
	h := newHost(t, specs)
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 10, 5))); out[0].Err != nil {
		t.Fatal(out[0].Err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "blobs"))
	if err != nil || len(entries) != maxBlobs {
		t.Fatalf("blobs stored: %d (%v)", len(entries), err)
	}
}

func TestValidStateObject(t *testing.T) {
	for _, ok := range []string{`{}`, ` {"a":1} `, `null`} {
		if !validStateObject([]byte(ok)) {
			t.Fatalf("%q is state", ok)
		}
	}
	for _, bad := range []string{``, `{`, `[1]`, `"x"`, `1`} {
		if validStateObject([]byte(bad)) {
			t.Fatalf("%q is no state object", bad)
		}
	}
}

func TestHostChangedEventRefreshesInBackground(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("changed"))
	h.Fetch(context.Background(), batch(w("fake", "a", 4, 4)))
	waitFor(t, func() bool { return runs(f.count) >= 2 }, "background refresh after the changed event")
}

func TestHostRestartsHangingPlugin(t *testing.T) {
	f := newFake(t)
	specs := f.spec("hang")
	s := specs["fake"]
	s.Timeout = 300 * time.Millisecond
	specs["fake"] = s
	h := newHost(t, specs)
	out := h.Fetch(context.Background(), batch(w("fake", "a", 1, 1)))
	if out[0].Err == nil || !strings.Contains(out[0].Err.Error(), "no answer") {
		t.Fatalf("want timeout, got %+v", out[0])
	}
	h.mu.Lock()
	n := len(h.procs)
	h.mu.Unlock()
	if n != 0 {
		t.Error("hanging plugin still registered")
	}
}

func TestHostEvictsIdleResults(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	now := time.Now()
	h.Now = func() time.Time { return now }
	h.Fetch(context.Background(), batch(w("fake", "a", 1, 1)))
	now = now.Add(2 * time.Hour)
	h.maintain(context.Background())
	if len(h.cache) != 0 {
		t.Fatalf("idle result kept: %d", len(h.cache))
	}
}

type builtinPlugin struct{}

func (builtinPlugin) Describe() plugin.Description                   { return plugin.Description{Title: "b"} }
func (builtinPlugin) Configure(plugin.Values, *plugin.Request) error { return nil }
func (builtinPlugin) Render(_ *plugin.Request, _ plugin.WidgetRequest, _ *image.Paletted) error {
	return nil
}

type statusPlugin struct {
	got *plugin.ServerStatus
}

func (statusPlugin) Describe() plugin.Description                   { return plugin.Description{Title: "s"} }
func (statusPlugin) Configure(plugin.Values, *plugin.Request) error { return nil }
func (p *statusPlugin) Render(req *plugin.Request, _ plugin.WidgetRequest, _ *image.Paletted) error {
	p.got = req.ServerStatus
	return nil
}

func TestHostBuiltinGetsServerStatus(t *testing.T) {
	p := &statusPlugin{}
	h := &Host{Builtin: map[string]plugin.Handler{"b": p}}
	b := batch(w("b", "x", 3, 2))
	b.ServerStatus = &plugin.ServerStatus{CurrentDeviceStatus: &plugin.DeviceStatus{ID: "kueche"}}
	if out := h.Fetch(context.Background(), b); out[0].Err != nil {
		t.Fatal(out[0].Err)
	}
	if p.got == nil || p.got.CurrentDeviceStatus == nil || p.got.CurrentDeviceStatus.ID != "kueche" {
		t.Fatalf("built-in got %+v", p.got)
	}
}

func TestHostBuiltinValues(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 34, 0, 0, time.UTC)
	status := &plugin.ServerStatus{CurrentDeviceStatus: &plugin.DeviceStatus{
		ID: "kueche",
		Readings: map[string]plugin.Reading{
			"temperature": {Value: 21.5, Taken: now},
			"humidity":    {Value: 45, Taken: now},
		},
	}}
	h := &Host{Builtin: map[string]plugin.Handler{builtin.Name: builtin.Plugin{}}}
	h.Configure(nil, Env{Language: "de", Timezone: "UTC"})
	h.Now = func() time.Time { return now }
	out := h.FetchValues(context.Background(), page.ValueBatch{
		Page:         plugin.PageInfo{Title: "Werte"},
		ServerStatus: status,
		Values: []page.ValueRequest{
			{Plugin: builtin.Name, Name: "title"},
			{Plugin: builtin.Name, Name: "time"},
			{Plugin: builtin.Name, Name: "temperature"},
			{Plugin: builtin.Name, Name: "humidity"},
		},
	})
	if len(out) != 4 {
		t.Fatalf("values: %d results", len(out))
	}
	for i, r := range out {
		if r.Err != nil {
			t.Fatalf("value %d: %v", i, r.Err)
		}
	}
	if out[0].Value == nil || out[0].Value.Text == nil || *out[0].Value.Text != "Werte" {
		t.Errorf("title: %+v", out[0].Value)
	}
	if out[1].Value == nil || out[1].Value.Timestamp == nil || *out[1].Value.Timestamp != "2026-11-15T12:34:00Z" {
		t.Errorf("time: %+v", out[1].Value)
	}
	if out[2].Value == nil || out[2].Value.Number == nil || *out[2].Value.Number != 21.5 ||
		out[2].Spec.Unit != "°C" || out[2].Spec.Precision != 1 {
		t.Errorf("temperature: %+v %+v", out[2].Value, out[2].Spec)
	}
	if out[3].Value == nil || out[3].Value.Number == nil || *out[3].Value.Number != 45 ||
		out[3].Spec.Unit != "%" || out[3].Spec.Precision != 0 {
		t.Errorf("humidity: %+v %+v", out[3].Value, out[3].Spec)
	}

	// A missing reading fails only its own value; title and time in the same
	// request still resolve.
	status.CurrentDeviceStatus.Readings = map[string]plugin.Reading{"humidity": {Value: 45, Taken: now}}
	out = h.FetchValues(context.Background(), page.ValueBatch{
		Page:         plugin.PageInfo{Title: "Werte"},
		ServerStatus: status,
		Values: []page.ValueRequest{
			{Plugin: builtin.Name, Name: "temperature"},
			{Plugin: builtin.Name, Name: "title"},
			{Plugin: builtin.Name, Name: "humidity"},
			{Plugin: builtin.Name, Name: "time"},
		},
	})
	if out[0].Err == nil || !strings.Contains(out[0].Err.Error(), "no value") {
		t.Errorf("missing temperature: %+v", out[0])
	}
	if out[1].Err != nil || out[1].Value == nil || out[1].Value.Text == nil || *out[1].Value.Text != "Werte" {
		t.Errorf("title beside missing temperature: %+v", out[1])
	}
	if out[2].Err != nil || out[2].Value == nil || out[2].Value.Number == nil || *out[2].Value.Number != 45 {
		t.Errorf("humidity beside missing temperature: %+v", out[2])
	}
	if out[3].Err != nil || out[3].Value == nil || out[3].Value.Timestamp == nil {
		t.Errorf("time beside missing temperature: %+v", out[3])
	}
}

func TestHostBuiltin(t *testing.T) {
	h := &Host{Builtin: map[string]plugin.Handler{"b": builtinPlugin{}}}
	out := h.Fetch(context.Background(), batch(w("b", "x", 3, 2)))
	if out[0].Image == nil || out[0].Image.Bounds().Dx() != 3 {
		t.Fatalf("builtin: %+v", out[0])
	}
	if d, err := h.Describe(context.Background(), "b"); err != nil || d.Title != "b" {
		t.Fatalf("describe: %v %v", d, err)
	}
}

// TestHostBoundsStdinWriteAtStartup checks that a plugin which stops reading
// stdin cannot block its start; the write timeout kills it (issue #850).
func TestHostBoundsStdinWriteAtStartup(t *testing.T) {
	f := newFake(t)
	specs := f.spec("noread")
	spec := specs["fake"]
	spec.Timeout = 300 * time.Millisecond
	spec.Config = map[string]any{"ok": true, "big": strings.Repeat("x", 512<<10)}
	specs["fake"] = spec
	h := newHost(t, specs)
	done := make(chan []page.Result, 1)
	start := time.Now()
	go func() { done <- h.Fetch(context.Background(), batch(w("fake", "a", 4, 4))) }()
	select {
	case out := <-done:
		if out[0].Err == nil || !strings.Contains(out[0].Err.Error(), "no answer") {
			t.Fatalf("want a write timeout, got %+v", out[0])
		}
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Fatalf("write timeout took %s", elapsed)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("write to plugin stdin blocked")
	}
	h.mu.Lock()
	n := len(h.procs)
	h.mu.Unlock()
	if n != 0 {
		t.Fatal("a plugin that timed out during configure was registered")
	}
}

// gateSpecs returns specs for a mode with a gate on render requests and the
// paths that control it.
func gateSpecs(t *testing.T, mode string) (map[string]Spec, string, string) {
	t.Helper()
	f := newFake(t)
	dir := t.TempDir()
	ready, release := filepath.Join(dir, "ready"), filepath.Join(dir, "release")
	specs := f.spec(mode)
	spec := specs["fake"]
	spec.Env = maps.Clone(spec.Env)
	spec.Env["FAKE_GATE_READY"], spec.Env["FAKE_GATE_RELEASE"] = ready, release
	specs["fake"] = spec
	return specs, ready, release
}

// TestHostUnchangedConfigureKeepsRequests checks that the configuration
// watcher polling the same specification does not invalidate in-flight
// requests or their cached result.
func TestHostUnchangedConfigureKeepsRequests(t *testing.T) {
	specs, ready, release := gateSpecs(t, "gate")
	h := newHost(t, specs)
	h.mu.Lock()
	gen := h.configGen
	h.mu.Unlock()
	done := make(chan []page.Result, 1)
	go func() { done <- h.Fetch(context.Background(), batch(w("fake", "a", 4, 4))) }()
	waitFor(t, func() bool { _, err := os.Stat(ready); return err == nil }, "the render request to reach the plugin")
	for range 3 {
		h.Configure(specs, Env{Language: "de", Timezone: "UTC"})
	}
	h.mu.Lock()
	after := h.configGen
	h.mu.Unlock()
	if after != gen {
		t.Fatalf("an unchanged configuration advanced the generation from %d to %d", gen, after)
	}
	if err := os.WriteFile(release, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-done:
		if out[0].Err != nil || out[0].Image == nil {
			t.Fatalf("in-flight fetch failed: %+v", out[0])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the in-flight fetch did not finish")
	}
	h.mu.Lock()
	entries := len(h.cache)
	h.mu.Unlock()
	if entries != 1 {
		t.Fatalf("the in-flight result entered %d cache entries, want 1", entries)
	}
}

// TestHostConfigChangeDropsInFlightResult checks that an in-flight result of
// an older configuration never enters the cache (issue #851).
func TestHostConfigChangeDropsInFlightResult(t *testing.T) {
	specs, ready, release := gateSpecs(t, "gate")
	spec := specs["fake"]
	starts := spec.Env["FAKE_STARTS"]
	h := newHost(t, specs)
	done := make(chan []page.Result, 1)
	go func() { done <- h.Fetch(context.Background(), batch(w("fake", "a", 4, 4))) }()
	waitFor(t, func() bool { _, err := os.Stat(ready); return err == nil }, "the render request to reach the plugin")
	changed := spec
	changed.Config = map[string]any{"ok": true, "version": 2}
	h.Configure(map[string]Spec{"fake": changed}, Env{Language: "de", Timezone: "UTC"})
	if err := os.WriteFile(release, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the in-flight fetch did not finish")
	}
	h.mu.Lock()
	entries := len(h.cache)
	h.mu.Unlock()
	if entries != 0 {
		t.Fatalf("an in-flight result entered the cache after a configuration change: %d entries", entries)
	}
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 4, 4))); out[0].Err != nil || out[0].Image == nil {
		t.Fatalf("fetch with the new configuration: %+v", out[0])
	}
	if n := runs(starts); n != 2 {
		t.Fatalf("plugin started %d times, want 2", n)
	}
}

// TestHostStaleSnapshotDoesNotStartPlugin checks that a removed plugin does
// not start from a snapshot of the old configuration (issue #851).
func TestHostStaleSnapshotDoesNotStartPlugin(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	h.mu.Lock()
	oldSpec, oldGen := h.specs["fake"], h.configGen
	h.mu.Unlock()
	h.Configure(map[string]Spec{}, Env{Language: "de", Timezone: "UTC"})
	p, err := h.process(oldSpec, oldGen)
	if !errors.Is(err, errConfigChanged) || p != nil {
		t.Fatalf("stale process start: p=%v err=%v", p, err)
	}
	if n := runs(f.starts); n != 0 {
		t.Fatalf("a removed plugin started %d times from a stale snapshot", n)
	}
	out := h.Fetch(context.Background(), batch(w("fake", "a", 4, 4)))
	if out[0].Err == nil || !strings.Contains(out[0].Err.Error(), "not configured") {
		t.Fatalf("removed plugin fetch: %+v", out[0])
	}
}

// TestHostConfigChangeDuringConfigureDoesNotRegisterPlugin checks that a
// process removed while it configures is stopped and never registered
// (issue #851).
func TestHostConfigChangeDuringConfigureDoesNotRegisterPlugin(t *testing.T) {
	specs, ready, release := gateSpecs(t, "slowconfig")
	starts := specs["fake"].Env["FAKE_STARTS"]
	h := newHost(t, specs)
	done := make(chan []page.Result, 1)
	go func() { done <- h.Fetch(context.Background(), batch(w("fake", "a", 4, 4))) }()
	waitFor(t, func() bool { _, err := os.Stat(ready); return err == nil }, "configure to reach the plugin")
	h.Configure(map[string]Spec{}, Env{Language: "de", Timezone: "UTC"})
	if err := os.WriteFile(release, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-done:
		if out[0].Err == nil {
			t.Fatalf("a removed plugin answered: %+v", out[0])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the in-flight fetch did not finish")
	}
	h.mu.Lock()
	n := len(h.procs)
	h.mu.Unlock()
	if n != 0 {
		t.Fatal("a plugin removed during configure was registered")
	}
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 4, 4))); out[0].Err == nil {
		t.Fatalf("removed plugin answered: %+v", out[0])
	}
	if n := runs(starts); n != 1 {
		t.Fatalf("plugin started %d times, want 1", n)
	}
}

// TestHostChangedEventDuringConfigure checks that a plugin which reports a
// changed event before its configure answer still starts (issue #836).
func TestHostChangedEventDuringConfigure(t *testing.T) {
	f := newFake(t)
	specs := f.spec("changedconfig")
	spec := specs["fake"]
	spec.Timeout = 2 * time.Second
	specs["fake"] = spec
	h := newHost(t, specs)
	out := h.Fetch(context.Background(), batch(w("fake", "a", 4, 4)))
	if out[0].Err != nil || out[0].Image == nil {
		t.Fatalf("plugin with an early changed event failed: %+v", out[0])
	}
}

// TestHostStaysResponsiveWhileAPluginConfigures checks that configure does not
// hold the host lock (issue #836).
func TestHostStaysResponsiveWhileAPluginConfigures(t *testing.T) {
	f := newFake(t)
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	release := filepath.Join(dir, "release")
	specs := f.spec("slowconfig")
	spec := specs["fake"]
	spec.Env = maps.Clone(spec.Env)
	spec.Env["FAKE_GATE_READY"], spec.Env["FAKE_GATE_RELEASE"] = ready, release
	specs["fake"] = spec
	h := newHost(t, specs)
	done := make(chan []page.Result, 1)
	go func() { done <- h.Fetch(context.Background(), batch(w("fake", "a", 4, 4))) }()
	waitFor(t, func() bool { _, err := os.Stat(ready); return err == nil }, "plugin configure to start")
	statsDone := make(chan struct{})
	go func() {
		h.Stats(time.Now())
		close(statsDone)
	}()
	select {
	case <-statsDone:
	case <-time.After(time.Second):
		t.Fatal("Stats blocked while a plugin configured")
	}
	if err := os.WriteFile(release, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-done:
		if out[0].Err != nil || out[0].Image == nil {
			t.Fatalf("fetch: %+v", out[0])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fetch did not finish after configure")
	}
}

// TestHostKeepsPartialGroupResults checks that a plugin-reported error for one
// argument set marks only that group and does not pause the plugin (issue #849).
func TestHostKeepsPartialGroupResults(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("rejectargs"))
	b := page.ValueBatch{Values: []page.ValueRequest{
		{Plugin: "fake", Name: "echo", Args: map[string]any{"bad": false, "n": 1}},
		{Plugin: "fake", Name: "echo", Args: map[string]any{"bad": true, "n": 2}},
		{Plugin: "fake", Name: "echo", Args: map[string]any{"bad": false, "n": 3}},
	}}
	out := h.FetchValues(context.Background(), b)
	if len(out) != 3 {
		t.Fatalf("results: %+v", out)
	}
	if out[0].Err != nil || out[0].Value == nil || *out[0].Value.Text != "map[bad:false n:1]" {
		t.Fatalf("first group lost its result: %+v", out[0])
	}
	if out[1].Err == nil || !strings.Contains(out[1].Err.Error(), "invalid arguments") {
		t.Fatalf("second group: %+v", out[1])
	}
	if out[2].Err != nil || out[2].Value == nil || *out[2].Value.Text != "map[bad:false n:3]" {
		t.Fatalf("third group lost its result: %+v", out[2])
	}
	h.mu.Lock()
	_, failing := h.failing["fake"]
	h.mu.Unlock()
	if failing {
		t.Fatal("a plugin-reported error paused the plugin")
	}
	if out := h.FetchValues(context.Background(), page.ValueBatch{Values: []page.ValueRequest{{Plugin: "fake", Name: "a"}}}); out[0].Err != nil {
		t.Fatalf("the plugin was paused: %+v", out[0])
	}
	if n := runs(f.starts); n != 1 {
		t.Fatalf("plugin started %d times, want 1", n)
	}
}

// TestHostClientCancelDoesNotPausePlugin checks that a canceled request does
// not pause or restart the plugin process (issue #849).
func TestHostClientCancelDoesNotPausePlugin(t *testing.T) {
	f := newFake(t)
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	release := filepath.Join(dir, "release")
	specs := f.spec("gate")
	spec := specs["fake"]
	spec.Env = maps.Clone(spec.Env)
	spec.Env["FAKE_GATE_READY"], spec.Env["FAKE_GATE_RELEASE"] = ready, release
	specs["fake"] = spec
	h := newHost(t, specs)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan []page.Result, 1)
	go func() { done <- h.Fetch(ctx, batch(w("fake", "a", 4, 4))) }()
	waitFor(t, func() bool { _, err := os.Stat(ready); return err == nil }, "the request to reach the plugin")
	cancel()
	select {
	case out := <-done:
		if out[0].Err == nil {
			t.Fatalf("a canceled request must fail: %+v", out[0])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled fetch did not return")
	}
	h.mu.Lock()
	_, failing := h.failing["fake"]
	h.mu.Unlock()
	if failing {
		t.Fatal("a client cancel paused the plugin")
	}
	if err := os.WriteFile(release, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := h.Fetch(context.Background(), batch(w("fake", "a", 4, 4))); out[0].Err != nil {
		t.Fatalf("fetch after the cancel: %+v", out[0])
	}
	if n := runs(f.starts); n != 1 {
		t.Fatalf("plugin started %d times, want 1", n)
	}
}

// TestHostDescribeRespectsFailurePause checks that describe does not ask a
// failing plugin before its pause ends (issue #836).
func TestHostDescribeRespectsFailurePause(t *testing.T) {
	f := newFake(t)
	h := newHost(t, f.spec("ok"))
	h.mu.Lock()
	h.failing = map[string]time.Time{"fake": time.Now().Add(time.Minute)}
	h.mu.Unlock()
	if _, err := h.Describe(context.Background(), "fake"); err == nil || !strings.Contains(err.Error(), "failed recently") {
		t.Fatalf("describe ignored the failure pause: %v", err)
	}
	if n := runs(f.starts); n != 0 {
		t.Fatalf("a failing plugin was started %d times", n)
	}
	h.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if _, err := h.Describe(context.Background(), "fake"); err != nil {
		t.Fatalf("describe after the pause: %v", err)
	}
	if n := runs(f.starts); n != 1 {
		t.Fatalf("starts = %d, want 1", n)
	}
}

func waitFor(t *testing.T, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
