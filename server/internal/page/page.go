// Package page parses page templates and composes them from widgets
// (ADR 0049) and plugin values (ADR 0111).
//
// An image page is a grid of cells. Every cell shows one widget of a plugin,
// e.g. "calendar/agenda". The grid divides the pixels; Paperboy asks the
// plugins for every widget in exactly the size of its cell and pastes the
// results; it never scales them.
//
// A text page is a layout of rows of values. Every cell names a value a plugin
// declares, and Paperboy formats it, aligns it and maps it to the character
// set of the display.
package page

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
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
	// Variants maps a display type to the label of the file that serves it:
	// "sticky: hochkant" means pages/<name>.hochkant.yaml (ADR 0110). Only a
	// page file carries variants; a variant carries the layout.
	Variants map[string]string `yaml:"variants" json:"variants,omitempty"`
	Grid     [2]int            `yaml:"grid" json:"grid"`   // columns, rows; image pages only
	Style    Style             `yaml:"style" json:"style"` // look passed to every widget
	// StatusBar is the page's switch for the display type's status bar:
	// false hides it. The content belongs to the display type, the device
	// chooses whether the bar sits above or below the grid (ADR 0195).
	StatusBar *ShowStatusBar `yaml:"status_bar" json:"status_bar,omitempty"`
	// LegacyHeader and LegacyStatusLine keep the old keys readable
	// (ADR 0195). They are normalized into StatusBar and never written.
	LegacyHeader     *ShowStatusBar `yaml:"header,omitempty" json:"-"`
	LegacyStatusLine *ShowStatusBar `yaml:"status_line,omitempty" json:"-"`
	// Notices exists only to reject the removed key with a hint. noticesSet
	// also catches a key without a value, which decodes as nil.
	Notices    any `yaml:"notices,omitempty" json:"-"`
	noticesSet bool
	// Overflow is the default of a text page: strip, wrap or scroll. A cell
	// may override it (ADR 0118).
	Overflow string `yaml:"overflow" json:"overflow,omitempty"`
	// Cells are boxes of an image page in grid cells, or boxes of a text page
	// in character columns and rows (ADR 0111, 0117).
	Cells []Cell `yaml:"cells" json:"cells,omitempty"`
	// Actions belong to the plan, not to a page. The field only exists to
	// reject the key with a hint instead of "field not found".
	Actions []any `yaml:"actions" json:"-"`
}

// Style is the page's look in points (1/72 inch, ADR 0050); Paperboy
// converts it with the display's PPI. Text displays ignore it. An unset field
// follows the display's text_scale (ADR 0202); the point values stay for
// compatibility.
type Style struct {
	Padding  *float64 `yaml:"padding" json:"padding,omitempty"`     // inner margin of a widget, pt; deprecated, default from text_scale
	Rule     float64  `yaml:"rule" json:"rule,omitempty"`           // separator width a widget draws, pt; deprecated, default from text_scale
	TextSize float64  `yaml:"text_size" json:"text_size,omitempty"` // base text height, pt; deprecated, default 16 × text_scale
	Divider  Divider  `yaml:"divider" json:"divider,omitzero"`      // true draws derived lines between cells; a number is a width in pt
}

// Divider is the page's line between cells (ADR 0202). True draws the width
// that follows the text scale; a positive Pt is the old width in points.
type Divider struct {
	On bool    `yaml:"on,omitempty" json:"on,omitempty"`
	Pt float64 `yaml:"pt,omitempty" json:"pt,omitempty"`
}

// IsZero keeps a divider without lines out of the editor API JSON.
func (d Divider) IsZero() bool { return !d.On && d.Pt == 0 }

// Enabled reports whether the page asks for lines between its cells.
func (d Divider) Enabled() bool { return d.On || d.Pt > 0 }

// UnmarshalYAML reads true or false and a width in points; the boolean
// derives the width from the text scale.
func (d *Divider) UnmarshalYAML(n *yaml.Node) error {
	if n.Tag == "!!bool" {
		var on bool
		if err := n.Decode(&on); err != nil {
			return fmt.Errorf("divider: %w", err)
		}
		*d = Divider{On: on}
		return nil
	}
	var pt float64
	if err := n.Decode(&pt); err != nil {
		return fmt.Errorf("divider: expected true or a width in points")
	}
	if pt < 0 {
		return fmt.Errorf("divider must not be negative")
	}
	*d = Divider{Pt: pt}
	return nil
}

// MarshalYAML writes the boolean or the width, so a parsed page reads back
// the same way.
func (d Divider) MarshalYAML() (any, error) {
	if d.On {
		return true, nil
	}
	return d.Pt, nil
}

// UnmarshalJSON reads the boolean or the width from the editor API.
func (d *Divider) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true":
		*d = Divider{On: true}
		return nil
	case "false":
		*d = Divider{}
		return nil
	}
	var pt float64
	if err := json.Unmarshal(data, &pt); err != nil {
		return fmt.Errorf("divider: expected true or a width in points")
	}
	if pt < 0 {
		return fmt.Errorf("divider must not be negative")
	}
	*d = Divider{Pt: pt}
	return nil
}

// MarshalJSON writes the boolean or the width.
func (d Divider) MarshalJSON() ([]byte, error) {
	if d.On {
		return []byte("true"), nil
	}
	return json.Marshal(d.Pt)
}

// Cell places one widget on an image page or one box of text on a text page.
type Cell struct {
	At     [2]int `yaml:"at" json:"at"`     // column, row of the top-left cell
	Span   [2]int `yaml:"span" json:"span"` // columns, rows; default 1x1
	Widget string `yaml:"widget,omitempty" json:"widget,omitempty"`
	// Args are the arguments of the widget or of the value of a text cell
	// (ADR 0055, 0120).
	Args map[string]any `yaml:"args,omitempty" json:"args,omitempty"`
	// Action names one action of the cell's plugin and carries the arguments
	// of that action. The widget's args and the action's args are separate
	// (ADR 0164).
	Action *Action `yaml:"action,omitempty" json:"action,omitempty"`
	Style  *Style  `yaml:"style,omitempty" json:"style,omitempty"`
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
// chooses whether it sits above or below the grid (ADR 0195). Its height is in
// points like the page style; the grid divides only the remaining area. The
// line is fixed chrome: title, readings, clock and battery, each a switch.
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
// Width in points or fills the space that the fixed parts leave (ADR 0168).
type StatusBarPart struct {
	Widget string         `yaml:"widget" json:"widget"`
	Args   map[string]any `yaml:"args,omitempty" json:"args,omitempty"`
	Width  float64        `yaml:"width,omitempty" json:"width,omitempty"`
	Fill   bool           `yaml:"fill,omitempty" json:"fill,omitempty"`
	// Weight is the old relative width. It is rejected with a hint.
	Weight int `yaml:"weight" json:"-"`
}

// DefaultStatusBarPt is the height of a status bar without a height key.
const DefaultStatusBarPt = 24.0

// maxStatusBarPt keeps the bar from taking a whole display before Fits sees
// the real panel.
const maxStatusBarPt = 144.0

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
		h.Height = DefaultStatusBarPt
	}
	if h.Height < 1 || h.Height > maxStatusBarPt {
		return fmt.Errorf("status_bar height %g: expected points between 1 and %g", h.Height, maxStatusBarPt)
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

// Action names one action of the cell's plugin and the arguments of that
// action. The scalar form `action: mode` is a shorthand for a block without
// arguments; a block carries its own args and never inherits the widget's
// (ADR 0164). The plugin describes the title of the action and of its choices
// in the configured language.
type Action struct {
	Name string         `yaml:"name" json:"name"`
	Args map[string]any `yaml:"args,omitempty" json:"args,omitempty"`
}

// UnmarshalYAML reads `action: mode` or `action: {name: mode, args: {...}}`.
func (a *Action) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		var name string
		if err := n.Decode(&name); err != nil {
			return fmt.Errorf("action: %w", err)
		}
		*a = Action{Name: name}
		return nil
	case yaml.MappingNode:
		var out Action
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			key, value := n.Content[i].Value, n.Content[i+1]
			if seen[key] {
				return fmt.Errorf("action: duplicate key %q", key)
			}
			seen[key] = true
			switch key {
			case "name":
				if err := value.Decode(&out.Name); err != nil {
					return fmt.Errorf("action: name: %w", err)
				}
			case "args":
				if err := value.Decode(&out.Args); err != nil {
					return fmt.Errorf("action: args: %w", err)
				}
			default:
				return fmt.Errorf("action: unknown key %q (expected name and args)", key)
			}
		}
		*a = out
		if len(a.Args) == 0 {
			a.Args = nil
		}
		return nil
	default:
		return fmt.Errorf("action: expected a name or a block with name and args")
	}
}

// UnmarshalJSON reads the scalar and the block form from the editor API.
func (a *Action) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var name string
		if err := json.Unmarshal(data, &name); err != nil {
			return err
		}
		*a = Action{Name: name}
		return nil
	}
	type actionJSON Action
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var out actionJSON
	if err := dec.Decode(&out); err != nil {
		return fmt.Errorf("action: %w", err)
	}
	*a = Action(out)
	if len(a.Args) == 0 {
		a.Args = nil
	}
	return nil
}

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
func Parse(r io.Reader) (*Template, error) { return parse(r, false) }

// ParseVariant reads the file of a variant and validates it. A variant carries
// the layout, not the title and not the variants of its page (ADR 0110).
func ParseVariant(r io.Reader) (*Template, error) { return parse(r, true) }

func parse(r io.Reader, variant bool) (*Template, error) {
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
	if err := t.validate(); err != nil {
		return nil, err
	}
	if variant {
		if t.Title != "" {
			return nil, fmt.Errorf("title belongs to the page, not to its variant")
		}
		if len(t.Variants) > 0 {
			return nil, fmt.Errorf("a variant cannot carry variants")
		}
	}
	return &t, nil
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

// VariantPath is the file of a variant: pages/<name>.<label>.yaml.
func VariantPath(dir, name, label string) (string, error) {
	if !ValidName(name) || !ValidName(label) {
		return "", fmt.Errorf("%w: invalid variant %q of page %q", ErrNotFound, label, name)
	}
	return filepath.Join(dir, name+"."+label+".yaml"), nil
}

// LoadFor reads the file that serves a display type: the variant that the page
// names, else the page file itself. A page without a file for the type is
// ErrNotFound, and the message names the reason (ADR 0110).
func LoadFor(dir, name, display string) (*Template, error) {
	p, err := PagePath(dir, name)
	if err != nil {
		return nil, err
	}
	t, err := readTemplate(p, false)
	if err != nil {
		return nil, err
	}
	label, ok := t.Variants[display]
	if !ok {
		return t, nil
	}
	vp, err := VariantPath(dir, name, label)
	if err != nil {
		return nil, err
	}
	v, err := readTemplate(vp, true)
	if errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("%w: page %s names the variant %q for display type %q, but %s is missing",
			ErrNotFound, name, label, display, filepath.Base(vp))
	}
	if err != nil {
		return nil, err
	}
	v.Title = t.Title
	return v, nil
}

// readTemplate opens one page file and parses it as a page or as a variant.
func readTemplate(path string, variant bool) (*Template, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, path)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var t *Template
	if variant {
		t, err = ParseVariant(f)
	} else {
		t, err = Parse(f)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return t, nil
}

// ValidName reports whether s can be used as a page, display, plugin or
// widget name.
func ValidName(s string) bool { return ident.Valid(s) }

func (t *Template) validate() error {
	if len(t.Actions) > 0 {
		return fmt.Errorf("actions belong to a widget cell: set action on the cell with name and args (ADR 0164)")
	}
	switch t.Kind {
	case "":
		return fmt.Errorf("kind is required: image or text")
	case KindImage, KindText:
	default:
		return fmt.Errorf("kind %q: expected image or text", t.Kind)
	}
	for display, label := range t.Variants {
		if !ValidName(display) {
			return fmt.Errorf("variants: display type %q: only a-z, 0-9 and -", display)
		}
		if !ValidName(label) {
			return fmt.Errorf("variants: %s: label %q: only a-z, 0-9 and -", display, label)
		}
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
	if err := t.Style.validate(); err != nil {
		return fmt.Errorf("style: %w", err)
	}
	if t.Kind == KindText {
		if t.StatusBar != nil {
			return fmt.Errorf("status_bar is for image pages (kind: image)")
		}
		return t.validateText()
	}
	return t.validateGrid()
}

// validateGrid checks the layout of an image page: a grid of widget cells.
func (t *Template) validateGrid() error {
	if t.Overflow != "" {
		return fmt.Errorf("overflow is for text pages (kind: text); ePaper cannot animate")
	}
	cols, rows := t.Grid[0], t.Grid[1]
	if cols < 1 || rows < 1 || cols > maxGrid || rows > maxGrid {
		return fmt.Errorf("grid [%d, %d]: expected [columns, rows] between 1 and %d", cols, rows, maxGrid)
	}
	if len(t.Cells) == 0 {
		return fmt.Errorf("cells missing")
	}
	taken := make([]int, cols*rows) // 1-based cell index per grid square
	for i := range t.Cells {
		c := &t.Cells[i]
		if c.Span == [2]int{} {
			c.Span = [2]int{1, 1}
		}
		where := fmt.Sprintf("cell %d (%s)", i+1, c.Widget)
		if c.Scroll {
			return fmt.Errorf("%s: scroll is for text pages; ePaper cannot animate (ADR 0118)", where)
		}
		if c.Text != "" || c.Value != "" || c.Label != "" || len(c.Labels) > 0 || c.Unit != "" || c.Scale != "" || c.Flow != nil || c.Align != "" || c.Overflow != "" {
			return fmt.Errorf("%s: text, value, label, labels, unit, scale and flow are for text pages (kind: text); use widget", where)
		}
		if c.Action != nil {
			if c.Action.Name == "" {
				return fmt.Errorf("%s: action: name is required", where)
			}
			if !ValidName(c.Action.Name) {
				return fmt.Errorf("%s: action %q: only a-z, 0-9 and -", where, c.Action.Name)
			}
		}
		plugin, widget, ok := strings.Cut(c.Widget, "/")
		if !ok || !ValidName(plugin) || !ValidName(widget) {
			return fmt.Errorf("%s: widget %q: expected plugin/widget with a-z, 0-9 and -", where, c.Widget)
		}
		if c.At[0] < 0 || c.At[1] < 0 || c.Span[0] < 1 || c.Span[1] < 1 ||
			c.At[0]+c.Span[0] > cols || c.At[1]+c.Span[1] > rows {
			return fmt.Errorf("%s: at %v span %v leaves the %dx%d grid", where, c.At, c.Span, cols, rows)
		}
		if c.Style != nil {
			if err := c.Style.validate(); err != nil {
				return fmt.Errorf("%s: style: %w", where, err)
			}
		}
		for y := c.At[1]; y < c.At[1]+c.Span[1]; y++ {
			for x := c.At[0]; x < c.At[0]+c.Span[0]; x++ {
				if other := taken[y*cols+x]; other != 0 {
					return fmt.Errorf("%s overlaps cell %d at [%d, %d]", where, other, x, y)
				}
				taken[y*cols+x] = i + 1
			}
		}
	}
	return nil
}

// Limits of a text page: the character grid of a display type (ADR 0044).
const (
	maxTextColumns = 80
	maxTextRows    = 24
)

// validateText checks the boxes of a text page. It does not know the display
// type, so it uses the largest character grid; Fits checks the real one.
func (t *Template) validateText() error {
	if t.Grid != [2]int{} {
		return fmt.Errorf("a text page has no grid: the character grid is the display's; use cells (ADR 0118)")
	}
	switch t.Overflow {
	case "":
		t.Overflow = OverflowStrip
	case OverflowStrip, OverflowWrap, OverflowScroll:
	default:
		return fmt.Errorf("overflow %q: expected strip, wrap or scroll", t.Overflow)
	}
	if len(t.Cells) == 0 {
		return fmt.Errorf("cells missing")
	}
	taken := make([]int, maxTextColumns*maxTextRows)
	for i := range t.Cells {
		c := &t.Cells[i]
		if c.Span == [2]int{} {
			c.Span = [2]int{1, 1}
		}
		where := fmt.Sprintf("cell %d", i+1)
		if c.Widget != "" || c.Style != nil {
			return fmt.Errorf("%s: widget and style are for image pages (kind: image)", where)
		}
		if c.Action != nil {
			return fmt.Errorf("%s: action is for image pages (kind: image)", where)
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
			c.Overflow = t.Overflow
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
			ppi := d.PPI
			if ppi <= 0 {
				ppi = 72
			}
			fixed, fills := 0, 0
			for _, p := range parts {
				if p.Fill {
					fills++
					continue
				}
				fixed += max(int(math.Round(p.Width*ppi/72)), 1)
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

func (s *Style) validate() error {
	if s.Padding != nil && *s.Padding < 0 {
		return fmt.Errorf("padding must not be negative")
	}
	if s.Rule < 0 || s.Divider.Pt < 0 {
		return fmt.Errorf("rule and divider must not be negative")
	}
	if s.TextSize != 0 && s.TextSize < MinTextPt {
		return fmt.Errorf("text_size %g: text_size is in points since ADR 0050 (e.g. 16), not a fraction of the height", s.TextSize)
	}
	if s.TextSize > MaxTextPt {
		return fmt.Errorf("text_size %g: at most %g pt", s.TextSize, MaxTextPt)
	}
	return nil
}

// Limits of text_size in points.
const (
	MinTextPt = 4.0
	MaxTextPt = 144.0
)

// merged returns the page style with a cell's overrides applied.
func (s Style) merged(o *Style) Style {
	if o == nil {
		return s
	}
	if o.Padding != nil {
		s.Padding = o.Padding
	}
	if o.Rule != 0 {
		s.Rule = o.Rule
	}
	if o.TextSize != 0 {
		s.TextSize = o.TextSize
	}
	return s
}
