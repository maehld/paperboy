package paperboy

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/maehld/paperboy/server/internal/strictyaml"
)

// Plugin configuration lives in config/plugins/<name>.yaml, one file per
// plugin (ADR 0183). The file name is the plugin name, so the manifest stays a
// list of instance-wide settings and an editor can rewrite one plugin without
// touching the rest of the file.
func loadPluginConfigs(dir string, expandSecrets bool) ([]Plugin, error) {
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
	plugins := make([]Plugin, 0, len(names))
	for _, file := range names {
		name := strings.TrimSuffix(file, ".yaml")
		path := filepath.Join(dir, file)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var f pluginFile
		if err := strictyaml.Decode(data, &f); err != nil && !errors.Is(err, io.EOF) {
			// An empty file or one with comments only is a plugin with its
			// default config: the file itself declares the plugin.
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if f.Command != nil || hasKey(data, "command") {
			return nil, fmt.Errorf("%s: command is no longer supported (ADR 0060); name the program %s-v<version> in bin/plugins", path, name)
		}
		cfg := f.Config
		if expandSecrets {
			cfg, err = expandConfig(f.Config)
			if err != nil {
				return nil, fmt.Errorf("%s: config: %w", path, err)
			}
		}
		env := make(map[string]string, len(f.Env))
		for k, v := range f.Env {
			if !expandSecrets {
				env[k] = v
				continue
			}
			expanded, err := expandValue(v)
			if err != nil {
				return nil, fmt.Errorf("%s: env: %s: %w", path, k, err)
			}
			env[k], _ = expanded.(string)
		}
		plugins = append(plugins, Plugin{Name: name, Version: f.Version, Timeout: f.Timeout, Env: env, Config: cfg})
	}
	return plugins, nil
}

// pluginConfigStamp changes when a plugin configuration file is added, removed
// or edited, so the server reloads without a restart (ADR 0047, 0183).
func pluginConfigStamp(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "%s:%d:%d;", e.Name(), info.Size(), info.ModTime().UnixNano())
	}
	return b.String()
}
