package paperboy

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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

	"github.com/maehld/paperboy/server/internal/otamanifest"
	"github.com/maehld/paperboy/server/internal/semver"
)

// firmwareImage is one OTA image in <instance>/firmware/ (ADR 0043, 0060).
type firmwareImage struct {
	Hardware string
	Family   string // firmwareFamilyESPHome or firmwareFamilyIDF (ADR 0232)
	Version  string // without the leading v, e.g. 1.0.0 or 1.4.0-rc.1
	File     string // <hardware>-esphome-v<version>.bin, <hardware>-idf-v<version>.bin or legacy <hardware>-v<version>.bin
	MD5      string
	// Manifest is the validated signed manifest of an own-family image
	// (ADR 0234); nil for ESPHome.
	Manifest *otamanifest.Manifest
	// ManifestError names why an own-family image has no usable manifest; it
	// is shown in the firmware page diagnostics and never offered.
	ManifestError string
	path          string
	ver           semver.Version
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

const firmwareFileHint = "firmware file ignored: expected <hardware>-esphome-v<version>.bin, <hardware>-idf-v<version>.bin or legacy <hardware>-v<version>.bin"

// parseFirmwareFileName parses <hardware>-esphome-v<version>.bin and
// <hardware>-idf-v<version>.bin (ADR 0232, 0236). A legacy
// <hardware>-v<version>.bin stays ESPHome so installed files and old releases
// keep working. The v is optional so that hand-placed images of the old layout
// keep working (ADR 0043, 0060); the version may carry a prerelease suffix
// (ADR 0089).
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
		} else if text, ok := strings.CutPrefix(rest, firmwareFamilyESPHome+"-"); ok {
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

// parseFirmwareManifestName returns the image name of a manifest file
// (<image>.manifest, ADR 0234).
func parseFirmwareManifestName(name string) (string, bool) {
	image, ok := strings.CutSuffix(name, ".manifest")
	if !ok {
		return "", false
	}
	if _, ok := parseFirmwareFileName(image); !ok {
		return "", false
	}
	return image, true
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

// devicesPinning names the devices that pin one image: the version, the
// hardware and the firmware family of the device state must match (ADR 0188).
func devicesPinning(cfg *Config, states map[string]*deviceState, img *firmwareImage) []string {
	var ids []string
	for _, d := range cfg.Devices {
		v, ok := pinVersion(d.FirmwarePin)
		if !ok || semver.Compare(v, img.ver) != 0 {
			continue
		}
		st := states[d.stateKey()]
		if st == nil || st.Hardware != img.Hardware || deviceFirmwareFamily(*st) != img.Family {
			continue
		}
		ids = append(ids, d.ID)
	}
	return ids
}

// sameVersion reports whether the device runs the image's version.
func sameVersion(reported string, img *firmwareImage) bool {
	ver, ok := semver.Parse(reported)
	return ok && semver.Compare(ver, img.ver) == 0
}

// hashEntry caches the checksums of one file; mod and size detect changes.
type hashEntry struct {
	mod    time.Time
	size   int64
	md5    string
	sha256 string
}

// firmwareStore reads the firmware directory: <hardware>-esphome-v<version>.bin,
// <hardware>-idf-v<version>.bin, legacy <hardware>-v<version>.bin files and,
// for older instances, the images below <hardware>/. Own-family images carry a
// signed <image>.manifest next to them (ADR 0234). Paperboy writes there too
// when it downloads a release (ADR 0060, 0232, 0236); checksums are cached
// until a file changes.
type firmwareStore struct {
	dir string

	mu       sync.Mutex
	hashes   map[string]hashEntry
	reported map[string]bool // invalid names already logged
}

func newFirmwareStore(dir string) *firmwareStore {
	return &firmwareStore{dir: dir, hashes: map[string]hashEntry{}, reported: map[string]bool{}}
}

func firmwareUnitKey(hardware, family string) string { return hardware + "\x00" + family }

// latest returns the highest valid image for a hardware type and firmware
// family, or nil (ADR 0232). A pinned version (ADR 0060) limits the answer to
// that image; higher files stay on disk unused. An own-family image needs a
// valid signed manifest next to it (ADR 0234); a missing or invalid manifest
// withholds the image and logs once. Invalid file names are logged once.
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
			if _, isManifest := parseFirmwareManifestName(e.Name()); isManifest {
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
			var manifest *otamanifest.Manifest
			if family == firmwareFamilyIDF {
				validated, err := f.validateManifest(filepath.Join(dir, e.Name()), info)
				if err != nil {
					f.note(label+e.Name(), "firmware image withheld: "+err.Error())
					continue
				}
				manifest = validated
			}
			if best == nil || semver.Compare(info.Ver, best.ver) > 0 {
				best = &firmwareImage{Hardware: hardware, Family: family, Version: info.Version, File: e.Name(),
					Manifest: manifest, path: filepath.Join(dir, e.Name()), ver: info.Ver}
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
	md5sum, _, err := f.digests(best.path)
	if err != nil {
		slog.Error("firmware image unreadable", "file", best.path, "error", err)
		return nil, invalid
	}
	best.MD5 = md5sum
	return best, invalid
}

// validateManifest reads and validates the signed manifest next to an
// own-family image (ADR 0234). It checks the canonical format, schema,
// hardware, family, version and the SHA-256 of the image bytes. The signature
// itself is verified by the device against its pinned public keys.
func (f *firmwareStore) validateManifest(path string, info firmwareName) (*otamanifest.Manifest, error) {
	data, err := otamanifest.ReadFile(path + ".manifest")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New("manifest missing")
		}
		return nil, fmt.Errorf("manifest unreadable: %w", err)
	}
	manifest, err := otamanifest.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("manifest invalid: %w", err)
	}
	if manifest.Hardware != info.Hardware {
		return nil, fmt.Errorf("manifest hardware %q does not match %q", manifest.Hardware, info.Hardware)
	}
	if manifest.Family != info.Family {
		return nil, fmt.Errorf("manifest family %q does not match %q", manifest.Family, info.Family)
	}
	if manifest.Version != info.Version {
		return nil, fmt.Errorf("manifest version %q does not match %q", manifest.Version, info.Version)
	}
	_, sum, err := f.digests(path)
	if err != nil {
		return nil, fmt.Errorf("image unreadable: %w", err)
	}
	if manifest.SHA256 != sum {
		return nil, fmt.Errorf("manifest sha256 %s does not match image %s", manifest.SHA256, sum)
	}
	return &manifest, nil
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
		img := firmwareImage{Hardware: info.Hardware, Family: info.Family, Version: info.Version,
			File: file, path: path, ver: info.Ver}
		if info.Family == firmwareFamilyIDF {
			manifest, err := f.validateManifest(path, info)
			if err != nil {
				img.ManifestError = err.Error()
			} else {
				img.Manifest = manifest
			}
		}
		out = append(out, img)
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
				if image, isManifest := parseFirmwareManifestName(se.Name()); isManifest {
					if info, ok := parseFirmwareFileName(image); ok && info.Hardware == name {
						continue
					}
					all = append(all, name+"/"+se.Name())
					f.note(name+"/"+se.Name(), firmwareFileHint)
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
		if _, isManifest := parseFirmwareManifestName(name); isManifest {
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

// digests returns the MD5 and SHA-256 of an image, cached until the file
// changes.
func (f *firmwareStore) digests(path string) (md5sum, sha256sum string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	f.mu.Lock()
	e, ok := f.hashes[path]
	f.mu.Unlock()
	if ok && e.mod.Equal(info.ModTime()) && e.size == info.Size() {
		return e.md5, e.sha256, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer file.Close()
	hMD5 := md5.New()
	hSHA := sha256.New()
	if _, err := io.Copy(io.MultiWriter(hMD5, hSHA), file); err != nil {
		return "", "", err
	}
	md5sum = hex.EncodeToString(hMD5.Sum(nil))
	sha256sum = hex.EncodeToString(hSHA.Sum(nil))
	f.mu.Lock()
	f.hashes[path] = hashEntry{mod: info.ModTime(), size: info.Size(), md5: md5sum, sha256: sha256sum}
	f.mu.Unlock()
	return md5sum, sha256sum, nil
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
	Version  string                `json:"version"`
	Path     string                `json:"path"`
	MD5      string                `json:"md5"`
	Family   string                `json:"family"`             // esphome or idf (ADR 0232)
	Manifest *otamanifest.Manifest `json:"manifest,omitempty"` // signed manifest of an idf image (ADR 0234)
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
func (s *Server) offerFirmwareLocked(d *Device, st *deviceState, cfg *Config, img *firmwareImage, battery *syncBattery, now time.Time) *firmwareOffer {
	var volts float64
	var percent *float64
	haveVolts := battery != nil
	if battery != nil {
		volts = battery.Volts
		percent = battery.Percent
	}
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
	case !haveVolts && percent == nil:
		reason = "battery unknown"
	case st.BatteryLevel != batteryOK || !batteryAllowsUpdate(st.Hardware, volts, haveVolts, percent):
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
	return &firmwareOffer{Version: img.Version, Path: img.URLPath(), MD5: img.MD5, Family: img.Family, Manifest: img.Manifest}
}
