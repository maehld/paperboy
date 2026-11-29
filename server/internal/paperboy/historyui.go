package paperboy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/plan"
)

// The history view restores what Paperboy wrote (ADR 0184). It lists the
// versions of one object, opens one read-only and writes a chosen version back
// through the same rules as an editor save: validate, hash check, atomic
// replace and a version of the content it overwrites. A restore is itself an
// undoable write.

// historyKindOrder lists the kinds the view shows, in the order of the page.
var historyKindOrder = []string{historyConfig, historyPlugins, historyPages, historyPlans, historyDevices, historyDisplays}

// historyKindTitle names a kind for the view.
func historyKindTitle(kind string) string {
	switch kind {
	case historyConfig:
		return "Manifest"
	case historyPlugins:
		return "Plugin files"
	case historyPages:
		return "Pages"
	case historyPlans:
		return "Plans"
	case historyDevices:
		return "Devices"
	case historyDisplays:
		return "Display types"
	}
	return kind
}

func historyKindValid(kind string) bool {
	for _, k := range historyKindOrder {
		if k == kind {
			return true
		}
	}
	return false
}

// historyTargetPath names the file a version belongs to. The label comes from a
// history directory and is validated here, so a restore never writes outside
// the instance.
func historyTargetPath(cfg *Config, kind, label string) (string, string, error) {
	switch kind {
	case historyConfig:
		if label != manifestHistoryLabel {
			return "", "", fmt.Errorf("there is no manifest called %q", label)
		}
		return cfg.ManifestPath(), "manifest", nil
	case historyPlugins:
		if !validName(label) {
			return "", "", fmt.Errorf("plugin name %q: only a-z, 0-9 and -", label)
		}
		return cfg.PluginConfigPath(label), "plugin file", nil
	case historyPages:
		name, file, ok := pageFileParts(label + ".yaml")
		if !ok {
			return "", "", fmt.Errorf("page file %q: only a-z, 0-9, - and one .", label)
		}
		path, err := pageFilePath(cfg.Pages, name, file)
		return path, "page", err
	case historyPlans:
		path, err := planFilePath(cfg.Plans, label)
		return path, "plan", err
	case historyDevices:
		path, err := deviceFilePath(cfg.DevicesDir, label)
		return path, "device", err
	case historyDisplays:
		path, err := displayFilePath(cfg.DisplaysDir, label)
		return path, "display type", err
	}
	return "", "", fmt.Errorf("unknown history kind %q", kind)
}

// historyObject is one object with versions, for the overview.
type historyObject struct {
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	Label      string    `json:"label"`
	Path       string    `json:"path"`
	Noun       string    `json:"noun"`
	Versions   int       `json:"versions"`
	Newest     time.Time `json:"newest"`
	NewestText string    `json:"newest_text"`
	Sources    string    `json:"sources"`
	Orphan     bool      `json:"orphan"`
	URL        string    `json:"url"`
}

// historyOpenURL names the editor of an object whose file exists.
func historyOpenURL(kind, label string) string {
	switch kind {
	case historyConfig:
		return "/ui/config"
	case historyPlugins:
		return "/ui/config/plugins/" + url.PathEscape(label)
	case historyPages:
		name, file, ok := pageFileParts(label + ".yaml")
		if !ok {
			return ""
		}
		if file == "" {
			return "/ui/pages/" + url.PathEscape(name)
		}
		return "/ui/pages/" + url.PathEscape(name) + "?file=" + url.QueryEscape(file)
	case historyPlans:
		return "/ui/plans/" + url.PathEscape(label)
	case historyDevices:
		return "/ui/devices/" + url.PathEscape(label)
	case historyDisplays:
		return "/ui/display-types/" + url.PathEscape(label)
	}
	return ""
}

// historyVersion is one kept version. Content is read on demand.
type historyVersion struct {
	Stamp     string    `json:"version"`
	Time      time.Time `json:"time"`
	TimeText  string    `json:"time_text"`
	Source    string    `json:"source"`
	Path      string    `json:"path"`
	Hash      string    `json:"hash"`
	Short     string    `json:"short"`
	Available bool      `json:"available"`
	URL       string    `json:"url,omitempty"`
	Content   []byte    `json:"-"`
}

// shortHash is the first twelve characters, enough to compare two versions by
// eye.
func shortHash(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}

func validHistoryStamp(stamp string) bool {
	if stamp == "" {
		return false
	}
	for _, r := range stamp {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// historyVersions lists the versions of one object, newest first.
func historyVersions(cfg *Config, kind, label string, loc *time.Location) ([]historyVersion, error) {
	dir := historyDir(cfg, kind, label)
	names, err := historyMetas(dir)
	if err != nil {
		return nil, err
	}
	versions := make([]historyVersion, 0, len(names))
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var m historyMeta
		if err := json.Unmarshal(raw, &m); err != nil {
			continue
		}
		stamp := strings.TrimSuffix(name, ".json")
		v := historyVersion{Stamp: stamp, Time: m.Time, Source: m.Source, Path: m.Path,
			Hash: m.Hash, Short: shortHash(m.Hash)}
		if loc == nil {
			loc = time.UTC
		}
		v.TimeText = m.Time.In(loc).Format("2006-01-02 15:04")
		if _, err := os.Stat(filepath.Join(dir, stamp+".yaml")); err == nil {
			v.Available = true
		}
		v.URL = historyVersionURL(kind, label, stamp)
		versions = append(versions, v)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i].Stamp > versions[j].Stamp })
	return versions, nil
}

func historyVersionURL(kind, label, stamp string) string {
	return historyURL(kind, label) + "?version=" + url.QueryEscape(stamp)
}

func historyURL(kind, label string) string {
	return "/ui/history/" + url.PathEscape(kind) + "/" + url.PathEscape(label)
}

// readHistoryVersion reads one version with its content.
func readHistoryVersion(cfg *Config, kind, label, stamp string, loc *time.Location) (historyVersion, error) {
	if !validHistoryStamp(stamp) {
		return historyVersion{}, fmt.Errorf("version %q: expected the number of the version", stamp)
	}
	dir := historyDir(cfg, kind, label)
	raw, err := os.ReadFile(filepath.Join(dir, stamp+".json"))
	if err != nil {
		return historyVersion{}, err
	}
	var m historyMeta
	if err := json.Unmarshal(raw, &m); err != nil {
		return historyVersion{}, fmt.Errorf("version %s: %w", stamp, err)
	}
	content, err := os.ReadFile(filepath.Join(dir, stamp+".yaml"))
	if err != nil {
		return historyVersion{}, err
	}
	if loc == nil {
		loc = time.UTC
	}
	return historyVersion{Stamp: stamp, Time: m.Time, TimeText: m.Time.In(loc).Format("2006-01-02 15:04"),
		Source: m.Source, Path: m.Path, Hash: m.Hash, Short: shortHash(m.Hash), Available: true,
		URL: historyVersionURL(kind, label, stamp), Content: content}, nil
}

// historyObjects lists every object with versions, including one whose file is
// gone. The overview and the System page use it.
func historyObjects(cfg *Config) ([]historyObject, error) {
	loc := timezoneOf(cfg)
	objects := []historyObject{}
	for _, kind := range historyKindOrder {
		entries, err := os.ReadDir(filepath.Join(cfg.HistoryDir, kind))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		if kind == historyConfig {
			// The manifest versions sit directly under state/history/config/
			// (ADR 0183, 0184).
			target, _, _ := historyTargetPath(cfg, kind, manifestHistoryLabel)
			if versions, err := historyVersions(cfg, kind, manifestHistoryLabel, loc); err == nil && len(versions) > 0 {
				objects = append(objects, historyObjectFor(cfg, kind, manifestHistoryLabel, target, versions))
			}
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			label := e.Name()
			target, _, err := historyTargetPath(cfg, kind, label)
			if err != nil {
				continue
			}
			versions, err := historyVersions(cfg, kind, label, loc)
			if err != nil || len(versions) == 0 {
				continue
			}
			objects = append(objects, historyObjectFor(cfg, kind, label, target, versions))
		}
	}
	sort.Slice(objects, func(i, j int) bool {
		if objects[i].Kind != objects[j].Kind {
			return historyKindIndex(objects[i].Kind) < historyKindIndex(objects[j].Kind)
		}
		return objects[i].Label < objects[j].Label
	})
	return objects, nil
}

// historyObjectFor builds one overview row.
func historyObjectFor(cfg *Config, kind, label, target string, versions []historyVersion) historyObject {
	_, noun, _ := historyTargetPath(cfg, kind, label)
	obj := historyObject{Kind: kind, Title: historyKindTitle(kind), Label: label,
		Path: relativePath(cfg, target), Noun: noun, Versions: len(versions),
		Newest: versions[0].Time, NewestText: versions[0].TimeText,
		Sources: historySources(versions), URL: historyURL(kind, label)}
	_, statErr := os.Stat(target)
	obj.Orphan = errors.Is(statErr, fs.ErrNotExist)
	return obj
}

func historyKindIndex(kind string) int {
	for i, k := range historyKindOrder {
		if k == kind {
			return i
		}
	}
	return len(historyKindOrder)
}

// historySources names the sources of the versions once each, e.g. "ui, migration".
func historySources(versions []historyVersion) string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range versions {
		if v.Source == "" || seen[v.Source] {
			continue
		}
		seen[v.Source] = true
		out = append(out, v.Source)
	}
	return strings.Join(out, ", ")
}

// displayHistoryVersion redacts a stored literal secret in a manifest version
// before the page or the API shows it. The restore keeps the raw bytes (ADR
// 0184).
func displayHistoryVersion(kind string, v historyVersion) historyVersion {
	if kind == historyConfig {
		v.Content = []byte(historyYAML(kind, v.Content))
	}
	return v
}

// validateHistoryData checks bytes as the runtime reads that kind of file, so a
// restore never writes a file the loader rejects.
func validateHistoryData(cfg *Config, kind, label string, data []byte) error {
	switch kind {
	case historyConfig:
		return checkManifestDocument(data, cfg.Dir)
	case historyPlugins:
		return checkPluginDocument(label, data)
	case historyPages:
		if _, file, ok := pageFileParts(label + ".yaml"); !ok {
			return fmt.Errorf("page file %q is not a page name", label)
		} else if file == "" {
			if _, err := page.Parse(bytes.NewReader(data)); err != nil {
				return fmt.Errorf("config/pages/%s.yaml: %w", label, err)
			}
			return nil
		} else if _, err := page.ParseVariant(bytes.NewReader(data)); err != nil {
			return fmt.Errorf("config/pages/%s.yaml: %w", label, err)
		}
		return nil
	case historyPlans:
		if _, err := plan.Parse(bytes.NewReader(data), timezoneOf(cfg)); err != nil {
			return fmt.Errorf("config/plans/%s.yaml: %w", label, err)
		}
		return nil
	case historyDevices:
		f, err := parseDeviceFile(data)
		if err != nil {
			return fmt.Errorf("config/devices/%s.yaml: %w", label, err)
		}
		if err := f.validate(label); err != nil {
			return err
		}
		// The self-contained checks of the loader: protocol, MAC, refresh,
		// power, rotation, plan and actions. A missing display type stays
		// allowed, because the loader marks that device with a Problem
		// (ADR 0079, 0184).
		dev := f.device(label)
		if err := cfg.normalizeDevice(&dev); err != nil {
			return err
		}
		if p, ok := cfg.Profiles[dev.Profile]; ok {
			return checkDeviceRotation(&dev, p)
		}
		return nil
	case historyDisplays:
		f, err := parseDisplayFile(data)
		if err != nil {
			return fmt.Errorf("config/displays/%s.yaml: %w", label, err)
		}
		if err := f.check(label); err != nil {
			return err
		}
		p := f.profile()
		return validateProfile(label, &p)
	}
	return fmt.Errorf("unknown history kind %q", kind)
}

// restoreHistoryVersion writes one kept version back through the normal write
// path. A stale hash is a conflict, and the content it replaces becomes a
// version of its own, so a restore can be undone.
func (s *Server) restoreHistoryVersion(cfg *Config, kind, label, stamp, hash string) (historyVersion, int, error) {
	target, noun, err := historyTargetPath(cfg, kind, label)
	if err != nil {
		return historyVersion{}, http.StatusBadRequest, err
	}
	if !validHistoryStamp(stamp) {
		return historyVersion{}, http.StatusBadRequest, fmt.Errorf("version %q: expected the number of the version", stamp)
	}
	version, err := readHistoryVersion(cfg, kind, label, stamp, timezoneOf(cfg))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return version, http.StatusNotFound, fmt.Errorf("there is no version %s of %s", stamp, label)
		}
		return version, http.StatusInternalServerError, err
	}
	if err := validateHistoryData(cfg, kind, label, version.Content); err != nil {
		return version, http.StatusBadRequest, fmt.Errorf("the version does not load: %w", err)
	}
	if !writableFor(target) {
		return version, http.StatusForbidden, errConfigReadOnly
	}
	current, err := readCurrentFile(target, hash, noun)
	if err != nil {
		return version, conflictStatus(err), err
	}
	if current.exists && bytes.Equal(current.data, version.Content) {
		return version, 0, nil
	}
	if err := s.keepAndWrite(cfg, current, kind, label, version.Content, noun); err != nil {
		return version, writeStatus(err), err
	}
	return version, 0, nil
}

// historyOverviewView is the shell of the history overview.
type historyOverviewView struct {
	Version    string
	GoVersion  string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	Groups     []historyGroup
	Orphans    int
}

type historyGroup struct {
	Kind    string
	Title   string
	Objects []historyObject
}

// historyDetailView is the shell of one object with its versions.
type historyDetailView struct {
	Version    string
	GoVersion  string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	Kind       string
	Label      string
	Path       string
	Versions   []historyVersion
	Selected   *historyVersion
	Current    string // hash of the file on disk; empty when it is gone
	Exists     bool
	OpenURL    string // the editor of the object, empty when it has none
	ReadOnly   bool
	Notice     string
	Error      string
}

// historyGroups groups the objects by kind for the overview.
func historyGroups(objects []historyObject) []historyGroup {
	groups := []historyGroup{}
	for _, kind := range historyKindOrder {
		g := historyGroup{Kind: kind, Title: historyKindTitle(kind)}
		for _, o := range objects {
			if o.Kind == kind {
				g.Objects = append(g.Objects, o)
			}
		}
		if len(g.Objects) > 0 {
			groups = append(groups, g)
		}
	}
	return groups
}

func renderHistoryOverview(w http.ResponseWriter, v historyOverviewView, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := historyOverviewTmpl.Execute(w, v); err != nil {
		slog.Error("history overview rendering failed", "error", err)
	}
}

func renderHistoryDetail(w http.ResponseWriter, v historyDetailView, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := historyDetailTmpl.Execute(w, v); err != nil {
		slog.Error("history detail rendering failed", "error", err)
	}
}

// handleHistory lists every object with versions.
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	objects, err := historyObjects(cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	version, goVersion := editorVersion(cfg)
	v := historyOverviewView{Version: version, GoVersion: goVersion,
		Nav:        navFor("History"),
		Breadcrumb: crumbPath(crumb{Label: "History"}),
		FileHint:   fmt.Sprintf("%d objects", len(objects)),
		Groups:     historyGroups(objects)}
	for _, o := range objects {
		if o.Orphan {
			v.Orphans++
		}
	}
	renderHistoryOverview(w, v, http.StatusOK)
}

// handleHistoryObject lists the versions of one object and opens one of them.
func (s *Server) handleHistoryObject(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	kind, label := r.PathValue("kind"), r.PathValue("label")
	if !historyKindValid(kind) {
		http.NotFound(w, r)
		return
	}
	target, _, err := historyTargetPath(cfg, kind, label)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	versions, err := historyVersions(cfg, kind, label, timezoneOf(cfg))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(versions) == 0 {
		// A link from an editor may point at an object that has no version yet.
		if _, statErr := os.Stat(target); errors.Is(statErr, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
	}
	version, goVersion := editorVersion(cfg)
	v := historyDetailView{Version: version, GoVersion: goVersion,
		Nav:        navFor("History"),
		Breadcrumb: crumbPath(crumb{Label: "History", URL: "/ui/history"}, crumb{Label: label}),
		FileHint:   relativePath(cfg, target),
		Kind:       kind, Label: label,
		Path: relativePath(cfg, target), Versions: versions,
		ReadOnly: !writableFor(cfg.ManifestPath())}
	if data, err := os.ReadFile(target); err == nil {
		v.Current, v.Exists = fileHash(data), true
		v.OpenURL = historyOpenURL(kind, label)
	}
	if stamp := r.URL.Query().Get("version"); stamp != "" {
		chosen, err := readHistoryVersion(cfg, kind, label, stamp, timezoneOf(cfg))
		if err != nil {
			v.Error = fmt.Sprintf("cannot read version %s: %v", stamp, err)
			renderHistoryDetail(w, v, http.StatusNotFound)
			return
		}
		chosen = displayHistoryVersion(kind, chosen)
		v.Selected = &chosen
	}
	if r.URL.Query().Get("restored") != "" {
		v.Notice = fmt.Sprintf("Restored version %s.", r.URL.Query().Get("restored"))
	}
	renderHistoryDetail(w, v, http.StatusOK)
}

// handleHistoryRestore is the form action of the restore button.
func (s *Server) handleHistoryRestore(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg := s.config()
	kind, label := r.PathValue("kind"), r.PathValue("label")
	stamp := r.PostFormValue("version")
	version, status, err := s.restoreHistoryVersion(cfg, kind, label, stamp, r.PostFormValue("hash"))
	if err != nil {
		renderRestoreError(s, w, r, kind, label, version, status, err)
		return
	}
	http.Redirect(w, r, historyURL(kind, label)+"?restored="+url.QueryEscape(stamp), http.StatusSeeOther)
}

// renderRestoreError shows the object again with the failure of a restore.
func renderRestoreError(s *Server, w http.ResponseWriter, r *http.Request, kind, label string, version historyVersion, status int, err error) {
	cfg := s.config()
	target, _, pathErr := historyTargetPath(cfg, kind, label)
	if pathErr != nil {
		http.NotFound(w, r)
		return
	}
	versions, _ := historyVersions(cfg, kind, label, timezoneOf(cfg))
	htmlVersion, goVersion := editorVersion(cfg)
	v := historyDetailView{Version: htmlVersion, GoVersion: goVersion,
		Nav:        navFor("History"),
		Breadcrumb: crumbPath(crumb{Label: "History", URL: "/ui/history"}, crumb{Label: label}),
		FileHint:   relativePath(cfg, target),
		Kind:       kind, Label: label,
		Path: relativePath(cfg, target), Versions: versions,
		Error: err.Error(), ReadOnly: !writableFor(cfg.ManifestPath())}
	if data, readErr := os.ReadFile(target); readErr == nil {
		v.Current, v.Exists = fileHash(data), true
		v.OpenURL = historyOpenURL(kind, label)
	}
	if version.Stamp != "" {
		version = displayHistoryVersion(kind, version)
		v.Selected = &version
	}
	renderHistoryDetail(w, v, status)
}

// The JSON API.

func (s *Server) handleHistoryAPI(w http.ResponseWriter, r *http.Request) {
	objects, err := historyObjects(s.config())
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"objects": objects})
}

func (s *Server) handleHistoryObjectAPI(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	kind, label := r.PathValue("kind"), r.PathValue("label")
	if !historyKindValid(kind) {
		writeAPIError(w, http.StatusNotFound, "unknown history kind %q", kind)
		return
	}
	if _, _, err := historyTargetPath(cfg, kind, label); err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	versions, err := historyVersions(cfg, kind, label, timezoneOf(cfg))
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": kind, "label": label, "versions": versions})
}

func (s *Server) handleHistoryVersionAPI(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	kind, label, stamp := r.PathValue("kind"), r.PathValue("label"), r.PathValue("version")
	if !historyKindValid(kind) {
		writeAPIError(w, http.StatusNotFound, "unknown history kind %q", kind)
		return
	}
	if _, _, err := historyTargetPath(cfg, kind, label); err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	if !validHistoryStamp(stamp) {
		writeAPIError(w, http.StatusBadRequest, "version %q: expected the number of the version", stamp)
		return
	}
	version, err := readHistoryVersion(cfg, kind, label, stamp, timezoneOf(cfg))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			writeAPIError(w, http.StatusNotFound, "there is no version %s", stamp)
			return
		}
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version": version.Stamp, "time": version.Time, "source": version.Source,
		"path": version.Path, "hash": version.Hash, "yaml": historyYAML(kind, version.Content)})
}

// historyYAML redacts a stored literal secret in a manifest version, so the API
// never echoes it (ADR 0184).
func historyYAML(kind string, content []byte) string {
	if kind == historyConfig {
		if redacted, _ := redactManifestSecrets(content); redacted != "" {
			return redacted
		}
	}
	return string(content)
}

type historyRestoreBody struct {
	Version string `json:"version"`
	Hash    string `json:"hash"`
}

func (s *Server) handleHistoryRestoreAPI(w http.ResponseWriter, r *http.Request) {
	var body historyRestoreBody
	if err := decodeBody(w, r, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	version, status, err := s.restoreHistoryVersion(s.config(), r.PathValue("kind"), r.PathValue("label"),
		body.Version, body.Hash)
	if err != nil {
		writeAPIError(w, status, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"restored": version.Stamp, "hash": fileHash(version.Content)})
}
