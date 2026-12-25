package page

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// Encode writes a page file the way Parse reads it (ADR 0066). It validates
// the page before anything is written. The layout is stable and hand-readable:
// fixed key order, flow style for coordinates, one text cell per line and an
// indented split tree.
func Encode(t *Template) ([]byte, error) {
	c := *t
	c.Cells = append([]Cell(nil), t.Cells...)
	c.Layout = t.Layout.Clone()
	if len(t.Variants) > 0 {
		c.Variants = make(map[string]*Variant, len(t.Variants))
		for display, v := range t.Variants {
			c.Variants[display] = v.clone()
		}
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	root := newMap()
	if c.Title != "" {
		add(root, "title", str(c.Title))
	}
	add(root, "kind", str(c.Kind))
	if s := styleNode(c.Style, false); len(s.Content) > 0 {
		add(root, "style", s)
	}
	if c.Kind == KindText {
		if c.Overflow != "" && c.Overflow != OverflowStrip {
			add(root, "overflow", str(c.Overflow))
		}
		add(root, "cells", cellsNode(c.Cells))
	} else {
		if c.StatusBar != nil && !bool(*c.StatusBar) {
			add(root, "status_bar", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		}
		add(root, "layout", layoutNode(c.Layout))
	}
	if len(c.Variants) > 0 {
		add(root, "variants", variantsNode(c.Variants))
	}
	return marshalNode(root)
}

// cellsNode writes the boxes of a text page or of a text variant.
func cellsNode(cells []Cell) *yaml.Node {
	seq := newSeq(false)
	for _, cell := range cells {
		seq.Content = append(seq.Content, textCellNode(cell))
	}
	return seq
}

// variantsNode writes the variants map keyed by display type in sorted order,
// with the variant fields and no title or kind (ADR 0264).
func variantsNode(variants map[string]*Variant) *yaml.Node {
	keys := make([]string, 0, len(variants))
	for display := range variants {
		keys = append(keys, display)
	}
	sort.Strings(keys)
	out := newMap()
	for _, display := range keys {
		v := variants[display]
		m := newMap()
		if s := styleNode(v.Style, false); len(s.Content) > 0 {
			add(m, "style", s)
		}
		if v.StatusBar != nil && !bool(*v.StatusBar) {
			add(m, "status_bar", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		}
		if v.Overflow != "" && v.Overflow != OverflowStrip {
			add(m, "overflow", str(v.Overflow))
		}
		if v.Layout != nil {
			add(m, "layout", layoutNode(v.Layout))
		} else {
			add(m, "cells", cellsNode(v.Cells))
		}
		add(out, display, m)
	}
	return out
}

// LayoutNodeYAML returns the YAML node of a layout tree for the migration and
// the page encoder.
func LayoutNodeYAML(n *LayoutNode) *yaml.Node { return layoutNode(n) }

func weightYAML(w Weight) *yaml.Node {
	tag := "!!float"
	if w%100 == 0 {
		tag = "!!int"
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: w.String()}
}

// layoutNode writes one node of a split tree. A split is a block mapping with
// split, optional weight, optional size or aspect, and children; a leaf has
// widget and optional args.
func layoutNode(n *LayoutNode) *yaml.Node {
	if n == nil {
		return nil
	}
	m := newMap()
	if n.Weight != nil && *n.Weight != DefaultWeight {
		add(m, "weight", weightYAML(*n.Weight))
	}
	if n.Size != nil {
		add(m, "size", num(*n.Size))
	}
	if n.Aspect != nil {
		add(m, "aspect", num(*n.Aspect))
	}
	if n.Split != "" {
		add(m, "split", str(n.Split))
		children := newSeq(false)
		for _, child := range n.Children {
			children.Content = append(children.Content, layoutNode(child))
		}
		add(m, "children", children)
		return m
	}
	add(m, "widget", str(n.Widget))
	if len(n.Args) > 0 {
		add(m, "args", valueNode(n.Args))
	}
	return m
}

// textCellNode is one box of a text page in flow style, e.g.
// { at: [0, 1], span: [6, 2], value: weather/forecast, align: right }.
func textCellNode(c Cell) *yaml.Node {
	n := newMap()
	n.Style = yaml.FlowStyle
	add(n, "at", intSeq(c.At[0], c.At[1]))
	add(n, "span", intSeq(c.Span[0], c.Span[1]))
	if c.Text != "" {
		add(n, "text", str(c.Text))
	} else {
		add(n, "value", str(c.Value))
		if c.Label != "" {
			add(n, "label", str(c.Label))
		}
		if c.Unit != "" {
			add(n, "unit", str(c.Unit))
		}
		if c.Scale != "" {
			add(n, "scale", str(c.Scale))
		}
		if len(c.Args) > 0 {
			add(n, "args", valueNode(c.Args))
		}
		if len(c.Labels) > 0 {
			add(n, "labels", stringMapNode(c.Labels))
		}
		if c.Flow != nil {
			if c.Flow.Arrow {
				add(n, "flow", str(FlowArrow))
			} else {
				words := newMap()
				words.Style = yaml.FlowStyle
				add(words, "out", str(c.Flow.Out))
				add(words, "in", str(c.Flow.In))
				add(n, "flow", words)
			}
		}
	}
	if c.Align != "" && c.Align != AlignLeft {
		add(n, "align", str(c.Align))
	}
	if c.Overflow != "" {
		add(n, "overflow", str(c.Overflow))
	}
	return n
}

// StatusBarNode writes the fixed line of a display type: its height and every
// switch, so the file shows the whole line (ADR 0168).
func StatusBarNode(h StatusBar) *yaml.Node {
	n := newMap()
	height := h.Height
	if height == 0 {
		height = DefaultStatusBarBasePx
	}
	clock := h.Clock
	if clock == "" {
		clock = "time"
	}
	boolNode := func(v bool) *yaml.Node {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)}
	}
	add(n, "height", num(height))
	// true is the default and stays out of the file.
	if !h.ShowsPageIndicator() {
		add(n, "page_indicator", boolNode(false))
	}
	add(n, "temperature", boolNode(h.Temperature))
	add(n, "humidity", boolNode(h.Humidity))
	add(n, "clock", str(clock))
	add(n, "battery", boolNode(h.Battery))
	return n
}

// cellNode is one cell in flow style, e.g.
// { at: [0, 0], span: [3, 1], widget: text/comic }.
func cellNode(c Cell) *yaml.Node {
	n := newMap()
	n.Style = yaml.FlowStyle
	add(n, "at", intSeq(c.At[0], c.At[1]))
	add(n, "span", intSeq(c.Span[0], c.Span[1]))
	add(n, "widget", str(c.Widget))
	if len(c.Args) > 0 {
		add(n, "args", valueNode(c.Args))
	}
	return n
}

// styleNode writes the fields of a page style that differ from the defaults,
// so a saved page carries only what an operator chose. Since format 5 the
// divider is the only field (ADR 0208).
func styleNode(s Style, flow bool) *yaml.Node {
	n := newMap()
	if flow {
		n.Style = yaml.FlowStyle
	}
	if s.Divider.On {
		add(n, "divider", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
	}
	return n
}

// valueNode encodes an arg value deterministically: maps keep a sorted key
// order, lists keep their order, and every structure stays in flow style so a
// cell remains one line.
func valueNode(v any) *yaml.Node {
	switch x := v.(type) {
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	case string:
		return str(x)
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(x)}
	case int:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(x)}
	case int64:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(x, 10)}
	case float64:
		return num(x)
	case []any:
		n := newSeq(true)
		for _, e := range x {
			n.Content = append(n.Content, valueNode(e))
		}
		return n
	case map[string]any:
		n := newMap()
		n.Style = yaml.FlowStyle
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			add(n, k, valueNode(x[k]))
		}
		return n
	}
	var n yaml.Node
	if err := n.Encode(v); err != nil {
		return str(fmt.Sprint(v))
	}
	return &n
}

func newMap() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }

func newSeq(flow bool) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if flow {
		n.Style = yaml.FlowStyle
	}
	return n
}

// add appends one key/value pair to a mapping.
func add(n *yaml.Node, key string, v *yaml.Node) {
	n.Content = append(n.Content, str(key), v)
}

func str(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}

func num(f float64) *yaml.Node {
	// Integral numbers read back as ints, which is what args and styles want.
	if f == float64(int64(f)) {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(int64(f), 10)}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(f, 'g', -1, 64)}
}

func intSeq(values ...int) *yaml.Node {
	n := newSeq(true)
	for _, v := range values {
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(v)})
	}
	return n
}

// stringMapNode writes a string map sorted and in flow style, so a cell stays
// one line.
func stringMapNode(m map[string]string) *yaml.Node {
	n := newMap()
	n.Style = yaml.FlowStyle
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		add(n, k, str(m[k]))
	}
	return n
}

// marshalNode writes a node as YAML with two-space indentation, like the
// example pages.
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
