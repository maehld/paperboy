package paperboy

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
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

	rec := htmlRequest(t, s, "/ui/config/plugins/weather/runtime")
	if rec.Code != http.StatusOK {
		t.Fatalf("runtime page: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache control = %q", rec.Header().Get("Cache-Control"))
	}
	body := rec.Body.String()
	for _, want := range []string{
		"stored-secret", "notes.txt", "hello &lt;b&gt;world&lt;/b&gt;",
		`src="/ui/config/plugins/weather/runtime/blobs/render.png"`,
		"Requests", "Traffic", "Record for 15 minutes",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("runtime page misses %q", want)
		}
	}

	editor := htmlRequest(t, s, "/ui/config/plugins/weather").Body.String()
	if !strings.Contains(editor, `href="/ui/config/plugins/weather/runtime"`) {
		t.Fatal("the editor does not link the runtime view")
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

	rec := htmlRequest(t, s, "/ui/config/plugins/weather/runtime/blobs/notes.txt")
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

	rec = htmlRequest(t, s, "/ui/config/plugins/weather/runtime/blobs/render.png")
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("PNG content type = %q", got)
	}
	if strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("the PNG preview must stay inline")
	}

	for _, path := range []string{
		"/ui/config/plugins/weather/runtime/blobs/state.json",
		"/ui/config/plugins/weather/runtime/blobs/..%2Fstate.json",
		"/ui/config/plugins/unknown/runtime/blobs/render.png",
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
	rec := formRequest(t, s, http.MethodPost, "/ui/config/plugins/weather/runtime/trace", url.Values{"on": {"1"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/config/plugins/weather/runtime" {
		t.Fatalf("start: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if !s.widgets.Traffic("weather").Active {
		t.Fatal("the capture did not start")
	}
	if body := htmlRequest(t, s, "/ui/config/plugins/weather/runtime").Body.String(); !strings.Contains(body, "capturing until") {
		t.Fatal("the page does not name the running capture")
	}

	formRequest(t, s, http.MethodPost, "/ui/config/plugins/weather/runtime/trace", url.Values{"on": {"0"}})
	if s.widgets.Traffic("weather").Active {
		t.Fatal("the capture did not stop")
	}

	rec = formRequest(t, s, http.MethodPost, "/ui/config/plugins/unknown/runtime/trace", url.Values{"on": {"1"}})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown plugin: %d", rec.Code)
	}
}

// TestPluginRuntimeUnknown checks that the view refuses a plugin without a
// configuration file, including the built-in one.
func TestPluginRuntimeUnknown(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	for _, name := range []string{"weather", "paperboy"} {
		if rec := htmlRequest(t, s, "/ui/config/plugins/"+name+"/runtime"); rec.Code != http.StatusNotFound {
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
