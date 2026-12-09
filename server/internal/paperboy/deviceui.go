package paperboy

import (
	"context"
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
	"slices"
	"time"

	"github.com/maehld/paperboy/server/internal/page"
)

// The device editor on top of the device API (ADR 0070): one device file with
// its display type, plan, refresh and action settings, plus a new device. Like the
// page and plan editors it is a server-rendered template and one embedded
// script, which works on the JSON model of the API.

//go:embed ui/device-editor.html
var deviceEditorTemplate string

var deviceEditorTmpl = pageTemplateCards("device-editor", deviceEditorTemplate)

//go:embed ui/device-editor.js
var deviceEditorJS []byte

// deviceEditorView is the shell of the device editor.
type deviceEditorView struct {
	Version    string
	GoVersion  string
	Nav        []navItem // the rail, with the active section (ADR 0152)
	Breadcrumb []crumb   // the path to this page
	ID         string
	FileHint   string // devices/<id>.yaml in the title
	New        bool
	Error      string
	Device     *dashboardDevice // the device card with its details and actions (ADR 0189)
	Queue      *queuePicker     // the page picker of the card (ADR 0214)
	History    *deviceHistory   // the battery curve and the wake activity (issue #558)
	Data       template.JS
	Log        []deviceLogRow // the device's recent log, newest first (ADR 0171)
}

// queuePicker is the page picker of the device editor (ADR 0214). It offers
// only the pages of the effective rotation that fit the display type.
type queuePicker struct {
	Action   string
	ClearURL string
	Pages    []queuePageOption
	Default  string // preselected page
	Current  string // page the cursor holds
	Queued   string // page queued for the next sync
	Text     bool   // the display type has no page image
}

// queuePageOption is one page of the picker, with its preview for an image
// page or none for a text page.
type queuePageOption struct {
	Name    string
	Preview string
}

// deviceLogRow is one line of the device editor's recent log.
type deviceLogRow struct {
	When    string
	Level   string
	Message string
}

// deviceEditorState is what the script needs beyond the device file: the display
// types, the plans to choose from and the defaults of paperboy.yaml, so an empty
// field can show what it inherits.
type deviceEditorState struct {
	ID           string            `json:"id"`
	New          bool              `json:"new"`
	MAC          string            `json:"mac,omitempty"` // prefill of a claimed state file (ADR 0080)
	Displays     []string          `json:"displays"`
	DisplayKinds map[string]string `json:"display_kinds,omitempty"` // name -> image or text
	Plans        []string          `json:"plans"`
	Refresh      string            `json:"refresh"` // default interval
	Rename       *renameAction     `json:"rename,omitempty"`
}

// handleDeviceEditor opens one device file. A new device starts from an empty
// file, because the API creates it on save.
func (s *Server) handleDeviceEditor(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	q := r.URL.Query()
	id := q.Get("id")
	version, goVersion := editorVersion(cfg)
	v := deviceEditorView{Version: version, GoVersion: goVersion, ID: id, FileHint: "config/devices/" + id + ".yaml",
		Nav:        navFor("Devices"),
		Breadcrumb: crumbPath(crumb{Label: "Devices", URL: "/ui/devices"}, crumb{Label: "Device " + id}),
	}
	if !page.ValidName(id) {
		v.Error = fmt.Sprintf("device id %q: only a-z, 0-9 and -", id)
		renderDeviceEditor(w, v, http.StatusBadRequest)
		return
	}
	missing := false
	if path, err := deviceFilePath(cfg.DevicesDir, id); err != nil {
		v.Error = err.Error()
		renderDeviceEditor(w, v, http.StatusBadRequest)
		return
	} else if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			v.Error = err.Error()
			renderDeviceEditor(w, v, http.StatusInternalServerError)
			return
		}
		missing = true
	}
	v.New = missing
	if missing && q.Get("new") != "1" {
		v.Error = fmt.Sprintf("there is no device %q; devices are files under devices/", id)
		renderDeviceEditor(w, v, http.StatusNotFound)
		return
	}
	kinds := map[string]string{}
	for name, profile := range cfg.Profiles {
		kinds[name] = page.KindImage
		if profile.text() {
			kinds[name] = page.KindText
		}
	}
	st := deviceEditorState{ID: id, New: missing, Displays: displayNames(cfg), DisplayKinds: kinds,
		Plans: []string{}, Refresh: time.Duration(cfg.Refresh).String()}
	if missing {
		// Claiming hardware from the devices tab prefills its MAC (ADR 0080).
		st.MAC = formatMAC(q.Get("mac"))
	}
	if !missing {
		st.Rename = &renameAction{URL: "/api/devices/" + url.PathEscape(id) + "/rename"}
		v.Log = s.deviceLogRows(cfg, id)
		v.Queue = s.queuePickerOf(r.Context(), cfg, id)
		v.Device = s.deviceCardOf(cfg, id, q)
		if v.Device != nil {
			v.Device.CanQueue = v.Queue != nil
		}
		v.History = s.deviceHistoryOf(cfg, id, s.now())
	}
	plans, err := planFiles(cfg.Plans, cfg.Timezone)
	if err != nil {
		slog.Warn("plan list for the device editor failed", "error", err)
	}
	for _, p := range plans {
		if p.Error == "" {
			st.Plans = append(st.Plans, p.Name)
		}
	}
	data, err := json.Marshal(st)
	if err != nil { // never expected: only strings and numbers
		slog.Error("device editor state encoding failed", "error", err)
		v.Error = err.Error()
		renderDeviceEditor(w, v, http.StatusInternalServerError)
		return
	}
	v.Data = template.JS(data)
	renderDeviceEditor(w, v, http.StatusOK)
}

// deviceCardOf returns the full card of one configured device: the device
// editor shows the same status as the overview, plus the details and the
// actions (ADR 0189). It answers nil for an id no device file names.
func (s *Server) deviceCardOf(cfg *Config, id string, q url.Values) *dashboardDevice {
	loc := cfg.Timezone
	if loc == nil {
		loc = time.UTC
	}
	now := s.now()
	devices := devicesByID(cfg)
	for _, d := range s.deviceInfos() {
		if d.ID != id {
			continue
		}
		card := s.dashboardCard(cfg, d, now, devices, loc)
		card.Full = true
		card.applyAlertQuery(q)
		card.applyQueueQuery(q)
		return &card
	}
	// A device file that the running configuration does not carry yet (written
	// on disk and not reloaded) still gets a card from the file alone.
	if list, err := deviceFileList(cfg.DevicesDir); err == nil {
		for _, f := range list {
			if f.ID != id || f.Error != "" {
				continue
			}
			dev := Device{ID: f.ID, Profile: f.Display, StatusBar: f.StatusBar, MAC: f.MAC, Plan: f.Plan}
			d := deviceInfo{ID: f.ID, Profile: f.Display, MAC: f.MAC, Plan: f.Plan, Status: deviceStatus(dev, deviceState{}, now)}
			card := s.dashboardCard(cfg, d, now, map[string]*Device{f.ID: &dev}, loc)
			card.Full = true
			card.applyAlertQuery(q)
			card.applyQueueQuery(q)
			return &card
		}
	}
	return nil
}

// queuePickerOf builds the page picker of one device: the pages of the
// effective rotation at this moment that fit the display type, the page the
// cursor holds and a queued page. It answers nil when the device has no plan
// or no page to offer (ADR 0214).
func (s *Server) queuePickerOf(ctx context.Context, cfg *Config, id string) *queuePicker {
	d := devicesByID(cfg)[id]
	if d == nil || d.Plan == "" || d.Problem != "" {
		return nil
	}
	now := s.now()
	res := s.resolvePlan(cfg, d, now, s.planValues(ctx, cfg, d.Plan, d.Profile, d))
	if res.plan == nil {
		return nil
	}
	pages := res.effective("", now)
	if len(pages) == 0 {
		return nil
	}
	p := &queuePicker{
		Action:   "/api/devices/" + url.PathEscape(d.ID) + "/queue",
		ClearURL: "/api/devices/" + url.PathEscape(d.ID) + "/queue/clear",
		Text:     cfg.Profiles[d.Profile].text(),
	}
	for _, name := range pages {
		opt := queuePageOption{Name: name}
		if !p.Text {
			opt.Preview = "/api/preview/" + url.PathEscape(d.Profile) + "/" + url.PathEscape(name) +
				"?device=" + url.QueryEscape(d.ID)
		}
		p.Pages = append(p.Pages, opt)
	}
	s.mu.Lock()
	if st := s.state[d.stateKey()]; st != nil {
		p.Queued = queuedPageText(st.PendingPage, now)
		p.Current = st.PageName
		// The card shows the page last served. After a queued overlay that is
		// not the cursor, so the picker marks the page the operator sees.
		if st.LastPageKind == "page" && slices.Contains(pages, st.LastPage) {
			p.Current = st.LastPage
		}
	}
	s.mu.Unlock()
	p.Default = ""
	if p.Queued != "" && slices.Contains(pages, p.Queued) {
		p.Default = p.Queued
	}
	if p.Default == "" {
		for _, opt := range p.Pages {
			if opt.Name != p.Current {
				p.Default = opt.Name
				break
			}
		}
	}
	if p.Default == "" {
		p.Default = p.Pages[0].Name
	}
	return p
}

// deviceLogRows renders the stored log of one device, newest first, for the
// device editor. The device clock supplies the time; a line the device reported
// before its first sync falls back to the moment Paperboy received it
// (ADR 0171).
func (s *Server) deviceLogRows(cfg *Config, id string) []deviceLogRow {
	var dev *Device
	for i := range cfg.Devices {
		if cfg.Devices[i].ID == id {
			dev = &cfg.Devices[i]
			break
		}
	}
	if dev == nil {
		return nil
	}
	s.mu.Lock()
	var lines []deviceLogLine
	if st := s.state[dev.stateKey()]; st != nil {
		lines = append(lines, st.Log...)
	}
	s.mu.Unlock()
	loc := cfg.Timezone
	if loc == nil {
		loc = time.UTC
	}
	rows := make([]deviceLogRow, 0, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		at := line.At
		if line.Time > 0 {
			at = time.Unix(line.Time, 0)
		}
		level := line.Level
		if level == "" {
			level = "info"
		}
		rows = append(rows, deviceLogRow{When: at.In(loc).Format("2006-01-02 15:04:05"), Level: level,
			Message: line.Message})
	}
	return rows
}

func renderDeviceEditor(w http.ResponseWriter, v deviceEditorView, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := deviceEditorTmpl.Execute(w, v); err != nil {
		slog.Error("device editor rendering failed", "error", err)
	}
}

func (s *Server) handleDeviceEditorJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(deviceEditorJS)
}
