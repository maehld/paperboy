package paperboy

import (
	_ "embed"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

// The config editor page (ADR 0184): one form for the fields of the manifest or
// of one plugin file, next to the raw text, both server-rendered. The form posts
// to a UI route, so a save works without JavaScript; the JSON API next to it
// serves scripts and the tests.

//go:embed ui/config-editor.html
var configEditorTemplate string

var configEditorTmpl = pageTemplate("config-editor", configEditorTemplate, nil)

//go:embed ui/plugin-config.html
var pluginConfigTemplate string

var pluginConfigTmpl = pageTemplate("plugin-config", pluginConfigTemplate, nil)

//go:embed ui/config-plugins.html
var configPluginsTemplate string

var configPluginsTmpl = pageTemplate("config-plugins", configPluginsTemplate, nil)

//go:embed ui/history.html
var historyTemplate string

var historyOverviewTmpl = pageTemplate("history", historyTemplate, nil)

//go:embed ui/history-object.html
var historyObjectTemplate string

var historyDetailTmpl = pageTemplate("history-object", historyObjectTemplate, nil)

// configEditorView is the manifest page.
type configEditorView struct {
	Version       string
	GoVersion     string
	Nav           []navItem
	Breadcrumb    []crumb
	FileHint      string
	ManifestLabel string
	State         manifestState
	Versions      int
	LastSave      string
	Notice        string
	Error         string
	Unparsed      bool // the file did not parse; the form is blank
}

// configPluginsView lists the plugin configuration files.
type configPluginsView struct {
	Version    string
	GoVersion  string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	Rows       []pluginFileRow
	Notice     string
	Error      string
}

// pluginEditorView is one plugin configuration file.
type pluginEditorView struct {
	Version    string
	GoVersion  string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	State      pluginState
	Versions   int
	LastSave   string
	Notice     string
	Error      string
	Unparsed   bool // the file did not parse; the form is blank
}

// historyFileHint names the path of the open file and what the history holds.
func historyFileHint(path string, versions int, last string) string {
	hint := path
	switch {
	case versions == 0:
		hint += " · no versions yet"
	case last != "":
		hint += fmt.Sprintf(" · %d versions · last save %s", versions, last)
	default:
		hint += fmt.Sprintf(" · %d versions", versions)
	}
	return hint
}

func (s *Server) manifestView(cfg *Config) configEditorView {
	count, last := s.historySummary(cfg, historyConfig, manifestHistoryLabel)
	return configEditorView{Versions: count, LastSave: last, ManifestLabel: manifestHistoryLabel,
		FileHint: historyFileHint("config/"+configFileName, count, last)}
}

// blankManifestForm keeps the HTML form usable when the file does not parse:
// the raw tab repairs it and the form shows empty fields.
func blankManifestForm(state *manifestState) {
	if state.Form == nil {
		state.Form = &manifestFormState{}
	}
}

func renderConfigEditor(w http.ResponseWriter, v configEditorView, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := configEditorTmpl.Execute(w, v); err != nil {
		slog.Error("config editor rendering failed", "error", err)
	}
}

func renderPluginEditor(w http.ResponseWriter, v pluginEditorView, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := pluginConfigTmpl.Execute(w, v); err != nil {
		slog.Error("plugin editor rendering failed", "error", err)
	}
}

// handleManifestEditor shows config/paperboy.yaml as a form and as raw text.
func (s *Server) handleManifestEditor(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	state, err := s.readManifestState(cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	version, goVersion := editorVersion(cfg)
	v := s.manifestView(cfg)
	v.Version, v.GoVersion = version, goVersion
	v.Nav = navFor("Manifest")
	v.Breadcrumb = crumbPath(crumb{Label: "Manifest"})
	v.Unparsed = state.Form == nil
	v.State = state
	blankManifestForm(&v.State)
	if r.URL.Query().Get("saved") != "" {
		v.Notice = "Saved."
	}
	renderConfigEditor(w, v, http.StatusOK)
}

// manifestFormFromPost reads the manifest form of the HTML page.
func manifestFormFromPost(r *http.Request) *manifestForm {
	f := &manifestForm{
		Language:        strings.TrimSpace(r.PostFormValue("language")),
		Timezone:        strings.TrimSpace(r.PostFormValue("timezone")),
		Refresh:         strings.TrimSpace(r.PostFormValue("refresh")),
		FirmwareUpdate:  strings.TrimSpace(r.PostFormValue("firmware_update")),
		FirmwareVersion: strings.TrimSpace(r.PostFormValue("firmware_version")),
		UI:              uiForm{Hosts: splitHosts(r.PostFormValue("ui_hosts"))},
	}
	if v := r.PostFormValue("ui_password"); v != "" {
		f.UI.Password = &v
	}
	if r.PostFormValue("download_enabled") != "" {
		f.Download = &downloadForm{
			Source:          strings.TrimSpace(r.PostFormValue("download_source")),
			Interval:        strings.TrimSpace(r.PostFormValue("download_interval")),
			PluginChannel:   strings.TrimSpace(r.PostFormValue("plugin_channel")),
			FirmwareChannel: strings.TrimSpace(r.PostFormValue("firmware_channel")),
		}
		if v := r.PostFormValue("download_token"); v != "" {
			f.Download.Token = &v
		}
	}
	return f
}

// applyManifestDraft shows the submitted body again after a failed save, so the
// operator keeps the draft and the line of the error (ADR 0184). A raw draft
// is redacted like the file; a typed literal secret stays hidden.
func applyManifestDraft(state *manifestState, body manifestSave) {
	switch {
	case body.YAML != nil:
		draft, _ := redactManifestSecrets([]byte(*body.YAML))
		state.YAML = draft
	case body.Form != nil:
		state.Form = manifestFormStateFrom(body.Form)
	}
}

// applyPluginDraft is applyManifestDraft for a plugin file.
func applyPluginDraft(state *pluginState, body pluginSave) {
	switch {
	case body.YAML != nil:
		state.YAML = *body.YAML
	case body.Form != nil:
		state.Form = &pluginFormState{Version: body.Form.Version, Timeout: body.Form.Timeout,
			Env: body.Form.Env, Config: body.Form.Config}
	}
}

// splitHosts reads the host list of the form: one per line or comma.
func splitHosts(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' })
	return normalizeHosts(fields)
}

// handleManifestForm saves the form or the raw text of the manifest page. Both
// forms post here, so the mode says which one sent the body.
func (s *Server) handleManifestForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg := s.config()
	body := manifestSave{Hash: r.PostFormValue("hash"), Create: r.PostFormValue("create") != ""}
	if r.PostFormValue("mode") == "yaml" {
		yaml := r.PostFormValue("yaml")
		body.YAML = &yaml
	} else {
		body.Form = manifestFormFromPost(r)
	}
	_, status, err := s.saveManifestState(cfg, body)
	if err != nil {
		state, readErr := s.readManifestState(cfg)
		if readErr != nil {
			http.Error(w, readErr.Error(), http.StatusInternalServerError)
			return
		}
		version, goVersion := editorVersion(cfg)
		v := s.manifestView(cfg)
		v.Version, v.GoVersion = version, goVersion
		v.Nav = navFor("Manifest")
		v.Breadcrumb = crumbPath(crumb{Label: "Manifest"})
		v.Unparsed = state.Form == nil
		applyManifestDraft(&state, body)
		v.State = state
		blankManifestForm(&v.State)
		v.Error = err.Error()
		renderConfigEditor(w, v, status)
		return
	}
	http.Redirect(w, r, "/ui/config?saved=1", http.StatusSeeOther)
}

// handleConfigPlugins lists config/plugins/ and offers a new file.
func (s *Server) handleConfigPlugins(w http.ResponseWriter, r *http.Request) {
	// The create form sends the name here, so no literal route shadows a plugin
	// file called "new" (ADR 0184).
	if name := r.URL.Query().Get("name"); name != "" {
		http.Redirect(w, r, "/ui/config/plugins/"+url.PathEscape(name)+"?new=1", http.StatusFound)
		return
	}
	cfg := s.config()
	states, err := s.readAllPluginStates(cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	version, goVersion := editorVersion(cfg)
	v := configPluginsView{Version: version, GoVersion: goVersion,
		Nav:        navFor("Plugin files"),
		Breadcrumb: crumbPath(crumb{Label: "Manifest", URL: "/ui/config"}, crumb{Label: "Plugin files"}),
		FileHint:   fmt.Sprintf("%d plugin files", len(states)),
		Rows:       pluginRows(states)}
	if r.URL.Query().Get("saved") != "" {
		v.Notice = "Saved."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := configPluginsTmpl.Execute(w, v); err != nil {
		slog.Error("plugin file list rendering failed", "error", err)
	}
}

// blankPluginForm keeps the HTML form usable when the file does not parse.
func blankPluginForm(state *pluginState) {
	if state.Form == nil {
		state.Form = &pluginFormState{}
	}
}

// handlePluginConfigEditor shows or creates one plugin configuration file.
func (s *Server) handlePluginConfigEditor(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	name := r.PathValue("name")
	state, err := s.readPluginState(cfg, name)
	if err != nil {
		version, goVersion := editorVersion(cfg)
		v := pluginEditorView{Version: version, GoVersion: goVersion,
			Nav:        navFor("Plugin files"),
			Breadcrumb: crumbPath(crumb{Label: "Manifest", URL: "/ui/config"}, crumb{Label: name}),
			Error:      err.Error()}
		renderPluginEditor(w, v, http.StatusBadRequest)
		return
	}
	if state.Missing && r.URL.Query().Get("new") != "1" {
		version, goVersion := editorVersion(cfg)
		v := pluginEditorView{Version: version, GoVersion: goVersion,
			Nav:        navFor("Plugin files"),
			Breadcrumb: crumbPath(crumb{Label: "Manifest", URL: "/ui/config"}, crumb{Label: name}),
			FileHint:   relativePath(cfg, cfg.PluginConfigPath(name)),
			State:      state,
			Error:      fmt.Sprintf("there is no plugin file config/plugins/%s.yaml; create it from the plugin file list", name)}
		v.Unparsed = state.Form == nil
		blankPluginForm(&v.State)
		renderPluginEditor(w, v, http.StatusNotFound)
		return
	}
	count, last := s.historySummary(cfg, historyPlugins, name)
	version, goVersion := editorVersion(cfg)
	v := pluginEditorView{Version: version, GoVersion: goVersion,
		Nav:        navFor("Plugin files"),
		Breadcrumb: crumbPath(crumb{Label: "Manifest", URL: "/ui/config"}, crumb{Label: name}),
		FileHint:   historyFileHint(state.Path, count, last),
		State:      state, Versions: count, LastSave: last}
	v.Unparsed = state.Form == nil
	blankPluginForm(&v.State)
	if r.URL.Query().Get("saved") != "" {
		v.Notice = "Saved."
	}
	renderPluginEditor(w, v, http.StatusOK)
}

// pluginFormFromPost reads the plugin form of the HTML page.
func pluginFormFromPost(r *http.Request) *pluginForm {
	return &pluginForm{
		Version: strings.TrimSpace(r.PostFormValue("version")),
		Timeout: strings.TrimSpace(r.PostFormValue("timeout")),
		Env:     r.PostFormValue("env"),
		Config:  r.PostFormValue("config"),
	}
}

// handlePluginConfigForm saves one plugin configuration file.
func (s *Server) handlePluginConfigForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg := s.config()
	name := r.PathValue("name")
	body := pluginSave{Hash: r.PostFormValue("hash"), Create: r.PostFormValue("create") != ""}
	if r.PostFormValue("mode") == "yaml" {
		yaml := r.PostFormValue("yaml")
		body.YAML = &yaml
	} else {
		body.Form = pluginFormFromPost(r)
	}
	_, status, err := s.savePluginState(cfg, name, body)
	if err != nil {
		state, readErr := s.readPluginState(cfg, name)
		if readErr != nil {
			http.Error(w, readErr.Error(), http.StatusInternalServerError)
			return
		}
		count, last := s.historySummary(cfg, historyPlugins, name)
		version, goVersion := editorVersion(cfg)
		unparsed := state.Form == nil
		applyPluginDraft(&state, body)
		v := pluginEditorView{Version: version, GoVersion: goVersion,
			Nav:        navFor("Plugin files"),
			Breadcrumb: crumbPath(crumb{Label: "Manifest", URL: "/ui/config"}, crumb{Label: name}),
			FileHint:   historyFileHint(state.Path, count, last),
			State:      state, Versions: count, LastSave: last, Error: err.Error(), Unparsed: unparsed}
		blankPluginForm(&v.State)
		renderPluginEditor(w, v, status)
		return
	}
	http.Redirect(w, r, "/ui/config/plugins/"+r.PathValue("name")+"?saved=1", http.StatusSeeOther)
}
