package paperboy

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/maehld/paperboy/server/internal/builtin"
	"github.com/maehld/paperboy/server/internal/download"
	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/semver"
)

// ErrMigrating marks a start on an instance that a migration has touched but
// not finished (ADR 0183). The server refuses to start instead of serving a
// half-moved tree.
var ErrMigrating = errors.New("a migration is in progress")

// ErrLayout marks an instance directory that this binary cannot serve: a v3
// tree that needs `paperboy migrate`, or a newer format. The server does not
// start degraded on such a directory, because no file edit can repair it.
var ErrLayout = errors.New("instance layout")

// hasKey reports whether a document names a key, even without a value. YAML
// reads "battery:" as null, which an any field cannot tell from a missing key,
// but a removed key must fail with its hint in both forms (ADR 0183).
func hasKey(data []byte, path ...string) bool {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return false
	}
	node := doc.Content[0]
	for _, key := range path {
		if node.Kind != yaml.MappingNode {
			return false
		}
		next := (*yaml.Node)(nil)
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				next = node.Content[i+1]
				break
			}
		}
		if next == nil {
			return false
		}
		node = next
	}
	return true
}

// LoadConfig reads and validates the configuration of an instance directory
// (ADR 0183): config/paperboy.yaml, with the hand-editable content beside it
// and state, programs and cache in their own roots. Secrets stay out of the
// file: plugin config values may reference the environment as ${VAR} (ADR 0049).
func LoadConfig(dir string) (*Config, error) {
	return loadConfigInstance(dir, true)
}

// loadConfigInstance parses one instance. With expandSecrets false it keeps ${VAR}
// raw: the migration validates the staged tree without the runtime secrets
// (ADR 0183).
func loadConfigInstance(dir string, expandSecrets bool) (*Config, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s: -instance expects the instance directory that contains %s, not a file", dir, layoutOf(dir).ManifestPath())
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	l := layoutOf(dir)
	if _, err := os.Stat(filepath.Join(l.StateDir, migratingMarker)); err == nil {
		return nil, fmt.Errorf("%s: %w (state/%s); restore the snapshot or finish the migration before starting Paperboy", dir, ErrMigrating, migratingMarker)
	}
	path := l.ManifestPath()
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(dir, configFileName)); err == nil {
			return nil, fmt.Errorf("%s: %w: this is a v3 instance layout; start Paperboy and open /ui/migrate, or run `paperboy migrate -instance %s` (ADR 0183, 0261)", dir, ErrLayout, dir)
		}
		if _, err := os.Stat(filepath.Join(dir, "paperboy.json")); err == nil {
			return nil, fmt.Errorf("%s: JSON configuration is no longer supported; convert it to %s (see paperboy.example.yaml)", filepath.Join(dir, "paperboy.json"), path)
		}
		return nil, fmt.Errorf("%s: no %s in the instance directory", dir, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, tz, err := parseManifestDocument(data, dir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c := &Config{
		Layout:        l,
		Language:      f.Language,
		Timezone:      tz,
		Refresh:       f.Defaults.Refresh,
		PreviewMaxAge: f.PreviewMaxAge,
		Log:           LogConfig{Console: f.Log.Console, File: f.Log.File},
		Firmware:      FirmwareConfig{Update: f.Firmware.Update},
	}
	c.DeprecatedFirmwareVersion = strings.TrimSpace(f.Firmware.Version)
	c.Profiles, err = loadDisplays(c.DisplaysDir)
	if err != nil {
		return nil, err
	}
	devices, err := loadDevices(c.DevicesDir)
	if err != nil {
		return nil, err
	}
	c.Devices = devices
	plugins, err := loadPluginConfigs(c.PluginConfigDir, expandSecrets)
	if err != nil {
		return nil, err
	}
	c.Plugins = plugins
	// "download:" without a value decodes as null, which the pointer reads as a
	// missing section, but the section's presence is the opt-in (ADR 0060): a
	// bare key enables the checks with every default.
	if f.Download == nil && hasKey(data, "download") {
		f.Download = &downloadFile{}
	}
	if f.Download != nil {
		token := ""
		if f.Download.Token != "" && expandSecrets {
			v, err := expandValue(f.Download.Token)
			if err != nil {
				return nil, fmt.Errorf("%s: download: token: %w", path, err)
			}
			token, _ = v.(string)
		}
		c.Download = &DownloadConfig{Source: f.Download.Source, Token: token,
			Interval:         time.Duration(f.Download.Interval),
			PluginInterval:   time.Duration(f.Download.PluginInterval),
			FirmwareInterval: time.Duration(f.Download.FirmwareInterval),
			PluginChannel:    f.Download.PluginChannel,
			FirmwareChannel:  f.Download.FirmwareChannel}
	}
	// The UI password is a secret like a plugin's, so ${VAR} works here too
	// (ADR 0031, 0096).
	if expandSecrets {
		password, err := expandUIPassword(f.UI.Password)
		if err != nil {
			return nil, fmt.Errorf("%s: ui: password: %w", path, err)
		}
		c.UI.Password = password
	}
	// Host names a browser uses to reach the UI (ADR 0136); the comparison
	// ignores case and the port, so "Paperboy.Local:8090" works too.
	c.UI.Hosts = append([]string(nil), f.UI.Hosts...)
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// validate checks the whole instance: the manifest and the files beside it.
func (c *Config) validate() error {
	if err := c.validateManifest(); err != nil {
		return err
	}
	if len(c.Profiles) == 0 {
		return fmt.Errorf("no display type: create displays/<name>.yaml (ADR 0071)")
	}
	for name, p := range c.Profiles {
		if err := validateProfile(name, &p); err != nil {
			return err
		}
		c.Profiles[name] = p
	}
	seenID := map[string]bool{}
	seenMAC := map[string]string{}
	for i := range c.Devices {
		d := &c.Devices[i]
		if err := c.normalizeDevice(d); err != nil {
			return err
		}
		if p, ok := c.Profiles[d.Profile]; !ok {
			// A device whose display type is gone stays loaded: renaming the
			// type must not take the whole server down, and the operator can
			// repair the file in the editor (ADR 0079).
			d.Problem = fmt.Sprintf("display type %q is not configured", d.Profile)
		} else if err := checkDeviceRotation(d, p); err != nil {
			return err
		}
		if seenID[d.key()] {
			return fmt.Errorf("duplicate device %s", d.key())
		}
		seenID[d.key()] = true
		if other, ok := seenMAC[d.MAC]; ok {
			return fmt.Errorf("duplicate device %s: MAC %s is already used by %s", d.ID, d.MAC, other)
		}
		seenMAC[d.MAC] = d.ID
	}
	for i := range c.Plugins {
		p := &c.Plugins[i]
		if !validName(p.Name) {
			return fmt.Errorf("plugin %q: name must use a-z, 0-9 and -", p.Name)
		}
		if p.Name == builtin.Name {
			return fmt.Errorf("plugin %q: the name is reserved for the built-in plugin", p.Name)
		}
		if p.Version != "" {
			v, ok := pluginPin(p.Version)
			if !ok {
				return fmt.Errorf("plugin %s: version %q: expected a version like v2.1.0 or v2.1.0-rc.1", p.Name, p.Version)
			}
			p.Version = v
		}
		if p.Timeout < 0 {
			return fmt.Errorf("plugin %s: timeout must not be negative", p.Name)
		}
	}
	return nil
}

// validateManifest checks the instance-wide settings of the manifest alone and
// fills their defaults. The config editor runs it without the files beside the
// manifest, so a broken device file does not block a manifest save (ADR 0184).
func (c *Config) validateManifest() error {
	if c.Timezone == nil {
		c.Timezone = time.Local
	}
	hosts, err := normalizeUIHosts(c.UI.Hosts)
	if err != nil {
		return err
	}
	c.UI.Hosts = hosts
	if c.Language == "" {
		c.Language = detectLanguage()
	}
	if c.Language == "" {
		c.Language = "en"
	}
	if c.Language != "de" && c.Language != "en" {
		return fmt.Errorf("language %q: expected de or en", c.Language)
	}
	levels, err := normalizeConfiguredLevels(c.Log)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	c.Log = levels
	if c.Refresh == 0 {
		c.Refresh = Duration(defaultRefresh)
	}
	if time.Duration(c.Refresh) < minRefresh {
		return fmt.Errorf("defaults: refresh must be at least 1m")
	}
	if c.PreviewMaxAge == 0 {
		c.PreviewMaxAge = Duration(defaultPreviewMaxAge)
	}
	if time.Duration(c.PreviewMaxAge) < minPreviewMaxAge {
		return fmt.Errorf("preview_max_age %s: expected at least %s", time.Duration(c.PreviewMaxAge), minPreviewMaxAge)
	}
	switch c.Firmware.Update {
	case "":
		c.Firmware.Update = firmwareOff
	case firmwareOff, firmwareAuto:
	default:
		return fmt.Errorf("firmware: update %q: expected auto or off", c.Firmware.Update)
	}
	if d := c.Download; d != nil {
		if d.Source == "" {
			d.Source = download.OfficialSource
		}
		var err error
		if d.PluginChannel, err = parseChannel(d.PluginChannel); err != nil {
			return fmt.Errorf("download: plugin_channel %q: %w", strings.TrimSpace(d.PluginChannel), err)
		}
		if d.FirmwareChannel, err = parseChannel(d.FirmwareChannel); err != nil {
			return fmt.Errorf("download: firmware_channel %q: %w", strings.TrimSpace(d.FirmwareChannel), err)
		}
		if d.Interval == 0 {
			d.Interval = defaultDownloadInterval
		}
		if d.Interval < minDownloadInterval {
			return fmt.Errorf("download: interval %s: expected at least %s", d.Interval, minDownloadInterval)
		}
		if d.PluginInterval == 0 {
			d.PluginInterval = d.Interval
		}
		if d.PluginInterval < minDownloadInterval {
			return fmt.Errorf("download: plugin_interval %s: expected at least %s", d.PluginInterval, minDownloadInterval)
		}
		if d.FirmwareInterval == 0 {
			d.FirmwareInterval = d.Interval
		}
		if d.FirmwareInterval < minDownloadInterval {
			return fmt.Errorf("download: firmware_interval %s: expected at least %s", d.FirmwareInterval, minDownloadInterval)
		}
		u, err := url.Parse(d.Source)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("download: source %q: expected an http(s) address", d.Source)
		}
	}
	return nil
}

// finiteNumber reports a value that is a real number. YAML reads .nan and .inf,
// which no range check catches (both comparisons are false) and no plugin
// request can carry as JSON.
func finiteNumber(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// expandUIPassword replaces ${VAR} in ui.password (ADR 0096). An unset
// variable is an error like any other secret (ADR 0049).
func expandUIPassword(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	v, err := expandValue(raw)
	if err != nil {
		return "", err
	}
	password, _ := v.(string)
	return password, nil
}

// normalizeUIHosts checks and normalizes ui.hosts (ADR 0136).
func normalizeUIHosts(in []string) ([]string, error) {
	hosts := make([]string, 0, len(in))
	for _, host := range in {
		h := hostOnly(host)
		if h == "" || strings.ContainsAny(h, "/\\@?#") {
			return nil, fmt.Errorf("ui: hosts: %q is not a host name; give a name or an IP address without a scheme, port or path", host)
		}
		hosts = append(hosts, h)
	}
	return hosts, nil
}

// uiFromManifest reads only the ui section of config/paperboy.yaml. It ignores
// the rest of the manifest, so a broken display or device file still keeps the
// configured password and host list (ADR 0253). ok is false when the section
// cannot be read; the degraded UI then accepts loopback clients only.
func uiFromManifest(path string) (UIConfig, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return UIConfig{}, false
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return UIConfig{}, false
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return UIConfig{}, false
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return UIConfig{}, false
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return UIConfig{}, false
	}
	var uiNode *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		key := root.Content[i]
		if key.Kind == yaml.ScalarNode && key.Value == "ui" {
			if uiNode != nil {
				return UIConfig{}, false
			}
			uiNode = root.Content[i+1]
		}
	}
	if uiNode == nil {
		return UIConfig{}, true
	}
	if uiNode.Kind == yaml.ScalarNode && uiNode.Tag == "!!null" {
		return UIConfig{}, true
	}
	if uiNode.Kind != yaml.MappingNode {
		return UIConfig{}, false
	}
	var password string
	var hosts []string
	seen := map[string]bool{}
	for i := 0; i+1 < len(uiNode.Content); i += 2 {
		key := uiNode.Content[i]
		value := uiNode.Content[i+1]
		if key.Kind != yaml.ScalarNode || seen[key.Value] {
			return UIConfig{}, false
		}
		seen[key.Value] = true
		switch key.Value {
		case "password":
			if value.Kind == yaml.ScalarNode && value.Tag == "!!null" {
				continue
			}
			if err := value.Decode(&password); err != nil {
				return UIConfig{}, false
			}
		case "hosts":
			if value.Kind == yaml.ScalarNode && value.Tag == "!!null" {
				continue
			}
			if value.Kind != yaml.SequenceNode {
				return UIConfig{}, false
			}
			for _, item := range value.Content {
				var host string
				if err := item.Decode(&host); err != nil {
					return UIConfig{}, false
				}
				hosts = append(hosts, host)
			}
		default:
			return UIConfig{}, false
		}
	}
	hosts, err = normalizeUIHosts(hosts)
	if err != nil {
		return UIConfig{}, false
	}
	password, err = expandUIPassword(password)
	if err != nil {
		return UIConfig{}, false
	}
	return UIConfig{Password: password, Hosts: hosts}, true
}

// validateProfile checks one display type and fills its defaults; the loader
// and the display type API both use it, so a written file is as valid as a
// loaded one (ADR 0071).
func validateProfile(name string, p *Profile) error {
	if !validName(name) {
		return fmt.Errorf("display type %q: only a-z, 0-9 and -", name)
	}
	switch p.Kind {
	case "":
		p.Kind = kindImage
	case kindImage, kindText:
	default:
		return fmt.Errorf("display type %s: unknown kind %q: expected image or text", name, p.Kind)
	}
	if p.text() {
		if p.Width < 1 || p.Height < 1 || p.Width > 80 || p.Height > 24 {
			return fmt.Errorf("display type %s: size [columns, rows] must be at most [80, 24]", name)
		}
		if !page.ValidCharset(p.Charset) {
			return fmt.Errorf("display type %s: charset %q: expected utf8, ascii or hd44780", name, p.Charset)
		}
		if p.Charset == "" {
			p.Charset = page.CharsetUTF8
		}
		if p.ScrollStep == 0 {
			p.ScrollStep = DefaultScrollStep
		}
		if p.ScrollStep < 50*time.Millisecond {
			return fmt.Errorf("display type %s: scroll.step must be at least 50ms", name)
		}
		if p.PPI != 0 || p.Levels > 2 || p.TextScale != 0 || p.RowDensity != 0 || p.ColumnDensity != 0 {
			return fmt.Errorf("display type %s: gray_levels, ppi, text_scale, row_density and column_density do not apply to kind text", name)
		}
	} else if p.Charset != "" {
		return fmt.Errorf("display type %s: charset only applies to kind text", name)
	} else if p.ScrollStep != 0 {
		return fmt.Errorf("display type %s: scroll only applies to kind text", name)
	} else if !finiteNumber(p.PPI) {
		return fmt.Errorf("display type %s: ppi %g: expected a finite number of pixels per inch between 20 and 1000 (ADR 0050)", name, p.PPI)
	} else if p.PPI < 20 || p.PPI > 1000 {
		return fmt.Errorf("display type %s: ppi is required for image displays: pixels per inch between 20 and 1000, e.g. 125 (ADR 0050)", name)
	} else {
		if p.TextScale == 0 {
			p.TextScale = 1
		}
		if !finiteNumber(p.TextScale) || p.TextScale < minTextScale || p.TextScale > maxTextScale {
			return fmt.Errorf("display type %s: text_scale %g: expected a finite factor between %g and %g, default 1 (ADR 0208)",
				name, p.TextScale, minTextScale, maxTextScale)
		}
		if p.RowDensity == 0 {
			p.RowDensity = page.DefaultRowDensity
		}
		if !finiteNumber(p.RowDensity) || p.RowDensity < minRowDensity || p.RowDensity > maxRowDensity {
			return fmt.Errorf("display type %s: row_density %g: expected rows per 100 base px between %g and %g, default %g (ADR 0218)",
				name, p.RowDensity, minRowDensity, maxRowDensity, page.DefaultRowDensity)
		}
		if p.ColumnDensity == 0 {
			p.ColumnDensity = page.DefaultColumnDensity
		}
		if !finiteNumber(p.ColumnDensity) || p.ColumnDensity < minColumnDensity || p.ColumnDensity > maxColumnDensity {
			return fmt.Errorf("display type %s: column_density %g: expected characters per 100 base px between %g and %g, default %g (ADR 0218)",
				name, p.ColumnDensity, minColumnDensity, maxColumnDensity, page.DefaultColumnDensity)
		}
		if p.Levels == 0 {
			p.Levels = 2
		}
		if p.Levels != 2 && p.Levels != 4 && p.Levels != 16 {
			return fmt.Errorf("display type %s: gray_levels must be 1, 4 or 16", name)
		}
	}
	if !validRotation(p.Rotation) {
		return fmt.Errorf("display type %s: rotation must be 0, 90, 180 or 270", name)
	}
	if p.Rotation != 0 && p.text() {
		return fmt.Errorf("display type %s: rotation does not apply to text displays", name)
	}
	if p.StatusBar != nil {
		if p.text() {
			return fmt.Errorf("display type %s: status_bar only applies to image displays", name)
		}
		if err := p.StatusBar.Validate(); err != nil {
			return fmt.Errorf("display type %s: %w", name, err)
		}
	}
	if p.Width < 1 || p.Height < 1 || p.Width > 4096 || p.Height > 4096 {
		return fmt.Errorf("display type %s: invalid size", name)
	}
	// An unset min_refresh stays 0: its default depends on the power source,
	// which may only be known from the device's report (ADR 0051).
	if p.MinRefresh != 0 && time.Duration(p.MinRefresh) < time.Second {
		return fmt.Errorf("display type %s: min_refresh must be at least 1s", name)
	}
	if p.Power == "" {
		p.Power = powerAuto
	}
	if !validPower(p.Power) {
		return fmt.Errorf("display type %s: power %q: expected auto, battery or mains", name, p.Power)
	}
	return nil
}

// validateDevice checks one device against the display types and fills its
// defaults; the ID is its file name (ADR 0070). The API uses it too, so a
// device the editor writes is as valid as one the server loaded.
func (c *Config) validateDevice(d *Device) error {
	if err := c.normalizeDevice(d); err != nil {
		return err
	}
	p, ok := c.Profiles[d.Profile]
	if !ok {
		return fmt.Errorf("device %s: unknown display_type %q", d.ID, d.Profile)
	}
	if d.StatusBar != "" && p.text() {
		return fmt.Errorf("device %s: status_bar does not apply to text displays", d.ID)
	}
	return checkDeviceRotation(d, p)
}

// checkDeviceRotation rejects a rotation the display type cannot use: text
// displays have no pixels to turn (ADR 0102).
func checkDeviceRotation(d *Device, p Profile) error {
	if d.Rotation != nil && *d.Rotation != 0 && p.text() {
		return fmt.Errorf("device %s: rotation does not apply to text displays", d.ID)
	}
	return nil
}

// normalizeDevice checks what a device file decides on its own and fills the
// defaults; whether its display type exists is a separate question, so the
// loader can keep a device whose type was renamed (ADR 0079).
func (c *Config) normalizeDevice(d *Device) error {
	if !validName(d.ID) {
		return fmt.Errorf("device %q: id must use a-z, 0-9 and -", d.ID)
	}
	switch d.Type {
	case "", TypePaperboy:
		d.Type = TypePaperboy
		mac, err := parseMAC(d.MAC)
		if err != nil {
			return fmt.Errorf("device %s: invalid MAC address", d.ID)
		}
		d.MAC = normalizeMAC(mac.String())
	case "trmnl":
		return fmt.Errorf("device %s: protocol trmnl was removed (ADR 0042); flash the Paperboy firmware and set protocol: paperboy", d.ID)
	case "opendisplay":
		return fmt.Errorf("device %s: protocol opendisplay was removed (ADR 0119); set protocol: paperboy", d.ID)
	case "text-http", "image-http":
		return fmt.Errorf("device %s: protocol %q was replaced by the device API (ADR 0044); set protocol: paperboy", d.ID, d.Type)
	default:
		return fmt.Errorf("device %s: unknown protocol %q", d.ID, d.Type)
	}
	if d.Refresh == 0 {
		d.Refresh = c.Refresh
	}
	// The floor of the power source applies at runtime (ADR 0051).
	if time.Duration(d.Refresh) < time.Second {
		return fmt.Errorf("device %s: refresh must be at least 1s", d.ID)
	}
	if d.Power != "" && !validPower(d.Power) {
		return fmt.Errorf("device %s: power %q: expected auto, battery or mains", d.ID, d.Power)
	}
	if d.Rotation != nil && !validRotation(*d.Rotation) {
		return fmt.Errorf("device %s: rotation must be 0, 90, 180 or 270", d.ID)
	}
	if d.Plan != "" && !validName(d.Plan) {
		return fmt.Errorf("device %s: plan %q: only a-z, 0-9 and -", d.ID, d.Plan)
	}
	return nil
}

// pluginPin normalizes a pinned plugin version to the form in the file name
// (ADR 0060): "2.1.0" and "v2.1.0" both become "v2.1.0".
// pluginPin normalizes a configured plugin version ("v1.4.0" and "1.4.0" name
// the same program); the leading v travels in the file name.
func pluginPin(pin string) (string, bool) {
	v := strings.TrimPrefix(strings.TrimSpace(pin), "v")
	if _, ok := semver.Parse(v); !ok {
		return "", false
	}
	return "v" + v, true
}

// parseChannel reads a configured channel (ADR 0089): an empty value is the
// stable channel every instance has been following so far.
func parseChannel(name string) (string, error) {
	switch ch := strings.TrimSpace(name); ch {
	case "":
		return channelStable, nil
	case channelStable, channelLatest:
		return ch, nil
	default:
		return "", fmt.Errorf("expected %s or %s", channelStable, channelLatest)
	}
}

// pluginSpecs returns the plugins for the widget host, with the global
// language and timezone in their environment and the program resolved from the
// plugins directory (ADR 0060).
