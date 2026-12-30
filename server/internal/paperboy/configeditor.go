package paperboy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"go.yaml.in/yaml/v3"
)

// The config editor edits config/paperboy.yaml and one config/plugins/<name>.yaml
// at a time (ADR 0184). It follows the write rules of the page, plan, device and
// display type editors: the same parser as the runtime validates a write, a
// stale hash is a 409, the file is replaced atomically and the content it
// overwrites goes to state/history/. A form edit changes the yaml.Node of the
// file, so comments and `${VAR}` references survive the save.

const (
	// manifestHistoryLabel names the manifest under state/history/config/.
	manifestHistoryLabel = "paperboy"

	// configProbePattern names the temporary file that tests whether config/
	// accepts a write. It does not end in .yaml, so no loader sees it.
	configProbePattern = ".paperboy-probe-*"
)

// errConfigReadOnly answers a write to a read-only config directory. v4.1
// revisits the v4.0 decision: the editor detects the state instead of failing
// with a file system error (ADR 0184).
var errConfigReadOnly = errors.New("config/ is read-only on this instance: the manifest and the plugin files cannot be changed")

// referencePattern matches the pure `${VAR}` form. Such a value is a reference,
// not a secret, so the editor may show it. A literal or a mixed value stays
// hidden (ADR 0184).
var referencePattern = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*\}$`)

// dirWritable reports whether dir accepts a new file. The probe is a real
// write, because a read-only mount and a missing permission look the same from
// the outside.
func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, configProbePattern)
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// writableFor reports whether a write to path can succeed. A missing directory
// is created by the write, so the nearest existing parent decides. The probe is
// a real write, because a read-only mount and a missing permission look the
// same from the outside.
func writableFor(path string) bool {
	dir := filepath.Dir(path)
	for {
		fi, err := os.Stat(dir)
		switch {
		case err == nil:
			return fi.IsDir() && dirWritable(dir)
		case !errors.Is(err, fs.ErrNotExist):
			return false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// writeStatus maps a failed write to an HTTP status. A read-only tree answers a
// clear error, never 500 (ADR 0184).
func writeStatus(err error) int {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return http.StatusForbidden
	case strings.Contains(strings.ToLower(err.Error()), "read-only"):
		return http.StatusForbidden
	}
	return http.StatusInternalServerError
}

// conflictStatus maps a stale hash to 409 and everything else to its status.
func conflictStatus(err error) int {
	var conflict *hashConflictError
	if errors.As(err, &conflict) {
		return http.StatusConflict
	}
	return writeStatus(err)
}

// secretReference reports whether a stored secret may be shown. A pure
// `${VAR}` reference is not the secret, so the editor shows it; a literal stays
// hidden. The boolean says that a value is set at all.
func secretReference(raw string) (reference string, set bool) {
	if raw == "" {
		return "", false
	}
	if referencePattern.MatchString(raw) {
		return raw, true
	}
	return "", true
}

// manifestForm is the editable part of the manifest. An empty string removes a
// key, so the runtime default applies. A nil secret keeps the stored value; an
// empty string still keeps it. Clear names a secret to remove (ADR 0285).
type manifestForm struct {
	Language       string        `json:"language"`
	Timezone       string        `json:"timezone"`
	Refresh        string        `json:"refresh"`
	PreviewMaxAge  string        `json:"preview_max_age"`
	FirmwareUpdate string        `json:"firmware_update"`
	Log            logForm       `json:"log"`
	Download       *downloadForm `json:"download"`
	UI             uiForm        `json:"ui"`
	// Clear names secret paths to remove, e.g. ui.password or download.token.
	Clear       map[string]bool   `json:"clear,omitempty"`
	SecretModes map[string]string `json:"-"`
	SecretEnvs  map[string]string `json:"-"`
}

// logForm is the manifest log block: one level per destination (ADR 0288).
type logForm struct {
	Console string `json:"console"`
	File    string `json:"file"`
}

type downloadForm struct {
	Source           string  `json:"source"`
	Token            *string `json:"token"`
	Interval         string  `json:"interval"`
	PluginInterval   string  `json:"plugin_interval"`
	FirmwareInterval string  `json:"firmware_interval"`
	PluginChannel    string  `json:"plugin_channel"`
	FirmwareChannel  string  `json:"firmware_channel"`
}

type uiForm struct {
	Password *string  `json:"password"`
	Hosts    []string `json:"hosts"`
}

// manifestFormState is the form as the API reads it: durations in the compact
// form of the file, without a secret value.
type manifestFormState struct {
	Language       string         `json:"language"`
	Timezone       string         `json:"timezone"`
	Refresh        string         `json:"refresh"`
	PreviewMaxAge  string         `json:"preview_max_age"`
	FirmwareUpdate string         `json:"firmware_update"`
	Log            logForm        `json:"log"`
	Download       *downloadState `json:"download,omitempty"`
	UI             uiState        `json:"ui"`
	// Draft controls survive a rejected form save only.
	draftModes map[string]string
	draftEnvs  map[string]string
}

type downloadState struct {
	Source           string `json:"source"`
	Interval         string `json:"interval"`
	PluginInterval   string `json:"plugin_interval"`
	FirmwareInterval string `json:"firmware_interval"`
	PluginChannel    string `json:"plugin_channel"`
	FirmwareChannel  string `json:"firmware_channel"`
}

type uiState struct {
	Hosts []string `json:"hosts"`
}

// manifestState is the answer of GET /api/config and of a successful write.
type manifestState struct {
	Kind   string             `json:"kind"`
	Path   string             `json:"path"`
	Hash   string             `json:"hash"`
	Format int                `json:"format"`
	Form   *manifestFormState `json:"form,omitempty"`
	Error  string             `json:"error,omitempty"`
	// ReadOnly says that config/ takes no write; a save answers 403.
	ReadOnly bool `json:"read_only"`
	// PasswordRef and TokenRef carry a pure `${VAR}` reference. PasswordSet and
	// TokenSet say that a value is stored that the answer does not show.
	PasswordRef string `json:"password_ref,omitempty"`
	PasswordSet bool   `json:"password_set,omitempty"`
	TokenRef    string `json:"token_ref,omitempty"`
	TokenSet    bool   `json:"token_set,omitempty"`
	// Missing says that there is no config/paperboy.yaml; the form creates it.
	Missing bool `json:"missing,omitempty"`
	// FirmwarePin is the deprecated firmware.version the manifest still sets;
	// empty when there is none. DevicesToPin counts the device files without a
	// pin, so the editor can offer the move (ADR 0188).
	FirmwarePin  string `json:"firmware_pin,omitempty"`
	DevicesToPin int    `json:"devices_to_pin,omitempty"`
}

// manifestSave is the body of a manifest write: the form with the hash of the
// file the editor read.
type manifestSave struct {
	Hash string        `json:"hash"`
	Form *manifestForm `json:"form"`
	// Create marks a write from a create page. The file must still be missing,
	// or a stale page would overwrite a file that appeared in between (ADR 0184).
	Create bool `json:"create,omitempty"`
}

// pluginForm is the editable part of one plugin file.
type pluginForm struct {
	Version string `json:"version"`
	Timeout string `json:"timeout"`
	// Env is one KEY=value per line. Config is the plugin's own YAML block
	// for the fallback form; Fields carries the declared keys as a form
	// (ADR 0184, 0266).
	Env        string         `json:"env"`
	Config     string         `json:"config,omitempty"`
	Fields     map[string]any `json:"fields,omitempty"`
	Structured bool           `json:"structured,omitempty"`
	// Clear names secret keys to remove. SecretModes and SecretEnvs carry the
	// HTML controls of the ENV-or-password input for a failed draft.
	Clear       map[string]bool   `json:"clear,omitempty"`
	SecretModes map[string]string `json:"-"`
	SecretEnvs  map[string]string `json:"-"`
}

// manifestSaveForm turns a read state into the body of a form save: the
// secrets stay nil, so an unchanged save keeps them.
func manifestSaveForm(st *manifestFormState) *manifestForm {
	if st == nil {
		return &manifestForm{}
	}
	f := &manifestForm{Language: st.Language, Timezone: st.Timezone, Refresh: st.Refresh,
		PreviewMaxAge:  st.PreviewMaxAge,
		FirmwareUpdate: st.FirmwareUpdate,
		Log:            st.Log,
		UI:             uiForm{Hosts: append([]string{}, st.UI.Hosts...)}}
	if st.Download != nil {
		f.Download = &downloadForm{Source: st.Download.Source, Interval: st.Download.Interval,
			PluginInterval:   st.Download.PluginInterval,
			FirmwareInterval: st.Download.FirmwareInterval,
			PluginChannel:    st.Download.PluginChannel, FirmwareChannel: st.Download.FirmwareChannel}
	}
	return f
}

// manifestFormStateFrom is manifestSaveForm in reverse: it renders the
// submitted form again after a failed save, so the operator keeps the draft
// (ADR 0184).
func manifestFormStateFrom(f *manifestForm) *manifestFormState {
	if f == nil {
		return &manifestFormState{}
	}
	st := &manifestFormState{Language: f.Language, Timezone: f.Timezone, Refresh: f.Refresh,
		PreviewMaxAge:  f.PreviewMaxAge,
		FirmwareUpdate: f.FirmwareUpdate,
		Log:            f.Log,
		UI:             uiState{Hosts: append([]string{}, f.UI.Hosts...)}}
	if f.Download != nil {
		st.Download = &downloadState{Source: f.Download.Source, Interval: f.Download.Interval,
			PluginInterval:   f.Download.PluginInterval,
			FirmwareInterval: f.Download.FirmwareInterval,
			PluginChannel:    f.Download.PluginChannel, FirmwareChannel: f.Download.FirmwareChannel}
	}
	return st
}

// pluginSaveForm turns a read plugin state into the body of a form save.
func pluginSaveForm(st *pluginFormState) *pluginForm {
	if st == nil {
		return &pluginForm{}
	}
	f := &pluginForm{Version: st.Version, Timeout: st.Timeout, Env: st.Env,
		Config: st.Config, Structured: st.Structured}
	if st.Fields != nil {
		f.Fields = make(map[string]any, len(st.Fields))
		for k, v := range st.Fields {
			f.Fields[k] = v
		}
	}
	return f
}

// pluginState is the answer of GET /api/config/plugins/{name}.
type pluginState struct {
	Kind    string           `json:"kind"`
	Name    string           `json:"name"`
	Path    string           `json:"path"`
	Hash    string           `json:"hash"`
	Form    *pluginFormState `json:"form,omitempty"`
	Error   string           `json:"error,omitempty"`
	Missing bool             `json:"missing,omitempty"`
	// ReadOnly says that config/ takes no write; a save answers 403.
	ReadOnly bool `json:"read_only"`
	// Program is the program the resolver would start. A new file may exist
	// without one; the next plugin check installs it (ADR 0197).
	Program        string `json:"program,omitempty"`
	ProgramVersion string `json:"program_version,omitempty"`
	ProgramMissing bool   `json:"program_missing,omitempty"`
	// Versions lists the downloaded programs, newest first, for the select of
	// the editor (ADR 0184).
	Versions []string `json:"versions,omitempty"`
	// ConfigErrors are the keyed validation messages of a rejected save
	// (ADR 0267). A missing key is a form-level message.
	ConfigErrors []plugin.ConfigError `json:"config_errors,omitempty"`
}

type pluginFormState struct {
	Version string `json:"version"`
	Timeout string `json:"timeout"`
	Env     string `json:"env"`
	// Config is the raw YAML block of the fallback form.
	Config string `json:"config,omitempty"`
	// Fields carries the declared config keys of the structured form. Secrets
	// stay out: SecretRefs names a pure ${VAR} reference, SecretSet says a
	// literal value is stored (ADR 0267).
	Fields     map[string]any          `json:"fields,omitempty"`
	SecretRefs map[string]string       `json:"secret_refs,omitempty"`
	SecretSet  map[string]bool         `json:"secret_set,omitempty"`
	Undeclared []pluginUndeclaredField `json:"undeclared,omitempty"`
	Structured bool                    `json:"structured,omitempty"`
	// Draft controls survive a rejected form save only.
	draftModes map[string]string
	draftEnvs  map[string]string
}

type pluginUndeclaredField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type pluginSave struct {
	Hash string      `json:"hash"`
	Form *pluginForm `json:"form"`
	// Create marks a write from a create page; see manifestSave.
	Create bool `json:"create,omitempty"`
}

// pluginFileRow is one entry of the plugin configuration list.
type pluginFileRow struct {
	Name           string
	Path           string
	URL            string
	Version        string
	Timeout        string
	Error          string
	Program        string
	ProgramVersion string
	ProgramMissing bool
}

// compactDuration writes a duration in the units the files use: "5m", "1h30m",
// "90s". The form hands it back unchanged, so an untouched field keeps the
// spelling of the file.
func compactDuration(d time.Duration) string {
	if d == 0 {
		return ""
	}
	neg := d < 0
	if neg {
		d = -d
	}
	var b strings.Builder
	if h := d / time.Hour; h > 0 {
		fmt.Fprintf(&b, "%dh", h)
		d -= h * time.Hour
	}
	if m := d / time.Minute; m > 0 {
		fmt.Fprintf(&b, "%dm", m)
		d -= m * time.Minute
	}
	if d > 0 {
		// Seconds with a decimal read as the file does: 0.5s, not 500000000ns.
		b.WriteString(strconv.FormatFloat(float64(d)/float64(time.Second), 'f', -1, 64) + "s")
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// manifestFormFrom turns the parsed manifest into the form. It keeps every
// value raw, so no `${VAR}` is expanded.
func manifestFormFrom(f *fileConfig, downloadEnabled bool) *manifestFormState {
	st := &manifestFormState{
		Language:       f.Language,
		Timezone:       f.Timezone,
		Refresh:        compactDuration(time.Duration(f.Defaults.Refresh)),
		PreviewMaxAge:  compactDuration(time.Duration(f.PreviewMaxAge)),
		FirmwareUpdate: f.Firmware.Update,
		Log:            logForm{Console: f.Log.Console, File: f.Log.File},
		UI:             uiState{Hosts: append([]string{}, f.UI.Hosts...)},
	}
	if downloadEnabled {
		st.Download = &downloadState{}
	}
	if f.Download != nil {
		st.Download = &downloadState{
			Source:           f.Download.Source,
			Interval:         compactDuration(time.Duration(f.Download.Interval)),
			PluginInterval:   compactDuration(time.Duration(f.Download.PluginInterval)),
			FirmwareInterval: compactDuration(time.Duration(f.Download.FirmwareInterval)),
			PluginChannel:    f.Download.PluginChannel,
			FirmwareChannel:  f.Download.FirmwareChannel,
		}
	}
	return st
}

// readManifestState reads and parses the manifest for the editor. A file that
// does not parse still answers, so the page names the error.
func (s *Server) readManifestState(cfg *Config) (manifestState, error) {
	path := cfg.ManifestPath()
	data, err := os.ReadFile(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return manifestState{}, err
	}
	st := manifestState{Kind: "manifest", Path: relativePath(cfg, path),
		ReadOnly: !writableFor(cfg.ManifestPath()), Missing: missing}
	// A missing file has no hash: the empty string is what creates it
	// (ADR 0066, 0184). The hash of empty content would read as a stale file.
	if !missing {
		st.Hash = fileHash(data)
	}
	f, _, err := parseManifestDocument(data, cfg.Dir)
	if err != nil {
		st.Error = err.Error()
		if missing {
			st.Error = fmt.Sprintf("there is no %s", st.Path)
		}
		return st, nil
	}
	st.Format = f.Format
	st.FirmwarePin = strings.TrimSpace(f.Firmware.Version)
	if st.FirmwarePin != "" {
		st.FirmwarePin = "v" + strings.TrimPrefix(st.FirmwarePin, "v")
		st.DevicesToPin = devicesWithoutPin(cfg)
	}
	// A bare "download:" means the section is enabled with every default
	// (ADR 0060); the form mirrors that switch.
	st.Form = manifestFormFrom(f, f.Download != nil || hasKey(data, "download"))
	st.PasswordRef, st.PasswordSet = secretReference(f.UI.Password)
	if f.Download != nil {
		st.TokenRef, st.TokenSet = secretReference(f.Download.Token)
	}
	// A file that parses can still fail the loader, e.g. an unknown language.
	// The editor says so before a save answers with the hint (ADR 0184).
	if err := checkManifestDocument(data, cfg.Dir); err != nil {
		st.Error = err.Error()
	}
	return st, nil
}

// yamlDocumentRoot parses data into a document and returns its mapping root. An
// empty file starts a new mapping, so a save can create the file.
func yamlDocumentRoot(data []byte) (*yaml.Node, *yaml.Node, error) {
	var doc yaml.Node
	if len(bytes.TrimSpace(data)) > 0 {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, nil, err
		}
	}
	if doc.Kind == 0 {
		doc.Kind = yaml.DocumentNode
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
	}
	if len(doc.Content) == 0 {
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil, errors.New("the file is not a YAML mapping")
	}
	return &doc, root, nil
}

// replaceMappingValue writes a value under a key and keeps the comments of the
// key and of the value it replaces.
func replaceMappingValue(m *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		old := m.Content[i+1]
		if value.HeadComment == "" {
			value.HeadComment = old.HeadComment
		}
		if value.LineComment == "" {
			value.LineComment = old.LineComment
		}
		if value.FootComment == "" {
			value.FootComment = old.FootComment
		}
		m.Content[i+1] = value
		return
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

// ensureMapping returns the mapping under key, creates it, or replaces a null
// or scalar value with a mapping. The comments of the key survive.
func ensureMapping(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		node := m.Content[i+1]
		if node.Kind == yaml.MappingNode {
			return node
		}
		fresh := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map",
			HeadComment: node.HeadComment, LineComment: node.LineComment, FootComment: node.FootComment}
		m.Content[i+1] = fresh
		return fresh
	}
	fresh := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, fresh)
	return fresh
}

// setScalar writes a string under key. An empty value removes the key, so the
// default of the loader applies. An unchanged value stays untouched, which keeps
// its comments and its spelling.
func setScalar(m *yaml.Node, key, value string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		node := m.Content[i+1]
		if value == "" {
			if isNullNode(node) || node.Kind == yaml.ScalarNode && node.Value == "" {
				return false
			}
			removeMappingKey(m, key)
			return true
		}
		if node.Kind == yaml.ScalarNode && node.Value == value && node.Tag == "!!str" {
			return false
		}
		node.Kind, node.Tag, node.Value, node.Style = yaml.ScalarNode, "!!str", value, 0
		node.Content = nil
		return true
	}
	if value == "" {
		return false
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	return true
}

// setNestedScalar writes a string below a section, e.g. defaults.refresh. The
// section is created only when the value is not empty.
func setNestedScalar(root *yaml.Node, section, key, value string) {
	child := mappingValue(root, section)
	if child == nil || isNullNode(child) || child.Kind != yaml.MappingNode {
		if value == "" {
			return
		}
		child = ensureMapping(root, section)
	}
	setScalar(child, key, value)
}

// setSequence writes a list of strings under key. An empty list removes the
// key; an unchanged list stays untouched.
func setSequence(m *yaml.Node, key string, values []string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		node := m.Content[i+1]
		if node.Kind == yaml.SequenceNode && sameStrings(node, values) {
			return false
		}
		if len(values) == 0 {
			removeMappingKey(m, key)
			return true
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, v := range values {
			seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
		}
		replaceMappingValue(m, key, seq)
		return true
	}
	if len(values) == 0 {
		return false
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, v := range values {
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	replaceMappingValue(m, key, seq)
	return true
}

func sameStrings(node *yaml.Node, values []string) bool {
	if node == nil || node.Kind != yaml.SequenceNode {
		return len(values) == 0
	}
	if len(node.Content) != len(values) {
		return false
	}
	for i, v := range values {
		if node.Content[i].Value != v {
			return false
		}
	}
	return true
}

// normalizeHosts trims the host list and drops empty entries. The loader
// rejects a host with a scheme or a path, so the editor passes the values on.
func normalizeHosts(hosts []string) []string {
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if h = strings.TrimSpace(h); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// applyManifestForm writes the form into the document. It compares with the
// state the file had, so an untouched field keeps its exact text and comments.
func applyManifestForm(root *yaml.Node, want *manifestForm, have *manifestFormState) bool {
	changed := false
	if want.Language != have.Language {
		changed = setScalar(root, "language", want.Language) || changed
	}
	if want.Timezone != have.Timezone {
		changed = setScalar(root, "timezone", want.Timezone) || changed
	}
	if want.Refresh != have.Refresh {
		setNestedScalar(root, "defaults", "refresh", want.Refresh)
		changed = true
	}
	if want.PreviewMaxAge != have.PreviewMaxAge {
		changed = setScalar(root, "preview_max_age", want.PreviewMaxAge) || changed
	}
	if want.FirmwareUpdate != have.FirmwareUpdate {
		setNestedScalar(root, "firmware", "update", want.FirmwareUpdate)
		changed = true
	}
	if want.Log.Console != have.Log.Console || want.Log.File != have.Log.File {
		l := ensureMapping(root, "log")
		if want.Log.Console != have.Log.Console {
			changed = setScalar(l, "console", want.Log.Console) || changed
		}
		if want.Log.File != have.Log.File {
			changed = setScalar(l, "file", want.Log.File) || changed
		}
		if len(l.Content) == 0 {
			changed = removeMappingKey(root, "log") || changed
		}
	}
	switch {
	case want.Download == nil && have.Download == nil:
	case want.Download == nil:
		removeMappingKey(root, "download")
		changed = true
	default:
		d := ensureMapping(root, "download")
		if have.Download == nil || want.Download.Source != have.Download.Source {
			changed = setScalar(d, "source", want.Download.Source) || changed
		}
		if want.Clear["download.token"] {
			changed = removeMappingKey(d, "token") || changed
		} else if want.Download.Token != nil {
			changed = setScalar(d, "token", *want.Download.Token) || changed
		}
		if have.Download == nil || want.Download.Interval != have.Download.Interval {
			changed = setScalar(d, "interval", want.Download.Interval) || changed
		}
		if have.Download == nil || want.Download.PluginInterval != have.Download.PluginInterval {
			changed = setScalar(d, "plugin_interval", want.Download.PluginInterval) || changed
		}
		if have.Download == nil || want.Download.FirmwareInterval != have.Download.FirmwareInterval {
			changed = setScalar(d, "firmware_interval", want.Download.FirmwareInterval) || changed
		}
		if have.Download == nil || want.Download.PluginChannel != have.Download.PluginChannel {
			changed = setScalar(d, "plugin_channel", want.Download.PluginChannel) || changed
		}
		if have.Download == nil || want.Download.FirmwareChannel != have.Download.FirmwareChannel {
			changed = setScalar(d, "firmware_channel", want.Download.FirmwareChannel) || changed
		}
	}
	hosts := normalizeHosts(want.UI.Hosts)
	ui := mappingValue(root, "ui")
	if want.UI.Password != nil || want.Clear["ui.password"] || len(hosts) > 0 || ui != nil {
		u := ensureMapping(root, "ui")
		if want.Clear["ui.password"] {
			changed = removeMappingKey(u, "password") || changed
		} else if want.UI.Password != nil {
			changed = setScalar(u, "password", *want.UI.Password) || changed
		}
		if !sameStrings(mappingValue(u, "hosts"), hosts) {
			changed = setSequence(u, "hosts", hosts) || changed
		}
		if len(u.Content) == 0 {
			removeMappingKey(root, "ui")
		}
	}
	return changed
}

// mergeManifestForm writes the form into the current bytes and returns the new
// document. Comments and `${VAR}` references survive.
func mergeManifestForm(current []byte, want *manifestForm, have *manifestFormState) ([]byte, bool, error) {
	doc, root, err := yamlDocumentRoot(current)
	if err != nil {
		return nil, false, err
	}
	changed := applyManifestForm(root, want, have)
	if !changed {
		return current, false, nil
	}
	data, err := marshalDocument(doc)
	return data, true, err
}

// saveManifestState writes the manifest through the shared write rules. It
// answers the state after the write and, on failure, the status the caller
// answers.
func (s *Server) saveManifestState(cfg *Config, body manifestSave) (manifestState, int, error) {
	unlock := s.lockFile(cfg.ManifestPath())
	defer unlock()
	state, err := s.readManifestState(cfg)
	if err != nil {
		return state, http.StatusInternalServerError, err
	}
	if state.ReadOnly {
		return state, http.StatusForbidden, errConfigReadOnly
	}
	if body.Form == nil {
		return state, http.StatusBadRequest, errors.New("form missing")
	}
	current, err := readCurrentFile(cfg.ManifestPath(), body.Hash, "manifest")
	if err != nil {
		return state, conflictStatus(err), err
	}
	if body.Create && current.exists {
		return state, http.StatusConflict, &hashConflictError{
			msg:  "the manifest appeared on disk; read it again before saving",
			hash: fileHash(current.data),
		}
	}
	var data []byte
	if current.exists {
		if state.Form == nil {
			return state, http.StatusBadRequest, fmt.Errorf("the form cannot edit this file: %s", state.Error)
		}
		var changed bool
		data, changed, err = mergeManifestForm(current.data, body.Form, state.Form)
		if err != nil {
			return state, http.StatusBadRequest, err
		}
		if !changed {
			// The draft is the file itself; validate it before saying "saved".
			data = current.data
		}
	} else {
		// A missing manifest is created from the form, with format: 6.
		data, err = createManifestData(body.Form)
		if err != nil {
			return state, http.StatusBadRequest, err
		}
	}
	if err := checkManifestDocument(data, cfg.Dir); err != nil {
		return state, http.StatusBadRequest, err
	}
	if current.exists && bytes.Equal(current.data, data) {
		return state, 0, nil
	}
	if err := s.keepAndWrite(cfg, current, historyConfig, manifestHistoryLabel, data, "manifest"); err != nil {
		return state, writeStatus(err), err
	}
	next, err := s.readManifestState(cfg)
	if err != nil {
		return state, http.StatusInternalServerError, err
	}
	return next, 0, nil
}

// createManifestData writes a missing manifest from the form. A new instance
// needs format: 6, because the loader rejects a tree without it (ADR 0183).
func createManifestData(want *manifestForm) ([]byte, error) {
	doc, root, err := yamlDocumentRoot(nil)
	if err != nil {
		return nil, err
	}
	setFormat(root, FormatVersion)
	applyManifestForm(root, want, &manifestFormState{})
	return marshalDocument(doc)
}

// envText writes the env map as KEY=value lines, sorted by key.
func envText(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString("=")
		b.WriteString(env[k])
		b.WriteString("\n")
	}
	return b.String()
}

// parseEnvText reads one KEY=value per line. Empty lines and lines that start
// with # are comments; a value may contain further equals signs.
func parseEnvText(text string) (map[string]string, error) {
	env := map[string]string{}
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			return nil, fmt.Errorf("env line %d: expected KEY=value", i+1)
		}
		env[k] = strings.TrimSpace(v)
	}
	return env, nil
}

// pluginFormFrom turns a plugin file into the form: the env lines and either
// the declared config fields or the raw config block. A resolved `${VAR}` is
// never shown (ADR 0184, 0266).
func pluginFormFrom(data []byte, f *pluginFile, desc *plugin.Description) (*pluginFormState, error) {
	st := &pluginFormState{Version: f.Version, Timeout: compactDuration(time.Duration(f.Timeout)),
		Env: envText(f.Env)}
	if desc != nil && len(desc.Config) > 0 {
		st.Structured = true
		st.Fields, st.SecretRefs, st.SecretSet, st.Undeclared = pluginConfigFields(f.Config, desc.Config)
		return st, nil
	}
	_, root, err := yamlDocumentRoot(data)
	if err != nil {
		return nil, err
	}
	if node := mappingValue(root, "config"); node != nil && !isNullNode(node) {
		out, err := marshalDocument(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{node}})
		if err != nil {
			return nil, err
		}
		st.Config = string(out)
	}
	return st, nil
}

// setEnv writes the env block from its text form.
func setEnv(root *yaml.Node, text string) error {
	env, err := parseEnvText(text)
	if err != nil {
		return err
	}
	if len(env) == 0 {
		removeMappingKey(root, "env")
		return nil
	}
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, k := range sortedEnvKeys(env) {
		node.Content = append(node.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: env[k]})
	}
	replaceMappingValue(root, "env", node)
	return nil
}

func sortedEnvKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// setConfig writes the plugin's own YAML block from its text form.
func setConfig(root *yaml.Node, text string) error {
	if strings.TrimSpace(text) == "" {
		removeMappingKey(root, "config")
		return nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return err
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		removeMappingKey(root, "config")
		return nil
	}
	value := doc.Content[0]
	replaceMappingValue(root, "config", value)
	return nil
}

// applyPluginForm writes the form into the document, comparing with the state
// the file had so that an untouched block keeps its comments. A structured
// form edits only the declared config keys and keeps undeclared ones.
func applyPluginForm(root *yaml.Node, want *pluginForm, have *pluginFormState, desc *plugin.Description) (plugin.ConfigErrors, bool, error) {
	changed := false
	if want.Version != have.Version {
		changed = setScalar(root, "version", want.Version) || changed
	}
	if want.Timeout != have.Timeout {
		changed = setScalar(root, "timeout", want.Timeout) || changed
	}
	if normalizeText(want.Env) != normalizeText(have.Env) {
		if err := setEnv(root, want.Env); err != nil {
			return nil, false, err
		}
		changed = true
	}
	structured := want.Structured || want.Fields != nil
	if desc != nil && len(desc.Config) > 0 && structured {
		errs, fieldChanged := applyConfigFields(root, want.Fields, want.Clear, desc.Config)
		if len(errs) > 0 {
			return errs, false, nil
		}
		changed = changed || fieldChanged
		return nil, changed, nil
	}
	if normalizeText(want.Config) != normalizeText(have.Config) {
		if err := setConfig(root, want.Config); err != nil {
			return nil, false, err
		}
		changed = true
	}
	return nil, changed, nil
}

func normalizeText(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), " \t\n")
}

// mergePluginForm writes the form into the current bytes.
func mergePluginForm(current []byte, want *pluginForm, have *pluginFormState, desc *plugin.Description) ([]byte, bool, plugin.ConfigErrors, error) {
	doc, root, err := yamlDocumentRoot(current)
	if err != nil {
		return nil, false, nil, err
	}
	errs, changed, err := applyPluginForm(root, want, have, desc)
	if err != nil || len(errs) > 0 {
		return nil, false, errs, err
	}
	if !changed {
		return current, false, nil, nil
	}
	data, err := marshalDocument(doc)
	return data, true, nil, err
}

// readPluginState reads one plugin file for the editor. A missing file answers
// an empty form, so the editor can create it. desc turns the config block into
// declared form fields (ADR 0267).
func (s *Server) readPluginState(cfg *Config, name string, desc *plugin.Description) (pluginState, error) {
	if !validName(name) {
		return pluginState{}, fmt.Errorf("plugin name %q: only a-z, 0-9 and -", name)
	}
	path := cfg.PluginConfigPath(name)
	data, err := os.ReadFile(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return pluginState{}, err
	}
	st := pluginState{Kind: "plugin", Name: name, Path: relativePath(cfg, path),
		Missing: missing, ReadOnly: !writableFor(cfg.PluginConfigPath(name))}
	if !missing {
		st.Hash = fileHash(data)
	}
	st.Versions = pluginVersions(cfg.PluginsDir, name)
	f, err := parsePluginDocument(name, data)
	if err != nil {
		st.Error = err.Error()
		if missing {
			st.Error = ""
		}
		return st, nil
	}
	st.Form, err = pluginFormFrom(data, f, desc)
	if err != nil {
		st.Error = err.Error()
		return st, nil
	}
	st.Program, st.ProgramVersion = pluginProgram(cfg.PluginsDir, name, f.Version)
	st.ProgramMissing = st.Program == ""
	if err := checkPluginDocument(name, data); err != nil {
		st.Error = err.Error()
	}
	return st, nil
}

// savePluginState writes one plugin file through the shared write rules. A new
// file may name a plugin whose program is not there yet: the next plugin check
// installs a program the release ships, and a custom plugin arrives by hand
// (ADR 0197). The candidate config is validated before the write (ADR 0267).
func (s *Server) savePluginState(ctx context.Context, cfg *Config, name string, body pluginSave, desc *plugin.Description) (pluginState, int, error) {
	if !validName(name) {
		return pluginState{}, http.StatusBadRequest, fmt.Errorf("plugin name %q: only a-z, 0-9 and -", name)
	}
	unlock := s.lockFile(cfg.PluginConfigPath(name))
	defer unlock()
	state, err := s.readPluginState(cfg, name, desc)
	if err != nil {
		return state, http.StatusBadRequest, err
	}
	if state.ReadOnly {
		return state, http.StatusForbidden, errConfigReadOnly
	}
	if body.Form != nil && (body.Form.Structured || body.Form.Fields != nil) && desc == nil {
		return state, http.StatusBadRequest, errors.New("the plugin declaration is unavailable; reload the page and edit the YAML block")
	}
	current, err := readCurrentFile(cfg.PluginConfigPath(name), body.Hash, "plugin file")
	if err != nil {
		return state, conflictStatus(err), err
	}
	if body.Create && current.exists {
		return state, http.StatusConflict, &hashConflictError{
			msg:  "the plugin file appeared on disk; read it again before saving",
			hash: fileHash(current.data),
		}
	}
	if body.Form == nil {
		return state, http.StatusBadRequest, errors.New("form missing")
	}
	have := &pluginFormState{}
	if current.exists {
		if state.Form == nil {
			return state, http.StatusBadRequest, fmt.Errorf("the form cannot edit this file: %s", state.Error)
		}
		have = state.Form
	}
	data, changed, fieldErrs, err := mergePluginForm(current.data, body.Form, have, desc)
	if err != nil {
		return state, http.StatusBadRequest, err
	}
	if len(fieldErrs) > 0 {
		return state, http.StatusBadRequest, &configValidationError{Errors: fieldErrs}
	}
	if !changed && current.exists {
		// The draft is the file itself; validate it before saying "saved".
		data = current.data
	}
	if err := checkPluginDocument(name, data); err != nil {
		return state, http.StatusBadRequest, err
	}
	staged, err := parsePluginDocument(name, data)
	if err != nil {
		return state, http.StatusBadRequest, err
	}
	// Validation sees the expanded candidate, as Configure and checkEnvs do.
	expandedConfig, err := expandConfig(staged.Config)
	if err != nil {
		return state, http.StatusBadRequest, fmt.Errorf("config: %w", err)
	}
	if desc != nil {
		if errs := validateDeclaredConfig(expandedConfig, desc.Config); len(errs) > 0 {
			return state, http.StatusBadRequest, &configValidationError{Errors: errs}
		}
	}
	spec, specErr := pluginValidationSpec(cfg, name, staged)
	if specErr == nil {
		errs, supported, validateErr := s.widgets.ValidateConfig(ctx, spec, spec.Config)
		switch {
		case validateErr != nil && desc != nil:
			return state, http.StatusBadRequest, fmt.Errorf("config validation failed: %w", validateErr)
		case validateErr == nil && supported && len(errs) > 0:
			return state, http.StatusBadRequest, &configValidationError{Errors: errs}
		}
	} else if desc != nil {
		return state, http.StatusBadRequest, specErr
	}
	if current.exists && bytes.Equal(current.data, data) {
		return state, 0, nil
	}
	if err := s.keepAndWrite(cfg, current, historyPlugins, name, data, "plugin file"); err != nil {
		return state, writeStatus(err), err
	}
	next, err := s.readPluginState(cfg, name, desc)
	if err != nil {
		return state, http.StatusInternalServerError, err
	}
	return next, 0, nil
}

// readAllPluginStates lists config/plugins/ for the editor and the API. A file
// that does not parse stays listed with its error.
func (s *Server) readAllPluginStates(cfg *Config) ([]pluginState, error) {
	entries, err := os.ReadDir(cfg.PluginConfigDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []pluginState{}, nil
		}
		return nil, err
	}
	states := []pluginState{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		name, found := strings.CutSuffix(e.Name(), ".yaml")
		if !found {
			continue
		}
		st, err := s.readPluginState(cfg, name, nil)
		if err != nil {
			// A file with a name that is not an ident still breaks the load;
			// list it with its error, like the pages list (ADR 0184).
			st = pluginState{Kind: "plugin", Name: name,
				Path: relativePath(cfg, cfg.PluginConfigPath(name)), Error: err.Error()}
		}
		// The list is metadata, not the edit form. It never returns the raw
		// config block or env that may hold a literal secret (ADR 0267).
		if st.Form != nil {
			form := &pluginFormState{Version: st.Form.Version, Timeout: st.Form.Timeout}
			st.Form = form
		}
		states = append(states, st)
	}
	sort.Slice(states, func(i, j int) bool { return states[i].Name < states[j].Name })
	return states, nil
}

func pluginRows(states []pluginState) []pluginFileRow {
	rows := make([]pluginFileRow, 0, len(states))
	for _, st := range states {
		row := pluginFileRow{Name: st.Name, Path: st.Path, Version: st.Form.OrBlank().Version,
			Timeout: st.Form.OrBlank().Timeout,
			Program: st.Program, ProgramVersion: st.ProgramVersion, ProgramMissing: st.ProgramMissing,
			Error: st.Error, URL: "/ui/config/plugins/" + url.PathEscape(st.Name)}
		rows = append(rows, row)
	}
	return rows
}

// OrBlank keeps the row builder readable when a broken file has no form.
func (p *pluginFormState) OrBlank() *pluginFormState {
	if p == nil {
		return &pluginFormState{}
	}
	return p
}

// API handlers.

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	state, err := s.readManifestState(s.config())
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleSaveConfig(w http.ResponseWriter, r *http.Request) {
	var body manifestSave
	if err := decodeBody(w, r, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	state, status, err := s.saveManifestState(s.config(), body)
	if err != nil {
		writeSaveError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

// writeSaveError answers with the current hash on a conflict, like the page and
// plan API (ADR 0066, 0184).
func writeSaveError(w http.ResponseWriter, status int, err error) {
	var conflict *hashConflictError
	if errors.As(err, &conflict) {
		writeJSON(w, status, conflictAnswer{Error: conflict.msg, Hash: conflict.hash})
		return
	}
	writeAPIError(w, status, "%v", err)
}

func (s *Server) handlePluginConfigs(w http.ResponseWriter, r *http.Request) {
	states, err := s.readAllPluginStates(s.config())
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": states})
}

func (s *Server) handlePluginConfig(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	desc := s.pluginConfigDescription(r.Context(), name)
	state, err := s.readPluginState(s.config(), name, desc)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleSavePluginConfig(w http.ResponseWriter, r *http.Request) {
	var body pluginSave
	if err := decodeBody(w, r, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	name := r.PathValue("name")
	cfg := s.config()
	desc := s.pluginConfigDescription(r.Context(), name)
	state, status, err := s.savePluginState(r.Context(), cfg, name, body, desc)
	if err != nil {
		var invalid *configValidationError
		if errors.As(err, &invalid) {
			writeJSON(w, status, configValidationAnswer{
				Error: "configuration is invalid", ConfigErrors: invalid.Errors, Hash: state.Hash})
			return
		}
		writeSaveError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

// configValidationAnswer answers a rejected plugin config write. The config
// stays unchanged; config_errors binds messages to fields (ADR 0267).
type configValidationAnswer struct {
	Error        string               `json:"error"`
	ConfigErrors []plugin.ConfigError `json:"config_errors"`
	Hash         string               `json:"hash,omitempty"`
}

// handleDeletePluginConfig removes one plugin file with the delete rules of the
// page, plan, device and display type editors (ADR 0066, 0073, 0184): a stale
// hash answers 409, a read-only config/ answers 403, and a version goes under
// state/history/plugins/ before the remove.
func (s *Server) handleDeletePluginConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	name := r.PathValue("name")
	state, err := s.readPluginState(cfg, name, nil)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	if state.Missing {
		writeAPIError(w, http.StatusNotFound, "there is no such plugin file")
		return
	}
	if state.ReadOnly {
		writeAPIError(w, http.StatusForbidden, "%v", errConfigReadOnly)
		return
	}
	s.deleteFile(w, cfg, historyPlugins, name, cfg.PluginConfigPath(name), r.URL.Query().Get("hash"), "plugin file")
}
