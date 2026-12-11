package paperboy

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/maehld/paperboy/server/internal/widget"
)

// The plugin runtime view shows what a plugin stores and exchanges (ADR 0220).
// It belongs to the plugin editor, because the operator opens both for the same
// plugin. State and blobs stay read-only; only Maintenance deletes files
// (ADR 0090).

//go:embed ui/plugin-runtime.html
var pluginRuntimeTemplate string

var pluginRuntimeTmpl = pageTemplate("plugin-runtime", pluginRuntimeTemplate, nil)

// pluginStateFile is where the widget host stores a plugin's state (ADR 0081).
const pluginStateFile = "state.json"

// How much of the state and of a text blob the page shows.
const (
	statePreviewBytes = 64 << 10
	blobPreviewBytes  = 4 << 10
)

// pluginRuntimeView is the whole page.
type pluginRuntimeView struct {
	Version    string
	GoVersion  string
	Name       string
	Self       string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	Program    string
	State      runtimeState
	Blobs      []runtimeBlob
	Actions    []runtimeAction
	Events     string
	Invalid    string
	Since      string
	TraceUntil string
	TraceOn    bool
	Frames     []runtimeFrame
}

// runtimeState is the stored state of one plugin.
type runtimeState struct {
	Path      string
	Exists    bool
	Size      string
	ModTime   string
	JSON      string
	Invalid   bool // the file is not JSON; the page shows it as it is
	Truncated bool
	Error     string
}

// runtimeBlob is one file below blobs/.
type runtimeBlob struct {
	Name        string
	Kind        string // image, text or binary
	Size        string
	ModTime     string
	Preview     string
	Truncated   bool
	URL         string
	DownloadURL string
}

// runtimeAction is one row of the request table.
type runtimeAction struct {
	Action    string
	Requests  string
	Answers   string
	Errors    string
	BytesOut  string
	BytesIn   string
	Average   string
	Max       string
	LastError string
}

// runtimeFrame is one captured protocol line.
type runtimeFrame struct {
	Time      string
	Direction string
	ID        string
	Action    string
	Duration  string
	Bytes     string
	Error     string
	Body      string
}

// handlePluginRuntime shows the state, the blobs and the traffic of one
// configured plugin.
func (s *Server) handlePluginRuntime(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	name := r.PathValue("name")
	spec, ok := s.pluginRuntimeSpec(cfg, name)
	if !ok {
		http.Error(w, "there is no plugin file config/plugins/"+name+".yaml", http.StatusNotFound)
		return
	}
	loc := timezoneOf(cfg)
	now := s.now()
	version, goVersion := editorVersion(cfg)
	v := pluginRuntimeView{
		Version: version, GoVersion: goVersion, Name: name,
		Self:       r.URL.RequestURI(),
		Nav:        navFor("Plugin config"),
		Breadcrumb: crumbPath(crumb{Label: "Plugins", URL: "/ui/config/plugins"}, crumb{Label: name, URL: "/ui/config/plugins/" + url.PathEscape(name)}, crumb{Label: "Runtime"}),
		FileHint:   relativePath(cfg, cfg.PluginConfigPath(name)),
	}
	if len(spec.Command) > 0 {
		v.Program = filepath.Base(spec.Command[0])
	}
	// A poll replaces only the request and traffic cards, so it skips the
	// state and the blobs. Reading them again would cost up to 4 MiB every five
	// seconds for output the browser discards.
	if r.Header.Get("HX-Request") == "" {
		v.State = readPluginStateFile(cfg, spec.StateDir, loc)
		v.Blobs = readPluginBlobs(name, spec.StateDir, loc)
	}
	traffic := s.widgets.Traffic(name)
	v.Actions = runtimeActions(traffic.Actions)
	v.Events = strconv.FormatInt(traffic.Events, 10)
	v.Invalid = strconv.FormatInt(traffic.Invalid, 10)
	if !traffic.Since.IsZero() {
		v.Since = runtimeTime(traffic.Since, loc) + " · " + agoText(traffic.Since, now)
	}
	v.TraceOn = traffic.Active
	if traffic.Active {
		v.TraceUntil = runtimeTime(traffic.Until, loc)
	}
	v.Frames = runtimeFrames(traffic.Frames, loc)
	s.renderPluginRuntime(w, v, http.StatusOK)
}

func (s *Server) renderPluginRuntime(w http.ResponseWriter, v pluginRuntimeView, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := pluginRuntimeTmpl.Execute(w, v); err != nil {
		slog.Error("plugin runtime page rendering failed", "plugin", v.Name, "error", err)
	}
}

// pluginRuntimeSpec finds the plugin of the runtime view. A file that does not
// parse still has its state directory, so the operator can inspect it while the
// configuration is broken.
func (s *Server) pluginRuntimeSpec(cfg *Config, name string) (widget.Spec, bool) {
	if spec, ok := cfg.pluginSpecs()[name]; ok {
		return spec, true
	}
	if !validName(name) {
		return widget.Spec{}, false
	}
	if _, err := os.Stat(cfg.PluginConfigPath(name)); err != nil {
		return widget.Spec{}, false
	}
	return widget.Spec{Name: name, StateDir: filepath.Join(cfg.StateDir, pluginsDirName, name)}, true
}

// handlePluginTrace starts or stops the payload capture of one plugin. The
// counters run all the time; only the payloads need the switch (ADR 0220).
func (s *Server) handlePluginTrace(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, ok := s.pluginRuntimeSpec(s.config(), name); !ok {
		http.Error(w, "there is no plugin file config/plugins/"+name+".yaml", http.StatusNotFound)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	on := r.PostFormValue("on") == "1"
	s.widgets.SetTrace(name, on)
	slog.Info("plugin traffic capture", "plugin", name, "on", on)
	http.Redirect(w, r, "/ui/config/plugins/"+url.PathEscape(name)+"/runtime", http.StatusSeeOther)
}

// handlePluginBlob serves one stored blob. Only a PNG previews inline; every
// other file downloads, so a plugin cannot turn the operator UI into a page of
// its own.
func (s *Server) handlePluginBlob(w http.ResponseWriter, r *http.Request) {
	name, blob := r.PathValue("name"), r.PathValue("blob")
	if !validName(name) || !widget.ValidBlobName(blob) {
		http.NotFound(w, r)
		return
	}
	spec, ok := s.pluginRuntimeSpec(s.config(), name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(spec.StateDir, "blobs", blob)
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	kind := http.DetectContentType(head[:n])
	download := r.URL.Query().Get("download") != "" || kind != "image/png"
	if download {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+blob+`"`)
	} else {
		w.Header().Set("Content-Type", kind)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, blob, info.ModTime(), f)
}

// readPluginStateFile reads and formats state.json. A missing file is a normal
// state, because a plugin that never answered has none.
func readPluginStateFile(cfg *Config, dir string, loc *time.Location) runtimeState {
	out := runtimeState{Path: relativePath(cfg, filepath.Join(dir, pluginStateFile))}
	path := filepath.Join(dir, pluginStateFile)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out
	}
	if err != nil {
		out.Error = err.Error()
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Exists = true
	out.Size = bytesText(int64(len(data)))
	out.ModTime = runtimeTime(info.ModTime(), loc)
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, data, "", "  "); err != nil {
		out.Invalid = true
		pretty.Write(data)
	}
	out.JSON, out.Truncated = clipText(pretty.Bytes(), statePreviewBytes)
	return out
}

// readPluginBlobs lists the stored blobs. Only a declared name is a blob
// (ADR 0081), so the view skips what Paperboy would not read.
func readPluginBlobs(name, dir string, loc *time.Location) []runtimeBlob {
	blobDir := filepath.Join(dir, "blobs")
	entries, err := os.ReadDir(blobDir)
	if err != nil {
		return nil
	}
	base := "/ui/config/plugins/" + url.PathEscape(name) + "/runtime/blobs/"
	out := make([]runtimeBlob, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !widget.ValidBlobName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		blob := runtimeBlob{Name: e.Name(), Size: bytesText(info.Size()),
			ModTime: runtimeTime(info.ModTime(), loc), Kind: "binary",
			URL: base + url.PathEscape(e.Name()), DownloadURL: base + url.PathEscape(e.Name()) + "?download=1"}
		data, err := os.ReadFile(filepath.Join(blobDir, e.Name()))
		if err != nil {
			blob.Kind = "unreadable"
		} else {
			kind := http.DetectContentType(data)
			switch {
			case kind == "image/png":
				blob.Kind = "image"
			case isTextView(kind, data):
				blob.Kind = "text"
				blob.Preview, blob.Truncated = clipText(data, blobPreviewBytes)
			}
		}
		out = append(out, blob)
	}
	return out
}

// isTextView reports whether the page can show a blob as escaped text.
func isTextView(kind string, data []byte) bool {
	if kind == "text/plain; charset=utf-8" || kind == "text/plain" || kind == "text/csv" {
		return utf8.Valid(data)
	}
	if kind == "application/json" {
		return true
	}
	return kind == "application/octet-stream" && utf8.Valid(data) && !bytes.ContainsRune(data, 0)
}

// runtimeActions turns the counters into the rows of the page.
func runtimeActions(actions []widget.ActionStat) []runtimeAction {
	out := make([]runtimeAction, 0, len(actions))
	for _, a := range actions {
		out = append(out, runtimeAction{
			Action:    a.Action,
			Requests:  strconv.FormatInt(a.Requests, 10),
			Answers:   strconv.FormatInt(a.Answers, 10),
			Errors:    strconv.FormatInt(a.Errors, 10),
			BytesOut:  bytesText(a.BytesOut),
			BytesIn:   bytesText(a.BytesIn),
			Average:   latencyText(a.Average()),
			Max:       latencyText(a.Max),
			LastError: a.LastError,
		})
	}
	return out
}

// runtimeFrames turns the captured lines into the rows of the page. They are
// already newest first.
func runtimeFrames(frames []widget.Frame, loc *time.Location) []runtimeFrame {
	out := make([]runtimeFrame, 0, len(frames))
	for _, f := range frames {
		out = append(out, runtimeFrame{
			Time:      f.At.In(loc).Format("15:04:05"),
			Direction: f.Direction,
			ID:        f.ID,
			Action:    f.Action,
			Duration:  latencyText(f.Duration),
			Bytes:     bytesText(f.Bytes),
			Error:     f.Error,
			Body:      f.Body,
		})
	}
	return out
}

// runtimeTime prints a stored time in the instance's timezone.
func runtimeTime(t time.Time, loc *time.Location) string {
	if t.IsZero() {
		return "–"
	}
	return t.In(loc).Format("2006-01-02 15:04:05")
}

// clipText cuts a text preview without breaking a UTF-8 sequence.
func clipText(data []byte, limit int) (string, bool) {
	if len(data) <= limit {
		return string(data), false
	}
	cut := data[:limit]
	for len(cut) > 0 && !utf8.Valid(cut) {
		cut = cut[:len(cut)-1]
	}
	return string(cut) + "…", true
}
