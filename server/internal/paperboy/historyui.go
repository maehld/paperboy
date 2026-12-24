package paperboy

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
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

// The history view shows the versions Paperboy keeps under state/history/
// (ADR 0183) and restores one of them (ADR 0187). It lives in Maintenance,
// because a restore is recovery, not editing. A restore follows the rules of
// the editors: the same parser validates the version, a changed file answers
// 409, the replaced content goes to history and the write is atomic (ADR 0066,
// 0184).

//go:embed ui/history.html
var historyTemplate string

var historyTmpl = pageTemplate("history", historyTemplate, nil)

//go:embed ui/history-object.html
var historyObjectTemplate string

var historyObjectTmpl = pageTemplate("history-object", historyObjectTemplate, nil)

// historyMissing is the hash field of a restore form whose file was gone when
// the page rendered. It is never a hash, because hashes are hex.
const historyMissing = "missing"

// historyKindDef pairs a kind with the title and the noun the pages use.
type historyKindDef struct {
	Kind  string
	Title string
	Noun  string
}

// historyKindDefs lists the kinds in the order the list shows them.
var historyKindDefs = []historyKindDef{
	{historyConfig, "Manifest", "manifest"},
	{historyPlugins, "Plugins", "plugin file"},
	{historyPages, "Pages", "page"},
	{historyPlans, "Plans", "plan"},
	{historyDevices, "Devices", "device"},
	{historyDisplays, "Display types", "display type"},
}

// historyKindDefOf finds a kind by its directory name.
func historyKindDefOf(kind string) (historyKindDef, bool) {
	for _, def := range historyKindDefs {
		if def.Kind == kind {
			return def, true
		}
	}
	return historyKindDef{}, false
}

// historyView is the list of every object that has versions.
type historyView struct {
	Version    string
	GoVersion  string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	Kinds      []historyKindGroup
	Notice     string
	Error      string
}

// historyKindGroup is one kind with its objects.
type historyKindGroup struct {
	Kind    string
	Title   string
	Objects []historyObjectInfo
}

// historyObjectInfo is one object of the list.
type historyObjectInfo struct {
	Kind     string
	Label    string
	Path     string
	Versions int
	Newest   string
	Exists   bool
}

// historyObjectPage shows the versions of one object and one selected version.
type historyObjectPage struct {
	Version    string
	GoVersion  string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	Kind       string
	KindTitle  string
	Label      string
	Path       string
	Exists     bool
	Versions   []historyVersionRow
	Selected   *historyVersionRow
	Content    string
	Hash       string
	Notice     string
	Error      string
}

// historyVersionRow is one version of an object, newest first.
type historyVersionRow struct {
	Stamp     string
	Time      string
	Source    string
	Hash      string
	ShortHash string
}

// historyRoute reads the two path segments into the query, so the handlers
// read kind and label like every other page reads its object (ADR 0152).
func historyRoute(handle http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		withQuery(r, "kind", r.PathValue("kind"))
		withQuery(r, "label", r.PathValue("label"))
		handle(w, r)
	}
}

// historyTarget validates the kind and the label of a request. The label
// becomes a path below state/history/, so the rule of its kind applies.
func historyTarget(r *http.Request) (string, string, error) {
	kind := r.URL.Query().Get("kind")
	label := r.URL.Query().Get("label")
	def, ok := historyKindDefOf(kind)
	if !ok {
		return "", "", fmt.Errorf("unknown history kind %q", kind)
	}
	switch kind {
	case historyConfig:
		if label != manifestHistoryLabel {
			return "", "", fmt.Errorf("unknown manifest label %q", label)
		}
	case historyPages:
		if _, _, ok := pageFileParts(label + ".yaml"); !ok {
			return "", "", fmt.Errorf("invalid page label %q", label)
		}
	default:
		if !validName(label) {
			return "", "", fmt.Errorf("invalid %s label %q", def.Noun, label)
		}
	}
	return kind, label, nil
}

// handleHistory lists the objects with versions.
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	loc := timezoneOf(cfg)
	version, goVersion := editorVersion(cfg)
	v := historyView{Version: version, GoVersion: goVersion,
		Nav:        navFor("Maintenance"),
		Breadcrumb: crumbPath(crumb{Label: "Maintenance", URL: "/ui/system/maintenance"}, crumb{Label: "History"}),
		Kinds:      s.historyKindGroups(cfg, loc)}
	v.Error = r.URL.Query().Get("error")
	renderHistoryPage(w, historyTmpl, v, http.StatusOK)
}

// handleHistoryObject shows the versions of one object. A version in the query
// opens it read-only.
func (s *Server) handleHistoryObject(w http.ResponseWriter, r *http.Request) {
	kind, label, err := historyTarget(r)
	if err != nil {
		http.Redirect(w, r, "/ui/system/maintenance/history?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	cfg := s.config()
	v, ok := s.historyObjectView(cfg, kind, label)
	if !ok {
		http.Redirect(w, r, "/ui/system/maintenance/history?error="+url.QueryEscape(fmt.Sprintf("no versions for %s %s", kind, label)), http.StatusSeeOther)
		return
	}
	if stamp := r.URL.Query().Get("version"); stamp != "" {
		s.selectHistoryVersion(w, cfg, v, stamp)
		return
	}
	if restored := r.URL.Query().Get("restored"); restored != "" {
		v.Notice = historyRestoreNotice(v.Versions, restored)
	}
	v.Error = r.URL.Query().Get("error")
	renderHistoryPage(w, historyObjectTmpl, v, http.StatusOK)
}

// handleHistoryRestore writes one version back. The form carries the hash of
// the file the page showed, so a change in between answers 409.
func (s *Server) handleHistoryRestore(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	kind, label, err := historyTarget(r)
	if err != nil {
		http.Redirect(w, r, "/ui/system/maintenance/history?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	cfg := s.config()
	def, _ := historyKindDefOf(kind)
	stamp := r.PostFormValue("version")
	if !validHistoryStamp(stamp) {
		http.Redirect(w, r, "/ui/system/maintenance/history/"+kind+"/"+url.PathEscape(label)+"?error="+url.QueryEscape("invalid version"), http.StatusSeeOther)
		return
	}
	v, ok := s.historyObjectView(cfg, kind, label)
	if !ok {
		http.Redirect(w, r, "/ui/system/maintenance/history?error="+url.QueryEscape(fmt.Sprintf("no versions for %s %s", kind, label)), http.StatusSeeOther)
		return
	}
	s.selectHistoryVersionValue(cfg, &v, stamp)
	if v.Selected == nil {
		if v.Error == "" {
			v.Error = fmt.Sprintf("there is no version %s of the %s", stamp, def.Noun)
			renderHistoryPage(w, historyObjectTmpl, v, http.StatusNotFound)
			return
		}
		renderHistoryPage(w, historyObjectTmpl, v, http.StatusInternalServerError)
		return
	}
	data, _, err := readHistoryVersion(cfg, kind, label, stamp)
	if err != nil {
		v.Error = fmt.Sprintf("the version cannot be read: %v", err)
		renderHistoryPage(w, historyObjectTmpl, v, http.StatusInternalServerError)
		return
	}
	if err := checkHistoryDocument(cfg, kind, label, data); err != nil {
		v.Error = fmt.Sprintf("the version does not read as a %s: %v", def.Noun, err)
		renderHistoryPage(w, historyObjectTmpl, v, http.StatusBadRequest)
		return
	}
	target := filepath.Join(cfg.Dir, filepath.FromSlash(historyPath(kind, label)))
	if !writableFor(target) {
		v.Error = "the target directory is read-only on this instance: the version cannot be restored"
		renderHistoryPage(w, historyObjectTmpl, v, http.StatusForbidden)
		return
	}
	unlock := s.lockFile(target)
	defer unlock()
	f, err := readHistoryTarget(target, r.PostFormValue("hash"))
	if err != nil {
		var conflict *hashConflictError
		if errors.As(err, &conflict) {
			v.Error = conflict.msg
			renderHistoryPage(w, historyObjectTmpl, v, http.StatusConflict)
			return
		}
		v.Error = err.Error()
		renderHistoryPage(w, historyObjectTmpl, v, writeStatus(err))
		return
	}
	if err := s.keepAndWrite(cfg, f, kind, label, data, def.Noun); err != nil {
		v.Error = err.Error()
		renderHistoryPage(w, historyObjectTmpl, v, writeStatus(err))
		return
	}
	slog.Info("history version restored", "kind", kind, "label", label, "version", stamp)
	http.Redirect(w, r, "/ui/system/maintenance/history/"+kind+"/"+url.PathEscape(label)+"?restored="+stamp, http.StatusSeeOther)
}

// historyKindGroups collects every object with versions, grouped by kind.
func (s *Server) historyKindGroups(cfg *Config, loc *time.Location) []historyKindGroup {
	groups := make([]historyKindGroup, 0, len(historyKindDefs))
	for _, def := range historyKindDefs {
		group := historyKindGroup{Kind: def.Kind, Title: def.Title}
		if def.Kind == historyConfig {
			if rows := historyVersionRows(cfg, historyConfig, manifestHistoryLabel, loc); len(rows) > 0 {
				group.Objects = append(group.Objects, historyObjectInfo{
					Kind:     historyConfig,
					Label:    manifestHistoryLabel,
					Path:     historyPath(historyConfig, manifestHistoryLabel),
					Versions: len(rows),
					Newest:   rows[0].Time,
					Exists:   historyFileExists(cfg, historyConfig, manifestHistoryLabel),
				})
			}
			groups = append(groups, group)
			continue
		}
		entries, err := os.ReadDir(filepath.Join(cfg.HistoryDir, def.Kind))
		if err != nil {
			groups = append(groups, group)
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			label := entry.Name()
			rows := historyVersionRows(cfg, def.Kind, label, loc)
			if len(rows) == 0 {
				continue
			}
			group.Objects = append(group.Objects, historyObjectInfo{
				Kind:     def.Kind,
				Label:    label,
				Path:     historyPath(def.Kind, label),
				Versions: len(rows),
				Newest:   rows[0].Time,
				Exists:   historyFileExists(cfg, def.Kind, label),
			})
		}
		sort.Slice(group.Objects, func(i, j int) bool { return group.Objects[i].Label < group.Objects[j].Label })
		groups = append(groups, group)
	}
	return groups
}

// historyObjectView reads one object's versions and the state of its file.
func (s *Server) historyObjectView(cfg *Config, kind, label string) (historyObjectPage, bool) {
	def, _ := historyKindDefOf(kind)
	v := historyObjectPage{
		Kind:      kind,
		KindTitle: def.Title,
		Label:     label,
		Path:      historyPath(kind, label),
		Versions:  historyVersionRows(cfg, kind, label, timezoneOf(cfg)),
	}
	if len(v.Versions) == 0 {
		return historyObjectPage{}, false
	}
	version, goVersion := editorVersion(cfg)
	v.Version, v.GoVersion = version, goVersion
	v.Nav = navFor("Maintenance")
	v.Breadcrumb = crumbPath(crumb{Label: "Maintenance", URL: "/ui/system/maintenance"},
		crumb{Label: "History", URL: "/ui/system/maintenance/history"}, crumb{Label: label})
	v.Exists, v.Hash = historyFileState(cfg, kind, label)
	return v, true
}

// selectHistoryVersion opens a version read-only and answers the request.
func (s *Server) selectHistoryVersion(w http.ResponseWriter, cfg *Config, v historyObjectPage, stamp string) {
	s.selectHistoryVersionValue(cfg, &v, stamp)
	if v.Selected == nil {
		def, _ := historyKindDefOf(v.Kind)
		status := http.StatusNotFound
		if v.Error != "" {
			status = http.StatusInternalServerError
		} else {
			v.Error = fmt.Sprintf("there is no version %s of the %s", stamp, def.Noun)
		}
		renderHistoryPage(w, historyObjectTmpl, v, status)
		return
	}
	renderHistoryPage(w, historyObjectTmpl, v, http.StatusOK)
}

// selectHistoryVersionValue reads one version into the page. It leaves
// Selected nil when the version does not exist or does not read.
func (s *Server) selectHistoryVersionValue(cfg *Config, v *historyObjectPage, stamp string) {
	if !validHistoryStamp(stamp) {
		return
	}
	for i := range v.Versions {
		if v.Versions[i].Stamp != stamp {
			continue
		}
		data, _, err := readHistoryVersion(cfg, v.Kind, v.Label, stamp)
		if err != nil {
			v.Error = fmt.Sprintf("the version cannot be read: %v", err)
			return
		}
		v.Selected = &v.Versions[i]
		v.Content = string(data)
		return
	}
}

// checkHistoryDocument validates a version with the parser and the rules of
// its kind, so a restore never writes a file the loader would reject (ADR
// 0184, 0187).
func checkHistoryDocument(cfg *Config, kind, label string, data []byte) error {
	switch kind {
	case historyConfig:
		return checkManifestDocument(data, cfg.Dir)
	case historyPlugins:
		return checkPluginDocument(label, data)
	case historyPages:
		if _, variant, _ := pageFileParts(label + ".yaml"); variant != "" {
			_, err := page.ParseVariant(bytes.NewReader(data))
			return err
		}
		_, err := page.Parse(bytes.NewReader(data))
		return err
	case historyPlans:
		_, err := plan.Parse(bytes.NewReader(data), cfg.Timezone)
		return err
	case historyDevices:
		f, err := parseDeviceFile(data)
		if err != nil {
			return err
		}
		if err := f.validate(label); err != nil {
			return err
		}
		dev := f.device(label)
		if err := cfg.validateDevice(&dev); err != nil {
			return err
		}
		for i := range cfg.Devices {
			if other := &cfg.Devices[i]; other.ID != label && other.MAC == dev.MAC {
				return fmt.Errorf("MAC %s is already used by %s", dev.MAC, other.ID)
			}
		}
		return nil
	case historyDisplays:
		f, err := parseDisplayFile(data)
		if err != nil {
			return err
		}
		if err := f.check(label); err != nil {
			return err
		}
		p := f.profile()
		return validateProfile(label, &p)
	}
	return fmt.Errorf("unknown history kind %q", kind)
}

// historyVersionRows lists the versions of one object, newest first.
func historyVersionRows(cfg *Config, kind, label string, loc *time.Location) []historyVersionRow {
	dir := historyDir(cfg, kind, label)
	names, err := historyMetas(dir)
	if err != nil {
		return nil
	}
	rows := make([]historyVersionRow, 0, len(names))
	for i := len(names) - 1; i >= 0; i-- {
		stamp := strings.TrimSuffix(names[i], ".json")
		meta := readHistoryMeta(filepath.Join(dir, names[i]))
		rows = append(rows, historyVersionRow{
			Stamp:     stamp,
			Time:      meta.Time.In(loc).Format("2006-01-02 15:04"),
			Source:    meta.Source,
			Hash:      meta.Hash,
			ShortHash: shortHistoryHash(meta.Hash),
		})
	}
	return rows
}

// readHistoryVersion reads one content file and its metadata.
func readHistoryVersion(cfg *Config, kind, label, stamp string) ([]byte, historyMeta, error) {
	dir := historyDir(cfg, kind, label)
	data, err := os.ReadFile(filepath.Join(dir, stamp+".yaml"))
	if err != nil {
		return nil, historyMeta{}, err
	}
	return data, readHistoryMeta(filepath.Join(dir, stamp+".json")), nil
}

// readHistoryMeta reads one metadata file. A missing or broken metadata file
// leaves the zero value: the content still restores.
func readHistoryMeta(path string) historyMeta {
	var meta historyMeta
	data, err := os.ReadFile(path)
	if err != nil {
		return meta
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return historyMeta{}
	}
	return meta
}

// historyFileState reports whether the object's file exists and its hash.
func historyFileState(cfg *Config, kind, label string) (bool, string) {
	data, err := os.ReadFile(filepath.Join(cfg.Dir, filepath.FromSlash(historyPath(kind, label))))
	if err != nil {
		return false, historyMissing
	}
	return true, fileHash(data)
}

// historyFileExists is historyFileState for the list, which needs no hash.
func historyFileExists(cfg *Config, kind, label string) bool {
	exists, _ := historyFileState(cfg, kind, label)
	return exists
}

// readHistoryTarget reads the file a restore replaces and checks the hash the
// form carried. A file that appeared after the page rendered is a conflict too,
// so a restore never overwrites a file the operator just created.
func readHistoryTarget(path, hash string) (editedFile, error) {
	data, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return editedFile{}, err
	}
	if !exists {
		if hash != historyMissing {
			return editedFile{}, &hashConflictError{msg: "the file was removed on disk; open the history again before restoring"}
		}
		return editedFile{path: path}, nil
	}
	if hash == historyMissing || fileHash(data) != hash {
		return editedFile{}, &hashConflictError{
			msg:  "the file changed on disk; open the history again before restoring",
			hash: fileHash(data),
		}
	}
	return editedFile{path: path, data: data, exists: true}, nil
}

// validHistoryStamp accepts the numeric file stem of a version.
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

// shortHistoryHash keeps a hash readable in the table.
func shortHistoryHash(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}

// historyRestoreNotice names the version a redirect reports.
func historyRestoreNotice(rows []historyVersionRow, stamp string) string {
	for _, row := range rows {
		if row.Stamp == stamp {
			return "Restored the version of " + row.Time + "."
		}
	}
	return "Restored a version."
}

// renderHistoryPage answers with one history template and a status, so a
// refused restore keeps the code the API would answer (ADR 0066).
func renderHistoryPage(w http.ResponseWriter, tmpl *template.Template, v any, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := tmpl.Execute(w, v); err != nil {
		slog.Error("history page rendering failed", "error", err)
	}
}
