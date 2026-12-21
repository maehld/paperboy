package paperboy

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/maehld/paperboy/server/internal/duration"
	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/strictyaml"
)

// Devices live in files of their own (ADR 0070): devices/<id>.yaml, one file
// per device, parsed as strictly as pages and plans. The file name is the
// stable device ID; the runtime state (cursor, battery) lives per MAC
// under state/devices/ (ADR 0080).

// Alert methods name what an alert may do on a device (ADR 0132). The
// firmware ignores a method its hardware lacks.
const (
	alertBeep  = "beep"
	alertBlink = "blink"
)

// Waveform choices of the E1001 panel settings (ADR 0239, 0241).
const (
	waveformRegister = "register"
	waveformOtp      = "otp"
)

// deviceFile mirrors devices/<id>.yaml with what the operator wrote: an empty
// field keeps the default, so the editor writes back only what is set. The
// model is also the JSON model of the device API (ADR 0066).
type deviceFile struct {
	DisplayType string   `yaml:"display_type" json:"display_type"`
	Protocol    string   `yaml:"protocol,omitempty" json:"protocol,omitempty"`
	MAC         string   `yaml:"mac" json:"mac"`
	Plan        string   `yaml:"plan,omitempty" json:"plan,omitempty"`
	Refresh     Duration `yaml:"refresh" json:"refresh,omitempty"`
	Power       string   `yaml:"power,omitempty" json:"power,omitempty"`
	// LegacyActions exists only to reject the removed key with a hint
	// (ADR 0224).
	LegacyActions any `yaml:"actions" json:"-"`
	// AlertMethods lists the methods an alert may use: beep, blink or both
	// (ADR 0132). nil or an empty list keeps the device silent.
	AlertMethods *[]string `yaml:"alert_methods,omitempty" json:"alert_methods,omitempty"`
	// MenuShow exists only to reject the removed key with a hint (ADR 0161).
	MenuShow any   `yaml:"menu_show_duration" json:"-"`
	Touch    *bool `yaml:"touch,omitempty" json:"touch,omitempty"`
	Rotation *int  `yaml:"rotation,omitempty" json:"rotation,omitempty"` // overrides the display type, ADR 0102
	// StatusBar places the display type's bar above (header, default) or
	// below the grid (footer, ADR 0195). LegacyStatusLine keeps the old key
	// readable and is never written.
	StatusBar        string `yaml:"status_bar,omitempty" json:"status_bar,omitempty"`
	LegacyStatusLine string `yaml:"status_line,omitempty" json:"-"`
	// Panel, touch and motion settings are optional server-side overrides
	// (ADR 0241, 0242). A nil pointer or an empty waveform leaves the setting
	// stored on the device unchanged.
	PanelInvert        *bool  `yaml:"panel_invert,omitempty" json:"panel_invert,omitempty"`
	PanelGray4Waveform string `yaml:"panel_gray4_waveform,omitempty" json:"panel_gray4_waveform,omitempty"`
	PanelMonoWaveform  string `yaml:"panel_mono_waveform,omitempty" json:"panel_mono_waveform,omitempty"`
	TouchWake          *bool  `yaml:"touch_wake,omitempty" json:"touch_wake,omitempty"`
	MotionWake         *bool  `yaml:"motion_wake,omitempty" json:"motion_wake,omitempty"`
	// Battery and MenuShow exist only to reject the removed keys with a hint,
	// also when they are written without a value (ADR 0161, 0183).
	Battery     any `yaml:"battery" json:"-"`
	batterySet  bool
	menuShowSet bool
	actionsSet  bool
	Firmware    string `yaml:"firmware,omitempty" json:"firmware,omitempty"`
}

// parseDeviceFile reads one device file strictly: an unknown key or a second
// document is an error, like in pages and plans.
func parseDeviceFile(data []byte) (deviceFile, error) {
	var f deviceFile
	if err := strictyaml.Decode(data, &f); err != nil {
		if errors.Is(err, io.EOF) {
			return f, errors.New("empty device file")
		}
		return f, err
	}
	f.batterySet = hasKey(data, "battery")
	f.menuShowSet = hasKey(data, "menu_show_duration")
	f.actionsSet = hasKey(data, "actions")
	if err := f.normalizeStatusBar(); err != nil {
		return f, err
	}
	return f, nil
}

// normalizeStatusBar keeps the old status_line key readable and rejects a file
// that names both keys (ADR 0195).
func (f *deviceFile) normalizeStatusBar() error {
	if f.LegacyStatusLine == "" {
		return nil
	}
	if f.StatusBar != "" {
		return fmt.Errorf("use status_bar, not status_line (ADR 0195)")
	}
	f.StatusBar, f.LegacyStatusLine = f.LegacyStatusLine, ""
	return nil
}

// validate checks what the file itself decides, before it becomes a Device.
func (f deviceFile) validate(id string) error {
	if f.MenuShow != nil || f.menuShowSet {
		return fmt.Errorf("device %s: menu_show_duration was removed: the device menu is gone (ADR 0161); remove it", id)
	}
	if f.LegacyActions != nil || f.actionsSet {
		return fmt.Errorf("device %s: actions was removed: widget actions are gone (ADR 0224); remove it", id)
	}
	if f.Battery != nil || f.batterySet {
		return fmt.Errorf("device %s: the battery block was removed: the warning and the update gate are code profiles per hardware type (ADR 0183); remove it", id)
	}
	switch {
	case f.Firmware == "", f.Firmware == firmwareHold:
	default:
		if _, ok := pinVersion(f.Firmware); !ok {
			return fmt.Errorf("device %s: firmware %q: expected hold or a version like v1.2.3", id, f.Firmware)
		}
	}
	switch f.StatusBar {
	case "", statusBarHeader, statusBarFooter:
	default:
		return fmt.Errorf("device %s: status_bar %q: expected header or footer", id, f.StatusBar)
	}
	for _, value := range []struct{ name, value string }{
		{"panel_gray4_waveform", f.PanelGray4Waveform},
		{"panel_mono_waveform", f.PanelMonoWaveform},
	} {
		switch value.value {
		case "", waveformRegister, waveformOtp:
		default:
			return fmt.Errorf("device %s: %s %q: expected register or otp", id, value.name, value.value)
		}
	}
	if f.AlertMethods != nil {
		seen := map[string]bool{}
		for _, method := range *f.AlertMethods {
			switch method {
			case alertBeep, alertBlink:
			default:
				return fmt.Errorf("device %s: alert_methods %q: expected beep or blink", id, method)
			}
			if seen[method] {
				return fmt.Errorf("device %s: alert_methods: duplicate %q", id, method)
			}
			seen[method] = true
		}
	}
	return nil
}

// device builds the runtime device from a file.
func (f deviceFile) device(id string) Device {
	return Device{
		ID:                 id,
		Type:               f.Protocol,
		MAC:                f.MAC,
		Profile:            f.DisplayType,
		Refresh:            f.Refresh,
		Plan:               f.Plan,
		Hold:               f.Firmware == firmwareHold,
		FirmwarePin:        devicePin(f.Firmware),
		Power:              f.Power,
		AlertMethods:       f.AlertMethods,
		Touch:              f.Touch,
		Rotation:           f.Rotation,
		StatusBar:          f.StatusBar,
		PanelInvert:        f.PanelInvert,
		PanelGray4Waveform: f.PanelGray4Waveform,
		PanelMonoWaveform:  f.PanelMonoWaveform,
		TouchWake:          f.TouchWake,
		MotionWake:         f.MotionWake,
	}
}

// alertMethods returns the signals this device may use. An unset or empty
// list keeps the device silent: alerting is opt-in per device (ADR 0132). The
// firmware ignores a method its hardware lacks, so both may be true for a
// display with only one output.
func (d *Device) alertMethods() (beep, blink bool) {
	if d.AlertMethods == nil {
		return false, false
	}
	for _, method := range *d.AlertMethods {
		switch method {
		case alertBeep:
			beep = true
		case alertBlink:
			blink = true
		}
	}
	return beep, blink
}

// deviceFileNames lists the device files of a directory; a missing directory
// simply has no devices.
func deviceFileNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

// deviceID strips the file suffix; the file name is the device ID.
func deviceID(file string) string {
	id, _ := strings.CutSuffix(file, ".yaml")
	return id
}

// loadDevices reads devices/<id>.yaml of an instance directory (ADR 0070). A
// device file that does not parse aborts the load, like an invalid
// paperboy.yaml; the caller keeps its last valid configuration (ADR 0047).
func loadDevices(dir string) ([]Device, error) {
	names, err := deviceFileNames(dir)
	if err != nil {
		return nil, err
	}
	devices := make([]Device, 0, len(names))
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		f, err := parseDeviceFile(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if err := f.validate(deviceID(name)); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		devices = append(devices, f.device(deviceID(name)))
	}
	return devices, nil
}

// encodeDeviceFile writes a device file the way ParseDeviceFile reads it: a
// stable, hand-readable layout with only the values that are set.
func encodeDeviceFile(f *deviceFile) ([]byte, error) {
	root := mapping()
	set := func(key string, value *yaml.Node) {
		root.Content = append(root.Content, plainScalar(key), value)
	}
	protocol := f.Protocol
	if protocol == "" {
		protocol = TypePaperboy
	}
	set("display_type", plainScalar(f.DisplayType))
	set("protocol", plainScalar(protocol))
	set("mac", quotedScalar(f.MAC))
	if f.Plan != "" {
		set("plan", plainScalar(f.Plan))
	}
	if f.Refresh != 0 {
		set("refresh", durationValue(time.Duration(f.Refresh)))
	}
	if f.Power != "" {
		set("power", plainScalar(f.Power))
	}
	if f.AlertMethods != nil {
		methods := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
		for _, method := range *f.AlertMethods {
			methods.Content = append(methods.Content, plainScalar(method))
		}
		set("alert_methods", methods)
	}
	if f.Touch != nil {
		set("touch", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(*f.Touch)})
	}
	if f.Rotation != nil {
		set("rotation", intScalar(*f.Rotation))
	}
	if f.StatusBar != "" {
		set("status_bar", plainScalar(f.StatusBar))
	}
	if f.PanelInvert != nil {
		set("panel_invert", boolScalar(*f.PanelInvert))
	}
	if f.PanelGray4Waveform != "" {
		set("panel_gray4_waveform", plainScalar(f.PanelGray4Waveform))
	}
	if f.PanelMonoWaveform != "" {
		set("panel_mono_waveform", plainScalar(f.PanelMonoWaveform))
	}
	if f.TouchWake != nil {
		set("touch_wake", boolScalar(*f.TouchWake))
	}
	if f.MotionWake != nil {
		set("motion_wake", boolScalar(*f.MotionWake))
	}
	if f.Firmware != "" {
		set("firmware", plainScalar(f.Firmware))
	}
	return marshalFile(root)
}

func mapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }

func plainScalar(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

// quotedScalar keeps values such as a MAC address a string, not a number or
// something a YAML reader might reinterpret.
func quotedScalar(value string) *yaml.Node {
	n := plainScalar(value)
	n.Style = yaml.SingleQuotedStyle
	return n
}

func durationValue(d time.Duration) *yaml.Node { return plainScalar(duration.Text(d)) }

func boolScalar(value bool) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(value)}
}

// marshalFile writes a node tree as the YAML file layout the editors write.
func marshalFile(node *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(node); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// editorDeviceFile is one device file in the overview of the editor.
type editorDeviceFile struct {
	ID        string `json:"id"`
	Display   string `json:"display_type,omitempty"`
	StatusBar string `json:"status_bar,omitempty"`
	MAC       string `json:"mac,omitempty"`
	Plan      string `json:"plan,omitempty"`
	Hash      string `json:"hash"`
	Error     string `json:"error,omitempty"`
}

// deviceFileList reads the device files of an instance directory for the
// editor; a file that does not parse still appears, with its error.
func deviceFileList(dir string) ([]editorDeviceFile, error) {
	names, err := deviceFileNames(dir)
	if err != nil {
		return nil, err
	}
	list := make([]editorDeviceFile, 0, len(names))
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		f := editorDeviceFile{ID: deviceID(name), Hash: fileHash(data)}
		if dev, err := parseDeviceFile(data); err != nil {
			f.Error = shortError(err)
		} else {
			f.Display, f.StatusBar, f.MAC, f.Plan = dev.DisplayType, dev.StatusBar, dev.MAC, dev.Plan
		}
		list = append(list, f)
	}
	return list, nil
}

// deviceFilePath resolves devices/<id>.yaml; the ID is validated because it
// becomes a file name.
func deviceFilePath(dir, id string) (string, error) {
	if !page.ValidName(id) {
		return "", fmt.Errorf("device id %q: only a-z, 0-9 and -", id)
	}
	return filepath.Join(dir, id+".yaml"), nil
}

// devicesStamp summarizes the device files of a directory, so the
// configuration loader notices a change there even when paperboy.yaml did not
// change (ADR 0047, 0070).
func devicesStamp(dir string) string {
	names, err := deviceFileNames(dir)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, name := range names {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "%s:%d:%d;", name, info.Size(), info.ModTime().UnixNano())
	}
	return b.String()
}
