package paperboy

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// pageHashPattern reads the hidden hash field of an editor form, so a test
// posts exactly what the page hands the operator.
var pageHashPattern = regexp.MustCompile(`name="hash" value="([^"]*)"`)

// authPage and authFormRequest are htmlRequest and formRequest with the UI
// password of an instance that protects its UI.
func authPage(t *testing.T, s *Server, password, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.SetBasicAuth("paperboy", password)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func authFormRequest(t *testing.T, s *Server, password, method, path string, values url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("paperboy", password)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func hashFromPage(t *testing.T, body string) string {
	t.Helper()
	m := pageHashPattern.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the page has no hash field")
	}
	return m[1]
}

// TestCreateThroughTheHTMLForm is the UI path of a missing manifest and of a
// new plugin file: GET the page, take its hash and post the form. A missing file
// must carry no hash, or the save answers 409 (ADR 0066, 0184).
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
			"mode": {"yaml"}, "hash": {hash}, "create": {"1"},
			"yaml": {"format: 4\nlanguage: en\ntimezone: Europe/Berlin\n"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("raw create: %d %s", rec.Code, rec.Body)
		}
		written := mustReadFile(t, cfg.ManifestPath())
		if !strings.Contains(written, "language: en") || !strings.Contains(written, "format: 4") {
			t.Fatalf("the raw save did not create the manifest:\n%s", written)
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
			"mode": {"form"}, "hash": {hash}, "create": {"1"}, "version": {""}, "timeout": {"45s"},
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
		url.Values{"mode": {"form"}, "hash": {hash}, "create": {"1"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("empty create: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(cfg.PluginConfigPath("empty")); err != nil {
		t.Fatalf("the empty plugin file was not created: %v", err)
	}
}

// TestRawManifestRoundTripWithOneSecret posts back the redacted text of a
// manifest that has only one of the two secret sections. The absent section
// must not refuse the round trip (ADR 0184).
func TestRawManifestRoundTripWithOneSecret(t *testing.T) {
	cases := map[string]struct{ manifest, secret, password string }{
		"password only": {
			"format: 4\nlanguage: de\nui:\n  password: literal-secret\n",
			"literal-secret", "literal-secret",
		},
		"token only": {
			"format: 4\nlanguage: de\ndownload:\n  source: https://example.com\n  token: tok-literal\n",
			"tok-literal", "",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := configEditorServer(t, c.manifest, nil)
			cfg := s.config()
			var state manifestState
			if rec := authRequest(t, s, c.password, http.MethodGet, "/api/config", nil, &state); rec.Code != http.StatusOK {
				t.Fatalf("read: %d %s", rec.Code, rec.Body)
			}
			if !strings.Contains(state.YAML, storedSecretMarker) {
				t.Fatalf("the redacted text lacks the marker:\n%s", state.YAML)
			}
			if strings.Contains(state.YAML, c.secret) {
				t.Fatalf("the redacted text echoes the secret:\n%s", state.YAML)
			}
			if rec := authRequest(t, s, c.password, http.MethodPut, "/api/config",
				manifestSave{Hash: state.Hash, YAML: &state.YAML}, &state); rec.Code != http.StatusOK {
				t.Fatalf("raw round trip: %d %s", rec.Code, rec.Body)
			}
			if !strings.Contains(mustReadFile(t, cfg.ManifestPath()), c.secret) {
				t.Fatal("the round trip lost the stored secret")
			}

			// The same text through the HTML form, as the raw tab posts it.
			page := authPage(t, s, c.password, "/ui/config")
			hash := hashFromPage(t, page.Body.String())
			rec := authFormRequest(t, s, c.password, http.MethodPost, "/ui/config", url.Values{
				"mode": {"yaml"}, "hash": {hash}, "yaml": {state.YAML}})
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("raw form: %d %s", rec.Code, rec.Body)
			}
		})
	}
}

// TestFailedRestoreDoesNotEchoSecrets shows a manifest version read-only and
// then fails a restore: neither answer may contain a stored literal (ADR 0184).
func TestFailedRestoreDoesNotEchoSecrets(t *testing.T) {
	// The running manifest carries no secret, so the UI stays open; the version
	// does, and that is what the page must not echo.
	versionContent := "format: 4\nlanguage: de\nui:\n  password: literal-secret\n" +
		"download:\n  source: https://example.com\n  token: tok-literal\n"
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	if err := s.recordHistory(cfg, historyConfig, manifestHistoryLabel, []byte(versionContent), historySourceUI); err != nil {
		t.Fatal(err)
	}
	versions, err := historyVersions(cfg, historyConfig, manifestHistoryLabel, time.UTC)
	if err != nil || len(versions) == 0 {
		t.Fatalf("versions: %v", err)
	}
	page := htmlRequest(t, s, versions[0].URL)
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, storedSecretMarker) {
		t.Fatalf("the version page: %d\n%s", page.Code, body)
	}
	for _, secret := range []string{"literal-secret", "tok-literal"} {
		if strings.Contains(body, secret) {
			t.Fatalf("the version page echoes %q:\n%s", secret, body)
		}
	}

	// A stale hash refuses the restore; the answer still shows the version.
	rec := formRequest(t, s, http.MethodPost, "/ui/history/config/paperboy/restore",
		url.Values{"version": {versions[0].Stamp}, "hash": {fileHash([]byte("stale"))}})
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale restore: %d %s", rec.Code, rec.Body)
	}
	failed := rec.Body.String()
	for _, secret := range []string{"literal-secret", "tok-literal"} {
		if strings.Contains(failed, secret) {
			t.Fatalf("a failed restore echoes %q:\n%s", secret, failed)
		}
	}
	if !strings.Contains(failed, "changed on disk") {
		t.Fatalf("the failure is not named:\n%s", failed)
	}

	// A read-only config/ refuses the restore; that page shows no secret either.
	if os.Geteuid() != 0 {
		if err := os.Chmod(cfg.Config, 0o555); err != nil {
			t.Fatal(err)
		}
		rec = formRequest(t, s, http.MethodPost, "/ui/history/config/paperboy/restore",
			url.Values{"version": {versions[0].Stamp}, "hash": {fileHash([]byte(baseManifest))}})
		os.Chmod(cfg.Config, 0o755)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("read-only restore: %d %s", rec.Code, rec.Body)
		}
		readOnly := rec.Body.String()
		for _, secret := range []string{"literal-secret", "tok-literal"} {
			if strings.Contains(readOnly, secret) {
				t.Fatalf("the read-only page echoes %q:\n%s", secret, readOnly)
			}
		}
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
			"mode": {"form"}, "hash": {hash}, "create": {"1"}})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "appeared on disk") {
			t.Fatalf("stale create: %d %s", rec.Code, rec.Body)
		}
		if got := mustReadFile(t, cfg.PluginConfigPath("race")); got != raced {
			t.Fatalf("the stale create overwrote the file:\n%s", got)
		}
		// The API has the same rule.
		rec = request(t, s, http.MethodPut, "/api/config/plugins/race",
			pluginSave{Create: true, YAML: strPtr("")}, nil)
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
		raced := "format: 4\nlanguage: en\n"
		writePageFile(t, cfg.ManifestPath(), raced)
		rec := formRequest(t, s, http.MethodPost, "/ui/config", url.Values{
			"mode": {"yaml"}, "hash": {hash}, "create": {"1"},
			"yaml": {"format: 4\nlanguage: de\n"},
		})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "appeared on disk") {
			t.Fatalf("stale create: %d %s", rec.Code, rec.Body)
		}
		if got := mustReadFile(t, cfg.ManifestPath()); got != raced {
			t.Fatalf("the stale create overwrote the manifest:\n%s", got)
		}
	})
}

// TestInvalidManifestWarnsBeforeASave shows the loader's hint on the page and
// refuses an unchanged form save of an invalid file (ADR 0184).
func TestInvalidManifestWarnsBeforeASave(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	invalid := "format: 4\nlanguage: fr\n"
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
// the manifest section and the submitted text.
func TestFailedManifestSaveKeepsTheSectionAndDraft(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	hash := readHash(t, s)
	draft := "format: 4\n  language: de\n"
	rec := formRequest(t, s, http.MethodPost, "/ui/config", url.Values{
		"mode": {"yaml"}, "hash": {hash}, "yaml": {draft}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad raw save: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<a href="/ui/config" class="active" aria-current="page">Manifest</a>`) {
		t.Fatalf("the failed manifest save highlights another section:\n%s", body)
	}
	if strings.Contains(body, `<a href="/ui/config/plugins" class="active"`) {
		t.Fatalf("the failed manifest save highlights Plugin files:\n%s", body)
	}
	if !strings.Contains(body, "  language: de") {
		t.Fatalf("the failed save lost the draft:\n%s", body)
	}

	// A form field keeps the submitted value too.
	rec = formRequest(t, s, http.MethodPost, "/ui/config", url.Values{
		"mode": {"form"}, "hash": {hash}, "language": {"de"}, "timezone": {"Nowhere/Invalid"},
		"refresh": {"5m"}, "firmware_update": {"auto"}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad form save: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `value="Nowhere/Invalid"`) {
		t.Fatalf("the failed save lost the timezone draft:\n%s", rec.Body)
	}
}

// TestFailedRawSaveKeepsATypedSecret shows the submitted draft back, so a
// literal the operator typed survives the error (ADR 0184).
func TestFailedRawSaveKeepsATypedSecret(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	hash := readHash(t, s)
	draft := "format: 4\nui:\n  password: typed-secret\n  language: de\n"
	rec := formRequest(t, s, http.MethodPost, "/ui/config", url.Values{
		"mode": {"yaml"}, "hash": {hash}, "yaml": {draft}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad raw save: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "typed-secret") {
		t.Fatalf("the failed save lost the typed draft:\n%s", rec.Body)
	}
}

// TestDeletedManifestWithVersionsKeepsTheHistoryLink shows the versions of a
// missing manifest instead of "No versions yet" (ADR 0184).
func TestDeletedManifestWithVersionsKeepsTheHistoryLink(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	if err := s.recordHistory(cfg, historyConfig, manifestHistoryLabel,
		[]byte("format: 4\nlanguage: en\n"), historySourceUI); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cfg.ManifestPath()); err != nil {
		t.Fatal(err)
	}
	page := htmlRequest(t, s, "/ui/config")
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, `href="/ui/history/config/paperboy"`) {
		t.Fatalf("the page hides the versions: %d", page.Code)
	}
	if !strings.Contains(body, "1 version of this manifest") || !strings.Contains(body, "The file is gone") {
		t.Fatalf("the panel does not name the versions of the missing file:\n%s", body)
	}
	if strings.Contains(body, "No versions yet") {
		t.Fatalf("the page claims there are no versions:\n%s", body)
	}
}

// TestRestoreValidatesADeviceLikeTheLoader refuses a version that the loader
// would reject and still allows a device whose display type is missing
// (ADR 0079, 0184).
func TestRestoreValidatesADeviceLikeTheLoader(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"devices/flur.yaml": "display_type: small\nmac: \"AA:BB:CC:DD:EE:01\"\n",
	})
	cfg := s.config()
	current := mustReadFile(t, filepath.Join(cfg.DevicesDir, "flur.yaml"))
	for name, version := range map[string]string{
		"invalid MAC":      "display_type: small\nmac: \"NOT-A-MAC\"\n",
		"short refresh":    "display_type: small\nmac: \"AA:BB:CC:DD:EE:04\"\nrefresh: 500ms\n",
		"removed protocol": "protocol: trmnl\nmac: \"AA:BB:CC:DD:EE:04\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			if err := s.recordHistory(cfg, historyDevices, "flur", []byte(version), historySourceUI); err != nil {
				t.Fatal(err)
			}
			versions, _ := historyVersions(cfg, historyDevices, "flur", time.UTC)
			rec := request(t, s, http.MethodPost, "/api/history/devices/flur/restore",
				historyRestoreBody{Version: versions[0].Stamp, Hash: fileHash([]byte(current))}, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("invalid device: %d %s", rec.Code, rec.Body)
			}
			if got := mustReadFile(t, filepath.Join(cfg.DevicesDir, "flur.yaml")); got != current {
				t.Fatalf("a refused restore wrote %q", got)
			}
		})
	}

	// A missing display type is tolerated by the loader, so the restore passes.
	ghost := "display_type: ghost\nmac: \"AA:BB:CC:DD:EE:05\"\n"
	if err := s.recordHistory(cfg, historyDevices, "flur", []byte(ghost), historySourceUI); err != nil {
		t.Fatal(err)
	}
	versions, _ := historyVersions(cfg, historyDevices, "flur", time.UTC)
	rec := request(t, s, http.MethodPost, "/api/history/devices/flur/restore",
		historyRestoreBody{Version: versions[0].Stamp, Hash: fileHash([]byte(current))}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("a missing display type must stay allowed: %d %s", rec.Code, rec.Body)
	}
	if got := mustReadFile(t, filepath.Join(cfg.DevicesDir, "flur.yaml")); got != ghost {
		t.Fatalf("the tolerated device was not written: %q", got)
	}
}

// TestRestoreRefusesAVersionThatNoLongerLoads restores an old manifest with
// format 3 and keeps the file.
func TestRestoreRefusesAVersionThatNoLongerLoads(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	if err := s.recordHistory(cfg, historyConfig, manifestHistoryLabel,
		[]byte("format: 3\nlanguage: de\n"), historySourceUI); err != nil {
		t.Fatal(err)
	}
	versions, _ := historyVersions(cfg, historyConfig, manifestHistoryLabel, time.UTC)
	before := mustReadFile(t, cfg.ManifestPath())
	rec := request(t, s, http.MethodPost, "/api/history/config/paperboy/restore",
		historyRestoreBody{Version: versions[0].Stamp, Hash: fileHash([]byte(before))}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "format: 4") {
		t.Fatalf("format 3: %d %s", rec.Code, rec.Body)
	}
	if mustReadFile(t, cfg.ManifestPath()) != before {
		t.Fatal("a refused restore changed the manifest")
	}
}

// TestPluginWriteOnAReadOnlyTree answers 403 for a save and a restore, never
// 500 (ADR 0184).
func TestPluginWriteOnAReadOnlyTree(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the permission of the directory")
	}
	s := configEditorServer(t, baseManifest, map[string]string{"plugins/weather.yaml": "timeout: 10s\n"})
	cfg := s.config()
	if err := s.recordHistory(cfg, historyPlugins, "weather", []byte("timeout: 5s\n"), historySourceUI); err != nil {
		t.Fatal(err)
	}
	versions, _ := historyVersions(cfg, historyPlugins, "weather", time.UTC)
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
	rec = request(t, s, http.MethodPost, "/api/history/plugins/weather/restore",
		historyRestoreBody{Version: versions[0].Stamp, Hash: state.Hash}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
}

// TestIdenticalFormSaveKeepsNoVersion checks the dedupe on the form path, not
// only on the restore path.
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
	if rec := request(t, s, http.MethodPut, "/api/config",
		manifestSave{Hash: state.Hash, Form: manifestSaveForm(state.Form)}, &state); rec.Code != http.StatusOK {
		t.Fatalf("second save: %d %s", rec.Code, rec.Body)
	}
	if got := historyCount(t, cfg, historyConfig, manifestHistoryLabel); got != 0 {
		t.Fatalf("an unchanged save kept %d versions", got)
	}
}

// TestHistoryIncompleteVersion lists a version whose content file is gone as
// incomplete; it cannot be opened.
func TestHistoryIncompleteVersion(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	if err := s.recordHistory(cfg, historyConfig, manifestHistoryLabel,
		[]byte("format: 4\nlanguage: en\n"), historySourceUI); err != nil {
		t.Fatal(err)
	}
	versions, _ := historyVersions(cfg, historyConfig, manifestHistoryLabel, time.UTC)
	if err := os.Remove(filepath.Join(historyDir(cfg, historyConfig, manifestHistoryLabel), versions[0].Stamp+".yaml")); err != nil {
		t.Fatal(err)
	}
	versions, _ = historyVersions(cfg, historyConfig, manifestHistoryLabel, time.UTC)
	if len(versions) != 1 || versions[0].Available {
		t.Fatalf("versions: %+v", versions)
	}
	page := htmlRequest(t, s, "/ui/history/config/paperboy")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "incomplete") {
		t.Fatalf("the overview lacks the incomplete version: %d", page.Code)
	}
	if rec := htmlRequest(t, s, versions[0].URL); rec.Code != http.StatusNotFound {
		t.Fatalf("an incomplete version opened with %d", rec.Code)
	}
	rec := request(t, s, http.MethodPost, "/api/history/config/paperboy/restore",
		historyRestoreBody{Version: versions[0].Stamp, Hash: fileHash([]byte(baseManifest))}, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("an incomplete version restored with %d %s", rec.Code, rec.Body)
	}
}

// TestBareDownloadSectionIsEnabled mirrors the loader: a bare "download:" is
// the opt-in with every default, so the form shows it enabled and can turn it
// off (ADR 0060).
func TestBareDownloadSectionIsEnabled(t *testing.T) {
	s := configEditorServer(t, "format: 4\nlanguage: de\ndownload:\n", nil)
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

// TestHistoryVersionAPIRejectsAnUnknownKindAndLabel names the real failure
// instead of claiming that the version is missing.
func TestHistoryVersionAPIRejectsAnUnknownKindAndLabel(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	rec := request(t, s, http.MethodGet, "/api/history/secrets/x/1", nil, nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "unknown history kind") {
		t.Fatalf("unknown kind: %d %s", rec.Code, rec.Body)
	}
	rec = request(t, s, http.MethodGet, "/api/history/config/other/1", nil, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown label: %d %s", rec.Code, rec.Body)
	}
	rec = request(t, s, http.MethodGet, "/api/history/pages/start/abc", nil, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "expected the number") {
		t.Fatalf("bad version: %d %s", rec.Code, rec.Body)
	}
}
