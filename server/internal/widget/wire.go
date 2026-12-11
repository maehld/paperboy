package widget

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/maehld/paperboy/sdk/plugin"
)

// The plugin editor shows what a plugin exchanges with Paperboy (ADR 0220).
// The counters run all the time; the payload capture is a switch per plugin and
// ends by itself, because a request may carry tokens and a plugin's answer may
// carry megabytes of PNG data.

const (
	// traceWindow bounds one capture. The operator can start it again.
	traceWindow = 15 * time.Minute
	// maxFrames bounds the ring per plugin.
	maxFrames = 100
	// previewBytes bounds one shortened payload.
	previewBytes = 2 << 10
)

// Directions of one exchange, as the runtime view labels them.
const (
	DirectionRequest = "request"
	DirectionAnswer  = "answer"
	DirectionEvent   = "event"
	DirectionError   = "error"
)

// Frame is one protocol line, shortened for the runtime view.
type Frame struct {
	At        time.Time
	Direction string
	ID        string
	Action    string
	Duration  time.Duration
	Bytes     int64
	Error     string
	Body      string // redacted preview, empty without a capture
}

// ActionStat is one protocol action and how its requests went.
type ActionStat struct {
	Action    string
	Requests  int64
	Answers   int64
	Errors    int64
	BytesOut  int64
	BytesIn   int64
	Last      time.Time
	LastError string
	Total     time.Duration
	Max       time.Duration
	done      int64
}

// Average is the average duration of the finished requests.
func (a ActionStat) Average() time.Duration {
	if a.done == 0 {
		return 0
	}
	return a.Total / time.Duration(a.done)
}

// Traffic is what the runtime view shows for one plugin: the counters since
// Paperboy started collecting and the recent exchanges.
type Traffic struct {
	Since   time.Time
	Active  bool // the payload capture runs
	Until   time.Time
	Actions []ActionStat
	Events  int64
	Invalid int64 // lines the plugin wrote that no JSON object parsed
	Frames  []Frame
}

// wireActionOrder is the order of the protocol actions in the table.
var wireActionOrder = []string{
	plugin.ActionConfigure, plugin.ActionLoadState, plugin.ActionDescribe,
	plugin.ActionRender, plugin.ActionValues, plugin.ActionList,
	plugin.ActionOptionList, plugin.ActionInvoke,
}

// wire collects the traffic of one plugin. It survives a process restart, so
// the view can explain why a plugin was started again.
type wire struct {
	mu      sync.Mutex
	since   time.Time
	actions map[string]*actionWire
	events  int64
	invalid int64
	frames  []Frame
	next    int
	until   time.Time
}

type actionWire struct {
	requests  int64
	answers   int64
	errors    int64
	bytesOut  int64
	bytesIn   int64
	last      time.Time
	lastError string
	total     time.Duration
	max       time.Duration
	done      int64
}

func newWire() *wire {
	return &wire{actions: map[string]*actionWire{}}
}

// wireNamed returns the traffic collector of one plugin, creating it on first
// use. The host keeps it across process restarts.
func (h *Host) wireNamed(name string) *wire {
	h.wireMu.Lock()
	defer h.wireMu.Unlock()
	w := h.wires[name]
	if w == nil {
		if h.wires == nil {
			h.wires = map[string]*wire{}
		}
		w = newWire()
		h.wires[name] = w
	}
	return w
}

// Traffic returns what the plugin editor shows for one plugin.
func (h *Host) Traffic(name string) Traffic {
	return h.wireNamed(name).snapshot(time.Now())
}

// SetTrace starts or stops the payload capture of one plugin. The counters run
// whether the capture does or not.
func (h *Host) SetTrace(name string, on bool) {
	h.wireNamed(name).setTrace(on, time.Now())
}

// dropWires forgets the traffic of plugins that left the configuration.
func (h *Host) dropWires(specs map[string]Spec) {
	h.wireMu.Lock()
	defer h.wireMu.Unlock()
	for name := range h.wires {
		if _, ok := specs[name]; !ok {
			delete(h.wires, name)
		}
	}
}

// setTrace starts or stops the payload capture. Starting it drops the frames
// of the last capture; stopping it keeps what was recorded.
func (w *wire) setTrace(on bool, now time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !on {
		w.until = time.Time{}
		return
	}
	w.until = now.Add(traceWindow)
	w.frames = nil
	w.next = 0
}

// tracing reports whether a payload should be captured now.
func (w *wire) tracing() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.active(time.Now())
}

// active expects w.mu to be held.
func (w *wire) active(now time.Time) bool {
	return !w.until.IsZero() && now.Before(w.until)
}

func (w *wire) action(name string) *actionWire {
	a := w.actions[name]
	if a == nil {
		a = &actionWire{}
		w.actions[name] = a
	}
	return a
}

// sent counts one request, including an attempt whose write then fails, so
// the page shows the outgoing bytes of that attempt.
func (w *wire) sent(id, action string, bytes int64, preview string, captured bool, now time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.since.IsZero() {
		w.since = now
	}
	a := w.action(action)
	a.requests++
	a.bytesOut += bytes
	a.last = now
	if captured {
		w.addFrame(Frame{At: now, Direction: DirectionRequest, ID: id, Action: action, Bytes: bytes, Body: preview})
	}
}

// answered counts one answer. err is the error the request reported, so a
// plugin error and a protocol mismatch land in the same counter.
func (w *wire) answered(id, action string, bytes int64, d time.Duration, err error, preview string, captured bool, now time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.action(action)
	a.answers++
	a.bytesIn += bytes
	a.total += d
	a.done++
	if d > a.max {
		a.max = d
	}
	if err != nil {
		a.errors++
		a.lastError = err.Error()
	} else {
		// The last error names the last request, not the last failure ever: the
		// Errors column keeps the history.
		a.lastError = ""
	}
	if captured {
		frame := Frame{At: now, Direction: DirectionAnswer, ID: id, Action: action, Duration: d, Bytes: bytes, Body: preview}
		if err != nil {
			frame.Error = err.Error()
		}
		w.addFrame(frame)
	}
}

// failed counts a request that ended without an answer.
func (w *wire) failed(id, action string, d time.Duration, err error, captured bool, now time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.action(action)
	a.errors++
	a.total += d
	a.done++
	if d > a.max {
		a.max = d
	}
	if err != nil {
		a.lastError = err.Error()
	}
	if captured {
		frame := Frame{At: now, Direction: DirectionError, ID: id, Action: action, Duration: d}
		if err != nil {
			frame.Error = err.Error()
		}
		w.addFrame(frame)
	}
}

// event counts one line the plugin wrote without a request id.
func (w *wire) event(bytes int64, preview string, captured bool, now time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events++
	if captured {
		w.addFrame(Frame{At: now, Direction: DirectionEvent, Bytes: bytes, Body: preview})
	}
}

// unparsable counts one line that no JSON object parsed.
func (w *wire) unparsable() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.invalid++
}

// addFrame expects w.mu to be held and keeps the ring newest-last.
func (w *wire) addFrame(f Frame) {
	if len(w.frames) < maxFrames {
		w.frames = append(w.frames, f)
		w.next = len(w.frames) % maxFrames
		return
	}
	w.frames[w.next] = f
	w.next = (w.next + 1) % maxFrames
}

// snapshot returns the counters and the frames newest first.
func (w *wire) snapshot(now time.Time) Traffic {
	if w == nil {
		return Traffic{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	t := Traffic{Since: w.since, Active: w.active(now), Until: w.until,
		Events: w.events, Invalid: w.invalid}
	seen := make(map[string]bool, len(w.actions))
	for _, name := range wireActionOrder {
		t.Actions = append(t.Actions, w.stat(name))
		seen[name] = true
	}
	rest := make([]string, 0, len(w.actions))
	for name := range w.actions {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		t.Actions = append(t.Actions, w.stat(name))
	}
	n := len(w.frames)
	for i := 0; i < n; i++ {
		idx := (w.next - 1 - i + 2*n) % n
		t.Frames = append(t.Frames, w.frames[idx])
	}
	return t
}

// stat expects w.mu to be held.
func (w *wire) stat(name string) ActionStat {
	s := ActionStat{Action: name}
	a := w.actions[name]
	if a == nil {
		return s
	}
	s.Requests, s.Answers, s.Errors = a.requests, a.answers, a.errors
	s.BytesOut, s.BytesIn = a.bytesOut, a.bytesIn
	s.Last, s.LastError = a.last, a.lastError
	s.Total, s.Max, s.done = a.total, a.max, a.done
	return s
}

// requestPreview shortens one request for the capture. The configuration, the
// stored state and the blobs leave the preview, because the config editor and
// the state view show them with the same password and the preview must not put
// an expanded secret into a second place.
func requestPreview(req plugin.Request) string {
	cp := req
	cp.Config = nil
	cp.State = nil
	cp.Blobs = nil
	raw, err := json.Marshal(cp)
	if err != nil {
		return ""
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return truncatePreview(string(raw))
	}
	if req.Config != nil {
		fields["config"] = quoteMarker(fmt.Sprintf("<%d keys, redacted>", len(req.Config)))
	}
	if req.State != nil {
		fields["state"] = quoteMarker(fmt.Sprintf("<%d bytes>", len(req.State)))
	}
	if len(req.Blobs) > 0 {
		sizes := make(map[string]string, len(req.Blobs))
		for name, data := range req.Blobs {
			sizes[name] = fmt.Sprintf("<%d bytes>", len(data))
		}
		blobs, _ := json.Marshal(sizes)
		fields["blobs"] = blobs
	}
	return marshalPreview(fields)
}

// answerPreview shortens one answer or event for the capture. The PNG data
// becomes its size, and state and blobs become their sizes too.
func answerPreview(m plugin.Message) string {
	cp := m
	cp.Widgets = nil
	cp.State = nil
	cp.Blobs = nil
	raw, err := json.Marshal(cp)
	if err != nil {
		return ""
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return truncatePreview(string(raw))
	}
	if len(m.Widgets) > 0 {
		widgets := make([]map[string]any, 0, len(m.Widgets))
		for _, w := range m.Widgets {
			item := map[string]any{}
			if w.Error != "" {
				item["error"] = w.Error
			}
			if len(w.PNG) > 0 {
				item["png_bytes"] = len(w.PNG)
			}
			widgets = append(widgets, item)
		}
		short, _ := json.Marshal(widgets)
		fields["widgets"] = short
	}
	if m.State != nil {
		fields["state"] = quoteMarker(fmt.Sprintf("<%d bytes>", len(*m.State)))
	}
	if len(m.Blobs) > 0 {
		sizes := make(map[string]string, len(m.Blobs))
		for name, data := range m.Blobs {
			sizes[name] = fmt.Sprintf("<%d bytes>", len(data))
		}
		blobs, _ := json.Marshal(sizes)
		fields["blobs"] = blobs
	}
	return marshalPreview(fields)
}

func quoteMarker(text string) json.RawMessage {
	return json.RawMessage(strconv.Quote(text))
}

func marshalPreview(fields map[string]json.RawMessage) string {
	raw, err := json.Marshal(fields)
	if err != nil {
		return ""
	}
	return truncatePreview(string(raw))
}

// truncatePreview cuts one preview to the size the page shows.
func truncatePreview(s string) string {
	if len(s) <= previewBytes {
		return s
	}
	cut := s[:previewBytes]
	for cut != "" && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + "…"
}
