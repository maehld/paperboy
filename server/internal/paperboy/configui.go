package paperboy

import (
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/builtin"
)

// The config editor page (ADR 0184): one server-rendered form for the fields of
// the manifest or of one plugin file. It posts to a UI route, so a save works
// without JavaScript; the JSON API next to it serves scripts and the tests.

//go:embed ui/config-editor.html
var configEditorTemplate string

var configEditorTmpl = pageTemplate("config-editor", configEditorTemplate, nil)

//go:embed ui/plugin-config.html
var pluginConfigTemplate string

var pluginConfigTmpl = pageTemplate("plugin-config", pluginConfigTemplate, nil)

//go:embed ui/config-plugins.html
var configPluginsTemplate string

var configPluginsTmpl = pageTemplate("config-plugins", configPluginsTemplate, nil)

// configEditorView is the manifest page.
type configEditorView struct {
	Version        string
	GoVersion      string
	Nav            []navItem
	Breadcrumb     []crumb
	FileHint       string
	State          manifestState
	TokenSecret    secretFieldView
	PasswordSecret secretFieldView
	Notice         string
	Error          string
	Unparsed       bool // the file did not parse; the form is blank
}

// configPluginsView lists the plugin configuration files.
type configPluginsView struct {
	Version    string
	GoVersion  string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	Rows       []pluginFileRow
	Available  []uiOption // plugins that have no config file yet
	NewName    string     // the name typed into the New plugin dialog
	Notice     string
	Error      string
}

// pluginEditorView is one plugin configuration file.
type pluginEditorView struct {
	Version        string
	GoVersion      string
	Nav            []navItem
	Breadcrumb     []crumb
	FileHint       string
	State          pluginState
	VersionOptions []uiOption
	// Download says that a plugin train can install a missing program (ADR 0197).
	Download bool
	// DeletePages and DeletePlans name the objects that use the plugin, for the
	// delete confirmation (ADR 0073, 0184). Comma-separated, because the page
	// hands them to the confirmation dialog.
	DeletePages string
	DeletePlans string
	Notice      string
	Error       string
	Unparsed    bool // the file did not parse; the form is blank
	// Fields, Undeclared and FormErrors carry the declared config form
	// (ADR 0267). Fallback keeps the generic YAML block.
	Fields     []pluginFieldView
	Undeclared []pluginUndeclaredView
	FormErrors []string
	Fallback   bool
}

func (s *Server) manifestView() configEditorView {
	return configEditorView{FileHint: "config/" + configFileName}
}

// blankManifestForm keeps the HTML form usable when the file does not parse:
// the form shows empty fields.
func blankManifestForm(state *manifestState) {
	if state.Form == nil {
		state.Form = &manifestFormState{}
	}
}

// blankPluginForm keeps the HTML form usable when the file does not parse.
func blankPluginForm(state *pluginState) {
	if state.Form == nil {
		state.Form = &pluginFormState{}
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

// pluginDeleteUsage fills the delete confirmation of the editor. The page and
// plan files are read on each open, so a reference that just appeared is named.
func pluginDeleteUsage(cfg *Config, name string, v *pluginEditorView) {
	usage := pluginUsageOf(cfg, name)
	v.DeletePages = strings.Join(usage.Pages, ",")
	v.DeletePlans = strings.Join(usage.Plans, ",")
}

// handleManifestEditor shows config/paperboy.yaml as a form. A missing file
// starts an empty form that creates it with format: 6.
func (s *Server) handleManifestEditor(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	state, err := s.readManifestState(cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	version, goVersion := editorVersion(cfg)
	v := s.manifestView()
	v.Version, v.GoVersion = version, goVersion
	v.Nav = navFor("Manifest")
	v.Breadcrumb = crumbPath(crumb{Label: "Manifest"})
	// A missing manifest starts a create form; its "there is no" message is not
	// an error of the form.
	if state.Missing {
		state.Error = ""
	}
	v.Unparsed = state.Form == nil
	v.State = state
	blankManifestForm(&v.State)
	fillManifestSecrets(&v)
	if r.URL.Query().Get("saved") != "" {
		v.Notice = "Saved."
	}
	if pinned := r.URL.Query().Get("pinned"); pinned != "" {
		word := "devices"
		if pinned == "1" {
			word = "device"
		}
		v.Notice = fmt.Sprintf("Pinned %s %s and removed firmware.version.", pinned, word)
	}
	if msg := r.URL.Query().Get("error"); msg != "" {
		v.Error = msg
	}
	renderConfigEditor(w, v, http.StatusOK)
}

// renderManifestError shows the manifest page with an error and a status, so a
// refused save or a refused pin move keeps the code the API would answer
// (ADR 0066, 0184).
func (s *Server) renderManifestError(w http.ResponseWriter, cfg *Config, status int, errText string, draft *manifestSave) {
	state, err := s.readManifestState(cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	version, goVersion := editorVersion(cfg)
	v := s.manifestView()
	v.Version, v.GoVersion = version, goVersion
	v.Nav = navFor("Manifest")
	v.Breadcrumb = crumbPath(crumb{Label: "Manifest"})
	if state.Missing {
		state.Error = ""
	}
	v.Unparsed = state.Form == nil
	if draft != nil {
		applyManifestDraft(&state, *draft)
	}
	v.State = state
	blankManifestForm(&v.State)
	fillManifestSecrets(&v)
	v.Error = errText
	renderConfigEditor(w, v, status)
}

// fillManifestSecrets builds the ENV-or-password controls of the manifest.
func fillManifestSecrets(v *configEditorView) {
	draftFor := func(key string) secretDraft {
		d := secretDraft{}
		if form := v.State.Form; form != nil {
			d.mode = form.draftModes[key]
			if env, ok := form.draftEnvs[key]; ok {
				d.env = env
				d.hasEnv = true
			}
		}
		return d
	}
	v.PasswordSecret = newSecretFieldView("ui_password", v.State.PasswordRef, v.State.PasswordSet, draftFor("ui_password"))
	v.TokenSecret = newSecretFieldView("download_token", v.State.TokenRef, v.State.TokenSet, draftFor("download_token"))
}

// manifestFormFromPost reads the manifest form of the HTML page.
func manifestFormFromPost(r *http.Request) *manifestForm {
	f := &manifestForm{
		Language:       strings.TrimSpace(r.PostFormValue("language")),
		Timezone:       strings.TrimSpace(r.PostFormValue("timezone")),
		Refresh:        strings.TrimSpace(r.PostFormValue("refresh")),
		PreviewMaxAge:  strings.TrimSpace(r.PostFormValue("preview_max_age")),
		FirmwareUpdate: strings.TrimSpace(r.PostFormValue("firmware_update")),
		Log: logForm{
			Console: strings.TrimSpace(r.PostFormValue("log_console")),
			File:    strings.TrimSpace(r.PostFormValue("log_file")),
		},
		UI: uiForm{Hosts: splitHosts(r.PostFormValue("ui_hosts"))},
	}
	if v := r.PostFormValue("ui_password"); v != "" {
		f.UI.Password = &v
	}
	if r.PostFormValue("download_enabled") != "" {
		f.Download = &downloadForm{
			Source:           strings.TrimSpace(r.PostFormValue("download_source")),
			Interval:         strings.TrimSpace(r.PostFormValue("download_interval")),
			PluginInterval:   strings.TrimSpace(r.PostFormValue("plugin_interval")),
			FirmwareInterval: strings.TrimSpace(r.PostFormValue("firmware_interval")),
			PluginChannel:    strings.TrimSpace(r.PostFormValue("plugin_channel")),
			FirmwareChannel:  strings.TrimSpace(r.PostFormValue("firmware_channel")),
		}
		if v := r.PostFormValue("download_token"); v != "" {
			f.Download.Token = &v
		}
	}
	secrets := submittedSecrets(r)
	if s, ok := secrets["ui_password"]; ok && s.kind != "" {
		if f.SecretModes == nil {
			f.SecretModes = map[string]string{}
			f.SecretEnvs = map[string]string{}
		}
		f.SecretModes["ui_password"] = s.kind
		f.SecretEnvs["ui_password"] = s.env
		fields := map[string]any{}
		clear := map[string]bool{}
		s.apply("ui_password", fields, clear)
		if v, ok := fields["ui_password"].(string); ok {
			f.UI.Password = &v
		}
		if clear["ui_password"] {
			if f.Clear == nil {
				f.Clear = map[string]bool{}
			}
			f.Clear["ui.password"] = true
		}
	}
	if s, ok := secrets["download_token"]; ok && s.kind != "" {
		if f.SecretModes == nil {
			f.SecretModes = map[string]string{}
			f.SecretEnvs = map[string]string{}
		}
		f.SecretModes["download_token"] = s.kind
		f.SecretEnvs["download_token"] = s.env
		if f.Download != nil {
			fields := map[string]any{}
			clear := map[string]bool{}
			s.apply("download_token", fields, clear)
			if v, ok := fields["download_token"].(string); ok {
				f.Download.Token = &v
			}
			if clear["download_token"] {
				if f.Clear == nil {
					f.Clear = map[string]bool{}
				}
				f.Clear["download.token"] = true
			}
		}
	}
	return f
}

// applyManifestDraft shows the submitted form again after a failed save, so the
// operator keeps the draft and the field the error names (ADR 0184). A typed
// secret stays out of the answer.
func applyManifestDraft(state *manifestState, body manifestSave) {
	if body.Form == nil {
		return
	}
	state.Form = manifestFormStateFrom(body.Form)
	if len(body.Form.SecretModes) > 0 {
		state.Form.draftModes = map[string]string{}
		for k, v := range body.Form.SecretModes {
			state.Form.draftModes[k] = v
		}
	}
	if len(body.Form.SecretEnvs) > 0 {
		state.Form.draftEnvs = map[string]string{}
		for k, v := range body.Form.SecretEnvs {
			state.Form.draftEnvs[k] = v
		}
	}
	if len(body.Form.Clear) > 0 {
		if state.Form.draftModes == nil {
			state.Form.draftModes = map[string]string{}
		}
		if body.Form.Clear["ui.password"] && state.Form.draftModes["ui_password"] == "" {
			state.Form.draftModes["ui_password"] = "unset"
		}
		if body.Form.Clear["download.token"] && state.Form.draftModes["download_token"] == "" {
			state.Form.draftModes["download_token"] = "unset"
		}
	}
}

// applyPluginDraft is applyManifestDraft for a plugin file. A structured form
// keeps the submitted non-secret values; a submitted secret is never echoed
// (ADR 0184, 0266).
func applyPluginDraft(state *pluginState, body pluginSave, desc *plugin.Description) {
	if body.Form == nil {
		return
	}
	if state.Form == nil {
		state.Form = &pluginFormState{}
	}
	state.Form.Version = body.Form.Version
	state.Form.Timeout = body.Form.Timeout
	state.Form.Env = body.Form.Env
	structured := body.Form.Structured || body.Form.Fields != nil
	if desc == nil || len(desc.Config) == 0 || !structured {
		if !structured {
			state.Form.Config = body.Form.Config
		}
		return
	}
	fields := map[string]any{}
	for key, arg := range desc.Config {
		if arg.Secret && arg.Type == "string" {
			if mode := body.Form.SecretModes[key]; mode != "" {
				if state.Form.draftModes == nil {
					state.Form.draftModes = map[string]string{}
				}
				state.Form.draftModes[key] = mode
			}
			if env, ok := body.Form.SecretEnvs[key]; ok {
				if state.Form.draftEnvs == nil {
					state.Form.draftEnvs = map[string]string{}
				}
				state.Form.draftEnvs[key] = env
			}
			if body.Form.Clear[key] {
				if state.Form.draftModes == nil {
					state.Form.draftModes = map[string]string{}
				}
				state.Form.draftModes[key] = "unset"
			}
			continue
		}
		if v, ok := body.Form.Fields[key]; ok {
			fields[key] = v
		}
	}
	state.Form.Fields = fields
	state.Form.Config = ""
	state.Form.Structured = true
	// SecretRefs and SecretSet stay from the stored state, so a stored secret
	// still shows its placeholder. A typed replacement is dropped on failure.
}

// fillPluginEditorForm builds the fields of the plugin editor view. The
// generic YAML block stays when no declaration is available.
func fillPluginEditorForm(v *pluginEditorView, desc *plugin.Description) {
	state := &v.State
	if state.Form != nil && state.Form.Structured && desc != nil && len(desc.Config) > 0 {
		v.Fields, v.Undeclared, v.FormErrors = pluginFieldsView(desc, state)
		v.Fallback = false
		return
	}
	v.Fallback = true
	for _, e := range state.ConfigErrors {
		v.FormErrors = append(v.FormErrors, e.String())
	}
}

// pluginSaveErrorView renders the editor page after a failed save. A
// configValidationError attaches its messages to the fields; any other error
// stays in the banner.
func (s *Server) renderPluginSaveError(w http.ResponseWriter, r *http.Request, cfg *Config, name string,
	body pluginSave, desc *plugin.Description, err error, status int) {
	state, readErr := s.readPluginState(cfg, name, desc)
	if readErr != nil {
		http.Error(w, readErr.Error(), http.StatusInternalServerError)
		return
	}
	version, goVersion := editorVersion(cfg)
	unparsed := state.Form == nil
	applyPluginDraft(&state, body, desc)
	var invalid *configValidationError
	errorText := err.Error()
	if errors.As(err, &invalid) {
		state.ConfigErrors = append([]plugin.ConfigError(nil), invalid.Errors...)
		errorText = ""
	}
	v := pluginEditorView{Version: version, GoVersion: goVersion,
		Nav:            navFor("Plugin config"),
		Breadcrumb:     crumbPath(crumb{Label: "Plugins", URL: "/ui/config/plugins"}, crumb{Label: name}),
		FileHint:       state.Path,
		State:          state,
		VersionOptions: pluginVersionOptions(state),
		Download:       cfg.Download != nil,
		Error:          errorText,
		Unparsed:       unparsed}
	blankPluginForm(&v.State)
	fillPluginEditorForm(&v, desc)
	pluginDeleteUsage(cfg, name, &v)
	renderPluginEditor(w, v, status)
}

// splitHosts reads the host list of the form: one per line or comma.
func splitHosts(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' })
	return normalizeHosts(fields)
}

// handleManifestForm saves the manifest form.
func (s *Server) handleManifestForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg := s.config()
	body := manifestSave{Hash: r.PostFormValue("hash"), Create: r.PostFormValue("create") != "",
		Form: manifestFormFromPost(r)}
	_, status, err := s.saveManifestState(cfg, body)
	if err != nil {
		s.renderManifestError(w, cfg, status, err.Error(), &body)
		return
	}
	http.Redirect(w, r, "/ui/config?saved=1", http.StatusSeeOther)
}

// handleConfigPlugins lists config/plugins/ and offers a new file. The create
// form sends the name as a query, so no literal route shadows a plugin file
// called "new" (ADR 0184). The name comes from the selection or from the free
// text field, and a name without a program may become a file too (ADR 0197).
func (s *Server) handleConfigPlugins(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	query := r.URL.Query()
	name := strings.TrimSpace(query.Get("name"))
	if name == "" {
		name = strings.TrimSpace(query.Get("pick"))
	}
	if name != "" && validName(name) && name != builtin.Name {
		http.Redirect(w, r, "/ui/config/plugins/"+url.PathEscape(name)+"?new=1", http.StatusFound)
		return
	}
	states, err := s.readAllPluginStates(cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	version, goVersion := editorVersion(cfg)
	v := configPluginsView{Version: version, GoVersion: goVersion,
		Nav:        navFor("Plugin config"),
		Breadcrumb: crumbPath(crumb{Label: "Plugins"}),
		FileHint:   fmt.Sprintf("%d plugins", len(states)),
		Rows:       pluginRows(states),
		Available:  s.availablePluginNames(cfg, states),
		NewName:    name}
	switch {
	case name != "" && name == builtin.Name:
		v.Error = fmt.Sprintf("plugin %q: the name is reserved for the built-in plugin", name)
	case name != "":
		v.Error = fmt.Sprintf("plugin name %q: only a-z, 0-9 and -", name)
	case query.Has("pick") || query.Has("name"):
		v.Error = "choose a plugin from the list or type a name"
	}
	if r.URL.Query().Get("saved") != "" {
		v.Notice = "Saved."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := configPluginsTmpl.Execute(w, v); err != nil {
		slog.Error("plugin list rendering failed", "error", err)
	}
}

// availablePluginNames lists the plugins that have no config file yet: the
// programs in bin/plugins and the plugins of the release zip that the last
// plugin check read. A name from the release zip has no program yet; the next
// check installs it after the file exists (ADR 0197).
func (s *Server) availablePluginNames(cfg *Config, states []pluginState) []uiOption {
	configured := make(map[string]bool, len(states))
	for _, st := range states {
		configured[st.Name] = true
	}
	options := []uiOption{}
	seen := map[string]bool{}
	for _, name := range pluginProgramNames(cfg.PluginsDir) {
		if name == builtin.Name || configured[name] {
			continue
		}
		if program, _ := pluginProgram(cfg.PluginsDir, name, ""); program == "" {
			continue
		}
		seen[name] = true
		options = append(options, uiOption{Value: name, Label: name})
	}
	for name, version := range s.trainPluginVersions(cfg) {
		if !validName(name) || name == builtin.Name || configured[name] || seen[name] {
			continue
		}
		options = append(options, uiOption{Value: name, Label: name + " · release v" + version})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Value < options[j].Value })
	return options
}

// trainPluginVersions answers the plugin versions of the release zip that the
// plugin train read last. The cache holds the entries, so this needs no request
// and no download (ADR 0075, 0090, 0197).
func (s *Server) trainPluginVersions(cfg *Config) map[string]string {
	if cfg.Download == nil {
		return nil
	}
	tag := s.download.view(trainPlugins).Bundle
	if tag == "" {
		return nil
	}
	versions, ok := s.downloadClient(cfg, trainPlugins).CachedVersions(tag)
	if !ok {
		return nil
	}
	return versions
}

// pluginVersionOptions builds the version select: the highest available, every
// downloaded version, and a stored pin that no file offers (ADR 0184).
func pluginVersionOptions(state pluginState) []uiOption {
	pin := ""
	if state.Form != nil {
		pin = state.Form.Version
	}
	options := []uiOption{{Value: "", Label: "highest available", Selected: pin == ""}}
	for _, version := range state.Versions {
		options = append(options, uiOption{Value: version, Label: version, Selected: version == pin})
	}
	if pin != "" {
		found := false
		for _, version := range state.Versions {
			if version == pin {
				found = true
			}
		}
		if !found {
			options = append(options, uiOption{Value: pin, Label: pin + " (not available)", Selected: true})
		}
	}
	return options
}

// handlePluginConfigEditor shows or creates one plugin configuration file.
func (s *Server) handlePluginConfigEditor(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	name := r.PathValue("name")
	desc := s.pluginConfigDescription(r.Context(), name)
	state, err := s.readPluginState(cfg, name, desc)
	if err != nil {
		version, goVersion := editorVersion(cfg)
		v := pluginEditorView{Version: version, GoVersion: goVersion,
			Nav:        navFor("Plugin config"),
			Breadcrumb: crumbPath(crumb{Label: "Plugins", URL: "/ui/config/plugins"}, crumb{Label: name}),
			Download:   cfg.Download != nil,
			Error:      err.Error(),
			Fallback:   true}
		blankPluginForm(&v.State)
		renderPluginEditor(w, v, http.StatusBadRequest)
		return
	}
	if state.Missing && r.URL.Query().Get("new") != "1" {
		version, goVersion := editorVersion(cfg)
		v := pluginEditorView{Version: version, GoVersion: goVersion,
			Nav:        navFor("Plugin config"),
			Breadcrumb: crumbPath(crumb{Label: "Plugins", URL: "/ui/config/plugins"}, crumb{Label: name}),
			FileHint:   relativePath(cfg, cfg.PluginConfigPath(name)),
			State:      state,
			Download:   cfg.Download != nil,
			Error:      fmt.Sprintf("there is no plugin file config/plugins/%s.yaml; create it from the list", name),
			Fallback:   true}
		v.Unparsed = state.Form == nil
		blankPluginForm(&v.State)
		renderPluginEditor(w, v, http.StatusNotFound)
		return
	}
	version, goVersion := editorVersion(cfg)
	v := pluginEditorView{Version: version, GoVersion: goVersion,
		Nav:            navFor("Plugin config"),
		Breadcrumb:     crumbPath(crumb{Label: "Plugins", URL: "/ui/config/plugins"}, crumb{Label: name}),
		FileHint:       state.Path,
		State:          state,
		VersionOptions: pluginVersionOptions(state),
		Download:       cfg.Download != nil}
	v.Unparsed = state.Form == nil
	blankPluginForm(&v.State)
	fillPluginEditorForm(&v, desc)
	pluginDeleteUsage(cfg, name, &v)
	if r.URL.Query().Get("saved") != "" {
		v.Notice = "Saved."
	}
	renderPluginEditor(w, v, http.StatusOK)
}

// pluginFormFromPost reads the plugin form of the HTML page. Declared keys are
// posted as config.<key>; the fallback form posts the raw config block.
func pluginFormFromPost(r *http.Request) *pluginForm {
	form := &pluginForm{
		Version: strings.TrimSpace(r.PostFormValue("version")),
		Timeout: strings.TrimSpace(r.PostFormValue("timeout")),
		Env:     r.PostFormValue("env"),
		Config:  r.PostFormValue("config"),
	}
	if r.PostFormValue("structured") != "" {
		form.Structured = true
	}
	fields := map[string]any{}
	for name, values := range r.PostForm {
		if !strings.HasPrefix(name, "config.") {
			continue
		}
		form.Structured = true
		key := strings.TrimPrefix(name, "config.")
		if len(values) == 1 {
			fields[key] = values[0]
		} else {
			fields[key] = stringsAsAny(values)
		}
	}
	if form.Structured {
		form.Fields = fields
		form.Config = ""
	}
	if secrets := submittedSecrets(r); len(secrets) > 0 {
		if form.Fields == nil {
			form.Fields = map[string]any{}
		}
		form.Structured = true
		form.Config = ""
		for key, s := range secrets {
			if s.kind == "" {
				continue
			}
			if form.SecretModes == nil {
				form.SecretModes = map[string]string{}
				form.SecretEnvs = map[string]string{}
			}
			form.SecretModes[key] = s.kind
			form.SecretEnvs[key] = s.env
			if form.Clear == nil {
				form.Clear = map[string]bool{}
			}
			s.apply(key, form.Fields, form.Clear)
		}
		if len(form.Clear) == 0 {
			form.Clear = nil
		}
	}
	return form
}

// handlePluginConfigForm saves one plugin configuration file.
func (s *Server) handlePluginConfigForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg := s.config()
	name := r.PathValue("name")
	desc := s.pluginConfigDescription(r.Context(), name)
	body := pluginSave{Hash: r.PostFormValue("hash"), Create: r.PostFormValue("create") != "",
		Form: pluginFormFromPost(r)}
	_, status, err := s.savePluginState(r.Context(), cfg, name, body, desc)
	if err != nil {
		s.renderPluginSaveError(w, r, cfg, name, body, desc, err, status)
		return
	}
	http.Redirect(w, r, "/ui/config/plugins/"+url.PathEscape(name)+"?saved=1", http.StatusSeeOther)
}
