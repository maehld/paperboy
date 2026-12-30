package paperboy

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/atomicfile"
)

// deviceState is persisted per device in state/devices/<MAC>.json (ADR 0080).
type deviceState struct {
	APIKey   string `json:"api_key"`
	Page     int    `json:"page"`
	PageName string `json:"page_name,omitempty"` // page the cursor holds; a plan edit follows it (ADR 0133)
	Trigger  string `json:"trigger,omitempty"`   // page a trigger shows right now (ADR 0158)
	// PageBeforeTrigger is the page the trigger displaced, for on_refresh:
	// current when the trigger page leaves the list again (ADR 0158).
	PageBeforeTrigger string `json:"page_before_trigger,omitempty"`
	// Expose holds an open expose view (ADR 0226).
	Expose *exposeState `json:"expose,omitempty"`
	// TriggerShown marks a show: once trigger whose page waits for its restore
	// on the next sync without a button role (ADR 0200).
	TriggerShown    bool      `json:"trigger_shown,omitempty"`
	FirstSeen       time.Time `json:"first_seen,omitzero"`
	LastSeen        time.Time `json:"last_seen,omitzero"`
	ClientIP        string    `json:"client_ip,omitempty"` // source address of the last register, sync or text poll
	BatteryVoltage  string    `json:"battery_voltage,omitempty"`
	BatteryPercent  *float64  `json:"battery_percent,omitempty"`  // fuel gauge, if the hardware has one
	BatteryMAH      *float64  `json:"battery_mah,omitempty"`      // remaining capacity from the fuel gauge
	BatteryMA       *float64  `json:"battery_ma,omitempty"`       // current from the fuel gauge, positive while charging
	BatteryCharging *bool     `json:"battery_charging,omitempty"` // charger's own state (e.g. the Sticky's STAT pin)
	// Readings are the last measured values of the room, keyed by the name of
	// the reading catalog (ADR 0134). At names the moment of the measurement, so
	// a value a later sync did not bring does not look fresh.
	Readings       map[string]deviceReading `json:"readings,omitempty"`
	RSSI           string                   `json:"rssi,omitempty"`
	Firmware       string                   `json:"firmware,omitempty"`
	Hardware       string                   `json:"hardware,omitempty"`        // firmware image type, e.g. "sticky"
	FirmwareFamily string                   `json:"firmware_family,omitempty"` // idf (ADR 0232)
	WakeReason     string                   `json:"wake_reason,omitempty"`
	BatteryLevel   string                   `json:"battery_level,omitempty"` // "", "warn" or "critical"
	// LastStale lists the widgets of the last page that answered from an
	// older result (ADR 0196). Empty when the page was fresh.
	LastStale string `json:"last_stale,omitempty"`

	// Charging episodes from the fuel gauge current (issue #205): the one that
	// runs right now and the last one that finished.
	Charge     *chargeEpisode `json:"charge,omitempty"`
	LastCharge *chargeEpisode `json:"last_charge,omitempty"`

	// BatteryHistory and BatteryDays are the legacy hourly and daily archives
	// of an older state file. Startup moves them to state/metrics/ and clears
	// them (ADR 0288). New syncs do not write them.
	BatteryHistory []batterySample `json:"battery_history,omitempty"`
	BatteryDays    []batteryDay    `json:"battery_days,omitempty"`

	// BatterySampleAt is the time of the last hourly sample appended to the
	// store, so the one-hour spacing survives restarts. BatteryClosedDay is
	// the last completed local day written to the daily stream.
	BatterySampleAt  time.Time `json:"battery_sample_at,omitzero"`
	BatteryClosedDay string    `json:"battery_closed_day,omitempty"`

	// Wake activity (issue #558): one bucket per local day for 30 days, then one
	// bucket per month for the older year. A redraw is a sync whose served page
	// hash differs from the hash the device reports.
	WakeDays   []wakeDay   `json:"wake_days,omitempty"`
	WakeMonths []wakeMonth `json:"wake_months,omitempty"`

	// WakeEvents is the legacy wake ring of an older state file. Startup moves
	// it to state/metrics/ and clears it (ADR 0288). New syncs do not write it.
	WakeEvents []wakeEvent `json:"wake_events,omitempty"`

	ReportedPower string `json:"reported_power,omitempty"` // power source the hardware last reported (ADR 0051)
	TouchReported bool   `json:"reported_touch,omitempty"` // the firmware reports a digitiser (ADR 0080)

	// Pairing (ADR 0109). PairCode is the code the panel shows; the claim in the
	// UI turns it into PairAuthorized, which lets exactly the next register take
	// the key. PairedAt is when that happened the last time.
	PairedAt       time.Time `json:"paired_at,omitzero"`
	PairCode       string    `json:"pair_code,omitempty"`
	PairExpiry     time.Time `json:"pair_expiry,omitzero"`
	PairTries      int       `json:"pair_tries,omitempty"`
	PairAuthorized bool      `json:"pair_authorized,omitempty"`

	// What the device was last pointed at; set after rendering, so a failed
	// render shows up as a notice instead of a page that was never drawn.
	LastPage     string    `json:"last_page,omitempty"`      // page template; empty for a notice or the battery warning
	LastPageKind string    `json:"last_page_kind,omitempty"` // "page", "notice", "battery" or "expose"
	LastPageHash string    `json:"last_page_hash,omitempty"` // content hash, the same as the sync response's image hash
	LastPagePath string    `json:"last_page_path,omitempty"` // image path of the last page, for a stale answer
	LastPages    int       `json:"last_pages,omitempty"`     // pages in the active rule, 0 when unknown
	ScrollHash   string    `json:"scroll_hash,omitempty"`    // hash of the current scroll text (ADR 0118)
	LastPageTime time.Time `json:"last_page_time,omitzero"`
	LastRefresh  int       `json:"last_refresh,omitempty"`  // sleep until the next sync in seconds (ADR 0129)
	LastInterval int       `json:"last_interval,omitempty"` // regular interval that sleep belongs to
	LastError    string    `json:"last_error,omitempty"`    // last render or plan error
	LastText     []string  `json:"last_text,omitempty"`     // text displays: the last served lines (ADR 0044)
	LastEventID  int64     `json:"last_event_id,omitempty"` // highest applied event ID (ADR 0064)
	// EventSession is the run of the firmware's RTC block whose event IDs the
	// server stores. The run counter is monotonic, so a lower session is a
	// late request that must not reset the counter or move the cursor
	// (ADR 0211).
	EventSession uint32 `json:"event_session,omitempty"`
	// SessionFloor keeps the session before a pairing reset. A reflashed
	// display starts below it; a late request from the old run stays above it
	// and is stale (ADR 0211).
	SessionFloor uint32 `json:"session_floor,omitempty"`
	// SessionLost notes that the device had to fall back to the event IDs, so
	// the warning appears once per fallback (ADR 0211).
	SessionLost bool `json:"-"`
	// Generation changes when a pairing starts the runs over. A sync that
	// started before it is stale (ADR 0211). It lives only in memory, because
	// a request does not survive a server restart.
	Generation uint64 `json:"-"`

	// A manual alert from the operator (ADR 0142). The device cannot confirm a
	// signal, so the state holds the request and its expiry until the next sync
	// consumes it.
	PendingAlert *pendingAlert `json:"pending_alert,omitempty"`

	// A page the operator queued for the next sync (ADR 0214). It is not the
	// cursor: the plan resolves it at consume time and may overrule it.
	PendingPage *queuedPage `json:"pending_page,omitempty"`

	// Firmware updates (ADR 0043): the last offered version and its image
	// checksum, whether the offer is still unanswered, and failed attempts for
	// that version. Clearing firmware_failures lets Paperboy offer it again.
	FirmwareOffered     string    `json:"firmware_offered,omitempty"`
	FirmwareOfferedMD5  string    `json:"firmware_offered_md5,omitempty"`
	FirmwareOfferedTime time.Time `json:"firmware_offered_time,omitzero"`
	FirmwarePending     bool      `json:"firmware_pending,omitempty"`
	FirmwareFailures    int       `json:"firmware_failures,omitempty"`

	// Log is the legacy log ring of an older state file. Startup moves it to
	// state/logs/devices/ and clears it (ADR 0288). New syncs do not write it.
	Log []deviceLogLine `json:"log,omitempty"`
}

// clone returns a deep copy of the device state, so a caller can read it after
// the state lock is released while a sync still writes the maps, slices and
// pointers (issue #837).
func (st *deviceState) clone() deviceState {
	if st == nil {
		return deviceState{}
	}
	out := *st
	out.Expose = cloneExposeState(st.Expose)
	out.BatteryPercent = copyFloat(st.BatteryPercent)
	out.BatteryMAH = copyFloat(st.BatteryMAH)
	out.BatteryMA = copyFloat(st.BatteryMA)
	out.BatteryCharging = copyBool(st.BatteryCharging)
	out.Readings = maps.Clone(st.Readings)
	out.Charge = cloneChargeEpisode(st.Charge)
	out.LastCharge = cloneChargeEpisode(st.LastCharge)
	if st.BatteryHistory != nil {
		out.BatteryHistory = cloneBatterySamples(st.BatteryHistory)
	}
	if st.BatteryDays != nil {
		out.BatteryDays = cloneBatteryDays(st.BatteryDays)
	}
	if st.WakeDays != nil {
		out.WakeDays = cloneWakeDays(st.WakeDays)
	}
	if st.WakeMonths != nil {
		out.WakeMonths = cloneWakeMonths(st.WakeMonths)
	}
	out.WakeEvents = append([]wakeEvent(nil), st.WakeEvents...)
	out.LastText = slices.Clone(st.LastText)
	out.PendingAlert = clonePendingAlert(st.PendingAlert)
	out.PendingPage = cloneQueuedPage(st.PendingPage)
	out.Log = slices.Clone(st.Log)
	return out
}

func copyBool(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneExposeState(expose *exposeState) *exposeState {
	if expose == nil {
		return nil
	}
	out := *expose
	out.Pages = slices.Clone(expose.Pages)
	return &out
}

func cloneChargeEpisode(episode *chargeEpisode) *chargeEpisode {
	if episode == nil {
		return nil
	}
	out := *episode
	out.From = cloneChargeReading(episode.From)
	out.To = cloneChargeReading(episode.To)
	return &out
}

func cloneChargeReading(r *chargeReading) *chargeReading {
	if r == nil {
		return nil
	}
	out := *r
	out.Percent = copyFloat(r.Percent)
	return &out
}

func clonePendingAlert(a *pendingAlert) *pendingAlert {
	if a == nil {
		return nil
	}
	out := *a
	return &out
}

func cloneQueuedPage(p *queuedPage) *queuedPage {
	if p == nil {
		return nil
	}
	out := *p
	return &out
}

// deviceReading is the last value a device reported for one reading of the
// catalog, with the moment it was taken (ADR 0134).
type deviceReading struct {
	Value float64   `json:"value"`
	At    time.Time `json:"at"`
}

// atomicWrite replaces one file in one step, creates its directory and keeps
// the mode of an existing file; tests replace it to make a write fail at a
// chosen path.
var atomicWrite = atomicfile.WriteFileInKeepMode

// pendingAlert is a manual alert that waits for the device's next sync
// (ADR 0142). At is when the operator asked, Until when the request expires.
type pendingAlert struct {
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
}

// writeAtomic replaces a config or cache file and keeps the mode of an
// existing file. A new file is readable by all, like a hand-written page.
func writeAtomic(path string, data []byte) error { return atomicWrite(path, data, 0o755, 0o644) }

// parseMAC parses an EUI-48 or EUI-64 MAC address. net.ParseMAC also accepts
// 20-byte InfiniBand addresses, but a state key is 12 or 16 hex digits
// (ADR 0080), so 20-byte addresses are rejected here.
func parseMAC(mac string) (net.HardwareAddr, error) {
	hw, err := net.ParseMAC(strings.TrimSpace(mac))
	if err != nil {
		return nil, err
	}
	if len(hw) != 6 && len(hw) != 8 {
		return nil, fmt.Errorf("MAC address has %d bytes; expected 6 or 8", len(hw))
	}
	return hw, nil
}

// writeCredentialAtomic replaces a file that can hold credentials and keeps
// the mode of an existing file. A new file is readable by the owner only.
func writeCredentialAtomic(path string, data []byte) error {
	return atomicWrite(path, data, 0o755, 0o600)
}

// deviceStateKey turns a MAC address into the key of its state file: upper case
// hex without separators, e.g. A0B1C2D3E4F5 (ADR 0080). The MAC is stable when
// a device file is renamed, so the state follows the hardware.
func deviceStateKey(mac string) (string, error) {
	hw, err := parseMAC(mac)
	if err != nil {
		return "", err
	}
	return strings.ToUpper(hex.EncodeToString(hw)), nil
}

// validStateKey reports whether a file name in state/devices/ is a device key.
func validStateKey(key string) bool {
	if len(key) != 12 && len(key) != 16 {
		return false
	}
	_, err := hex.DecodeString(key)
	return err == nil
}

// deviceStateFile names the state file of a device key.
func deviceStateFile(dir, key string) string {
	return filepath.Join(dir, strings.ToUpper(key)+".json")
}

// loadDeviceStates reads state/devices/ of an instance directory: one JSON file
// per device, named by its MAC (ADR 0080). A missing directory is an instance
// without device state. A file that cannot be read or parsed is reported and
// skipped, so one broken file cannot keep the other displays off the air.
func loadDeviceStates(dir string) (map[string]*deviceState, error) {
	state := map[string]*deviceState{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return state, nil
		}
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		base, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		key := strings.ToUpper(base)
		if !validStateKey(key) {
			slog.Warn("ignoring a state file whose name is not a MAC address", "file", filepath.Join(dir, e.Name()))
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			slog.Error("reading device state", "file", path, "error", err)
			continue
		}
		st := &deviceState{}
		if err := json.Unmarshal(data, st); err != nil {
			slog.Error("ignoring device state that does not parse", "file", path, "error", err)
			continue
		}
		state[key] = st
	}
	return state, nil
}

// formatMAC writes a MAC in the form the device files use, e.g.
// AA:BB:CC:DD:EE:01; an unparsable address comes back trimmed.
func formatMAC(mac string) string {
	key, err := deviceStateKey(mac)
	if err != nil {
		return strings.TrimSpace(mac)
	}
	return formatStateKey(key)
}

// formatStateKey writes a device key as a MAC address, e.g. A0:B1:C2:D3:E4:F5.
func formatStateKey(key string) string {
	raw, err := hex.DecodeString(key)
	if err != nil {
		return key
	}
	parts := make([]string, len(raw))
	for i, b := range raw {
		parts[i] = strings.ToUpper(hex.EncodeToString([]byte{b}))
	}
	return strings.Join(parts, ":")
}

// writeStateFile replaces one state file atomically; state holds API keys, so
// it is readable by the owner only (ADR 0080). An existing state file with a
// broader mode is narrowed, unlike a config save that keeps the mode.
func writeStateFile(path string, data []byte) error {
	return atomicfile.WriteFileIn(path, data, 0o755, 0o600)
}

// unclaimedDevice is a state file whose MAC no device file uses: hardware that
// registered but was never claimed (ADR 0080). The fields are copies, so a
// caller can show them without the state lock.
type unclaimedDevice struct {
	Key       string
	MAC       string
	Hardware  string
	Firmware  string
	ClientIP  string
	FirstSeen time.Time
	LastSeen  time.Time
}

// unclaimedDevices lists the state entries that no configured device owns,
// sorted by MAC. Callers take the configuration snapshot themselves.
func (s *Server) unclaimedDevices(cfg *Config) []unclaimedDevice {
	used := make(map[string]bool, len(cfg.Devices))
	for i := range cfg.Devices {
		used[cfg.Devices[i].stateKey()] = true
	}
	s.mu.Lock()
	out := make([]unclaimedDevice, 0, len(s.state))
	for key, st := range s.state {
		if used[key] {
			continue
		}
		out = append(out, unclaimedDevice{Key: key, MAC: formatStateKey(key),
			Hardware: st.Hardware, Firmware: st.Firmware, ClientIP: st.ClientIP,
			FirstSeen: st.FirstSeen, LastSeen: st.LastSeen})
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].MAC < out[j].MAC })
	return out
}

// deviceClientIPs returns the source address of the last contact of every
// configured device, keyed by its state key. Callers take the configuration
// snapshot themselves; the map is a copy, so no lock is needed afterwards.
func (s *Server) deviceClientIPs(cfg *Config) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(cfg.Devices))
	for i := range cfg.Devices {
		key := cfg.Devices[i].stateKey()
		if st := s.state[key]; st != nil && st.ClientIP != "" {
			out[key] = st.ClientIP
		}
	}
	return out
}

// forgetDeviceState drops the state file of one MAC, e.g. hardware that is no
// longer used. The next register writes a new file, so nothing is lost that
// cannot be rebuilt (ADR 0080).
func (s *Server) forgetDeviceState(key string) error {
	// Wait for a running sync or pairing of this state, so neither resurrects
	// the file after the delete (ADR 0211).
	unlock := s.lockState(key)
	defer unlock()
	s.mu.Lock()
	delete(s.state, key)
	s.mu.Unlock()
	err := os.Remove(deviceStateFile(s.devicesDir, key))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := s.metrics.removeDevice(key); err != nil {
		return err
	}
	s.forgetDeviceLogSeen(key)
	stateDir := s.stateDir
	if stateDir == "" {
		stateDir = filepath.Dir(s.devicesDir)
	}
	logs := filepath.Join(stateDir, stateLogsDirName, metricDeviceDir, strings.ToUpper(key))
	if err := os.RemoveAll(logs); err != nil {
		return err
	}
	return nil
}
