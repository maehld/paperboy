package paperboy

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// configEditorServer builds a v4 instance with a real manifest, one display type
// and optional extra files, then loads it as the server does. The config editor
// needs the file on disk, not a configuration built in code.
func configEditorServer(t *testing.T, manifest string, extra map[string]string) *Server {
	t.Helper()
	dir := t.TempDir()
	l := layoutOf(dir)
	writePageFile(t, l.ManifestPath(), manifest)
	writePageFile(t, filepath.Join(l.DisplaysDir, "small.yaml"), "kind: image\nsize: [40, 20]\nppi: 125\n")
	for name, content := range extra {
		writePageFile(t, filepath.Join(l.Config, name), content)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s
}

// baseManifest is a loadable manifest with a comment the tests can look for.
const baseManifest = `# the instance manifest
format: 6
language: de
timezone: Europe/Berlin
defaults:
  refresh: 5m    # regular interval
firmware:
  update: auto
`

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// probeLeftBehind reports whether the writability probe left a file.
func probeLeftBehind(t *testing.T, dir string) bool {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".paperboy-probe-") {
			return true
		}
	}
	return false
}

func lastHistoryMeta(t *testing.T, cfg *Config, kind, label string) historyMeta {
	t.Helper()
	dir := historyDir(cfg, kind, label)
	names, err := historyMetas(dir)
	if err != nil || len(names) == 0 {
		t.Fatalf("no history in %s: %v", dir, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, names[len(names)-1]))
	if err != nil {
		t.Fatal(err)
	}
	var m historyMeta
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func historyCount(t *testing.T, cfg *Config, kind, label string) int {
	t.Helper()
	names, err := historyMetas(historyDir(cfg, kind, label))
	if err != nil {
		t.Fatal(err)
	}
	return len(names)
}

// TestManifestEditorWritesWithHistory saves a form field and checks the write
// rules: the comment survives, the file is replaced, and the content it
// overwrote is a version with source ui (ADR 0184).
func TestManifestEditorWritesWithHistory(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	old := mustReadFile(t, cfg.ManifestPath())

	var state manifestState
	rec := request(t, s, http.MethodGet, "/api/config", nil, &state)
	if rec.Code != http.StatusOK || state.Error != "" || state.Form == nil {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if state.Hash == "" || state.Format != 6 || state.Form.Language != "de" || state.Form.Refresh != "5m" {
		t.Fatalf("state: %+v", state)
	}
	if state.Form.Download != nil || state.ReadOnly {
		t.Fatalf("download/read-only: %+v", state)
	}
	if probeLeftBehind(t, cfg.Config) {
		t.Fatalf("the probe file stayed behind")
	}

	form := manifestSaveForm(state.Form)
	form.Language = "en"
	form.Refresh = "10m"
	rec = request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	written := mustReadFile(t, cfg.ManifestPath())
	for _, want := range []string{"# the instance manifest", "language: en", "refresh: 10m", "timezone: Europe/Berlin"} {
		if !strings.Contains(written, want) {
			t.Fatalf("written manifest lacks %q:\n%s", want, written)
		}
	}
	if strings.Contains(written, "language: de") {
		t.Fatalf("the old language stayed:\n%s", written)
	}
	m := lastHistoryMeta(t, cfg, historyConfig, manifestHistoryLabel)
	if m.Source != historySourceUI || m.Path != "config/paperboy.yaml" || stringOfHistory(t, cfg, historyConfig, manifestHistoryLabel) != old {
		t.Fatalf("history: %+v", m)
	}
	if state.Hash == fileHash([]byte(old)) || state.Hash != fileHash([]byte(written)) {
		t.Fatalf("the answer must carry the new hash")
	}
}

func stringOfHistory(t *testing.T, cfg *Config, kind, label string) string {
	t.Helper()
	dir := historyDir(cfg, kind, label)
	names, err := historyMetas(dir)
	if err != nil || len(names) == 0 {
		t.Fatalf("history: %v", err)
	}
	stamp := strings.TrimSuffix(names[len(names)-1], ".json")
	data, err := os.ReadFile(filepath.Join(dir, stamp+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestManifestEditorConflictRefusesAStaleHash checks the 409 of the write
// rules: a hand edit between read and save is never lost.
func TestManifestEditorConflictRefusesAStaleHash(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	writePageFile(t, cfg.ManifestPath(), baseManifest+"# hand edit\n")
	form := manifestSaveForm(state.Form)
	form.Language = "en"
	rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "changed on disk") {
		t.Fatalf("conflict: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(mustReadFile(t, cfg.ManifestPath()), "# hand edit") {
		t.Fatal("the hand edit was lost")
	}
}

// TestManifestEditorSecrets checks that a `${VAR}` reference stays raw and is
// shown, that a literal stays hidden, that an unchanged field keeps the stored
// value and that an unset variable fails the save (ADR 0184).
func TestManifestEditorSecrets(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_TOKEN", "token-value")
	manifest := `format: 6
language: de
timezone: Europe/Berlin
defaults:
  refresh: 5m
firmware:
  update: auto
download:
  source: https://example.com
  token: ${PAPERBOY_TEST_TOKEN}
ui:
  password: literal-secret
`
	s := configEditorServer(t, manifest, nil)
	cfg := s.config()
	var state manifestState
	rec := authRequest(t, s, "literal-secret", http.MethodGet, "/api/config", nil, &state)
	if rec.Code != http.StatusOK || state.Error != "" {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if state.TokenRef != "${PAPERBOY_TEST_TOKEN}" || !state.TokenSet {
		t.Fatalf("token reference: %+v", state)
	}
	if state.PasswordRef != "" || !state.PasswordSet {
		t.Fatalf("a literal password must stay hidden: %+v", state)
	}
	for _, secret := range []string{"token-value", "literal-secret"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("the answer echoes %q: %s", secret, rec.Body)
		}
	}
	if !strings.Contains(rec.Body.String(), "${PAPERBOY_TEST_TOKEN}") {
		t.Fatal("the reference itself is safe and must be shown")
	}

	// An unchanged token keeps the stored reference and the literal password.
	form := manifestSaveForm(state.Form)
	form.Language = "en"
	rec = authRequest(t, s, "literal-secret", http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	written := mustReadFile(t, cfg.ManifestPath())
	for _, want := range []string{"${PAPERBOY_TEST_TOKEN}", "literal-secret"} {
		if !strings.Contains(written, want) {
			t.Fatalf("the stored value %q is gone:\n%s", want, written)
		}
	}

	// A new literal replaces the stored one.
	next := "another-secret"
	form.UI.Password = &next
	rec = authRequest(t, s, "literal-secret", http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save a literal: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "another-secret") {
		t.Fatalf("the answer echoes the new secret: %s", rec.Body)
	}

	// An unset variable is a save error, not an empty secret.
	form.Download = &downloadForm{Source: "https://example.com", Token: strPtr("${PAPERBOY_MISSING_TOKEN}")}
	rec = authRequest(t, s, "another-secret", http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "PAPERBOY_MISSING_TOKEN") {
		t.Fatalf("unset variable: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(mustReadFile(t, cfg.ManifestPath()), "${PAPERBOY_TEST_TOKEN}") {
		t.Fatal("the reference was replaced")
	}
}

func strPtr(s string) *string { return &s }

// TestManifestSecretSourceAndClear checks the manifest token and password use
// the ENV-or-password controls and can be cleared or switched to a reference.
func TestManifestSecretSourceAndClear(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_PASSWORD", "pw-value")
	t.Setenv("PAPERBOY_TEST_TOKEN", "token-value")
	manifest := `format: 6
language: de
timezone: Europe/Berlin
defaults:
  refresh: 5m
firmware:
  update: auto
download:
  source: https://example.com
  token: literal-token
ui:
  password: ${PAPERBOY_TEST_PASSWORD}
`
	s := configEditorServer(t, manifest, nil)
	page := authRequest(t, s, "pw-value", http.MethodGet, "/ui/config", nil, nil)
	body := page.Body.String()
	for _, want := range []string{
		`name="secret.ui_password.kind"`,
		`name="secret.ui_password.env"`,
		`value="PAPERBOY_TEST_PASSWORD" selected`,
		`name="secret.download_token.value"`,
		`name="secret.download_token.clear"`,
		`stored — leave empty to keep`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "literal-token") {
		t.Fatalf("the page shows the stored token:\n%s", body)
	}
	if strings.Contains(body, "pw-value") {
		t.Fatalf("the page shows the stored password:\n%s", body)
	}
	values := url.Values{
		"hash":                       {readHash(t, s)},
		"language":                   {"de"},
		"timezone":                   {"Europe/Berlin"},
		"refresh":                    {"5m"},
		"firmware_update":            {"auto"},
		"download_enabled":           {"1"},
		"download_source":            {"https://example.com"},
		"secret.ui_password.kind":    {"password"},
		"secret.ui_password.value":   {""},
		"secret.ui_password.clear":   {"1"},
		"secret.download_token.kind": {"env"},
		"secret.download_token.env":  {"PAPERBOY_TEST_TOKEN"},
	}
	req := httptest.NewRequest(http.MethodPost, "/ui/config", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("paperboy", "pw-value")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("form save: %d %s", rec.Code, rec.Body)
	}
	written := mustReadFile(t, s.config().ManifestPath())
	if strings.Contains(written, "password:") {
		t.Fatalf("the cleared password stayed in the manifest:\n%s", written)
	}
	if !strings.Contains(written, "token: ${PAPERBOY_TEST_TOKEN}") {
		t.Fatalf("the token reference was not written:\n%s", written)
	}
}

// TestManifestEditorRemovesEmptyKeys checks that an empty form field removes
// the key, so the runtime default applies, and that the section goes with its
// last key.
func TestManifestEditorRemovesEmptyKeys(t *testing.T) {
	s := configEditorServer(t, baseManifest+"download:\n  source: https://example.com\n", nil)
	cfg := s.config()
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	form := manifestSaveForm(state.Form)
	form.Timezone = ""
	form.Refresh = ""
	form.Download = nil
	rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	written := mustReadFile(t, cfg.ManifestPath())
	for _, unwanted := range []string{"timezone:", "refresh:", "download:"} {
		if strings.Contains(written, unwanted) {
			t.Fatalf("the empty field kept %q:\n%s", unwanted, written)
		}
	}
	if !strings.Contains(written, "defaults:") {
		t.Fatalf("the section or the comment is gone:\n%s", written)
	}
}

// TestConfigEditorReadOnly answers a write on a read-only tree with 403 and
// never with 500 (ADR 0184). The test skips as root, which can write anyway.
func TestConfigEditorReadOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no directory write permission bit")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores the permission of the directory")
	}
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	if state.ReadOnly {
		t.Fatal("a writable config directory reads as read-only")
	}
	if err := os.Chmod(cfg.Config, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(cfg.Config, 0o755)

	rec := request(t, s, http.MethodGet, "/api/config", nil, &state)
	if rec.Code != http.StatusOK || !state.ReadOnly {
		t.Fatalf("read-only state: %d %+v", rec.Code, state)
	}
	form := manifestSaveForm(state.Form)
	form.Language = "en"
	rec = request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "read-only") {
		t.Fatalf("write on a read-only tree: %d %s", rec.Code, rec.Body)
	}
	if mustReadFile(t, cfg.ManifestPath()) != baseManifest {
		t.Fatal("a refused write changed the file")
	}
	page := htmlRequest(t, s, "/ui/config")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Read-only:") {
		t.Fatalf("the page does not show the read-only state: %d", page.Code)
	}
	// The Save button in the title bar is disabled too, so a stale page cannot
	// post an all-empty form.
	if !strings.Contains(page.Body.String(), `form="manifest-form" disabled>Save</button>`) {
		t.Fatalf("the title Save button is enabled in the read-only state")
	}
}

// TestManifestEditorAtomicReplace proves that a failed write leaves the old
// file and adds no version.
func TestManifestEditorAtomicReplace(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	old := mustReadFile(t, cfg.ManifestPath())
	previous := atomicWrite
	atomicWrite = func(path string, data []byte, dirPerm, perm fs.FileMode) error {
		return fs.ErrPermission
	}
	defer func() { atomicWrite = previous }()
	form := manifestSaveForm(state.Form)
	form.Language = "en"
	rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("failed write: %d %s", rec.Code, rec.Body)
	}
	if mustReadFile(t, cfg.ManifestPath()) != old {
		t.Fatal("a failed write changed the file")
	}
}

// TestManifestEditorNoJSPage checks the server-rendered form: the fields carry
// the file values and the form saves without JavaScript (ADR 0152, 0184).
func TestManifestEditorNoJSPage(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	rec := htmlRequest(t, s, "/ui/config")
	if rec.Code != http.StatusOK {
		t.Fatalf("page: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<form id="manifest-form" method="post" action="/ui/config">`,
		`<input name="timezone" list="timezones" value="Europe/Berlin"`,
		`<option value="de" selected>de</option>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the page lacks %q:\n%s", want, body)
		}
	}
	if label, active := railEntry(body, "/ui/config"); !active || label != "Manifest" {
		t.Fatalf("the rail does not mark Manifest:\n%s", body)
	}
	for _, unwanted := range []string{`name="yaml"`, `name="mode"`, "<textarea class=\"code\""} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("the page still carries the raw editor (%q):\n%s", unwanted, body)
		}
	}
	if strings.Count(body, "<main") != 1 {
		t.Fatalf("the page has %d main elements", strings.Count(body, "<main"))
	}
	// The actions live in the title bar only (ADR 0156).
	if n := strings.Count(body, ">Save</button>"); n != 1 {
		t.Fatalf("the page has %d Save buttons, want 1", n)
	}

	// The form fills the file without JavaScript.
	values := url.Values{"hash": {readHash(t, s)}, "language": {"en"}, "timezone": {"Europe/Berlin"},
		"refresh": {"5m"}, "firmware_update": {"auto"}, "ui_hosts": {"paperboy.local"}}
	rec = formRequest(t, s, http.MethodPost, "/ui/config", values)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/config?saved=1" {
		t.Fatalf("form save: %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if !strings.Contains(mustReadFile(t, s.config().ManifestPath()), "language: en") {
		t.Fatal("the form did not save")
	}
}

// TestManifestFormKeepsTheFirmwarePin checks that the form does not show the
// instance-wide firmware pin and a form save leaves the key untouched.
func TestManifestFormKeepsTheFirmwarePin(t *testing.T) {
	manifest := `format: 6
language: de
timezone: Europe/Berlin
defaults:
  refresh: 5m
firmware:
  update: auto
  version: v1.2.3
`
	s := configEditorServer(t, manifest, nil)
	if body := htmlRequest(t, s, "/ui/config").Body.String(); strings.Contains(body, "firmware_version") {
		t.Fatalf("the form shows the firmware pin:\n%s", body)
	}
	values := url.Values{"hash": {readHash(t, s)}, "language": {"en"}, "timezone": {"Europe/Berlin"},
		"refresh": {"5m"}, "firmware_update": {"auto"}}
	if rec := formRequest(t, s, http.MethodPost, "/ui/config", values); rec.Code != http.StatusSeeOther {
		t.Fatalf("form save: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(mustReadFile(t, s.config().ManifestPath()), "version: v1.2.3") {
		t.Fatalf("the form save dropped the firmware pin")
	}
}

func readHash(t *testing.T, s *Server) string {
	t.Helper()
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	return state.Hash
}

func readPluginHash(t *testing.T, s *Server, name string) string {
	t.Helper()
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/"+url.PathEscape(name), nil, &state)
	return state.Hash
}

// writePluginProgram puts an executable program into bin/plugins, so the
// resolver finds it.
func writePluginProgram(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" && !strings.HasSuffix(path, ".exe") {
		path += ".exe"
	}
	writePageFile(t, path, "program")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// authRequest is request with the UI password, for an instance that protects
// its UI.
func authRequest(t *testing.T, s *Server, password, method, path string, body any, out any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	switch b := body.(type) {
	case nil:
		reader = bytes.NewReader(nil)
	case string:
		reader = bytes.NewReader([]byte(b))
	default:
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, reader)
	req.SetBasicAuth("paperboy", password)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if out != nil && rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v (%s)", method, path, err, rec.Body)
		}
	}
	return rec
}

func formRequest(t *testing.T, s *Server, method, path string, values url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// TestPluginConfigEditor writes one plugin file, keeps its comment, and creates
// a file also when its program is not there yet (ADR 0184, 0197).
func TestPluginConfigEditor(t *testing.T) {
	t.Setenv("PAPERBOY_WEATHER", "s3cret")
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/weather.yaml": "# the weather plugin\nversion: v1.2.3\ntimeout: 20s\nenv:\n  PROXY: http://proxy:3128\nconfig:\n  lat: 52.52\n  secret: ${PAPERBOY_WEATHER}\n",
	})
	// The program of a pinned plugin is <name>-<pin> in bin/plugins.
	l := layoutOf(s.config().Dir)
	writePluginProgram(t, filepath.Join(l.PluginsDir, "weather-v1.2.3"))

	var state pluginState
	rec := request(t, s, http.MethodGet, "/api/config/plugins/weather", nil, &state)
	if rec.Code != http.StatusOK || state.Error != "" || state.Form == nil {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if state.Form.Version != "v1.2.3" || state.Form.Timeout != "20s" ||
		!strings.Contains(state.Form.Env, "PROXY=http://proxy:3128") ||
		!strings.Contains(state.Form.Config, "secret: ${PAPERBOY_WEATHER}") {
		t.Fatalf("form: %+v", state.Form)
	}
	if state.Program == "" || state.ProgramMissing || state.ProgramVersion != "v1.2.3" {
		t.Fatalf("program: %+v", state)
	}
	if strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatal("the answer expanded the secret")
	}

	form := pluginSaveForm(state.Form)
	form.Timeout = "30s"
	form.Env = "PROXY=http://proxy:3128\nEXTRA=1\n"
	rec = request(t, s, http.MethodPut, "/api/config/plugins/weather", pluginSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	written := mustReadFile(t, s.config().PluginConfigPath("weather"))
	for _, want := range []string{"# the weather plugin", "timeout: 30s", "EXTRA: \"1\"", "${PAPERBOY_WEATHER}", "lat: 52.52"} {
		if !strings.Contains(written, want) {
			t.Fatalf("written plugin file lacks %q:\n%s", want, written)
		}
	}
	if m := lastHistoryMeta(t, s.config(), historyPlugins, "weather"); m.Source != historySourceUI {
		t.Fatalf("history: %+v", m)
	}

	// The plugin list and a form save work without JavaScript.
	page := htmlRequest(t, s, "/ui/config/plugins")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `href="/ui/config/plugins/weather"`) ||
		!strings.Contains(page.Body.String(), `action="/ui/config/plugins"`) {
		t.Fatalf("plugin list: %d %s", page.Code, page.Body)
	}
	var current pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/weather", nil, &current)
	values := url.Values{"hash": {current.Hash}, "version": {"v1.2.3"}, "timeout": {"45s"},
		"env": {"PROXY=http://proxy:3128\nEXTRA=1\n"}, "config": {current.Form.Config}}
	rec = formRequest(t, s, http.MethodPost, "/ui/config/plugins/weather", values)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/config/plugins/weather?saved=1" {
		t.Fatalf("form save: %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if !strings.Contains(mustReadFile(t, s.config().PluginConfigPath("weather")), "timeout: 45s") {
		t.Fatal("the form save did not write the plugin file")
	}
	page = htmlRequest(t, s, "/ui/config/plugins/weather")
	if page.Code != http.StatusOK || strings.Count(page.Body.String(), ">Save</button>") != 1 {
		t.Fatalf("the plugin page has %d Save buttons, want 1", strings.Count(page.Body.String(), ">Save</button>"))
	}

	// A file that does not parse reads with its error and a blank form.
	writePageFile(t, s.config().PluginConfigPath("weather"), "nope: 1\n")
	var broken pluginState
	rec = request(t, s, http.MethodGet, "/api/config/plugins/weather", nil, &broken)
	if rec.Code != http.StatusOK || broken.Error == "" || broken.Form != nil {
		t.Fatalf("broken file: %d %+v", rec.Code, broken)
	}
	page = htmlRequest(t, s, "/ui/config/plugins/weather")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Repair the file by hand") {
		t.Fatalf("the page hides the broken file: %d", page.Code)
	}

	// A new name needs no program: the next plugin check installs a plugin of
	// the release, and a custom plugin arrives later (ADR 0197).
	empty := &pluginForm{}
	rec = request(t, s, http.MethodPut, "/api/config/plugins/unknown", pluginSave{Create: true, Form: empty}, &state)
	if rec.Code != http.StatusOK || state.Name != "unknown" || state.Missing || !state.ProgramMissing {
		t.Fatalf("create without a program: %d %+v %s", rec.Code, state, rec.Body)
	}
	// Without a download section the page names the hand-placed program.
	page = htmlRequest(t, s, "/ui/config/plugins/unknown?new=1")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "No program yet") ||
		!strings.Contains(page.Body.String(), "Put its program in") {
		t.Fatalf("the page hides the missing program: %d %s", page.Code, page.Body)
	}
	writePluginProgram(t, filepath.Join(l.PluginsDir, "plain"))
	rec = request(t, s, http.MethodPut, "/api/config/plugins/plain", pluginSave{Create: true, Form: empty}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if state.Name != "plain" || state.Missing {
		t.Fatalf("created state: %+v", state)
	}
	// The built-in name stays reserved.
	rec = request(t, s, http.MethodPut, "/api/config/plugins/paperboy", pluginSave{Create: true, Form: empty}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "reserved") {
		t.Fatalf("reserved name: %d %s", rec.Code, rec.Body)
	}
}

// TestPluginConfigUnsetVariableRefusesSave checks that an unset ${VAR} is a
// save error on a plugin file too.
func TestPluginConfigUnsetVariableRefusesSave(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	l := layoutOf(s.config().Dir)
	writePluginProgram(t, filepath.Join(l.PluginsDir, "calendar"))
	// The editor warns before a save when the reference does not resolve.
	writePageFile(t, s.config().PluginConfigPath("calendar"), "config:\n  password: ${PAPERBOY_CALDAV_PASSWORD}\n")
	var warned pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/calendar", nil, &warned)
	if !strings.Contains(warned.Error, "PAPERBOY_CALDAV_PASSWORD") {
		t.Fatalf("the editor hides the unset variable: %+v", warned)
	}
	if err := os.Remove(s.config().PluginConfigPath("calendar")); err != nil {
		t.Fatal(err)
	}
	body := &pluginForm{Config: "password: ${PAPERBOY_CALDAV_PASSWORD}\n"}
	rec := request(t, s, http.MethodPut, "/api/config/plugins/calendar", pluginSave{Create: true, Form: body}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "PAPERBOY_CALDAV_PASSWORD") {
		t.Fatalf("unset variable: %d %s", rec.Code, rec.Body)
	}
	t.Setenv("PAPERBOY_CALDAV_PASSWORD", "x")
	rec = request(t, s, http.MethodPut, "/api/config/plugins/calendar", pluginSave{Create: true, Form: body}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("set variable: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(mustReadFile(t, s.config().PluginConfigPath("calendar")), "${PAPERBOY_CALDAV_PASSWORD}") {
		t.Fatal("the saved file holds a resolved secret")
	}
}

// TestConfigSaveReloads checks that a save is picked up by the watcher like a
// hand edit: the changed plugin reaches the host and an unchanged one keeps its
// specification (ADR 0047, 0184).
func TestConfigSaveReloads(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/one.yaml": "timeout: 10s\n",
		"plugins/two.yaml": "timeout: 20s\n",
	})
	l := layoutOf(s.config().Dir)
	for _, name := range []string{"one", "two"} {
		writePluginProgram(t, filepath.Join(l.PluginsDir, name))
	}
	before := s.config().pluginSpecs()
	if time.Duration(before["one"].Timeout) != 10*time.Second || time.Duration(before["two"].Timeout) != 20*time.Second {
		t.Fatalf("initial specs: %+v", before)
	}
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/one", nil, &state)
	form := pluginSaveForm(state.Form)
	form.Timeout = "40s"
	rec := request(t, s, http.MethodPut, "/api/config/plugins/one", pluginSave{Hash: state.Hash, Form: form}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	after := s.config().pluginSpecs()
	if time.Duration(after["one"].Timeout) != 40*time.Second {
		t.Fatalf("the save did not reach the configuration: %+v", after["one"].Timeout)
	}
	if time.Duration(after["two"].Timeout) != 20*time.Second || after["two"].Version != before["two"].Version {
		t.Fatalf("an unchanged plugin changed: %+v", after["two"])
	}
}

// TestYAMLNodeMergeKeepsComments checks the merge helper directly: a comment
// above a key and a comment beside a value survive an untouched save, and an
// untouched value keeps its spelling.
func TestYAMLNodeMergeKeepsComments(t *testing.T) {
	current := []byte("# top\nformat: 6\n# about language\nlanguage: de # German\ndefaults:\n  refresh: 90s # short\n")
	doc, root, err := yamlDocumentRoot(current)
	if err != nil {
		t.Fatal(err)
	}
	applyManifestForm(root, &manifestForm{Language: "en", Refresh: "2m"}, &manifestFormState{Language: "de", Refresh: "1m30s"})
	out, err := marshalDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{"# top", "# about language", "language: en", "# German", "refresh: 2m", "# short"} {
		if !strings.Contains(text, want) {
			t.Fatalf("merge lost %q:\n%s", want, text)
		}
	}
	if !bytes.Contains(out, []byte("format: 6")) {
		t.Fatalf("format was rewritten:\n%s", text)
	}
}

// TestCompactDuration keeps the form's duration spelling compact.
func TestCompactDuration(t *testing.T) {
	for in, want := range map[time.Duration]string{
		0: "", 90 * time.Second: "1m30s", 5 * time.Minute: "5m", 2 * time.Hour: "2h",
		90 * time.Minute: "1h30m", 500 * time.Millisecond: "0.5s", 1500 * time.Millisecond: "1.5s",
	} {
		if got := compactDuration(in); got != want {
			t.Fatalf("compactDuration(%v) = %q, want %q", in, got, want)
		}
	}
}

// TestManifestPreviewMaxAge reads and saves preview_max_age, whose default is
// 24h (ADR 0266).
func TestManifestPreviewMaxAge(t *testing.T) {
	s := configEditorServer(t, baseManifest+"preview_max_age: 6h\n", nil)
	if got := time.Duration(s.config().PreviewMaxAge); got != 6*time.Hour {
		t.Fatalf("preview_max_age: %s", got)
	}
	var state manifestState
	if rec := request(t, s, http.MethodGet, "/api/config", nil, &state); rec.Code != http.StatusOK || state.Form == nil || state.Form.PreviewMaxAge != "6h" {
		t.Fatalf("manifest state: %d %+v", rec.Code, state)
	}
	form := manifestSaveForm(state.Form)
	form.PreviewMaxAge = "12h"
	if rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, nil); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if got := time.Duration(s.config().PreviewMaxAge); got != 12*time.Hour {
		t.Fatalf("saved preview_max_age: %s", got)
	}
	if data := mustReadFile(t, s.config().ManifestPath()); !strings.Contains(data, "preview_max_age: 12h") {
		t.Fatalf("manifest: %s", data)
	}
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	form = manifestSaveForm(state.Form)
	form.PreviewMaxAge = "30s"
	if rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("short preview_max_age: %d %s", rec.Code, rec.Body)
	}
	form.PreviewMaxAge = "0s"
	if rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("zero preview_max_age: %d %s", rec.Code, rec.Body)
	}
}
