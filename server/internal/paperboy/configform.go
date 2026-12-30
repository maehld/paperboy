package paperboy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/builtin"
	"github.com/maehld/paperboy/server/internal/widget"
	"go.yaml.in/yaml/v3"
)

// The plugin config form is built from describe.Config (ADR 0267). Paperboy
// checks the declaration's types, required keys and enums; the plugin checks
// its cross-field rules through validate_config without network or state.

// pluginConfigDescription returns the plugin's declaration when it has config
// keys. An unavailable plugin or a missing declaration keeps the generic YAML
// block.
func (s *Server) pluginConfigDescription(ctx context.Context, name string) *plugin.Description {
	if !validName(name) || name == builtin.Name {
		return nil
	}
	d, err := s.widgets.Describe(ctx, name)
	if err != nil || d == nil || len(d.Config) == 0 {
		return nil
	}
	return d
}

// pluginFieldOption is one choice of a select or a checkbox list.
type pluginFieldOption struct {
	Value    string
	Label    string
	Selected bool
}

// pluginFieldView is one declared config key in the form.
type pluginFieldView struct {
	Key         string
	Description string
	Kind        string // text, secret, select, checkboxes, textarea, structured
	Value       string
	ValueJSON   string // initial JSON of a structured editor (ADR 0269)
	SchemaJSON  string // Arg schema of a structured editor
	Placeholder string
	Required    bool
	SecretRef   string
	SecretSet   bool
	Secret      *secretFieldView
	Options     []pluginFieldOption
	Errors      []string
}

// pluginUndeclaredView is a config key of the file that the declaration does
// not name. The form shows it and keeps it on save.
type pluginUndeclaredView struct {
	Key    string
	Value  string
	Errors []string
}

// configValidationError is a rejected plugin config write. The errors bind to
// config keys and leave the file unchanged.
type configValidationError struct {
	Errors []plugin.ConfigError
}

func (e *configValidationError) Error() string {
	return "invalid configuration: " + plugin.ConfigErrors(e.Errors).Error()
}

// sortedArgKeys returns the declared keys in their form order: keys with an
// explicit Order come first in ascending order, then the rest alphabetically
// (ADR 0269).
func sortedArgKeys(args map[string]plugin.Arg) []string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		oi, oj := args[keys[i]].Order, args[keys[j]].Order
		if oi != oj {
			if oi == 0 {
				return false
			}
			if oj == 0 {
				return true
			}
			return oi < oj
		}
		return keys[i] < keys[j]
	})
	return keys
}

// pluginConfigFields splits the stored config into editable declared values,
// hidden secret state and undeclared keys.
func pluginConfigFields(cfg map[string]any, args map[string]plugin.Arg) (fields map[string]any, refs map[string]string, set map[string]bool, undeclared []pluginUndeclaredField) {
	fields = map[string]any{}
	for k, arg := range args {
		v, ok := cfg[k]
		if !ok {
			continue
		}
		if arg.Secret && arg.Type == "string" {
			if s, ok := v.(string); ok {
				ref, has := secretReference(s)
				if ref != "" {
					if refs == nil {
						refs = map[string]string{}
					}
					refs[k] = ref
					continue
				}
				if has {
					if set == nil {
						set = map[string]bool{}
					}
					set[k] = true
				}
				continue
			}
			if v != nil {
				if set == nil {
					set = map[string]bool{}
				}
				set[k] = true
			}
			continue
		}
		fields[k] = v
	}
	var unknown []string
	for k := range cfg {
		if _, ok := args[k]; !ok {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	for _, k := range unknown {
		text := yamlText(cfg[k])
		undeclared = append(undeclared, pluginUndeclaredField{Key: k, Value: text})
	}
	return fields, refs, set, undeclared
}

func yamlText(v any) string {
	data, err := yaml.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return strings.TrimRight(string(data), "\n")
}

func scalarText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return yamlText(v)
	}
}

func stringSet(v any) map[string]bool {
	out := map[string]bool{}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			out[fmt.Sprint(e)] = true
		}
	case []string:
		for _, e := range x {
			out[e] = true
		}
	case string:
		if x != "" {
			out[x] = true
		}
	}
	return out
}

// pluginFieldsView builds the rendered fields, undeclared rows and form-level
// messages from the declaration and the submitted state.
func pluginFieldsView(desc *plugin.Description, st *pluginState) (fields []pluginFieldView, undeclared []pluginUndeclaredView, formErrs []string) {
	errsByKey := map[string][]string{}
	for _, e := range st.ConfigErrors {
		if e.Key == "" {
			formErrs = append(formErrs, e.Message)
			continue
		}
		errsByKey[e.Key] = append(errsByKey[e.Key], e.Message)
	}
	form := st.Form
	if form == nil {
		form = &pluginFormState{}
	}
	matched := map[string]bool{}
	keys := sortedArgKeys(desc.Config)
	fields = make([]pluginFieldView, 0, len(keys))
	for _, key := range keys {
		arg := desc.Config[key]
		fv := pluginFieldView{Key: key, Description: arg.Description, Required: arg.Required,
			Errors: errsByKey[key]}
		raw, has := form.Fields[key]
		switch {
		case arg.Secret && arg.Type == "string":
			fv.Kind = "secret"
			fv.SecretRef = form.SecretRefs[key]
			fv.SecretSet = form.SecretSet[key]
			draft := secretDraft{clear: form.draftClear[key]}
			if form.draftModes != nil {
				draft.mode = form.draftModes[key]
			}
			if env, ok := form.draftEnvs[key]; ok {
				draft.env = env
				draft.hasEnv = true
			}
			sf := newSecretFieldView(key, fv.SecretRef, fv.SecretSet, draft)
			fv.Secret = &sf
		case len(arg.Enum) > 0 && arg.Type == "list":
			fv.Kind = "checkboxes"
			selected := stringSet(raw)
			seen := map[string]bool{}
			for _, e := range arg.Enum {
				value := fmt.Sprint(e)
				label := value
				if l := arg.EnumLabels[value]; l != "" {
					label = l
				}
				seen[value] = true
				fv.Options = append(fv.Options, pluginFieldOption{Value: value, Label: label, Selected: selected[value]})
			}
			var extra []string
			for value := range selected {
				if !seen[value] {
					extra = append(extra, value)
				}
			}
			sort.Strings(extra)
			for _, value := range extra {
				fv.Options = append(fv.Options, pluginFieldOption{Value: value, Label: value + " (not available)", Selected: true})
			}
		case len(arg.Enum) > 0:
			fv.Kind = "select"
			selected := ""
			if has {
				selected = scalarText(raw)
			}
			emptyLabel := "default"
			if arg.Default != nil {
				emptyLabel = "default (" + scalarText(arg.Default) + ")"
			}
			fv.Options = append(fv.Options, pluginFieldOption{Value: "", Label: emptyLabel, Selected: selected == ""})
			seen := map[string]bool{}
			for _, e := range arg.Enum {
				value := fmt.Sprint(e)
				label := value
				if l := arg.EnumLabels[value]; l != "" {
					label = l
				}
				seen[value] = true
				fv.Options = append(fv.Options, pluginFieldOption{Value: value, Label: label, Selected: selected == value})
			}
			if selected != "" && !seen[selected] {
				fv.Options = append(fv.Options, pluginFieldOption{Value: selected, Label: selected + " (not available)", Selected: true})
			}
		case arg.Type == "bool":
			fv.Kind = "select"
			selected := ""
			if has {
				if b, ok := raw.(bool); ok {
					selected = strconv.FormatBool(b)
				} else {
					selected = scalarText(raw)
				}
			}
			emptyLabel := "default"
			if arg.Default != nil {
				emptyLabel = "default (" + scalarText(arg.Default) + ")"
			}
			fv.Options = []pluginFieldOption{
				{Value: "", Label: emptyLabel, Selected: selected == ""},
				{Value: "true", Label: "true", Selected: selected == "true"},
				{Value: "false", Label: "false", Selected: selected == "false"},
			}
		case arg.Type == "list" || arg.Type == "map" || arg.Type == "object" || arg.Type == "one_of" || len(arg.OneOf) > 0:
			fv.Kind = "structured"
			if has {
				if text, ok := raw.(string); ok {
					fv.Value = text
				} else {
					fv.Value = yamlText(raw)
				}
				if data, err := json.Marshal(raw); err == nil {
					fv.ValueJSON = string(data)
				}
			} else {
				fv.ValueJSON = "null"
			}
			if schema, err := json.Marshal(arg); err == nil {
				fv.SchemaJSON = string(schema)
			}
			if arg.Default != nil {
				fv.Placeholder = yamlText(arg.Default)
			}
		default:
			fv.Kind = "text"
			if has {
				fv.Value = scalarText(raw)
			}
			if arg.Default != nil {
				fv.Placeholder = scalarText(arg.Default)
			}
		}
		matched[key] = true
		fields = append(fields, fv)
	}
	for _, u := range form.Undeclared {
		matched[u.Key] = true
		undeclared = append(undeclared, pluginUndeclaredView{Key: u.Key, Value: u.Value, Errors: errsByKey[u.Key]})
	}
	var extra []string
	for key := range errsByKey {
		if !matched[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	for _, key := range extra {
		for _, msg := range errsByKey[key] {
			if strings.HasPrefix(msg, key+":") || strings.HasPrefix(msg, key+" ") {
				formErrs = append(formErrs, msg)
			} else {
				formErrs = append(formErrs, key+": "+msg)
			}
		}
	}
	return fields, undeclared, formErrs
}

func numberValue(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

// validateDeclaredConfig checks the values Paperboy can judge from
// describe.Config on the expanded candidate: unknown keys, required keys,
// declared types, enums and dependent choices (ADR 0267).
func validateDeclaredConfig(cfg map[string]any, args map[string]plugin.Arg) []plugin.ConfigError {
	errs := plugin.CheckConfig(plugin.Values(cfg), args)
	for _, key := range sortedArgKeys(args) {
		arg := args[key]
		if !arg.Required {
			continue
		}
		v, ok := cfg[key]
		if !ok {
			continue
		}
		empty := v == nil
		switch x := v.(type) {
		case string:
			empty = x == ""
		case []any:
			empty = len(x) == 0
		case map[string]any:
			empty = len(x) == 0
		}
		if !empty {
			continue
		}
		has := false
		for _, e := range errs {
			if e.Key == key {
				has = true
				break
			}
		}
		if !has {
			errs = append(errs, plugin.ConfigError{Key: key, Message: "is required"})
		}
	}
	return errs
}

func enumMatch(arg plugin.Arg, raw any) any {
	s := fmt.Sprint(raw)
	for _, e := range arg.Enum {
		if fmt.Sprint(e) == s {
			return e
		}
	}
	return raw
}

func stringsAsAny(vals []string) []any {
	out := make([]any, len(vals))
	for i, v := range vals {
		out[i] = v
	}
	return out
}

// parseFieldValue turns one submitted field into the value it writes. remove
// says the key is left out, so the plugin default or its absence applies.
func parseFieldValue(arg plugin.Arg, raw any, provided bool) (value any, remove bool, err error) {
	if !provided || raw == nil {
		return nil, true, nil
	}
	s, isString := raw.(string)
	if isString {
		if s == "" {
			return nil, true, nil
		}
		// A pure ${VAR} reference is expanded at load time. Preserve it as the
		// raw value; the expanded candidate is checked later (ADR 0184, 0266).
		if referencePattern.MatchString(s) {
			return s, false, nil
		}
		if arg.Type == "string" {
			if len(arg.Enum) > 0 {
				return enumMatch(arg, s), false, nil
			}
			return s, false, nil
		}
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			return nil, true, nil
		}
		switch arg.Type {
		case "int":
			n, err := strconv.Atoi(trimmed)
			if err != nil {
				return nil, false, errors.New("expected a whole number")
			}
			return n, false, nil
		case "float":
			f, err := strconv.ParseFloat(trimmed, 64)
			if err != nil {
				return nil, false, errors.New("expected a number")
			}
			return f, false, nil
		case "bool":
			switch trimmed {
			case "true":
				return true, false, nil
			case "false":
				return false, false, nil
			}
			return nil, false, errors.New("expected true or false")
		case "duration":
			if _, err := time.ParseDuration(trimmed); err != nil {
				return nil, false, errors.New("expected a duration such as 15m")
			}
			return trimmed, false, nil
		case "list", "map", "object", "one_of":
			if arg.Type == "list" && len(arg.Enum) > 0 {
				return []any{enumMatch(arg, trimmed)}, false, nil
			}
			var parsed any
			if err := yaml.Unmarshal([]byte(s), &parsed); err != nil {
				return nil, false, fmt.Errorf("invalid YAML: %v", err)
			}
			if emptyStructuredValue(parsed) {
				return nil, true, nil
			}
			return parsed, false, nil
		}
		return nil, false, fmt.Errorf("unsupported config type %q", arg.Type)
	}
	// JSON clients send typed values.
	switch arg.Type {
	case "string":
		str, ok := raw.(string)
		if !ok {
			return nil, false, errors.New("expected a string")
		}
		if str == "" {
			return nil, true, nil
		}
		if len(arg.Enum) > 0 {
			return enumMatch(arg, str), false, nil
		}
		return str, false, nil
	case "int":
		x, ok := numberValue(raw)
		if !ok || math.Trunc(x) != x {
			return nil, false, errors.New("expected a whole number")
		}
		return int(x), false, nil
	case "float":
		x, ok := numberValue(raw)
		if !ok {
			return nil, false, errors.New("expected a number")
		}
		return x, false, nil
	case "bool":
		b, ok := raw.(bool)
		if !ok {
			return nil, false, errors.New("expected true or false")
		}
		return b, false, nil
	case "duration":
		str, ok := raw.(string)
		if !ok {
			return nil, false, errors.New("expected a duration such as 15m")
		}
		if str == "" {
			return nil, true, nil
		}
		if _, err := time.ParseDuration(str); err != nil {
			return nil, false, errors.New("expected a duration such as 15m")
		}
		return str, false, nil
	case "list":
		var list []any
		switch x := raw.(type) {
		case []any:
			list = x
		case []string:
			list = stringsAsAny(x)
		case map[string]any, string:
			if len(arg.Enum) > 0 {
				return nil, false, errors.New("expected a list")
			}
			return raw, false, nil
		default:
			return nil, false, errors.New("expected a list")
		}
		if len(arg.Enum) > 0 {
			out := make([]any, len(list))
			for i, e := range list {
				out[i] = enumMatch(arg, e)
			}
			list = out
		}
		if len(list) == 0 {
			return nil, true, nil
		}
		return list, false, nil
	case "map", "object", "one_of":
		if raw == nil {
			return nil, true, nil
		}
		if emptyStructuredValue(raw) {
			return nil, true, nil
		}
		if arg.Type == "map" {
			if _, ok := raw.(map[string]any); !ok {
				return nil, false, errors.New("expected a map")
			}
		}
		if arg.Type == "object" {
			if _, ok := raw.(map[string]any); !ok {
				return nil, false, errors.New("expected an object")
			}
		}
		return raw, false, nil
	}
	return nil, false, fmt.Errorf("unsupported config type %q", arg.Type)
}

// emptyStructuredValue reports whether a submitted structured value removes
// its config key instead of writing an empty list or map.
func emptyStructuredValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func normalizeConfigValue(v any) any {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int8:
		return float64(x)
	case int16:
		return float64(x)
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case uint:
		return float64(x)
	case uint8:
		return float64(x)
	case uint16:
		return float64(x)
	case uint32:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = normalizeConfigValue(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalizeConfigValue(e)
		}
		return out
	}
	return v
}

func configValueEqual(node *yaml.Node, want any) bool {
	if node == nil {
		return false
	}
	var have any
	if err := node.Decode(&have); err != nil {
		return false
	}
	return reflect.DeepEqual(normalizeConfigValue(have), normalizeConfigValue(want))
}

func configNodeForValue(v any) (*yaml.Node, error) {
	switch x := v.(type) {
	case string:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: x}, nil
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(x)}, nil
	case int:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(x)}, nil
	case float64:
		text := strconv.FormatFloat(x, 'f', -1, 64)
		if !strings.ContainsAny(text, ".eE") {
			text += ".0"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: text}, nil
	default:
		data, err := yaml.Marshal(v)
		if err != nil {
			return nil, err
		}
		var doc yaml.Node
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		if len(doc.Content) == 0 {
			return nil, errors.New("empty value")
		}
		return doc.Content[0], nil
	}
}

func configMapping(root *yaml.Node, create bool) *yaml.Node {
	node := mappingValue(root, "config")
	if node != nil && node.Kind == yaml.MappingNode {
		return node
	}
	if !create {
		return nil
	}
	return ensureMapping(root, "config")
}

func configFieldNode(root *yaml.Node, key string) *yaml.Node {
	m := configMapping(root, false)
	if m == nil {
		return nil
	}
	return mappingValue(m, key)
}

func setConfigField(root *yaml.Node, key string, value *yaml.Node) {
	replaceMappingValue(configMapping(root, true), key, value)
}

func removeConfigField(root *yaml.Node, key string) bool {
	m := configMapping(root, false)
	if m == nil {
		return false
	}
	changed := removeMappingKey(m, key)
	if changed && len(m.Content) == 0 {
		removeMappingKey(root, "config")
	}
	return changed
}

// applyConfigFields writes the declared fields into the config mapping. A
// secret keeps the stored value when the submitted value is empty; clear
// removes it (ADR 0284). Undeclared keys stay untouched.
func applyConfigFields(root *yaml.Node, want map[string]any, clear map[string]bool, args map[string]plugin.Arg) (plugin.ConfigErrors, bool) {
	var errs plugin.ConfigErrors
	changed := false
	for _, key := range sortedArgKeys(args) {
		arg := args[key]
		raw, provided := want[key]
		if arg.Secret && arg.Type == "string" {
			if clear[key] {
				if removeConfigField(root, key) {
					changed = true
				}
				continue
			}
			if !provided || raw == nil {
				continue
			}
			s, ok := raw.(string)
			if !ok {
				errs = append(errs, plugin.ConfigError{Key: key, Message: "expected a string"})
				continue
			}
			if s == "" {
				continue
			}
			if existing := configFieldNode(root, key); configValueEqual(existing, s) {
				continue
			}
			node, err := configNodeForValue(s)
			if err != nil {
				errs = append(errs, plugin.ConfigError{Key: key, Message: err.Error()})
				continue
			}
			setConfigField(root, key, node)
			changed = true
			continue
		}
		desired, remove, err := parseFieldValue(arg, raw, provided)
		if err != nil {
			errs = append(errs, plugin.ConfigError{Key: key, Message: err.Error()})
			continue
		}
		if remove {
			if removeConfigField(root, key) {
				changed = true
			}
			continue
		}
		if existing := configFieldNode(root, key); configValueEqual(existing, desired) {
			continue
		}
		node, err := configNodeForValue(desired)
		if err != nil {
			errs = append(errs, plugin.ConfigError{Key: key, Message: err.Error()})
			continue
		}
		setConfigField(root, key, node)
		changed = true
	}
	return errs, changed
}

// pluginValidationSpec builds the staged plugin specification for
// validate_config: the candidate version, env and expanded config, but no state
// directory.
func pluginValidationSpec(cfg *Config, name string, f *pluginFile) (widget.Spec, error) {
	program, version := pluginProgram(cfg.PluginsDir, name, f.Version)
	command := []string{program}
	if program == "" {
		command = []string{name}
	}
	env := map[string]string{"PAPERBOY_LANGUAGE": cfg.Language, "PAPERBOY_TIMEZONE": cfg.timezoneName()}
	for k, v := range f.Env {
		expanded, err := expandValue(v)
		if err != nil {
			return widget.Spec{}, fmt.Errorf("env: %s: %w", k, err)
		}
		env[k], _ = expanded.(string)
	}
	expandedConfig, err := expandConfig(f.Config)
	if err != nil {
		return widget.Spec{}, fmt.Errorf("config: %w", err)
	}
	return widget.Spec{Name: name, Command: command, Version: version,
		Timeout: time.Duration(f.Timeout), Env: env, Dir: cfg.PluginsDir,
		Config: expandedConfig}, nil
}
