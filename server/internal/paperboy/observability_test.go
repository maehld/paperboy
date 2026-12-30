package paperboy

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// captureDebugLog redirects the default logger to a buffer at debug level.
func captureDebugLog(t *testing.T) func() string {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return func() string { return buf.String() }
}

// TestLogLevelSwitchTakesEffectImmediately checks that the operator can turn
// debug logging on and off while Paperboy runs (issue #717).
func TestLogLevelSwitchTakesEffectImmediately(t *testing.T) {
	old := currentLogLevel.Level()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: currentLogLevel})))
	t.Cleanup(func() {
		currentLogLevel.Set(old)
		slog.SetDefault(previous)
	})
	if err := setLogLevel("info"); err != nil {
		t.Fatal(err)
	}
	slog.Debug("hidden debug line")
	if strings.Contains(buf.String(), "hidden debug line") {
		t.Fatalf("debug line appeared at info level: %q", buf.String())
	}
	if err := setLogLevel("debug"); err != nil {
		t.Fatal(err)
	}
	slog.Debug("visible debug line")
	if logLevelName() != "debug" || !strings.Contains(buf.String(), "visible debug line") {
		t.Fatalf("debug level did not take effect: %q", buf.String())
	}
	if err := setLogLevel("warn"); err == nil {
		t.Fatal("an unknown log level was accepted")
	}
}

// TestLogLevelRouteChangesTheLevel checks the Stats page form endpoint and
// that it persists the two levels in the manifest log block (ADR 0288).
func TestLogLevelRouteChangesTheLevel(t *testing.T) {
	oldConsole, oldFile := consoleLogLevel.Level(), fileLogLevel.Level()
	t.Cleanup(func() {
		consoleLogLevel.Set(oldConsole)
		fileLogLevel.Set(oldFile)
	})
	s := configEditorServer(t, baseManifest, nil)
	post := func(console, file string) *httptest.ResponseRecorder {
		form := url.Values{"console": {console}, "file": {file}}.Encode()
		req := httptest.NewRequest(http.MethodPost, "/ui/system/log-level", strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}
	rec := post("debug", "info")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/system/stats" {
		t.Fatalf("log level post: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if consoleLogLevelName() != "debug" || fileLogLevelName() != "info" {
		t.Fatalf("log levels after post = console %q, file %q", consoleLogLevelName(), fileLogLevelName())
	}
	written := mustReadFile(t, s.config().ManifestPath())
	for _, want := range []string{"log:", "console: debug", "file: info", "# the instance manifest"} {
		if !strings.Contains(written, want) {
			t.Fatalf("manifest misses %q:\n%s", want, written)
		}
	}
	if rec := post("verbose", "info"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid log level: %d", rec.Code)
	}
	if rec := post("info", "debug"); rec.Code != http.StatusSeeOther ||
		consoleLogLevelName() != "info" || fileLogLevelName() != "debug" {
		t.Fatalf("separate file level: %d console %q file %q", rec.Code, consoleLogLevelName(), fileLogLevelName())
	}
}

// TestDebugLogsPageRenderAndSyncTiming checks the two hot-path logs: every
// page composition names its caller and outcome, and every sync carries the
// phase breakdown from request ingress (issue #717).
func TestDebugLogsPageRenderAndSyncTiming(t *testing.T) {
	logs := captureDebugLog(t)
	s, _ := planServer(t, "pages: [eins]\n")
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	displayPage(t, s, dev)
	out := logs()

	pageLines := logLines(out, "page rendered")
	if len(pageLines) < 2 {
		t.Fatalf("expected one page log per render: %q", out)
	}
	first := pageLines[0]
	for _, want := range []string{"profile=small", "page=eins", "device=test", "purpose=sync",
		"outcome=encoded", "widget_wait=", "hits=", "misses=", "encode="} {
		if !strings.Contains(first, want) {
			t.Fatalf("page log misses %q: %s", want, first)
		}
	}
	if last := pageLines[len(pageLines)-1]; !strings.Contains(last, "outcome=reused") {
		t.Fatalf("second identical page render was not logged as reused: %s", last)
	}

	syncLines := logLines(out, "sync timing")
	if len(syncLines) != 2 {
		t.Fatalf("expected one sync timing line per sync, got %d: %q", len(syncLines), out)
	}
	for _, want := range []string{"device=test", "reason=timer", "page=eins", "outcome=ok", "started=",
		"hits=", "misses=", "decode=", "config=", "device_lock=", "preflight=", "values=", "resolve=", "lock=", "apply=",
		"plan=", "persist=", "render=", "widgets=", "encode=", "finish=", "state_write=",
		"write=", "total="} {
		if !strings.Contains(syncLines[0], want) {
			t.Fatalf("sync timing misses %q: %s", want, syncLines[0])
		}
	}

	if got := s.stats.Timing("sync.render"); got.Count != 2 {
		t.Fatalf("sync.render measured %d times for 2 syncs: %+v", got.Count, got)
	}

	pages := s.pageRenderCounts()
	if pages.Encoded != 1 || pages.Reused != 1 || pages.Text != 0 || pages.Failed != 0 {
		t.Fatalf("page render counts = %+v", pages)
	}
}

// TestPageLogCountsCacheHitsAndMisses checks that a page composition reports
// the hits and misses of its own widget batch and that the sync trace carries
// the same totals (issue #717).
func TestPageLogCountsCacheHitsAndMisses(t *testing.T) {
	logs := captureDebugLog(t)
	dir := t.TempDir()
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "eins.yaml"),
		"kind: image\nlayout: {widget: test/area}\n")
	writePageFile(t, filepath.Join(dir, configDirName, plansDirName, "zimmer.yaml"), "pages: [eins]\n")
	installTestPlugin(t, dir, "test")
	writeConfig(t, dir, fmt.Sprintf(timezoneConfig, "UTC"))
	writePluginConfig(t, dir, "test", "env: { PAPERBOY_TEST_PLUGIN: \"1\" }\nconfig: { black: true, secret: \"${PAPERBOY_TEST_SECRET}\" }\n")
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	writeDeviceFile(t, dir, "flur", planDeviceFile)
	s := configServer(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.widgets.Start(ctx)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	displayPage(t, s, dev)
	out := logs()

	pageLines := logLines(out, "page rendered")
	if len(pageLines) < 2 {
		t.Fatalf("expected two page renders: %q", out)
	}
	for _, want := range []string{"purpose=sync", "outcome=encoded", "device=flur", "hits=0", "misses=1"} {
		if !strings.Contains(pageLines[0], want) {
			t.Fatalf("first page log misses %q: %s", want, pageLines[0])
		}
	}
	for _, want := range []string{"purpose=sync", "outcome=reused", "device=flur", "hits=1", "misses=0"} {
		if !strings.Contains(pageLines[1], want) {
			t.Fatalf("second page log misses %q: %s", want, pageLines[1])
		}
	}
	syncLines := logLines(out, "sync timing")
	if len(syncLines) < 2 || !strings.Contains(syncLines[0], "hits=0") || !strings.Contains(syncLines[0], "misses=1") ||
		!strings.Contains(syncLines[1], "hits=1") || !strings.Contains(syncLines[1], "misses=0") {
		t.Fatalf("sync timing must carry the page cache totals: %q", syncLines)
	}
}
