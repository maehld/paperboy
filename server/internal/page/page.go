// Package page parses page templates and composes them from widgets
// (ADR 0049, 0260) and plugin values (ADR 0111).
//
// An image page is a split tree of cells. Every leaf shows one widget of a
// plugin, e.g. "calendar/agenda". The splits divide the pixels; Paperboy asks
// the plugins for every widget in exactly the size of its cell and pastes the
// results; it never scales them.
//
// A text page is a layout of boxes of values on the character grid of a text
// display. Every box names a value a plugin declares or literal text, and
// Paperboy formats it, aligns it and maps it to the character set of the
// display.
package page

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/maehld/paperboy/server/internal/ident"
	"github.com/maehld/paperboy/server/internal/strictyaml"
	"go.yaml.in/yaml/v3"
)

// ErrNotFound reports a page template that does not exist for a display type.
var ErrNotFound = errors.New("page not found")

// Template is one page. The JSON tags carry the same model to the editor API
// (ADR 0066).
type Template struct {
	Title string `yaml:"title" json:"title"`
	Kind  string `yaml:"kind" json:"kind"` // image or text: the displays the page serves
	// Variants maps a display type to its alternative layout (ADR 0264). A
	// variant inherits title and kind; it owns layout, cells, style, status bar
	// switch and overflow.
	Variants map[string]*Variant `yaml:"variants,omitempty" json:"variants,omitempty"`
	// LegacyGrid rejects the removed grid key with a hint instead of an
	// unknown-field error (ADR 0261).
	LegacyGrid *removedKey `yaml:"grid,omitempty" json:"-"`
	Style      Style       `yaml:"style" json:"style"` // look passed to every widget
	// StatusBar is the page's switch for the display type's status bar:
	// false hides it. The content belongs to the display type, the device
	// chooses whether the bar sits above or below the page (ADR 0195).
	StatusBar *ShowStatusBar `yaml:"status_bar" json:"status_bar,omitempty"`
	// LegacyHeader and LegacyStatusLine keep the old keys readable
	// (ADR 0195). They are normalized into StatusBar and never written.
	LegacyHeader     *ShowStatusBar `yaml:"header,omitempty" json:"-"`
	LegacyStatusLine *ShowStatusBar `yaml:"status_line,omitempty" json:"-"`
	// Notices exists only to reject the removed key with a hint. noticesSet
	// also catches a key without a value, which decodes as nil.
	Notices       any `yaml:"notices,omitempty" json:"-"`
	noticesSet    bool
	legacyGridSet bool
	actionsSet    bool
	// Overflow is the default of a text page: strip, wrap or scroll. A cell
	// may override it (ADR 0118).
	Overflow string `yaml:"overflow" json:"overflow,omitempty"`
	// Layout is the split tree of an image page (ADR 0261). A leaf names one
	// widget; a split divides a cell into two parts.
	Layout *LayoutNode `yaml:"layout,omitempty" json:"layout,omitempty"`
	// Cells are boxes of a text page in character columns and rows
	// (ADR 0111, 0117).
	Cells []Cell `yaml:"cells" json:"cells,omitempty"`
	// Actions was removed with the widget action feature (ADR 0224). The
	// field only exists to reject the key with a hint instead of "field not
	// found".
	Actions []any `yaml:"actions" json:"-"`
}

// Variant is one display type's alternative layout inside a page file
// (ADR 0264). Title and kind belong to the page; a variant owns its layout or
// cells, style, status bar switch and text overflow.
type Variant struct {
	Style     Style          `yaml:"style" json:"style"`
	StatusBar *ShowStatusBar `yaml:"status_bar" json:"status_bar,omitempty"`
	Overflow  string         `yaml:"overflow" json:"overflow,omitempty"`
	Layout    *LayoutNode    `yaml:"layout" json:"layout,omitempty"`
	Cells     []Cell         `yaml:"cells" json:"cells,omitempty"`
	// These keys belong to the page. The fields make the parser reject them
	// with a hint instead of an unknown-field error.
	Title    *removedKey `yaml:"title,omitempty" json:"title,omitempty"`
	Kind     *removedKey `yaml:"kind,omitempty" json:"kind,omitempty"`
	Variants *removedKey `yaml:"variants,omitempty" json:"variants,omitempty"`
	// LegacyGrid rejects the removed grid key with a hint.
	LegacyGrid *removedKey `yaml:"grid,omitempty" json:"-"`
}

// clone returns a deep copy for validation and encoding.
func (v *Variant) clone() *Variant {
	if v == nil {
		return nil
	}
	out := &Variant{Style: v.Style, Overflow: v.Overflow, Layout: v.Layout.Clone(), Cells: append([]Cell(nil), v.Cells...)}
	if v.StatusBar != nil {
		b := *v.StatusBar
		out.StatusBar = &b
	}
	return out
}

// Style is the page's look. Since format 5 it carries one switch only: the
// divider between cells. Padding, rules and text size follow the display's
// text_scale (ADR 0208), so one page serves several densities.
type Style struct {
	Divider Divider `yaml:"divider" json:"divider,omitzero"` // true draws lines between cells
}

// Divider is the page's line between cells (ADR 0208). True draws the width
// that follows the text scale; format 5 removed the old width in points.
type Divider struct {
	On bool
}

// IsZero keeps a divider without lines out of the editor API JSON.
func (d Divider) IsZero() bool { return !d.On }

// Enabled reports whether the page asks for lines between its cells.
func (d Divider) Enabled() bool { return d.On }

// UnmarshalYAML reads true or false; a number is the old width in points and
// is rejected with the format-5 hint.
func (d *Divider) UnmarshalYAML(n *yaml.Node) error {
	if n.Tag != "!!bool" {
		return fmt.Errorf("divider: expected true or false; format 5 removed the width in points (ADR 0208)")
	}
	var on bool
	if err := n.Decode(&on); err != nil {
		return fmt.Errorf("divider: %w", err)
	}
	*d = Divider{On: on}
	return nil
}

// MarshalYAML writes the boolean.
func (d Divider) MarshalYAML() (any, error) { return d.On, nil }

// UnmarshalJSON reads the boolean from the editor API.
func (d *Divider) UnmarshalJSON(data []byte) error {
	var on bool
	if err := json.Unmarshal(data, &on); err != nil {
		return fmt.Errorf("divider: expected true or false; format 5 removed the width in points (ADR 0208)")
	}
	*d = Divider{On: on}
	return nil
}

// MarshalJSON writes the boolean.
func (d Divider) MarshalJSON() ([]byte, error) { return json.Marshal(d.On) }

// LayoutNode is one node of an image page's split tree (ADR 0261, 0262). A
// leaf carries Widget and optional Args. A split carries Split and Children.
// Weight applies to a child of a split and defaults to 1. Size and Aspect fix
// a child's length along the split axis (ADR 0262).
type LayoutNode struct {
	Split    string         `yaml:"split,omitempty" json:"split,omitempty"` // row or column
	Children []*LayoutNode  `yaml:"children,omitempty" json:"children,omitempty"`
	Weight   *Weight        `yaml:"weight,omitempty" json:"weight,omitempty"`
	Size     *float64       `yaml:"size,omitempty" json:"size,omitempty"`     // base pixels along the split axis
	Aspect   *float64       `yaml:"aspect,omitempty" json:"aspect,omitempty"` // width / height
	Widget   string         `yaml:"widget,omitempty" json:"widget,omitempty"`
	Args     map[string]any `yaml:"args,omitempty" json:"args,omitempty"`
	// Action was removed with the widget action feature (ADR 0224).
	Action *removedKey `yaml:"action,omitempty" json:"action,omitempty"`
	// Legacy ratio and first/second fields reject the binary tree with a hint.
	LegacyRatio  *removedKey `yaml:"ratio,omitempty" json:"-"`
	LegacyFirst  *removedKey `yaml:"first,omitempty" json:"-"`
	LegacySecond *removedKey `yaml:"second,omitempty" json:"-"`
}

// Split orientations of a layout node. Row places the children side by side;
// column places them top to bottom (ADR 0261, 0262).
const (
	SplitRow    = "row"
	SplitColumn = "column"
)

// Weight is a child's share in hundredths: 100 is 1 and 125 is 1.25. The file
// writes a decimal with at most two places, so no binary rounding enters a
// layout (ADR 0262).
type Weight int

// DefaultWeight is a child's share when weight is absent: 1.00.
const DefaultWeight Weight = 100

// String writes the weight as a decimal with at most two places.
func (w Weight) String() string {
	if w <= 0 {
		return "0"
	}
	s := fmt.Sprintf("%d.%02d", int(w)/100, int(w)%100)
	return strings.TrimRight(strings.TrimRight(s, "0"), ".")
}

// parseWeight reads a positive decimal with at most two places.
func parseWeight(s string) (Weight, error) {
	whole, frac, ok := strings.Cut(s, ".")
	if !ok {
		frac = ""
	}
	if whole == "" || len(frac) > 2 {
		return 0, fmt.Errorf("weight %q: expected a positive number with at most two decimals", s)
	}
	for _, c := range whole {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("weight %q: expected a positive number with at most two decimals", s)
		}
	}
	if ok && frac == "" {
		return 0, fmt.Errorf("weight %q: expected a positive number with at most two decimals", s)
	}
	for _, c := range frac {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("weight %q: expected a positive number with at most two decimals", s)
		}
	}
	if len(frac) == 1 {
		frac += "0"
	}
	if frac == "" {
		frac = "00"
	}
	w, err := strconv.Atoi(whole)
	if err != nil || w > 1000000 {
		return 0, fmt.Errorf("weight %q: expected a positive number with at most two decimals", s)
	}
	n := w*100 + int(frac[0]-'0')*10 + int(frac[1]-'0')
	if n < 1 {
		return 0, fmt.Errorf("weight %q: expected a positive number with at most two decimals", s)
	}
	return Weight(n), nil
}

// UnmarshalYAML reads a positive number with at most two decimals.
func (w *Weight) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode || (n.Tag != "!!float" && n.Tag != "!!int") {
		return fmt.Errorf("weight: expected a positive number with at most two decimals")
	}
	v, err := parseWeight(n.Value)
	if err != nil {
		return err
	}
	*w = v
	return nil
}

// MarshalYAML writes the weight as a number.
func (w Weight) MarshalYAML() (any, error) {
	tag := "!!float"
	if w%100 == 0 {
		tag = "!!int"
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: w.String()}, nil
}

// UnmarshalJSON reads a positive number with at most two decimals.
func (w *Weight) UnmarshalJSON(data []byte) error {
	v, err := parseWeight(string(data))
	if err != nil {
		return err
	}
	*w = v
	return nil
}

// MarshalJSON writes the weight as a number for the editor API.
func (w Weight) MarshalJSON() ([]byte, error) { return []byte(w.String()), nil }

// effectiveWeight returns a child's weight or the default.
func effectiveWeight(n *LayoutNode) Weight {
	if n != nil && n.Weight != nil && *n.Weight > 0 {
		return *n.Weight
	}
	return DefaultWeight
}

func cloneWeight(w *Weight) *Weight {
	if w == nil {
		return nil
	}
	v := *w
	return &v
}

func cloneFloat64(v *float64) *float64 {
	if v == nil {
		return nil
	}
	n := *v
	return &n
}

// LeafCount counts the widget leaves of the layout tree.
func (n *LayoutNode) LeafCount() int {
	if n == nil {
		return 0
	}
	if n.Widget != "" {
		return 1
	}
	total := 0
	for _, child := range n.Children {
		total += child.LeafCount()
	}
	return total
}

// Clone returns a deep copy of the layout tree.
func (n *LayoutNode) Clone() *LayoutNode {
	if n == nil {
		return nil
	}
	out := &LayoutNode{
		Split:  n.Split,
		Weight: cloneWeight(n.Weight),
		Size:   cloneFloat64(n.Size),
		Aspect: cloneFloat64(n.Aspect),
		Widget: n.Widget,
	}
	if len(n.Children) > 0 {
		out.Children = make([]*LayoutNode, len(n.Children))
		for i, child := range n.Children {
			out.Children[i] = child.Clone()
		}
	}
	if n.Args != nil {
		out.Args = make(map[string]any, len(n.Args))
		for k, v := range n.Args {
			out.Args[k] = cloneValue(v)
		}
	}
	if n.Action != nil {
		out.Action = n.Action
	}
	return out
}

// cloneValue copies the slices and maps of an argument value.
func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = cloneValue(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneValue(e)
		}
		return out
	default:
		return v
	}
}

// Cell places one widget on a text page or one box of text on a text page.
// Since format 6 an image page carries a split tree instead (ADR 0261); its
// leaves are exposed as Cells by AllCells for code that reads widget names.
type Cell struct {
	At     [2]int `yaml:"at" json:"at"`     // column, row of the top-left cell
	Span   [2]int `yaml:"span" json:"span"` // columns, rows; default 1x1
	Widget string `yaml:"widget,omitempty" json:"widget,omitempty"`
	// Args are the arguments of the widget or of the value of a text cell
	// (ADR 0055, 0120).
	Args map[string]any `yaml:"args,omitempty" json:"args,omitempty"`
	// Action was removed with the widget action feature (ADR 0224). The
	// field only exists to reject the key with a hint.
	Action *removedKey `yaml:"action,omitempty" json:"action,omitempty"`
	// Text is literal text of a text page; Value is a declared value. Exactly
	// one of them is set (ADR 0118). Multi-line text keeps its line breaks.
	Text  string `yaml:"text,omitempty" json:"text,omitempty"`
	Value string `yaml:"value,omitempty" json:"value,omitempty"`
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
	// Labels names an enum key of the cell's value, so the page shows readable
	// text instead of the key (ADR 0127). The stored key stays in Value and in
	// the file; only an enum value cell may carry labels.
	Labels map[string]string `yaml:"labels,omitempty" json:"labels,omitempty"`
	// Unit overrides the unit text of a value: a label, or "none" to hide the
	// unit. Empty shows the declared unit (ADR 0122).
	Unit string `yaml:"unit,omitempty" json:"unit,omitempty"`
	// Scale forces a step of the value's unit progression: "auto" (default)
	// or the unit of a declared step (ADR 0122).
	Scale string `yaml:"scale,omitempty" json:"scale,omitempty"`
	// Flow marks a signed number as a direction: "arrow" or out and in words
	// (issue #399). Only a number value cell may carry it.
	Flow *Flow `yaml:"flow,omitempty" json:"flow,omitempty"`
	// Align is left, right or decimal; empty means left.
	Align string `yaml:"align,omitempty" json:"align,omitempty"`
	// Overflow overrides the page's strip, wrap or scroll.
	Overflow string `yaml:"overflow,omitempty" json:"overflow,omitempty"`
	// Scroll only exists to reject the old image key with a hint.
	Scroll bool `yaml:"scroll,omitempty" json:"-"`
}

// StatusBar is the strip above or below the page grid. It belongs to the
// display type, so every page of that type shares it (ADR 0168); the device
// chooses whether it sits above or below the grid (ADR 0195). Its height is
// in base pixels and follows the display's text_scale (ADR 0208); the grid
// divides only the remaining area. The line is fixed chrome: title, readings,
// clock and battery, each a switch.
type StatusBar struct {
	Height        float64 `yaml:"height,omitempty" json:"height,omitempty"`
	PageIndicator *bool   `yaml:"page_indicator,omitempty" json:"page_indicator,omitempty"`
	Temperature   bool    `yaml:"temperature,omitempty" json:"temperature,omitempty"`
	Humidity      bool    `yaml:"humidity,omitempty" json:"humidity,omitempty"`
	Clock         string  `yaml:"clock,omitempty" json:"clock,omitempty"` // time, date, datetime or none
	Battery       bool    `yaml:"battery,omitempty" json:"battery,omitempty"`
	// The old free part list and zones. They are rejected with a hint.
	Parts  []StatusBarPart `yaml:"parts,omitempty" json:"parts,omitempty"`
	Left   []StatusBarPart `yaml:"left,omitempty" json:"left,omitempty"`
	Center []StatusBarPart `yaml:"center,omitempty" json:"center,omitempty"`
	Right  []StatusBarPart `yaml:"right,omitempty" json:"right,omitempty"`
}

// ShowsPageIndicator reports whether the title carries the page indicator. An
// absent key shows it.
func (h *StatusBar) ShowsPageIndicator() bool {
	return h != nil && (h.PageIndicator == nil || *h.PageIndicator)
}

// ShowStatusBar is a page's switch for the display type's status bar. A page
// writes status_bar: false to hide it; an absent key shows it.
type ShowStatusBar bool

// UnmarshalYAML reads false or true and hints at the old page object.
func (s *ShowStatusBar) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.MappingNode {
		return fmt.Errorf("status bar content belongs to the display type; use status_bar: false to hide it (ADR 0195)")
	}
	var v bool
	if err := n.Decode(&v); err != nil {
		return fmt.Errorf("status_bar: %w", err)
	}
	*s = ShowStatusBar(v)
	return nil
}

// UnmarshalJSON reads the boolean from the editor API.
func (s *ShowStatusBar) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '{' {
		return fmt.Errorf("status bar content belongs to the display type; use status_bar: false to hide it (ADR 0195)")
	}
	var v bool
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("status_bar: %w", err)
	}
	*s = ShowStatusBar(v)
	return nil
}

// StatusBarPart is one widget of the rendered bar. StatusBar.Widgets builds
// the fixed row; the order is the visual order and a part either has a fixed
// Width in base pixels or fills the space that the fixed parts leave
// (ADR 0168). The width follows the display's text_scale (ADR 0208).
type StatusBarPart struct {
	Widget string         `yaml:"widget" json:"widget"`
	Args   map[string]any `yaml:"args,omitempty" json:"args,omitempty"`
	Width  float64        `yaml:"width,omitempty" json:"width,omitempty"`
	Fill   bool           `yaml:"fill,omitempty" json:"fill,omitempty"`
	// Weight is the old relative width. It is rejected with a hint.
	Weight int `yaml:"weight" json:"-"`
}

// DefaultStatusBarBasePx is the height of a status bar without a height key,
// in base pixels. The rendered height is this value times the display's
// text_scale (ADR 0208).
const DefaultStatusBarBasePx = 24.0

// maxStatusBarBasePx keeps the bar from taking a whole display before Fits
// sees the real panel.
const maxStatusBarBasePx = 144.0

// ShowStatusBar reports whether the page shows its display type's status bar.
func (t *Template) ShowStatusBar() bool {
	return t.StatusBar == nil || bool(*t.StatusBar)
}

// Validate checks the status bar of a display type and fills its defaults.
func (h *StatusBar) Validate() error {
	if h == nil {
		return nil
	}
	if len(h.Parts) > 0 || h.Left != nil || h.Center != nil || h.Right != nil {
		return fmt.Errorf("the status bar is fixed: set height, temperature, humidity, clock and battery (ADR 0195)")
	}
	if h.Clock == "" {
		h.Clock = "time"
	}
	// An explicit true is the default; nil keeps the file short.
	if h.PageIndicator != nil && *h.PageIndicator {
		h.PageIndicator = nil
	}
	switch h.Clock {
	case "time", "date", "datetime", "none":
	default:
		return fmt.Errorf(`status_bar clock: expected "time", "date", "datetime" or "none", got %q`, h.Clock)
	}
	if h.Height == 0 {
		h.Height = DefaultStatusBarBasePx
	}
	if h.Height < 1 || h.Height > maxStatusBarBasePx {
		return fmt.Errorf("status_bar height %g: expected base pixels between 1 and %g; the bar follows text_scale", h.Height, maxStatusBarBasePx)
	}
	return nil
}

// Widgets is the fixed row of the bar. One internal widget draws the whole
// chrome: title, readings, clock and battery (ADR 0168).
func (h *StatusBar) Widgets() []StatusBarPart {
	if h == nil {
		return nil
	}
	clock := h.Clock
	if clock == "" {
		clock = "time"
	}
	return []StatusBarPart{{
		Widget: "paperboy/status-bar",
		Fill:   true,
		Args: map[string]any{
			"page_indicator": h.ShowsPageIndicator(),
			"temperature":    h.Temperature,
			"humidity":       h.Humidity,
			"clock":          clock,
			"battery":        h.Battery,
		},
	}}
}

// Plugin and widget name of the status bar part.
func (p StatusBarPart) Plugin() string { pn, _, _ := strings.Cut(p.Widget, "/"); return pn }

// Name is the widget name without the plugin.
func (p StatusBarPart) Name() string { _, w, _ := strings.Cut(p.Widget, "/"); return w }

// Plugin and widget name of the cell.
func (c Cell) Plugin() string { p, _, _ := strings.Cut(c.Widget, "/"); return p }

// Name is the widget name without the plugin.
func (c Cell) Name() string { _, w, _ := strings.Cut(c.Widget, "/"); return w }

// removedKey decodes any value and remembers that the key was present, so a
// removed page key fails with a hint instead of an unknown-field error.
type removedKey struct{}

// UnmarshalYAML accepts any value for the removed key.
func (*removedKey) UnmarshalYAML(*yaml.Node) error { return nil }

// UnmarshalJSON accepts any value for the removed key in the editor API.
func (*removedKey) UnmarshalJSON([]byte) error { return nil }

// Flow marks a signed number as a direction (issue #399): "arrow" draws < for
// a value that leaves the entity and > for one that enters it, while the map
// form names the words out (positive) and in (negative).
type Flow struct {
	Arrow bool   `json:"-"`
	Out   string `json:"out,omitempty"`
	In    string `json:"in,omitempty"`
}

// FlowArrow is the scalar form of a flow: < or >.
const FlowArrow = "arrow"

// UnmarshalYAML reads either `flow: arrow` or `flow: {out: …, in: …}`.
func (f *Flow) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Value != FlowArrow {
			return fmt.Errorf("flow %q: expected arrow or out and in", n.Value)
		}
		*f = Flow{Arrow: true}
		return nil
	case yaml.MappingNode:
		words := map[string]string{}
		for i := 0; i < len(n.Content); i += 2 {
			key, value := n.Content[i].Value, n.Content[i+1]
			if value.Kind != yaml.ScalarNode {
				return fmt.Errorf("flow.%s: expected a word", key)
			}
			switch key {
			case "out", "in":
				words[key] = value.Value
			default:
				return fmt.Errorf("flow: unknown key %q: expected out and in", key)
			}
		}
		if words["out"] == "" || words["in"] == "" {
			return fmt.Errorf("flow: out and in are required")
		}
		*f = Flow{Out: words["out"], In: words["in"]}
		return nil
	}
	return fmt.Errorf("flow: expected arrow or out and in")
}

// MarshalJSON keeps the two forms of the file in the editor API.
func (f Flow) MarshalJSON() ([]byte, error) {
	if f.Arrow {
		return []byte(`"` + FlowArrow + `"`), nil
	}
	if f.Out == "" || f.In == "" {
		return nil, fmt.Errorf("flow: out and in are required")
	}
	return json.Marshal(map[string]string{"out": f.Out, "in": f.In})
}

// UnmarshalJSON reads either "arrow" or {"out": …, "in": …}.
func (f *Flow) UnmarshalJSON(data []byte) error {
	var word string
	if err := json.Unmarshal(data, &word); err == nil {
		if word != FlowArrow {
			return fmt.Errorf("flow %q: expected arrow or out and in", word)
		}
		*f = Flow{Arrow: true}
		return nil
	}
	var words struct {
		Out string `json:"out"`
		In  string `json:"in"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&words); err != nil {
		return fmt.Errorf("flow: %w", err)
	}
	if words.Out == "" || words.In == "" {
		return fmt.Errorf("flow: out and in are required")
	}
	*f = Flow{Out: words.Out, In: words.In}
	return nil
}

// Alignments of a text cell (ADR 0111).
const (
	AlignLeft    = "left"
	AlignRight   = "right"
	AlignDecimal = "decimal"
)

// Overflow policies of a text cell (ADR 0118).
const (
	OverflowStrip  = "strip"
	OverflowWrap   = "wrap"
	OverflowScroll = "scroll"
)

// UnitNone hides the unit of a text cell (ADR 0122).
const UnitNone = "none"

// ScaleAuto lets Paperboy choose the step of a value's unit progression
// (ADR 0122). An empty scale means the same.
const ScaleAuto = "auto"

// Plugin and value name of a value cell.
func (c Cell) ValuePlugin() string { p, _, _ := strings.Cut(c.Value, "/"); return p }

// ValueKey is the value name without the plugin.
func (c Cell) ValueKey() string { _, k, _ := strings.Cut(c.Value, "/"); return k }

const maxGrid = 80

// Parse reads a page file and validates it.
func Parse(r io.Reader) (*Template, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var t Template
	if err := strictyaml.Decode(raw, &t); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("empty template")
		}
		return nil, err
	}
	t.noticesSet = yamlHasKey(raw, "notices")
	t.legacyGridSet = yamlHasKey(raw, "grid")
	t.actionsSet = yamlHasKey(raw, "actions")
	if err := variantReservedKeysError(raw); err != nil {
		return nil, err
	}
	if err := legacyLayoutError(raw); err != nil {
		return nil, err
	}
	if err := t.validate(); err != nil {
		return nil, err
	}
	return &t, nil
}

// variantReservedKeysError catches title, kind and variants inside a variant,
// also when the value is empty (ADR 0264).
func variantReservedKeysError(data []byte) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil
	}
	var variants *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "variants" {
			variants = root.Content[i+1]
			break
		}
	}
	if variants == nil || variants.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(variants.Content); i += 2 {
		name, body := variants.Content[i].Value, variants.Content[i+1]
		if body.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(body.Content); j += 2 {
			switch key := body.Content[j].Value; key {
			case "title", "kind", "variants":
				return fmt.Errorf("variants.%s: %s belongs to the page, not to a variant (ADR 0264)", name, key)
			}
		}
	}
	return nil
}

// legacyLayoutError catches removed layout keys with an empty value too. A
// key without a value decodes to nil, so the typed fields alone miss it.
func legacyLayoutError(data []byte) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil
	}
	var layout *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "layout" {
			layout = root.Content[i+1]
			break
		}
	}
	if layout == nil {
		return nil
	}
	var walk func(*yaml.Node, string) error
	walk = func(node *yaml.Node, where string) error {
		if node == nil {
			return nil
		}
		if node.Kind == yaml.AliasNode {
			node = node.Alias
		}
		if node.Kind != yaml.MappingNode {
			return nil
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, value := node.Content[i].Value, node.Content[i+1]
			switch key {
			case "action":
				return fmt.Errorf("%s: action was removed: widget actions are gone (ADR 0224); remove it", where)
			case "ratio", "first", "second":
				return fmt.Errorf("%s: ratio, first and second were replaced by children and weight (ADR 0262)", where)
			case "args":
				continue
			case "children":
				if value.Kind == yaml.SequenceNode {
					for j, child := range value.Content {
						if err := walk(child, fmt.Sprintf("%s.children[%d]", where, j)); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	}
	return walk(layout, "layout")
}

// yamlHasKey reports whether the top-level mapping carries key, also when its
// value is empty. A removed key must fail with a hint in that case too.
func yamlHasKey(data []byte, key string) bool {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil || len(root.Content) == 0 {
		return false
	}
	top := root.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value == key {
			return true
		}
	}
	return false
}

// Kinds of pages and displays.
const (
	KindImage = "image"
	KindText  = "text"
)

// PagePath is the file of a page: pages/<name>.yaml (ADR 0110).
func PagePath(dir, name string) (string, error) {
	if !ValidName(name) {
		return "", fmt.Errorf("%w: invalid page name %q", ErrNotFound, name)
	}
	return filepath.Join(dir, name+".yaml"), nil
}

// ValidName reports whether s can be used as a page, display, plugin or
// widget name.
func ValidName(s string) bool { return ident.Valid(s) }

func (t *Template) validate() error {
	if len(t.Actions) > 0 || t.actionsSet {
		return fmt.Errorf("actions was removed: widget actions are gone (ADR 0224); remove it")
	}
	switch t.Kind {
	case "":
		return fmt.Errorf("kind is required: image or text")
	case KindImage, KindText:
	default:
		return fmt.Errorf("kind %q: expected image or text", t.Kind)
	}
	if t.Notices != nil || t.noticesSet {
		return fmt.Errorf("notices was removed: stale widgets always show their mark (ADR 0195); remove it")
	}
	for _, old := range []struct {
		key   string
		value *ShowStatusBar
	}{{"header", t.LegacyHeader}, {"status_line", t.LegacyStatusLine}} {
		if old.value == nil {
			continue
		}
		if t.StatusBar != nil {
			return fmt.Errorf("use status_bar, not %s (ADR 0195)", old.key)
		}
		t.StatusBar = old.value
	}
	t.LegacyHeader, t.LegacyStatusLine = nil, nil
	var err error
	if t.Kind == KindText {
		if t.StatusBar != nil {
			return fmt.Errorf("status_bar is for image pages (kind: image)")
		}
		err = t.validateText()
	} else {
		err = t.validateLayout()
	}
	if err != nil {
		return err
	}
	return t.validateVariants()
}

// validateVariants checks every display type's variant against the page kind
// (ADR 0264). A variant carries neither title nor kind.
func (t *Template) validateVariants() error {
	keys := make([]string, 0, len(t.Variants))
	for display := range t.Variants {
		keys = append(keys, display)
	}
	sort.Strings(keys)
	for _, display := range keys {
		if !ValidName(display) {
			return fmt.Errorf("variants: display type %q: only a-z, 0-9 and -", display)
		}
		v := t.Variants[display]
		if v == nil {
			return fmt.Errorf("variants.%s: missing", display)
		}
		where := "variants." + display
		if v.Title != nil {
			return fmt.Errorf("%s: title belongs to the page, not to a variant (ADR 0264)", where)
		}
		if v.Kind != nil {
			return fmt.Errorf("%s: kind belongs to the page, not to a variant (ADR 0264)", where)
		}
		if v.Variants != nil {
			return fmt.Errorf("%s: variants belongs to the page, not to a variant (ADR 0264)", where)
		}
		if v.LegacyGrid != nil {
			if t.Kind == KindText {
				return fmt.Errorf("%s: a text page has no grid: the character grid is the display's; use cells (ADR 0118)", where)
			}
			return fmt.Errorf("%s: grid was removed: image pages use layout with splits (ADR 0261); run paperboy migrate -instance <dir>", where)
		}
		if t.Kind == KindText {
			if v.StatusBar != nil {
				return fmt.Errorf("%s: status_bar is for image pages (kind: image)", where)
			}
			if v.Layout != nil {
				return fmt.Errorf("%s: layout is for image pages (kind: image); a text page uses cells", where)
			}
			if err := validateTextCells(&v.Cells, &v.Overflow, where); err != nil {
				return err
			}
			continue
		}
		if v.Overflow != "" {
			return fmt.Errorf("%s: overflow is for text pages (kind: text); ePaper cannot animate", where)
		}
		if len(v.Cells) > 0 {
			return fmt.Errorf("%s: image pages use layout instead of cells (ADR 0261)", where)
		}
		if v.Layout == nil {
			return fmt.Errorf("%s: layout missing", where)
		}
		if err := validateLayoutNode(v.Layout, where+".layout", 0); err != nil {
			return err
		}
	}
	return nil
}

// Resolve returns the effective page for a display type: its variant when the
// page names one, otherwise the page itself (ADR 0264). The title and kind
// stay those of the page.
func (t *Template) Resolve(display string) *Template {
	v, ok := t.Variants[display]
	if !ok || v == nil {
		return t
	}
	return &Template{Title: t.Title, Kind: t.Kind, Style: v.Style, StatusBar: v.StatusBar, Overflow: v.Overflow, Layout: v.Layout, Cells: v.Cells}
}

// maxLayoutDepth bounds a split tree, so a malformed nested file cannot recurse
// without end.
const maxLayoutDepth = 64

// validateLayout checks the split tree of an image page (ADR 0261).
func (t *Template) validateLayout() error {
	if t.Overflow != "" {
		return fmt.Errorf("overflow is for text pages (kind: text); ePaper cannot animate")
	}
	if t.LegacyGrid != nil || t.legacyGridSet {
		return fmt.Errorf("grid was removed: image pages use layout with splits (ADR 0261); run paperboy migrate -instance <dir>")
	}
	if len(t.Cells) > 0 {
		return fmt.Errorf("image pages use layout instead of cells (ADR 0261)")
	}
	if t.Layout == nil {
		return fmt.Errorf("layout missing")
	}
	return validateLayoutNode(t.Layout, "layout", 0)
}

func validateLayoutNode(n *LayoutNode, where string, depth int) error {
	if n == nil {
		return fmt.Errorf("%s: missing", where)
	}
	if depth > maxLayoutDepth {
		return fmt.Errorf("%s: split tree is deeper than %d levels", where, maxLayoutDepth)
	}
	if n.Action != nil {
		return fmt.Errorf("%s: action was removed: widget actions are gone (ADR 0224); remove it", where)
	}
	if n.LegacyRatio != nil || n.LegacyFirst != nil || n.LegacySecond != nil {
		return fmt.Errorf("%s: ratio, first and second were replaced by children and weight (ADR 0262)", where)
	}
	if depth == 0 && (n.Weight != nil || n.Size != nil || n.Aspect != nil) {
		return fmt.Errorf("%s: weight, size and aspect belong to a child of a split; remove them from the root", where)
	}
	if n.Weight != nil && *n.Weight < 1 {
		return fmt.Errorf("%s: weight %s: expected a positive number with at most two decimals", where, n.Weight.String())
	}
	if n.Size != nil && n.Aspect != nil {
		return fmt.Errorf("%s: carry either size or aspect, not both", where)
	}
	if n.Size != nil && n.Aspect == nil && (math.IsNaN(*n.Size) || math.IsInf(*n.Size, 0) || *n.Size <= 0 || *n.Size > 1000000) {
		return fmt.Errorf("%s: size %g: expected a positive number of base pixels", where, *n.Size)
	}
	if n.Aspect != nil && (math.IsNaN(*n.Aspect) || math.IsInf(*n.Aspect, 0) || *n.Aspect <= 0 || *n.Aspect > 1000) {
		return fmt.Errorf("%s: aspect %g: expected a positive ratio (width / height)", where, *n.Aspect)
	}
	if n.Weight != nil && (n.Size != nil || n.Aspect != nil) {
		return fmt.Errorf("%s: weight is for a filling child; remove it with size or aspect", where)
	}
	switch {
	case n.Split != "" && n.Widget != "":
		return fmt.Errorf("%s: carry either split or widget, not both", where)
	case n.Split == "" && n.Widget == "":
		return fmt.Errorf("%s: split or widget is required", where)
	case n.Widget != "":
		if len(n.Children) > 0 {
			return fmt.Errorf("%s: a widget leaf cannot carry children", where)
		}
		plugin, widget, ok := strings.Cut(n.Widget, "/")
		if !ok || !ValidName(plugin) || !ValidName(widget) {
			return fmt.Errorf("%s: widget %q: expected plugin/widget with a-z, 0-9 and -", where, n.Widget)
		}
		return nil
	}
	if n.Split != SplitRow && n.Split != SplitColumn {
		return fmt.Errorf("%s: split %q: expected row or column", where, n.Split)
	}
	if len(n.Args) > 0 {
		return fmt.Errorf("%s: args is for widget leaves", where)
	}
	if len(n.Children) < 2 {
		return fmt.Errorf("%s: children: expected at least two children", where)
	}
	for i, child := range n.Children {
		if err := validateLayoutNode(child, fmt.Sprintf("%s.children[%d]", where, i), depth+1); err != nil {
			return err
		}
	}
	return nil
}

// AllCells lists the widget and text cells a page carries. An image page
// returns its layout leaves in drawing order; a text page returns its boxes.
// Variants are included in display type order, so references and demand see
// every file of the page (ADR 0264).
func (t *Template) AllCells() []Cell {
	out := []Cell{}
	appendImage := func(layout *LayoutNode) {
		var walk func(*LayoutNode)
		walk = func(n *LayoutNode) {
			if n == nil {
				return
			}
			if n.Widget != "" {
				out = append(out, Cell{Widget: n.Widget, Args: n.Args})
				return
			}
			for _, child := range n.Children {
				walk(child)
			}
		}
		walk(layout)
	}
	if t.Kind == KindText {
		out = append(out, t.Cells...)
	} else {
		appendImage(t.Layout)
	}
	keys := make([]string, 0, len(t.Variants))
	for display := range t.Variants {
		keys = append(keys, display)
	}
	sort.Strings(keys)
	for _, display := range keys {
		v := t.Variants[display]
		if v == nil {
			continue
		}
		if t.Kind == KindText {
			out = append(out, v.Cells...)
		} else {
			appendImage(v.Layout)
		}
	}
	return out
}

// Limits of a text page: the character grid of a display type (ADR 0044).
const (
	maxTextColumns = 80
	maxTextRows    = 24
	// MaxTextResponseBytes bounds the serialized text answer of a text display,
	// including the full text of scrolling boxes. The firmware reads the sync
	// or poll answer into a 16 KiB buffer; see docs/design/03-devices.md.
	MaxTextResponseBytes = 12 * 1024
)

// validateText checks the boxes of a text page. It does not know the display
// type, so it uses the largest character grid; Fits checks the real one.
func (t *Template) validateText() error {
	if t.Layout != nil {
		return fmt.Errorf("layout is for image pages (kind: image); a text page uses cells")
	}
	if t.LegacyGrid != nil || t.legacyGridSet {
		return fmt.Errorf("a text page has no grid: the character grid is the display's; use cells (ADR 0118)")
	}
	return validateTextCells(&t.Cells, &t.Overflow, "")
}

// validateTextCells validates the boxes of a text page or of one text variant.
// scope prefixes error messages, e.g. "variants.lcd". It fills the default
// overflow and alignment into the cells, like validateText did before variants.
func validateTextCells(cells *[]Cell, overflow *string, scope string) error {
	prefix := ""
	if scope != "" {
		prefix = scope + ": "
	}
	switch *overflow {
	case "":
		*overflow = OverflowStrip
	case OverflowStrip, OverflowWrap, OverflowScroll:
	default:
		return fmt.Errorf("%soverflow %q: expected strip, wrap or scroll", prefix, *overflow)
	}
	if len(*cells) == 0 {
		if scope != "" {
			return fmt.Errorf("%s: cells missing", scope)
		}
		return fmt.Errorf("cells missing")
	}
	taken := make([]int, maxTextColumns*maxTextRows)
	for i := range *cells {
		c := &(*cells)[i]
		if c.Span == [2]int{} {
			c.Span = [2]int{1, 1}
		}
		where := fmt.Sprintf("cell %d", i+1)
		if scope != "" {
			where = scope + ": " + where
		}
		if c.Widget != "" {
			return fmt.Errorf("%s: widget is for image pages (kind: image)", where)
		}
		if c.Action != nil {
			return fmt.Errorf("%s: action was removed: widget actions are gone (ADR 0224); remove it", where)
		}
		if c.Scroll {
			return fmt.Errorf("%s: use overflow: scroll instead of scroll (ADR 0118)", where)
		}
		if c.At[0] < 0 || c.At[1] < 0 || c.Span[0] < 1 || c.Span[1] < 1 ||
			c.At[0]+c.Span[0] > maxTextColumns || c.At[1]+c.Span[1] > maxTextRows {
			return fmt.Errorf("%s: at %v span %v leaves the %dx%d character grid", where, c.At, c.Span, maxTextColumns, maxTextRows)
		}
		if (c.Text == "") == (c.Value == "") {
			return fmt.Errorf("%s: exactly one of text and value is required", where)
		}
		if len(c.Text) > MaxTextResponseBytes {
			return fmt.Errorf("%s: literal text is %d bytes; the maximum is %d bytes", where, len(c.Text), MaxTextResponseBytes)
		}
		if c.Value != "" {
			plugin, key, ok := strings.Cut(c.Value, "/")
			if !ok || !ValidName(plugin) || !ValidName(key) {
				return fmt.Errorf("%s: value %q: expected plugin/value with a-z, 0-9 and -", where, c.Value)
			}
		} else if c.Label != "" || len(c.Labels) > 0 || c.Unit != "" || c.Scale != "" || c.Flow != nil || len(c.Args) > 0 {
			return fmt.Errorf("%s: a literal text cell has no label, labels, unit, scale, flow or args", where)
		}
		switch c.Align {
		case "":
			c.Align = AlignLeft
		case AlignLeft, AlignRight, AlignDecimal:
		default:
			return fmt.Errorf("%s: align %q: expected left, right or decimal", where, c.Align)
		}
		switch c.Overflow {
		case "":
			c.Overflow = *overflow
		case OverflowStrip, OverflowWrap, OverflowScroll:
		default:
			return fmt.Errorf("%s: overflow %q: expected strip, wrap or scroll", where, c.Overflow)
		}
		for y := c.At[1]; y < c.At[1]+c.Span[1]; y++ {
			for x := c.At[0]; x < c.At[0]+c.Span[0]; x++ {
				if other := taken[y*maxTextColumns+x]; other != 0 {
					return fmt.Errorf("%s overlaps cell %d at [%d, %d]", where, other, x, y)
				}
				taken[y*maxTextColumns+x] = i + 1
			}
		}
	}
	return nil
}

// Fits reports why the page cannot be shown on a display: a text page on an
// image display or the other way round, or a text box outside the character
// grid. nil means it fits.
func (t *Template) Fits(d Display) error {
	switch {
	case d.Text && t.Kind != KindText:
		return fmt.Errorf("page is for image displays (kind: %s)", t.Kind)
	case !d.Text && t.Kind == KindText:
		return fmt.Errorf("page is for text displays (kind: text)")
	case !d.Text:
		if h := t.statusBarHeight(d); h >= d.Height {
			return fmt.Errorf("status bar of %d px leaves no room on a %d px display", h, d.Height)
		}
		if parts := t.statusBarParts(d); len(parts) > 0 {
			fixed, fills := 0, 0
			for _, p := range parts {
				if p.Fill {
					fills++
					continue
				}
				fixed += max(int(math.Round(p.Width*d.textScale())), 1)
			}
			if fixed > d.Width || (fills > 0 && fixed >= d.Width) {
				return fmt.Errorf("status bar parts need %d px, display is %d px wide; turn a part off", fixed, d.Width)
			}
		}
	case d.Text:
		if len(t.Cells) > d.Width*d.Height {
			return fmt.Errorf("%d cells do not fit the text display", len(t.Cells))
		}
		taken := make([]int, d.Width*d.Height)
		for i, c := range t.Cells {
			if c.At[0] < 0 || c.At[1] < 0 || c.Span[0] < 1 || c.Span[1] < 1 ||
				c.At[0]+c.Span[0] > d.Width || c.At[1]+c.Span[1] > d.Height {
				return fmt.Errorf("cell %d: at %v span %v leaves the %dx%d character grid", i+1, c.At, c.Span, d.Width, d.Height)
			}
			for y := c.At[1]; y < c.At[1]+c.Span[1]; y++ {
				for x := c.At[0]; x < c.At[0]+c.Span[0]; x++ {
					if other := taken[y*d.Width+x]; other != 0 {
						return fmt.Errorf("cell %d overlaps cell %d at [%d, %d]", i+1, other, x, y)
					}
					taken[y*d.Width+x] = i + 1
				}
			}
		}
	}
	return nil
}
