package plan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/maehld/paperboy/server/internal/duration"
)

// Encode writes a plan as a plan file the way Parse reads it (ADR 0066). It
// rejects an invalid plan before anything is written. The layout is stable and
// hand-readable: the windows, the page list, the refresh schedule and one block
// per trigger.
func Encode(p *Plan) ([]byte, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	root := newMap()
	if len(p.Windows) > 0 {
		named := newMap()
		for _, name := range slices.Sorted(maps.Keys(p.Windows)) {
			span := p.Windows[name]
			n := newMap()
			n.Style = yaml.FlowStyle
			add(n, "from", quoted(clockString(*span.From)))
			add(n, "to", quoted(clockString(*span.To)))
			if len(span.Weekdays) > 0 {
				days := newSeq(true)
				for _, key := range span.Weekdays {
					days.Content = append(days.Content, str(key))
				}
				add(n, "weekdays", days)
			}
			named.Content = append(named.Content, str(name), n)
		}
		add(root, "windows", named)
	}
	pages := newSeq(false)
	for _, pg := range p.Pages {
		if pg.Visible.Always() {
			pages.Content = append(pages.Content, str(pg.Name))
			continue
		}
		n := newMap()
		n.Style = yaml.FlowStyle
		add(n, "page", str(pg.Name))
		add(n, "visible", visibilityNode(pg.Visible))
		pages.Content = append(pages.Content, n)
	}
	add(root, "pages", pages)
	if mode := p.Mode(); mode != RefreshCurrent {
		add(root, "on_refresh", str(string(mode)))
	}
	switch {
	case len(p.Refresh.Windows) > 0:
		n := newMap()
		if p.Refresh.Default != 0 {
			add(n, "default", str(duration.Text(time.Duration(p.Refresh.Default))))
		}
		windows := newSeq(false)
		for _, w := range p.Refresh.Windows {
			wn := newMap()
			wn.Style = yaml.FlowStyle
			if w.Window != "" {
				add(wn, "window", str(w.Window))
			} else {
				add(wn, "from", quoted(clockString(*w.From)))
				add(wn, "to", quoted(clockString(*w.To)))
			}
			add(wn, "interval", str(duration.Text(time.Duration(w.Interval))))
			if w.OnRefresh != "" {
				add(wn, "on_refresh", str(string(w.OnRefresh)))
			}
			windows.Content = append(windows.Content, wn)
		}
		add(n, "windows", windows)
		add(root, "refresh", n)
	case p.Refresh.Default != 0:
		add(root, "refresh", str(duration.Text(time.Duration(p.Refresh.Default))))
	}
	if len(p.Triggers) > 0 {
		triggers := newSeq(false)
		for _, t := range p.Triggers {
			n := newMap()
			add(n, "when", conditionsNode(t.When))
			add(n, "page", str(t.Page))
			if t.Show != ShowAlways {
				add(n, "show", str(string(t.Show)))
			}
			if t.Alert != AlertNever {
				add(n, "alert", str(string(t.Alert)))
			}
			triggers.Content = append(triggers.Content, n)
		}
		add(root, "triggers", triggers)
	}

	return marshalNode(root)
}

// conditionsNode writes the condition list in flow style. Each condition
// writes its own form in MarshalYAML.
func conditionsNode(conds Conditions) *yaml.Node {
	list := newSeq(true)
	for i := range conds {
		node, err := conds[i].MarshalYAML()
		if err != nil {
			continue // the plan was validated before Encode
		}
		n, ok := node.(*yaml.Node)
		if !ok {
			continue
		}
		list.Content = append(list.Content, n)
	}
	return list
}

// ---- JSON marshalling for the editor API (ADR 0066) ----

func (c Clock) MarshalJSON() ([]byte, error) { return json.Marshal(clockString(c)) }

func (c *Clock) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("expected a time of day as \"HH:MM\"")
	}
	clock, err := parseClock(s)
	if err != nil {
		return err
	}
	*c = clock
	return nil
}

// ---- yaml.Node helpers ----

func newMap() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }

func newSeq(flow bool) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if flow {
		n.Style = yaml.FlowStyle
	}
	return n
}

func add(n *yaml.Node, key string, v *yaml.Node) {
	n.Content = append(n.Content, str(key), v)
}

// visibilityNode writes always, never, one window or a list of windows.
func visibilityNode(v Visibility) *yaml.Node {
	switch {
	case v.Never:
		return str("never")
	case len(v.Windows) == 0:
		return str("always")
	case len(v.Windows) == 1:
		return str(v.Windows[0])
	}
	n := newSeq(true)
	for _, name := range v.Windows {
		n.Content = append(n.Content, str(name))
	}
	return n
}

func str(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }

// quoted is a string that must stay quoted, such as "06:00", which YAML would
// otherwise read as a number.
func quoted(s string) *yaml.Node {
	n := str(s)
	n.Style = yaml.DoubleQuotedStyle
	return n
}

func marshalNode(root *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
