package design

import (
	"image"
	"math"

	"github.com/maehld/paperboy/sdk/render"
)

// Hero is one large value with its context: a label above, a caption and
// details below, an optional badge before the value, an optional icon and an
// optional meter. Details fall from the bottom when the cell is short; the
// value stays.
type Hero struct {
	Label string
	// Badge is a short label before the value. It draws as bold white text in a
	// filled rounded box and follows the value size, never below Body.
	Badge   string
	Value   string
	Unit    string
	Caption string
	Details []string
	// Note is one emphasized line below the details, for a warning or the
	// next event.
	Note string
	// KeepCaption keeps the caption and the note on a short cell. The hero
	// shrinks below its usual floor to keep each line that is present.
	KeepCaption bool
	Icon        *render.Mask
	Meter       *Meter
	Align       render.Align
	Rule        int
}

// heroFitFloor is the smallest share of a role a hero may use while optional
// content remains. Below it the component drops a line instead.
const heroFitFloor = 0.65

// heroPlan is the resolved layout of a hero.
type heroPlan struct {
	s         Scale
	details   int
	showCap   bool
	showNote  bool
	labelH    int
	valueH    int
	badgeW    int
	badgeH    int
	capH      int
	detailH   int
	noteH     int
	meterH    int
	gapLabel  int
	gapValue  int
	gapDetail int
	gapMeter  int
	total     int
	top       int
	rule      int
}

// DrawHero draws a hero element into r. It returns false when r has no room
// for the value and its label.
func DrawHero(dst *image.Paletted, r image.Rectangle, h Hero, s Scale) bool {
	drawn, _ := DrawHeroFit(dst, r, h, s)
	return drawn
}

// DrawHeroFit is DrawHero and also reports whether it drew all content: every
// detail, the caption, the note, the meter and a present icon. It returns
// drawn false when r has no room for the value and its label.
func DrawHeroFit(dst *image.Paletted, r image.Rectangle, h Hero, s Scale) (drawn, complete bool) {
	if r.Empty() {
		return false, false
	}
	textR := r
	iconOK := h.Icon == nil
	if h.Icon != nil {
		iconW := min(r.Dy(), r.Dx()/3)
		if iconW >= render.MinSize {
			h.Icon.Draw(dst, image.Rect(r.Min.X, r.Min.Y, r.Min.X+iconW, r.Max.Y),
				int(math.Round(float64(iconW)*0.85)), render.Center)
			textR.Min.X += iconW + gap(s.Body)
			iconOK = true
		}
	}
	if textR.Empty() {
		return false, false
	}
	draw := func(p heroPlan) (bool, bool) {
		return drawHero(dst, textR, h, p), iconOK && heroComplete(h, p, textR.Dx())
	}
	for n := len(h.Details); n >= 0; n-- {
		if p, ok := planHero(h, textR, s, n, h.Caption != "", h.Note != ""); ok {
			return draw(p)
		}
	}
	// A hero that keeps its caption holds the caption and the note. When
	// only they and the value remain, it shrinks below its usual floor to
	// keep each present line. It never drops a kept line to draw the value.
	if h.KeepCaption && (h.Caption != "" || h.Note != "") {
		if p, ok := planHeroFloor(h, textR, s, 0, h.Caption != "", h.Note != "", 0); ok {
			return draw(p)
		}
		return false, false
	}
	if h.Caption != "" {
		if p, ok := planHero(h, textR, s, 0, false, h.Note != ""); ok {
			return draw(p)
		}
	}
	if h.Note != "" {
		if p, ok := planHero(h, textR, s, 0, false, false); ok {
			return draw(p)
		}
	}
	return false, false
}

// heroComplete reports whether p draws every optional line the Hero carries.
func heroComplete(h Hero, p heroPlan, width int) bool {
	if p.details != len(h.Details) {
		return false
	}
	if h.Caption != "" && !p.showCap {
		return false
	}
	if h.Note != "" && !p.showNote {
		return false
	}
	return h.Meter == nil || (p.meterH > 0 && width >= 4)
}

// planHero resolves a hero with the given number of details.
func planHero(h Hero, r image.Rectangle, s Scale, details int, caption, note bool) (heroPlan, bool) {
	return planHeroFloor(h, r, s, details, caption, note, heroFitFloor)
}

// planHeroFloor is planHero with an explicit share below which the hero drops
// an optional line. A floor of zero keeps the caption and the note and shrinks
// the type instead.
func planHeroFloor(h Hero, r image.Rectangle, s Scale, details int, caption, note bool, floor float64) (heroPlan, bool) {
	details = max(min(details, len(h.Details)), 0)
	caption = caption && h.Caption != ""
	note = note && h.Note != ""
	rule := h.Rule
	if rule < 1 {
		rule = 1
	}
	layout := func(s Scale) (heroPlan, int) {
		p := heroPlan{s: s, details: details, showCap: caption, showNote: note, rule: rule}
		p.gapLabel = gap(s.Detail)
		p.gapValue = gap(s.Hero)
		p.gapDetail = max(int(math.Round(s.Detail*0.12)), 1)
		p.gapMeter = max(gap(s.Body), 2*p.gapDetail)
		if h.Label != "" {
			p.labelH = lineHeight(s.Detail)
		}
		if h.Badge != "" {
			p.badgeW, p.badgeH = badgeBox(h.Badge, s)
		}
		if h.Value != "" {
			p.valueH = int(math.Round(s.Hero * 1.05))
		}
		p.valueH = max(p.valueH, p.badgeH)
		if caption {
			p.capH = lineHeight(s.Detail)
		}
		if details > 0 {
			p.detailH = lineHeight(s.Detail)
		}
		if note {
			p.noteH = lineHeight(s.Detail)
		}
		if h.Meter != nil {
			p.meterH = max(int(math.Round(s.Body*0.35)), 4)
		}
		add := func(height, space int) {
			if height <= 0 {
				return
			}
			if p.total > 0 {
				p.total += space
			}
			p.total += height
		}
		add(p.labelH, 0)
		add(p.valueH, p.gapLabel)
		add(p.capH, p.gapValue)
		for i := 0; i < details; i++ {
			space := p.gapDetail
			if i == 0 {
				space = p.gapValue
			}
			add(p.detailH, space)
		}
		add(p.noteH, p.gapDetail*2)
		add(p.meterH, p.gapMeter)
		return p, p.total
	}
	fitWidth := func(s Scale) int {
		return max(heroRowWidth(h, s), heroLinesWidth(h, s, caption, note, details))
	}
	cur := s
	// Shrink only the hero row to the available width while the body, detail
	// and caption roles stay at the floor. This keeps content when a taller
	// cell raises the height-capped Hero role.
	tryHeroRow := func() (Scale, bool) {
		cand := cur.Scaled(floor)
		if heroLinesWidth(h, cand, caption, note, details) > r.Dx() {
			return Scale{}, false
		}
		for i := 0; i < 8 && heroRowWidth(h, cand) > r.Dx(); i++ {
			rowW := heroRowWidth(h, cand)
			factor := float64(r.Dx()) / float64(rowW)
			if factor >= 1 {
				break
			}
			cand.Hero *= factor
			if cand.Hero <= cand.Title {
				cand.Hero = cand.Title
				break
			}
		}
		if fitWidth(cand) > r.Dx() {
			return Scale{}, false
		}
		p2, total2 := layout(cand)
		if total2 > r.Dy() || p2.s.Hero < render.MinSize {
			return Scale{}, false
		}
		return cand, true
	}
	p, total := layout(s)
	for i := 0; i < 8; i++ {
		f := 1.0
		if total > r.Dy() {
			f = float64(r.Dy()) / float64(total)
		}
		// A line that is wider than the cell shrinks the type too. The
		// optional lines given by the caller count here, so more height
		// never drops a line that fits at a shorter height.
		if w := fitWidth(cur); w > r.Dx() {
			f = min(f, float64(r.Dx())/float64(w))
		}
		if f >= 1 {
			break
		}
		// Drop content before the type falls below the floor. A shorter
		// hero reads better than a page of tiny details. A width limit may
		// shrink only the hero row instead, keeping the other roles readable.
		if f < floor && (details > 0 || caption || note) {
			if details > 0 {
				if cand, ok := tryHeroRow(); ok {
					cur = cand
					p, total = layout(cur)
					break
				}
			}
			return heroPlan{}, false
		}
		cur = cur.Scaled(f)
		p, total = layout(cur)
	}
	if total <= 0 || total > r.Dy() || p.s.Hero < render.MinSize {
		return heroPlan{}, false
	}
	if fitWidth(p.s) > r.Dx() {
		return heroPlan{}, false
	}
	p.top = r.Min.Y + (r.Dy()-total)/2
	return p, true
}

// heroWidth is the width of the longest mandatory line a hero must draw: the
// label, the value with its badge and unit, the caption and the note. The
// caller adds the candidate details.
func heroWidth(h Hero, s Scale, caption, note bool) int {
	return max(heroRowWidth(h, s), heroLinesWidth(h, s, caption, note, len(h.Details)))
}

// heroRowWidth is the width of the value row with its badge and unit.
func heroRowWidth(h Hero, s Scale) int {
	if h.Badge != "" {
		w, _ := badgeBox(h.Badge, s)
		if h.Value != "" {
			w += gap(s.Hero) + valueWidth(h.Value, h.Unit, s.Hero, s.Detail, true, 0, 0)
		}
		return w
	}
	if h.Value != "" {
		return valueWidth(h.Value, h.Unit, s.Hero, s.Detail, true, 0, 0)
	}
	return 0
}

// heroLinesWidth is the width of the label, caption, note and given detail
// lines, without the hero value row.
func heroLinesWidth(h Hero, s Scale, caption, note bool, details int) int {
	w := 0
	if h.Label != "" {
		w = max(w, render.Measure(h.Label, s.Detail, true))
	}
	if caption && h.Caption != "" {
		w = max(w, render.Measure(h.Caption, s.Detail, false))
	}
	if note && h.Note != "" {
		w = max(w, render.Measure(h.Note, s.Detail, true))
	}
	for i := 0; i < min(details, len(h.Details)); i++ {
		w = max(w, render.Measure(h.Details[i], s.Detail, false))
	}
	return w
}

// drawHero draws a resolved hero.
func drawHero(dst *image.Paletted, r image.Rectangle, h Hero, p heroPlan) bool {
	y := p.top
	if p.labelH > 0 {
		drawLine(dst, h.Label, r, y, p.s.Detail, true, render.Black, h.Align)
		y += p.labelH
	}
	if p.valueH > 0 {
		if p.labelH > 0 {
			y += p.gapLabel
		}
		if p.badgeW > 0 {
			rowW := p.badgeW
			if h.Value != "" {
				rowW += p.gapValue + valueWidth(h.Value, h.Unit, p.s.Hero, p.s.Detail, true, 0, 0)
			}
			x := r.Min.X
			switch h.Align {
			case render.Center:
				x = r.Min.X + (r.Dx()-rowW)/2
			case render.Right:
				x = r.Max.X - rowW
			}
			top := y + (p.valueH-p.badgeH)/2
			drawBadgeAt(dst, image.Rect(x, top, x+p.badgeW, top+p.badgeH), h.Badge, heroBadgeSize(p.s))
			if h.Value != "" {
				x += p.badgeW + p.gapValue
				drawValue(dst, image.Rect(x, y, x+rowW-p.badgeW-p.gapValue, y+p.valueH),
					y, p.valueH, h.Value, h.Unit, p.s.Hero, p.s.Detail,
					true, render.Black, render.Left, 0)
			}
		} else {
			drawValue(dst, r, y, p.valueH, h.Value, h.Unit, p.s.Hero, p.s.Detail,
				true, render.Black, h.Align, 0)
		}
		y += p.valueH
	}
	if p.showCap {
		y += p.gapValue
		drawLine(dst, h.Caption, r, y, p.s.Detail, false, render.Black, h.Align)
		y += p.capH
	}
	for i := 0; i < p.details; i++ {
		if i == 0 {
			y += p.gapValue
		} else {
			y += p.gapDetail
		}
		drawLine(dst, h.Details[i], r, y, p.s.Detail, false, Muted(dst), h.Align)
		y += p.detailH
	}
	if p.showNote {
		y += p.gapDetail * 2
		drawLine(dst, h.Note, r, y, p.s.Detail, true, render.Black, h.Align)
		y += p.noteH
	}
	if p.meterH > 0 && h.Meter != nil {
		y += p.gapMeter
		DrawMeter(dst, image.Rect(r.Min.X, y, r.Max.X, y+p.meterH), *h.Meter, p.rule)
	}
	return true
}
