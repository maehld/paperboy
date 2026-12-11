package widget

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// TestWireCountsAndCaptures checks the counters, the ring and the capture
// window of the traffic recorder (ADR 0220).
func TestWireCountsAndCaptures(t *testing.T) {
	w := newWire()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	w.setTrace(true, now)

	w.sent("1", plugin.ActionRender, 10, `{"id":"1"}`, true, now)
	w.answered("1", plugin.ActionRender, 20, 5*time.Millisecond, nil, `{"id":"1"}`, true, now.Add(5*time.Millisecond))
	w.sent("2", plugin.ActionRender, 10, `{"id":"2"}`, true, now)
	w.failed("2", plugin.ActionRender, time.Second, errTimeout, true, now.Add(time.Second))
	w.event(7, `{"event":"changed"}`, true, now)
	w.unparsable()

	traffic := w.snapshot(now.Add(time.Minute))
	if !traffic.Active || !traffic.Until.Equal(now.Add(traceWindow)) {
		t.Fatalf("capture = %+v", traffic)
	}
	if traffic.Events != 1 || traffic.Invalid != 1 {
		t.Fatalf("events = %d, invalid = %d", traffic.Events, traffic.Invalid)
	}
	if len(traffic.Frames) != 5 {
		t.Fatalf("frames = %d", len(traffic.Frames))
	}
	// The snapshot is newest first.
	if traffic.Frames[0].Direction != DirectionEvent || traffic.Frames[4].Direction != DirectionRequest {
		t.Fatalf("frame order = %+v", traffic.Frames)
	}
	render := actionOf(t, traffic, plugin.ActionRender)
	if render.Requests != 2 || render.Answers != 1 || render.Errors != 1 {
		t.Fatalf("render counters = %+v", render)
	}
	if render.BytesOut != 20 || render.BytesIn != 20 {
		t.Fatalf("render bytes = %+v", render)
	}
	if render.Average() != 1005*time.Millisecond/2 || render.Max != time.Second {
		t.Fatalf("render timing = %+v", render)
	}
	if render.LastError != errTimeout.Error() {
		t.Fatalf("last error = %q", render.LastError)
	}
	// A successful request clears the last error; the Errors column stays.
	w.answered("3", plugin.ActionRender, 20, time.Millisecond, nil, "", false, now)
	if got := actionOf(t, w.snapshot(now), plugin.ActionRender); got.LastError != "" || got.Errors != 1 {
		t.Fatalf("last error after success = %+v", got)
	}

	expired := w.snapshot(now.Add(traceWindow + time.Second))
	if expired.Active {
		t.Fatalf("capture must end after %s", traceWindow)
	}
}

// TestWireRingKeepsTheNewestFrames checks that the ring drops the oldest
// exchange instead of growing.
func TestWireRingKeepsTheNewestFrames(t *testing.T) {
	w := newWire()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	w.setTrace(true, now)
	for i := 0; i < maxFrames+5; i++ {
		w.sent(strconv.Itoa(i), plugin.ActionRender, 1, `{"id":"`+strconv.Itoa(i)+`"}`, true, now)
	}
	traffic := w.snapshot(now)
	if len(traffic.Frames) != maxFrames {
		t.Fatalf("frames = %d, want %d", len(traffic.Frames), maxFrames)
	}
	if traffic.Frames[0].ID != strconv.Itoa(maxFrames+4) {
		t.Fatalf("newest frame = %+v, want id %d", traffic.Frames[0], maxFrames+4)
	}
	if traffic.Frames[len(traffic.Frames)-1].ID != "5" {
		t.Fatalf("oldest frame = %+v, want id 5", traffic.Frames[len(traffic.Frames)-1])
	}
	if got := actionOf(t, traffic, plugin.ActionRender).Requests; got != maxFrames+5 {
		t.Fatalf("requests = %d, want %d", got, maxFrames+5)
	}
}

// TestRequestPreviewRedactsSecrets checks that the capture never repeats the
// expanded configuration, the stored state or a blob.
func TestRequestPreviewRedactsSecrets(t *testing.T) {
	req := plugin.Request{ID: "1", Version: plugin.Version, Action: plugin.ActionLoadState,
		Config: map[string]any{"token": "config-secret"},
		State:  json.RawMessage(`{"token":"state-secret"}`),
		Blobs:  map[string][]byte{"a.bin": []byte("blob-secret")}}
	body := requestPreview(req)
	for _, secret := range []string{"config-secret", "state-secret", "blob-secret"} {
		if strings.Contains(body, secret) {
			t.Fatalf("preview contains %q: %s", secret, body)
		}
	}
	for _, want := range []string{"1 keys, redacted", "bytes"} {
		if !strings.Contains(body, want) {
			t.Fatalf("preview misses %q: %s", want, body)
		}
	}
}

// TestAnswerPreviewRedactsPayloads checks the PNG, state and blob sizes of an
// answer.
func TestAnswerPreviewRedactsPayloads(t *testing.T) {
	state := json.RawMessage(`{"token":"answer-secret"}`)
	msg := plugin.Message{ID: "1", Version: plugin.Version,
		Widgets: []plugin.Result{{PNG: []byte("png-secret")}},
		State:   &state, Blobs: map[string][]byte{"a.bin": []byte("blob-secret")}}
	body := answerPreview(msg)
	for _, secret := range []string{"answer-secret", "blob-secret", "cG5nLXNlY3JldA"} {
		if strings.Contains(body, secret) {
			t.Fatalf("preview contains %q: %s", secret, body)
		}
	}
	if !strings.Contains(body, `"png_bytes":10`) {
		t.Fatalf("preview misses the PNG size: %s", body)
	}
}

// TestHostRecordsTraffic checks that a real plugin process fills the counters
// and that the capture stops when the operator turns it off (ADR 0220).
func TestHostRecordsTraffic(t *testing.T) {
	f := newFake(t)
	specs := f.spec("state")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, stateFileName), []byte(`{"token":"stored-secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := specs["fake"]
	spec.StateDir = dir
	specs["fake"] = spec

	h := newHost(t, specs)
	h.SetTrace("fake", true)
	if res := h.Fetch(context.Background(), batch(w("fake", "a", 10, 10))); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("fetch: %+v", res)
	}

	traffic := h.Traffic("fake")
	if !traffic.Active || len(traffic.Frames) == 0 {
		t.Fatalf("capture = %+v", traffic)
	}
	for _, name := range []string{plugin.ActionConfigure, plugin.ActionLoadState, plugin.ActionRender} {
		if got := actionOf(t, traffic, name).Requests; got != 1 {
			t.Fatalf("%s requests = %d, want 1", name, got)
		}
	}
	for _, frame := range traffic.Frames {
		if strings.Contains(frame.Body, "stored-secret") || strings.Contains(frame.Body, "png-secret") {
			t.Fatalf("frame repeats a secret: %+v", frame)
		}
	}

	h.SetTrace("fake", false)
	if h.Traffic("fake").Active {
		t.Fatal("capture must stop")
	}
	frames := len(h.Traffic("fake").Frames)
	if res := h.Fetch(context.Background(), batch(w("fake", "b", 10, 10))); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("second fetch: %+v", res)
	}
	traffic = h.Traffic("fake")
	if len(traffic.Frames) != frames {
		t.Fatalf("a stopped capture added frames: %d -> %d", frames, len(traffic.Frames))
	}
	if got := actionOf(t, traffic, plugin.ActionRender).Requests; got != 2 {
		t.Fatalf("render requests = %d, want 2", got)
	}

	// A changed specification starts a new process. The counters stay.
	changed := specs["fake"]
	changed.Config = map[string]any{"ok": true, "restart": true}
	specs["fake"] = changed
	h.Configure(specs, Env{Language: "de", Timezone: "UTC"})
	if res := h.Fetch(context.Background(), batch(w("fake", "c", 10, 10))); len(res) != 1 || res[0].Err != nil {
		t.Fatalf("third fetch: %+v", res)
	}
	traffic = h.Traffic("fake")
	if got := actionOf(t, traffic, plugin.ActionConfigure).Requests; got != 2 {
		t.Fatalf("configure requests after restart = %d, want 2", got)
	}
	if got := actionOf(t, traffic, plugin.ActionRender).Requests; got != 3 {
		t.Fatalf("render requests after restart = %d, want 3", got)
	}

	// A plugin that leaves the configuration loses its counters.
	h.Configure(map[string]Spec{}, Env{Language: "de", Timezone: "UTC"})
	h.wireMu.Lock()
	_, kept := h.wires["fake"]
	h.wireMu.Unlock()
	if kept {
		t.Fatal("the traffic of a removed plugin must go")
	}
}

// TestHostRecordsFailedTraffic checks the timeout path: the request is counted,
// no answer follows, and the capture keeps the error frame (ADR 0220).
func TestHostRecordsFailedTraffic(t *testing.T) {
	f := newFake(t)
	specs := f.spec("hang")
	spec := specs["fake"]
	spec.Timeout = 150 * time.Millisecond
	specs["fake"] = spec
	h := newHost(t, specs)
	h.SetTrace("fake", true)
	if res := h.Fetch(context.Background(), batch(w("fake", "a", 10, 10))); len(res) != 1 || res[0].Err == nil {
		t.Fatalf("expected a failed fetch: %+v", res)
	}
	traffic := h.Traffic("fake")
	render := actionOf(t, traffic, plugin.ActionRender)
	if render.Requests != 1 || render.Answers != 0 || render.Errors != 1 {
		t.Fatalf("render counters = %+v", render)
	}
	if len(traffic.Frames) == 0 || traffic.Frames[0].Direction != DirectionError {
		t.Fatalf("frames = %+v", traffic.Frames)
	}
}

func actionOf(t *testing.T, traffic Traffic, name string) ActionStat {
	t.Helper()
	for _, action := range traffic.Actions {
		if action.Action == name {
			return action
		}
	}
	t.Fatalf("action %q missing", name)
	return ActionStat{}
}
