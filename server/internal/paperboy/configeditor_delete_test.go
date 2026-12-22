package paperboy

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const pluginDeletePages = `kind: image
grid: [2, 1]
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/current }
`

// TestPluginDelete removes a plugin file with the rules of the other editors:
// a stale hash refuses the delete, a version stays under state/history/, and the
// plugin returns to the list of free programs (ADR 0066, 0073, 0184).
func TestPluginDelete(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/weather.yaml": "# the weather plugin\ntimeout: 20s\n",
	})
	l := layoutOf(s.config().Dir)
	writePluginProgram(t, filepath.Join(l.PluginsDir, "weather"))
	cfg := s.config()
	if len(cfg.Plugins) != 1 || cfg.Plugins[0].Name != "weather" {
		t.Fatalf("the plugin is not configured: %+v", cfg.Plugins)
	}

	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/weather", nil, &state)
	if state.Hash == "" {
		t.Fatalf("the editor read no hash: %+v", state)
	}

	// A file that changed since the editor read it stays.
	rec := request(t, s, http.MethodDelete, "/api/config/plugins/weather?hash=stale", nil, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale hash: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(cfg.PluginConfigPath("weather")); err != nil {
		t.Fatalf("a stale delete removed the file: %v", err)
	}

	var answer deletedAnswer
	rec = request(t, s, http.MethodDelete, "/api/config/plugins/weather?hash="+state.Hash, nil, &answer)
	if rec.Code != http.StatusOK || answer.Deleted != "config/plugins/weather.yaml" {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(cfg.PluginConfigPath("weather")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the file is still there: %v", err)
	}
	if m := lastHistoryMeta(t, cfg, historyPlugins, "weather"); m.Source != historySourceUI || m.Path != "config/plugins/weather.yaml" {
		t.Fatalf("history: %+v", m)
	}
	if got := stringOfHistory(t, cfg, historyPlugins, "weather"); got != "# the weather plugin\ntimeout: 20s\n" {
		t.Fatalf("history content: %q", got)
	}

	// The list drops the file and offers the program again for a new file.
	list := htmlRequest(t, s, "/ui/config/plugins").Body.String()
	if strings.Contains(list, `href="/ui/config/plugins/weather"`) {
		t.Fatalf("the list still names the deleted plugin:\n%s", list)
	}
	if !strings.Contains(list, `<option value="weather">weather</option>`) {
		t.Fatalf("New plugin does not offer the freed name:\n%s", list)
	}

	if rec := request(t, s, http.MethodDelete, "/api/config/plugins/weather", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("the second delete: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodDelete, "/api/config/plugins/Bad_Name", nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("an invalid name: %d %s", rec.Code, rec.Body)
	}
}

// TestPluginDeleteNamesItsUsers lists the pages and plans that the delete
// breaks, so the editor can warn before it removes the file (ADR 0073).
func TestPluginDeleteNamesItsUsers(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/weather.yaml":   "timeout: 20s\n",
		"pages/solar.yaml":       pluginDeletePages,
		"pages/notes.yaml":       "kind: text\ncells:\n  - { at: [0, 0], span: [4, 1], value: weather/temperature }\n",
		"pages/other.yaml":       "kind: image\ngrid: [1, 1]\ncells:\n  - { at: [0, 0], span: [1, 1], widget: paperboy/text, args: { text: x } }\n",
		"pages/other.klein.yaml": "kind: image\ngrid: [1, 1]\ncells:\n  - { at: [0, 0], span: [1, 1], widget: weather/current }\n",
		"pages/agenda.yaml":      "kind: image\ngrid: [1, 1]\ncells:\n  - { at: [0, 0], span: [1, 1], widget: calendar/agenda }\n",
		"plans/tour.yaml":        "pages: [solar]\ntriggers:\n  - when: { value: weather/state, is: [low] }\n    page: solar\n",
		"plans/plain.yaml":       "pages: [solar]\n",
	})
	page := htmlRequest(t, s, "/ui/config/plugins/weather")
	body := page.Body.String()
	if page.Code != http.StatusOK {
		t.Fatalf("editor: %d %s", page.Code, page.Body)
	}
	for _, want := range []string{
		`id="delete"`,
		`class="danger" hidden data-name="weather"`,
		`data-pages="notes,other (klein),solar"`,
		`data-plans="tour"`,
		`src="/ui/dialog.js"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the editor lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `data-plans="tour,plain"`) || strings.Contains(body, "agenda,") {
		t.Fatalf("the confirmation names a file that does not use the plugin:\n%s", body)
	}

	// A missing file has no delete action.
	missing := htmlRequest(t, s, "/ui/config/plugins/unknown?new=1").Body.String()
	if strings.Contains(missing, `id="delete"`) {
		t.Fatalf("a new plugin file offers Delete:\n%s", missing)
	}
}

// TestPluginDeleteOnAReadOnlyTree answers 403 before the first write, never 500
// (ADR 0184).
func TestPluginDeleteOnAReadOnlyTree(t *testing.T) {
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

	rec := request(t, s, http.MethodDelete, "/api/config/plugins/weather", nil, nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "read-only") {
		t.Fatalf("a read-only delete: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(cfg.PluginConfigPath("weather")); err != nil {
		t.Fatalf("the read-only tree lost the file: %v", err)
	}
	page := htmlRequest(t, s, "/ui/config/plugins/weather").Body.String()
	if !strings.Contains(page, `class="danger" hidden disabled data-name="weather"`) {
		t.Fatalf("the read-only page does not disable Delete:\n%s", page)
	}
}
