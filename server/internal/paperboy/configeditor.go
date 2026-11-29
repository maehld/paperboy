package paperboy

import (
	"bytes"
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

	// storedSecretMarker stands in for a literal secret in the raw text the
	// editor shows and in a version of the manifest. A save puts the stored
	// value back, so the secret never leaves the server (ADR 0184).
	storedSecretMarker = "$PAPERBOY_STORED_SECRET"
)

// errConfigReadOnly answers a write to a read-only config directory. v4.1
// revisits the v4.0 decision: the editor detects the state instead of failing
// with a file system error (ADR 0184).
var errConfigReadOnly = errors.New("config/ is read-only on this instance: the manifest and the plugin files cannot be written")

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
// empty string still keeps it, because the form cannot tell "unchanged" from
// "cleared". The raw YAML removes a secret.
type manifestForm struct {
	Language        string        `json:"language"`
	Timezone        string        `json:"timezone"`
	Refresh         string        `json:"refresh"`
	FirmwareUpdate  string        `json:"firmware_update"`
	FirmwareVersion string        `json:"firmware_version"`
	Download        *downloadForm `json:"download"`
	UI              uiForm        `json:"ui"`
}

type downloadForm struct {
	Source          string  `json:"source"`
	Token           *string `json:"token"`
	Interval        string  `json:"interval"`
	PluginChannel   string  `json:"plugin_channel"`
	FirmwareChannel string  `json:"firmware_channel"`
}

type uiForm struct {
	Password *string  `json:"password"`
	Hosts    []string `json:"hosts"`
}

// manifestFormState is the form as the API reads it: durations in the compact
// form of the file, without a secret value.
type manifestFormState struct {
	Language        string         `json:"language"`
	Timezone        string         `json:"timezone"`
	Refresh         string         `json:"refresh"`
	FirmwareUpdate  string         `json:"firmware_update"`
	FirmwareVersion string         `json:"firmware_version"`
	Download        *downloadState `json:"download,omitempty"`
	UI              uiState        `json:"ui"`
}

type downloadState struct {
	Source          string `json:"source"`
	Interval        string `json:"interval"`
	PluginChannel   string `json:"plugin_channel"`
	FirmwareChannel string `json:"firmware_channel"`
}

type uiState struct {
	Hosts []string `json:"hosts"`
}

// manifestState is the answer of GET /api/config and of a successful write.
type manifestState struct {
	Kind   string             `json:"kind"`
	Path   string             `json:"path"`
	Hash   string             `json:"hash"`
	YAML   string             `json:"yaml"`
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
	// Redacted says that YAML shows a marker instead of a stored literal
	// secret; a save with the marker keeps the value (ADR 0184).
	Redacted bool `json:"redacted,omitempty"`
}

// manifestSave is the body of a manifest write: the form with the hash of the
// file the editor read, or the raw text.
type manifestSave struct {
	Hash string        `json:"hash"`
	Form *manifestForm `json:"form"`
	YAML *string       `json:"yaml"`
}

// pluginForm is the editable part of one plugin file.
type pluginForm struct {
	Version string `json:"version"`
	Timeout string `json:"timeout"`
	// Env is one KEY=value per line; Config is the plugin's own YAML block.
	Env    string `json:"env"`
	Config string `json:"config"`
}

// manifestSaveForm turns a read state into the body of a form save: the
// secrets stay nil, so an unchanged save keeps them.
func manifestSaveForm(st *manifestFormState) *manifestForm {
	if st == nil {
		return &manifestForm{}
	}
	f := &manifestForm{Language: st.Language, Timezone: st.Timezone, Refresh: st.Refresh,
		FirmwareUpdate: st.FirmwareUpdate, FirmwareVersion: st.FirmwareVersion,
		UI: uiForm{Hosts: append([]string{}, st.UI.Hosts...)}}
	if st.Download != nil {
		f.Download = &downloadForm{Source: st.Download.Source, Interval: st.Download.Interval,
			PluginChannel: st.Download.PluginChannel, FirmwareChannel: st.Download.FirmwareChannel}
	}
	return f
}

// pluginSaveForm turns a read plugin state into the body of a form save.
func pluginSaveForm(st *pluginFormState) *pluginForm {
	if st == nil {
		return &pluginForm{}
	}
	return &pluginForm{Version: st.Version, Timeout: st.Timeout, Env: st.Env, Config: st.Config}
}

// pluginState is the answer of GET /api/config/plugins/{name}.
type pluginState struct {
	Kind    string           `json:"kind"`
	Name    string           `json:"name"`
	Path    string           `json:"path"`
	Hash    string           `json:"hash"`
	YAML    string           `json:"yaml"`
	Form    *pluginFormState `json:"form,omitempty"`
	Error   string           `json:"error,omitempty"`
	Missing bool             `json:"missing,omitempty"`
	// ReadOnly says that config/ takes no write; a save answers 403.
	ReadOnly bool `json:"read_only"`
	// Program is the program the resolver would start. A new file is only
	// created when it resolves (ADR 0184).
	Program        string `json:"program,omitempty"`
	ProgramVersion string `json:"program_version,omitempty"`
	ProgramMissing bool   `json:"program_missing,omitempty"`
}

type pluginFormState struct {
	Version string `json:"version"`
	Timeout string `json:"timeout"`
	Env     string `json:"env"`
	Config  string `json:"config"`
}

type pluginSave struct {
	Hash string      `json:"hash"`
	Form *pluginForm `json:"form"`
	YAML *string     `json:"yaml"`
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
	if s := d / time.Second; s > 0 {
		fmt.Fprintf(&b, "%ds", s)
		d -= s * time.Second
	}
	if d > 0 {
		if b.Len() == 0 {
			b.WriteString(d.String())
		} else {
			b.WriteString(strconv.FormatInt(int64(d), 10) + "ns")
		}
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// manifestFormFrom turns the parsed manifest into the form. It keeps every
// value raw, so no `${VAR}` is expanded.
func manifestFormFrom(f *fileConfig) *manifestFormState {
	st := &manifestFormState{
		Language:        f.Language,
		Timezone:        f.Timezone,
		Refresh:         compactDuration(time.Duration(f.Defaults.Refresh)),
		FirmwareUpdate:  f.Firmware.Update,
		FirmwareVersion: f.Firmware.Version,
		UI:              uiState{Hosts: append([]string{}, f.UI.Hosts...)},
	}
	if f.Download != nil {
		st.Download = &downloadState{
			Source:          f.Download.Source,
			Interval:        compactDuration(time.Duration(f.Download.Interval)),
			PluginChannel:   f.Download.PluginChannel,
			FirmwareChannel: f.Download.FirmwareChannel,
		}
	}
	return st
}

// readManifestState reads and parses the manifest for the editor. A file that
// does not parse still answers, so the raw tab can repair it.
func (s *Server) readManifestState(cfg *Config) (manifestState, error) {
	path := cfg.ManifestPath()
	data, err := os.ReadFile(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return manifestState{}, err
	}
	st := manifestState{Kind: "manifest", Path: relativePath(cfg, path), Hash: fileHash(data),
		YAML: string(data), ReadOnly: !writableFor(cfg.ManifestPath())}
	if redacted, changed := redactManifestSecrets(data); changed {
		st.YAML, st.Redacted = redacted, true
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
	st.Form = manifestFormFrom(f)
	st.PasswordRef, st.PasswordSet = secretReference(f.UI.Password)
	if f.Download != nil {
		st.TokenRef, st.TokenSet = secretReference(f.Download.Token)
	}
	return st, nil
}

// redactManifestSecrets replaces a stored literal secret with
// storedSecretMarker, so neither the API nor the page echoes it. A pure
// `${VAR}` reference stays as it is: the reference is not the secret. The
// boolean says that the text changed (ADR 0184).
func redactManifestSecrets(data []byte) (string, bool) {
	doc, root, err := yamlDocumentRoot(data)
	if err != nil {
		return string(data), false
	}
	changed := false
	redact := func(section, key string) {
		m := root
		if section != "" {
			m = mappingValue(root, section)
		}
		if m == nil {
			return
		}
		node := mappingValue(m, key)
		if node == nil || node.Kind != yaml.ScalarNode || node.Value == "" {
			return
		}
		if referencePattern.MatchString(node.Value) {
			return
		}
		node.Value, node.Tag, node.Style = storedSecretMarker, "!!str", 0
		changed = true
	}
	redact("ui", "password")
	redact("download", "token")
	if !changed {
		return string(data), false
	}
	out, err := marshalDocument(doc)
	if err != nil {
		return string(data), false
	}
	return string(out), true
}

// restoreManifestSecrets puts the stored value back where the raw text carries
// the marker. A literal secret is therefore edited as a marker, never as
// itself (ADR 0184).
func restoreManifestSecrets(cfg *Config, data []byte) ([]byte, error) {
	if !bytes.Contains(data, []byte(storedSecretMarker)) {
		return data, nil
	}
	current, err := os.ReadFile(cfg.ManifestPath())
	if err != nil {
		return nil, errors.New("the file keeps a stored secret that is not readable; type the secret again")
	}
	doc, root, err := yamlDocumentRoot(data)
	if err != nil {
		return nil, err
	}
	_, currentRoot, err := yamlDocumentRoot(current)
	if err != nil {
		return nil, fmt.Errorf("cannot read the stored secret: %w", err)
	}
	var failed bool
	restore := func(section, key string) {
		m := root
		cur := currentRoot
		if section != "" {
			m = mappingValue(root, section)
			cur = mappingValue(currentRoot, section)
		}
		if m == nil || cur == nil {
			failed = true
			return
		}
		node := mappingValue(m, key)
		if node == nil || node.Value != storedSecretMarker {
			return
		}
		stored := mappingValue(cur, key)
		if stored == nil || stored.Value == "" || stored.Value == storedSecretMarker {
			failed = true
			return
		}
		node.Value, node.Tag, node.Style = stored.Value, "!!str", 0
	}
	restore("ui", "password")
	restore("download", "token")
	if failed {
		return nil, errors.New("the stored secret is gone; type the secret again instead of the marker")
	}
	return marshalDocument(doc)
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
func setScalar(m *yaml.Node, key, value string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		node := m.Content[i+1]
		if value == "" {
			if isNullNode(node) || node.Kind == yaml.ScalarNode && node.Value == "" {
				return
			}
			removeMappingKey(m, key)
			return
		}
		if node.Kind == yaml.ScalarNode && node.Value == value && node.Tag == "!!str" {
			return
		}
		node.Kind, node.Tag, node.Value, node.Style = yaml.ScalarNode, "!!str", value, 0
		node.Content = nil
		return
	}
	if value == "" {
		return
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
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
func setSequence(m *yaml.Node, key string, values []string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		node := m.Content[i+1]
		if node.Kind == yaml.SequenceNode && sameStrings(node, values) {
			return
		}
		if len(values) == 0 {
			removeMappingKey(m, key)
			return
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, v := range values {
			seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
		}
		replaceMappingValue(m, key, seq)
		return
	}
	if len(values) == 0 {
		return
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, v := range values {
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	replaceMappingValue(m, key, seq)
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
func applyManifestForm(root *yaml.Node, want *manifestForm, have *manifestFormState) {
	if want.Language != have.Language {
		setScalar(root, "language", want.Language)
	}
	if want.Timezone != have.Timezone {
		setScalar(root, "timezone", want.Timezone)
	}
	if want.Refresh != have.Refresh {
		setNestedScalar(root, "defaults", "refresh", want.Refresh)
	}
	if want.FirmwareUpdate != have.FirmwareUpdate {
		setNestedScalar(root, "firmware", "update", want.FirmwareUpdate)
	}
	if want.FirmwareVersion != have.FirmwareVersion {
		setNestedScalar(root, "firmware", "version", want.FirmwareVersion)
	}
	switch {
	case want.Download == nil && have.Download == nil:
	case want.Download == nil:
		removeMappingKey(root, "download")
	default:
		d := ensureMapping(root, "download")
		if have.Download == nil || want.Download.Source != have.Download.Source {
			setScalar(d, "source", want.Download.Source)
		}
		if want.Download.Token != nil {
			setScalar(d, "token", *want.Download.Token)
		}
		if have.Download == nil || want.Download.Interval != have.Download.Interval {
			setScalar(d, "interval", want.Download.Interval)
		}
		if have.Download == nil || want.Download.PluginChannel != have.Download.PluginChannel {
			setScalar(d, "plugin_channel", want.Download.PluginChannel)
		}
		if have.Download == nil || want.Download.FirmwareChannel != have.Download.FirmwareChannel {
			setScalar(d, "firmware_channel", want.Download.FirmwareChannel)
		}
	}
	hosts := normalizeHosts(want.UI.Hosts)
	ui := mappingValue(root, "ui")
	if want.UI.Password != nil || len(hosts) > 0 || ui != nil {
		u := ensureMapping(root, "ui")
		if want.UI.Password != nil {
			setScalar(u, "password", *want.UI.Password)
		}
		if !sameStrings(mappingValue(u, "hosts"), hosts) {
			setSequence(u, "hosts", hosts)
		}
	}
}

// mergeManifestForm writes the form into the current bytes and returns the new
// document. Comments and `${VAR}` references survive.
func mergeManifestForm(current []byte, want *manifestForm, have *manifestFormState) ([]byte, error) {
	doc, root, err := yamlDocumentRoot(current)
	if err != nil {
		return nil, err
	}
	applyManifestForm(root, want, have)
	return marshalDocument(doc)
}

// saveManifestState writes the manifest through the shared write rules. It
// answers the state after the write and, on failure, the status the caller
// answers.
func (s *Server) saveManifestState(cfg *Config, body manifestSave) (manifestState, int, error) {
	state, err := s.readManifestState(cfg)
	if err != nil {
		return state, http.StatusInternalServerError, err
	}
	if state.ReadOnly {
		return state, http.StatusForbidden, errConfigReadOnly
	}
	current, err := readCurrentFile(cfg.ManifestPath(), body.Hash, "manifest")
	if err != nil {
		return state, conflictStatus(err), err
	}
	var data []byte
	switch {
	case body.YAML != nil && body.Form != nil:
		return state, http.StatusBadRequest, errors.New("send either the form or the raw YAML, not both")
	case body.YAML != nil:
		data = []byte(*body.YAML)
		if data, err = restoreManifestSecrets(cfg, data); err != nil {
			return state, http.StatusBadRequest, err
		}
	case body.Form != nil:
		if !current.exists {
			return state, http.StatusBadRequest, errors.New("there is no config/paperboy.yaml; save the raw YAML first")
		}
		if state.Form == nil {
			return state, http.StatusBadRequest, fmt.Errorf("the form cannot edit this file: %s", state.Error)
		}
		data, err = mergeManifestForm(current.data, body.Form, state.Form)
		if err != nil {
			return state, http.StatusBadRequest, err
		}
	default:
		return state, http.StatusBadRequest, errors.New("nothing to save: send form or yaml")
	}
	if err := checkManifestDocument(data, cfg.Dir); err != nil {
		return state, http.StatusBadRequest, err
	}
	if current.exists && bytes.Equal(current.data, data) {
		return state, 0, nil
	}
	if current.exists {
		if err := s.recordHistory(cfg, historyConfig, manifestHistoryLabel, current.data, historySourceUI); err != nil {
			return state, http.StatusInternalServerError, fmt.Errorf("cannot keep a version of the manifest: %w", err)
		}
	}
	if err := writeAtomic(cfg.ManifestPath(), data); err != nil {
		return state, writeStatus(err), err
	}
	next, err := s.readManifestState(cfg)
	if err != nil {
		return state, http.StatusInternalServerError, err
	}
	return next, 0, nil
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

// pluginFormFrom turns a plugin file into the form: the env lines and the
// config block as the YAML they are, both without a resolved `${VAR}`.
func pluginFormFrom(data []byte, f *pluginFile) (*pluginFormState, error) {
	st := &pluginFormState{Version: f.Version, Timeout: compactDuration(time.Duration(f.Timeout)),
		Env: envText(f.Env)}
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
// the file had so that an untouched block keeps its comments.
func applyPluginForm(root *yaml.Node, want *pluginForm, have *pluginFormState) error {
	if want.Version != have.Version {
		setScalar(root, "version", want.Version)
	}
	if want.Timeout != have.Timeout {
		setScalar(root, "timeout", want.Timeout)
	}
	if normalizeText(want.Env) != normalizeText(have.Env) {
		if err := setEnv(root, want.Env); err != nil {
			return err
		}
	}
	if normalizeText(want.Config) != normalizeText(have.Config) {
		if err := setConfig(root, want.Config); err != nil {
			return err
		}
	}
	return nil
}

func normalizeText(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), " \t\n")
}

// mergePluginForm writes the form into the current bytes.
func mergePluginForm(current []byte, want *pluginForm, have *pluginFormState) ([]byte, error) {
	doc, root, err := yamlDocumentRoot(current)
	if err != nil {
		return nil, err
	}
	if err := applyPluginForm(root, want, have); err != nil {
		return nil, err
	}
	return marshalDocument(doc)
}

// readPluginState reads one plugin file for the editor. A missing file answers
// an empty form, so the editor can create it.
func (s *Server) readPluginState(cfg *Config, name string) (pluginState, error) {
	if !validName(name) {
		return pluginState{}, fmt.Errorf("plugin name %q: only a-z, 0-9 and -", name)
	}
	path := cfg.PluginConfigPath(name)
	data, err := os.ReadFile(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return pluginState{}, err
	}
	st := pluginState{Kind: "plugin", Name: name, Path: relativePath(cfg, path), Hash: fileHash(data),
		YAML: string(data), Missing: missing, ReadOnly: !writableFor(cfg.PluginConfigPath(name))}
	f, err := parsePluginDocument(name, data)
	if err != nil {
		st.Error = err.Error()
		if missing {
			st.Error = ""
		}
		return st, nil
	}
	st.Form, err = pluginFormFrom(data, f)
	if err != nil {
		st.Error = err.Error()
		return st, nil
	}
	st.Program, st.ProgramVersion = pluginProgram(cfg.PluginsDir, name, f.Version)
	st.ProgramMissing = st.Program == ""
	return st, nil
}

// savePluginState writes one plugin file through the shared write rules. A new
// file needs a name that resolves to a program, because a file without a
// program only draws a notice (ADR 0184).
func (s *Server) savePluginState(cfg *Config, name string, body pluginSave) (pluginState, int, error) {
	state, err := s.readPluginState(cfg, name)
	if err != nil {
		return state, http.StatusBadRequest, err
	}
	if state.ReadOnly {
		return state, http.StatusForbidden, errConfigReadOnly
	}
	current, err := readCurrentFile(cfg.PluginConfigPath(name), body.Hash, "plugin file")
	if err != nil {
		return state, conflictStatus(err), err
	}
	var data []byte
	switch {
	case body.YAML != nil && body.Form != nil:
		return state, http.StatusBadRequest, errors.New("send either the form or the raw YAML, not both")
	case body.YAML != nil:
		data = []byte(*body.YAML)
	case body.Form != nil:
		have := &pluginFormState{}
		if current.exists {
			if state.Form == nil {
				return state, http.StatusBadRequest, fmt.Errorf("the form cannot edit this file: %s", state.Error)
			}
			have = state.Form
		}
		data, err = mergePluginForm(current.data, body.Form, have)
		if err != nil {
			return state, http.StatusBadRequest, err
		}
	default:
		return state, http.StatusBadRequest, errors.New("nothing to save: send form or yaml")
	}
	f, err := parsePluginDocument(name, data)
	if err != nil {
		return state, http.StatusBadRequest, err
	}
	if err := checkPluginDocument(name, data); err != nil {
		return state, http.StatusBadRequest, err
	}
	if !current.exists {
		if program, _ := pluginProgram(cfg.PluginsDir, name, f.Version); program == "" {
			return state, http.StatusBadRequest, fmt.Errorf(
				"plugin %q is not resolvable: put %s or %s-v<version> into bin/plugins or onto PATH before creating its file",
				name, name, name)
		}
	}
	if current.exists && bytes.Equal(current.data, data) {
		return state, 0, nil
	}
	if current.exists {
		if err := s.recordHistory(cfg, historyPlugins, name, current.data, historySourceUI); err != nil {
			return state, http.StatusInternalServerError, fmt.Errorf("cannot keep a version of the plugin file: %w", err)
		}
	}
	if err := writeAtomic(cfg.PluginConfigPath(name), data); err != nil {
		return state, writeStatus(err), err
	}
	next, err := s.readPluginState(cfg, name)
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
		st, err := s.readPluginState(cfg, name)
		if err != nil {
			continue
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

// historySummary counts the versions of one object and names the newest one,
// for the title line of an editor (ADR 0184).
func (s *Server) historySummary(cfg *Config, kind, label string) (int, string) {
	versions, err := historyVersions(cfg, kind, label, timezoneOf(cfg))
	if err != nil || len(versions) == 0 {
		return 0, ""
	}
	return len(versions), versions[0].TimeText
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
	state, err := s.readPluginState(s.config(), r.PathValue("name"))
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
	state, status, err := s.savePluginState(s.config(), r.PathValue("name"), body)
	if err != nil {
		writeSaveError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}
