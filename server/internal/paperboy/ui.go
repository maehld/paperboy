package paperboy

import (
	_ "embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/reading"
)

// dashboardTemplate is the operator overview. It is read-only and rendered on
// the server; the script it links only re-fetches the page and morphs the
// region that changed (ADR 0040, 0106).
//
//go:embed ui/index.html
var dashboardTemplate string

var dashboardTmpl = pageTemplateCards("dashboard", dashboardTemplate)

// deviceCardTemplate is the one device card (ADR 0189). The overview renders
// it simple, the device editor renders it full, so the two pages cannot drift
// apart.
//
//go:embed ui/device-card.html
var deviceCardTemplate string

// deviceHistoryTemplate is the battery curve and the wake activity of the
// device editor (issue #558).
//
//go:embed ui/device-history.html
var deviceHistoryTemplate string

// pageTemplateCards parses a page that renders the device card, together with
// the shared shell and the card templates.
func pageTemplateCards(name, page string) *template.Template {
	return template.Must(template.New(name).Parse(uiLayout + deviceCardTemplate + deviceHistoryTemplate + page))
}

// uiCSS is the stylesheet every operator page links, so the header, the action
// bar and the buttons cannot drift apart between the pages (ADR 0076).
//
//go:embed ui/ui.css
var uiCSS []byte

func (s *Server) handleUICSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiCSS)
}

// uiTokens are the design tokens every page links before the stylesheet: the
// colours, the type scale, the spacing and the motion (ADR 0152).
//
//go:embed ui/tokens.css
var uiTokens []byte

func (s *Server) handleUITokens(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiTokens)
}

// uiHtmx is the only third-party code the operator UI ships (ADR 0106). The
// pages that update themselves poll their own URL and let htmx morph only the
// region that changed, so an opened details block, the focus and the loaded
// previews survive a tick. Version, source and licence sit next to the file in
// ui/vendor/.
//
//go:embed ui/vendor/htmx-4.0.1.min.js
var uiHtmx []byte

func (s *Server) handleUIHtmx(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiHtmx)
}

// The logo the pages carry: the lockup in the header and the small cut as the
// icon, both copies of docs/logo/ so the binary needs no extra files (a test
// keeps the copies identical to the design files).
//
//go:embed ui/logo.svg
var uiLogo []byte

//go:embed ui/favicon.svg
var uiFavicon []byte

// uiFont is the vendored pixel font of the text previews (ADR 0116). The
// licence and the source sit next to the file in ui/fonts/.
//
//go:embed ui/fonts/dotgothic16-latin.woff2
var uiFont []byte

func (s *Server) handleUIFont(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(uiFont)
}

func (s *Server) handleUILogo(w http.ResponseWriter, r *http.Request) {
	serveSVG(w, uiLogo)
}

func (s *Server) handleUIFavicon(w http.ResponseWriter, r *http.Request) {
	serveSVG(w, uiFavicon)
}

func serveSVG(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(data)
}

// pageTemplate parses a page file together with the shared shell (ADR 0152).
// The page file is the root template, and layout.html adds the named templates
// it calls: "head", "chrome" and "chrome-end".
func pageTemplate(name, page string, funcs template.FuncMap) *template.Template {
	return template.Must(template.New(name).Funcs(funcs).Parse(uiLayout + secretFieldTemplate + page))
}

// navItem is one entry of the rail. A head is a group label and links nowhere.
// Key marks the active entry, so two entries may share a label (ADR 0152).
// Icon names the symbol of the type in the sprite of the layout, which prefixes
// the name with "i-" (issue #656); a head carries none.
type navItem struct {
	Key    string
	Label  string
	URL    string
	Icon   string
	Active bool
	Head   bool
}

// crumb is one step of the breadcrumb. The last step is the current page.
type crumb struct {
	Label   string
	URL     string
	Current bool
}

// crumbPath marks the last step as the current page (ADR 0152).
func crumbPath(items ...crumb) []crumb {
	if len(items) > 0 {
		items[len(items)-1].Current = true
	}
	return items
}

// navFor returns the rail with the section marked (ADR 0152). The key names the
// active entry: the config plugins and the release train both read "Plugins",
// and only one of them may be marked.
func navFor(section string) []navItem {
	items := []navItem{
		{Key: "Overview", Label: "Overview", URL: "/ui", Icon: "overview"},
		{Key: "Pages", Label: "Pages", URL: "/ui/pages", Icon: "pages"},
		{Key: "Plans", Label: "Plans", URL: "/ui/plans", Icon: "plans"},
		{Key: "Configuration", Label: "Configuration", Head: true},
		{Key: "Manifest", Label: "Manifest", URL: "/ui/config", Icon: "manifest"},
		{Key: "Plugin config", Label: "Plugins", URL: "/ui/config/plugins", Icon: "plugins"},
		{Key: "Devices", Label: "Devices", URL: "/ui/devices", Icon: "devices"},
		{Key: "Display types", Label: "Display types", URL: "/ui/display-types", Icon: "display-types"},
		{Key: "System", Label: "System", Head: true},
		{Key: "Playground", Label: "Playground", URL: "/ui/playground", Icon: "playground"},
		{Key: "Plugin binaries", Label: "Plugin binaries", URL: "/ui/system/plugins", Icon: "binaries"},
		{Key: "Firmware", Label: "Firmware", URL: "/ui/system/firmware", Icon: "firmware"},
		{Key: "Maintenance", Label: "Maintenance", URL: "/ui/system/maintenance", Icon: "maintenance"},
		{Key: "Logs", Label: "Logs", URL: "/ui/system/logs", Icon: "logs"},
		{Key: "About", Label: "About", URL: "/ui/system/about", Icon: "about"},
		// Stats is a group of four pages since issue #1002. The keys carry the
		// group name, so Plugins and Devices do not mark the Configuration
		// entries of the same name (ADR 0152).
		{Key: "Stats", Label: "Stats", Head: true},
		{Key: "Stats server", Label: "Server", URL: "/ui/system/stats", Icon: "server"},
		{Key: "Stats cache", Label: "Cache", URL: "/ui/system/stats/cache", Icon: "cache"},
		{Key: "Stats plugins", Label: "Plugins", URL: "/ui/system/stats/plugins", Icon: "runtime"},
		{Key: "Stats devices", Label: "Devices", URL: "/ui/system/stats/devices", Icon: "wake"},
	}
	for i := range items {
		items[i].Active = items[i].Key == section
	}
	return items
}

// objectURL builds the route of one object (ADR 0152): the collection, the
// escaped name and the remaining query. The name and the id leave the query,
// because the route carries them.
func objectURL(collection, name string, params url.Values) string {
	q := url.Values{}
	for key, value := range params {
		if key == "name" || key == "id" {
			continue
		}
		q[key] = value
	}
	target := collection + "/" + url.PathEscape(name)
	if encoded := q.Encode(); encoded != "" {
		target += "?" + encoded
	}
	return target
}

// withQuery sets one query value, so a route can call a handler that still
// reads the parameters of the old URL shape.
func withQuery(r *http.Request, key, value string) {
	q := r.URL.Query()
	q.Set(key, value)
	r.URL.RawQuery = q.Encode()
}

// uiList opens one object type of the list page under its own route: the list
// handler reads the type from the query (ADR 0152).
func (s *Server) uiList(tab string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		withQuery(r, "tab", tab)
		s.handleEditor(w, r)
	}
}

// uiObject opens one object under its own route. The handlers keep their query
// parameters, so a path and a query fill the same view.
func (s *Server) uiObject(path, query string, handle http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		withQuery(r, query, r.PathValue(path))
		handle(w, r)
	}
}

// uiCreate takes the name from a creation form and opens the object's route, so
// a GET form creates without a route of its own (ADR 0152).
func uiCreate(collection, param string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get(param)
		if name == "" {
			http.Redirect(w, r, collection, http.StatusFound)
			return
		}
		// objectURL carries the rest of the query.
		http.Redirect(w, r, objectURL(collection, name, r.URL.Query()), http.StatusFound)
	}
}

// uiLayout is the shell every operator page parses with its own template.
//
//go:embed ui/layout.html
var uiLayout string

// secretFieldTemplate is the shared ENV-or-password input of the manifest and
// plugin forms (ADR 0267).
//
//go:embed ui/secret-field.html
var secretFieldTemplate string

// uiThemeJS is the theme toggle of ADR 0152. It is a file instead of an inline
// script, so the ten pages share one copy.
//
//go:embed ui/theme.js
var uiThemeJS []byte

func (s *Server) handleUIThemeJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiThemeJS)
}

// uiTitlebarJS collapses the secondary title-bar actions into one menu on a
// narrow screen (issue #397).
//
//go:embed ui/titlebar.js
var uiTitlebarJS []byte

func (s *Server) handleUITitlebarJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiTitlebarJS)
}

// uiZoomJS opens the dashboard preview in a modal (issue #398). The dialog
// lives outside the polled region, so a tick does not close it.
//
//go:embed ui/zoom.js
var uiZoomJS []byte

func (s *Server) handleUIZoomJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiZoomJS)
}

// uiCommandJS is the command palette behind Cmd+K (ADR 0152). It reads the list
// APIs in the browser, so the server needs no search route.
//
//go:embed ui/command.js
var uiCommandJS []byte

func (s *Server) handleUICommandJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiCommandJS)
}

// uiDialogJS is the one dialog of the UI, shared by the editors (ADR 0152).
//
//go:embed ui/dialog.js
var uiDialogJS []byte

func (s *Server) handleUIDialogJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiDialogJS)
}

// uiArgsJS draws the argument fields of a widget from the plugin schema; the
// page editor and the display type editor share it (ADR 0168).
//
//go:embed ui/args.js
var uiArgsJS []byte

func (s *Server) handleUIArgsJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiArgsJS)
}

// uiConfigValueJS edits declared plugin config lists, maps, objects and
// choices recursively, with the YAML textarea as the no-JS fallback (ADR 0269).
//
//go:embed ui/config-value.js
var uiConfigValueJS []byte

func (s *Server) handleUIConfigValueJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiConfigValueJS)
}

// uiSecretJS switches a secret field between its ENV and password controls
// (ADR 0267). The server reads the same controls without JavaScript.
//
//go:embed ui/secret.js
var uiSecretJS []byte

func (s *Server) handleUISecretJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(uiSecretJS)
}

// dashboardDevice is one card of the overview. It carries display-ready texts
// so the template holds no formatting logic.
type dashboardDevice struct {
	ID             string
	Full           bool   // the device editor shows the details and the actions (ADR 0189)
	Status         string // ok, late, never or unregistered
	Type           string // display type: the operator's label for the page layout
	Hardware       string // hardware the device reports; empty until it registered
	Plan           string // plan name, "no plan" when empty
	PlanURL        string // the plan's editor, empty without a plan (ADR 0152)
	Trigger        string // page the active trigger shows, empty when none
	Content        string // page name, "notice", "battery warning" or empty
	PageURL        string // the shown page's editor, empty for a notice
	ImageURL       string // last served image, else the current page's preview; empty for a placeholder
	Waiting        string // placeholder text when there is neither an image nor text
	Power          string // charge state with the charge or voltage, e.g. "Charging · 50 %" (ADR 0051)
	BatteryBadge   string // header badge of a weak battery: "battery low" or "battery critical"
	BatteryLevel   string // "warn" or "critical", the badge's state colour; empty without a warning
	Battery        string // raw fuel gauge reading for the details, e.g. "3.83 V · 50 % · +568 mA"
	LastCharge     string // last finished charge, e.g. "2 h ago · 41 → 50 %" (issue #205, #630)
	LastChargeHint string // tooltip on the Last charge row, set when the series estimated it
	Runtime        string // estimated battery runtime, e.g. "ca. 12 d" or "still collecting" (issue #207, #236)
	RuntimeNote    string // "estimated" or "early estimate", empty while collecting
	RuntimeHint    string // tooltip on the Runtime row: the data behind it
	Readings       string // measured values of the room, e.g. "21.5 °C · 45 %" (ADR 0134)
	ReadingsKeys   string // the catalog names behind them, as the tooltip
	ReadingsSince  string // age of the oldest shown value, empty while the last sync brought it
	Width          int
	Height         int
	Text           []string // text displays: the last served lines
	Refresh        string   // "every 10 min · next in 4 min", empty when unknown
	SeenAgo        string   // last contact, "never" when unknown
	Address        string   // source address of the last contact, empty when unknown (ADR 0083)
	ServedAgo      string   // age of the last served page
	Firmware       string   // running version, available version and update status
	Family         string   // firmware family idf, empty until the device reported (ADR 0232)
	Alert          string   // why a manual alert is not available, empty when it is (ADR 0142)
	Signal         string   // a manual alert that waits for the next sync, empty when none
	Alerted        bool     // this page load follows a queued request (?alert=<id>)
	Refused        string   // why that request was refused, empty when it was not
	PendingPage    string   // page queued for the next sync, empty when none (ADR 0214)
	QueueRefused   string   // why queueing a page was refused, empty when it was not
	CanQueue       bool     // the device has a rotation to offer in the page picker
	Problem        string   // why the device cannot sync, empty when it can (ADR 0079)
	Error          string   // last render or plan error
	Stale          string   // stale widgets of the last page (ADR 0196)
	VirtualURL     string   // the plan as a virtual display, empty without a plan (ADR 0091)
}

type dashboardPage struct {
	Version    string // build label: version, commit and commit date
	GoVersion  string
	Nav        []navItem // the rail, with the active section (ADR 0152)
	Breadcrumb []crumb   // the path to this page
	FileHint   string
	Devices    []dashboardDevice
	Content    []dashboardLink     // the lists below the devices
	Downloads  *dashboardDownloads // hint about the release checks (ADR 0060), nil without a download section
}

// dashboardLink is one list below the device cards: the configuration the
// devices are made of (ADR 0153).
type dashboardLink struct {
	Label string
	URL   string
	Icon  string // the rail icon of the same destination (ADR 0152)
	Count int
}

// dashboardDownloads is the hint above the device grid: the details live on the
// train pages, so a running check no longer reloads every card.
type dashboardDownloads struct {
	Running   bool                      // a check is running right now
	Errors    []dashboardDownloadFailed // one entry per train whose last check failed
	Available string                    // a newer Paperboy release, "2.14.0 is available" (ADR 0101)
	URL       string                    // its release page, empty when the source has none
}

// dashboardDownloadFailed names one train whose last check failed (ADR 0190).
type dashboardDownloadFailed struct {
	Train string
	URL   string
	Error string
}

// handleRoot sends the bare root to the dashboard so that the instance needs
// no extra path in the browser.
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/ui", http.StatusFound)
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	cfg := s.config()
	loc := cfg.Timezone
	if loc == nil {
		loc = time.UTC
	}
	devices := devicesByID(cfg)
	// The alert form posts and redirects here: ?alert=<id> names the card that
	// asked, and ?refused=<code> why the request was not taken (ADR 0142).
	q := r.URL.Query()
	cards := []dashboardDevice{}
	for _, d := range s.deviceInfos() {
		card := s.dashboardCard(cfg, d, now, devices, loc)
		card.applyAlertQuery(q)
		cards = append(cards, card)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	page := dashboardPage{
		Version:    versionText(build, loc),
		GoVersion:  build.Go,
		Nav:        navFor("Overview"),
		Breadcrumb: crumbPath(crumb{Label: "Overview"}),
		Devices:    cards,
		Content:    contentCards(cfg),
		Downloads:  s.downloadHint(cfg),
	}
	if err := dashboardTmpl.Execute(w, page); err != nil {
		slog.Error("dashboard rendering failed", "error", err)
	}
}

// devicesByID indexes the configured devices by their id, so a card can read
// what the file decides and what only the runtime knows.
func devicesByID(cfg *Config) map[string]*Device {
	devices := map[string]*Device{}
	for i := range cfg.Devices {
		devices[cfg.Devices[i].ID] = &cfg.Devices[i]
	}
	return devices
}

// applyAlertQuery marks the card the alert form came back to: ?alert=<id>
// names it, and ?refused=<code> why the request was not taken (ADR 0142). A
// code Paperboy does not know stays silent instead of claiming that the request
// was queued.
func (card *dashboardDevice) applyAlertQuery(q url.Values) {
	if q.Get("alert") != card.ID {
		return
	}
	if code := q.Get("refused"); code != "" {
		card.Refused = alertRefusalText(code)
	} else {
		card.Alerted = true
	}
}

// applyQueueQuery marks a refused queued page on the card the form came back
// to: ?queue-refused=<code> (ADR 0214). A code Paperboy does not know stays
// silent instead of claiming that the request was queued.
func (card *dashboardDevice) applyQueueQuery(q url.Values) {
	if code := q.Get("queue-refused"); code != "" {
		card.QueueRefused = queuedPageRefusalText(code)
	}
}

// dashboardCard builds one device card. The overview renders it simple, the
// device editor renders the same card with Full, which adds the details and
// the actions (ADR 0189). Both pages take their facts from the devices API, so
// a status has exactly one implementation.
func (s *Server) dashboardCard(cfg *Config, d deviceInfo, now time.Time, devices map[string]*Device, loc *time.Location) dashboardDevice {
	profile := cfg.Profiles[d.Profile]
	image, waiting := imageText(d, profile.text())
	samples := d.batterySamples
	if len(samples) == 0 {
		samples = legacyBatterySamples(d.deviceState)
	}
	runtimeValue, runtimeNote, runtimeHint := runtimeCardFrom(d.Power, d.deviceState, samples)
	lastCharge, lastChargeHint := chargeTextFrom(d.deviceState, samples, now)
	readingsValue, readingsKeys, readingsSince := readingsText(d.deviceState, now)
	statusBar := ""
	if dev := devices[d.ID]; dev != nil {
		statusBar = dev.StatusBar
	}
	batteryBadge, batteryLevel := batteryAlert(d.deviceState.BatteryLevel)
	return dashboardDevice{
		ID:             d.ID,
		Status:         d.Status,
		Type:           d.Profile,
		Hardware:       d.Hardware,
		Plan:           planText(d.Plan),
		PlanURL:        planURLFor(d.Plan),
		Trigger:        d.Trigger,
		Content:        contentText(d.deviceState),
		PageURL:        pageURLFor(d.deviceState),
		ImageURL:       image,
		Waiting:        waiting,
		Power:          powerText(d.Power, d.deviceState),
		BatteryBadge:   batteryBadge,
		BatteryLevel:   batteryLevel,
		Battery:        batteryText(d.deviceState),
		LastCharge:     lastCharge,
		LastChargeHint: lastChargeHint,
		Runtime:        runtimeValue,
		RuntimeNote:    runtimeNote,
		RuntimeHint:    runtimeHint,
		Readings:       readingsValue,
		ReadingsKeys:   readingsKeys,
		ReadingsSince:  readingsSince,
		Width:          profile.Width,
		Height:         profile.Height,
		Text:           d.LastText,
		Refresh:        refreshText(d.deviceState, now, profile.text()),
		SeenAgo:        agoText(d.LastSeen, now),
		Address:        d.ClientIP,
		ServedAgo:      agoText(d.LastPageTime, now),
		Firmware:       firmwareText(d),
		Family:         cardFirmwareFamily(d),
		Alert:          alertOffer(devices[d.ID], d),
		Signal:         alertQueuedText(d.PendingAlert, now, loc),
		PendingPage:    queuedPageText(d.PendingPage, now),
		Problem:        d.Problem,
		Error:          d.LastError,
		Stale:          d.LastStale,
		VirtualURL:     virtualURL(d.Plan, d.Profile, statusBar),
	}
}

// contentCards counts the lists below the device cards, so the overview names
// what the instance holds without opening every list (ADR 0153). Pages and
// plans count from a directory listing, because the configuration holds only
// their paths; the display types and the plugins count from the configuration,
// which loads them. A list that does not read stays out instead of showing a
// wrong count.
func contentCards(cfg *Config) []dashboardLink {
	cards := []dashboardLink{}
	if n, err := pageCount(cfg.Pages); err == nil {
		cards = append(cards, dashboardLink{Label: "Pages", URL: "/ui/pages", Icon: "pages", Count: n})
	} else {
		slog.Warn("page count for the overview failed", "error", err)
	}
	if n, err := planCount(cfg.Plans); err == nil {
		cards = append(cards, dashboardLink{Label: "Plans", URL: "/ui/plans", Icon: "plans", Count: n})
	} else {
		slog.Warn("plan count for the overview failed", "error", err)
	}
	cards = append(cards, dashboardLink{Label: "Display types", URL: "/ui/display-types", Icon: "display-types", Count: len(cfg.Profiles)})
	cards = append(cards, dashboardLink{Label: "Plugins", URL: "/ui/config/plugins", Icon: "plugins", Count: len(cfg.Plugins)})
	return cards
}

// handleDownloadCheck starts a check of the named train in the background and
// returns to that train's page at once; a second request while the train runs
// changes nothing (ADR 0062, 0190). It is a page's only action, so it needs no
// form token.
func (s *Server) handleDownloadCheck(w http.ResponseWriter, r *http.Request) {
	t := train(r.FormValue("train"))
	switch t {
	case trainPlugins, trainFirmware:
	default:
		http.Error(w, "unknown release train", http.StatusBadRequest)
		return
	}
	cfg := s.config()
	if cfg.Download != nil && s.download.begin(t) {
		go s.runTrain(s.ctx, cfg, t)
	}
	http.Redirect(w, r, "/ui/system/"+string(t), http.StatusSeeOther)
}

// downloadHint is the dashboard's line about the release checks; nil without a
// download section. It names each failing train and links its page, so a
// failure in one train never reads as a failure of the other (ADR 0190).
func (s *Server) downloadHint(cfg *Config) *dashboardDownloads {
	if cfg.Download == nil {
		return nil
	}
	hint := &dashboardDownloads{Running: s.download.running()}
	for _, t := range []train{trainPlugins, trainFirmware} {
		if state := s.download.view(t); state.Error != "" {
			hint.Errors = append(hint.Errors, dashboardDownloadFailed{
				Train: trainLabel(t), URL: "/ui/system/" + string(t), Error: state.Error})
		}
	}
	if update := s.download.hint(); update.Version != "" {
		hint.Available, hint.URL = paperboyUpdateText(update)
	}
	return hint
}

// downloadTime prints a time of the day, with the date when it is not today.
// now is the server clock, so the page agrees with the rest of the instance.
func downloadTime(t, now time.Time, loc *time.Location) string {
	if t.IsZero() {
		return "never"
	}
	if t.In(loc).Format("2006-01-02") == now.In(loc).Format("2006-01-02") {
		return t.In(loc).Format("15:04")
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

// imageText picks what the card shows for an image display. Rendered pages
// live in memory only, so after a restart the last served image is gone; a
// page then shows through its live preview, which names the device so its
// status widgets show this device (ADR 0123). Anything else is a placeholder.
func imageText(d deviceInfo, text bool) (image, waiting string) {
	switch {
	case text && len(d.LastText) > 0:
		return "", ""
	case d.LastPageURL != "":
		return pageImageURL(d.LastPageURL, d.LastPageHash), ""
	case !text && d.LastPageKind == "page" && d.LastPage != "":
		q := url.Values{"device": {d.ID}}
		return "/api/preview/" + url.PathEscape(d.Profile) + "/" + url.PathEscape(d.LastPage) + "?" + q.Encode(), ""
	case d.LastPageHash != "" || d.LastPageKind != "":
		return "", "No image yet – waiting for the next sync"
	}
	return "", "Nothing served yet"
}

// pageImageURL names the served image together with the hash of its pixels. The
// dashboard polls itself, and a browser caches what keeps its URL: only a new
// page changes the hash, so a tick does not download the picture again (ADR
// 0106). Without a hash the route stays as it is.
func pageImageURL(imageURL, hash string) string {
	if imageURL == "" || hash == "" {
		return imageURL
	}
	return imageURL + "?h=" + hash
}

// powerState names what the device does with its battery (ADR 0051). The fuel
// gauge current is the only reading that tells charging from connected, and it
// also catches a device that drains although it reports mains; without a gauge
// the reported power source decides.
func powerState(power string, st deviceState) string {
	if st.BatteryMA != nil {
		switch {
		case *st.BatteryMA > idleMA:
			return "Charging"
		case *st.BatteryMA < -idleMA:
			return "Discharging"
		}
	}
	if power == powerMains {
		return "Connected"
	}
	return "Discharging"
}

// powerText is the card's power row: the state and either the charge or, when
// the hardware has no percentage, the voltage. The raw reading sits in the
// card's details so the row stays quiet.
func powerText(power string, st deviceState) string {
	text := powerState(power, st)
	switch {
	case st.BatteryPercent != nil:
		text += fmt.Sprintf(" · %.0f %%", *st.BatteryPercent)
	case st.BatteryVoltage != "":
		text += " · " + st.BatteryVoltage + " V"
	}
	switch st.BatteryLevel {
	case batteryWarn:
		text += " · low"
	case batteryCritical:
		text += " · critical"
	}
	return text
}

// batteryAlert names the header badge of a weak battery (ADR 0202). The power
// row keeps its own "low" or "critical" suffix, so the same state reads in two
// places.
func batteryAlert(level string) (text, state string) {
	switch level {
	case batteryWarn:
		return "battery low", "warn"
	case batteryCritical:
		return "battery critical", "critical"
	}
	return "", ""
}

// currentText prints a gauge current with its sign; an idle gauge reads 0 mA
// rather than +0.
func currentText(ma float64) string {
	if ma > -0.5 && ma < 0.5 {
		return "0 mA"
	}
	return fmt.Sprintf("%+.0f mA", ma)
}

func planText(plan string) string {
	if plan == "" {
		return "no plan"
	}
	return plan
}

// contentText names what the device is showing in plain words.
// planURLFor links the plan of a card; the dashboard opens its editor (ADR 0152).
func planURLFor(plan string) string {
	if plan == "" {
		return ""
	}
	return objectURL("/ui/plans", plan, nil)
}

// pageURLFor links the page a card shows, when it shows a page and not a notice.
func pageURLFor(st deviceState) string {
	if st.LastPageKind != "page" || st.LastPage == "" {
		return ""
	}
	return objectURL("/ui/pages", st.LastPage, nil)
}

func contentText(st deviceState) string {
	switch {
	case st.LastPageKind == "page" && st.LastPage != "":
		return st.LastPage
	case st.LastPageKind == "notice":
		return "notice"
	case st.LastPageKind == "expose":
		return "expose"
	case st.LastPageKind == "battery":
		return "battery warning"
	}
	return ""
}

// agoText renders the distance to now; the empty time means "never".
func agoText(t, now time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d d ago", int(d.Hours()/24))
}

// intervalText turns a regular interval in seconds into "every 10 min".
func intervalText(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	return "every " + waitText(time.Duration(seconds)*time.Second)
}

// waitText renders a positive duration with its two largest units, e.g. "40 s",
// "4 min" or "1 h 5 min". It rounds to the second below a minute and to the
// minute above it, so a dashboard readout does not overflow.
func waitText(d time.Duration) string {
	if d < time.Minute {
		seconds := int(d.Round(time.Second) / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		return fmt.Sprintf("%d s", seconds)
	}
	d = d.Round(time.Minute)
	if d < time.Hour {
		return fmt.Sprintf("%d min", int(d/time.Minute))
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%d h", int(d/time.Hour))
	}
	return fmt.Sprintf("%d h %d min", int(d/time.Hour), int(d/time.Minute)%60)
}

// refreshText shows the regular interval of a device and the time to its next
// sync. The reported refresh is the sleep until that sync, not the interval
// (ADR 0129), so it changes from cycle to cycle and must not read as "every".
// A text display polls instead of sleeping, so it names only its poll.
func refreshText(st deviceState, now time.Time, polling bool) string {
	if polling {
		if st.LastRefresh > 0 {
			return "polling " + intervalText(st.LastRefresh)
		}
		return ""
	}
	interval := intervalText(st.LastInterval)
	next := ""
	if st.LastRefresh > 0 && !st.LastPageTime.IsZero() {
		left := st.LastPageTime.Add(time.Duration(st.LastRefresh) * time.Second).Sub(now)
		if left <= 0 {
			next = "due now"
		} else {
			next = "next in " + waitText(left)
		}
	}
	switch {
	case interval != "" && next != "":
		return interval + " · " + next
	case interval != "":
		return interval
	}
	return next
}

// firmwareText shows the running version and, if another image is available,
// the target and the update status (ADR 0043).
// cardFirmwareFamily names the family a device reported, or nothing until the
// device has registered once (ADR 0232).
func cardFirmwareFamily(d deviceInfo) string {
	if d.Hardware == "" {
		return ""
	}
	return d.FirmwareFamily
}

func firmwareText(d deviceInfo) string {
	running := d.Firmware
	if running == "" {
		running = "unknown"
	}
	switch d.FirmwareStatus {
	case fwNone:
		if d.Firmware == "" {
			return ""
		}
		return running
	case fwCurrent:
		return running + " · current"
	case fwFailed:
		return fmt.Sprintf("%s → %s · failed %d times", running, d.FirmwareAvailable, d.FirmwareFailures)
	}
	return running + " → " + d.FirmwareAvailable + " · " + d.FirmwareStatus
}

// batteryText is the raw fuel gauge reading for the card's details: voltage,
// charge and current.
func batteryText(st deviceState) string {
	if st.BatteryVoltage == "" {
		return ""
	}
	text := st.BatteryVoltage + " V"
	if st.BatteryPercent != nil {
		text += fmt.Sprintf(" · %.0f %%", *st.BatteryPercent)
	}
	if st.BatteryMA != nil {
		text += " · " + currentText(*st.BatteryMA)
	}
	return text
}

// readingsText writes the measured values of a device for the card's details:
// "21.5 °C · 45 %", the catalog names behind them for the tooltip and, when the
// last sync brought no value, the age of the oldest one (ADR 0134). The catalog
// fixes the order, so the row reads the same on every device.
func readingsText(st deviceState, now time.Time) (text, keys, since string) {
	var parts, names []string
	var oldest time.Time
	for _, spec := range reading.Catalog {
		r, ok := st.Readings[spec.Name]
		if !ok {
			continue
		}
		parts = append(parts, spec.Format(r.Value))
		names = append(names, spec.Name)
		if oldest.IsZero() || r.At.Before(oldest) {
			oldest = r.At
		}
	}
	if len(parts) == 0 {
		return "", "", ""
	}
	text, keys = strings.Join(parts, " · "), strings.Join(names, ", ")
	// A reading older than the last contact came from an earlier sync: the value
	// still stands, but the operator has to see that it is stale.
	if !oldest.IsZero() && oldest.Before(st.LastSeen) {
		since = "since " + agoText(oldest, now)
	}
	return text, keys, since
}

// runtimeCard builds the Runtime row of a card: the value, the muted note next
// to it and the tooltip that names the data behind it (issue #207, #236). The
// row stays hidden on mains and on hardware without a battery reading, and it
// says "still collecting" until the series shows a measurable discharge.
func runtimeCard(power string, st deviceState) (value, note, hint string) {
	return runtimeCardFrom(power, st, st.BatteryHistory)
}

func runtimeCardFrom(power string, st deviceState, samples []batterySample) (value, note, hint string) {
	if power == powerMains || st.BatteryVoltage == "" {
		return "", "", ""
	}
	e := estimateBatteryFrom(st, samples)
	switch {
	case e.Charging:
		return "charging", "", "the runtime waits until the charge ends"
	case e.Samples < 2:
		return "still collecting", "", "waiting for the second sample"
	case e.Runtime > 0:
		value = runtimeText(e.Runtime, "en")
		if e.Span >= settledAfter {
			note = "estimated"
		} else {
			note = "early estimate"
		}
		return value, note, dataSpanText(e.Span) + " of data"
	case e.OverYear:
		if e.Span >= settledAfter {
			note = "estimated"
		} else {
			note = "early estimate"
		}
		return "over a year", note, dataSpanText(e.Span) + " of data"
	case e.Wait > 0:
		return "still collecting", "", dataSpanText(e.Span) + " of data · estimate in " + runtimeText(e.Wait, "en")
	}
	return "still collecting", "", dataSpanText(e.Span) + " of data · no discharge yet"
}

// chargeText is the details line for the last finished charge: when it ended
// and what it did (issue #205, #630). Only what the hardware reported is shown,
// so a gauge without a percentage shows the voltage instead. A charge the series
// estimated has no ends; its tooltip names the source.
func chargeText(st deviceState, now time.Time) (text, hint string) {
	return chargeTextFrom(st, st.BatteryHistory, now)
}

func chargeTextFrom(st deviceState, samples []batterySample, now time.Time) (text, hint string) {
	charge, ok := lastChargeOfFrom(st, samples)
	if !ok {
		return "", ""
	}
	text = agoText(charge.End, now)
	if charge.Inferred {
		return text, "Estimated from the hourly battery series: no charger or gauge reports this charge."
	}
	if from, to := charge.From, charge.To; from != nil && to != nil {
		switch {
		case from.Percent != nil && to.Percent != nil:
			text += fmt.Sprintf(" · %.0f → %.0f %%", *from.Percent, *to.Percent)
		case from.Volts != "" && to.Volts != "":
			text += " · " + from.Volts + " → " + to.Volts + " V"
		}
	}
	return text, ""
}
