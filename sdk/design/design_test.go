package design

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/render"
)

// ink counts the pixels that are not white.
func ink(img *image.Paletted) int {
	n := 0
	for _, p := range img.Pix {
		if int(p) != len(img.Palette)-1 {
			n++
		}
	}
	return n
}

func TestNewScale(t *testing.T) {
	s := NewScale(20, 300)
	if s.Tiny != 11 || s.Micro != 14 || s.Detail != 17 || s.Body != 20 || s.Title != 25 || s.Hero != 52 {
		t.Fatalf("unexpected scale: %+v", s)
	}
	short := NewScale(20, 80)
	if short.Hero != 33.6 {
		t.Fatalf("hero not capped by the cell: %v", short.Hero)
	}
	if short.Micro != s.Micro || short.Body != s.Body {
		t.Fatalf("the cell height changed a role other than hero: %+v", short)
	}
	tiny := NewScale(1, 1)
	if tiny.Tiny < render.MinSize || tiny.Micro < render.MinSize || tiny.Detail < render.MinSize ||
		tiny.Body < render.MinSize || tiny.Title < render.MinSize || tiny.Hero < render.MinSize {
		t.Fatalf("a role fell below the minimum: %+v", tiny)
	}
	if half := s.Scaled(0.5); half.Hero < half.Title || half.Hero > s.Hero || half.Body != 10 {
		t.Fatalf("unexpected scaled scale: %+v", half)
	}
}

func TestTileDropsDetailFirst(t *testing.T) {
	tile := Tile{Label: "PV", Value: "9,7", Unit: "kW", Detail: "detail"}
	s := NewScale(20, 200)
	if p, ok := planTile(tile, image.Rect(0, 0, 200, 200), s); !ok || !p.showDetail || !p.showValue {
		t.Fatalf("tall tile: %+v ok=%v", p, ok)
	}
	p, ok := planTile(tile, image.Rect(0, 0, 200, 42), s)
	if !ok || p.showDetail || !p.showValue {
		t.Fatalf("short tile: %+v ok=%v", p, ok)
	}
	p, ok = planTile(tile, image.Rect(0, 0, 200, 24), s)
	if !ok || p.showDetail || p.showLabel || !p.showValue {
		t.Fatalf("very short tile: %+v ok=%v", p, ok)
	}
	if _, ok := planTile(tile, image.Rect(0, 0, 200, 2), s); ok {
		t.Fatal("a two-pixel tile has room for a value")
	}
}

// A short tile keeps the value primary: the label uses Micro and the value
// stays above it. A tall tile puts the Detail label above the Title value.
func TestTileHierarchyFollowsTheCell(t *testing.T) {
	sticky := NewScale(16*236.0/72, 56)
	stickyTile := Tile{Label: "PV", Value: "9,7", Unit: "kW"}
	p, ok := planTile(stickyTile, image.Rect(0, 0, 170, 56), sticky)
	if !ok || p.showLabel || p.valueSize < sticky.Detail {
		t.Fatalf("sticky tile: %+v ok=%v, want a value at least the detail role", p, ok)
	}

	// The Sticky Übersicht tile is 190 x 75 after the reduced internal gap. It
	// keeps a Tiny label above a larger value.
	overview := NewScale(16*236.0/72, 75)
	p, ok = planTile(stickyTile, image.Rect(0, 0, 190, 75), overview)
	if !ok || !p.showLabel || p.labelSize != overview.Tiny || p.valueSize <= p.labelSize {
		t.Fatalf("sticky overview tile: %+v ok=%v, want a tiny label below the value", p, ok)
	}

	e1001 := NewScale(16*1.40625*125.0/72, 71)
	p, ok = planTile(stickyTile, image.Rect(0, 0, 170, 71), e1001)
	if !ok || !p.showLabel || p.labelSize != e1001.Micro || p.valueSize <= p.labelSize {
		t.Fatalf("e1001 tile: %+v ok=%v, want a micro label below the value", p, ok)
	}

	tall := NewScale(16*236.0/72, 200)
	p, ok = planTile(stickyTile, image.Rect(0, 0, 170, 200), tall)
	if !ok || !p.showLabel || p.labelSize != tall.Detail || p.valueSize != tall.Title {
		t.Fatalf("tall tile: %+v ok=%v, want a detail label and the title value", p, ok)
	}

	// The e1003 site tile is tall: Detail label, Title value.
	e1003 := NewScale(16*1.59375*227.0/72, 238)
	p, ok = planTile(stickyTile, image.Rect(0, 0, 400, 238), e1003)
	if !ok || !p.showLabel || p.labelSize != e1003.Detail || p.valueSize != e1003.Title {
		t.Fatalf("e1003 tile: %+v ok=%v, want a detail label and the title value", p, ok)
	}
}

// The label drops before the value shrinks below its floor. The detail drops
// first, so a short tile never shows a huge label over a tiny value.
func TestTileDropsTheLabelBeforeTheValueFloor(t *testing.T) {
	s := NewScale(16*236.0/72, 72)
	tile := Tile{Label: "PV", Value: "9,7", Unit: "kW", Detail: "solar"}
	p, ok := planTile(tile, image.Rect(0, 0, 170, 72), s)
	if !ok || p.showDetail {
		t.Fatalf("short tile: %+v ok=%v, want no detail", p, ok)
	}
	if p.showLabel && p.valueSize < p.labelSize*1.1 {
		t.Fatalf("label %v over a value of %v", p.labelSize, p.valueSize)
	}
	if p.valueSize < s.Detail {
		t.Fatalf("value %v fell below the readable floor %v", p.valueSize, s.Detail)
	}
	// A 72 px tile at the Sticky scale has no room for a label and a value
	// above 1.1 times it, so only the value stays.
	if p.showLabel {
		t.Fatalf("a 72 px Sticky tile kept a label: %+v", p)
	}
}

// A tile without a value drops its detail before it gives up.
func TestTileDropsDetailWithoutAValue(t *testing.T) {
	s := NewScale(20, 35)
	p, ok := planTile(Tile{Label: "Status", Detail: "offline"}, image.Rect(0, 0, 200, 35), s)
	if !ok || !p.showLabel || p.showDetail {
		t.Fatalf("label with detail: %+v ok=%v, want the label without the detail", p, ok)
	}
}

func TestTilesDraw(t *testing.T) {
	img := render.NewCanvas(400, 200, 4)
	tiles := []Tile{
		{Label: "PV", Value: "9,7", Unit: "kW", Detail: "solar"},
		{Label: "Haus", Value: "1,1", Unit: "kW"},
		{Label: "Netz", Value: "3,1", Unit: "kW", Trend: 1},
		{Label: "Akku", Value: "81", Unit: "%", Detail: "lädt"},
	}
	if !Tiles(img, img.Rect, tiles, NewScale(20, 100), TileOptions{Columns: 2, Divider: true, Gap: 8, Rule: 1}) {
		t.Fatal("tiles did not draw")
	}
	if ink(img) == 0 {
		t.Fatal("tiles left the canvas empty")
	}
	if Tiles(img, image.Rect(0, 0, 400, 200), nil, NewScale(20, 200), TileOptions{}) {
		t.Fatal("an empty list drew")
	}
}

func TestHeroDropsDetails(t *testing.T) {
	h := Hero{
		Label:   "Diesel · €/l",
		Value:   "1,769",
		Caption: "Freie Tankstelle",
		Details: []string{"1,6 km · offen", "unverändert seit 23:54", "third"},
		Note:    "Kein Regen heute",
		Meter:   &Meter{Fraction: 0.6},
		Rule:    1,
	}
	s := NewScale(20, 300)
	if p, ok := planHero(h, image.Rect(0, 0, 400, 300), s, 3, true, true); !ok || p.details != 3 {
		t.Fatalf("tall hero: %+v ok=%v", p, ok)
	}
	p, ok := planHero(h, image.Rect(0, 0, 400, 80), s, 3, true, true)
	if ok && p.details == 3 {
		t.Fatalf("short hero kept every detail: %+v", p)
	}
	img := render.NewCanvas(400, 80, 4)
	if !DrawHero(img, img.Rect, h, s) {
		t.Fatal("hero did not draw")
	}
	if ink(img) == 0 {
		t.Fatal("hero left the canvas empty")
	}
}

func TestHeroKeepsOneDetailInACurrentWidget(t *testing.T) {
	h := Hero{
		Value:   "12,4",
		Unit:    "°C",
		Caption: "Teilweise bewölkt",
		Details: []string{"gefühlt 11° · Wind 3 · 16°/7°"},
		Note:    "Regen bis 06:00",
	}
	s := NewScale(27.8, 164)
	if p, ok := planHero(h, image.Rect(0, 0, 384, 164), s, 1, true, true); !ok || p.details != 1 {
		t.Fatalf("current hero: %+v ok=%v", p, ok)
	}
}

func TestHeroFitsOneDetailInAShortCell(t *testing.T) {
	h := Hero{
		Label:   "Diesel · €/l",
		Value:   "1,769",
		Caption: "Freie Tankstelle",
		Details: []string{"1,6 km · offen · unverändert seit 23:54"},
	}
	s := NewScale(27.8, 104)
	if p, ok := planHero(h, image.Rect(0, 0, 384, 104), s, 1, true, false); !ok || p.details != 1 {
		t.Fatalf("short fuel hero: %+v ok=%v", p, ok)
	}
	img := render.NewCanvas(400, 120, 4)
	if !DrawHero(img, image.Rect(8, 8, 392, 112), h, s) {
		t.Fatal("short fuel hero did not draw")
	}
}

func TestHeroDropsWideDetailBeforeEllipsis(t *testing.T) {
	h := Hero{
		Value:   "12,4",
		Unit:    "°C",
		Caption: "Teilweise bewölkt",
		Details: []string{"Wind 3", "ein sehr langer optionaler Detailtext der nicht passt"},
		Note:    "Regen ab 18:00",
	}
	s := NewScale(20, 200)
	r := image.Rect(0, 0, 200, 200)
	if p, ok := planHero(h, r, s, 2, true, true); ok && p.details == 2 {
		t.Fatalf("a detail wider than the cell fit: %+v", p)
	}
	p, ok := planHero(h, r, s, 1, true, true)
	if !ok || p.details != 1 {
		t.Fatalf("the first detail did not survive: %+v ok=%v", p, ok)
	}
	img := render.NewCanvas(200, 200, 4)
	if !DrawHero(img, r, h, s) || ink(img) == 0 {
		t.Fatal("a hero with a wide second detail left the canvas empty")
	}
}

func TestHeroDropsATooWideFirstDetail(t *testing.T) {
	h := Hero{
		Value:   "12,4",
		Unit:    "°C",
		Caption: "Teilweise bewölkt",
		Details: []string{"ein sehr langer erster Detailtext der nicht passt", "Wind 3"},
		Note:    "Regen ab 18:00",
	}
	s := NewScale(20, 200)
	r := image.Rect(0, 0, 200, 200)
	if _, ok := planHero(h, r, s, 1, true, true); ok {
		t.Fatal("a too-wide first detail fit")
	}
	p, ok := planHero(h, r, s, 0, true, true)
	if !ok || p.details != 0 {
		t.Fatalf("the hero did not drop the first detail: %+v ok=%v", p, ok)
	}
	img := render.NewCanvas(200, 200, 4)
	if !DrawHero(img, r, h, s) || ink(img) == 0 {
		t.Fatal("a hero with a too-wide first detail left the canvas empty")
	}
}

func TestHeroShrinksForTheNote(t *testing.T) {
	h := Hero{
		Value:   "12,4",
		Unit:    "°C",
		Caption: "Teilweise bewölkt",
		Note:    "Regen ab 18:00, ca. 3 h",
	}
	s := NewScale(40, 300)
	r := image.Rect(0, 0, 300, 300)
	p, ok := planHero(h, r, s, 0, true, true)
	if !ok {
		t.Fatal("the hero did not shrink for a wide note")
	}
	if w := render.Measure(h.Note, p.s.Detail, true); w > r.Dx() {
		t.Fatalf("the note is %d px wide in a %d px cell", w, r.Dx())
	}
	if p.s.Hero > s.Hero {
		t.Fatalf("the hero grew beyond the display scale: %v > %v", p.s.Hero, s.Hero)
	}
}

// The Sticky Übersicht hero keeps its condition and the next event. Its text
// area beside the 123 px icon is 238 x 142 px; the optional details drop first.
func TestHeroKeepsConditionAndNoteOnTheStickyOverview(t *testing.T) {
	h := Hero{
		Value:       "12,4",
		Unit:        "°C",
		Caption:     "Teilweise bewölkt",
		Details:     []string{"gefühlt 11° · Wind 3", "16°/7°"},
		Note:        "Schnee ab 01:00, ca. 3 h",
		KeepCaption: true,
	}
	s := NewScale(16*236.0/72, 142)
	r := image.Rect(0, 0, 238, 142)
	p, ok := planHeroFloor(h, r, s, 0, true, true, 0)
	if !ok || !p.showCap || !p.showNote || p.details != 0 {
		t.Fatalf("sticky hero: %+v ok=%v, want the condition and the note without details", p, ok)
	}
	img := render.NewCanvas(238, 142, 4)
	if !DrawHero(img, img.Rect, h, s) || ink(img) == 0 {
		t.Fatal("the sticky hero did not draw")
	}
}

// The e1001 Familie page gives departures/next a short cell. At a body of
// 29.6 px its caption (the departure time) fits only below the usual floor.
// KeepCaption holds the caption without a note and shrinks the value.
func TestHeroKeepsCaptionWithoutANote(t *testing.T) {
	h := Hero{
		Label:       "Linie R50",
		Value:       "Paderborn Hbf",
		Caption:     "in 12 min · 14:35",
		KeepCaption: true,
	}
	s := NewScale(29.6, 70)
	r := image.Rect(0, 0, 460, 70)
	if _, ok := planHero(h, r, s, 0, true, false); ok {
		t.Fatal("the hero fit its caption at the usual floor")
	}
	p, ok := planHeroFloor(h, r, s, 0, true, false, 0)
	if !ok || !p.showCap || p.s.Hero >= s.Hero*heroFitFloor {
		t.Fatalf("short caption hero: %+v ok=%v, want the caption below the floor", p, ok)
	}
	img := render.NewCanvas(460, 70, 4)
	if !DrawHero(img, img.Rect, h, s) || ink(img) == 0 {
		t.Fatal("the short caption hero did not draw")
	}
}

// DrawHeroFit reports whether every optional hero line was drawn.
func TestHeroFitReportsComplete(t *testing.T) {
	h := Hero{
		Value:   "12,4",
		Unit:    "°C",
		Caption: "Teilweise bewölkt",
		Details: []string{"über Oesterholz, Schule 15:13"},
	}
	s := NewScale(20, 200)
	img := render.NewCanvas(400, 200, 4)
	if drawn, complete := DrawHeroFit(img, img.Rect, h, s); !drawn || !complete {
		t.Fatalf("large hero: drawn=%v complete=%v", drawn, complete)
	}
	img = render.NewCanvas(200, 40, 4)
	if drawn, complete := DrawHeroFit(img, img.Rect, h, s); !drawn || complete {
		t.Fatalf("short hero: drawn=%v complete=%v", drawn, complete)
	}
}

// A taller cell must keep hero details when the height-capped Hero role grows.
func TestHeroKeepsDetailsWhenTheScaleCapGrows(t *testing.T) {
	h := Hero{
		Badge:       "355",
		Value:       "Schlangen, Wagenhalle",
		Caption:     "in 50 min · ab 21:09",
		Details:     []string{"über Oesterholz, Schule 21:18 · an 21:27 +5", "+5 min"},
		KeepCaption: true,
	}
	for _, height := range []int{132, 169, 479} {
		s := NewScale(29.6, height)
		p, ok := planHero(h, image.Rect(0, 0, 460, height), s, 2, true, false)
		if !ok || p.details != 2 {
			t.Fatalf("height %d dropped detail: %+v ok=%v", height, p, ok)
		}
	}
}

// A taller cell must not drop a detail that fits at a shorter height. The
// width stays 200 px; the shorter cell shrinks the type enough to fit the
// detail, while the taller cell would draw it only if the type shrinks for it.
func TestHeroKeepsDetailWhenTheCellGrowsTaller(t *testing.T) {
	h := Hero{
		Value:   "12,4",
		Unit:    "°C",
		Caption: "Teilweise bewölkt",
		Details: []string{"über Oesterholz, Schule 15:13"},
	}
	s := NewScale(20, 200)
	short := image.Rect(0, 0, 200, 90)
	tall := image.Rect(0, 0, 200, 150)
	ps, ok := planHero(h, short, s, 1, true, false)
	if !ok || ps.details != 1 {
		t.Fatalf("short cell dropped detail: %+v ok=%v", ps, ok)
	}
	pt, ok := planHero(h, tall, s, 1, true, false)
	if !ok || pt.details != 1 {
		t.Fatalf("tall cell dropped detail: %+v ok=%v", pt, ok)
	}
	img := render.NewCanvas(200, 150, 4)
	if !DrawHero(img, img.Rect, h, s) || ink(img) == 0 {
		t.Fatal("tall hero did not draw")
	}
}

// The e1001 Familie page gives departures/next a 460 x 72 px inner cell. The
// line number is a filled badge before the destination, so the caption fits
// near the full role size and the badge shares the value row.
func TestHeroBadgeBeforeTheValue(t *testing.T) {
	h := Hero{
		Badge:       "R50",
		Value:       "Paderborn Hbf",
		Caption:     "in 12 min · 14:35",
		KeepCaption: true,
	}
	s := NewScale(29.6, 72)
	r := image.Rect(0, 0, 460, 72)
	p, ok := planHeroFloor(h, r, s, 0, true, false, 0)
	if !ok || !p.showCap || p.badgeW <= 0 || p.badgeH <= 0 || p.s.Hero >= s.Hero {
		t.Fatalf("badge hero: %+v ok=%v", p, ok)
	}
	if p.badgeH < lineHeight(p.s.Body) || p.valueH < p.badgeH {
		t.Fatalf("badge box %d x %d does not fit the %d px row", p.badgeH, p.badgeW, p.valueH)
	}
	img := render.NewCanvas(460, 72, 4)
	if !DrawHero(img, r, h, s) || ink(img) == 0 {
		t.Fatal("the badge hero did not draw")
	}
	if DrawHero(render.NewCanvas(460, 11, 4), image.Rect(0, 0, 460, 11), h, NewScale(29.6, 11)) {
		t.Fatal("a hero that keeps its caption drew without the caption")
	}
	top := r.Min.Y + (r.Dy()-p.total)/2 + (p.valueH-p.badgeH)/2
	box := image.Rect(r.Min.X, top, r.Min.X+p.badgeW, top+p.badgeH)
	inner := box.Inset(max(2, p.badgeH/3))
	black, white := 0, 0
	for y := inner.Min.Y; y < inner.Max.Y; y++ {
		for x := inner.Min.X; x < inner.Max.X; x++ {
			switch img.ColorIndexAt(x, y) {
			case 0:
				black++
			case uint8(len(img.Palette) - 1):
				white++
			}
		}
	}
	if black == 0 || white == 0 {
		t.Fatalf("badge inner box has %d black and %d white pixels, want a filled box with white text", black, white)
	}
}

// The hero badge follows the value size and never falls below the body role.
func TestHeroBadgeScalesWithTheValue(t *testing.T) {
	large := NewScale(28, 400)
	p, ok := planHeroFloor(Hero{Badge: "1", Value: "Rathaus", Caption: "in 5 min"},
		image.Rect(0, 0, 600, 400), large, 0, true, false, heroFitFloor)
	if !ok {
		t.Fatal("large hero did not plan")
	}
	wantW, wantH := badgeBoxAt("1", heroBadgeSize(large))
	if p.badgeW != wantW || p.badgeH != wantH {
		t.Fatalf("badge = %dx%d, want %dx%d", p.badgeW, p.badgeH, wantW, wantH)
	}
	if wantH <= lineHeight(large.Body) {
		t.Fatalf("hero badge %d px high, want more than the body role %d px", wantH, lineHeight(large.Body))
	}
	short := large.Scaled(0.5)
	if got, want := heroBadgeSize(short), heroBadgeSize(large)/2; math.Abs(got-want) > 0.01 {
		t.Errorf("half-scale badge size %v, want %v", got, want)
	}
	tiny := NewScale(28, 40)
	if got, body := heroBadgeSize(tiny), tiny.Body; got != body {
		t.Errorf("small hero badge size %v, want the body role %v", got, body)
	}
}

func TestValueSizesStayWithinTheScale(t *testing.T) {
	s := NewScale(20, 400)
	p, ok := planTile(Tile{Label: "PV", Value: "9,7", Unit: "kW"}, image.Rect(0, 0, 300, 300), s)
	if !ok || p.valueSize > s.Title {
		t.Fatalf("a tile value grew beyond the title role: %+v ok=%v", p, ok)
	}
	half := s.Scaled(0.5)
	if half.Title > s.Title || half.Hero > s.Hero {
		t.Fatalf("a scaled role grew: %+v above %+v", half, s)
	}
}

func points(n int, base float64) []Point {
	out := make([]Point, n)
	start := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	for i := range out {
		out[i] = Point{At: start.Add(time.Duration(i) * time.Hour), Value: base + float64(i%5)}
	}
	return out
}

func TestTrendDraws(t *testing.T) {
	from := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	pts := points(24, 5)
	for _, style := range []SeriesStyle{Line, Area, Step, Bars} {
		for _, levels := range []int{2, 4} {
			img := render.NewCanvas(400, 200, levels)
			ok := DrawTrend(img, img.Rect, Trend{
				From: from, To: to,
				Series: []Series{{Points: pts, Style: style, Halo: style == Line}},
				Axis:   true, Grid: style == Step,
				Label: "Temperatur", Current: "12,4 °C",
				Format: func(v float64) string { return defaultFormat(v) },
			}, NewScale(20, 200))
			if !ok {
				t.Fatalf("style %d levels %d did not draw", style, levels)
			}
			if ink(img) == 0 {
				t.Fatalf("style %d levels %d left the canvas empty", style, levels)
			}
		}
	}
	img := render.NewCanvas(400, 200, 4)
	if DrawTrend(img, img.Rect, Trend{}, NewScale(20, 200)) {
		t.Fatal("an empty trend drew")
	}
	if !DrawTrend(img, img.Rect, Trend{
		From: from, To: to,
		Series: []Series{{Points: []Point{{At: from.Add(time.Hour), Value: 3}}, Style: Line}},
	}, NewScale(20, 200)) {
		t.Fatal("a single point did not draw")
	}
}

func TestExtrema(t *testing.T) {
	from := time.Date(2026, 11, 21, 6, 0, 0, 0, time.UTC)
	pts := []Point{{At: from, Value: 4}, {At: from.Add(time.Hour), Value: 9}, {At: from.Add(2 * time.Hour), Value: 3}}
	low, high, ok := Extrema(pts)
	if !ok || low.Value != 3 || high.Value != 9 || low.At != pts[2].At {
		t.Fatalf("extrema: low %+v high %+v ok %v", low, high, ok)
	}
	if _, _, ok := Extrema(nil); ok {
		t.Fatal("an empty series has extrema")
	}
	format := func(v float64) string { return defaultFormat(v) }
	if got := ExtremaMarks("none", pts, format); got != nil {
		t.Fatalf("a mark mode of none returned %v", got)
	}
	if got := ExtremaMarks("max", pts, format); len(got) != 1 || got[0].Label != "9" {
		t.Fatalf("max marks: %+v", got)
	}
	if got := ExtremaMarks("both", pts, format); len(got) != 2 || got[1].Label != "9" {
		t.Fatalf("both marks: %+v", got)
	}
}

func TestTrendMarks(t *testing.T) {
	from := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	pts := []Point{
		{At: from.Add(time.Hour), Value: 3},
		{At: from.Add(12 * time.Hour), Value: 21},
		{At: from.Add(23 * time.Hour), Value: 4},
	}
	trend := Trend{
		From: from, To: from.Add(24 * time.Hour),
		Series: []Series{{Points: pts, Style: Line, Width: 2}},
		Marks:  ExtremaMarks("both", pts, func(v float64) string { return defaultFormat(v) }),
	}
	img := render.NewCanvas(400, 200, 2)
	if !DrawTrend(img, img.Rect, trend, NewScale(20, 200)) {
		t.Fatal("a trend with marks did not draw")
	}
	if ink(img) == 0 {
		t.Fatal("a trend with marks left the canvas empty")
	}
	// A mark outside the plot is not drawn.
	if DrawMark(img, image.Rect(0, 0, 10, 10), image.Pt(20, 5), "9", 8) {
		t.Fatal("a mark outside the plot drew")
	}
	// A label that does not fit drops; the dot stays.
	if _, _, ok := markPlacement(nil, image.Rect(0, 0, 14, 60), image.Pt(7, 30), "210", 12, nil); ok {
		t.Fatal("a label wider than the plot fit")
	}
	narrow := render.NewCanvas(14, 60, 2)
	if !DrawMark(narrow, narrow.Rect, image.Pt(7, 30), "210", 12) || ink(narrow) == 0 {
		t.Fatal("a narrow mark dropped its dot")
	}
}

func TestTrendSizes(t *testing.T) {
	title, axis := trendSizes(44, 36, 480)
	if title != 44 || axis != 36 {
		t.Fatalf("a tall cell changed the scale: title %v axis %v", title, axis)
	}
	title, axis = trendSizes(44, 36, 90)
	if title != 14.4 || axis != 10.08 {
		t.Fatalf("a short cell: title %v axis %v", title, axis)
	}
	if title, axis := trendSizes(1, 1, 10); title < render.MinSize || axis < render.MinSize {
		t.Fatalf("a tiny cell fell below the minimum: title %v axis %v", title, axis)
	}
}

func TestTrendFollowsTheBodyScale(t *testing.T) {
	from := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	trend := Trend{
		From: from, To: from.Add(24 * time.Hour),
		Series: []Series{{Points: points(24, 5), Style: Line}},
		Axis:   true,
		Label:  "Temperatur", Current: "12,4 °C",
	}
	yValues := []float64{5, 11, 17}
	for _, tc := range []struct {
		name          string
		width, height int
	}{
		{"tall", 400, 200},
		{"short", 400, 80},
	} {
		small := planTrendForTest(t, trend, image.Rect(0, 0, tc.width, tc.height), NewScale(16, tc.height), yValues)
		large := planTrendForTest(t, trend, image.Rect(0, 0, tc.width*2, tc.height*2), NewScale(32, tc.height*2), yValues)
		if small.title != large.title || small.axis != large.axis ||
			small.ticks != large.ticks || small.legend != large.legend {
			t.Errorf("%s: chrome differs: 100 %% %+v, 200 %% %+v", tc.name, small, large)
		}
		if math.Abs(large.titleSize-2*small.titleSize) > 1e-9 ||
			math.Abs(large.axisSize-2*small.axisSize) > 1e-9 {
			t.Errorf("%s: type did not scale: 100 %% %v/%v, 200 %% %v/%v",
				tc.name, small.titleSize, small.axisSize, large.titleSize, large.axisSize)
		}
	}
	// The mark dot follows the plot height, not the text scale.
	if got := markDot(image.Rect(0, 0, 100, 800)); got != 10 {
		t.Errorf("mark dot in an 800 px plot = %d, want 10", got)
	}
}

func planTrendForTest(t *testing.T, trend Trend, r image.Rectangle, s Scale, yValues []float64) trendPlan {
	t.Helper()
	p, ok := planTrend(trend, r, s, yValues, defaultFormat)
	if !ok {
		t.Fatalf("the trend did not plan in %v", r)
	}
	return p
}

func TestTrendMarginsFollowTheBodyScale(t *testing.T) {
	small := NewScale(16, 200)
	large := NewScale(32, 400)
	if got := trendLabelMin(small); got != 40 {
		t.Errorf("title column at a body of 16 px = %d, want 40", got)
	}
	if got := trendLabelMin(large); got != 80 {
		t.Errorf("title column at a body of 32 px = %d, want 80", got)
	}
	if got := trendAxisGutter(small); got != 6 {
		t.Errorf("axis gutter at a body of 16 px = %d, want 6", got)
	}
	if got := trendAxisGutter(large); got != 12 {
		t.Errorf("axis gutter at a body of 32 px = %d, want 12", got)
	}
	_, axisSmall := trendSizes(small.Detail, small.Micro, 200)
	_, axisLarge := trendSizes(large.Detail, large.Micro, 400)
	if got := trendTickGap(axisSmall); got != 3 {
		t.Errorf("tick gap at a body of 16 px = %d, want 3", got)
	}
	if got := trendTickGap(axisLarge); got != 6 {
		t.Errorf("tick gap at a body of 32 px = %d, want 6", got)
	}
	if got := trendTickGap(render.MinSize); got != trendTickGapMin {
		t.Errorf("tick gap at the smallest text = %d, want the %d px floor", got, trendTickGapMin)
	}
}

func TestTrendTitleAndAxisDoNotOverlap(t *testing.T) {
	from := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	trend := Trend{
		From: from, To: from.Add(24 * time.Hour),
		Series: []Series{{Points: points(24, 5), Style: Line}},
		Axis:   true,
		Label:  "Temperatur (°C)",
	}
	for _, tc := range []struct {
		name          string
		width, height int
		base          float64
	}{
		{"e1001", 800, 148, 39.2},
		{"e1003", 1844, 470, 80.2},
		{"wide", 600, 160, 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := image.Rect(0, 0, tc.width, tc.height)
			p, ok := planTrend(trend, r, NewScale(tc.base, tc.height),
				[]float64{5, 11, 17}, defaultFormat)
			if !ok || !p.title || !p.axis {
				t.Fatalf("title and axis did not fit: %+v ok=%v", p, ok)
			}
			if p.plot.Min.Y-p.overhang < r.Min.Y+p.titleH+2 {
				t.Fatalf("the top label reaches into the title: plot %d overhang %d title %d",
					p.plot.Min.Y, p.overhang, p.titleH)
			}
		})
	}
}

func TestTrendPlanDropsChromeInOrder(t *testing.T) {
	from := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	trend := Trend{
		From: from, To: from.Add(24 * time.Hour),
		Series: []Series{{Points: points(24, 5), Style: Line}},
		Axis:   true,
		Label:  "Temperatur",
		Legend: []LegendItem{{Label: "Regen %"}, {Label: "Schnee %"}, {Label: "beides %"}},
	}
	s := NewScale(20, 200)
	yValues := []float64{5, 11, 17}
	p, ok := planTrend(trend, image.Rect(0, 0, 800, 200), s, yValues, defaultFormat)
	if !ok || !p.title || !p.axis || !p.ticks || !p.legend {
		t.Fatalf("a tall wide cell dropped chrome: %+v ok=%v", p, ok)
	}
	p, ok = planTrend(trend, image.Rect(0, 0, 300, 200), s, yValues, defaultFormat)
	if !ok || !p.title || !p.axis || !p.ticks || p.legend {
		t.Fatalf("the legend did not drop first: %+v ok=%v", p, ok)
	}
	p, ok = planTrend(trend, image.Rect(0, 0, 400, 43), s, yValues, defaultFormat)
	if !ok || !p.title || !p.axis || p.ticks || p.legend {
		t.Fatalf("the ticks did not drop next: %+v ok=%v", p, ok)
	}
	p, ok = planTrend(trend, image.Rect(0, 0, 400, 32), s, yValues, defaultFormat)
	if !ok || !p.title || p.axis || p.ticks || p.legend {
		t.Fatalf("the value labels did not drop before the title: %+v ok=%v", p, ok)
	}
	p, ok = planTrend(trend, image.Rect(0, 0, 400, 28), s, yValues, defaultFormat)
	if !ok || p.title || p.axis || p.ticks || p.legend {
		t.Fatalf("the title did not drop last: %+v ok=%v", p, ok)
	}
}

func TestTrendPlotMinimum(t *testing.T) {
	from := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	trend := Trend{
		From: from, To: from.Add(24 * time.Hour),
		Series: []Series{{Points: points(24, 5), Style: Line}},
	}
	s := NewScale(20, 200)
	yValues := []float64{5, 11, 17}
	if _, ok := planTrend(trend, image.Rect(0, 0, 19, 200), s, yValues, defaultFormat); ok {
		t.Fatal("a plot 19 px wide drew")
	}
	if _, ok := planTrend(trend, image.Rect(0, 0, 200, 19), s, yValues, defaultFormat); ok {
		t.Fatal("a plot 19 px high drew")
	}
	if _, ok := planTrend(trend, image.Rect(0, 0, 20, 20), s, yValues, defaultFormat); !ok {
		t.Fatal("a plot of 20 x 20 px did not draw")
	}
}

func TestTrendTitleWithoutAxis(t *testing.T) {
	from := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	trend := Trend{
		From: from, To: from.Add(24 * time.Hour),
		Series: []Series{{Points: points(24, 5), Style: Line}},
		Label:  "Temperatur",
	}
	r := image.Rect(0, 0, 400, 200)
	p, ok := planTrend(trend, r, NewScale(20, 200), []float64{5, 11, 17}, defaultFormat)
	if !ok || !p.title || p.axis || p.ticks || p.overhang != 0 {
		t.Fatalf("a title without an axis: %+v ok=%v", p, ok)
	}
	if p.plot.Min.Y != r.Min.Y+p.titleH+2 {
		t.Fatalf("the title without an axis left an overhang: plot %d title %d", p.plot.Min.Y, p.titleH)
	}
	img := render.NewCanvas(400, 200, 4)
	if !DrawTrend(img, r, trend, NewScale(20, 200)) || ink(img) == 0 {
		t.Fatal("a title without an axis left the canvas empty")
	}
}

func TestTrendLegendWithoutTitleOrCurrent(t *testing.T) {
	from := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	trend := Trend{
		From: from, To: from.Add(24 * time.Hour),
		Series: []Series{{Points: points(24, 5), Style: Line}},
		Legend: []LegendItem{{Label: "Regen %"}, {Label: "Schnee %"}},
	}
	r := image.Rect(0, 0, 800, 200)
	p, ok := planTrend(trend, r, NewScale(20, 200), []float64{5, 11, 17}, defaultFormat)
	if !ok || !p.title || !p.legend || p.axis || p.ticks {
		t.Fatalf("a legend without a title or current value: %+v ok=%v", p, ok)
	}
	img := render.NewCanvas(800, 200, 4)
	if !DrawTrend(img, r, trend, NewScale(20, 200)) || ink(img) == 0 {
		t.Fatal("a legend without a title or current value left the canvas empty")
	}
}

func TestMarkSeeksAFreePlace(t *testing.T) {
	img := render.NewCanvas(300, 120, 2)
	render.FillSolid(img, image.Rect(0, 55, 300, 66))
	plot := img.Rect
	box, free, ok := markPlacement(newMarkInk(img, plot), plot, image.Pt(150, 60), "12", 12, nil)
	if !ok || !free {
		t.Fatalf("a label beside a thick line: box %v free %v ok %v", box, free, ok)
	}
	if newMarkInk(img, plot).count(box) != 0 {
		t.Fatalf("the label at %v covers the series", box)
	}
	if box.Min.Y < 66 {
		t.Fatalf("a point in the lower half put its label above the line: %v", box)
	}
	// A point in the upper half prefers the place above it.
	box, _, ok = markPlacement(newMarkInk(img, plot), image.Rect(0, 0, 300, 200), image.Pt(150, 40), "12", 12, nil)
	if !ok || box.Max.Y > 40 {
		t.Fatalf("a point in the upper half put its label below: %v", box)
	}
}

func TestSparkline(t *testing.T) {
	img := render.NewCanvas(100, 30, 2)
	if !Sparkline(img, img.Rect, []float64{1, 2, 4, 3, 5}, Line, "") {
		t.Fatal("sparkline did not draw")
	}
	if ink(img) == 0 {
		t.Fatal("sparkline left the canvas empty")
	}
	if Sparkline(img, img.Rect, nil, Line, "") {
		t.Fatal("an empty sparkline drew")
	}
}

func TestSparklineSingleValue(t *testing.T) {
	for _, tc := range []struct {
		name  string
		style SeriesStyle
	}{
		{"line", Line},
		{"area", Area},
		{"bars", Bars},
	} {
		img := render.NewCanvas(100, 30, 2)
		if !Sparkline(img, img.Rect, []float64{5}, tc.style, "") {
			t.Fatalf("%s: one value did not draw", tc.name)
		}
		if ink(img) == 0 {
			t.Fatalf("%s: one value left the canvas empty", tc.name)
		}
	}
}

func TestMeter(t *testing.T) {
	img := render.NewCanvas(100, 20, 4)
	if !DrawMeter(img, img.Rect, Meter{Fraction: 0.5}, 1) {
		t.Fatal("meter did not draw")
	}
	if ink(img) == 0 {
		t.Fatal("meter left the canvas empty")
	}
	if !DrawMeter(img, img.Rect, Meter{Missing: true}, 1) {
		t.Fatal("missing meter did not draw")
	}
	if DrawMeter(img, image.Rect(0, 0, 2, 2), Meter{Fraction: 1}, 1) {
		t.Fatal("a tiny meter drew")
	}

	tick := render.NewCanvas(120, 40, 4)
	r := image.Rect(10, 10, 110, 30)
	if !DrawMeter(tick, r, Meter{Fraction: 0.5, Fill: "shade", Target: 0.5}, 2) {
		t.Fatal("target meter did not draw")
	}
	inner := r.Inset(3)
	x := inner.Min.X + inner.Dx()/2
	if tick.ColorIndexAt(x, r.Min.Y) != 0 || tick.ColorIndexAt(x, r.Max.Y-1) != 0 {
		t.Fatal("target tick does not reach both edges")
	}
	for y := 0; y < tick.Rect.Dy(); y++ {
		if tick.ColorIndexAt(x, y) == 0 && (y < r.Min.Y || y >= r.Max.Y) {
			t.Fatalf("target tick extends outside the meter at y=%d", y)
		}
	}
	for _, target := range []float64{-0.5, 0, 1, 1.5} {
		plain := render.NewCanvas(120, 40, 4)
		DrawMeter(plain, r, Meter{Fraction: 0.5, Target: target}, 2)
		if plain.ColorIndexAt(x, r.Min.Y) == 0 && plain.ColorIndexAt(x, r.Min.Y+1) == 0 && plain.ColorIndexAt(x, r.Min.Y+2) == 0 && plain.ColorIndexAt(x, r.Min.Y+3) == 0 {
			t.Fatalf("target %v drew a tick above the top wall", target)
		}
	}

	quarter := render.NewCanvas(120, 40, 4)
	DrawMeter(quarter, r, Meter{Target: 0.25}, 2)
	qx := inner.Min.X + int(math.Round(float64(inner.Dx())*0.25))
	want := qx - 1
	mid := (r.Min.Y + r.Max.Y) / 2
	found := -1
	for col := inner.Min.X; col < inner.Max.X; col++ {
		if quarter.ColorIndexAt(col, mid) == 0 && quarter.ColorIndexAt(col-1, mid) != 0 {
			found = col
			break
		}
	}
	if found < 0 {
		t.Fatal("quarter target drew no tick")
	}
	if found != want {
		t.Fatalf("quarter target tick starts at %d, want %d", found, want)
	}

	solid := render.NewCanvas(120, 40, 4)
	DrawMeter(solid, r, Meter{Fraction: 1, Fill: "solid", Target: 0.5}, 2)
	tx := x - 1
	gapLeft, gapRight := tx-1, tx+3
	if solid.ColorIndexAt(tx, mid) != 0 {
		t.Fatal("target tick is not drawn over the fill")
	}
	if solid.ColorIndexAt(gapLeft, mid) == 0 || solid.ColorIndexAt(gapRight, mid) == 0 {
		t.Fatal("target tick has no white gap over the fill")
	}

	missing := render.NewCanvas(120, 40, 4)
	DrawMeter(missing, r, Meter{Missing: true, Target: 0.5}, 2)
	if missing.ColorIndexAt(x, inner.Min.Y+1) == 0 {
		t.Fatal("a missing meter drew a target tick")
	}

	thick := render.NewCanvas(120, 50, 4)
	tr := image.Rect(10, 12, 110, 38)
	DrawMeter(thick, tr, Meter{Target: 0.5}, 4)
	tx = tr.Inset(5).Min.X + tr.Inset(5).Dx()/2
	if thick.ColorIndexAt(tx, tr.Min.Y) != 0 || thick.ColorIndexAt(tx, tr.Min.Y-1) == 0 {
		t.Fatal("target tick does not follow the wall width")
	}
	if thick.ColorIndexAt(tx, tr.Min.Y-1) == 0 {
		t.Fatal("thick target tick extends above the meter")
	}
}

func TestProgressRing(t *testing.T) {
	s := NewScale(16, 160)
	for _, levels := range []int{4, 2} {
		img := render.NewCanvas(160, 160, levels)
		if !DrawProgressRing(img, img.Rect, ProgressRing{Fraction: 0.42, Value: "42", Unit: "%"}, s) {
			t.Fatalf("%d levels: ring did not draw", levels)
		}
		if ink(img) == 0 {
			t.Fatalf("%d levels: ring left the canvas empty", levels)
		}
	}
	empty := render.NewCanvas(160, 160, 4)
	full := render.NewCanvas(160, 160, 4)
	DrawProgressRing(empty, empty.Rect, ProgressRing{Fraction: 0, Value: "0", Unit: "%"}, s)
	DrawProgressRing(full, full.Rect, ProgressRing{Fraction: 1, Value: "100", Unit: "%"}, s)
	if ink(full) <= ink(empty) {
		t.Fatalf("a full ring holds %d pixels, an empty ring %d", ink(full), ink(empty))
	}
	if DrawProgressRing(render.NewCanvas(40, 40, 4), image.Rect(0, 0, 40, 40),
		ProgressRing{Fraction: 0.5, Value: "50", Unit: "%"}, s) {
		t.Fatal("a ring too small for its value drew")
	}
}

func TestMinRingDiameter(t *testing.T) {
	for _, tc := range []struct {
		body float64
		want int
	}{
		{16, 56},
		{32, 112},
		{39.1667, 138},
	} {
		if got := MinRingDiameter(NewScale(tc.body, 400)); got != tc.want {
			t.Errorf("MinRingDiameter at body %v = %d, want %d", tc.body, got, tc.want)
		}
	}
	// The helper and the check share one source: the 137.083 px minimum at a
	// body of 39.1667 px must reject 137 px and accept 138 px.
	s := NewScale(39.1667, 400)
	for _, tc := range []struct {
		diameter int
		draw     bool
	}{
		{137, false},
		{138, true},
	} {
		img := render.NewCanvas(tc.diameter, tc.diameter, 4)
		if got := DrawProgressRing(img, img.Rect, ProgressRing{Fraction: 0.5, Value: "5", Unit: "%"}, s); got != tc.draw {
			t.Errorf("a %d px ring at body 39.1667 drew = %v, want %v", tc.diameter, got, tc.draw)
		}
	}
}

func TestProgressRingFollowsTheBodyScale(t *testing.T) {
	small := NewScale(16, 200)
	large := NewScale(32, 400)
	for _, tc := range []struct {
		name  string
		size  int
		scale Scale
		draw  bool
	}{
		{"56 px at 100 %", 56, small, true},
		{"55 px at 100 %", 55, small, false},
		{"112 px at 200 %", 112, large, true},
		{"111 px at 200 %", 111, large, false},
		{"56 px at 200 %", 56, large, false},
	} {
		img := render.NewCanvas(tc.size, tc.size, 4)
		ok := DrawProgressRing(img, img.Rect, ProgressRing{Fraction: 0.42, Value: "42", Unit: "%"}, tc.scale)
		if ok != tc.draw {
			t.Errorf("%s: drew = %v, want %v", tc.name, ok, tc.draw)
			continue
		}
		if ok && ink(img) == 0 {
			t.Errorf("%s: the ring left the canvas empty", tc.name)
		}
	}
	// The same logical ring carries the same value at both scales.
	p := layoutRingValue(56, "42", "%", small)
	q := layoutRingValue(112, "42", "%", large)
	if q.valueSize < p.valueSize*1.9 || float64(q.width) < float64(p.width)*1.9 {
		t.Errorf("the ring value did not scale: 100 %% %+v, 200 %% %+v", p, q)
	}
}

func TestProgressRingUnitGap(t *testing.T) {
	for _, c := range []struct {
		name     string
		diameter float64
		scale    Scale
		value    string
		unit     string
	}{
		{"e1001", 118, NewScale(39.17, 197), "25", "Tage"},
		{"e1003", 400, NewScale(80.17, 664), "25", "Tage"},
		{"percent", 160, NewScale(16, 160), "100", "%"},
	} {
		p := layoutRingValue(c.diameter, c.value, c.unit, c.scale)
		if p.space < 2 {
			t.Errorf("%s: unit gap = %d, want at least 2", c.name, p.space)
		}
		if p.space < int(p.valueSize*0.1) {
			t.Errorf("%s: unit gap = %d at value size %.1f, want a tenth of it", c.name, p.space, p.valueSize)
		}
		if p.width > int(c.diameter*0.7) {
			t.Errorf("%s: group width = %d does not fit the opening", c.name, p.width)
		}
	}
}

func TestMuted(t *testing.T) {
	if got := Muted(render.NewCanvas(1, 1, 2)); got != render.Black {
		t.Fatalf("one-bit muted is %v", got)
	}
	if got := Muted(render.NewCanvas(1, 1, 4)); got != render.DarkGray {
		t.Fatalf("four-level muted is %v", got)
	}
}

func TestNotice(t *testing.T) {
	img := render.NewCanvas(200, 60, 2)
	if !Notice(img, img.Rect, "keine Daten", NewScale(20, 60)) {
		t.Fatal("notice did not draw")
	}
	if ink(img) == 0 {
		t.Fatal("notice left the canvas empty")
	}
	if Notice(img, img.Rect, "", NewScale(20, 60)) {
		t.Fatal("an empty notice drew")
	}
}

func inkTopBottom(img *image.Paletted) (top, bottom int) {
	b := img.Bounds()
	minY, maxY := b.Max.Y, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if int(img.ColorIndexAt(x, y)) != len(img.Palette)-1 {
				minY = min(minY, y)
				maxY = max(maxY, y)
			}
		}
	}
	if maxY < minY {
		return 0, 0
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if int(img.ColorIndexAt(x, y)) == len(img.Palette)-1 {
				continue
			}
			switch {
			case 2*y < minY+maxY:
				top++
			case 2*y > minY+maxY:
				bottom++
			}
		}
	}
	return top, bottom
}

func TestArrowDraws(t *testing.T) {
	for _, dir := range []int{-1, 0, 1} {
		for _, strength := range []int{1, 2} {
			img := render.NewCanvas(40, 40, 2)
			Arrow(img, 20, 20, 20, dir, strength)
			if ink(img) == 0 {
				t.Fatalf("arrow dir %d strength %d left the canvas empty", dir, strength)
			}
		}
	}
}

func TestArrowDirection(t *testing.T) {
	for _, strength := range []int{1, 2} {
		up := render.NewCanvas(40, 40, 2)
		Arrow(up, 20, 20, 20, 1, strength)
		top, bottom := inkTopBottom(up)
		if top <= bottom {
			t.Errorf("up arrow (strength %d) has %d px above and %d below the centre", strength, top, bottom)
		}
		down := render.NewCanvas(40, 40, 2)
		Arrow(down, 20, 20, 20, -1, strength)
		top, bottom = inkTopBottom(down)
		if bottom <= top {
			t.Errorf("down arrow (strength %d) has %d px above and %d below the centre", strength, top, bottom)
		}
	}
}

func TestTileTrendDirection(t *testing.T) {
	for _, tc := range []struct {
		trend   int
		wantTop bool
	}{
		{1, true},
		{-1, false},
	} {
		img := render.NewCanvas(80, 40, 2)
		tile := Tile{Value: " ", Trend: tc.trend}
		if !Tiles(img, img.Rect, []Tile{tile}, NewScale(16, 40), TileOptions{Columns: 1}) {
			t.Fatalf("tile with trend %d did not draw", tc.trend)
		}
		top, bottom := inkTopBottom(img)
		if tc.wantTop && top <= bottom {
			t.Errorf("tile with trend %d has %d px above and %d below; want an up arrow", tc.trend, top, bottom)
		}
		if !tc.wantTop && bottom <= top {
			t.Errorf("tile with trend %d has %d px above and %d below; want a down arrow", tc.trend, top, bottom)
		}
	}
}
