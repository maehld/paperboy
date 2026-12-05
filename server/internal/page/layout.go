package page

import (
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/strictyaml"
)

// LayoutTemplate owns the geometry of a layout page: the grid, the box style
// and named slots (ADR 0202). A page names slots instead of coordinates. A
// variant file serves one display type and carries its own slots.
type LayoutTemplate struct {
	Grid     [2]int                `yaml:"grid" json:"grid"`
	Style    Style                 `yaml:"style" json:"style"`
	Slots    map[string]LayoutSlot `yaml:"slots" json:"slots"`
	Variants map[string]string     `yaml:"variants,omitempty" json:"variants,omitempty"`
}

// LayoutSlot is one named rectangle of a layout template in grid cells.
type LayoutSlot struct {
	At   [2]int `yaml:"at" json:"at"`
	Span [2]int `yaml:"span" json:"span"`
}

// LayoutPath is the file of a layout: layouts/<name>.yaml.
func LayoutPath(dir, name string) (string, error) {
	if !ValidName(name) {
		return "", fmt.Errorf("%w: invalid layout name %q", ErrNotFound, name)
	}
	return filepath.Join(dir, name+".yaml"), nil
}

// LayoutVariantPath is the file of a layout variant: layouts/<name>.<label>.yaml.
func LayoutVariantPath(dir, name, label string) (string, error) {
	if !ValidName(name) || !ValidName(label) {
		return "", fmt.Errorf("%w: invalid layout variant %q of %q", ErrNotFound, label, name)
	}
	return filepath.Join(dir, name+"."+label+".yaml"), nil
}

// ParseLayout reads a layout template and validates it.
func ParseLayout(r io.Reader) (*LayoutTemplate, error) { return parseLayout(r, false) }

// ParseLayoutVariant reads a variant of a layout template. A variant carries
// no title and no variants of its own.
func ParseLayoutVariant(r io.Reader) (*LayoutTemplate, error) { return parseLayout(r, true) }

func parseLayout(r io.Reader, variant bool) (*LayoutTemplate, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var l LayoutTemplate
	if err := strictyaml.Decode(raw, &l); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("empty layout")
		}
		return nil, err
	}
	if variant && len(l.Variants) > 0 {
		return nil, fmt.Errorf("a layout variant cannot carry variants")
	}
	if err := l.validate(); err != nil {
		return nil, err
	}
	return &l, nil
}

// LoadLayoutFor reads the layout that serves a display type: the variant the
// base layout names, else the base file itself.
func LoadLayoutFor(dir, name, display string) (*LayoutTemplate, error) {
	path, err := LayoutPath(dir, name)
	if err != nil {
		return nil, err
	}
	base, err := readLayout(path, false)
	if err != nil {
		return nil, err
	}
	label, ok := base.Variants[display]
	if !ok {
		return base, nil
	}
	vp, err := LayoutVariantPath(dir, name, label)
	if err != nil {
		return nil, err
	}
	variant, err := readLayout(vp, true)
	if errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("%w: layout %s names the variant %q for display type %q, but %s is missing",
			ErrNotFound, name, label, display, filepath.Base(vp))
	}
	if err != nil {
		return nil, err
	}
	return mergeLayout(base, variant), nil
}

func readLayout(path string, variant bool) (*LayoutTemplate, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, path)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var l *LayoutTemplate
	if variant {
		l, err = ParseLayoutVariant(f)
	} else {
		l, err = ParseLayout(f)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return l, nil
}

// mergeLayout fills the parts a variant leaves open from the base layout.
func mergeLayout(base, variant *LayoutTemplate) *LayoutTemplate {
	out := *variant
	if out.Grid == [2]int{} {
		out.Grid = base.Grid
	}
	if len(out.Slots) == 0 {
		out.Slots = base.Slots
	}
	out.Style = mergeStyle(base.Style, variant.Style)
	out.Variants = nil
	return &out
}

func mergeStyle(base, over Style) Style {
	if over.Padding != nil {
		base.Padding = over.Padding
	}
	if over.Rule != 0 {
		base.Rule = over.Rule
	}
	if over.TextSize != 0 {
		base.TextSize = over.TextSize
	}
	if over.Divider != 0 {
		base.Divider = over.Divider
	}
	return base
}

func (l *LayoutTemplate) validate() error {
	cols, rows := l.Grid[0], l.Grid[1]
	if cols < 1 || rows < 1 || cols > maxGrid || rows > maxGrid {
		return fmt.Errorf("grid [%d, %d]: expected [columns, rows] between 1 and %d", cols, rows, maxGrid)
	}
	if len(l.Slots) == 0 {
		return fmt.Errorf("slots missing")
	}
	names := make([]string, 0, len(l.Slots))
	for name := range l.Slots {
		names = append(names, name)
	}
	sort.Strings(names)
	taken := make([]string, cols*rows)
	for _, name := range names {
		if !ValidName(name) {
			return fmt.Errorf("slot %q: only a-z, 0-9 and -", name)
		}
		s := l.Slots[name]
		if s.Span == [2]int{} {
			s.Span = [2]int{1, 1}
			l.Slots[name] = s
		}
		if s.At[0] < 0 || s.At[1] < 0 || s.Span[0] < 1 || s.Span[1] < 1 ||
			s.At[0]+s.Span[0] > cols || s.At[1]+s.Span[1] > rows {
			return fmt.Errorf("slot %s: at %v span %v leaves the %dx%d grid", name, s.At, s.Span, cols, rows)
		}
		for y := s.At[1]; y < s.At[1]+s.Span[1]; y++ {
			for x := s.At[0]; x < s.At[0]+s.Span[0]; x++ {
				if other := taken[y*cols+x]; other != "" {
					return fmt.Errorf("slot %s overlaps slot %s at [%d, %d]", name, other, x, y)
				}
				taken[y*cols+x] = name
			}
		}
	}
	for display, label := range l.Variants {
		if !ValidName(display) {
			return fmt.Errorf("variants: display type %q: only a-z, 0-9 and -", display)
		}
		if !ValidName(label) {
			return fmt.Errorf("variants: %s: label %q: only a-z, 0-9 and -", display, label)
		}
	}
	if err := l.Style.validate(); err != nil {
		return fmt.Errorf("style: %w", err)
	}
	return nil
}

// ResolveLayout places the cells of a layout page into the slots of l. A
// required cell without a slot is an error; an optional cell without one is
// skipped. The result is a normal page template with coordinates, so the rest
// of the render path does not know about layouts.
func (t *Template) ResolveLayout(l *LayoutTemplate) error {
	out := make([]Cell, 0, len(t.Cells))
	for _, c := range t.Cells {
		slot, ok := l.Slots[c.Slot]
		if !ok {
			if c.Optional {
				continue
			}
			return fmt.Errorf("required slot %q is missing from layout %q for this display type", c.Slot, t.Layout)
		}
		c.At, c.Span = slot.At, slot.Span
		out = append(out, c)
	}
	t.Grid = l.Grid
	t.Cells = out
	t.Style = l.Style
	t.resolved = true
	return nil
}

// Roles and policies of the layout context (ADR 0202).
const (
	RoleAuto   = "auto"
	RoleHero   = "hero"
	RoleList   = "list"
	RoleTiles  = "tiles"
	RoleChart  = "chart"
	RoleDetail = "detail"
	RoleArt    = "art"

	PolicyContent  = "content"
	PolicySize     = "size"
	PolicyBalanced = "balanced"

	LevelAuto = "auto"
)

// ValidRole reports whether r is a role of the layout context.
func ValidRole(r string) bool {
	switch r {
	case "", RoleAuto, RoleHero, RoleList, RoleTiles, RoleChart, RoleDetail, RoleArt:
		return true
	}
	return false
}

// ValidPolicy reports whether p is a policy of the layout context.
func ValidPolicy(p string) bool {
	switch p {
	case "", PolicyContent, PolicySize, PolicyBalanced:
		return true
	}
	return false
}

// validateLayoutPage checks a page that names a layout template. Coordinates
// and style belong to the template, not to the page.
func (t *Template) validateLayoutPage() error {
	if t.Grid != [2]int{} && !t.resolved {
		return fmt.Errorf("a page with layout %q has no grid: the layout template owns it", t.Layout)
	}
	if !t.resolved && (t.Style.Padding != nil || t.Style.Rule != 0 || t.Style.TextSize != 0 || t.Style.Divider != 0) {
		return fmt.Errorf("a page with layout %q has no style: the layout template owns padding and rule", t.Layout)
	}
	if len(t.Cells) == 0 {
		return fmt.Errorf("cells missing")
	}
	seen := map[string]bool{}
	for i := range t.Cells {
		c := &t.Cells[i]
		where := fmt.Sprintf("cell %d (%s)", i+1, c.Widget)
		if !t.resolved && (c.At != [2]int{} || c.Span != [2]int{}) {
			return fmt.Errorf("%s: at and span belong to the layout template; use slot", where)
		}
		if !ValidName(c.Slot) {
			return fmt.Errorf("%s: slot %q: expected a name with a-z, 0-9 and -", where, c.Slot)
		}
		if seen[c.Slot] {
			return fmt.Errorf("%s: slot %q is used twice", where, c.Slot)
		}
		seen[c.Slot] = true
		plugin, widget, ok := strings.Cut(c.Widget, "/")
		if !ok || !ValidName(plugin) || !ValidName(widget) {
			return fmt.Errorf("%s: widget %q: expected plugin/widget with a-z, 0-9 and -", where, c.Widget)
		}
		if !ValidRole(c.Role) {
			return fmt.Errorf("%s: role %q: expected hero, list, tiles, chart, detail, art or auto", where, c.Role)
		}
		if !ValidPolicy(c.Policy) {
			return fmt.Errorf("%s: policy %q: expected content, size or balanced", where, c.Policy)
		}
		if c.Level != "" && c.Level != LevelAuto && !ValidName(c.Level) {
			return fmt.Errorf("%s: level %q: expected a name with a-z, 0-9 and -", where, c.Level)
		}
		if c.Action != nil {
			if c.Action.Name == "" {
				return fmt.Errorf("%s: action: name is required", where)
			}
			if !ValidName(c.Action.Name) {
				return fmt.Errorf("%s: action %q: only a-z, 0-9 and -", where, c.Action.Name)
			}
		}
		if c.Style != nil {
			if err := c.Style.validate(); err != nil {
				return fmt.Errorf("%s: style: %w", where, err)
			}
		}
	}
	return nil
}

// CellLayout builds the layout context of one cell after its rectangle is
// known. It returns nil for a cell without a slot, so an old page sends no
// context.
func (t *Template) CellLayout(c Cell, rect image.Rectangle, d Display, info *plugin.WidgetInfo) *plugin.LayoutInfo {
	if c.Slot == "" {
		return nil
	}
	style := t.pluginStyle(c, d)
	units := plugin.SizeF{
		Width:  unitsOf(rect.Dx()-2*style.Padding, style.TextPx),
		Height: unitsOf(rect.Dy()-2*style.Padding, style.TextPx),
	}
	role, policy := RoleAuto, PolicyBalanced
	var levels []plugin.ContentLevel
	if info != nil {
		role, policy = c.Role, c.Policy
		if role == "" {
			role = info.DefaultRole
		}
		if policy == "" {
			policy = info.DefaultPolicy
		}
		if role == "" {
			role = RoleAuto
		}
		if policy == "" {
			policy = PolicyBalanced
		}
		levels = info.Levels
	}
	return &plugin.LayoutInfo{
		Slot:   c.Slot,
		Anchor: anchorOf(c.At, c.Span, t.Grid),
		Edges:  edgesOf(c.At, c.Span, t.Grid),
		Role:   role,
		Policy: policy,
		Level:  chooseLevel(levels, units, c.Level),
		Units:  units,
	}
}

// unitsOf rounds a pixel length to whole base-text cells. It is a budget, so
// a fraction of a cell does not count.
func unitsOf(px int, textPx float64) float64 {
	if px <= 0 || textPx <= 0 {
		return 0
	}
	return math.Round(float64(px) / textPx)
}

// chooseLevel returns the highest declared level that fits the units. A
// forced level wins when it fits; otherwise the highest fitting one wins. With
// no fitting level it returns the smallest declared one.
func chooseLevel(levels []plugin.ContentLevel, units plugin.SizeF, forced string) string {
	if len(levels) == 0 {
		if forced != "" {
			return forced
		}
		return LevelAuto
	}
	sorted := append([]plugin.ContentLevel(nil), levels...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a := sorted[i].MinUnits[0] * sorted[i].MinUnits[1]
		b := sorted[j].MinUnits[0] * sorted[j].MinUnits[1]
		if a != b {
			return a > b
		}
		return sorted[i].MinUnits[0] > sorted[j].MinUnits[0]
	})
	if forced != "" && forced != LevelAuto {
		for _, l := range sorted {
			if l.Name == forced && fitsUnits(l.MinUnits, units) {
				return forced
			}
		}
	}
	for _, l := range sorted {
		if fitsUnits(l.MinUnits, units) {
			return l.Name
		}
	}
	return sorted[len(sorted)-1].Name
}

func fitsUnits(min [2]float64, units plugin.SizeF) bool {
	return units.Width+1e-9 >= min[0] && units.Height+1e-9 >= min[1]
}

// anchorOf names the position of a slot in the grid.
func anchorOf(at, span, grid [2]int) string {
	h := "center"
	switch {
	case at[0] == 0:
		h = "left"
	case at[0]+span[0] == grid[0]:
		h = "right"
	}
	switch {
	case at[1] == 0 && h == "center":
		return "top"
	case at[1]+span[1] == grid[1] && h == "center":
		return "bottom"
	case at[1] == 0:
		return "top-" + h
	case at[1]+span[1] == grid[1]:
		return "bottom-" + h
	}
	return h
}

// edgesOf lists the page edges a slot touches.
func edgesOf(at, span, grid [2]int) []string {
	var out []string
	if at[1] == 0 {
		out = append(out, "top")
	}
	if at[0]+span[0] == grid[0] {
		out = append(out, "right")
	}
	if at[1]+span[1] == grid[1] {
		out = append(out, "bottom")
	}
	if at[0] == 0 {
		out = append(out, "left")
	}
	return out
}
