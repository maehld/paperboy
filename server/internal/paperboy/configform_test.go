package paperboy

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// decodeJSON reads an error answer, which request() does not decode.
func decodeJSON(t *testing.T, rec interface{ Result() *http.Response }, out any) {
	t.Helper()
	resp := rec.Result()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		t.Fatalf("decode answer: %v", err)
	}
}

// pluginConfigServer builds a v4 instance with the test plugin binary in
// bin/plugins and one config/plugins/test.yaml.
func pluginConfigServer(t *testing.T, pluginYAML string) (*Server, *Config) {
	t.Helper()
	dir := t.TempDir()
	l := layoutOf(dir)
	writePageFile(t, l.ManifestPath(), baseManifest)
	writePageFile(t, filepath.Join(l.DisplaysDir, "small.yaml"), "kind: image\nsize: [40, 20]\nppi: 125\n")
	writePageFile(t, filepath.Join(l.Config, "plugins", "test.yaml"), pluginYAML)
	installTestPlugin(t, dir, "test")
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) }
	// Stop the plugin processes before TempDir removes the copied test binary.
	t.Cleanup(s.widgets.Stop)
	// New configures the host with the loaded plugin files.
	s.configurePlugins(cfg)
	return s, cfg
}

const testPluginYAML = `# keep this comment
timeout: 20s
env:
  PAPERBOY_TEST_PLUGIN: "1"
config:
  # secret comment
  secret: ${PAPERBOY_TEST_SECRET}
  email: user@example.com
  mode: cards
  ratio: 0.25
  modes: [a]
  cards:
    - one
`

// testPluginYAMLWithExtra adds an undeclared key for the visibility test.
const testPluginYAMLWithExtra = testPluginYAML + `  extra: keep
`

// TestPluginConfigFormFromDeclaration checks the form built from describe.Config
// (ADR 0267): typed fields, hidden literal secrets, shown ${VAR} reference,
// enum choices and undeclared keys stay visible.
func TestPluginConfigFormFromDeclaration(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	s, _ := pluginConfigServer(t, testPluginYAMLWithExtra)

	var state pluginState
	rec := request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	if rec.Code != http.StatusOK || state.Error != "" || state.Form == nil {
		t.Fatalf("read: %d %s state %+v", rec.Code, rec.Body, state)
	}
	if !state.Form.Structured {
		t.Fatalf("the form is not structured: %+v", state.Form)
	}
	if got := state.Form.Fields["email"]; got != "user@example.com" {
		t.Fatalf("email field = %#v", got)
	}
	if got := state.Form.Fields["ratio"]; got != 0.25 {
		t.Fatalf("ratio field = %#v", got)
	}
	if _, ok := state.Form.Fields["secret"]; ok {
		t.Fatalf("secret appears in fields: %+v", state.Form.Fields)
	}
	if state.Form.SecretRefs["secret"] != "${PAPERBOY_TEST_SECRET}" {
		t.Fatalf("secret_refs = %+v", state.Form.SecretRefs)
	}
	if len(state.Form.Undeclared) != 1 || state.Form.Undeclared[0].Key != "extra" {
		t.Fatalf("undeclared = %+v", state.Form.Undeclared)
	}
	if strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatal("the API answer contains the resolved secret")
	}

	page := htmlRequest(t, s, "/ui/config/plugins/test")
	if page.Code != http.StatusOK {
		t.Fatalf("page: %d %s", page.Code, page.Body)
	}
	body := page.Body.String()
	for _, want := range []string{
		`name="structured" value="1"`,
		`name="config.email" value="user@example.com"`,
		`name="secret.secret.kind"`,
		`name="secret.secret.env"`,
		`value="PAPERBOY_TEST_SECRET" selected`,
		`name="config.mode"`,
		"Automatic",
		`type="checkbox" name="config.modes" value="a" checked`,
		"one",
		"extra",
		"keep",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "s3cret") {
		t.Fatal("the page shows the resolved secret")
	}
}

// TestPluginConfigSecretSourceAndClear checks the ENV-or-password controls:
// selecting an ENV writes ${VAR}, clearing a stored password removes its key,
// and an empty ENV selection unsets the key.
func TestPluginConfigSecretSourceAndClear(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	t.Setenv("PAPERBOY_TEST_SECRET2", "other")
	yaml := strings.Replace(testPluginYAML, "email: user@example.com\n", "email: user@example.com\n  password: literal-pass\n", 1)
	s, cfg := pluginConfigServer(t, yaml)

	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	form := pluginSaveForm(state.Form)
	form.Fields["email"] = ""
	form.Clear = map[string]bool{"password": true}
	var cleared pluginState
	rec := request(t, s, http.MethodPut, "/api/config/plugins/test",
		pluginSave{Hash: state.Hash, Form: form}, &cleared)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear: %d %s", rec.Code, rec.Body)
	}
	written := mustReadFile(t, cfg.PluginConfigPath("test"))
	if strings.Contains(written, "password:") || strings.Contains(written, "email:") {
		t.Fatalf("cleared secret stayed in the file:\n%s", written)
	}
	if cleared.Form.SecretSet["password"] {
		t.Fatalf("secret_set still names the cleared password: %+v", cleared.Form)
	}

	// The HTML controls can replace the reference and clear a literal.
	page := htmlRequest(t, s, "/ui/config/plugins/test")
	hash := hashFromPage(t, page.Body.String())
	rec = formRequest(t, s, http.MethodPost, "/ui/config/plugins/test", url.Values{
		"hash":                  {hash},
		"structured":            {"1"},
		"timeout":               {"20s"},
		"env":                   {"PAPERBOY_TEST_PLUGIN=1\n"},
		"config.email":          {""},
		"secret.secret.kind":    {"env"},
		"secret.secret.env":     {"PAPERBOY_TEST_SECRET2"},
		"secret.secret.value":   {""},
		"secret.password.kind":  {"password"},
		"secret.password.value": {""},
		"secret.password.clear": {"1"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("html save: %d %s", rec.Code, rec.Body)
	}
	written = mustReadFile(t, cfg.PluginConfigPath("test"))
	if !strings.Contains(written, "secret: ${PAPERBOY_TEST_SECRET2}") || strings.Contains(written, "password:") {
		t.Fatalf("html secret controls wrote wrong values:\n%s", written)
	}
}

// TestPluginConfigFormSavesDeclaredFields checks a structured save keeps
// comments and undeclared keys, keeps an untouched secret and records one
// history version (ADR 0184, 0266).
func TestPluginConfigFormSavesDeclaredFields(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	s, cfg := pluginConfigServer(t, testPluginYAML)
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	form := pluginSaveForm(state.Form)
	form.Timeout = "30s"
	form.Fields["password"] = "pw"
	form.Fields["ratio"] = 0.5
	form.Fields["modes"] = []any{"a", "b"}
	form.Fields["cards"] = []any{"one", "two"}
	rec := request(t, s, http.MethodPut, "/api/config/plugins/test",
		pluginSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if state.Form == nil || !state.Form.Structured {
		t.Fatalf("saved state: %+v", state.Form)
	}
	if _, ok := state.Form.Fields["password"]; ok {
		t.Fatalf("saved response shows the password: %+v", state.Form.Fields)
	}
	if !state.Form.SecretSet["password"] {
		t.Fatalf("saved response misses secret_set: %+v", state.Form)
	}
	written := mustReadFile(t, cfg.PluginConfigPath("test"))
	for _, want := range []string{
		"# keep this comment", "# secret comment", "timeout: 30s",
		"secret: ${PAPERBOY_TEST_SECRET}", "password: pw", "ratio: 0.5",
		"- a", "- b",
	} {
		if !strings.Contains(written, want) {
			t.Fatalf("written file lacks %q:\n%s", want, written)
		}
	}
	if strings.Contains(rec.Body.String(), "s3cret") || strings.Contains(rec.Body.String(), `"pw"`) {
		t.Fatal("the save answer echoes a secret")
	}
	if got := historyCount(t, cfg, historyPlugins, "test"); got != 1 {
		t.Fatalf("history versions = %d, want 1", got)
	}
	if m := lastHistoryMeta(t, cfg, historyPlugins, "test"); m.Source != historySourceUI {
		t.Fatalf("history source = %q", m.Source)
	}
	page := htmlRequest(t, s, "/ui/config/plugins/test")
	body := page.Body.String()
	if !strings.Contains(body, `placeholder="stored — leave empty to keep"`) || strings.Contains(body, `value="pw"`) ||
		!strings.Contains(body, `name="secret.password.clear"`) {
		t.Fatalf("the literal password is shown or the stored hint/clear is missing:\n%s", body)
	}
	// An unchanged save keeps the literal secret from the file.
	var current pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &current)
	form = pluginSaveForm(current.Form)
	rec = request(t, s, http.MethodPut, "/api/config/plugins/test",
		pluginSave{Hash: current.Hash, Form: form}, &current)
	if rec.Code != http.StatusOK {
		t.Fatalf("unchanged save: %d %s", rec.Code, rec.Body)
	}
	if got := mustReadFile(t, cfg.PluginConfigPath("test")); !strings.Contains(got, "password: pw") {
		t.Fatalf("the unchanged save dropped the secret:\n%s", got)
	}
}

// TestPluginConfigValidationRejectsBeforeSave checks static and plugin errors
// block the write, name the key and keep the file and history unchanged
// (ADR 0267).
func TestPluginConfigValidationRejectsBeforeSave(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	s, cfg := pluginConfigServer(t, testPluginYAML)
	old := mustReadFile(t, cfg.PluginConfigPath("test"))
	historyBefore := historyCount(t, cfg, historyPlugins, "test")

	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	for _, test := range []struct {
		name string
		set  func(form *pluginForm)
		key  string
		text string
	}{
		{"missing password on the email path", func(f *pluginForm) { f.Fields["email"] = "user@example.com" }, "password", "required when email is set"},
		{"ratio out of range", func(f *pluginForm) { f.Fields["ratio"] = 2.0 }, "ratio", "must be within 0..1"},
		{"ratio not a number", func(f *pluginForm) { f.Fields["ratio"] = "abc" }, "ratio", "expected a number"},
		{"unknown enum", func(f *pluginForm) { f.Fields["modes"] = []any{"z"} }, "modes", "not one of a, b"},
	} {
		t.Run(test.name, func(t *testing.T) {
			form := pluginSaveForm(state.Form)
			test.set(form)
			var answer struct {
				Error        string `json:"error"`
				ConfigErrors []struct {
					Key     string `json:"key"`
					Message string `json:"message"`
				} `json:"config_errors"`
			}
			rec := request(t, s, http.MethodPut, "/api/config/plugins/test",
				pluginSave{Hash: state.Hash, Form: form}, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body)
			}
			decodeJSON(t, rec, &answer)
			found := false
			for _, e := range answer.ConfigErrors {
				if e.Key == test.key && strings.Contains(e.Message, test.text) {
					found = true
				}
			}
			if !found {
				t.Fatalf("config_errors = %+v, want key %q with %q", answer.ConfigErrors, test.key, test.text)
			}
		})
	}
	if got := mustReadFile(t, cfg.PluginConfigPath("test")); got != old {
		t.Fatalf("a rejected save changed the file:\n%s", got)
	}
	if got := historyCount(t, cfg, historyPlugins, "test"); got != historyBefore {
		t.Fatalf("a rejected save wrote %d history versions", got-historyBefore)
	}
}

// TestPluginConfigFormValidationKeepsDraft checks the HTML path: a rejected
// save shows the fields and the keyed error, drops a typed secret and writes
// nothing.
func TestPluginConfigFormValidationKeepsDraft(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	s, cfg := pluginConfigServer(t, testPluginYAML)
	old := mustReadFile(t, cfg.PluginConfigPath("test"))
	page := htmlRequest(t, s, "/ui/config/plugins/test")
	hash := hashFromPage(t, page.Body.String())
	rec := formRequest(t, s, http.MethodPost, "/ui/config/plugins/test", url.Values{
		"hash":            {hash},
		"structured":      {"1"},
		"version":         {""},
		"timeout":         {"30s"},
		"env":             {"PAPERBOY_TEST_PLUGIN=1\n"},
		"config.secret":   {"newsecret"},
		"config.email":    {"user@example.com"},
		"config.ratio":    {"2"},
		"config.password": {""},
		"config.modes":    {"a"},
		"config.cards":    {"- one"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{"required when email is set", "must be within 0..1", `value="user@example.com"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("the page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "newsecret") {
		t.Fatal("the failed page echoed the typed secret")
	}
	if strings.Contains(body, "'- one'") {
		t.Fatalf("the draft quoted the list field as a string:\n%s", body)
	}
	if got := mustReadFile(t, cfg.PluginConfigPath("test")); got != old {
		t.Fatalf("the rejected form changed the file:\n%s", got)
	}
	if got := historyCount(t, cfg, historyPlugins, "test"); got != 0 {
		t.Fatalf("the rejected form wrote %d history versions", got)
	}
	// A corrected submit from the draft saves the list as a YAML sequence.
	rec = formRequest(t, s, http.MethodPost, "/ui/config/plugins/test", url.Values{
		"hash":            {hash},
		"structured":      {"1"},
		"timeout":         {"30s"},
		"env":             {"PAPERBOY_TEST_PLUGIN=1\n"},
		"config.secret":   {""},
		"config.email":    {"user@example.com"},
		"config.password": {"pw"},
		"config.ratio":    {"0.5"},
		"config.modes":    {"a"},
		"config.cards":    {"- one\n- two\n"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("corrected submit: %d %s", rec.Code, rec.Body)
	}
	written := mustReadFile(t, cfg.PluginConfigPath("test"))
	if !strings.Contains(written, "cards:\n") || !strings.Contains(written, "- one\n") || !strings.Contains(written, "- two\n") {
		t.Fatalf("the list was not saved as a sequence:\n%s", written)
	}
}

// TestPluginConfigValidationWorksWithBrokenSavedConfig checks validate_config
// runs in a fresh process without configure, so the editor can validate a
// candidate while the stored config breaks configure (ADR 0267).
func TestPluginConfigValidationWorksWithBrokenSavedConfig(t *testing.T) {
	broken := `env:
  PAPERBOY_TEST_PLUGIN: "1"
config:
  secret: wrong
`
	s, cfg := pluginConfigServer(t, broken)
	old := mustReadFile(t, cfg.PluginConfigPath("test"))
	page := htmlRequest(t, s, "/ui/config/plugins/test")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `name="config"`) {
		t.Fatalf("a broken config keeps the generic YAML form: %d %s", page.Code, page.Body)
	}
	hash := hashFromPage(t, page.Body.String())
	rec := formRequest(t, s, http.MethodPost, "/ui/config/plugins/test", url.Values{
		"hash":   {hash},
		"env":    {"PAPERBOY_TEST_PLUGIN=1\n"},
		"config": {"secret: wrong\nemail: user@example.com\n"},
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "required when email is set") {
		t.Fatalf("invalid candidate: %d %s", rec.Code, rec.Body)
	}
	if got := mustReadFile(t, cfg.PluginConfigPath("test")); got != old {
		t.Fatalf("a rejected raw save changed the file:\n%s", got)
	}
	rec = formRequest(t, s, http.MethodPost, "/ui/config/plugins/test", url.Values{
		"hash":   {hash},
		"env":    {"PAPERBOY_TEST_PLUGIN=1\n"},
		"config": {"secret: s3cret\nemail: user@example.com\npassword: pw\n"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("valid candidate: %d %s", rec.Code, rec.Body)
	}
	if got := mustReadFile(t, cfg.PluginConfigPath("test")); !strings.Contains(got, "password: pw") {
		t.Fatalf("the valid raw config was not saved:\n%s", got)
	}
}

// TestPluginConfigVariableReferences checks an unchanged structured save keeps
// a pure ${VAR} reference in a duration or enum field. Static validation runs
// on the expanded candidate (ADR 0184, 0266).
func TestPluginConfigVariableReferences(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	t.Setenv("PAPERBOY_TEST_INTERVAL", "7m")
	t.Setenv("PAPERBOY_TEST_MODE", "cards")
	yaml := `env:
  PAPERBOY_TEST_PLUGIN: "1"
config:
  secret: ${PAPERBOY_TEST_SECRET}
  interval: ${PAPERBOY_TEST_INTERVAL}
  mode: ${PAPERBOY_TEST_MODE}
`
	s, cfg := pluginConfigServer(t, yaml)
	var state pluginState
	rec := request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	if rec.Code != http.StatusOK || state.Form == nil || !state.Form.Structured {
		t.Fatalf("read: %d %s state %+v", rec.Code, rec.Body, state.Form)
	}
	if state.Form.Fields["interval"] != "${PAPERBOY_TEST_INTERVAL}" || state.Form.Fields["mode"] != "${PAPERBOY_TEST_MODE}" {
		t.Fatalf("fields = %+v", state.Form.Fields)
	}
	page := htmlRequest(t, s, "/ui/config/plugins/test")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `value="${PAPERBOY_TEST_INTERVAL}"`) ||
		!strings.Contains(page.Body.String(), `value="${PAPERBOY_TEST_MODE}"`) {
		t.Fatalf("the page loses a reference: %d %s", page.Code, page.Body)
	}
	form := pluginSaveForm(state.Form)
	rec = request(t, s, http.MethodPut, "/api/config/plugins/test",
		pluginSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("unchanged save: %d %s", rec.Code, rec.Body)
	}
	written := mustReadFile(t, cfg.PluginConfigPath("test"))
	for _, want := range []string{"interval: ${PAPERBOY_TEST_INTERVAL}", "mode: ${PAPERBOY_TEST_MODE}"} {
		if !strings.Contains(written, want) {
			t.Fatalf("raw reference %q was not kept:\n%s", want, written)
		}
	}
}

// TestPluginConfigListHidesConfigSecrets checks the list endpoint never
// returns a raw config block with a literal secret (ADR 0267).
func TestPluginConfigListHidesConfigSecrets(t *testing.T) {
	yaml := `env:
  PAPERBOY_TEST_PLUGIN: "1"
config:
  secret: s3cret
  email: user@example.com
`
	s, _ := pluginConfigServer(t, yaml)
	rec := request(t, s, http.MethodGet, "/api/config/plugins", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatalf("the plugin list returns a literal secret:\n%s", rec.Body)
	}
	var state pluginState
	rec = request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatalf("detail returns a literal secret: %d %s", rec.Code, rec.Body)
	}
}

// TestPluginConfigOlderPluginUsesStaticChecks checks that a protocol 16 plugin
// without validate_config keeps the editor form and saves with static checks
// (ADR 0267).
func TestPluginConfigOlderPluginUsesStaticChecks(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	yaml := strings.Replace(testPluginYAML, `PAPERBOY_TEST_PLUGIN: "1"`, `PAPERBOY_TEST_PLUGIN: old`, 1)
	s, cfg := pluginConfigServer(t, yaml)
	var state pluginState
	rec := request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	if rec.Code != http.StatusOK || state.Form == nil || !state.Form.Structured {
		t.Fatalf("older plugin form: %d %s %+v", rec.Code, rec.Body, state.Form)
	}
	form := pluginSaveForm(state.Form)
	form.Fields["email"] = "user@example.com"
	rec = request(t, s, http.MethodPut, "/api/config/plugins/test",
		pluginSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("older plugin save: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(mustReadFile(t, cfg.PluginConfigPath("test")), "email: user@example.com") {
		t.Fatal("the older plugin save did not write the email")
	}
}

// TestPluginConfigFormFallbackForMissingProgram checks a plugin file without a
// program keeps the raw YAML block and can be saved (ADR 0197, 0266).
func TestPluginConfigFormFallbackForMissingProgram(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/noprogram.yaml": "timeout: 10s\nconfig:\n  key: value\n",
	})
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/noprogram", nil, &state)
	if state.Form == nil || state.Form.Structured || !strings.Contains(state.Form.Config, "key: value") {
		t.Fatalf("missing program form: %+v", state.Form)
	}
	page := htmlRequest(t, s, "/ui/config/plugins/noprogram")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "key: value") {
		t.Fatalf("missing program page: %d %s", page.Code, page.Body)
	}
}

func TestPluginConfigUndeclaredKeyRejectsSave(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	s, cfg := pluginConfigServer(t, testPluginYAMLWithExtra)
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	form := pluginSaveForm(state.Form)
	var answer configValidationAnswer
	rec := request(t, s, http.MethodPut, "/api/config/plugins/test",
		pluginSave{Hash: state.Hash, Form: form}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	decodeJSON(t, rec, &answer)
	if len(answer.ConfigErrors) != 1 || answer.ConfigErrors[0].Key != "extra" {
		t.Fatalf("config_errors = %+v", answer.ConfigErrors)
	}
	if _, err := os.Stat(cfg.PluginConfigPath("test")); err != nil {
		t.Fatal(err)
	}
}

const structuredPluginYAML = `env:
  PAPERBOY_TEST_PLUGIN: "1"
config:
  # keep this comment
  secret: ${PAPERBOY_TEST_SECRET}
  entries:
    - "https://example.com/feed"
    - name: local
      url: "https://example.com/rss"
  groups:
    anna:
      items: [a, b]
      enabled: false
`

// TestSortedArgKeysUsesOrder checks the form order: explicit Order values come
// first in ascending order, then the other keys alphabetically (ADR 0269).
func TestSortedArgKeysUsesOrder(t *testing.T) {
	args := map[string]plugin.Arg{
		"z":        {},
		"password": {Order: 2},
		"user":     {Order: 1},
		"a":        {},
	}
	got := sortedArgKeys(args)
	want := []string{"user", "password", "a", "z"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

// TestPluginConfigStructuredEditor serves the schema and initial values of
// list, map and object fields, and the script that edits them (ADR 0269).
func TestPluginConfigStructuredEditor(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	s, _ := pluginConfigServer(t, structuredPluginYAML)
	var state pluginState
	rec := request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	if rec.Code != http.StatusOK || state.Form == nil || !state.Form.Structured {
		t.Fatalf("read: %d %s form %+v", rec.Code, rec.Body, state.Form)
	}
	entries, ok := state.Form.Fields["entries"].([]any)
	if !ok || len(entries) != 2 {
		t.Fatalf("entries = %#v", state.Form.Fields["entries"])
	}
	groups, ok := state.Form.Fields["groups"].(map[string]any)
	if !ok || groups["anna"] == nil {
		t.Fatalf("groups = %#v", state.Form.Fields["groups"])
	}
	page := htmlRequest(t, s, "/ui/config/plugins/test")
	body := page.Body.String()
	for _, want := range []string{
		`<script src="/ui/config-value.js" defer></script>`,
		`<symbol id="i-trash"`,
		`data-schema=`,
		`data-value=`,
		`name="config.entries"`,
		`name="config.groups"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "secret") && strings.Contains(body, `data-value="secret`) {
		t.Fatal("a secret appears in a structured value")
	}
	script := request(t, s, http.MethodGet, "/ui/config-value.js", nil, nil)
	if script.Code != http.StatusOK || !strings.Contains(script.Body.String(), "pbConfigValue") {
		t.Fatalf("config-value.js: %d %s", script.Code, script.Body)
	}
}

// TestPluginConfigStructuredSave checks a JSON value from the structured
// editor saves as YAML and a nested schema violation names the config key.
func TestPluginConfigStructuredSave(t *testing.T) {
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	s, cfg := pluginConfigServer(t, structuredPluginYAML)
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/test", nil, &state)
	form := pluginSaveForm(state.Form)
	form.Fields["entries"] = []any{"https://example.com/feed", map[string]any{"name": "delta", "url": "https://example.com/other"}}
	form.Fields["groups"] = map[string]any{"anna": map[string]any{"items": []any{"a", "b", "c"}, "enabled": false}}
	rec := request(t, s, http.MethodPut, "/api/config/plugins/test",
		pluginSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	written := mustReadFile(t, cfg.PluginConfigPath("test"))
	for _, want := range []string{
		"# keep this comment", "entries:", "name: delta", "https://example.com/other",
		"groups:", "anna:", "items:", "- c", "enabled: false",
	} {
		if !strings.Contains(written, want) {
			t.Fatalf("written file lacks %q:\n%s", want, written)
		}
	}

	// The HTML path posts the same value as the JSON text the script writes.
	page := htmlRequest(t, s, "/ui/config/plugins/test")
	hash := hashFromPage(t, page.Body.String())
	rec = formRequest(t, s, http.MethodPost, "/ui/config/plugins/test", url.Values{
		"hash":           {hash},
		"structured":     {"1"},
		"version":        {""},
		"timeout":        {"30s"},
		"env":            {"PAPERBOY_TEST_PLUGIN=1\n"},
		"config.secret":  {""},
		"config.entries": {`[{"name":"x"}]`},
		"config.groups":  {`{"anna":{"items":["a","b"],"enabled":false}}`},
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "url: is required") {
		t.Fatalf("nested invalid save: %d %s", rec.Code, rec.Body)
	}
	rec = formRequest(t, s, http.MethodPost, "/ui/config/plugins/test", url.Values{
		"hash":           {hash},
		"structured":     {"1"},
		"version":        {""},
		"timeout":        {"30s"},
		"env":            {"PAPERBOY_TEST_PLUGIN=1\n"},
		"config.secret":  {""},
		"config.entries": {`[{"name":"local","url":"https://example.com/rss"}]`},
		"config.groups":  {`{"ben":{"items":["x"],"enabled":true}}`},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("structured HTML save: %d %s", rec.Code, rec.Body)
	}
	written = mustReadFile(t, cfg.PluginConfigPath("test"))
	if !strings.Contains(written, "ben:") || !strings.Contains(written, "- x") {
		t.Fatalf("the JSON map did not save as YAML:\n%s", written)
	}
}
