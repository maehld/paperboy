package paperboy

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func requireFileMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows does not expose POSIX permission bits.
	if runtime.GOOS != "windows" {
		if got := fi.Mode().Perm(); got != want {
			t.Fatalf("%s mode = %04o, want %04o", path, got, want)
		}
	}
}

func requireHistoryModes(t *testing.T, cfg *Config, kind, label string) {
	t.Helper()
	dir := historyDir(cfg, kind, label)
	content, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil || len(content) == 0 {
		t.Fatalf("history content in %s: %v %v", dir, content, err)
	}
	metadata, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(metadata) == 0 {
		t.Fatalf("history metadata in %s: %v %v", dir, metadata, err)
	}
	for _, path := range append(content, metadata...) {
		requireFileMode(t, path, 0o600)
	}
}

func TestManifestEditorFileModes(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	cfg := s.config()
	if err := os.Chmod(cfg.ManifestPath(), 0o600); err != nil {
		t.Fatal(err)
	}
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)
	form := manifestSaveForm(state.Form)
	form.Language = "en"
	rec := request(t, s, http.MethodPut, "/api/config", manifestSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	requireFileMode(t, cfg.ManifestPath(), 0o600)
	requireHistoryModes(t, cfg, historyConfig, manifestHistoryLabel)

	// A missing manifest created from the editor starts owner-only.
	if err := os.Remove(cfg.ManifestPath()); err != nil {
		t.Fatal(err)
	}
	rec = request(t, s, http.MethodPut, "/api/config", manifestSave{Create: true, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	requireFileMode(t, cfg.ManifestPath(), 0o600)
}

func TestPluginEditorFileModes(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/weather.yaml": "timeout: 10s\n",
	})
	cfg := s.config()
	pluginPath := cfg.PluginConfigPath("weather")
	if err := os.Chmod(pluginPath, 0o600); err != nil {
		t.Fatal(err)
	}
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/weather", nil, &state)
	form := pluginSaveForm(state.Form)
	form.Timeout = "20s"
	rec := request(t, s, http.MethodPut, "/api/config/plugins/weather", pluginSave{Hash: state.Hash, Form: form}, &state)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	requireFileMode(t, pluginPath, 0o600)
	requireHistoryModes(t, cfg, historyPlugins, "weather")

	// A new plugin file starts owner-only.
	rec = request(t, s, http.MethodPut, "/api/config/plugins/fresh",
		pluginSave{Create: true, Form: &pluginForm{Timeout: "30s"}}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	requireFileMode(t, cfg.PluginConfigPath("fresh"), 0o600)
}

func TestPageEditorFileModes(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithVariant)
	pagePath := filepath.Join(s.config().Pages, "solar.yaml")
	if err := os.Chmod(pagePath, 0o600); err != nil {
		t.Fatal(err)
	}
	var read editorPage
	request(t, s, http.MethodGet, "/api/pages/solar", nil, &read)
	edited := *read.Template
	edited.Title = "Sonne"
	rec := request(t, s, http.MethodPut, "/api/pages/solar",
		pageSave{Hash: read.Hash, Template: &edited}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	requireFileMode(t, pagePath, 0o600)
	requireHistoryModes(t, s.config(), historyPages, "solar")
}
