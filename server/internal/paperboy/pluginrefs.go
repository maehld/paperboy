package paperboy

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/plan"
)

// pluginUsage names the pages and plans that use one plugin, for the delete
// confirmation of the config editor (ADR 0073, 0184). A page uses a plugin
// through a widget or a value in one of its cells. A plan uses it through a
// trigger condition on one of its values. A broken file adds no reference,
// because it does not render either.
type pluginUsage struct {
	Pages []string
	Plans []string
}

// pluginUsageOf reads the page and plan files of the instance. Page variants
// count as a file of their page, so the list names the variant in parentheses.
func pluginUsageOf(cfg *Config, name string) pluginUsage {
	return pluginUsage{Pages: pagesUsingPlugin(cfg, name), Plans: plansUsingPlugin(cfg, name)}
}

// pluginRef reports whether ref is one of the plugin's widgets or values.
// A cell without a plugin part and a built-in plan value match no plugin.
func pluginRef(ref, name string) bool {
	plugin, rest, ok := strings.Cut(ref, "/")
	return ok && rest != "" && plugin == name
}

func pagesUsingPlugin(cfg *Config, name string) []string {
	entries, err := os.ReadDir(cfg.Pages)
	if err != nil {
		return nil
	}
	used := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		pageName, label, ok := pageFileParts(e.Name())
		if !ok {
			continue
		}
		data, err := os.ReadFile(filepath.Join(cfg.Pages, e.Name()))
		if err != nil {
			continue
		}
		var t *page.Template
		if label == "" {
			t, err = page.Parse(bytes.NewReader(data))
		} else {
			t, err = page.ParseVariant(bytes.NewReader(data))
		}
		if err != nil {
			continue
		}
		matched := false
		for _, c := range t.AllCells() {
			if pluginRef(c.Widget, name) || pluginRef(c.Value, name) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if label == "" {
			used[pageName] = true
		} else {
			used[pageName+" ("+label+")"] = true
		}
	}
	out := make([]string, 0, len(used))
	for label := range used {
		out = append(out, label)
	}
	sort.Strings(out)
	return out
}

func plansUsingPlugin(cfg *Config, name string) []string {
	entries, err := os.ReadDir(cfg.Plans)
	if err != nil {
		return nil
	}
	out := []string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		planName, ok := strings.CutSuffix(e.Name(), ".yaml")
		if !ok || !page.ValidName(planName) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(cfg.Plans, e.Name()))
		if err != nil {
			continue
		}
		p, err := plan.Parse(bytes.NewReader(data), cfg.Timezone)
		if err != nil {
			continue
		}
		matched := false
		for _, trigger := range p.Triggers {
			for _, condition := range trigger.When {
				if pluginRef(condition.Value, name) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if matched {
			out = append(out, planName)
		}
	}
	sort.Strings(out)
	return out
}
