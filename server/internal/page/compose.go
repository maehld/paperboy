package page

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	"github.com/maehld/paperboy/server/internal/format"
)

// Display describes the panel a page is composed for. For a text display
// Width and Height are columns and rows.
type Display struct {
	Width   int
	Height  int
	Levels  int    // gray tones of an image display: 2, 4 or 16 (0 = 2)
	Text    bool   // character display
	Charset string // text displays only
	// TextScale multiplies the 16 px base text of the page (ADR 0208). The
	// display type stores it as a percentage; zero means 1. ppi is not part
	// of the rendering path.
	TextScale float64
	// RowDensity is the number of list rows per 100 base pixels; zero means
	// DefaultRowDensity. ColumnDensity is the number of characters per 100
	// base pixels; zero means DefaultColumnDensity. Both resolve the row
	// size of every list on the page (ADR 0218).
	RowDensity    float64
	ColumnDensity float64
	Language      string // "de" or "en"; empty means "de"
	Timezone      *time.Location
	// StatusBar is the display type's status bar; nil means none. The page
	// may hide it with status_bar: false (ADR 0195).
	StatusBar *StatusBar
	// StatusBarFooter puts the status bar below the page grid; false keeps
	// it above (ADR 0195).
	StatusBarFooter bool
	// StatusBarForced shows the bar even when the page hides it, because a
	// message needs a place (ADR 0196).
	StatusBarForced bool
}

// The logical layout (ADR 0208): one logical pixel is one panel pixel. The
// base text is 16 px; padding and rules follow it, and 0.12 of the height
// caps the text on physically tiny displays.
const (
	BaseTextPx       = 16.0
	DefaultTextScale = 1.0
	paddingShare     = 0.28
	ruleShare        = 0.04
	minPaddingPx     = 2
	minTextPx        = 8
	maxTextShare     = 0.12
)

// Default list densities of a display type, per 100 base pixels (ADR 0218).
const (
	DefaultRowDensity    = 4.0 // rows
	DefaultColumnDensity = 6.0 // characters
)

// textScale returns the factor of the base text; an absent value means 1.
func (d Display) textScale() float64 {
	if d.TextScale > 0 {
		return d.TextScale
	}
	return DefaultTextScale
}

// textPx returns the display's base text in logical pixels, capped at 0.12
// of the height and floored at the smallest drawn text (ADR 0208).
func (d Display) textPx() float64 {
	return max(min(BaseTextPx*d.textScale(), maxTextShare*float64(d.Height)), minTextPx)
}

// paddingPx is the inner margin of a widget in logical pixels.
func (d Display) paddingPx() int {
	return max(int(math.Round(paddingShare*d.textPx())), minPaddingPx)
}

// rulePx is the separator width in logical pixels.
func (d Display) rulePx() int {
	return max(int(math.Round(ruleShare*d.textPx())), 1)
}

// rowDensity returns the display type's rows per 100 base pixels.
func (d Display) rowDensity() float64 {
	if d.RowDensity > 0 {
		return d.RowDensity
	}
	return DefaultRowDensity
}

// columnDensity returns the display type's characters per 100 base pixels.
func (d Display) columnDensity() float64 {
	if d.ColumnDensity > 0 {
		return d.ColumnDensity
	}
	return DefaultColumnDensity
}

// rowPx resolves the row size of every list on the display (ADR 0218): the
// largest text role whose width and pitch both fit the densities at the
// effective base text, with the 0.12 height cap included.
func (d Display) rowPx() float64 {
	base := d.textPx()
	factor := base / BaseTextPx
	targetPitch := 100 * factor / d.rowDensity()
	targetWidth := 100 * factor / d.columnDensity()
	return design.RowPx(design.NewScale(base, 0), targetPitch, targetWidth, d.rulePx())
}

func (d Display) language() string {
	if d.Language == "en" {
		return "en"
	}
	return "de"
}

func (d Display) levels() int {
	if d.Levels > 2 {
		return d.Levels
	}
	return 2
}

// Context carries the position in the plan, a message for the status bar and
// the sources of the widgets and values.
type Context struct {
	Now   time.Time
	Page  int // 1-based page index
	Pages int // number of pages in the plan rule
	// Message replaces the status bar content for this render. Kind selects
	// its drawing: battery or stale (ADR 0196).
	Message     string
	MessageKind string
	Widgets     WidgetSource
	// Values is the source of the values of a text page (ADR 0111).
	Values ValueSource
	// Device is the display a page is composed for; nil for previews.
	Device *plugin.DeviceInfo
	// WarmKey names the page in the widget cache demand (issue #711). It is
	// empty for callers that do not take part in plan warming.
	WarmKey string
	// ServerStatus is Paperboy's own device status for the built-in plugin;
	// nil in previews that belong to no device (ADR 0115).
	ServerStatus *plugin.ServerStatus
}

// CacheCounts reports the widget and value cache hits and misses of one page
// composition (issue #717).
type CacheCounts struct {
	Hits        int64
	Misses      int64
	Missing     int64
	Expired     int64
	Changed     int64
	Declaration int64
}

// Add folds another batch of counts into c.
func (c *CacheCounts) Add(other CacheCounts) {
	c.Hits += other.Hits
	c.Misses += other.Misses
	c.Missing += other.Missing
	c.Expired += other.Expired
	c.Changed += other.Changed
	c.Declaration += other.Declaration
}

// Batch asks for all widgets of one page.
type Batch struct {
	Levels       int // gray levels of an image display
	Charset      string
	Page         plugin.PageInfo
	WarmKey      string
	Widgets      []WidgetRequest
	ServerStatus *plugin.ServerStatus // built-in plugin only (ADR 0115)
}

// WidgetRequest is one cell of the page.
type WidgetRequest struct {
	Plugin string
	Widget string
	Args   map[string]any
	Layout plugin.Layout
}

// Result is the answer for one WidgetRequest.
type Result struct {
	Image image.Image // image displays
	Value *plugin.Value
	Spec  plugin.ValueSpec // the declaration of a value
	Err   error
	Stale bool // an older result, because the plugin failed
	// NextChange is the earliest moment the answer may change (ADR 0265).
	// Zero means the plugin gave no hint (or the result is stale).
	NextChange time.Time
	// Complete reports whether the widget drew all its content (ADR 0280).
	// Nil means the plugin does not say.
	Complete *bool
}

// WidgetSource fetches the widgets of a page; the result has one entry per
// request in the same order. It runs before the page is drawn and outside the
// render lock, because plugins are external processes.
type WidgetSource func(b Batch) []Result

// ValueRequest is one declared value a text page needs, with the arguments of
// its box (ADR 0120).
type ValueRequest struct {
	Plugin string
	Name   string
	Args   map[string]any
}

// ValueBatch asks for all values of one page, one entry per value. Device is
// the display a device render is for; nil for a preview. ServerStatus is
// Paperboy's own device status for the built-in plugin (ADR 0115, 0163).
type ValueBatch struct {
	Page         plugin.PageInfo
	Device       *plugin.DeviceInfo
	WarmKey      string
	Values       []ValueRequest
	ServerStatus *plugin.ServerStatus // built-in plugin only (ADR 0115, 0163)
}

// ValueSource fetches values for a text page; the result has one entry per
// request in the same order. Like WidgetSource it runs outside the render lock.
type ValueSource func(b ValueBatch) []Result

// renderMu serializes drawing: the cached font faces are not safe for
// concurrent use.
var renderMu sync.Mutex

func text(language, de, en string) string {
	if language == "en" {
		return en
	}
	return de
}

// Rects returns the pixel rectangle of every widget leaf of an image page in
// drawing order. The status bar moves every leaf (ADR 0166, 0195, 0260).
func (t *Template) Rects(d Display) []image.Rectangle {
	placed := t.placedCells(d)
	out := make([]image.Rectangle, len(placed))
	for i, p := range placed {
		out[i] = p.rect
	}
	return out
}

// statusBarHeight returns the height of the status bar in logical pixels.
// The bar's height follows the text scale (ADR 0208); the display type's
// height is in base pixels, 24 by default.
func (t *Template) statusBarHeight(d Display) int {
	if (!t.ShowStatusBar() && !d.StatusBarForced) || d.StatusBar == nil {
		return 0
	}
	height := d.StatusBar.Height
	if height <= 0 {
		height = DefaultStatusBarBasePx
	}
	return max(int(math.Round(height*d.textScale())), 1)
}

// statusBarParts returns the status bar parts the page draws, or nil when
// the page hides the bar.
func (t *Template) statusBarParts(d Display) []StatusBarPart {
	if (!t.ShowStatusBar() && !d.StatusBarForced) || d.StatusBar == nil {
		return nil
	}
	return d.StatusBar.Widgets()
}

// StatusBarHeight is the status bar's height in pixels. The display type
// editor previews exactly this strip (ADR 0168).
func (t *Template) StatusBarHeight(d Display) int { return t.statusBarHeight(d) }

// rulePx is the page's rule in logical pixels. The status bar uses it for the
// line between its parts and the grid.
func (t *Template) rulePx(d Display) int { return d.rulePx() }

// dividerPx is the width of the lines between cells. It follows the page's
// text scale (ADR 0208); a page without divider draws none.
func (t *Template) dividerPx(d Display) int {
	if !t.Style.Divider.Enabled() {
		return 0
	}
	return d.rulePx()
}

// statusBarRects gives every fixed part its width and shares the remaining
// width among the fill parts, in drawing order. The title fills, so the fixed
// parts sit at the right edge (ADR 0168). A footer line starts at the bottom
// edge of the display (ADR 0195).
func (t *Template) statusBarRects(d Display) []image.Rectangle {
	parts := t.statusBarParts(d)
	if len(parts) == 0 {
		return nil
	}
	scale := d.textScale()
	fixed := 0
	fills := 0
	for _, p := range parts {
		if p.Fill {
			fills++
			continue
		}
		fixed += max(int(math.Round(p.Width*scale)), 1)
	}
	remaining := max(d.Width-fixed, 0)
	fillWidth, extra := 0, 0
	if fills > 0 {
		fillWidth, extra = remaining/fills, remaining%fills
	}
	height := t.statusBarHeight(d)
	h := height - t.rulePx(d)
	if h < 1 {
		h = height
	}
	top := 0
	if d.StatusBarFooter {
		// The rule marks the top edge, so the parts start below it.
		top = d.Height - height
		if rule := t.rulePx(d); rule < height {
			top += rule
		}
	}
	out := make([]image.Rectangle, len(parts))
	x, fillIndex := 0, 0
	for i, p := range parts {
		w := 0
		if p.Fill {
			w = fillWidth
			if fillIndex < extra {
				w++
			}
			fillIndex++
		} else {
			w = max(int(math.Round(p.Width*scale)), 1)
		}
		out[i] = image.Rect(x, top, x+w, top+h)
		x += w
	}
	return out
}

// placedCell is one widget leaf with its pixel rectangle.
type placedCell struct {
	cell Cell
	rect image.Rectangle
}

// pageArea is the rectangle outside the status bar.
func (t *Template) pageArea(d Display) image.Rectangle {
	top, h := 0, d.Height
	if !d.StatusBarFooter {
		top = t.statusBarHeight(d)
		h -= top
	} else {
		h -= t.statusBarHeight(d)
	}
	if h < 1 {
		top, h = 0, d.Height
	}
	return image.Rect(0, top, d.Width, top+h)
}

// distribute divides total pixels among weights with cumulative rounding.
func distribute(total int, weights []int) []int {
	out := make([]int, len(weights))
	sum := 0
	for _, w := range weights {
		sum += w
	}
	if len(weights) == 0 || sum <= 0 || total <= 0 {
		return out
	}
	cum, used := 0, 0
	for i, w := range weights {
		cum += w
		boundary := total
		if i < len(weights)-1 {
			boundary = int(math.Round(float64(total) * float64(cum) / float64(sum)))
		}
		size := boundary - used
		if size < 0 {
			size = 0
		}
		out[i] = size
		used += size
	}
	return out
}

// childRects divides a cell into the rectangles of a split's children. A child
// with size (base pixels, scaled by text_scale) or aspect (width / height) is
// fixed; the remaining children share the rest by weight. Every boundary is
// rounded from the parent rectangle, so nested splits accumulate no rounding
// error (ADR 0261, 0262).
func childRects(n *LayoutNode, r image.Rectangle, scale float64) []image.Rectangle {
	if n == nil || len(n.Children) == 0 {
		return nil
	}
	if scale <= 0 {
		scale = DefaultTextScale
	}
	row := n.Split == SplitRow
	main := r.Dy()
	if row {
		main = r.Dx()
	}
	cross := r.Dx()
	if row {
		cross = r.Dy()
	}
	fixedSum := 0
	fixed := make([]bool, len(n.Children))
	fixedSizes := make([]int, len(n.Children))
	for i, child := range n.Children {
		if child.Size != nil {
			fixed[i] = true
			fixedSizes[i] = max(int(math.Round(*child.Size*scale)), 1)
			fixedSum += fixedSizes[i]
		} else if child.Aspect != nil && *child.Aspect > 0 {
			fixed[i] = true
			px := 1
			if row {
				px = max(int(math.Round(float64(cross)**child.Aspect)), 1)
			} else {
				px = max(int(math.Round(float64(cross) / *child.Aspect)), 1)
			}
			fixedSizes[i] = px
			fixedSum += px
		}
	}
	sizes := make([]int, len(n.Children))
	var flexIdx []int
	var flexWeights []int
	for i, child := range n.Children {
		if fixed[i] {
			continue
		}
		flexIdx = append(flexIdx, i)
		flexWeights = append(flexWeights, int(effectiveWeight(child)))
	}
	switch {
	case fixedSum > main:
		var weights []int
		var idx []int
		for i := range n.Children {
			if fixed[i] {
				weights = append(weights, fixedSizes[i])
				idx = append(idx, i)
			}
		}
		for k, size := range distribute(main, weights) {
			sizes[idx[k]] = size
		}
	case len(flexIdx) > 0:
		remaining := max(main-fixedSum, 0)
		for i := range n.Children {
			if fixed[i] {
				sizes[i] = fixedSizes[i]
			}
		}
		for k, size := range distribute(remaining, flexWeights) {
			sizes[flexIdx[k]] = size
		}
	default:
		copy(sizes, fixedSizes)
	}
	rects := make([]image.Rectangle, 0, len(n.Children))
	start := r.Min.Y
	if row {
		start = r.Min.X
	}
	for i := range n.Children {
		end := start + sizes[i]
		if row {
			rects = append(rects, image.Rect(start, r.Min.Y, end, r.Max.Y))
		} else {
			rects = append(rects, image.Rect(r.Min.X, start, r.Max.X, end))
		}
		start = end
	}
	return rects
}

// placedCells flattens the split tree into leaf cells with pixel rectangles in
// drawing order (ADR 0261, 0262).
func (t *Template) placedCells(d Display) []placedCell {
	area := t.pageArea(d)
	out := []placedCell{}
	var walk func(*LayoutNode, image.Rectangle)
	walk = func(n *LayoutNode, r image.Rectangle) {
		if n == nil {
			return
		}
		if n.Widget != "" {
			out = append(out, placedCell{cell: Cell{Widget: n.Widget, Args: n.Args}, rect: r})
			return
		}
		rects := childRects(n, r, d.textScale())
		for i, child := range n.Children {
			walk(child, rects[i])
		}
	}
	walk(t.Layout, area)
	return out
}

func (t *Template) pageInfo(d Display, c Context) plugin.PageInfo {
	return plugin.PageInfo{Title: t.Title, Number: max(c.Page, 1), Count: max(c.Pages, 1), Width: d.Width, Height: d.Height}
}

// LayoutFor builds the logical layout of one cell (ADR 0208). The units are
// the text budget inside the padding, in base-text cells. RowPx is the display
// type's resolved row size, the same in every cell (ADR 0218).
func LayoutFor(d Display, width, height int) plugin.Layout {
	body := d.textPx()
	padding := d.paddingPx()
	innerW := max(width-2*padding, 0)
	innerH := max(height-2*padding, 0)
	return plugin.Layout{
		Cell:      plugin.CellSize{Width: width, Height: height},
		BodyPx:    body,
		RowPx:     d.rowPx(),
		PaddingPx: padding,
		RulePx:    d.rulePx(),
		Units: plugin.Units{
			Columns: int(float64(innerW) / body),
			Rows:    int(float64(innerH) / body),
		},
	}
}

// pluginLayout resolves the layout a widget gets. A page has one logical
// layout; a cell only narrows it to its native size (ADR 0208).
func (t *Template) pluginLayout(c Cell, d Display, width, height int) plugin.Layout {
	return LayoutFor(d, width, height)
}

// chromeLayout resolves the status bar's layout. The bar is fixed chrome;
// its text uses the base role and its height follows the scale.
func (t *Template) chromeLayout(d Display, width, height int) plugin.Layout {
	return LayoutFor(d, width, height)
}

// Rendered is one composed image and what the render learned about it.
type Rendered struct {
	Image          *image.Paletted
	Stale          []string // widgets that answered from an older result
	StatusBarShown bool     // the bar is part of the image
	// NextChange is the earliest next_change hint of the widgets in the
	// image (ADR 0265); zero when none gave a hint.
	NextChange time.Time
	// NextChangeSource is the "plugin/widget" reference of the widget that
	// gave NextChange; empty when NextChange is zero.
	NextChangeSource string
}

// RenderImage composes the page for an image display. A widget that fails
// becomes a notice inside its cell. A stale widget or a message turns the
// status bar into the message; the bar exists even when the page hides it
// (ADR 0196).
func (t *Template) RenderImage(d Display, c Context) (*image.Paletted, error) {
	r, err := t.RenderImageLayout(d, c)
	return r.Image, err
}

// RenderImageLayout is RenderImage with the render facts the caller needs for
// the page cache.
func (t *Template) RenderImageLayout(d Display, c Context) (Rendered, error) {
	if c.Message != "" {
		d.StatusBarForced = true
	}
	img, stale, nextChange, nextSource, err := t.renderImage(d, c, c.Message, c.MessageKind)
	if err != nil {
		return Rendered{}, err
	}
	if c.Message != "" || len(stale) == 0 || d.StatusBar == nil {
		return Rendered{Image: img, Stale: stale, StatusBarShown: t.statusBarHeight(d) > 0,
			NextChange: nextChange, NextChangeSource: nextSource}, nil
	}
	message := text(d.language(), "Veraltet", "Outdated")
	first := img
	d.StatusBarForced = true
	img, _, _, _, err = t.renderImage(d, c, message, "stale")
	if err != nil {
		// The first pass was valid. Keep it rather than turning the page into a
		// notice because the forced bar does not fit.
		d.StatusBarForced = false
		return Rendered{Image: first, Stale: stale, StatusBarShown: t.statusBarHeight(d) > 0,
			NextChange: nextChange, NextChangeSource: nextSource}, nil
	}
	return Rendered{Image: img, Stale: stale, StatusBarShown: t.statusBarHeight(d) > 0,
		NextChange: nextChange, NextChangeSource: nextSource}, nil
}

// renderImage draws one pass. It returns the stale widgets, so the caller can
// turn the status bar into the message on a second pass. It also returns the
// earliest next_change hint of the non-stale results and its widget reference
// (ADR 0265).
func (t *Template) renderImage(d Display, c Context, message, kind string) (*image.Paletted, []string, time.Time, string, error) {
	if err := t.Fits(d); err != nil {
		return nil, nil, time.Time{}, "", err
	}
	placed := t.placedCells(d)
	lineParts := t.statusBarParts(d)
	lineRects := t.statusBarRects(d)
	batch := Batch{Levels: d.levels(), Charset: d.Charset, Page: t.pageInfo(d, c), WarmKey: c.WarmKey, ServerStatus: c.ServerStatus}
	for i, part := range lineParts {
		args := statusBarArgs(part.Args, message, kind)
		batch.Widgets = append(batch.Widgets, WidgetRequest{Plugin: part.Plugin(), Widget: part.Name(), Args: args,
			Layout: t.chromeLayout(d, lineRects[i].Dx(), lineRects[i].Dy())})
	}
	for _, p := range placed {
		batch.Widgets = append(batch.Widgets, WidgetRequest{Plugin: p.cell.Plugin(), Widget: p.cell.Name(), Args: p.cell.Args,
			Layout: t.pluginLayout(p.cell, d, p.rect.Dx(), p.rect.Dy())})
	}
	results := fetch(c.Widgets, batch)

	renderMu.Lock()
	defer renderMu.Unlock()
	language := d.language()
	img := render.NewCanvas(d.Width, d.Height, d.levels())
	var stale []string
	var nextChange time.Time
	nextSource := ""
	drawResult := func(r Result, area image.Rectangle, label, source string) {
		switch {
		case r.Image == nil:
			msg := text(language, "kein Ergebnis", "no result")
			if r.Err != nil {
				msg = r.Err.Error()
			}
			cellNotice(img, area, label, msg)
			return
		case r.Image.Bounds().Dx() != area.Dx() || r.Image.Bounds().Dy() != area.Dy():
			b := r.Image.Bounds()
			cellNotice(img, area, label, fmt.Sprintf(text(language, "falsche Größe %dx%d statt %dx%d",
				"wrong size %dx%d instead of %dx%d"), b.Dx(), b.Dy(), area.Dx(), area.Dy()))
			return
		}
		drawQuantized(img, area, r.Image)
		if r.Stale {
			stale = append(stale, label)
			return
		}
		if !r.NextChange.IsZero() && (nextChange.IsZero() || r.NextChange.Before(nextChange)) {
			nextChange = r.NextChange
			nextSource = source
		}
	}
	for i, part := range lineParts {
		drawResult(results[i], lineRects[i], part.Widget, part.Plugin()+"/"+part.Name())
	}
	if h, rule := t.statusBarHeight(d), t.rulePx(d); rule > 0 && h > rule {
		y := h - rule
		if d.StatusBarFooter {
			y = d.Height - h
		}
		render.HLine(img, 0, y, d.Width, rule)
	}
	offset := len(lineParts)
	for i, p := range placed {
		drawResult(results[offset+i], p.rect, p.cell.Widget, p.cell.Plugin()+"/"+p.cell.Name())
	}
	t.dividers(img, d)
	return img, stale, nextChange, nextSource, nil
}

// statusBarArgs adds the message to one status bar request without changing
// the display type's args.
func statusBarArgs(args map[string]any, message, kind string) map[string]any {
	if message == "" {
		return args
	}
	out := make(map[string]any, len(args)+3)
	for key, value := range args {
		out[key] = value
	}
	out["message"] = message
	out["message_kind"] = kind
	if kind == "battery" {
		out["battery_warn"] = true
	}
	return out
}

func fetch(src WidgetSource, b Batch) []Result {
	var results []Result
	if src != nil {
		results = src(b)
	}
	if len(results) != len(b.Widgets) {
		out := make([]Result, len(b.Widgets))
		copy(out, results)
		for i := len(results); i < len(out); i++ {
			out[i] = Result{Err: fmt.Errorf("plugin %q is not available", b.Widgets[i].Plugin)}
		}
		results = out
	}
	return results
}

// fetchValues fills the answers a source did not give, so a missing plugin is
// an error for its cells instead of a silent gap.
func fetchValues(src ValueSource, b ValueBatch) []Result {
	var results []Result
	if src != nil {
		results = src(b)
	}
	if len(results) != len(b.Values) {
		out := make([]Result, len(b.Values))
		copy(out, results)
		for i := len(results); i < len(out); i++ {
			out[i] = Result{Err: fmt.Errorf("plugin %q is not available", b.Values[i].Plugin)}
		}
		results = out
	}
	return results
}

// dividers draws a rule at every split boundary of the layout (ADR 0261).
func (t *Template) dividers(img *image.Paletted, d Display) {
	w := t.dividerPx(d)
	if w <= 0 {
		return
	}
	var walk func(*LayoutNode, image.Rectangle)
	walk = func(n *LayoutNode, r image.Rectangle) {
		if n == nil || n.Widget != "" {
			return
		}
		rects := childRects(n, r, d.textScale())
		for i := 0; i < len(rects)-1; i++ {
			if n.Split == SplitRow {
				x := rects[i].Max.X - w/2 - w%2
				render.VLine(img, x, r.Min.Y, r.Max.Y, w)
			} else {
				y := rects[i].Max.Y - w/2 - w%2
				render.HLine(img, r.Min.X, y, r.Max.X, w)
			}
		}
		for i, child := range n.Children {
			walk(child, rects[i])
		}
	}
	walk(t.Layout, t.pageArea(d))
}

// cellNotice marks a cell whose widget is missing: a hatched frame with the
// widget name and the reason.
func cellNotice(img *image.Paletted, area image.Rectangle, label, msg string) {
	if area.Dx() < 4 || area.Dy() < 4 {
		return
	}
	render.Fill(img, area, "hatch")
	inner := area.Inset(max(min(area.Dx(), area.Dy())/10, 2))
	render.FillColor(img, inner, color.White)
	size := float64(max(min(inner.Dy()/4, 22), render.MinSize))
	cx := inner.Min.X + inner.Dx()/2
	cy := inner.Min.Y + inner.Dy()/2
	render.Text(img, label, cx, cy-int(size*0.2), render.Style{Size: size, Bold: true, Shrink: true}, inner.Dx()-8, color.Black, render.Center)
	small := size * 0.75
	render.TextAt(img, render.Ellipsize(format.FirstLine(msg), small, false, inner.Dx()-8), cx, cy+int(size*0.95), small, false, color.Black, render.Center)
}

// Text is a composed text page. Scrolls carry the full content and the first
// window of every scrolling box, so the firmware and the virtual display can
// animate without composing the page again (ADR 0118).
type Text struct {
	Lines   []string
	Scrolls []ScrollBox
}

// ScrollBox is one scrolling text box of a composed page.
type ScrollBox struct {
	At        [2]int
	Span      [2]int
	Lines     []string // full content, not cut to the box
	Window    []string // the first visible lines
	Direction string   // horizontal, vertical or both
	Align     string   // left, right or decimal; empty means left
}

// valueKey is the identity of an answer a text cell reads: the value and the
// arguments of its box (ADR 0120).
type valueKey struct{ plugin, name, args string }

// keyOf derives the identity from a text cell.
func keyOf(cell Cell) valueKey {
	args, _ := json.Marshal(cell.Args) // map keys are sorted
	return valueKey{cell.ValuePlugin(), cell.ValueKey(), string(args)}
}

// RenderText composes a text page from boxes of values and literal text. A
// cell's overflow decides whether its content is cut, wrapped or scrolled.
func (t *Template) RenderText(d Display, c Context) (Text, error) {
	if t.Kind != KindText {
		return Text{}, fmt.Errorf("page is for image displays (kind: %s)", t.Kind)
	}
	if err := t.Fits(d); err != nil {
		return Text{}, err
	}
	requests, index := t.valueRequests()
	results := fetchValues(c.Values, ValueBatch{Page: t.pageInfo(d, c), Device: c.Device, WarmKey: c.WarmKey,
		Values: requests, ServerStatus: c.ServerStatus})
	now := c.Now
	if now.IsZero() {
		now = time.Now()
	}
	loc := d.Timezone
	if loc == nil {
		loc = time.Local
	}
	lang := d.language()
	stale := false
	lines := make([]rune, d.Width*d.Height)
	for i := range lines {
		lines[i] = ' '
	}
	var scrolls []ScrollBox
	for _, cell := range t.Cells {
		var r Result
		if cell.Value != "" {
			r = results[index[keyOf(cell)]]
			stale = stale || r.Stale
		}
		window, full, direction, scrolling := textCellLines(r, cell, d.Charset, lang, now, loc, t.Overflow)
		for y, line := range window {
			row := cell.At[1] + y
			if row >= d.Height {
				break
			}
			text := []rune(fit(line, cell.Span[0]))
			copy(lines[row*d.Width+cell.At[0]:], text)
		}
		if scrolling {
			scrolls = append(scrolls, ScrollBox{At: cell.At, Span: cell.Span, Lines: full, Window: window, Direction: direction, Align: cell.Align})
		}
	}
	out := make([]string, d.Height)
	for y := 0; y < d.Height; y++ {
		out[y] = string(lines[y*d.Width : (y+1)*d.Width])
	}
	if stale && d.Width > 0 {
		line := []rune(out[0])
		line[len(line)-1] = '!'
		out[0] = string(line)
	}
	return Text{Lines: out, Scrolls: scrolls}, nil
}

// NoticeImage is the hatched notice Paperboy shows for a widget without a
// result, as a standalone image of the widget's size.
func NoticeImage(width, height, levels int, label, msg string) *image.Paletted {
	renderMu.Lock()
	defer renderMu.Unlock()
	img := render.NewCanvas(width, height, levels)
	cellNotice(img, img.Rect, label, msg)
	return img
}

// WidgetImage maps a widget result onto the panel's palette like a page
// does; a missing or wrongly sized result becomes a notice.
func WidgetImage(r Result, width, height, levels int, label string) *image.Paletted {
	switch {
	case r.Image == nil:
		msg := "no result"
		if r.Err != nil {
			msg = r.Err.Error()
		}
		return NoticeImage(width, height, levels, label, msg)
	case r.Image.Bounds().Dx() != width || r.Image.Bounds().Dy() != height:
		b := r.Image.Bounds()
		return NoticeImage(width, height, levels, label, fmt.Sprintf("wrong size %dx%d instead of %dx%d", b.Dx(), b.Dy(), width, height))
	}
	return render.Quantize(r.Image, levels)
}
