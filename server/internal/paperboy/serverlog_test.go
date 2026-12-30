package paperboy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// resetServerLogging restores the process logger and the log globals after a
// test that installs the real handlers.
func resetServerLogging(t *testing.T) {
	t.Helper()
	previous := slog.Default()
	console, file := consoleLogLevel.Level(), fileLogLevel.Level()
	t.Cleanup(func() {
		slog.SetDefault(previous)
		consoleLogLevel.Set(console)
		fileLogLevel.Set(file)
		logSecrets.reset()
	})
}

func allServerLogText(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		b.Write(data)
	}
	return b.String()
}

// TestServerLogFallsBackToStderr checks that an unavailable log directory falls
// back to stderr and logs the failure once (ADR 0288).
func TestServerLogFallsBackToStderr(t *testing.T) {
	resetServerLogging(t)
	dir := t.TempDir()
	// state is a file, so state/logs/server cannot be created.
	if err := os.WriteFile(filepath.Join(dir, stateDirName), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	lw, err := OpenServerLog(&stderr, dir)
	if err == nil || lw != nil {
		t.Fatalf("OpenServerLog should fail: lw=%v err=%v", lw, err)
	}
	slog.Info("still on stderr", "device", "living-room")
	out := stderr.String()
	if n := strings.Count(out, "server log file unavailable"); n != 1 {
		t.Fatalf("fallback must log once, got %d: %q", n, out)
	}
	if !strings.Contains(out, "still on stderr") || !strings.Contains(out, "device=living-room") {
		t.Fatalf("stderr logging must continue: %q", out)
	}
}

// TestLogWriterRollsByUTCDayAndPrunesOnlyOnNewDay checks the daily files, the
// retention rule that runs only when a new day file opens, and the file modes.
func TestLogWriterRollsByUTCDayAndPrunesOnlyOnNewDay(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, logsDirName, serverLogsName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeOld := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeOld("2026-12-01.log", "too old\n")
	writeOld("2026-12-10.log", "current day\n")
	writeOld("2026-12-11.log", "keep on roll\n")

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	w, err := OpenLogWriter(dir, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	// Startup resumes the current day and never prunes old files.
	if _, err := os.Stat(filepath.Join(dir, "2026-12-01.log")); err != nil {
		t.Fatalf("startup pruned an old day file: %v", err)
	}
	if _, err := w.Write([]byte("first\n")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "2026-12-10.log"))
	if err != nil || !strings.Contains(string(data), "current day") || !strings.Contains(string(data), "first") {
		t.Fatalf("current day must append: %q %v", data, err)
	}
	requireFileMode(t, dir, 0o700)
	requireFileMode(t, filepath.Dir(dir), 0o700)
	requireFileMode(t, filepath.Join(dir, "2026-12-10.log"), 0o600)

	// Seven days later opens a new day file and deletes days before the
	// seven-day window (2026-12-11 is the oldest kept day).
	now = time.Date(2026, 12, 17, 0, 0, 1, 0, time.UTC)
	if _, err := w.Write([]byte("new day\n")); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"2026-12-01.log", "2026-12-10.log"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s must be pruned on the new day: %v", gone, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "2026-12-11.log")); err != nil {
		t.Fatalf("day inside seven-day window was pruned: %v", err)
	}
	newDay := filepath.Join(dir, "2026-12-17.log")
	requireFileMode(t, newDay, 0o600)
	data, err = os.ReadFile(newDay)
	if err != nil || string(data) != "new day\n" {
		t.Fatalf("new day file: %q %v", data, err)
	}
}

// TestLogWriterRotatesBySizeAndCountsBase checks 1 MiB parts and the limit of
// eight files per day including the base file.
func TestLogWriterRotatesBySizeAndCountsBase(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, logsDirName, serverLogsName)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	w, err := OpenLogWriter(dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if w.maxPartSize != 1<<20 || w.maxParts != 8 || w.retention != 7 {
		t.Fatalf("default limits: size %d parts %d retention %d", w.maxPartSize, w.maxParts, w.retention)
	}
	w.maxPartSize = 8
	w.maxParts = 3
	for i := 0; i < 5; i++ {
		if _, err := w.Write([]byte(fmt.Sprintf("line%c\n", 'a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 3 {
		t.Fatalf("files = %v, want 3", names)
	}
	for _, gone := range []string{"2026-12-10.log", "2026-12-10.1.log"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("oldest part %s must be dropped: %v", gone, err)
		}
	}
	for _, part := range []string{"2026-12-10.2.log", "2026-12-10.3.log", "2026-12-10.4.log"} {
		path := filepath.Join(dir, part)
		requireFileMode(t, path, 0o600)
	}
}

// TestServerLogRedactsSecretsAndReload checks that UI password, download
// token, expanded plugin secrets and device keys become *** and that a reload
// registers the new secret values.
func TestServerLogRedactsSecretsAndReload(t *testing.T) {
	resetServerLogging(t)
	dir := t.TempDir()
	t.Setenv("PAPERBOY_LOG_SECRET_ONE", "s3cret-one-111")
	t.Setenv("PAPERBOY_LOG_SECRET_TWO", "s3cret-two-222")
	manifest := `format: 6
language: de
ui:
  password: ui-pass-999
download:
  source: https://example.com
  token: dl-token-777
log:
  console: info
  file: debug
`
	writePageFile(t, filepath.Join(dir, configDirName, configFileName), manifest)
	writeDisplayFile(t, dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\n")
	writeDeviceFile(t, dir, "test", "display_type: small\nmac: \"AA:BB:CC:DD:EE:01\"\n")
	pluginPath := filepath.Join(dir, configDirName, pluginsDirName, "sample.yaml")
	writePageFile(t, pluginPath, "config:\n  token: ${PAPERBOY_LOG_SECRET_ONE}\nenv:\n  API_KEY: ${PAPERBOY_LOG_SECRET_ONE}\n")

	var console bytes.Buffer
	lw, err := OpenServerLog(&console, dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pair(t, s, "AA:BB:CC:DD:EE:01")
	rec := register(t, s, `{"mac":"AA:BB:CC:DD:EE:01","hardware":"sticky"}`)
	var reg struct{ Key string }
	if err := json.Unmarshal(rec.Body.Bytes(), &reg); err != nil || reg.Key == "" {
		t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	slog.Info("hide ui-pass-999 dl-token-777 s3cret-one-111 "+reg.Key,
		"device", "living-room", "token", "dl-token-777", "secret", "s3cret-one-111")
	slog.Debug("debug secret "+reg.Key, "key", reg.Key)

	// Change the manifest token and the plugin secret, then reload.
	manifest = strings.Replace(manifest, "dl-token-777", "dl-token-new-888", 1)
	writePageFile(t, filepath.Join(dir, configDirName, configFileName), manifest+"# reload secret\n")
	writePageFile(t, pluginPath, "config:\n  token: ${PAPERBOY_LOG_SECRET_TWO}\nenv:\n  API_KEY: ${PAPERBOY_LOG_SECRET_TWO}\n# reload\n")
	s.config()
	slog.Info("new secret dl-token-new-888 s3cret-two-222")

	if err := lw.Close(); err != nil {
		t.Fatal(err)
	}
	text := allServerLogText(t, cfg.ServerLogDir())
	for _, secret := range []string{"ui-pass-999", "dl-token-777", "s3cret-one-111", reg.Key, "dl-token-new-888", "s3cret-two-222"} {
		if strings.Contains(text, secret) {
			t.Fatalf("log file contains secret %q:\n%s", secret, text)
		}
	}
	for _, want := range []string{"***", "device=living-room", "debug secret", "new secret"} {
		if !strings.Contains(text, want) {
			t.Fatalf("log file misses %q:\n%s", want, text)
		}
	}
}

// TestSeparateManifestLogLevels checks the manifest log block defaults,
// validation and that each destination keeps its own level.
func TestSeparateManifestLogLevels(t *testing.T) {
	base := "format: 6\nlanguage: de\n"
	dir := t.TempDir()
	writeDisplayFile(t, dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\n")

	writePageFile(t, filepath.Join(dir, configDirName, configFileName), base)
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Log.Console != "info" || cfg.Log.File != "info" {
		t.Fatalf("missing log block defaults: %+v", cfg.Log)
	}

	writePageFile(t, filepath.Join(dir, configDirName, configFileName),
		base+"log:\n  console: debug\n  file: info\n")
	cfg, err = LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Log.Console != "debug" || cfg.Log.File != "info" {
		t.Fatalf("separate levels: %+v", cfg.Log)
	}

	writePageFile(t, filepath.Join(dir, configDirName, configFileName),
		base+"log:\n  console: verbose\n")
	if _, err := LoadConfig(dir); err == nil || !strings.Contains(err.Error(), "expected info or debug") {
		t.Fatalf("invalid level error: %v", err)
	}
	writePageFile(t, filepath.Join(dir, configDirName, configFileName),
		base+"log:\n  level: debug\n")
	if _, err := LoadConfig(dir); err == nil || !strings.Contains(err.Error(), "log.console") {
		t.Fatalf("legacy level hint: %v", err)
	}

	// A debug line reaches the file but not the console at console=info.
	resetServerLogging(t)
	dir = t.TempDir()
	writePageFile(t, filepath.Join(dir, configDirName, configFileName),
		base+"log:\n  console: info\n  file: debug\n")
	writeDisplayFile(t, dir, "small", "kind: image\nsize: [40, 20]\nppi: 125\n")
	var console bytes.Buffer
	lw, err := OpenServerLog(&console, dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(cfg); err != nil {
		t.Fatal(err)
	}
	slog.Info("console and file line")
	slog.Debug("file only debug line")
	if err := lw.Close(); err != nil {
		t.Fatal(err)
	}
	fileText := allServerLogText(t, cfg.ServerLogDir())
	if !strings.Contains(console.String(), "console and file line") || strings.Contains(console.String(), "file only debug line") {
		t.Fatalf("console level: %q", console.String())
	}
	if !strings.Contains(fileText, "console and file line") || !strings.Contains(fileText, "file only debug line") {
		t.Fatalf("file level: %q", fileText)
	}
}

// TestReadRecentLogLinesTailAndMissingDir checks backward reading across days
// and parts, the line bound, and a missing directory.
func TestReadRecentLogLinesTailAndMissingDir(t *testing.T) {
	lines, err := readRecentLogLines(filepath.Join(t.TempDir(), "missing"), 5)
	if err != nil || len(lines) != 0 {
		t.Fatalf("missing dir: %v %v", lines, err)
	}
	dir := filepath.Join(t.TempDir(), logsDirName, serverLogsName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("2026-12-09.log", "ancient-line\n")
	var many strings.Builder
	many.WriteString("head-marker\n")
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&many, "base line %04d %s\n", i, strings.Repeat("x", 60))
	}
	many.WriteString("base-newest\n")
	write("2026-12-10.log", many.String())
	write("2026-12-10.1.log", "part-newest\n")

	lines, err = readRecentLogLines(dir, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"base line 0999 " + strings.Repeat("x", 60), "base-newest", "part-newest"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Fatalf("tail lines = %q, want %q", lines, want)
	}
	lines, err = readRecentLogLines(dir, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1004 || lines[0] != "ancient-line" || lines[len(lines)-1] != "part-newest" {
		t.Fatalf("bounded tail len=%d first=%q last=%q", len(lines), lines[0], lines[len(lines)-1])
	}
}

// TestLogsPageShowsNewestLines checks GET /ui/system/logs and its empty state.
func TestLogsPageShowsNewestLines(t *testing.T) {
	s, _ := planServer(t, testPlan)
	// No log directory yet: the page is empty, not an error.
	rec := htmlRequest(t, s, "/ui/system/logs")
	if rec.Code != http.StatusOK {
		t.Fatalf("logs page: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{`<h1>Logs</h1>`, `href="/ui/system/logs" class="active"`, "No server log lines yet."} {
		if !strings.Contains(body, want) {
			t.Fatalf("logs page misses %q:\n%s", want, body)
		}
	}
	dir := s.config().ServerLogDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-12-10.log"),
		[]byte("first line\n<last line>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	body = htmlRequest(t, s, "/ui/system/logs").Body.String()
	if !strings.Contains(body, "first line") || !strings.Contains(body, "&lt;last line&gt;") || strings.Contains(body, "<last line>") {
		t.Fatalf("logs page lines: %s", body)
	}
}
