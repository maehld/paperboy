package paperboy

import (
	"fmt"
	"image"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/reading"
)

// syncSession is one wake of a device. serveSync walks it phase by phase: apply
// changes the state under the lock, persist writes it, render draws the page,
// and finish stores what the device shows and builds the answer. A field that
// crosses a phase boundary sits here.
type syncSession struct {
	s              *Server
	cfg            *Config
	d              *Device
	st             *deviceState
	req            *syncRequest
	now            time.Time
	opt            syncOptions
	plan           planResolution
	generation     uint64
	batterySamples []batterySample
	batteryPending batteryPending

	prevPower, prevCharger, prevLevel string
	logged                            deviceState
	powerChanged                      bool
	stateData                         []byte
	critical                          bool
	stale                             bool
	offer                             *firmwareOffer
	events                            []syncEvent
	buttons                           []string
	input                             bool
	textDisplay                       bool
	power                             string
	floor                             time.Duration
	choice                            planChoice
	alert                             bool
	alertSource                       string
	exposeShow                        bool
	exposePages                       []string
	exposeSelected                    string
	exposePatchRects                  []image.Rectangle
	wake                              *syncWake

	served               servedPage
	refresh              time.Duration
	timerSource          string
	hintSource           string // plugin/widget or plugin/value of a winning hint (ADR 0292)
	shownKind, shownPage string
	errText              string
	textPart             *syncText
	pageData             []byte
	wakeRow              *wakeEvent
	prevSeen             time.Time // last contact before this sync, for the wake stream
}

// serveSync applies one wake to the state of a device and answers what to show
// and when to come back (ADR 0042). The caller has resolved the device and
// holds no lock; page selection happens under the state lock, rendering and
// plugin calls do not.
func (s *Server) serveSync(cfg *Config, d *Device, st *deviceState, req *syncRequest, now time.Time, opt syncOptions) syncResponse {
	if !opt.virtual {
		// Virtual displays have no device file; their syncs would muddy the
		// numbers of the real devices (ADR 0091, 0104).
		defer s.stats.Start("sync.device:" + d.ID)()
	}
	trace := opt.trace
	if trace != nil && trace.device == "" {
		trace.device = d.ID
	}
	x := &syncSession{s: s, cfg: cfg, d: d, st: st, req: req, now: now, opt: opt, generation: opt.generation}
	if !opt.virtual {
		x.batterySamples = s.readBatterySamples(d.stateKey())
	}
	// The plan, its rule and the pages that fit are read before the state lock
	// (ADR 0138): a slow page file must not block the other devices.
	resolveDone := s.phaseTimer(trace, "sync.resolve", "resolve")
	x.plan = s.resolvePlan(cfg, d, now, opt.values)
	resolveDone()
	applyDone := s.phaseTimer(trace, "sync.apply", "apply")
	x.apply()
	applyDone()
	if x.stale {
		// The response belongs to a connection the device left with its old
		// run. Keep it minimal and render no plugins for it (ADR 0211).
		return staleSyncResponse(cfg, d, x.st, now)
	}
	persistDone := s.phaseTimer(trace, "sync.persist", "persist")
	x.persist()
	persistDone()
	renderDone := s.phaseTimer(trace, "sync.render", "render")
	x.render()
	renderDone()
	finishDone := s.phaseTimer(trace, "sync.finish", "finish")
	resp := x.finish()
	finishDone()
	return resp
}

// allEvents merges the events and swipes of a request in event-ID order. The
// firmware shares one counter for buttons, taps and swipes, so the IDs keep
// the order of inputs (ADR 0064, 0227).
func (r *syncRequest) allEvents() []syncEvent {
	if len(r.Swipes) == 0 {
		return r.Events
	}
	all := make([]syncEvent, 0, len(r.Events)+len(r.Swipes))
	all = append(all, r.Events...)
	for _, sw := range r.Swipes {
		all = append(all, syncEvent{ID: sw.ID, Type: "swipe", Direction: sw.Direction})
	}
	slices.SortStableFunc(all, func(a, b syncEvent) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		default:
			return 0
		}
	})
	return all
}

// highestEventID returns the highest positive event ID of a request, or 0 when
// it carries none. The deduplication uses it to tell a restarted counter from a
// retry: a retry of the request that set last_event_id carries that same ID.
func highestEventID(events []syncEvent) int64 {
	var highest int64
	for _, e := range events {
		if e.ID > highest {
			highest = e.ID
		}
	}
	return highest
}

// applyEventSession folds the session of a request into the device state. It
// reports whether the request belongs to a run the device already left and
// whether a new run started. The run counter is monotonic, so a lower session
// is stale and a higher one resets the event ID. Callers hold the state lock.
func applyEventSession(st *deviceState, req *syncRequest, device string) (stale, newRun bool) {
	highest := highestEventID(req.allEvents())
	switch {
	case req.Session == 0:
		// An older firmware omits the session, or the firmware lost its NVS
		// counter. Keep the stored session as the floor and infer the restart
		// from the IDs: a power cycle resets, and a highest ID below the stored
		// one is no retry of the applied request (ADR 0064, 0211). A recovered
		// lower counter stays stale; the operator forgets the state or pairs
		// again.
		if st.EventSession != 0 && !st.SessionLost {
			slog.Warn("device session unavailable; using event IDs", "device", device)
			st.SessionLost = true
		}
		if req.Reason == "powercycle" && (highest == 0 || highest < st.LastEventID) {
			st.LastEventID = 0
		}
		if highest > 0 && highest < st.LastEventID {
			slog.Warn("device event counter restarted", "device", device, "reason", req.Reason,
				"event", highest, "last_event", st.LastEventID)
			st.LastEventID = 0
		}
		return false, false
	case st.EventSession == 0 && st.SessionFloor != 0:
		// A pairing reset kept the old run as the floor. A lower session is
		// the reflashed display; an equal or higher one belongs to the old run.
		if req.Session < st.SessionFloor {
			slog.Info("device session reset", "device", device, "session", req.Session, "floor", st.SessionFloor)
			st.EventSession = req.Session
			st.SessionFloor = 0
			st.SessionLost = false
			st.LastEventID = 0
			return false, true
		}
		slog.Info("stale device session", "device", device, "session", req.Session, "floor", st.SessionFloor)
		return true, false
	case st.EventSession == 0:
		// The first sync with a session. The RTC block may be new with this
		// firmware, so start the event IDs over.
		slog.Info("device session known", "device", device, "session", req.Session)
		st.EventSession = req.Session
		st.SessionLost = false
		st.LastEventID = 0
		return false, true
	case req.Session == st.EventSession:
		// The same run: the event IDs deduplicate as usual.
		st.SessionLost = false
		return false, false
	case req.Session < st.EventSession:
		// A run before the current one. The counter only grows, so this is a
		// late request, not a restart.
		slog.Info("stale device session", "device", device, "session", req.Session, "current", st.EventSession)
		return true, false
	default:
		// The RTC block and with it the event counter started again.
		slog.Info("device session changed", "device", device, "session", req.Session, "last_event", st.LastEventID)
		st.EventSession = req.Session
		st.SessionLost = false
		st.LastEventID = 0
		return false, true
	}
}

// staleRequest reports whether a sync already belongs to an old run, so the
// handler can answer it before it resolves plan values or pages (ADR 0211).
func staleRequest(st *deviceState, req *syncRequest, generation uint64) bool {
	if st.Generation != generation {
		return true
	}
	if req.Session == 0 {
		return false
	}
	if st.EventSession == 0 {
		return st.SessionFloor != 0 && req.Session >= st.SessionFloor
	}
	return req.Session < st.EventSession
}

// staleSyncResponse answers a request from an old run with the last page, so
// the firmware sees no change and does not download or repaint (ADR 0211).
func staleSyncResponse(cfg *Config, d *Device, st *deviceState, now time.Time) syncResponse {
	resp := syncResponse{
		RefreshS: 60,
		Sleep:    cfg.power(d, st.ReportedPower) == powerBattery,
		Time:     now.Unix(),
		Rotation: cfg.rotation(d),
		Settings: deviceSyncSettings(d),
	}
	if st.LastPagePath != "" && st.LastPageHash != "" {
		mode := imageModeForProfile(cfg.Profiles[d.Profile])
		if st.LastPageKind == "expose" {
			mode = imageModeMono
		}
		resp.Image = &syncImage{Path: st.LastPagePath, Hash: st.LastPageHash, Mode: mode}
	}
	return resp
}

// apply folds the request into the state, chooses the page and takes the one
// snapshot the sync persists. It holds the state lock for all of it: the sync
// writes many fields at once, and a half-applied wake would be worse than a
// short wait. Plugin calls do not happen here.
func (x *syncSession) apply() {
	s, cfg, d, st, req, now, opt := x.s, x.cfg, x.d, x.st, x.req, x.now, x.opt
	lockStart := time.Now()
	s.lock("sync.lock")
	if x.opt.trace != nil {
		x.opt.trace.add("lock", time.Since(lockStart))
	}
	defer s.mu.Unlock()
	if st.Generation != x.generation {
		// A pairing rotated the key and started the runs over; this request
		// belongs to the state before it (ADR 0211).
		x.stale = true
		x.power = cfg.power(d, st.ReportedPower)
		return
	}
	// A session names one run of the RTC block and changes with the event
	// counter (ADR 0211). A late request from an old run is answered without
	// touching the state.
	stale, _ := applyEventSession(st, req, d.ID)
	x.stale = stale
	if stale {
		x.power = cfg.power(d, st.ReportedPower)
		return
	}
	// The journal gets one line when the power source or the charger state
	// changes instead of repeating it on every sync (issue #200).
	x.prevPower, x.prevCharger = st.ReportedPower, chargerState(*st)
	firstContact := st.LastSeen.IsZero()
	x.prevSeen = st.LastSeen
	st.LastSeen = now
	st.ClientIP = opt.clientIP
	st.WakeReason = req.Reason
	if req.Firmware != "" {
		st.Firmware = req.Firmware
	}
	if req.Hardware != "" {
		st.Hardware = req.Hardware
	}
	if family, err := reportedFirmwareFamily(req.Family); err == nil {
		st.FirmwareFamily = family
	}
	if req.RSSI != nil {
		st.RSSI = strconv.Itoa(*req.RSSI)
	}
	if req.Power != "" {
		st.ReportedPower = req.Power
	}
	if b := req.Battery; b != nil {
		st.BatteryVoltage = strconv.FormatFloat(b.Volts, 'f', 2, 64)
		st.BatteryPercent, st.BatteryMAH, st.BatteryMA = b.Percent, b.MAH, b.MA
		st.BatteryCharging = b.Charging
		if opt.virtual {
			trackCharge(st, b, now)
		} else {
			x.batteryPending = trackBattery(st, b, now, cfg.Timezone)
			if x.batteryPending.sample != nil {
				x.batterySamples = append(x.batterySamples,
					batterySampleFromRow(*x.batteryPending.sample))
			}
		}
	}
	// Readings are the measured values of this wake, e.g. the room's
	// temperature and humidity. A name the catalog does not know, a missing
	// value and an implausible number are discarded, so a sensor fault never
	// costs the device its page (ADR 0134).
	if len(req.Readings) > 0 {
		if st.Readings == nil {
			st.Readings = map[string]deviceReading{}
		}
		for _, r := range req.Readings {
			spec, ok := reading.Lookup(r.Name)
			if !ok {
				slog.Debug("ignoring an unknown reading", "device", d.ID, "reading", r.Name)
				continue
			}
			if r.Value == nil {
				slog.Warn("discarding a reading without a value", "device", d.ID, "reading", r.Name)
				continue
			}
			if !spec.Valid(*r.Value) {
				slog.Warn("discarding an implausible reading", "device", d.ID, "reading", r.Name, "value", *r.Value)
				continue
			}
			st.Readings[r.Name] = deviceReading{Value: *r.Value, At: now}
		}
	}
	x.prevLevel = st.BatteryLevel
	st.BatteryLevel = nextBatteryLevel(st.Hardware, x.prevLevel, st.BatteryVoltage, st.BatteryPercent)
	x.critical = st.BatteryLevel == batteryCritical
	if !opt.virtual {
		s.settleFirmwareLocked(d, st)
		x.offer = s.offerFirmwareLocked(d, st, cfg, opt.firmware, req.Battery, now)
	}

	x.input = req.Reason == "button" || req.Reason == "touch" || req.Reason == "motion" || req.Reason == "menu" ||
		req.Reason == "result"
	for _, e := range req.allEvents() {
		// A retried sync resends the same event IDs; anything at or below the
		// last applied ID is a repeat (ADR 0064).
		if e.ID > 0 {
			if e.ID <= st.LastEventID {
				slog.Debug("ignoring repeated event", "device", d.ID,
					"event", e.ID, "last_event", st.LastEventID)
				continue
			}
			st.LastEventID = e.ID
		}
		x.events = append(x.events, e)
		x.input = true
		if e.Type == "button" {
			x.buttons = append(x.buttons, e.Button)
		}
	}

	x.power = cfg.power(d, st.ReportedPower)
	x.floor = cfg.minRefresh(d, st.ReportedPower)
	x.textDisplay = cfg.Profiles[d.Profile].text()
	// The expose view belongs to the visible pages of the plan at this moment
	// (ADR 0226). The input handling runs under the state lock like the page
	// cursor.
	var base []string
	if x.plan.plan != nil {
		base = x.plan.effective("", now)
	}
	prevExposeSelected, prevExposeScreen, prevExposePages := "", "", false
	if st.Expose != nil {
		prevExposeSelected, prevExposeScreen = st.Expose.Selected, st.Expose.Screen
		prevExposePages = slices.Equal(st.Expose.Pages, base)
	}
	expose := x.applyExpose(cfg, d, st, base)
	x.exposeShow, x.exposePages, x.exposeSelected = expose.open, expose.pages, expose.selected
	x.exposePatchRects = nil
	if expose.open && x.req.Partial && x.req.Buffer && st.Expose != nil && prevExposePages && prevExposeScreen != "" &&
		x.req.Shown == prevExposeScreen && prevExposeSelected != "" && expose.selected != "" &&
		prevExposeSelected != expose.selected {
		x.exposePatchRects = exposePatchRects(cfg.Profiles[d.Profile], base, prevExposeSelected, expose.selected)
	}
	// Button input keeps the trigger decision and the alert quiet, even when
	// home does not page (ADR 0158, 0161). A tap that confirms a page acts the
	// same way.
	buttonInput := len(x.buttons) > 0 || expose.confirmed
	// A button pages; next and previous belong to the expose view while it is
	// open. A long next or previous jumps to the first or last page.
	pageButtons := expose.pageButtons
	switch {
	case x.critical: // the warning replaces all pages; buttons only show it again
		// The cursor starts over when the pages return.
		st.Page, st.PageName = 0, ""
	case d.Plan != "":
		planDone := x.s.phaseTimer(x.opt.trace, "sync.plan", "plan")
		planState := st
		if expose.open {
			// A tap on the overlay only changes the selection. Plan values,
			// cursor and trigger stay as they are until home confirms (ADR 0226).
			peek := *st
			planState = &peek
			if len(pageButtons) > 0 {
				// A page key before home opened the view changed the cursor; let
				// the plan apply it, but keep the queued page waiting.
				planState = st
			}
		}
		x.choice = s.choosePlanPage(x.plan, cfg, d, planState, now, firstContact, req.Reason == "timer", pageButtons, buttonInput, false, !expose.open, x.batterySamples)
		planDone()
	default:
		x.choice.title, x.choice.text = cfg.texts().noPlan()
	}
	if expose.open && x.exposeSelected == "" && slices.Contains(base, x.choice.name) {
		x.exposeSelected = x.choice.name
		if st.Expose != nil {
			st.Expose.Selected = x.exposeSelected
		}
	}
	if expose.open && len(pageButtons) > 0 && slices.Contains(base, x.choice.name) {
		x.exposeSelected = x.choice.name
		if st.Expose != nil {
			st.Expose.Selected = x.exposeSelected
		}
	}
	// The rule or the operator asks for a signal (ADR 0131, 0142). The request
	// is consumed here, before the snapshot, so it is one-shot and stored with
	// the rest of this sync.
	x.alert, x.alertSource = x.choice.alert, "rule"
	if expose.open {
		x.alert, x.alertSource = false, ""
	}
	if !opt.virtual && !expose.open && takeManualAlert(d, st, now, x.critical) {
		x.alertSource = "manual"
		if x.alert {
			x.alertSource = "rule+manual"
		}
		x.alert = true
	}
	x.logged = st.clone()
	x.powerChanged = x.prevPower != x.logged.ReportedPower || x.prevCharger != chargerState(x.logged)
	if !opt.virtual {
		x.stateData = s.stateSnapshotLocked(st)
	}
}

// persist writes the snapshot and the journal lines of this wake; the state
// lock is already released.
func (x *syncSession) persist() {
	s, d, req := x.s, x.d, x.req
	writeDone := s.phaseTimer(x.opt.trace, "sync.state_write", "state_write")
	s.saveState(d.stateKey(), x.stateData)
	writeDone()
	if !x.opt.virtual {
		// The device log store is append-only and takes no state lock
		// (ADR 0288). The per-device lock keeps the order of one device.
		s.appendDeviceLog(d.stateKey(), req.Log, x.now)
		s.persistBattery(d.stateKey(), x.batteryPending, x.cfg.Timezone)
	}
	s.logDevice(d.ID, req.Log)
	for _, e := range x.events {
		switch e.Type {
		case "touch":
			slog.Info("display touch", "device", d.ID, "x", e.X, "y", e.Y)
		case "swipe":
			slog.Info("display swipe", "device", d.ID, "direction", e.Direction)
		case "button":
			if e.HoldMS > 0 {
				slog.Info("display button held", "device", d.ID, "button", e.Button, "hold_ms", e.HoldMS)
			}
		}
	}
}

// render draws what the device gets: the battery warning, a plan page or the
// notice without a plan. No lock is held, so a slow page or a panicking
// template never blocks another device.
func (x *syncSession) render() {
	s, cfg, d, now := x.s, x.cfg, x.d, x.now
	timerSource := timerSourceCeiling
	switch {
	case x.critical:
		// The battery warning uses the device refresh as its ceiling.
		if p := cfg.Profiles[d.Profile]; p.text() {
			title, text := cfg.texts().criticalBattery()
			x.served = s.hint(cfg, d.Profile, title, text)
		} else {
			x.served = s.notice(d.Profile, criticalBatteryImage(p, cfg.texts(), x.logged.BatteryPercent))
		}
		x.served.refresh = d.refresh()
	case x.exposeShow:
		x.served = s.renderExpose(cfg, d, x.exposePages, x.exposeSelected, x.exposePatchRects)
		x.served.name = ""
		x.served.page, x.served.pages = x.choice.page, x.choice.pages
		x.served.refresh, x.served.interval = x.choice.refresh, x.choice.interval
		timerSource = x.choice.timerSource
	case d.Plan != "":
		purpose := "sync"
		if x.opt.virtual {
			purpose = "virtual"
		}
		x.served = s.renderPlan(cfg, d, x.choice, now, false, purpose, x.opt.trace)
		timerSource = x.choice.timerSource
		if x.served.name == "" {
			timerSource = timerSourceNotice
		}
	default:
		x.served = s.hint(cfg, d.Profile, x.choice.title, x.choice.text)
		timerSource = timerSourceNotice
	}
	if x.served.interval == 0 {
		x.served.interval = x.served.refresh
	}
	if x.served.refresh < x.floor {
		x.served.refresh = x.floor
		timerSource = timerSourceFloor
	}
	if x.served.interval < x.floor {
		x.served.interval = x.floor
	}
	// A plugin hint wakes the device when the shown page or a trigger
	// condition value may change. It only shortens the sleep and never goes
	// below the floor (ADR 0265). Text displays keep polling.
	hintSource := ""
	if !x.critical && !x.textDisplay {
		shownHint := changeHint{at: x.served.nextChange, source: x.served.nextSource}
		if until, source, ok := nextHintUntil(now, x.opt.valuesHint, shownHint); ok {
			if cap := max(x.floor, until); cap < x.served.refresh {
				x.served.refresh = cap
				if cap <= x.floor {
					timerSource = timerSourceFloor
				} else {
					timerSource = timerSourceHint
					hintSource = source
				}
			}
		}
	}
	x.timerSource = timerSource
	x.hintSource = hintSource
	x.refresh = x.served.refresh
	// A timer sync lands on the grid of its interval, so a page that shows a
	// clock, a departure or a schedule is composed at that time (ADR 0129).
	// A plan boundary or the page timeout shortened the sleep already: that cap
	// wins, and the next sync aligns again.
	if !x.textDisplay && x.refresh == x.served.interval {
		if aligned := alignRefresh(now, x.served.interval, x.floor, cfg.Timezone); aligned > 0 {
			x.refresh = aligned
		}
	}
	// Remember what the device was pointed at, so /api/devices can show the
	// current content. Rendering happened above, outside the lock.
	x.shownKind, x.shownPage = "page", x.served.name
	switch {
	case x.critical:
		x.shownKind, x.shownPage = "battery", ""
	case x.served.expose:
		x.shownKind, x.shownPage = "expose", ""
	case x.served.name == "":
		x.shownKind = "notice"
	}
	x.errText = ""
	switch {
	case x.choice.err != nil:
		x.errText = shortError(x.choice.err)
	case x.served.err != nil:
		x.errText = shortError(x.served.err)
	}
}

// changeHint is one next_change hint and the reference that gave it. Source
// is "plugin/widget" for a shown page and "plugin/value" for a trigger
// condition value (ADR 0292).
type changeHint struct {
	at     time.Time
	source string
}

// nextHintUntil returns the time until the earliest plugin change hint and
// the source that gave it, or ok false when no hint is set. A hint at or
// before now returns 0 and true, so the floor bounds the sleep (ADR 0265). On
// a tie the first hint wins.
func nextHintUntil(now time.Time, hints ...changeHint) (time.Duration, string, bool) {
	var earliest changeHint
	for _, h := range hints {
		if h.at.IsZero() {
			continue
		}
		if earliest.at.IsZero() || h.at.Before(earliest.at) {
			earliest = h
		}
	}
	if earliest.at.IsZero() {
		return 0, "", false
	}
	if !earliest.at.After(now) {
		return 0, earliest.source, true
	}
	return earliest.at.Sub(now), earliest.source, true
}

// finish stores what the device now shows and builds the answer.
func (x *syncSession) finish() syncResponse {
	s, cfg, d, now, opt := x.s, x.cfg, x.d, x.now, x.opt
	lockStart := time.Now()
	s.lock("sync.lock")
	if opt.trace != nil {
		opt.trace.add("lock", time.Since(lockStart))
	}
	if st := x.st; st != nil {
		st.LastPage, st.LastPageKind, st.LastPageHash = x.shownPage, x.shownKind, x.served.hash
		st.LastPagePath = x.served.path
		st.LastPages = x.served.pages
		st.LastPageTime, st.LastRefresh, st.LastInterval = now, int(x.refresh.Seconds()), int(x.served.interval.Seconds())
		st.LastText = x.served.lines
		st.LastError = x.errText
		st.LastStale = strings.Join(x.served.stale, ", ")
		if x.served.expose && st.Expose != nil {
			st.Expose.Screen = x.served.hash
			st.Expose.Pages = append([]string(nil), x.exposePages...)
			x.wake = exposeWake(st.Expose, now, x.critical)
		} else {
			x.wake = nil
		}
		if x.textDisplay {
			x.textPart, st.ScrollHash = textResponse(x.served, cfg.Profiles[d.Profile], st.ScrollHash)
		}
		if !opt.virtual {
			// The activity panel counts this wake and whether the device has to
			// paint, so the operator sees what the battery costs (issue #558). A
			// text display updates its lines; only an image page has a redraw.
			redraw := !x.textDisplay && x.req.Shown != x.served.hash
			recordWake(st, x.req.Reason, redraw, now, cfg.Timezone)
			event := wakeEvent{At: now, Reason: normalizeWakeReason(x.req.Reason), Page: x.shownPage,
				Kind: x.shownKind, Redraw: redraw,
				RefreshS: int(x.refresh.Seconds()), TimerSource: x.timerSource, HintSource: x.hintSource,
				BatteryVolts: x.logged.BatteryVoltage, BatteryPercent: copyFloat(x.logged.BatteryPercent),
				BatteryMAH: copyFloat(x.logged.BatteryMAH), BatteryMA: copyFloat(x.logged.BatteryMA),
				BatteryCharging: copyBool(x.logged.BatteryCharging)}
			if !x.prevSeen.IsZero() {
				event.SleepMS = now.Sub(x.prevSeen).Milliseconds()
			}
			event = normalizeWakeEvent(event, x.req.AwakeMS)
			x.wakeRow = &event
			x.pageData = s.stateSnapshotLocked(st)
		}
	}
	s.mu.Unlock()
	writeDone := s.phaseTimer(opt.trace, "sync.state_write", "state_write")
	s.saveState(d.stateKey(), x.pageData)
	writeDone()
	if x.wakeRow != nil {
		s.appendWakeEvent(d.stateKey(), *x.wakeRow)
	}
	x.logPower()
	listen := time.Duration(0)
	if x.input && !x.textDisplay && !opt.virtual {
		// The input window keeps the device awake for the next key press or
		// motion wake.
		listen = listenAfterInput
	}
	listen, x.wake = fitWakeToListen(listen, x.wake)
	x.logSync()
	resp := syncResponse{
		RefreshS: int(x.refresh.Seconds()),
		ListenS:  int(listen.Seconds()),
		Sleep:    x.power == powerBattery,
		Time:     now.Unix(),
		Rotation: cfg.rotation(d),
		Settings: deviceSyncSettings(d),
		Firmware: x.offer,
		Wake:     x.wake,
	}
	// The rule or the operator decides whether to signal; the device file
	// decides which methods it may use (ADR 0132). The firmware ignores a
	// method it lacks.
	if x.alert {
		resp.Beep, resp.Blink = d.alertMethods()
	}
	if x.textDisplay {
		if x.textPart == nil { // the state vanished between rendering and the final lock
			x.textPart, _ = textResponse(x.served, cfg.Profiles[d.Profile], "")
		}
		resp.Text = x.textPart
	} else {
		mode := imageModeForProfile(cfg.Profiles[d.Profile])
		if x.served.expose {
			mode = imageModeMono
		}
		resp.Image = &syncImage{Path: x.served.path, Hash: x.served.hash, Mode: mode}
		if !opt.virtual && x.req.Partial && x.req.Buffer && len(x.served.patches) > 0 && x.served.hash != x.req.Shown {
			resp.Patches = x.served.patches
		}
	}
	return resp
}

// logPower writes the journal lines about the power source and the battery
// level; they differ from the previous sync or are warnings.
func (x *syncSession) logPower() {
	d := x.d
	logged := x.logged
	if x.powerChanged {
		attrs := []any{"device", d.ID, "power", x.power}
		if charger := chargerState(logged); charger != "" {
			attrs = append(attrs, "charger", charger)
		}
		if logged.BatteryVoltage != "" {
			attrs = append(attrs, "battery", logged.BatteryVoltage)
		}
		if logged.BatteryMA != nil {
			attrs = append(attrs, "battery_ma", fmt.Sprintf("%+.0f", *logged.BatteryMA))
		}
		slog.Info("power changed", attrs...)
	}
	if logged.BatteryLevel != x.prevLevel {
		level := logged.BatteryLevel
		if level == batteryOK {
			level = "ok"
		}
		slog.Warn("battery warning", "device", d.ID, "level", level, "battery", logged.BatteryVoltage)
	}
}

// logSync writes the one display line of this wake: page, rule, reason and the
// values an operator uses to explain what the device shows.
func (x *syncSession) logSync() {
	d, req := x.d, x.req
	pageName := x.served.name
	switch {
	case x.critical:
		pageName = "battery"
	case x.served.expose:
		pageName = "expose"
	case pageName == "":
		pageName = "notice"
	}
	if x.opt.trace != nil {
		x.opt.trace.page = pageName
		x.opt.trace.virtual = x.opt.virtual
	}
	attrs := []any{"device", d.ID, "page", pageName}
	if x.served.pages > 1 {
		attrs = append(attrs, "index", x.served.page, "pages", x.served.pages)
	}
	attrs = append(attrs, "trigger", x.logged.Trigger, "reason", req.Reason)
	if x.alert {
		attrs = append(attrs, "alert", x.alertSource)
	}
	if len(x.buttons) > 0 {
		attrs = append(attrs, "buttons", strings.Join(x.buttons, ","))
	}
	attrs = append(attrs, "changed", req.Shown != x.served.hash, "battery", x.logged.BatteryVoltage,
		"rssi", x.logged.RSSI, "refresh", x.refresh, "power", x.power)
	// The fuel gauge current shows whether the battery is charging (positive)
	// or discharging (negative); only devices with a gauge send it.
	if x.logged.BatteryMA != nil {
		attrs = append(attrs, "battery_ma", fmt.Sprintf("%+.0f", *x.logged.BatteryMA))
	}
	// The charger's own state (the Sticky's STAT pin) next to the gauge
	// current, so the log shows when the two disagree.
	if x.logged.BatteryCharging != nil {
		charger := "idle"
		if *x.logged.BatteryCharging {
			charger = "charging"
		}
		attrs = append(attrs, "charger", charger)
	}
	slog.Info("display sync", attrs...)
}
