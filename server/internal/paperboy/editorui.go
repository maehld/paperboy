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
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/page"
)

// The page editor on top of the page API (ADR 0066): an overview of the page
// files and one page opened for a display type (ADR 0068). Both are
// server-rendered templates; the editing itself is the embedded editor.js,
// which works on the JSON model of the API.

//go:embed ui/editor.html
var editorListTemplate string

var editorListTmpl = pageTemplate("editor", editorListTemplate, nil)

//go:embed ui/editor-page.html
var editorPageTemplate string

var editorPageTmpl = pageTemplate("editor-page", editorPageTemplate, template.FuncMap{
	"inc": func(i int) int { return i + 1 },
})

//go:embed ui/editor.js
var editorJS []byte

// editorPageGroup is one page in the overview.
type editorPageGroup struct {
	Name       string
	Title      string
	Kind       string
	Layout     string
	Error      string   // the file does not parse
	Note       string   // the row cannot be opened
	PageURL    string   // the page file in the editor; empty when it cannot be opened
	PreviewURL string   // saved base preview for an image page (ADR 0266)
	TextPage   bool     // the base display type is a text display
	Text       []string // saved preview lines of a text page
}

type editorListPage struct {
	Version    string
	GoVersion  string
	Nav        []navItem // the rail, with the active section (ADR 0152)
	Breadcrumb []crumb   // the path to this page
	FileHint   string    // the count in the title line
	Groups     []editorPageGroup
	Cards      bool               // the pages tab shows cards instead of the table
	ToggleURL  string             // switch to the other pages view
	ToggleText string             // label of the other pages view
	Kinds      []uiOption         // kinds of the new-page form
	Grids      []uiOption         // character grids of a text page, by display type
	Plans      []editorPlanRow    // the plan files next to the pages (ADR 0069)
	Devices    []editorDeviceRow  // the device files (ADR 0070)
	Unclaimed  []editorUnclaimed  // state files whose MAC no device file uses (ADR 0080)
	Types      []editorDisplayRow // the display type files (ADR 0071)
	Tab        string             // the open sub-tab
}

// editorUnclaimed is one state file without a device file: hardware that
// registered but was never claimed (ADR 0080).
type editorUnclaimed struct {
	MAC       string
	Hardware  string
	Firmware  string
	Address   string // source address of the last contact (ADR 0083)
	FirstSeen string
	LastSeen  string
	ClaimURL  string
	ForgetURL string
}

// editorDisplayRow is one display type file in the overview.
type editorDisplayRow struct {
	Name    string
	Kind    string
	Size    string
	Density string // ppi of an image display, charset of a text display
	Gray    string
	Power   string
	Error   string
	OpenURL string
}

// editorDeviceRow is one device file in the overview.
type editorDeviceRow struct {
	ID      string
	Display string
	MAC     string
	Address string // source address of the last contact (ADR 0083)
	Plan    string
	Problem string // the file parses but cannot sync, e.g. a missing display type (ADR 0079)
	Error   string
	OpenURL string
}

// editorPlanRow is one plan file in the overview.
type editorPlanRow struct {
	Name     string
	Pages    int
	Triggers int
	Error    string
	OpenURL  string
}

// editorPageView is the shell of one page; the script reads the model, the
// plugin list and the profiles from the API.
type editorPageView struct {
	Version        string
	GoVersion      string
	Nav            []navItem // the rail, with the active section (ADR 0152)
	Breadcrumb     []crumb   // the path to this page
	Name           string
	Display        string // the preview type
	Text           bool
	Error          string
	FilePath       string        // pages/<name>.yaml
	FileHint       string        // the file path in the title line
	CopiedFrom     string        // the page this one was copied from (ADR 0185)
	CopiedPlans    []string      // plans that already name the copy (ADR 0185)
	WidgetsPage    bool          // the widgets page without a page (ADR 0055)
	TextFallback   bool          // the Playground fell back from a text display type (ADR 0124)
	NoImageDisplay bool          // the Playground has no image display type to show (ADR 0124)
	TextPage       bool          // a text page: rows are edited instead of cells
	Cells          []page.Cell   // server-rendered boxes for the no-JS view
	Displays       []displayLink // display type switch of the board and widgets page
	Data           template.JS   // the starting state of the script
}

// displayLink is one entry of a display type switch: the widgets page for the
// playground and the page editor board. Variant marks a type with its own
// layout in the page file (ADR 0264).
type displayLink struct {
	Name     string
	URL      string
	Selected bool
	Variant  bool
}

// uiOption is one entry of a select in an editor form.
type uiOption struct {
	Name     string
	Value    string
	Label    string
	Selected bool
	Disabled bool
}

// editorState is what the script starts from, so it does not have to guess the
// kind, the size or the grid of a page that does not exist yet.
type editorState struct {
	Name        string              `json:"name"`
	Display     string              `json:"display"` // preview type
	Kind        string              `json:"kind"`    // image or text: the kind of the open page
	Width       int                 `json:"width"`   // characters of a text display, pixels of an image display
	Height      int                 `json:"height"`
	TextScale   float64             `json:"text_scale"`
	New         bool                `json:"new"`
	StatusBar   *page.StatusBar     `json:"status_bar,omitempty"`
	PageHash    string              `json:"page_hash,omitempty"`
	PageExists  bool                `json:"page_exists,omitempty"`
	Displays    []editorDisplayInfo `json:"displays,omitempty"`
	UsedBy      []string            `json:"usedBy,omitempty"`
	Rename      *renameAction       `json:"rename,omitempty"`
	Copy        *copyAction         `json:"copy,omitempty"`
	WidgetsPage bool                `json:"widgets_page,omitempty"`
	Widget      string              `json:"widget,omitempty"`
	Args        map[string]string   `json:"args,omitempty"`
	Size        *[2]int             `json:"size,omitempty"`
}

// editorDisplayInfo tells the script the kind, the character grid, the text
// scale and the status bar of a display type, so the preview can switch types
// without a reload (ADR 0110, issue #938).
type editorDisplayInfo struct {
	Name       string          `json:"name"`
	Kind       string          `json:"kind"`
	Width      int             `json:"width"`
	Height     int             `json:"height"`
	TextScale  float64         `json:"text_scale,omitempty"`
	StatusBar  *page.StatusBar `json:"status_bar,omitempty"`
	ScrollStep int             `json:"scroll_step,omitempty"` // ms between marquee steps (ADR 0118)
}

// displayNames lists the configured display types alphabetically.
func displayNames(cfg *Config) []string {
	return sortedDisplays(cfg.Profiles)
}

// imageDisplayNames lists the configured image display types alphabetically.
// The Playground offers only these: text pages are authored in the page editor
// (ADR 0124).
func imageDisplayNames(cfg *Config) []string {
	names := []string{}
	for _, n := range displayNames(cfg) {
		if !cfg.Profiles[n].text() {
			names = append(names, n)
		}
	}
	return names
}

func sortedDisplays(displays map[string]Profile) []string {
	return slices.Sorted(maps.Keys(displays))
}

// editorDisplay picks the display type an overview or a new page works on: the
// requested one, else the first image display, else the first one.
func editorDisplay(cfg *Config, requested string) string {
	if _, ok := cfg.Profiles[requested]; ok {
		return requested
	}
	names := displayNames(cfg)
	for _, n := range names {
		if !cfg.Profiles[n].text() {
			return n
		}
	}
	if len(names) > 0 {
		return names[0]
	}
	return ""
}

// groupPageFiles shows every page once.
func groupPageFiles(files []editorPageFile, displays map[string]Profile) []editorPageGroup {
	groups := make([]editorPageGroup, 0, len(files))
	for _, f := range files {
		g := editorPageGroup{Name: f.Name, Title: f.Title, Kind: f.Kind}
		if f.Rows > 0 {
			g.Layout = fmt.Sprintf("%d rows", f.Rows)
		} else if f.Layout != nil {
			g.Layout = fmt.Sprintf("%d cells", f.Layout.LeafCount())
		}
		g.PageURL, _ = pageEditURL(f, displays, false)
		switch {
		case f.Error != "":
			g.Error = pageFileName(f.Name) + ": " + f.Error
		case g.PageURL == "":
			g.Note = "No configured display type can render this file."
		}
		groups = append(groups, g)
	}
	return groups
}

// fileFits reports whether a page file can render a display type: the same kind
// and, for text, rows that fit the character grid (ADR 0111).
func fileFits(f editorPageFile, p Profile) bool {
	if f.Error != "" || f.Kind == "" {
		return true // a broken file opens read-only, so any type can show it
	}
	if p.text() != (f.Kind == page.KindText) {
		return false
	}
	if !p.text() {
		return true
	}
	if f.Rows > 0 {
		return f.Rows <= p.Height && f.textWidth <= p.Width
	}
	return false
}

// pageEditURL links one page file with the preview display type. The display
// type only supplies kind, pixels and ppi. An empty URL means no configured
// display type can render the file.
func pageEditURL(f editorPageFile, displays map[string]Profile, newPage bool) (string, string) {
	display, why := filePreview(f, displays)
	if display == "" {
		return "", why
	}
	params := url.Values{"name": {f.Name}, "display": {display}}
	if newPage {
		params.Set("new", "1")
	}
	return objectURL("/ui/pages", f.Name, params), ""
}

// filePreview picks the display type a page file is opened for: any configured
// type of its kind and grid.
func filePreview(f editorPageFile, displays map[string]Profile) (display, why string) {
	names := sortedDisplays(displays)
	if len(names) == 0 {
		return "", "no display type is configured"
	}
	for _, n := range names {
		if fileFits(f, displays[n]) {
			return n, ""
		}
	}
	if f.Error != "" {
		return names[0], ""
	}
	return "", "no configured display type has its kind or its character grid"
}

// pageFileName names a page file the way the operator sees it.
func pageFileName(name string) string {
	return "config/pages/" + name + ".yaml"
}

// referenceLabels lists the named references of a display type, e.g. for the
// rename confirmation.
func referenceLabels(refs []displayReference) string {
	labels := make([]string, 0, len(refs))
	for _, r := range refs {
		labels = append(labels, r.Label)
	}
	return strings.Join(labels, ", ")
}

// plansByPage maps a page name to the plans that name it, once each.
// The delete confirmation and the page editor name the consequences (ADR 0073).
func plansByPage(plans []editorPlanFile) map[string][]string {
	index := map[string][]string{}
	seen := map[string]map[string]bool{}
	for _, p := range plans {
		for _, pageName := range p.Pages {
			if seen[pageName] == nil {
				seen[pageName] = map[string]bool{}
			}
			if seen[pageName][p.Name] {
				continue
			}
			seen[pageName][p.Name] = true
			index[pageName] = append(index[pageName], p.Name)
		}
	}
	return index
}

// displayOfKind returns a configured display type of the given kind, so a
// caller can pick a preview or a character grid without knowing a name. An
// unknown or empty kind returns "".
func displayOfKind(displays map[string]Profile, kind string) string {
	for _, n := range sortedDisplays(displays) {
		if (displays[n].Kind == kindText) == (kind == page.KindText) {
			return n
		}
	}
	return ""
}

func knownProfile(displays map[string]Profile, name string) bool {
	_, ok := displays[name]
	return ok
}

func editorVersion(cfg *Config) (version, goVersion string) {
	loc := cfg.Timezone
	if loc == nil {
		loc = time.UTC
	}
	return versionText(build, loc), build.Go
}

// fillPagePreviews adds the saved base preview of every page to its group. The
// base display type is the first one that fits, like the page editor opens it
// (ADR 0266). A missing or stale preview queues a background render.
func (s *Server) fillPagePreviews(cfg *Config, groups []editorPageGroup, files []editorPageFile) {
	byName := make(map[string]editorPageFile, len(files))
	for _, f := range files {
		byName[f.Name] = f
	}
	for i := range groups {
		f := byName[groups[i].Name]
		if f.Error != "" {
			continue
		}
		display, _ := filePreview(f, cfg.Profiles)
		if display == "" {
			continue
		}
		p := cfg.Profiles[display]
		if p.text() {
			groups[i].TextPage = true
			groups[i].Text = s.savedTextPagePreview(cfg, display, f.Name)
			continue
		}
		groups[i].PreviewURL = s.savedImagePreviewURL(cfg, display, f.Name)
	}
}

// handleEditor lists the page files by page name, the plans and the device
// files, one object type per sub-tab; the pages
// tab offers a new page (ADR 0068).
func (s *Server) handleEditor(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	q := r.URL.Query()
	tab := q.Get("tab")
	switch tab {
	case "plans", "devices", "displays":
	default:
		tab = "pages"
	}
	files, err := pageFiles(cfg.Pages)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	version, goVersion := editorVersion(cfg)
	plans, err := planFiles(cfg.Plans, cfg.Timezone)
	if err != nil {
		slog.Warn("plan list for the page overview failed", "error", err)
	}
	groups := groupPageFiles(files, cfg.Profiles)
	s.fillPagePreviews(cfg, groups, files)
	cards := q.Get("view") != "list"
	v := editorListPage{Version: version, GoVersion: goVersion, Tab: tab,
		Groups: groups, Cards: cards}
	// A list names itself in the breadcrumb, so the top bar says where the
	// operator is and every page starts its content at the same height
	// (ADR 0152).
	switch tab {
	case "plans":
		v.Nav = navFor("Plans")
		v.Breadcrumb = crumbPath(crumb{Label: "Plans"})
	case "devices":
		v.Nav = navFor("Devices")
		v.Breadcrumb = crumbPath(crumb{Label: "Devices"})
	case "displays":
		v.Nav = navFor("Display types")
		v.Breadcrumb = crumbPath(crumb{Label: "Display types"})
	default:
		v.Nav = navFor("Pages")
		v.Breadcrumb = crumbPath(crumb{Label: "Pages"})
	}
	for _, p := range plans {
		row := editorPlanRow{Name: p.Name, Pages: len(p.Pages), Triggers: p.Triggers, Error: p.Error}
		if p.Error == "" {
			row.OpenURL = objectURL("/ui/plans", p.Name, nil)
		}
		v.Plans = append(v.Plans, row)
	}
	devices, err := deviceFileList(cfg.DevicesDir)
	if err != nil {
		slog.Warn("device list for the page overview failed", "error", err)
	}
	addresses := s.deviceClientIPs(cfg)
	for _, d := range devices {
		row := editorDeviceRow{ID: d.ID, Display: d.Display, MAC: d.MAC, Plan: d.Plan, Error: d.Error}
		if key, err := deviceStateKey(d.MAC); err == nil {
			row.Address = addresses[key]
		}
		if d.Error == "" {
			row.OpenURL = objectURL("/ui/devices", d.ID, nil)
			if !knownProfile(cfg.Profiles, d.Display) {
				row.Problem = fmt.Sprintf("display type %q is not configured: the device answers with 503 until its file names a configured display type", d.Display)
			}
		}
		v.Devices = append(v.Devices, row)
	}
	for _, u := range s.unclaimedDevices(cfg) {
		v.Unclaimed = append(v.Unclaimed, editorUnclaimed{
			MAC: u.MAC, Hardware: u.Hardware, Firmware: u.Firmware, Address: u.ClientIP,
			FirstSeen: editorTime(cfg, u.FirstSeen), LastSeen: editorTime(cfg, u.LastSeen),
			ClaimURL:  objectURL("/ui/devices", suggestDeviceID(u), url.Values{"new": {"1"}, "mac": {u.MAC}}),
			ForgetURL: "/api/state/devices/" + url.PathEscape(u.MAC),
		})
	}
	displays, err := displayFileList(cfg.DisplaysDir)
	if err != nil {
		slog.Warn("display type list for the page overview failed", "error", err)
	}
	for _, d := range displays {
		row := editorDisplayRow{Name: d.Name, Kind: d.Kind, Power: d.Power, Error: d.Error}
		if d.Size[0] > 0 && d.Size[1] > 0 {
			row.Size = fmt.Sprintf("%d × %d", d.Size[0], d.Size[1])
		}
		if d.Kind == kindText {
			row.Density = d.Charset
			if row.Density == "" {
				row.Density = page.CharsetUTF8
			}
			row.Gray = "—"
		} else {
			if d.PPI > 0 {
				row.Density = strconv.FormatFloat(d.PPI, 'f', -1, 64) + " ppi"
			}
			row.Gray = "1"
			if d.Gray > 1 {
				row.Gray = strconv.Itoa(d.Gray)
			}
		}
		if row.Power == "" {
			row.Power = powerAuto
		}
		if d.Error == "" {
			row.OpenURL = objectURL("/ui/display-types", d.Name, nil)
		}
		v.Types = append(v.Types, row)
	}
	// The new-page form asks for the kind: a page file serves its kind, not one
	// display type (ADR 0110). A text page still needs a character grid, so the
	// text display types name theirs.
	for _, kind := range []string{page.KindImage, page.KindText} {
		if displayOfKind(cfg.Profiles, kind) != "" {
			v.Kinds = append(v.Kinds, uiOption{Value: kind, Label: kind, Selected: len(v.Kinds) == 0})
		}
	}
	for _, n := range displayNames(cfg) {
		if p := cfg.Profiles[n]; p.text() {
			v.Grids = append(v.Grids, uiOption{Value: n, Label: fmt.Sprintf("%d×%d (%s)", p.Width, p.Height, n)})
		}
	}
	switch tab {
	case "plans":
		v.FileHint = fmt.Sprintf("%d plans", len(v.Plans))
	case "devices":
		v.FileHint = fmt.Sprintf("%d devices", len(v.Devices))
	case "displays":
		v.FileHint = fmt.Sprintf("%d display types", len(v.Types))
	default:
		v.FileHint = fmt.Sprintf("%d pages", len(v.Groups))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := editorListTmpl.Execute(w, v); err != nil {
		slog.Error("page overview rendering failed", "error", err)
	}
}

// handleEditorPage opens one page file with a preview display type. The display
// type only selects the pixels the draft is rendered for. A page without a file
// opens as a new page when the overview asked for one (&new=1).
func (s *Server) handleEditorPage(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	q := r.URL.Query()
	name := q.Get("name")
	version, goVersion := editorVersion(cfg)
	v := editorPageView{Version: version, GoVersion: goVersion, Name: name,
		Nav:        navFor("Pages"),
		Breadcrumb: crumbPath(crumb{Label: "Pages", URL: "/ui/pages"}, crumb{Label: "Page " + name}),
	}
	if !page.ValidName(name) {
		v.Error = fmt.Sprintf("page name %q: only a-z, 0-9 and -", name)
		renderEditorPage(w, v, http.StatusBadRequest)
		return
	}
	display := q.Get("display")
	if display != "" && !knownProfile(cfg.Profiles, display) {
		v.Error = fmt.Sprintf("display type %q is not configured", display)
		renderEditorPage(w, v, http.StatusBadRequest)
		return
	}
	newPage := q.Get("new") == "1"
	kindParam := q.Get("kind")
	if kindParam != "" && kindParam != page.KindImage && kindParam != page.KindText {
		v.Error = fmt.Sprintf("kind %q: expected image or text", kindParam)
		renderEditorPage(w, v, http.StatusBadRequest)
		return
	}
	if newPage && kindParam != "" {
		if display != "" && cfg.Profiles[display].text() == (kindParam == page.KindText) {
			// keep the chosen display type
		} else {
			display = displayOfKind(cfg.Profiles, kindParam)
			if display == "" {
				v.Error = fmt.Sprintf("no display type of kind %q is configured", kindParam)
				renderEditorPage(w, v, http.StatusBadRequest)
				return
			}
		}
	}
	files, err := pageFiles(cfg.Pages)
	if err != nil {
		v.Error = err.Error()
		renderEditorPage(w, v, http.StatusInternalServerError)
		return
	}
	var open *editorPageFile
	for i := range files {
		if files[i].Name == name {
			open = &files[i]
			break
		}
	}
	path, err := pageFilePath(cfg.Pages, name)
	if err != nil {
		v.Error = err.Error()
		renderEditorPage(w, v, http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			v.Error = err.Error()
			renderEditorPage(w, v, http.StatusInternalServerError)
			return
		}
		if !newPage {
			v.Error = fmt.Sprintf("there is no page %q yet", name)
			renderEditorPage(w, v, http.StatusNotFound)
			return
		}
	}
	missing := open == nil
	if display == "" {
		if missing {
			display = editorDisplay(cfg, "")
		} else {
			display, _ = filePreview(*open, cfg.Profiles)
		}
	}
	p, ok := cfg.Profiles[display]
	if !ok {
		v.Error = "no display type is configured; add one under displays/"
		renderEditorPage(w, v, http.StatusBadRequest)
		return
	}
	kind := page.KindImage
	if p.text() {
		kind = page.KindText
	}
	if open != nil && open.Kind != "" {
		kind = open.Kind
	}
	if open != nil && open.Kind != "" && p.text() != (kind == page.KindText) {
		fallback, why := filePreview(*open, cfg.Profiles)
		if fallback == "" {
			v.Error = why
			renderEditorPage(w, v, http.StatusBadRequest)
			return
		}
		display = fallback
		p = cfg.Profiles[display]
	}
	if kind == page.KindText && !p.text() {
		v.Error = fmt.Sprintf("a text page needs a text display type; %s is an image display", display)
		renderEditorPage(w, v, http.StatusBadRequest)
		return
	}
	if kind == page.KindImage && p.text() {
		v.Error = fmt.Sprintf("an image page needs an image display type; %s is a text display", display)
		renderEditorPage(w, v, http.StatusBadRequest)
		return
	}
	var parsed *page.Template
	if open != nil && open.Error == "" {
		if data, err := os.ReadFile(path); err == nil {
			if t, err := page.Parse(bytes.NewReader(data)); err == nil {
				parsed = t
			}
		}
	}
	if kind == page.KindText {
		v.TextPage = true
		if parsed != nil {
			v.Cells = parsed.Resolve(display).Cells
		}
	}
	v.Display, v.Text = display, p.text()
	v.FilePath = pageFileName(name)
	v.FileHint = v.FilePath
	// The board switch previews the same draft on every display type of the
	// page's kind. The link is the fallback without JavaScript; the script
	// switches in place without saving (issue #938). A type with a variant
	// carries a small mark (ADR 0264).
	for _, n := range displayNames(cfg) {
		if cfg.Profiles[n].text() != p.text() {
			continue
		}
		params := url.Values{}
		for key, values := range q {
			params[key] = append([]string(nil), values...)
		}
		params.Set("display", n)
		hasVariant := parsed != nil && parsed.Variants[n] != nil
		v.Displays = append(v.Displays, displayLink{Name: n, Selected: n == display, Variant: hasVariant,
			URL: objectURL("/ui/pages", name, params)})
	}
	plans, err := planFiles(cfg.Plans, cfg.Timezone)
	if err != nil {
		slog.Warn("plan list for the page editor failed", "error", err)
	}
	usedBy := plansByPage(plans)[name]
	if copied := q.Get("copied"); page.ValidName(copied) {
		v.CopiedFrom = copied
		v.CopiedPlans = usedBy
	}
	pageHash := ""
	if !missing {
		pageHash = open.Hash
	}
	v.Data = editorStateData(editorState{
		Name: name, Display: display, Kind: kind,
		Width: p.Width, Height: p.Height, TextScale: p.TextScale, New: missing,
		StatusBar:  p.StatusBar,
		PageHash:   pageHash,
		PageExists: !missing,
		Displays:   displayInfos(cfg),
		UsedBy:     usedBy,
		Rename:     renameForPage(cfg, name),
		Copy:       pageCopyAction(cfg, name),
	})
	renderEditorPage(w, v, http.StatusOK)
}

// displayInfos lists the configured display types with the kind and character
// grid a new page starts from (ADR 0110).
func displayInfos(cfg *Config) []editorDisplayInfo {
	out := []editorDisplayInfo{}
	for _, name := range displayNames(cfg) {
		p := cfg.Profiles[name]
		kind := page.KindImage
		if p.text() {
			kind = page.KindText
		}
		info := editorDisplayInfo{Name: name, Kind: kind, Width: p.Width, Height: p.Height,
			TextScale: p.TextScale, StatusBar: p.StatusBar}
		if p.text() {
			info.ScrollStep = int(p.ScrollStep / time.Millisecond)
		}
		out = append(out, info)
	}
	return out
}

// editorStateData encodes the starting state for the script. The JSON is safe
// to inline: encoding/json escapes <, > and &, so a page title can never close
// the script element.
func editorStateData(state editorState) template.JS {
	data, err := json.Marshal(state)
	if err != nil { // never expected: only strings and numbers
		slog.Error("page editor state encoding failed", "error", err)
		return "{}"
	}
	return template.JS(data)
}

// widgetsStateData encodes the starting state of the widgets page: the display
// type plus the widget, its pixel preview size and its args when the link
// carries them. The page is always an image display type, because the
// Playground offers image display types only (ADR 0124). The types of the args
// are read in the script, where the plugin schema is known.
func widgetsStateData(cfg *Config, display string, p Profile, widget string, width, height int, args map[string]string) template.JS {
	displays := []editorDisplayInfo{}
	for _, info := range displayInfos(cfg) {
		if info.Kind == page.KindImage {
			displays = append(displays, info)
		}
	}
	state := editorState{Display: display, WidgetsPage: true, Widget: widget, Args: args,
		Width: p.Width, Height: p.Height, TextScale: p.TextScale, Kind: page.KindImage,
		Displays: displays}
	if width > 0 && height > 0 {
		state.Size = &[2]int{width, height}
	}
	data, err := json.Marshal(state)
	if err != nil { // never expected: only strings and numbers
		slog.Error("widgets page state encoding failed", "error", err)
		return "{}"
	}
	return template.JS(data)
}

func renderEditorPage(w http.ResponseWriter, v editorPageView, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := editorPageTmpl.Execute(w, v); err != nil {
		slog.Error("page editor rendering failed", "error", err)
	}
}

func (s *Server) handleEditorJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(editorJS)
}

// editorTime formats a state time in the configured zone; empty for zero.
func editorTime(cfg *Config, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	loc := cfg.Timezone
	if loc == nil {
		loc = time.UTC
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

// suggestDeviceID proposes a device id for unclaimed hardware, e.g.
// "sticky-ee99". The new-device form lets the operator change it.
func suggestDeviceID(u unclaimedDevice) string {
	var b strings.Builder
	for _, r := range strings.ToLower(u.Hardware) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		}
	}
	prefix := strings.Trim(b.String(), "-")
	if prefix == "" {
		prefix = "display"
	}
	mac := strings.ReplaceAll(u.MAC, ":", "")
	return prefix + "-" + strings.ToLower(mac[max(0, len(mac)-4):])
}
