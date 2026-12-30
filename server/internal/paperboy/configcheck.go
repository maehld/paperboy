package paperboy

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/builtin"
	"github.com/maehld/paperboy/server/internal/strictyaml"
)

// The manifest and the plugin files share one reader and one validator between
// the runtime and the config editor (ADR 0184): a write through the editor is
// checked with the rules the loader applies, so a saved file is a loadable
// file. The manifest checks stay separate from the rest of the instance: a
// broken device file must not block a manifest save.

// parseManifestDocument reads config/paperboy.yaml without expanding secrets
// and rejects what a v3 tree and an older manifest leave behind. dir names the
// instance in the hints that send the operator to `paperboy migrate`.
func parseManifestDocument(data []byte, dir string) (*fileConfig, *time.Location, error) {
	var f fileConfig
	if err := strictyaml.Decode(data, &f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil, errors.New("empty configuration")
		}
		return nil, nil, err
	}
	if f.Format == 0 || f.Format < FormatVersion {
		return nil, nil, fmt.Errorf("%w: format %d needs the migration to format %d; start Paperboy and open /ui/migrate, or run `paperboy migrate -instance %s` (ADR 0183, 0208, 0261)", ErrLayout, f.Format, FormatVersion, dir)
	}
	if f.Format > FormatVersion {
		return nil, nil, fmt.Errorf("%w: instance format %d needs a newer Paperboy; this server is too old and knows format %d", ErrLayout, f.Format, FormatVersion)
	}
	if hasKey(data, "preview_max_age") && f.PreviewMaxAge == 0 {
		return nil, nil, fmt.Errorf("preview_max_age %s: expected at least %s", time.Duration(f.PreviewMaxAge), minPreviewMaxAge)
	}
	tz := time.Local
	if f.Timezone != "" {
		loc, err := time.LoadLocation(f.Timezone)
		if err != nil {
			return nil, nil, fmt.Errorf("timezone %q: %w", f.Timezone, err)
		}
		tz = loc
	}
	if f.Plugins != nil || hasKey(data, "plugins") {
		return nil, nil, errors.New("the plugins section moved to one file per plugin: create config/plugins/<name>.yaml for every plugin and remove the section (ADR 0183)")
	}
	if f.DisplayTypes != nil || hasKey(data, "display_types") {
		return nil, nil, errors.New("display types moved to files of their own: create config/displays/<name>.yaml for every display type and remove the display_types section (ADR 0071)")
	}
	if f.Devices != nil || hasKey(data, "devices") {
		return nil, nil, errors.New("devices moved to files of their own: create config/devices/<id>.yaml for every device and remove the devices section (ADR 0070)")
	}
	if f.Server != nil || hasKey(data, "server") {
		return nil, nil, errors.New("the server section was removed in Paperboy v2: there is no data API and no token any more (ADR 0049); remove it")
	}
	if f.Old != nil || hasKey(data, "providers") {
		return nil, nil, errors.New("providers were replaced by plugins in Paperboy v2 (ADR 0049); move them to plugins with a config section")
	}
	if f.Defaults.PageTimeout != nil || hasKey(data, "defaults", "page_timeout") {
		return nil, nil, errors.New("defaults.page_timeout was removed: the plan decides with on_refresh (ADR 0130); remove it")
	}
	if f.Defaults.MenuShow != nil || hasKey(data, "defaults", "menu_show_duration") {
		return nil, nil, errors.New("defaults.menu_show_duration was removed: the device menu is gone (ADR 0161); remove it")
	}
	if f.Defaults.Battery != nil || hasKey(data, "defaults", "battery") {
		return nil, nil, errors.New("defaults.battery was removed: the battery warning and the update gate are code profiles per hardware type (ADR 0183); remove it")
	}
	if f.Firmware.MinBatteryVolts != nil || hasKey(data, "firmware", "min_battery_volts") {
		return nil, nil, errors.New("firmware.min_battery_volts was removed: the update gate is a code profile per hardware type (ADR 0183); remove it")
	}
	if f.Log.Level != nil || hasKey(data, "log", "level") {
		return nil, nil, errors.New("log.level was replaced by log.console and log.file: set each to info or debug (ADR 0288)")
	}
	return &f, tz, nil
}

// checkManifestDocument validates the manifest alone with the rules of the
// runtime, so the config editor never writes a file the loader would reject.
// The `${VAR}` references stay raw and must resolve, because an unset variable
// must not silently become an empty secret (ADR 0049).
func checkManifestDocument(data []byte, dir string) error {
	f, tz, err := parseManifestDocument(data, dir)
	if err != nil {
		return err
	}
	c := &Config{
		Language:      f.Language,
		Timezone:      tz,
		Refresh:       f.Defaults.Refresh,
		PreviewMaxAge: f.PreviewMaxAge,
		Log:           LogConfig{Console: f.Log.Console, File: f.Log.File},
		Firmware:      FirmwareConfig{Update: f.Firmware.Update},
		UI:            UIConfig{Hosts: append([]string(nil), f.UI.Hosts...)},
	}
	switch {
	case f.Download != nil:
		c.Download = &DownloadConfig{Source: f.Download.Source, Token: f.Download.Token,
			Interval:         time.Duration(f.Download.Interval),
			PluginInterval:   time.Duration(f.Download.PluginInterval),
			FirmwareInterval: time.Duration(f.Download.FirmwareInterval),
			PluginChannel:    f.Download.PluginChannel,
			FirmwareChannel:  f.Download.FirmwareChannel}
	case hasKey(data, "download"):
		c.Download = &DownloadConfig{}
	}
	if err := c.validateManifest(); err != nil {
		return err
	}
	refs := map[string]string{"ui: password": f.UI.Password}
	if f.Download != nil {
		refs["download: token"] = f.Download.Token
	}
	return checkEnvReferences(refs)
}

// parsePluginDocument reads config/plugins/<name>.yaml. An empty file or one
// with comments only is a plugin with its default configuration (ADR 0183).
func parsePluginDocument(name string, data []byte) (*pluginFile, error) {
	if !validName(name) {
		return nil, fmt.Errorf("plugin %q: name must use a-z, 0-9 and -", name)
	}
	if name == builtin.Name {
		return nil, fmt.Errorf("plugin %q: the name is reserved for the built-in plugin", name)
	}
	var f pluginFile
	if err := strictyaml.Decode(data, &f); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if f.Command != nil || hasKey(data, "command") {
		return nil, fmt.Errorf("command is no longer supported (ADR 0060); name the program %s-v<version> in bin/plugins", name)
	}
	if f.Version != "" {
		v, ok := pluginPin(f.Version)
		if !ok {
			return nil, fmt.Errorf("version %q: expected a version like v2.1.0 or v2.1.0-rc.1", f.Version)
		}
		f.Version = v
	}
	if f.Timeout < 0 {
		return nil, errors.New("timeout must not be negative")
	}
	return &f, nil
}

// checkPluginDocument validates one plugin file the way the loader reads it.
func checkPluginDocument(name string, data []byte) error {
	f, err := parsePluginDocument(name, data)
	if err != nil {
		return err
	}
	refs := map[string]string{}
	for k, v := range f.Env {
		refs["env: "+k] = v
	}
	flattenStrings(f.Config, "config", refs)
	return checkEnvReferences(refs)
}

// flattenStrings adds every string value of a plugin configuration to refs,
// keyed by its path, so an unset ${VAR} names where it sits.
func flattenStrings(v any, path string, refs map[string]string) {
	switch x := v.(type) {
	case string:
		refs[path] = x
	case map[string]any:
		for k, e := range x {
			flattenStrings(e, path+"."+k, refs)
		}
	case []any:
		for i, e := range x {
			flattenStrings(e, fmt.Sprintf("%s[%d]", path, i), refs)
		}
	}
}

// envReferences lists the variables a value expands, without expanding them.
// `$$` stays a literal dollar sign, like the loader reads it (ADR 0049).
func envReferences(s string) []string {
	if !strings.Contains(s, "$") {
		return nil
	}
	var names []string
	os.Expand(strings.ReplaceAll(s, "$$", "\x00"), func(name string) string {
		names = append(names, name)
		return ""
	})
	return names
}

// checkEnvReferences refuses a document whose `${VAR}` references do not
// resolve. The editor never writes a resolved value into the file, so the
// check reads the environment without touching the text.
func checkEnvReferences(refs map[string]string) error {
	keys := make([]string, 0, len(refs))
	for k := range refs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, name := range envReferences(refs[k]) {
			if v, ok := os.LookupEnv(name); !ok || v == "" {
				return fmt.Errorf("%s: environment variable %s is not set", k, name)
			}
		}
	}
	return nil
}
