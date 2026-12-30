package paperboy

import (
	"net/http"
	"os"
	"sort"
	"strings"
)

// secretEnvOption is one environment variable choice of a secret field.
type secretEnvOption struct {
	Name     string
	Label    string
	Selected bool
}

// secretFieldView is one secret input in the manifest and plugin forms. A
// secret comes from an Env reference, a plain literal value or is unset.
type secretFieldView struct {
	Key         string // control key after "secret.", e.g. api_key or ui_password
	Mode        string // "unset", "env" or "plain"
	Env         string // selected environment variable name, without ${}
	StoredSet   bool   // a literal secret is stored
	Placeholder string
	EnvOptions  []secretEnvOption
}

// secretDraft carries the controls of a failed form save, so the draft shows
// the selected source again (ADR 0184).
type secretDraft struct {
	mode   string
	env    string
	hasEnv bool
}

// submittedSecret is the posted state of one secret field.
type submittedSecret struct {
	kind  string
	env   string
	value string
}

// secretEnvNames lists the environment variables a secret field can reference.
// It names variables only, never their values, and keeps the reference syntax
// of the loader.
func secretEnvNames() ([]string, map[string]bool) {
	present := map[string]bool{}
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || name == "" || value == "" || !referencePattern.MatchString("${"+name+"}") {
			continue
		}
		present[name] = true
	}
	names := make([]string, 0, len(present))
	for name := range present {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, present
}

func secretRefVar(ref string) string {
	if referencePattern.MatchString(ref) {
		return strings.TrimSuffix(strings.TrimPrefix(ref, "${"), "}")
	}
	return ""
}

func newSecretFieldView(key, ref string, set bool, draft secretDraft) secretFieldView {
	v := secretFieldView{Key: key, StoredSet: set}
	refVar := secretRefVar(ref)
	v.Mode = draft.mode
	if v.Mode == "" {
		switch {
		case refVar != "":
			v.Mode = "env"
		case set:
			v.Mode = "plain"
		default:
			v.Mode = "unset"
		}
	}
	env := refVar
	if draft.hasEnv {
		env = draft.env
	}
	v.Env = env
	if set {
		v.Placeholder = "stored — leave empty to keep"
	} else {
		v.Placeholder = "enter a value"
	}
	names, present := secretEnvNames()
	if env != "" && !present[env] {
		names = append(names, env)
		sort.Strings(names)
	}
	for _, name := range names {
		label := name
		if !present[name] {
			label += " (not set)"
		}
		v.EnvOptions = append(v.EnvOptions, secretEnvOption{Name: name, Label: label, Selected: name == env})
	}
	return v
}

// submittedSecrets reads the secret.<key>.<part> controls of a form post.
func submittedSecrets(r *http.Request) map[string]submittedSecret {
	out := map[string]submittedSecret{}
	for name, values := range r.PostForm {
		if !strings.HasPrefix(name, "secret.") {
			continue
		}
		key, part, ok := strings.Cut(strings.TrimPrefix(name, "secret."), ".")
		if !ok || key == "" {
			continue
		}
		s := out[key]
		val := ""
		if len(values) > 0 {
			val = values[0]
		}
		switch part {
		case "kind":
			s.kind = val
		case "env":
			s.env = strings.TrimSpace(val)
		case "value":
			s.value = val
		}
		out[key] = s
	}
	return out
}

// apply writes the posted secret into the fields and clear sets of a form.
func (s submittedSecret) apply(key string, fields map[string]any, clear map[string]bool) {
	switch s.kind {
	case "unset":
		if clear != nil {
			clear[key] = true
		}
	case "env":
		if s.env != "" {
			fields[key] = "${" + s.env + "}"
		}
	case "plain":
		if s.value != "" {
			fields[key] = s.value
		}
	}
}
