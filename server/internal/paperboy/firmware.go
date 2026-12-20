package paperboy

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/server/internal/semver"
)

// firmwareImage is one OTA image in <instance>/firmware/ (ADR 0043, 0060).
type firmwareImage struct {
	Hardware string
	Family   string // firmwareFamilyESPHome or firmwareFamilyIDF (ADR 0232)
	Version  string // without the leading v, e.g. 1.0.0 or 1.4.0-rc.1
	File     string // <hardware>-v<version>.bin or <hardware>-idf-v<version>.bin
	MD5      string
	path     string
	ver      semver.Version
}

// URLPath is where the device downloads the image.
func (img *firmwareImage) URLPath() string {
	return "/firmware/" + img.File
}

// firmwareOldLayout marks an old firmware/<hardware>/ directory on the
// dashboard; its images are still read (ADR 0060).
const firmwareOldLayout = "old layout"

// firmwareName is the parsed form of an image file name.
type firmwareName struct {
	Hardware string
	Family   string
	Version  string
	Ver      semver.Version
}

const firmwareFileHint = "firmware file ignored: expected <hardware>-v<version>.bin or <hardware>-idf-v<version>.bin"

// parseFirmwareFileName parses <hardware>-v<version>.bin for ESPHome and
// <hardware>-idf-v<version>.bin for the own family (ADR 0232). The v is
// optional so that hand-placed images of the old layout keep working
// (ADR 0043, 0060); the version may carry a prerelease suffix (ADR 0089).
func parseFirmwareFileName(name string) (firmwareName, bool) {
	base, ok := strings.CutSuffix(name, ".bin")
	if !ok {
		return firmwareName{}, false
	}
	for i := 1; i < len(base); i++ {
		if base[i] != '-' {
			continue
		}
		hardware := base[:i]
		if !validName(hardware) {
			continue
		}
		rest := base[i+1:]
		family := firmwareFamilyESPHome
		if text, ok := strings.CutPrefix(rest, firmwareFamilyIDF+"-"); ok {
			family = firmwareFamilyIDF
			rest = text
		}
		text := strings.TrimPrefix(rest, "v")
		ver, ok := semver.Parse(text)
		if !ok {
			continue
		}
		return firmwareName{Hardware: hardware, Family: family, Version: text, Ver: ver}, true
	}
	return firmwareName{}, false
}

// parseFirmwareName checks that name is an image of the hardware and family.
func parseFirmwareName(hardware, family, name string) (string, semver.Version, bool) {
	info, ok := parseFirmwareFileName(name)
	if !ok || info.Hardware != hardware || info.Family != family {
		return "", semver.Version{}, false
	}
	return info.Version, info.Ver, true
}

// pinVersion normalizes a configured firmware version ("v1.0.0" and "1.0.0"
// name the same image); ok is false without a pin.
func pinVersion(pin string) (semver.Version, bool) {
	pin = strings.TrimPrefix(strings.TrimSpace(pin), "v")
	return semver.Parse(pin)
}

// devicePin returns the image version a device file pins. An empty field and
// "hold" pin nothing (ADR 0188).
func devicePin(firmware string) string {
	if firmware == "" || firmware == firmwareHold {
		return ""
	}
	return firmware
}

// deviceFirmwareVersions lists the versions the device files pin. The prune
// keeps every image a device pins, whatever its hardware (ADR 0188).
func deviceFirmwareVersions(cfg *Config) []semver.Version {
	var out []semver.Version
	for _, d := range cfg.Devices {
		if v, ok := pinVersion(d.FirmwarePin); ok {
			out = append(out, v)
		}
	}
	return out
}

// devicesPinning names the devices that pin one image version.
func devicesPinning(cfg *Config, version string) []string {
	want, ok := semver.Parse(version)
	if !ok {
		return nil
	}
	var ids []string
	for _, d := range cfg.Devices {
		if v, ok := pinVersion(d.FirmwarePin); ok && semver.Compare(v, want) == 0 {
			ids = append(ids, d.ID)
		}
	}
	return ids
}

// sameVersion reports whether the device runs the image's version.
func sameVersion(reported string, img *firmwareImage) bool {
	ver, ok := semver.Parse(reported)
	return ok && semver.Compare(ver, img.ver) == 0
}

// md5Entry caches the checksum of one file; mod and size detect changes.
type md5Entry struct {
	mod  time.Time
	size int64
	sum  string
}

// firmwareStore reads the firmware directory: the flat
// <hardware>-v<version>.bin and <hardware>-idf-v<version>.bin files and, for
// older instances, the images below <hardware>/. Paperboy writes there too
// when it downloads a release (ADR 0060, 0232); checksums are cached until a
// file changes.
type firmwareStore struct {
	dir string

	mu       sync.Mutex
	sums     map[string]md5Entry
	reported map[string]bool // invalid names already logged
}

func newFirmwareStore(dir string) *firmwareStore {
	return &firmwareStore{dir: dir, sums: map[string]md5Entry{}, reported: map[string]bool{}}
}

func firmwareUnitKey(hardware, family string) string { return hardware + "\x00" + family }

// latest returns the highest valid image for a hardware type and firmware
// family, or nil (ADR 0232). A pinned version (ADR 0060) limits the answer to
// that image; higher files stay on disk unused. Invalid file names are logged
// once.
func (f *firmwareStore) latest(hardware, family, pin string) (*firmwareImage, []string) {
	if f == nil || !validName(hardware) {
		return nil, nil
	}
	want, pinned := pinVersion(pin)
	var best *firmwareImage
	var invalid []string
	scan := func(dir, label string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) && label == "" {
				slog.Error("firmware directory unreadable", "dir", dir, "error", err)
			}
			return
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(e.Name(), hardware+"-") {
				continue
			}
			info, ok := parseFirmwareFileName(e.Name())
			if !ok || info.Hardware != hardware {
				invalid = append(invalid, label+e.Name())
				continue
			}
			if info.Family != family {
				continue
			}
			if pinned && semver.Compare(want, info.Ver) != 0 {
				continue
			}
			if best == nil || semver.Compare(info.Ver, best.ver) > 0 {
				best = &firmwareImage{Hardware: hardware, Family: family, Version: info.Version, File: e.Name(),
					path: filepath.Join(dir, e.Name()), ver: info.Ver}
			}
		}
	}
	// The flat directory wins ties: it is scanned first and only a strictly
	// higher version replaces the best image.
	scan(f.dir, "")
	scan(filepath.Join(f.dir, hardware), hardware+"/")
	for _, name := range invalid {
		f.note(name, firmwareFileHint)
	}
	if best == nil {
		return nil, invalid
	}
	sum, err := f.checksum(best.path)
	if err != nil {
		slog.Error("firmware image unreadable", "file", best.path, "error", err)
		return nil, invalid
	}
	best.MD5 = sum
	return best, invalid
}

// installed lists the images in the firmware directory for the releases page:
// the flat files of every hardware type and firmware family, and the images in
// the old <hardware>/ directories, which are still read (ADR 0060). Ignored
// names stay with invalidNames. Newest version first per hardware and family.
func (f *firmwareStore) installed() []firmwareImage {
	if f == nil {
		return nil
	}
	entries, err := os.ReadDir(f.dir)
	if err != nil {
		return nil
	}
	var out []firmwareImage
	add := func(file, path string, info firmwareName) {
		out = append(out, firmwareImage{Hardware: info.Hardware, Family: info.Family, Version: info.Version,
			File: file, path: path, ver: info.Ver})
	}
	for _, e := range entries {
		if e.IsDir() {
			sub, err := os.ReadDir(filepath.Join(f.dir, e.Name()))
			if err != nil {
				continue
			}
			for _, se := range sub {
				if se.IsDir() {
					continue
				}
				info, ok := parseFirmwareFileName(se.Name())
				if !ok || info.Hardware != e.Name() {
					continue
				}
				add(e.Name()+"/"+se.Name(), filepath.Join(f.dir, e.Name(), se.Name()), info)
			}
			continue
		}
		info, ok := parseFirmwareFileName(e.Name())
		if !ok {
			continue
		}
		add(e.Name(), filepath.Join(f.dir, e.Name()), info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Hardware != out[j].Hardware {
			return out[i].Hardware < out[j].Hardware
		}
		if out[i].Family != out[j].Family {
			return out[i].Family < out[j].Family
		}
		return semver.Compare(out[i].ver, out[j].ver) > 0
	})
	return out
}

// invalidNames lists ignored files for the dashboard: entries that are no
// image name of any hardware type, and old <hardware>/ directories (still read,
// ADR 0060). It does not consult the configuration: an image is named after the
// hardware a device reports, which no display type has to match (ADR 0061).
func (f *firmwareStore) invalidNames() []string {
	if f == nil {
		return nil
	}
	entries, err := os.ReadDir(f.dir)
	if err != nil {
		return nil
	}
	var all []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			f.note(name+"/", "firmware directory in the old layout is still read (ADR 0060)")
			all = append(all, name+"/ ("+firmwareOldLayout+")")
			sub, err := os.ReadDir(filepath.Join(f.dir, name))
			if err != nil {
				continue
			}
			for _, se := range sub {
				if se.IsDir() {
					continue
				}
				info, ok := parseFirmwareFileName(se.Name())
				if !ok || info.Hardware != name {
					all = append(all, name+"/"+se.Name())
					f.note(name+"/"+se.Name(), firmwareFileHint)
				}
			}
			continue
		}
		if _, ok := parseFirmwareFileName(name); !ok {
			all = append(all, name)
			f.note(name, firmwareFileHint)
		}
	}
	sort.Strings(all)
	return all
}

// note logs one ignored entry once.
func (f *firmwareStore) note(name, msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reported[name] {
		return
	}
	f.reported[name] = true
	slog.Warn(msg, "file", name)
}

func (f *firmwareStore) checksum(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	e, ok := f.sums[path]
	f.mu.Unlock()
	if ok && e.mod.Equal(info.ModTime()) && e.size == info.Size() {
		return e.sum, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := md5.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	f.mu.Lock()
	f.sums[path] = md5Entry{mod: info.ModTime(), size: info.Size(), sum: sum}
	f.mu.Unlock()
	return sum, nil
}

// handleFirmware serves an OTA image without a key: the firmware updates
// itself before it has a device key, unlike page images (ADR 0043, 0060,
// 0097). Only image names of a hardware type and a known family are served; an
// image in an old <hardware>/ directory is still found.
func (s *Server) handleFirmware(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	parsed, ok := parseFirmwareFileName(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(s.firmware.dir, name)
	if _, err := os.Stat(path); err != nil {
		path = filepath.Join(s.firmware.dir, parsed.Hardware, name)
	}
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, name, info.ModTime(), file)
}

// firmwareOffer is the update offer in the sync response.
type firmwareOffer struct {
	Version string `json:"version"`
	Path    string `json:"path"`
	MD5     string `json:"md5"`
	Family  string `json:"family"` // esphome or idf (ADR 0232)
}

// Firmware status values for the devices API and the dashboard.
const (
	fwCurrent   = "current"
	fwOffered   = "offered"
	fwAvailable = "available" // newer image exists, but no offer yet (updates off, battery)
	fwFailed    = "failed"
	fwHeld      = "held"
	fwNone      = "none"
)

// firmwareStatus summarizes a device's firmware against the newest image.
func firmwareStatus(d Device, st deviceState, img *firmwareImage) string {
	switch {
	case img == nil:
		return fwNone
	case sameVersion(st.Firmware, img):
		return fwCurrent
	case d.Hold:
		return fwHeld
	case st.FirmwareOffered == img.Version && st.FirmwareOfferedMD5 == img.MD5 && st.FirmwareFailures >= firmwareFailureLimit:
		return fwFailed
	case st.FirmwarePending && st.FirmwareOffered == img.Version:
		return fwOffered
	}
	return fwAvailable
}

// settleFirmwareLocked evaluates an outstanding offer: the device either runs
// the offered version now or the attempt failed. Callers hold s.mu.
func (s *Server) settleFirmwareLocked(d *Device, st *deviceState) {
	if !st.FirmwarePending {
		return
	}
	st.FirmwarePending = false
	offered, okOffered := semver.Parse(st.FirmwareOffered)
	reported, okReported := semver.Parse(st.Firmware)
	if okOffered && okReported && semver.Compare(offered, reported) == 0 {
		st.FirmwareFailures = 0
		slog.Info("firmware updated", "device", d.ID, "firmware", st.Firmware)
		return
	}
	st.FirmwareFailures++
	slog.Warn("firmware update failed", "device", d.ID, "offered", st.FirmwareOffered,
		"running", st.Firmware, "attempt", st.FirmwareFailures, "limit", firmwareFailureLimit)
}

// offerFirmwareLocked decides whether this sync carries an update offer and
// logs the decision when it changes. cfg is the configuration snapshot the
// caller works with; callers hold s.mu.
func (s *Server) offerFirmwareLocked(d *Device, st *deviceState, cfg *Config, img *firmwareImage, volts float64, haveVolts bool, now time.Time) *firmwareOffer {
	// A pin without an image disables updates. Say so once, so a typo in the
	// device file leaves a trace (ADR 0188).
	if img == nil {
		if d.FirmwarePin != "" && st.Hardware != "" {
			if s.fwNotes[d.ID] != "pin without image" {
				s.fwNotes[d.ID] = "pin without image"
				slog.Warn("firmware pin has no image", "device", d.ID, "pin", d.FirmwarePin, "hardware", st.Hardware)
			}
		} else {
			s.fwNotes[d.ID] = ""
		}
		return nil
	}
	if s.fwNotes[d.ID] == "pin without image" {
		s.fwNotes[d.ID] = ""
	}
	reason := ""
	// Text displays run on mains power (ADR 0044) and report no battery.
	mains := cfg.Profiles[d.Profile].text()
	switch {
	case sameVersion(st.Firmware, img):
	case cfg.Firmware.Update != firmwareAuto:
		reason = "updates off"
	case d.Hold:
		reason = "held"
	case mains:
		if st.FirmwareOffered == img.Version && st.FirmwareOfferedMD5 == img.MD5 && st.FirmwareFailures >= firmwareFailureLimit {
			reason = "failed " + strconv.Itoa(st.FirmwareFailures) + " times"
			break
		}
		return s.makeOfferLocked(d, st, img, now)
	case !haveVolts && st.BatteryPercent == nil:
		reason = "battery unknown"
	case st.BatteryLevel != batteryOK || !batteryAllowsUpdate(st.Hardware, volts, haveVolts, st.BatteryPercent):
		reason = "battery low"
	case st.FirmwareOffered == img.Version && st.FirmwareOfferedMD5 == img.MD5 && st.FirmwareFailures >= firmwareFailureLimit:
		reason = "failed " + strconv.Itoa(st.FirmwareFailures) + " times"
	default:
		return s.makeOfferLocked(d, st, img, now)
	}
	// Deliberate holds stay quiet; reasons the operator may not expect are logged
	// once per change, so the decision is visible without flooding the log.
	quiet := reason == "updates off" || reason == "held"
	if img != nil && reason != "" && !quiet && s.fwNotes[d.ID] != reason {
		slog.Info("firmware update withheld", "device", d.ID, "running", st.Firmware, "available", img.Version, "reason", reason)
	}
	s.fwNotes[d.ID] = reason
	return nil
}

// makeOfferLocked records and returns an update offer. Callers hold s.mu.
func (s *Server) makeOfferLocked(d *Device, st *deviceState, img *firmwareImage, now time.Time) *firmwareOffer {
	if st.FirmwareOffered != img.Version || st.FirmwareOfferedMD5 != img.MD5 {
		st.FirmwareFailures = 0
	}
	st.FirmwareOffered, st.FirmwareOfferedMD5, st.FirmwareOfferedTime = img.Version, img.MD5, now
	st.FirmwarePending = true
	s.fwNotes[d.ID] = ""
	slog.Info("firmware offered", "device", d.ID, "running", st.Firmware, "offered", img.Version)
	return &firmwareOffer{Version: img.Version, Path: img.URLPath(), MD5: img.MD5, Family: img.Family}
}
