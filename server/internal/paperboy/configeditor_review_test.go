package paperboy

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// pageHashPattern reads the hidden hash field of an editor form, so a test
// posts exactly what the page hands the operator.
var pageHashPattern = regexp.MustCompile(`name="hash" value="([^"]*)"`)

func hashFromPage(t *testing.T, body string) string {
	t.Helper()
	m := pageHashPattern.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the page has no hash field")
	}
	return m[1]
}

// titlelineOf returns the title line of a page, so a test can check the
// breadcrumb without the rail.
func titlelineOf(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `<nav class="titleline"`)
	if start < 0 {
		t.Fatalf("the page has no title line")
	}
	end := strings.Index(body[start:], "</nav>")
	if end < 0 {
		t.Fatalf("the title line is not closed")
	}
	return body[start : start+end]
}

// TestCreateThroughTheHTMLForm is the UI path of a missing manifest and of a
// new plugin file: GET the page, take its hash and post the form. A missing
// file reports no hash, so the form creates it (ADR 0066, 0184).
func TestCreateThroughTheHTMLForm(t *testing.T) {
	t.Run("missing manifest", func(t *testing.T) {
		s := configEditorServer(t, baseManifest, nil)
		cfg := s.config()
		if err := os.Remove(cfg.ManifestPath()); err != nil {
			t.Fatal(err)
		}
		page := htmlRequest(t, s, "/ui/config")
		if page.Code != http.StatusOK {
			t.Fatalf("page: %d %s", page.Code, page.Body)
		}
		if !strings.Contains(page.Body.String(), `name="create" value="1"`) {
			t.Fatalf("the create page does not mark itself as a create")
		}
		hash := hashFromPage(t, page.Body.String())
		if hash != "" {
			t.Fatalf("a missing manifest must not carry a hash: %q", hash)
		}
		var state manifestState
		request(t, s, http.MethodGet, "/api/config", nil, &state)
		if state.Hash != "" || !state.Missing {
			t.Fatalf("state of a missing manifest: hash %q, missing %v", state.Hash, state.Missing)
		}
		rec := formRequest(t, s, http.MethodPost, "/ui/config", url.Values{
			"hash": {hash}, "create": {"1"}, "language": {"en"}, "timezone": {"Europe/Berlin"},
			"refresh": {"5m"}, "firmware_update": {"auto"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("form create: %d %s", rec.Code, rec.Body)
		}
		written := mustReadFile(t, cfg.ManifestPath())
		for _, want := range []string{"format: 6", "language: en", "timezone: Europe/Berlin"} {
			if !strings.Contains(written, want) {
				t.Fatalf("the form did not create the manifest (%q):\n%s", want, written)
			}
		}
	})

	t.Run("new plugin file", func(t *testing.T) {
		s := configEditorServer(t, baseManifest, nil)
		cfg := s.config()
		writePluginProgram(t, filepath.Join(cfg.PluginsDir, "demo"))
		page := htmlRequest(t, s, "/ui/config/plugins/demo?new=1")
		if page.Code != http.StatusOK {
			t.Fatalf("page: %d %s", page.Code, page.Body)
		}
		if !strings.Contains(page.Body.String(), `name="create" value="1"`) {
			t.Fatalf("the create page does not mark itself as a create")
		}
		hash := hashFromPage(t, page.Body.String())
		if hash != "" {
			t.Fatalf("a new plugin file must not carry a hash: %q", hash)
		}
		var state pluginState
		request(t, s, http.MethodGet, "/api/config/plugins/demo", nil, &state)
		if state.Hash != "" || !state.Missing {
			t.Fatalf("state of a new plugin file: hash %q, missing %v", state.Hash, state.Missing)
		}
		rec := formRequest(t, s, http.MethodPost, "/ui/config/plugins/demo", url.Values{
			"hash": {hash}, "create": {"1"}, "version": {""}, "timeout": {"45s"},
			"env": {"A=1\n"}, "config": {"key: value\n"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("form create: %d %s", rec.Code, rec.Body)
		}
		written := mustReadFile(t, cfg.PluginConfigPath("demo"))
		for _, want := range []string{"timeout: 45s", "A: \"1\"", "key: value"} {
			if !strings.Contains(written, want) {
				t.Fatalf("the form did not create the file (%q):\n%s", want, written)
			}
		}
	})
}

// TestCreateAnEmptyPluginFileThroughTheForm creates the file even when every
// field is empty: an empty file loads the plugin with its default config.
func TestCreateAnEmptyPluginFileThroughTheForm(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	writePluginProgram(t, filepath.Join(cfg.PluginsDir, "empty"))
	page := htmlRequest(t, s, "/ui/config/plugins/empty?new=1")
	hash := hashFromPage(t, page.Body.String())
	rec := formRequest(t, s, http.MethodPost, "/ui/config/plugins/empty",
		url.Values{"hash": {hash}, "create": {"1"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("empty create: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(cfg.PluginConfigPath("empty")); err != nil {
		t.Fatalf("the empty plugin file was not created: %v", err)
	}
}

// TestAFileThatAppearedDuringCreateIsNotOverwritten covers the stale create
// page: the file exists when the form arrives, so the save answers 409 and
// leaves it alone (ADR 0066, 0184).
func TestAFileThatAppearedDuringCreateIsNotOverwritten(t *testing.T) {
	t.Run("plugin", func(t *testing.T) {
		s := configEditorServer(t, baseManifest, nil)
		cfg := s.config()
		writePluginProgram(t, filepath.Join(cfg.PluginsDir, "race"))
		page := htmlRequest(t, s, "/ui/config/plugins/race?new=1")
		hash := hashFromPage(t, page.Body.String())
		// Another tab writes the file between the GET and the POST.
		raced := "timeout: 30s\nenv:\n  A: \"1\"\nconfig:\n  key: value\n"
		writePageFile(t, cfg.PluginConfigPath("race"), raced)
		rec := formRequest(t, s, http.MethodPost, "/ui/config/plugins/race", url.Values{
			"hash": {hash}, "create": {"1"}, "timeout": {"10s"}})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "appeared on disk") {
			t.Fatalf("stale create: %d %s", rec.Code, rec.Body)
		}
		if got := mustReadFile(t, cfg.PluginConfigPath("race")); got != raced {
			t.Fatalf("the stale create overwrote the file:\n%s", got)
		}
		// The API has the same rule.
		empty := &pluginForm{}
		rec = request(t, s, http.MethodPut, "/api/config/plugins/race",
			pluginSave{Create: true, Form: empty}, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("API stale create: %d %s", rec.Code, rec.Body)
		}
		if got := mustReadFile(t, cfg.PluginConfigPath("race")); got != raced {
			t.Fatalf("the API create overwrote the file:\n%s", got)
		}
	})

	t.Run("manifest", func(t *testing.T) {
		s := configEditorServer(t, baseManifest, nil)
		cfg := s.config()
		if err := os.Remove(cfg.ManifestPath()); err != nil {
			t.Fatal(err)
		}
		page := htmlRequest(t, s, "/ui/config")
		hash := hashFromPage(t, page.Body.String())
		raced := "format: 6\nlanguage: en\n"
		writePageFile(t, cfg.ManifestPath(), raced)
		rec := formRequest(t, s, http.MethodPost, "/ui/config", url.Values{
			"hash": {hash}, "create": {"1"}, "language": {"de"}, "timezone": {"Europe/Berlin"},
			"refresh": {"5m"}, "firmware_update": {"auto"},
		})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "appeared on disk") {
			t.Fatalf("stale create: %d %s", rec.Code, rec.Body)
		}
		if got := mustReadFile(t, cfg.ManifestPath()); got != raced {
			t.Fatalf("the stale create overwrote the manifest:\n%s", got)
		}
	})
}

// TestPluginListShowsAnInvalidFileName lists a file whose name breaks the whole
// load, so the operator can see it (ADR 0184).
func TestPluginListShowsAnInvalidFileName(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	writePageFile(t, filepath.Join(s.config().PluginConfigDir, "Bad_Name.yaml"), "timeout: 10s\n")
	page := htmlRequest(t, s, "/ui/config/plugins")
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, "Bad_Name") || !strings.Contains(body, "only a-z, 0-9 and -") {
		t.Fatalf("the list hides the broken name: %d\n%s", page.Code, body)
	}
}

// TestPluginFileNamedNew keeps a plugin called "new" reachable: the create form
// is a query, so no literal route shadows the editor (ADR 0184).
func TestPluginFileNamedNew(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{"plugins/new.yaml": "timeout: 10s\n"})
	page := htmlRequest(t, s, "/ui/config/plugins/new")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `action="/ui/config/plugins/new"`) {
		t.Fatalf("a plugin named new does not open: %d %s", page.Code, page.Body)
	}
	rec := htmlRequest(t, s, "/ui/config/plugins?name=demo")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/ui/config/plugins/demo?new=1" {
		t.Fatalf("the create form: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

// TestInvalidManifestWarnsBeforeASave shows the loader's hint on the page and
// refuses an unchanged form save of an invalid file (ADR 0184).
func TestInvalidManifestWarnsBeforeASave(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	invalid := "format: 6\nlanguage: fr\n"
	writePageFile(t, cfg.ManifestPath(), invalid)
	page := htmlRequest(t, s, "/ui/config")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "This file does not load") ||
		!strings.Contains(page.Body.String(), "language") {
		t.Fatalf("the page hides the invalid value: %d\n%s", page.Code, page.Body)
	}
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	if state.Form == nil || state.Form.Language != "fr" {
		t.Fatalf("state: %+v", state.Form)
	}
	rec := request(t, s, http.MethodPut, "/api/config",
		manifestSave{Hash: state.Hash, Form: manifestSaveForm(state.Form)}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "language") {
		t.Fatalf("an unchanged save of an invalid file: %d %s", rec.Code, rec.Body)
	}
	if mustReadFile(t, cfg.ManifestPath()) != invalid {
		t.Fatal("a refused save changed the invalid file")
	}
}

// TestFailedManifestSaveKeepsTheSectionAndDraft re-renders a failed save with
// the manifest section and the submitted fields.
func TestFailedManifestSaveKeepsTheSectionAndDraft(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	hash := readHash(t, s)
	rec := formRequest(t, s, http.MethodPost, "/ui/config", url.Values{
		"hash": {hash}, "language": {"de"}, "timezone": {"Nowhere/Invalid"},
		"refresh": {"5m"}, "firmware_update": {"auto"}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad form save: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	if label, active := railEntry(body, "/ui/config"); !active || label != "Manifest" {
		t.Fatalf("the failed manifest save highlights another section:\n%s", body)
	}
	if strings.Contains(body, `<a href="/ui/config/plugins" class="active"`) {
		t.Fatalf("the failed manifest save highlights Plugins:\n%s", body)
	}
	if !strings.Contains(body, `value="Nowhere/Invalid"`) {
		t.Fatalf("the failed save lost the timezone draft:\n%s", body)
	}
}

// TestBareDownloadSectionIsEnabled mirrors the loader: a bare "download:" is
// the opt-in with every default, so the form shows it enabled and can turn it
// off (ADR 0060).
func TestBareDownloadSectionIsEnabled(t *testing.T) {
	s := configEditorServer(t, "format: 6\nlanguage: de\ndownload:\n", nil)
	cfg := s.config()
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	if state.Form == nil || state.Form.Download == nil {
		t.Fatalf("a bare download section reads as disabled: %+v", state.Form)
	}
	form := manifestSaveForm(state.Form)
	if rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, &state); rec.Code != http.StatusOK {
		t.Fatalf("save on: %d %s", rec.Code, rec.Body)
	}
	if !hasKey([]byte(mustReadFile(t, cfg.ManifestPath())), "download") {
		t.Fatal("the enabled section was dropped")
	}
	form.Download = nil
	if rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, &state); rec.Code != http.StatusOK {
		t.Fatalf("save off: %d %s", rec.Code, rec.Body)
	}
	if hasKey([]byte(mustReadFile(t, cfg.ManifestPath())), "download") {
		t.Fatal("the disabled section stayed")
	}
}

// TestPluginWriteOnAReadOnlyTree answers 403 for a save, never 500 (ADR 0184).
func TestPluginWriteOnAReadOnlyTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no directory write permission bit")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores the permission of the directory")
	}
	s := configEditorServer(t, baseManifest, map[string]string{"plugins/weather.yaml": "timeout: 10s\n"})
	cfg := s.config()
	if err := os.Chmod(cfg.PluginConfigDir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(cfg.PluginConfigDir, 0o755)

	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/weather", nil, &state)
	if !state.ReadOnly {
		t.Fatal("the plugin directory reads as writable")
	}
	rec := request(t, s, http.MethodPut, "/api/config/plugins/weather",
		pluginSave{Hash: state.Hash, Form: pluginSaveForm(state.Form)}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
}

// TestIdenticalFormSaveKeepsNoVersion checks the dedupe on the form path.
func TestIdenticalFormSaveKeepsNoVersion(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	rec := request(t, s, http.MethodPut, "/api/config",
		manifestSave{Hash: state.Hash, Form: manifestSaveForm(state.Form)}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if got := historyCount(t, cfg, historyConfig, manifestHistoryLabel); got != 0 {
		t.Fatalf("an unchanged save kept %d versions", got)
	}
}

// TestPluginVersionsHelper lists the downloaded programs of one plugin, newest
// first, without the unversioned program.
func TestPluginVersionsHelper(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"calendar", "calendar-v1.0.0", "calendar-v2.0.0", "calendar-v2.0.0-rc.1",
		"calendar-v2.0.0.exe", "other-v3.0.0",
	} {
		writePageFile(t, filepath.Join(dir, name), "program")
	}
	got := pluginVersions(dir, "calendar")
	want := []string{"v2.0.0", "v2.0.0-rc.1", "v1.0.0"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("versions: %v, want %v", got, want)
	}
	names := pluginProgramNames(dir)
	if strings.Join(names, ",") != "calendar,other" {
		t.Fatalf("program names: %v", names)
	}
}

// TestPluginVersionSelect offers the downloaded programs and keeps a stored pin
// that no file offers (ADR 0184).
func TestPluginVersionSelect(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/calendar.yaml": "version: v9.9.9\n",
		"plugins/other.yaml":    "",
	})
	l := layoutOf(s.config().Dir)
	for _, name := range []string{"calendar-v1.0.0", "calendar-v2.0.0", "other-v1.0.0", "other-v2.0.0"} {
		writePluginProgram(t, filepath.Join(l.PluginsDir, name))
	}

	page := htmlRequest(t, s, "/ui/config/plugins/calendar")
	body := page.Body.String()
	for _, want := range []string{
		`<select name="version">`,
		`<option value="v2.0.0">v2.0.0</option>`,
		`<option value="v1.0.0">v1.0.0</option>`,
		`<option value="v9.9.9" selected>v9.9.9 (not available)</option>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the version select lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `<option value="" selected>highest available</option>`) {
		t.Fatalf("the empty option is selected next to a pin:\n%s", body)
	}
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/calendar", nil, &state)
	if strings.Join(state.Versions, ",") != "v2.0.0,v1.0.0" {
		t.Fatalf("the API versions: %v", state.Versions)
	}

	// Without a pin, the highest program is the default.
	page = htmlRequest(t, s, "/ui/config/plugins/other")
	if !strings.Contains(page.Body.String(), `<option value="" selected>highest available</option>`) {
		t.Fatalf("the highest program is not the default:\n%s", page.Body)
	}
}

// TestAvailablePluginPrograms offers only plugins without a config file, and
// always keeps the free name field (ADR 0184, 0197).
func TestAvailablePluginPrograms(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/configured.yaml": "timeout: 5s\n",
	})
	l := layoutOf(s.config().Dir)
	writePluginProgram(t, filepath.Join(l.PluginsDir, "demo-v1.0.0"))
	writePluginProgram(t, filepath.Join(l.PluginsDir, "fresh"))
	writePluginProgram(t, filepath.Join(l.PluginsDir, "configured"))
	// A file that is not executable is no program.
	writePageFile(t, filepath.Join(l.PluginsDir, "loose"), "program")

	page := htmlRequest(t, s, "/ui/config/plugins")
	body := page.Body.String()
	if !strings.Contains(body, `data-dialog="new-plugin"`) {
		t.Fatalf("the title bar has no New plugin button")
	}
	for _, want := range []string{
		`<option value="demo">demo</option>`,
		`<option value="fresh">fresh</option>`,
		`<input name="name"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the dialog lacks %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"<option value=\"configured\"", "<option value=\"loose\"", "<option value=\"paperboy\""} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("the dialog offers %q:\n%s", unwanted, body)
		}
	}

	// Only a configured program is left: the free name field still creates a
	// file, so the dialog keeps its Create button.
	only := configEditorServer(t, baseManifest, map[string]string{"plugins/only.yaml": "timeout: 5s\n"})
	onlyLayout := layoutOf(only.config().Dir)
	writePluginProgram(t, filepath.Join(onlyLayout.PluginsDir, "only"))
	page = htmlRequest(t, only, "/ui/config/plugins")
	body = page.Body.String()
	if !strings.Contains(body, `<input name="name"`) {
		t.Fatalf("the dialog has no free name field:\n%s", body)
	}
	if strings.Contains(body, `type="submit" disabled>Create</button>`) {
		t.Fatalf("the Create button is disabled without a program:\n%s", body)
	}
}

// TestNewPluginOffersTheReleasePlugins lists the plugins of the release zip the
// plugin train read last, without a program and without a download (ADR 0197).
func TestNewPluginOffersTheReleasePlugins(t *testing.T) {
	s := configEditorServer(t, baseManifest+"download:\n  source: https://example.invalid\n", map[string]string{
		"plugins/configured.yaml": "timeout: 5s\n",
	})
	cfg := s.config()
	tag := "plugins-2026.12.01"
	s.download.usedBundle(trainPlugins, tag)
	// weather is also on disk, so the local entry wins and carries no release
	// label; "My Plugin" is not a valid name and stays out.
	writePluginProgram(t, filepath.Join(cfg.PluginsDir, "weather-v9.9.9"))
	writePageFile(t, filepath.Join(cfg.ReleasesDir, string(trainPlugins), "cache.json"),
		`{"plugin_zips": {"`+tag+`": ["plugins/vicare-v1.2.3", "plugins/weather-v2.0.0", "plugins/My Plugin-v1.0.0", "plugins/configured-v1.0.0"]}}`)

	body := htmlRequest(t, s, "/ui/config/plugins").Body.String()
	for _, want := range []string{
		`<option value="vicare">vicare · release v1.2.3</option>`,
		`<option value="weather">weather</option>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the dialog lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "weather · release") {
		t.Fatalf("the dialog repeats a local program from the release:\n%s", body)
	}
	if strings.Contains(body, `<option value="configured"`) {
		t.Fatalf("the dialog offers a configured plugin:\n%s", body)
	}
	if strings.Contains(body, `value="My Plugin"`) {
		t.Fatalf("the dialog offers an invalid zip entry:\n%s", body)
	}

	// Without a download section or a known bundle the list stays local.
	local := configEditorServer(t, baseManifest, nil)
	if names := local.availablePluginNames(local.config(), nil); len(names) != 0 {
		t.Fatalf("the names of another instance: %+v", names)
	}
	// A manifest that lost its download section keeps no train names, even
	// when the train status still names a bundle.
	without := *cfg
	without.Download = nil
	names := s.availablePluginNames(&without, nil)
	if len(names) != 1 || names[0].Value != "weather" {
		t.Fatalf("the names without a download section: %+v", names)
	}
}

// TestNewPluginDialogRoutesTheName sends the selection and the free text to the
// editor of the new file (ADR 0197).
func TestNewPluginDialogRoutesTheName(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	for _, test := range []struct{ query, want string }{
		{"pick=demo", "demo"},
		{"name=my-plugin", "my-plugin"},
		{"pick=demo&name=my-plugin", "my-plugin"},
		{"name=%20demo%20", "demo"},
	} {
		rec := htmlRequest(t, s, "/ui/config/plugins?"+test.query)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/ui/config/plugins/"+test.want+"?new=1" {
			t.Fatalf("%s: %d %q", test.query, rec.Code, rec.Header().Get("Location"))
		}
	}

	// A name the loader rejects stays on the list with a hint and in the field.
	rec := htmlRequest(t, s, "/ui/config/plugins?name=My%20Plugin")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `only a-z, 0-9 and -`) ||
		!strings.Contains(rec.Body.String(), `value="My Plugin"`) {
		t.Fatalf("rejected name: %d %s", rec.Code, rec.Body)
	}
	// The selection is validated the same way.
	rec = htmlRequest(t, s, "/ui/config/plugins?pick=Bad_Name")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `only a-z, 0-9 and -`) {
		t.Fatalf("rejected selection: %d %s", rec.Code, rec.Body)
	}
	// The built-in name is reserved.
	rec = htmlRequest(t, s, "/ui/config/plugins?name=paperboy")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "reserved") {
		t.Fatalf("reserved name: %d %s", rec.Code, rec.Body)
	}
	// An empty dialog submit names no plugin.
	rec = htmlRequest(t, s, "/ui/config/plugins?pick=&name=")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "choose a plugin from the list") {
		t.Fatalf("empty submit: %d %s", rec.Code, rec.Body)
	}
}

// TestNavigationMarksOnePluginsEntry keeps the two plugin entries apart: the
// config pages mark *Plugins*, the release train marks *Plugin binaries*.
func TestNavigationMarksOnePluginsEntry(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	rail := railOf(t, htmlRequest(t, s, "/ui/config/plugins").Body.String())
	if strings.Count(rail, `aria-current="page"`) != 1 {
		t.Fatalf("the rail marks %d entries:\n%s", strings.Count(rail, `aria-current="page"`), rail)
	}
	if label, active := railEntry(rail, "/ui/config/plugins"); !active || label != "Plugins" {
		t.Fatalf("the config list does not mark Plugin config:\n%s", rail)
	}
	if strings.Contains(rail, `<a href="/ui/system/plugins" class="active"`) {
		t.Fatalf("the config list marks the release train too:\n%s", rail)
	}
	if !strings.Contains(rail, `href="/ui/system/plugins"`) || !strings.Contains(rail, ">Plugin binaries</a>") {
		t.Fatalf("the rail does not name the release train Plugin binaries:\n%s", rail)
	}

	rail = railOf(t, htmlRequest(t, s, "/ui/system/plugins").Body.String())
	if label, active := railEntry(rail, "/ui/system/plugins"); !active || label != "Plugin binaries" {
		t.Fatalf("the release train does not mark its own entry:\n%s", rail)
	}
	if strings.Contains(rail, `<a href="/ui/config/plugins" class="active"`) {
		t.Fatalf("the release train marks Plugin config:\n%s", rail)
	}
}

// TestPluginBreadcrumbsStartAtPlugins keeps the list and the editor under
// Plugins, not under Manifest (ADR 0184).
func TestPluginBreadcrumbsStartAtPlugins(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{"plugins/weather.yaml": "timeout: 10s\n"})
	list := titlelineOf(t, htmlRequest(t, s, "/ui/config/plugins").Body.String())
	if !strings.Contains(list, `<h1>Plugins</h1>`) || strings.Contains(list, "Manifest") {
		t.Fatalf("the list breadcrumb: %s", list)
	}
	editor := titlelineOf(t, htmlRequest(t, s, "/ui/config/plugins/weather").Body.String())
	if !strings.Contains(editor, `<a href="/ui/config/plugins">Plugins</a>`) || !strings.Contains(editor, `<h1>weather</h1>`) {
		t.Fatalf("the editor breadcrumb: %s", editor)
	}
	manifest := titlelineOf(t, htmlRequest(t, s, "/ui/config").Body.String())
	if !strings.Contains(manifest, `<h1>Manifest</h1>`) {
		t.Fatalf("the manifest breadcrumb: %s", manifest)
	}
}
