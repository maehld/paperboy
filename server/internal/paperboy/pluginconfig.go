package paperboy

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
		var f *pluginFile
		f, err = parsePluginDocument(name, data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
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
		var secrets []string
		if expandSecrets {
			secrets = pluginSecretValues(f.Config, cfg, f.Env, env)
		}
		plugins = append(plugins, Plugin{Name: name, Version: f.Version, Timeout: f.Timeout, Env: env, Config: cfg, secrets: secrets})
	}
	return plugins, nil
}

// pluginSecretValues collects the expanded secret values of one plugin
// configuration: values from ${VAR} references and values of secret-named keys
// (ADR 0288). The log redactor replaces them with ***.
func pluginSecretValues(rawConfig, expandedConfig map[string]any, rawEnv, expandedEnv map[string]string) []string {
	var out []string
	var walk func(raw, expanded any, key string)
	walk = func(raw, expanded any, key string) {
		switch r := raw.(type) {
		case string:
			e, ok := expanded.(string)
			if !ok || e == "" {
				return
			}
			if len(envReferences(r)) > 0 || secretKeyName(key) {
				out = append(out, e)
			}
		case map[string]any:
			em, ok := expanded.(map[string]any)
			if !ok {
				return
			}
			for k, rv := range r {
				walk(rv, em[k], k)
			}
		case []any:
			ea, ok := expanded.([]any)
			if !ok {
				return
			}
			for i, rv := range r {
				if i >= len(ea) {
					break
				}
				walk(rv, ea[i], key)
			}
		}
	}
	walk(rawConfig, expandedConfig, "")
	for k, raw := range rawEnv {
		if e := expandedEnv[k]; e != "" && (len(envReferences(raw)) > 0 || secretKeyName(k)) {
			out = append(out, e)
		}
	}
	return out
}

// secretKeyName reports whether a configuration key usually holds a secret.
func secretKeyName(key string) bool {
	k := strings.ToLower(key)
	for _, word := range []string{"secret", "password", "passwd", "token", "api_key", "apikey", "credential", "private_key"} {
		if strings.Contains(k, word) {
			return true
		}
	}
	return strings.HasSuffix(k, "key")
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
