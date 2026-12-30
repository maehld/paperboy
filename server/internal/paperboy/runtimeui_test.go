package paperboy

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPluginRuntimeShowsStateAndBlobs checks the runtime view of one plugin
// (ADR 0220). The state stays visible, a text blob is escaped and a PNG
// previews inline.
func TestPluginRuntimeShowsStateAndBlobs(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/weather.yaml": "config: {lat: 52.52}\n",
	})
	l := layoutOf(s.config().Dir)
	dir := filepath.Join(l.StateDir, "plugins", "weather")
	writePageFile(t, filepath.Join(dir, pluginStateFile), `{"token":"stored-secret","n":1}`)
	writePageFile(t, filepath.Join(dir, "blobs", "notes.txt"), "hello <b>world</b>")
	writeTestPNG(t, filepath.Join(dir, "blobs", "render.png"))

	rec := htmlRequest(t, s, "/ui/system/stats/plugins/weather")
	if rec.Code != http.StatusOK {
		t.Fatalf("runtime page: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache control = %q", rec.Header().Get("Cache-Control"))
	}
	body := rec.Body.String()
	for _, want := range []string{
		"stored-secret", "notes.txt", "hello &lt;b&gt;world&lt;/b&gt;",
		`src="/ui/system/stats/plugins/weather/blobs/render.png"`,
		"Requests", "Traffic", "Record for 15 minutes",
		`action="/ui/system/stats/plugins/weather/trace"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("runtime page misses %q", want)
		}
	}

	stats := htmlRequest(t, s, "/ui/system/stats/plugins").Body.String()
	if !strings.Contains(stats, `href="/ui/system/stats/plugins/weather"`) {
		t.Fatal("the stats table does not link the runtime view")
	}
	editor := htmlRequest(t, s, "/ui/config/plugins/weather").Body.String()
	if strings.Contains(editor, "/ui/system/stats/plugins/weather") {
		t.Fatal("the plugin editor still links the runtime view")
	}

	// htmx polls only the request and traffic cards, so they skip the state and
	// the blobs of the page.
	req := httptest.NewRequest(http.MethodGet, "/ui/system/stats/plugins/weather", nil)
	req.Header.Set("HX-Request", "true")
	poll := httptest.NewRecorder()
	s.Handler().ServeHTTP(poll, req)
	if poll.Code != http.StatusOK {
		t.Fatalf("poll: %d", poll.Code)
	}
	if strings.Contains(poll.Body.String(), "stored-secret") {
		t.Fatal("a poll read the state")
	}
}

// TestPluginRuntimeBrokenFile checks that the state of a plugin stays visible
// while its configuration file does not parse.
func TestPluginRuntimeBrokenFile(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	l := layoutOf(s.config().Dir)
	writePageFile(t, filepath.Join(l.Config, "plugins", "broken.yaml"), "config: [unclosed\n")
	stateDir := filepath.Join(l.StateDir, pluginsDirName, "broken")
	writePageFile(t, filepath.Join(stateDir, pluginStateFile), `{"still":"visible"}`)

	rec := htmlRequest(t, s, "/ui/system/stats/plugins/broken")
	if rec.Code != http.StatusOK {
		t.Fatalf("broken runtime: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "visible") {
		t.Fatal("the state of a broken plugin is not shown")
	}
}

// TestPluginRuntimeServesBlobs checks that only a PNG previews inline and that
// every other blob downloads, so the UI cannot render a plugin page.
func TestPluginRuntimeServesBlobs(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/weather.yaml": "config: {}\n",
	})
	l := layoutOf(s.config().Dir)
	dir := filepath.Join(l.StateDir, "plugins", "weather", "blobs")
	writePageFile(t, filepath.Join(dir, "notes.txt"), "<script>alert(1)</script>")
	writeTestPNG(t, filepath.Join(dir, "render.png"))

	rec := htmlRequest(t, s, "/ui/system/stats/plugins/weather/blobs/notes.txt")
	if rec.Code != http.StatusOK {
		t.Fatalf("text blob: %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("text blob content type = %q", got)
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("text blob disposition = %q", rec.Header().Get("Content-Disposition"))
	}
	if !strings.Contains(rec.Body.String(), "<script>") {
		t.Fatal("the download lost its content")
	}

	rec = htmlRequest(t, s, "/ui/system/stats/plugins/weather/blobs/render.png")
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("PNG content type = %q", got)
	}
	if strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("the PNG preview must stay inline")
	}

	rec = htmlRequest(t, s, "/ui/system/stats/plugins/weather/blobs/render.png?download=1")
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("PNG download content type = %q", got)
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("the PNG download must be an attachment")
	}

	for _, path := range []string{
		"/ui/system/stats/plugins/weather/blobs/state.json",
		"/ui/system/stats/plugins/weather/blobs/..%2Fstate.json",
		"/ui/system/stats/plugins/unknown/blobs/render.png",
	} {
		if rec := htmlRequest(t, s, path); rec.Code != http.StatusNotFound {
			t.Fatalf("%s answered %d, want 404", path, rec.Code)
		}
	}
}

// TestPluginTraceSwitch checks that the capture is off by default, starts on
// the button and stops again (ADR 0220).
func TestPluginTraceSwitch(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/weather.yaml": "config: {}\n",
	})
	if s.widgets.Traffic("weather").Active {
		t.Fatal("the capture must start off")
	}
	rec := formRequest(t, s, http.MethodPost, "/ui/system/stats/plugins/weather/trace", url.Values{"on": {"1"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/system/stats/plugins/weather" {
		t.Fatalf("start: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if !s.widgets.Traffic("weather").Active {
		t.Fatal("the capture did not start")
	}
	if body := htmlRequest(t, s, "/ui/system/stats/plugins/weather").Body.String(); !strings.Contains(body, "capturing until") {
		t.Fatal("the page does not name the running capture")
	}

	formRequest(t, s, http.MethodPost, "/ui/system/stats/plugins/weather/trace", url.Values{"on": {"0"}})
	if s.widgets.Traffic("weather").Active {
		t.Fatal("the capture did not stop")
	}

	rec = formRequest(t, s, http.MethodPost, "/ui/system/stats/plugins/unknown/trace", url.Values{"on": {"1"}})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown plugin: %d", rec.Code)
	}
}

// TestPluginRuntimeUnknown checks that the view refuses a plugin without a
// configuration file, including the built-in one.
func TestPluginRuntimeUnknown(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	for _, name := range []string{"weather", "paperboy"} {
		if rec := htmlRequest(t, s, "/ui/system/stats/plugins/"+name); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d, want 404", name, rec.Code)
		}
	}
}

// writeTestPNG writes a small valid PNG for the inline preview.
func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
