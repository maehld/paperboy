package design

import (
	"image"
	"math"

	"github.com/maehld/paperboy/sdk/render"
)

// Fact is one value of a Values widget: a label above or beside the formatted
// value. Text marks a text value, which uses the Detail role; a number uses
// the Title role. The plugin owns the formatting, the unit and the language.
type Fact struct {
	Label string
	Value string
	Text  bool
}

// ValuesOptions names the optional heading and the width of the dividers. An
// empty Title draws no header.
type ValuesOptions struct {
	Title string
	Rule  int
}

// valuesTileLimit is the largest number of facts that a tile grid takes. More
// facts always use a list, so one cell never becomes a wall of tiny tiles.
const valuesTileLimit = 8

// valuesTileWidthShare is the smallest tile width that still reads as a tile,
// as a multiple of the body text. At a body of 16 px it is the former 72 px.
const valuesTileWidthShare = 4.5

// valuesLayout is the resolved shape of the facts.
type valuesLayout struct {
	tiles      bool
	cols, rows int
}

// valuesPlan is one resolved Values widget.
type valuesPlan struct {
	facts      []Fact
	layout     valuesLayout
	title      bool
	headerSize float64
	labelSize  float64
	valueSize  float64
	textSize   float64
	headerH    int
	rowH       int
}

// Values draws the facts as tiles or as a list. A wide cell gets tiles, a
// narrow or tall cell and more than eight facts get a list. The component
// uses the largest role that fits every selected fact; when even the smallest
// role does not fit, facts drop from the bottom. It returns false when no fact
// had room.
func Values(dst *image.Paletted, r image.Rectangle, facts []Fact, s Scale, o ValuesOptions) bool {
	p, ok := fitValues(r, facts, s, o)
	if !ok {
		return false
	}
	drawValues(dst, r, p, o)
	return true
}

// fitValues finds the plan with the most facts and the largest role.
func fitValues(r image.Rectangle, facts []Fact, s Scale, o ValuesOptions) (valuesPlan, bool) {
	if r.Empty() || len(facts) == 0 {
		return valuesPlan{}, false
	}
	for n := len(facts); n > 0; n-- {
		if p, ok := planValues(r, facts[:n], s, o); ok {
			return p, true
		}
	}
	return valuesPlan{}, false
}

// planValues resolves one set of facts: tiles first in a wide cell, then the
// list. Each layout takes the largest role that fits all facts.
func planValues(r image.Rectangle, facts []Fact, s Scale, o ValuesOptions) (valuesPlan, bool) {
	if r.Empty() || len(facts) == 0 {
		return valuesPlan{}, false
	}
	layouts := []valuesLayout{{cols: 1, rows: len(facts)}}
	if l, ok := tileLayout(r, len(facts), s); ok {
		layouts = append([]valuesLayout{l}, layouts...)
	}
	for _, l := range layouts {
		for _, role := range valueRoles(s) {
			if p, ok := planValuesAt(r, facts, s, o, l, role); ok {
				return p, true
			}
		}
	}
	return valuesPlan{}, false
}

// valueRoles lists the roles a value may take, largest first. A duplicate role
// on a small scale is tried once.
func valueRoles(s Scale) []float64 {
	roles := []float64{s.Title, s.Body, s.Detail, s.Micro, s.Tiny}
	out := make([]float64, 0, len(roles))
	for _, role := range roles {
		if role < render.MinSize {
			continue
		}
		if len(out) == 0 || role < out[len(out)-1]-0.5 {
			out = append(out, role)
		}
	}
	if len(out) == 0 {
		out = append(out, render.MinSize)
	}
	return out
}

// tileLayout picks the tile grid of a wide cell. Four facts take 2 × 2, six
// take 3 × 2 and eight take 4 × 2, but only when every tile keeps a minimum
// width. Otherwise the facts use a list.
func tileLayout(r image.Rectangle, n int, s Scale) (valuesLayout, bool) {
	if n < 2 || n > valuesTileLimit || r.Dx() < r.Dy()*2 {
		return valuesLayout{}, false
	}
	cols := (n + 1) / 2
	if cols < 2 {
		cols = 2
	}
	if cols > n {
		cols = n
	}
	minWidth := max(int(math.Round(s.Detail*3.2)), int(math.Round(s.Body*valuesTileWidthShare)))
	if r.Dx()/cols < minWidth {
		return valuesLayout{}, false
	}
	rows := (n + cols - 1) / cols
	return valuesLayout{tiles: true, cols: cols, rows: rows}, true
}

// planValuesAt tries one role in one layout.
func planValuesAt(r image.Rectangle, facts []Fact, s Scale, o ValuesOptions, l valuesLayout, role float64) (valuesPlan, bool) {
	p := valuesPlan{
		facts:      facts,
		layout:     l,
		title:      o.Title != "",
		headerSize: min(s.Body, role),
		labelSize:  min(s.Detail, role),
		valueSize:  role,
		textSize:   min(s.Detail, role),
	}
	content := r
	if p.title {
		p.headerH = lineHeight(p.headerSize) + gap(p.headerSize)
		content.Min.Y += p.headerH
	}
	if content.Empty() {
		return valuesPlan{}, false
	}
	if l.tiles {
		if !planTiles(&p, content) {
			return valuesPlan{}, false
		}
		return p, true
	}
	if !planList(&p, content) {
		return valuesPlan{}, false
	}
	return p, true
}

// planList checks one list: every row needs a line for the label and the
// value, and every value must fit the width.
func planList(p *valuesPlan, content image.Rectangle) bool {
	rowH := lineHeight(max(p.labelSize, p.valueSize)) + gap(p.valueSize)
	if rowH < 1 || len(p.facts)*rowH > content.Dy() {
		return false
	}
	for _, f := range p.facts {
		size := p.valueSize
		if f.Text {
			size = p.textSize
		}
		if render.Measure(f.Value, size, true) > content.Dx() {
			return false
		}
	}
	p.rowH = max(content.Dy()/len(p.facts), 1)
	return true
}

// planTiles checks one tile grid: every tile needs a label line and a value
// line, and every value must fit the tile width.
func planTiles(p *valuesPlan, content image.Rectangle) bool {
	cw, ch := content.Dx()/p.layout.cols, content.Dy()/p.layout.rows
	if cw < 1 || ch < 1 {
		return false
	}
	insetX := max(gap(p.labelSize), 2)
	insetY := max(gap(p.valueSize)/3, 1)
	innerW, innerH := cw-2*insetX, ch-2*insetY
	needH := lineHeight(p.labelSize) + gap(p.labelSize) + int(math.Round(p.valueSize*1.05))
	if innerW < 1 || innerH < needH {
		return false
	}
	for _, f := range p.facts {
		size := p.valueSize
		if f.Text {
			size = p.textSize
		}
		if render.Measure(f.Value, size, true) > innerW {
			return false
		}
	}
	p.rowH = ch
	return true
}

// drawValues draws a resolved plan.
func drawValues(dst *image.Paletted, r image.Rectangle, p valuesPlan, o ValuesOptions) {
	content := r
	if p.title {
		drawLine(dst, o.Title, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+p.headerH),
			r.Min.Y, p.headerSize, true, render.Black, render.Left)
		content.Min.Y += p.headerH
	}
	if p.layout.tiles {
		drawValueTiles(dst, content, p, o.Rule)
		return
	}
	drawValueList(dst, content, p, o.Rule)
}

// drawValueList draws one row per fact: the muted label left, the value right.
func drawValueList(dst *image.Paletted, r image.Rectangle, p valuesPlan, rule int) {
	rule = max(rule, 1)
	for i, f := range p.facts {
		top := r.Min.Y + i*p.rowH
		base := capBaseline(top, p.rowH, p.valueSize)
		size := p.valueSize
		if f.Text {
			size = p.textSize
		}
		valueW := render.Measure(f.Value, size, true)
		gapW := gap(size)
		labelW := max(r.Dx()-valueW-gapW, 0)
		if label := render.Ellipsize(f.Label, p.labelSize, false, labelW); label != "" {
			render.TextAt(dst, label, r.Min.X, base, p.labelSize, false, Muted(dst), render.Left)
		}
		render.TextAt(dst, f.Value, r.Max.X, base, size, true, render.Black, render.Right)
		if i > 0 {
			render.HLine(dst, r.Min.X, top, r.Max.X, rule)
		}
	}
}

// drawValueTiles draws a tile grid with dividers between drawn tiles.
func drawValueTiles(dst *image.Paletted, r image.Rectangle, p valuesPlan, rule int) {
	rule = max(rule, 1)
	cols, rows := p.layout.cols, p.layout.rows
	cw, ch := r.Dx()/cols, r.Dy()/rows
	insetX := max(gap(p.labelSize), 2)
	insetY := max(gap(p.valueSize)/3, 1)
	for i, f := range p.facts {
		row, col := i/cols, i%cols
		cell := image.Rect(r.Min.X+col*cw, r.Min.Y+row*ch,
			r.Min.X+(col+1)*cw, r.Min.Y+(row+1)*ch)
		inner := image.Rect(cell.Min.X+insetX, cell.Min.Y+insetY,
			cell.Max.X-insetX, cell.Max.Y-insetY)
		labelTop := inner.Min.Y
		valueTop := labelTop + lineHeight(p.labelSize) + gap(p.labelSize)
		size := p.valueSize
		if f.Text {
			size = p.textSize
		}
		drawLine(dst, f.Label, inner, labelTop, p.labelSize, false, Muted(dst), render.Left)
		drawValue(dst, inner, valueTop, int(math.Round(size*1.05)), f.Value, "",
			size, size, true, render.Black, render.Left, 0)
	}
	for row := 0; row < rows; row++ {
		for col := 1; col < cols; col++ {
			i := row*cols + col
			if i-1 < len(p.facts) && i < len(p.facts) {
				x := r.Min.X + col*cw
				render.VLine(dst, x, r.Min.Y+row*ch, r.Min.Y+(row+1)*ch, rule)
			}
		}
	}
	for row := 1; row < rows; row++ {
		for col := 0; col < cols; col++ {
			above, below := (row-1)*cols+col, row*cols+col
			if above < len(p.facts) && below < len(p.facts) {
				y := r.Min.Y + row*ch
				render.HLine(dst, r.Min.X+col*cw, y, r.Min.X+(col+1)*cw, rule)
			}
		}
	}
}
