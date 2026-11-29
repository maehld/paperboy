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
	"strings"
	"testing"
	"time"
)

// configServer builds a v4 instance with a real manifest, one display type and
// optional extra files, then loads it as the server does. The config editor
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
format: 4
language: de
timezone: Europe/Berlin
defaults:
  refresh: 5m    # regular interval
firmware:
  update: auto
`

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

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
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
	if state.Hash == "" || state.Format != 4 || state.Form.Language != "de" || state.Form.Refresh != "5m" {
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
	if m.Source != historySourceUI || m.Path != "config/paperboy.yaml" || stringOfFile(t, cfg, historyConfig, manifestHistoryLabel) != old {
		t.Fatalf("history: %+v", m)
	}
	if state.Hash == fileHash([]byte(old)) || state.Hash != fileHash([]byte(written)) {
		t.Fatalf("the answer must carry the new hash")
	}
}

func stringOfFile(t *testing.T, cfg *Config, kind, label string) string {
	t.Helper()
	versions, err := historyVersions(cfg, kind, label, time.UTC)
	if err != nil || len(versions) == 0 {
		t.Fatalf("versions: %v", err)
	}
	version, err := readHistoryVersion(cfg, kind, label, versions[0].Stamp, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	return string(version.Content)
}

// TestManifestEditorRejectsParseError checks that a parse error names its line
// and leaves the file unchanged.
func TestManifestEditorRejectsParseError(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	old := mustReadFile(t, cfg.ManifestPath())
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	bad := "format: 4\n  language: de\n"
	rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, YAML: &bad}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "line") {
		t.Fatalf("parse error: %d %s", rec.Code, rec.Body)
	}
	if mustReadFile(t, cfg.ManifestPath()) != old {
		t.Fatal("a rejected save changed the file")
	}
	if historyCount(t, cfg, historyConfig, manifestHistoryLabel) != 0 {
		t.Fatal("a rejected save kept a version")
	}
}

// TestManifestEditorKeepsFormat puts the manifest read-only in the form and
// refuses a raw change of format (ADR 0183).
func TestManifestEditorKeepsFormat(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	raw := "format: 3\nlanguage: de\ntimezone: Europe/Berlin\n"
	rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, YAML: &raw}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "format: 4 is missing") {
		t.Fatalf("format: %d %s", rec.Code, rec.Body)
	}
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
	manifest := `format: 4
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
	if strings.Contains(rec.Body.String(), "${PAPERBOY_TEST_TOKEN}") == false {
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
	// It stays raw: the file never holds a resolved value.
	if !strings.Contains(mustReadFile(t, cfg.ManifestPath()), "${PAPERBOY_TEST_TOKEN}") {
		t.Fatal("the reference was replaced")
	}
}

func strPtr(s string) *string { return &s }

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

// writePluginProgram puts an executable program into bin/plugins, so the
// resolver finds it.
func writePluginProgram(t *testing.T, path string) {
	t.Helper()
	writePageFile(t, path, "program")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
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
		t.Fatalf("the comment or the section is gone:\n%s", written)
	}
}

// TestConfigEditorReadOnly answers a write on a read-only tree with 403 and
// never with 500 (ADR 0184). The test skips as root, which can write anyway.
func TestConfigEditorReadOnly(t *testing.T) {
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
// the file values, the raw tab carries the text, and the page has one main
// element (ADR 0152, 0184).
func TestManifestEditorNoJSPage(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	rec := htmlRequest(t, s, "/ui/config")
	if rec.Code != http.StatusOK {
		t.Fatalf("page: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<form id="manifest-form" method="post" action="/ui/config">`,
		`<input type="hidden" name="mode" value="form">`,
		`<input name="timezone" value="Europe/Berlin"`,
		`<option value="de" selected>de</option>`,
		`<textarea class="code" name="yaml" spellcheck="false"># the instance manifest`,
		`href="/ui/history/config/paperboy"`,
		`<a href="/ui/config" class="active" aria-current="page">Manifest</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the page lacks %q:\n%s", want, body)
		}
	}
	if strings.Count(body, "<main") != 1 {
		t.Fatalf("the page has %d main elements", strings.Count(body, "<main"))
	}

	// The form fills the file without JavaScript.
	form := url.Values{"mode": {"form"}, "hash": {readHash(t, s)}, "language": {"en"}, "timezone": {"Europe/Berlin"},
		"refresh": {"5m"}, "firmware_update": {"auto"}, "ui_hosts": {"paperboy.local"}}
	rec = formRequest(t, s, http.MethodPost, "/ui/config", form)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/config?saved=1" {
		t.Fatalf("form save: %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if !strings.Contains(mustReadFile(t, s.config().ManifestPath()), "language: en") {
		t.Fatal("the form did not save")
	}
}

func readPluginHash(t *testing.T, s *Server, name string) string {
	t.Helper()
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/"+url.PathEscape(name), nil, &state)
	return state.Hash
}

func readHash(t *testing.T, s *Server) string {
	t.Helper()
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	return state.Hash
}

func formRequest(t *testing.T, s *Server, method, path string, values url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// TestPluginConfigEditor writes one plugin file, keeps its comment, and only
// creates a file whose program resolves (ADR 0184).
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
	values := url.Values{"mode": {"form"}, "hash": {current.Hash}, "version": {"v1.2.3"}, "timeout": {"45s"},
		"env": {"PROXY=http://proxy:3128\nEXTRA=1\n"}, "config": {current.Form.Config}}
	rec = formRequest(t, s, http.MethodPost, "/ui/config/plugins/weather", values)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/config/plugins/weather?saved=1" {
		t.Fatalf("form save: %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if !strings.Contains(mustReadFile(t, s.config().PluginConfigPath("weather")), "timeout: 45s") {
		t.Fatal("the form save did not write the plugin file")
	}

	// An unknown key is refused with the loader's line hint.
	hash := readPluginHash(t, s, "weather")
	bad := "timeout: 30s\nnope: 1\n"
	rec = request(t, s, http.MethodPut, "/api/config/plugins/weather", pluginSave{Hash: hash, YAML: &bad}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "line") {
		t.Fatalf("unknown key: %d %s", rec.Code, rec.Body)
	}

	// A file that does not parse still reads, so the raw tab repairs it.
	writePageFile(t, s.config().PluginConfigPath("weather"), "nope: 1\n")
	rec = request(t, s, http.MethodGet, "/api/config/plugins/weather", nil, &state)
	if rec.Code != http.StatusOK || state.Error == "" || state.YAML == "" {
		t.Fatalf("broken file: %d %+v", rec.Code, state)
	}

	// A new name only resolves when a program exists.
	empty := ""
	rec = request(t, s, http.MethodPut, "/api/config/plugins/unknown", pluginSave{YAML: &empty}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not resolvable") {
		t.Fatalf("unresolvable create: %d %s", rec.Code, rec.Body)
	}
	writePluginProgram(t, filepath.Join(l.PluginsDir, "plain"))
	rec = request(t, s, http.MethodPut, "/api/config/plugins/plain", pluginSave{YAML: &empty}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if state.Name != "plain" || state.Missing {
		t.Fatalf("created state: %+v", state)
	}
	// The built-in name stays reserved.
	rec = request(t, s, http.MethodPut, "/api/config/plugins/paperboy", pluginSave{YAML: &empty}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "reserved") {
		t.Fatalf("reserved name: %d %s", rec.Code, rec.Body)
	}
}

// TestPluginConfigUnsetVariableRefusesSave checks that an unset ${VAR} is a
// save error on a plugin file too.
func TestPluginConfigUnsetVariableRefusesSave(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	empty := ""
	rec := request(t, s, http.MethodPut, "/api/config/plugins/calendar", pluginSave{YAML: &empty}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("create without a program: %d %s", rec.Code, rec.Body)
	}
	l := layoutOf(s.config().Dir)
	writePluginProgram(t, filepath.Join(l.PluginsDir, "calendar"))
	body := "config:\n  password: ${PAPERBOY_CALDAV_PASSWORD}\n"
	rec = request(t, s, http.MethodPut, "/api/config/plugins/calendar", pluginSave{YAML: &body}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "PAPERBOY_CALDAV_PASSWORD") {
		t.Fatalf("unset variable: %d %s", rec.Code, rec.Body)
	}
	t.Setenv("PAPERBOY_CALDAV_PASSWORD", "x")
	rec = request(t, s, http.MethodPut, "/api/config/plugins/calendar", pluginSave{YAML: &body}, nil)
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

// TestHistoryRestoreEveryKind restores one version of every kind through the
// normal write path and checks the content, the undoable write and the hash
// check (ADR 0184).
func TestHistoryRestoreEveryKind(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	l := layoutOf(cfg.Dir)
	writePluginProgram(t, filepath.Join(l.PluginsDir, "weather"))
	// Every kind has a current file and an older version with other, valid
	// content.
	type fixture struct {
		kind, label, file, current, older string
	}
	fixtures := []fixture{
		{historyConfig, manifestHistoryLabel, "config/paperboy.yaml", baseManifest,
			"format: 4\nlanguage: en\n"},
		{historyPlugins, "weather", "config/plugins/weather.yaml", "timeout: 10s\n", "timeout: 5s\n"},
		{historyPages, "start", "config/pages/start.yaml",
			"title: Start\nkind: image\ngrid: [1, 1]\ncells:\n  - { at: [0, 0], span: [1, 1], widget: paperboy/text, args: { text: x } }\n",
			"title: Older\nkind: image\ngrid: [1, 1]\ncells:\n  - { at: [0, 0], span: [1, 1], widget: paperboy/text, args: { text: x } }\n"},
		{historyPlans, "tour", "config/plans/tour.yaml", "pages: [start]\n", "pages: [start]\non_refresh: first\n"},
		{historyDevices, "flur", "config/devices/flur.yaml",
			"display_type: small\nmac: \"AA:BB:CC:DD:EE:01\"\n",
			"display_type: small\nmac: \"AA:BB:CC:DD:EE:02\"\n"},
		{historyDisplays, "small", "config/displays/small.yaml",
			"kind: image\nsize: [40, 20]\nppi: 125\n", "kind: image\nsize: [40, 20]\nppi: 126\n"},
	}
	for _, f := range fixtures {
		path := filepath.Join(cfg.Dir, filepath.FromSlash(f.file))
		writePageFile(t, path, f.current)
		if err := s.recordHistory(cfg, f.kind, f.label, []byte(f.older), historySourceUI); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := LoadConfig(cfg.Dir); err != nil {
		t.Fatalf("the fixtures do not load: %v", err)
	}

	for _, f := range fixtures {
		versions, err := historyVersions(cfg, f.kind, f.label, time.UTC)
		if err != nil || len(versions) == 0 {
			t.Fatalf("%s: %v", f.kind, err)
		}
		var answer struct {
			Restored string `json:"restored"`
		}
		rec := request(t, s, http.MethodPost, "/api/history/"+f.kind+"/"+url.PathEscape(f.label)+"/restore",
			historyRestoreBody{Version: versions[0].Stamp, Hash: fileHash([]byte(f.current))}, &answer)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s restore: %d %s", f.kind, rec.Code, rec.Body)
		}
		path := filepath.Join(cfg.Dir, filepath.FromSlash(f.file))
		if got := mustReadFile(t, path); got != f.older {
			t.Fatalf("%s content: %q", f.kind, got)
		}
		// The replaced content is now a version, so the restore can be undone.
		if newest := stringOfFile(t, cfg, f.kind, f.label); newest != f.current {
			t.Fatalf("%s: the replaced content is not the newest version: %q", f.kind, newest)
		}
	}

	// A stale hash refuses the restore and leaves the file alone.
	versions, _ := historyVersions(cfg, historyPages, "start", time.UTC)
	path := filepath.Join(cfg.Pages, "start.yaml")
	before := mustReadFile(t, path)
	rec := request(t, s, http.MethodPost, "/api/history/pages/start/restore",
		historyRestoreBody{Version: versions[0].Stamp, Hash: fileHash([]byte("stale"))}, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale restore: %d %s", rec.Code, rec.Body)
	}
	if mustReadFile(t, path) != before {
		t.Fatal("a refused restore changed the file")
	}
}

// TestHistoryRestoreDedupes checks that restoring the content a file already
// has adds no version and writes nothing.
func TestHistoryRestoreDedupes(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	current := mustReadFile(t, cfg.ManifestPath())
	if err := s.recordHistory(cfg, historyConfig, manifestHistoryLabel,
		[]byte("format: 4\nlanguage: en\n"), historySourceUI); err != nil {
		t.Fatal(err)
	}
	versions, _ := historyVersions(cfg, historyConfig, manifestHistoryLabel, time.UTC)
	// The newest version is the older content; restores it once.
	rec := request(t, s, http.MethodPost, "/api/history/config/paperboy/restore",
		historyRestoreBody{Version: versions[0].Stamp, Hash: fileHash([]byte(current))}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	count := historyCount(t, cfg, historyConfig, manifestHistoryLabel)
	// A second restore of the same version is the current content: no write, no
	// version.
	rec = request(t, s, http.MethodPost, "/api/history/config/paperboy/restore",
		historyRestoreBody{Version: versions[0].Stamp, Hash: fileHash([]byte("format: 4\nlanguage: en\n"))}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("second restore: %d %s", rec.Code, rec.Body)
	}
	if got := historyCount(t, cfg, historyConfig, manifestHistoryLabel); got != count {
		t.Fatalf("an identical restore added a version: %d -> %d", count, got)
	}
}

// TestHistoryOrphanKeepsVersions lists an object whose file is gone and links
// it from the System page (ADR 0184).
func TestHistoryOrphanKeepsVersions(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"pages/gone.yaml": "title: Gone\nkind: image\ngrid: [1, 1]\ncells: []\n",
	})
	cfg := s.config()
	if err := s.recordHistory(cfg, historyPages, "gone", []byte("title: Gone\n"), historySourceUI); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(cfg.Pages, "gone.yaml")); err != nil {
		t.Fatal(err)
	}
	objects, err := historyObjects(cfg)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range objects {
		if o.Kind == historyPages && o.Label == "gone" {
			found = true
			if !o.Orphan || o.Versions != 1 {
				t.Fatalf("orphan: %+v", o)
			}
		}
	}
	if !found {
		t.Fatal("the orphan is not listed")
	}
	page := htmlRequest(t, s, "/ui/history")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `href="/ui/history/pages/gone"`) ||
		!strings.Contains(page.Body.String(), "gone</span>") {
		t.Fatalf("the overview lacks the orphan: %d", page.Code)
	}
	// The System page links the same object.
	maint := htmlRequest(t, s, "/ui/system/maintenance?preview=backups")
	if !strings.Contains(maint.Body.String(), `href="/ui/history/pages/gone"`) {
		t.Fatalf("the maintenance page does not link the orphan:\n%s", maint.Body.String())
	}
}

// TestHistoryViewsReadOneVersion opens a version read-only and shows its
// metadata.
func TestHistoryViewsReadOneVersion(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	if err := s.recordHistory(cfg, historyConfig, manifestHistoryLabel, []byte("format: 4\nlanguage: en\n"), historySourceUI); err != nil {
		t.Fatal(err)
	}
	versions, _ := historyVersions(cfg, historyConfig, manifestHistoryLabel, time.UTC)
	if len(versions) != 1 {
		t.Fatalf("versions: %d", len(versions))
	}
	rec := htmlRequest(t, s, versions[0].URL)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "format: 4\nlanguage: en") ||
		!strings.Contains(body, historySourceUI) || !strings.Contains(body, versions[0].Short) {
		t.Fatalf("version page: %d\n%s", rec.Code, body)
	}
	if !strings.Contains(body, "Restore this version") {
		t.Fatal("the version page has no restore button")
	}
	var out struct {
		Version string `json:"version"`
		Source  string `json:"source"`
		YAML    string `json:"yaml"`
	}
	rec = request(t, s, http.MethodGet, "/api/history/config/paperboy/"+versions[0].Stamp, nil, &out)
	if rec.Code != http.StatusOK || out.Version != versions[0].Stamp || out.Source != historySourceUI ||
		out.YAML != "format: 4\nlanguage: en\n" {
		t.Fatalf("API version: %d %+v", rec.Code, out)
	}

	// The restore button is a plain form, so it works without JavaScript.
	rec = formRequest(t, s, http.MethodPost, "/ui/history/config/paperboy/restore",
		url.Values{"version": {versions[0].Stamp}, "hash": {fileHash([]byte(baseManifest))}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("restore form: %d %s", rec.Code, rec.Body)
	}
	if got := mustReadFile(t, cfg.ManifestPath()); got != "format: 4\nlanguage: en\n" {
		t.Fatalf("the form restore wrote %q", got)
	}
}

// TestHistoryRejectsBadPaths keeps a restore inside the instance: an unknown
// kind or label and a non-numeric version are refused.
func TestHistoryRejectsBadPaths(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	for _, path := range []string{
		"/api/history/secrets/x",
		"/api/history/pages/Bad_Label",
		"/api/history/config/other",
	} {
		if rec := request(t, s, http.MethodGet, path, nil, nil); rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}
	rec := request(t, s, http.MethodPost, "/api/history/config/paperboy/restore",
		historyRestoreBody{Version: "../x", Hash: ""}, nil)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
		t.Fatalf("bad stamp: %d %s", rec.Code, rec.Body)
	}
}

// TestHistoryManifestUsesTheMigrationLayout finds the manifest version that a
// v3 migration wrote with an empty label directly under state/history/config/
// (ADR 0183, 0184), and shows the manifest as gone when its file is missing.
func TestHistoryManifestUsesTheMigrationLayout(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	when := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	if err := recordHistoryTo(cfg, historyConfig, "", []byte("format: 4\nlanguage: en\n"),
		historySourceMigration, when); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cfg.HistoryDir, historyConfig, "paperboy")); !os.IsNotExist(err) {
		t.Fatalf("the manifest versions must stay directly under state/history/config/")
	}
	objects, err := historyObjects(cfg)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range objects {
		if o.Kind == historyConfig {
			found = true
			if o.Label != manifestHistoryLabel || o.Versions != 1 || o.Sources != historySourceMigration ||
				o.Path != "config/paperboy.yaml" || o.Orphan {
				t.Fatalf("manifest object: %+v", o)
			}
		}
	}
	if !found {
		t.Fatal("the migrated manifest version is not listed")
	}

	// The manifest is gone: its versions stay and the System card links them.
	if err := os.Remove(cfg.ManifestPath()); err != nil {
		t.Fatal(err)
	}
	section := s.backupSection(cfg, s.now(), time.UTC)
	if len(section.Orphans) != 1 || section.Orphans[0].Kind != historyConfig || section.Orphans[0].Files != 1 {
		t.Fatalf("backups: %+v", section.Orphans)
	}
	maint := htmlRequest(t, s, "/ui/system/maintenance?preview=backups")
	if !strings.Contains(maint.Body.String(), `href="/ui/history/config/paperboy"`) {
		t.Fatalf("the maintenance page does not link the manifest versions")
	}
	page := htmlRequest(t, s, "/ui/history")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `href="/ui/history/config/paperboy"`) {
		t.Fatalf("the overview does not list the manifest")
	}
}

// TestYAMLNodeMergeKeepsComments checks the merge helper directly: a comment
// above a key and a comment beside a value survive an untouched save, and an
// untouched value keeps its spelling.
func TestYAMLNodeMergeKeepsComments(t *testing.T) {
	current := []byte("# top\nformat: 4\n# about language\nlanguage: de # German\ndefaults:\n  refresh: 90s # short\n")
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
	if !bytes.Contains(out, []byte("format: 4")) {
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
