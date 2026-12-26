package design

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/maehld/paperboy/sdk/render"
)

// rowBands returns the first row and the height of every band of ink rows
// inside r.
func rowBands(img *image.Paletted, r image.Rectangle) [][2]int {
	var bands [][2]int
	start := -1
	for y := r.Min.Y; y < r.Max.Y; y++ {
		dark := false
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != uint8(len(img.Palette)-1) {
				dark = true
				break
			}
		}
		if dark && start < 0 {
			start = y
		}
		if !dark && start >= 0 {
			bands = append(bands, [2]int{start, y - start})
			start = -1
		}
	}
	if start >= 0 {
		bands = append(bands, [2]int{start, r.Max.Y - start})
	}
	return bands
}

// rowRules counts the full-width dividers inside r.
func rowRules(img *image.Paletted, r image.Rectangle) int {
	rules, band := 0, false
	for y := r.Min.Y; y < r.Max.Y; y++ {
		dark := 0
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != uint8(len(img.Palette)-1) {
				dark++
			}
		}
		full := dark >= r.Dx()-1
		if full && !band {
			rules++
		}
		band = full
	}
	return rules
}

func TestRowsDrawsHeaderAndDivider(t *testing.T) {
	s := NewScale(20, 300)
	rows := []Row{
		{Title: "One", Meta: "first"},
		{Title: "Two", Meta: "second"},
		{Title: "Three", Meta: "third"},
	}
	img := render.NewCanvas(300, 300, 4)
	if got := Rows(img, img.Rect, rows, s, RowOptions{Header: "Feed", Rule: 1}); got != 3 {
		t.Fatalf("Rows = %d, want 3", got)
	}
	// The header rule and two dividers between the three rows.
	if got := rowRules(img, img.Rect); got != 3 {
		t.Errorf("%d rules, want the header rule and two dividers", got)
	}
}

// TestRowsRuleNoneKeepsTheHeaderRule pins that RuleNone removes only the row
// dividers, not the header rule.
func TestRowsRuleNoneKeepsTheHeaderRule(t *testing.T) {
	s := NewScale(20, 300)
	rows := []Row{
		{Title: "One", Meta: "first"},
		{Title: "Two", Meta: "second"},
		{Title: "Three", Meta: "third"},
	}
	img := render.NewCanvas(300, 300, 4)
	if got := Rows(img, img.Rect, rows, s, RowOptions{Header: "Feed", Rule: 1, Mode: RuleNone}); got != 3 {
		t.Fatalf("Rows = %d, want 3", got)
	}
	if got := rowRules(img, img.Rect); got != 1 {
		t.Errorf("%d rules, want only the header rule", got)
	}
}

func TestRowsMetaFollowsTheBody(t *testing.T) {
	var drops []int
	for _, pn := range []struct {
		name string
		body float64
		w, h int
	}{
		{"100 %", 16, 400, 240},
		{"200 %", 32, 800, 480},
	} {
		s := NewScale(pn.body, pn.h)
		img := render.NewCanvas(pn.w, pn.h, 4)
		rows := []Row{{Title: "Headline", Meta: "12 min ago"}}
		if got := Rows(img, img.Rect, rows, s, RowOptions{Limit: 1}); got != 1 {
			t.Fatalf("%s: Rows = %d, want 1", pn.name, got)
		}
		bands := rowBands(img, img.Rect)
		if len(bands) != 2 {
			t.Fatalf("%s: %d ink bands, want the title and the meta line: %v", pn.name, len(bands), bands)
		}
		drops = append(drops, bands[1][0]-bands[0][0])
	}
	// The meta line sits one Tiny step below the title: 19 px at 100 % and
	// 37 px at 200 %. Glyph rounding costs the last pixel.
	if drops[0] != 19 || drops[1] != 37 {
		t.Errorf("meta line below the title at %v px, want [19 37]", drops)
	}
}

// TestRowsMetaKeepsItsGroup keeps the meta line closer to its own title than
// to the next title, also without a divider.
func TestRowsMetaKeepsItsGroup(t *testing.T) {
	s := NewScale(16, 200)
	img := render.NewCanvas(400, 200, 4)
	rows := []Row{
		{Title: "One", Meta: "first"},
		{Title: "Two", Meta: "second"},
	}
	if got := Rows(img, img.Rect, rows, s, RowOptions{Rule: 1, Mode: RuleNone}); got != 2 {
		t.Fatalf("Rows = %d, want 2", got)
	}
	bands := rowBands(img, img.Rect)
	if len(bands) != 4 {
		t.Fatalf("%d ink bands, want two titles and two meta lines: %v", len(bands), bands)
	}
	belowTitle := bands[1][0] - (bands[0][0] + bands[0][1])
	belowMeta := bands[2][0] - (bands[1][0] + bands[1][1])
	if belowMeta <= belowTitle {
		t.Errorf("meta has %d px to the title and %d px to the next title, want more air below", belowTitle, belowMeta)
	}
}

// TestRowsOneLineClearsTheRule keeps the ink of one-line rows and rows with a
// meta line clear of a drawn divider by at least one pixel.
func TestRowsOneLineClearsTheRule(t *testing.T) {
	s := NewScale(16, 200)
	for _, tc := range []struct {
		name string
		row  Row
	}{
		{"one line", Row{Title: "Flughafen"}},
		{"meta line", Row{Title: "Flughafen", Meta: "12 min ago"}},
	} {
		st, ok := MeasureRows(image.Rect(0, 0, 300, 200), []Row{tc.row}, s, RowOptions{Rule: 1})
		if !ok {
			t.Fatalf("%s: no style", tc.name)
		}
		pitch := st.Pitch()
		img := render.NewCanvas(300, 2*pitch, 4)
		if !DrawRow(img, image.Rect(0, 0, 300, pitch), tc.row, st, false) {
			t.Fatalf("%s: first row did not draw", tc.name)
		}
		if !DrawRow(img, image.Rect(0, pitch, 300, 2*pitch), tc.row, st, true) {
			t.Fatalf("%s: second row did not draw", tc.name)
		}
		bottom := -1
		for y := range pitch {
			if rowInk(img, image.Rect(0, y, 300, y+1)) > 0 {
				bottom = y
			}
		}
		if gap := pitch - bottom - 1; gap < 1 {
			t.Errorf("%s: ink ends %d px before the rule, want at least 1 blank px", tc.name, gap)
		}
	}
}

// TestRowsRuleNoneKeepsTheNaturalPitch keeps a one-line list without dividers
// at the natural row pitch.
func TestRowsRuleNoneKeepsTheNaturalPitch(t *testing.T) {
	s := NewScale(16, 200)
	rows := []Row{{Title: "One"}, {Title: "Two"}}
	st, ok := MeasureRows(image.Rect(0, 0, 300, 200), rows, s, RowOptions{Rule: 1, Mode: RuleNone})
	if !ok {
		t.Fatal("no style")
	}
	if got := st.Pitch(); got != 25 {
		t.Errorf("pitch = %d, want the natural pitch 25", got)
	}
}

func TestRowsShrinksLongTitles(t *testing.T) {
	s := NewScale(20, 400)
	rows := []Row{{Title: strings.Repeat("Bundestag ", 12), TitleBold: true}}
	st, ok := MeasureRows(image.Rect(0, 0, 200, 400), rows, s, RowOptions{})
	if !ok {
		t.Fatal("no style")
	}
	if st.Role != s.Micro {
		t.Errorf("title role %v, want the micro role %v", st.Role, s.Micro)
	}
	if _, cut := primary(rows[0], st, st.TitleWidth(200)); !cut {
		t.Error("a title that wide must be shortened")
	}
}

// TestRowsKeepTheColumnsWhenTheTitleKeepsRoom keeps a measured lead column
// while the primary line keeps three row heights, and shrinks it in a narrower
// cell.
func TestRowsKeepTheColumnsWhenTheTitleKeepsRoom(t *testing.T) {
	s := NewScale(16, 200)
	rows := []Row{{Lead: "ganztägig", Title: "Müll rausbringen"}}
	wide, ok := MeasureRows(image.Rect(0, 0, 160, 200), rows, s, RowOptions{Role: s.Body, Fixed: true})
	if !ok {
		t.Fatal("160 px: no style")
	}
	want := render.Measure("ganztägig", wide.Role, false)
	if wide.Lead != want {
		t.Errorf("lead column %d at 160 px, want its width %d", wide.Lead, want)
	}
	narrow, ok := MeasureRows(image.Rect(0, 0, 100, 200), rows, s, RowOptions{Role: s.Body, Fixed: true})
	if !ok {
		t.Fatal("100 px: no style")
	}
	if narrow.Lead == 0 || narrow.Lead >= want {
		t.Errorf("lead column %d at 100 px, want a narrower column than %d", narrow.Lead, want)
	}
	if narrow.TitleWidth(100) <= 0 {
		t.Error("the narrow cell kept no room for the title")
	}
}

// TestRowsHeadingNoteDropsInsteadOfCutting keeps the heading whole and drops
// its note when the note no longer fits.
func TestRowsHeadingNoteDropsInsteadOfCutting(t *testing.T) {
	s := NewScale(16, 400)
	rows := []Row{{Heading: true, Title: "Heute", Note: "+1 vergangener"}}
	st, ok := MeasureRows(image.Rect(0, 0, 400, 400), rows, s, RowOptions{Fixed: true})
	if !ok {
		t.Fatal("no style")
	}
	size := min(st.Detail, st.Role)
	title := render.Ellipsize("Heute", size, true, 400)
	x := render.Measure(title, size, true) + max(int(size*0.6), 2)

	wide := render.NewCanvas(400, 40, 4)
	DrawRow(wide, image.Rect(0, 0, 400, 40), rows[0], st, false)
	if rowInk(wide, image.Rect(x, 0, 400, 40)) == 0 {
		t.Error("the note is missing in a wide row")
	}
	narrow := render.NewCanvas(70, 40, 4)
	DrawRow(narrow, image.Rect(0, 0, 70, 40), rows[0], st, false)
	if rowInk(narrow, image.Rect(x, 0, 70, 40)) > 0 {
		t.Error("a narrow row cut the note instead of dropping it")
	}
}

// rowInk counts the pixels that are not white inside r.
func rowInk(img *image.Paletted, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != uint8(len(img.Palette)-1) {
				n++
			}
		}
	}
	return n
}

// TestRowsFixedRole keeps the row role and shortens a long title, for a list
// that drops optional columns before it shrinks the text.
func TestRowsFixedRole(t *testing.T) {
	s := NewScale(20, 400)
	rows := []Row{{Title: strings.Repeat("Bundestag ", 12)}}
	st, ok := MeasureRows(image.Rect(0, 0, 200, 400), rows, s, RowOptions{Fixed: true})
	if !ok {
		t.Fatal("no style")
	}
	if st.Role != s.Body {
		t.Errorf("role %v, want the body role %v", st.Role, s.Body)
	}
	if _, cut := primary(rows[0], st, st.TitleWidth(200)); !cut {
		t.Error("a title that wide must be shortened at the fixed role")
	}
	img := render.NewCanvas(200, 200, 2)
	if got := Rows(img, img.Rect, rows, s, RowOptions{Fixed: true}); got != 1 {
		t.Errorf("Rows = %d, want the fixed row", got)
	}
}

func TestRowsDropsDetailBeforeTheTitle(t *testing.T) {
	s := NewScale(20, 400)
	st := newRowStyle(image.Rect(0, 0, 400, 400), nil, s, s.Body, 1, true)
	row := Row{Title: "Zahnarzt", Detail: "Praxis Dr. Meyer"}
	full := render.Measure("Zahnarzt · Praxis Dr. Meyer", st.Role, false)
	title := render.Measure("Zahnarzt", st.Role, false)
	if full <= title {
		t.Fatal("the detail does not widen the line")
	}
	// The detail drops first and the title stays whole.
	if got, cut := primary(row, st, full-1); cut || got != "Zahnarzt" {
		t.Errorf("detail drop = %q cut %v, want the title", got, cut)
	}
	// Only then the title is shortened.
	if got, cut := primary(row, st, title-1); !cut || got == "Zahnarzt" {
		t.Errorf("title cut = %q cut %v, want a shortened title", got, cut)
	}
}

func TestRowsNoteDropsWhenItDoesNotFit(t *testing.T) {
	s := NewScale(20, 400)
	st := newRowStyle(image.Rect(0, 0, 400, 400), nil, s, s.Body, 1, true)
	row := Row{Title: "Standup", Note: "+12 more"}
	if !st.noteFits(row.Note, 100, 200) {
		t.Error("a short note must fit 100 px")
	}
	if st.noteFits(row.Note, 100, 110) {
		t.Error("a long note must not fit 10 px")
	}
}

func TestRowsHeadingUsesTheDetailRole(t *testing.T) {
	s := NewScale(20, 400)
	st, ok := MeasureRows(image.Rect(0, 0, 400, 400), []Row{{Heading: true, Title: "Today"}}, s, RowOptions{})
	if !ok {
		t.Fatal("no style")
	}
	if st.Detail >= st.Role || st.Detail != s.Detail {
		t.Fatalf("heading role %v at row role %v, want the detail role %v", st.Detail, st.Role, s.Detail)
	}

	heading := render.NewCanvas(200, 200, 4)
	Rows(heading, heading.Rect, []Row{{Title: "Heute", Heading: true}}, s, RowOptions{})
	row := render.NewCanvas(200, 200, 4)
	Rows(row, row.Rect, []Row{{Title: "Heute", TitleBold: true}}, s, RowOptions{})
	hb, rb := rowBands(heading, heading.Rect), rowBands(row, row.Rect)
	if len(hb) != 1 || len(rb) != 1 {
		t.Fatalf("bands: heading %v, row %v", hb, rb)
	}
	if hb[0][1] >= rb[0][1] {
		t.Errorf("heading ink %d px, row ink %d px, want a smaller heading", hb[0][1], rb[0][1])
	}
}

func TestRowsMutedStrikesOnOneBit(t *testing.T) {
	s := NewScale(20, 200)
	rows := []Row{{Title: "Zahnarzt", Muted: true}}
	draw := func(levels int) *image.Paletted {
		img := render.NewCanvas(300, 120, levels)
		if got := Rows(img, img.Rect, rows, s, RowOptions{Limit: 1}); got != 1 {
			t.Fatalf("%d levels: Rows = %d", levels, got)
		}
		return img
	}
	gray := draw(4)
	for _, band := range rowBands(gray, gray.Rect) {
		r := image.Rect(0, band[0], 300, band[0]+band[1])
		if hasTone(gray, r, render.Black) {
			t.Error("a muted row on gray levels drew black ink")
		}
		if !hasTone(gray, r, render.DarkGray) {
			t.Error("a muted row on gray levels drew no secondary ink")
		}
	}

	// The strike reaches past the title, so a pixel there is only dark when
	// the one-bit panel strikes the row.
	mono := draw(2)
	st, ok := MeasureRows(mono.Rect, rows, s, RowOptions{})
	if !ok {
		t.Fatal("one bit: no style")
	}
	measure := render.Measure("Zahnarzt", st.Role, false)
	rowH, top := placeRows(mono.Rect.Dy(), 1, st)
	baseline := mono.Rect.Min.Y + top + (rowH-int(st.Role*0.95))/2 + int(st.Role*0.95)
	y := baseline - int(math.Round(st.Role*0.28))
	if got := mono.ColorIndexAt(measure+1, y); got != 0 {
		t.Errorf("one-bit strike at (%d,%d) = %v, want black", measure+1, y, got)
	}

	// A muted group heading follows the same rule.
	heading := render.NewCanvas(300, 120, 2)
	headingRows := []Row{{Heading: true, Title: "Today", Muted: true}}
	if got := Rows(heading, heading.Rect, headingRows, s, RowOptions{Limit: 1}); got != 1 {
		t.Fatalf("heading: Rows = %d", got)
	}
	hst, ok := MeasureRows(heading.Rect, headingRows, s, RowOptions{})
	if !ok {
		t.Fatal("heading: no style")
	}
	hsize := min(hst.Detail, hst.Role)
	hrowH, htop := placeRows(heading.Rect.Dy(), 1, hst)
	hbase := heading.Rect.Min.Y + htop + max((hrowH-int(hsize*0.95))/2, 0) + int(hsize*0.95)
	hmeasure := render.Measure("Today", hsize, true)
	if got := heading.ColorIndexAt(hmeasure+1, hbase-int(math.Round(hsize*0.28))); got != 0 {
		t.Errorf("muted heading strike at (%d,%d) = %v, want black", hmeasure+1, hbase-int(math.Round(hsize*0.28)), got)
	}
}

// TestRowsMeasuresOnlyVisibleRows keeps a long title below the limit from
// shrinking the visible rows.
func TestRowsMeasuresOnlyVisibleRows(t *testing.T) {
	s := NewScale(20, 200)
	short := Row{Title: "Standup"}
	long := Row{Title: strings.Repeat("Bundestag ", 12)}
	ref := render.NewCanvas(300, 200, 4)
	if got := Rows(ref, ref.Rect, []Row{short}, s, RowOptions{}); got != 1 {
		t.Fatalf("reference: Rows = %d", got)
	}
	got := render.NewCanvas(300, 200, 4)
	if n := Rows(got, got.Rect, []Row{short, long}, s, RowOptions{Limit: 1}); n != 1 {
		t.Fatalf("limit: Rows = %d", n)
	}
	rb, gb := rowBands(ref, ref.Rect), rowBands(got, got.Rect)
	if len(rb) != 1 || len(gb) != 1 {
		t.Fatalf("bands: reference %v, limited %v", rb, gb)
	}
	if rb[0][1] != gb[0][1] {
		t.Errorf("title ink %d px alone and %d px next to a hidden long title, want the same", rb[0][1], gb[0][1])
	}
}

// TestRowsReservesColumnsForEveryRow starts every title at the same left edge,
// even when a row has no lead.
func TestRowsReservesColumnsForEveryRow(t *testing.T) {
	s := NewScale(20, 200)
	rows := []Row{{Lead: "12:00", Title: "A"}, {Title: "B"}}
	img := render.NewCanvas(300, 200, 4)
	if got := Rows(img, img.Rect, rows, s, RowOptions{Mode: RuleNone}); got != 2 {
		t.Fatalf("Rows = %d, want 2", got)
	}
	bands := rowBands(img, img.Rect)
	if len(bands) != 2 {
		t.Fatalf("%d bands, want two rows: %v", len(bands), bands)
	}
	st, ok := MeasureRows(img.Rect, rows, s, RowOptions{})
	if !ok {
		t.Fatal("no style")
	}
	if x := firstInkX(img, image.Rect(0, bands[1][0], 300, bands[1][0]+bands[1][1])); x < st.Lead {
		t.Errorf("a row without a lead starts at %d, want after the lead column %d", x, st.Lead)
	}
}

// TestRowsNarrowColumnsLeaveRoom keeps the columns and their gaps inside a
// narrow cell instead of taking the whole width.
func TestRowsNarrowColumnsLeaveRoom(t *testing.T) {
	s := NewScale(20, 200)
	rows := []Row{{Lead: "12:00", Title: "Standup", RightDetail: "+2", Right: "10 min"}}
	const width = 60
	st, ok := MeasureRows(image.Rect(0, 0, width, 200), rows, s, RowOptions{})
	if !ok {
		t.Fatal("no style")
	}
	taken := st.Lead + st.Right + st.RightDetail + 3*st.gap
	if taken > width {
		t.Errorf("columns and gaps take %d of %d px", taken, width)
	}
	if st.TitleWidth(width) <= 0 {
		t.Errorf("title column %d, want room left", st.TitleWidth(width))
	}
}

// TestRowsBelowTheRowFloor reports no style when not even the Micro role fits.
func TestRowsBelowTheRowFloor(t *testing.T) {
	s := NewScale(16, 10)
	if _, ok := MeasureRows(image.Rect(0, 0, 300, 10), []Row{{Title: "A"}}, s, RowOptions{}); ok {
		t.Error("a ten-pixel cell holds a row below the Micro role")
	}
}

// firstInkX is the leftmost dark pixel inside r, or -1.
func firstInkX(img *image.Paletted, r image.Rectangle) int {
	for x := r.Min.X; x < r.Max.X; x++ {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			if img.ColorIndexAt(x, y) != uint8(len(img.Palette)-1) {
				return x
			}
		}
	}
	return -1
}

// hasTone reports whether r holds a pixel of the given tone.
func hasTone(img *image.Paletted, r image.Rectangle, tone color.Color) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.At(x, y) == tone {
				return true
			}
		}
	}
	return false
}

// A badge lead takes the width of the shared badge and draws white text in a
// filled box before the title.
func TestRowsLeadBadge(t *testing.T) {
	s := NewScale(20, 200)
	rows := []Row{{Lead: "R 82", LeadBadge: true, Title: "Standup"}}
	st, ok := MeasureRows(image.Rect(0, 0, 400, 200), rows, s, RowOptions{Fixed: true})
	if !ok {
		t.Fatal("no style")
	}
	w, h := badgeBoxAt("R 82", st.Role)
	if st.Lead != w {
		t.Fatalf("lead column %d, want the badge width %d", st.Lead, w)
	}
	img := render.NewCanvas(400, 200, 4)
	if got := Rows(img, img.Rect, rows, s, RowOptions{Fixed: true, Limit: 1}); got != 1 {
		t.Fatalf("Rows = %d, want 1", got)
	}
	rowH, top := placeRows(200, 1, st)
	box := image.Rect(0, top, w, top+h)
	if box.Max.Y > top+rowH {
		t.Fatalf("badge %d high in a %d px row", box.Dy(), rowH)
	}
	black, white := 0, 0
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			switch img.ColorIndexAt(x, y) {
			case 0:
				black++
			case uint8(len(img.Palette) - 1):
				white++
			}
		}
	}
	if black == 0 || white == 0 {
		t.Fatalf("badge has %d black and %d white pixels, want a filled box with white text", black, white)
	}
	if x := firstInkX(img, image.Rect(w+1, top, 400, top+rowH)); x <= w {
		t.Errorf("title starts at %d, want after the badge %d", x, w)
	}

	// The badge follows the row role.
	big := NewScale(40, 400)
	bigRows := []Row{{Lead: "R 82", LeadBadge: true, Title: "Standup"}}
	bigStyle, ok := MeasureRows(image.Rect(0, 0, 800, 400), bigRows, big, RowOptions{Fixed: true})
	if !ok {
		t.Fatal("large scale: no style")
	}
	bigW, bigH := badgeBoxAt("R 82", bigStyle.Role)
	if bigStyle.Lead != bigW || bigW <= w || bigH <= h {
		t.Errorf("large badge %dx%d and column %d, want larger than %dx%d", bigW, bigH, bigStyle.Lead, w, h)
	}
}

func TestRowsRuleHeadings(t *testing.T) {
	s := NewScale(20, 300)
	rows := []Row{
		{Title: "One"},
		{Heading: true, Title: "Group"},
		{Title: "Two"},
	}
	img := render.NewCanvas(300, 300, 4)
	Rows(img, img.Rect, rows, s, RowOptions{Mode: RuleHeadings})
	if got := rowRules(img, img.Rect); got != 1 {
		t.Errorf("%d rules, want only the one above the heading", got)
	}
}

func TestRowsLimitAndTooSmall(t *testing.T) {
	s := NewScale(20, 300)
	rows := []Row{{Title: "One"}, {Title: "Two"}, {Title: "Three"}}
	img := render.NewCanvas(300, 300, 4)
	if got := Rows(img, img.Rect, rows, s, RowOptions{Limit: 2}); got != 2 {
		t.Errorf("limit 2 = %d rows", got)
	}
	tiny := render.NewCanvas(300, 3, 4)
	if got := Rows(tiny, tiny.Rect, rows, s, RowOptions{}); got != 0 {
		t.Errorf("a three-pixel cell = %d rows, want 0", got)
	}
}

// TestRowsLimitKeepsThePitch caps the entries without changing the row role
// or the row pitch.
func TestRowsLimitKeepsThePitch(t *testing.T) {
	s := NewScale(16, 400)
	rows := []Row{{Title: "One"}, {Title: "Two"}, {Title: "Three"}, {Title: "Four"}}
	draw := func(limit int) *image.Paletted {
		img := render.NewCanvas(300, 400, 4)
		if got := Rows(img, img.Rect, rows, s, RowOptions{Limit: limit, Mode: RuleNone}); got == 0 {
			t.Fatalf("limit %d drew nothing", limit)
		}
		return img
	}
	full, limited := draw(0), draw(2)
	fb, lb := rowBands(full, full.Rect), rowBands(limited, limited.Rect)
	if len(fb) < 2 || len(lb) < 2 {
		t.Fatalf("bands: full %v, limited %v", fb, lb)
	}
	if fb[0][1] != lb[0][1] {
		t.Errorf("title ink %d px in the full list and %d px in the limited list", fb[0][1], lb[0][1])
	}
	if fb[1][0]-fb[0][0] != lb[1][0]-lb[0][0] {
		t.Errorf("row pitch %d px in the full list and %d px in the limited list",
			fb[1][0]-fb[0][0], lb[1][0]-lb[0][0])
	}
}

// TestRowsKeepsTheRowsThatFit hides a later row with a meta line instead of
// shrinking the whole list to that row's pitch.
func TestRowsKeepsTheRowsThatFit(t *testing.T) {
	s := NewScale(16, 100)
	rows := []Row{
		{Title: "One"}, {Title: "Two"}, {Title: "Three"},
		{Title: "Four"}, {Title: "Five"}, {Title: "Six", Sub: "summary"},
	}
	img := render.NewCanvas(300, 100, 4)
	if got := Rows(img, img.Rect, rows, s, RowOptions{}); got != 4 {
		t.Fatalf("Rows = %d, want the four rows that fit", got)
	}
	st, ok := MeasureRows(image.Rect(0, 0, 300, 100), rows[:4], s, RowOptions{})
	if !ok {
		t.Fatal("no style")
	}
	if st.Role != s.Body {
		t.Errorf("role %v, want the body role %v", st.Role, s.Body)
	}
}

// TestRowsKeepsTheDisplayRole does not shrink the role for a short cell. A cell
// below one row is empty, even when a smaller role would fit (ADR 0218).
func TestRowsKeepsTheDisplayRole(t *testing.T) {
	s := NewScale(48, 0)
	rows := []Row{{Title: "One"}, {Title: "Two"}}
	body := render.NewCanvas(300, 40, 4)
	if got := Rows(body, body.Rect, rows, s, RowOptions{Role: s.Body}); got != 0 {
		t.Errorf("body role in a 40 px cell = %d rows, want 0", got)
	}
	tiny := render.NewCanvas(300, 40, 4)
	if got := Rows(tiny, tiny.Rect, rows, s, RowOptions{Role: s.Tiny}); got != 1 {
		t.Errorf("tiny role in a 40 px cell = %d rows, want 1", got)
	}
}

// TestRowsLimitLaysOutTheShownRows caps the entries without letting a hidden
// row change the layout of the shown rows.
func TestRowsLimitLaysOutTheShownRows(t *testing.T) {
	s := NewScale(16, 400)
	rows := []Row{{Title: "One"}, {Title: "Two"}, {Title: "Three", Sub: "summary"}}
	limited := render.NewCanvas(300, 400, 4)
	if got := Rows(limited, limited.Rect, rows, s, RowOptions{Limit: 2}); got != 2 {
		t.Fatalf("limit 2 = %d rows", got)
	}
	subset := render.NewCanvas(300, 400, 4)
	if got := Rows(subset, subset.Rect, rows[:2], s, RowOptions{}); got != 2 {
		t.Fatalf("two rows = %d rows", got)
	}
	if !bytes.Equal(limited.Pix, subset.Pix) {
		t.Error("a hidden row changed the layout of the shown rows")
	}
}

// TestRowsHeadingNeverExceedsTheRowRole caps a day heading at the row role
// instead of hiding its rows behind a Detail heading (ADR 0218).
func TestRowsHeadingNeverExceedsTheRowRole(t *testing.T) {
	s := NewScale(52, 240)
	st, ok := MeasureRows(image.Rect(0, 0, 400, 240), []Row{{Heading: true, Title: "Today"}}, s,
		RowOptions{Role: s.Micro})
	if !ok {
		t.Fatal("no style")
	}
	if st.Role != s.Micro {
		t.Fatalf("row role %v, want the micro role %v", st.Role, s.Micro)
	}
	if st.Detail != st.Role {
		t.Errorf("heading role %v, want the row role %v", st.Detail, st.Role)
	}
}

func TestRowsColumns(t *testing.T) {
	s := NewScale(20, 300)
	rows := []Row{{
		Lead: "S 5", Title: "Zentralstation", RightDetail: "+2", Right: "12 min",
		LeadBold: true, RightBold: true, Alarm: true,
	}}
	r := image.Rect(0, 0, 400, 200)
	st, ok := MeasureRows(r, rows, s, RowOptions{})
	if !ok {
		t.Fatal("no style")
	}
	if st.Lead == 0 || st.Right == 0 || st.RightDetail == 0 {
		t.Fatalf("columns: lead %d, right %d, right detail %d", st.Lead, st.Right, st.RightDetail)
	}
	room := st.TitleWidth(r.Dx())
	if room <= 0 || room >= r.Dx() {
		t.Errorf("title column %d of %d", room, r.Dx())
	}
	img := render.NewCanvas(400, 200, 4)
	if Rows(img, img.Rect, rows, s, RowOptions{}) != 1 {
		t.Fatal("the row did not draw")
	}
}

func TestRowsParityAt100And200(t *testing.T) {
	rows := []Row{{Title: "Bundestag", Meta: "12 min ago", Sub: "A summary"}}
	small := NewScale(16, 480)
	large := NewScale(32, 960)
	stSmall, ok := MeasureRows(image.Rect(0, 0, 800, 480), rows, small, RowOptions{Rule: 1})
	if !ok {
		t.Fatal("100 %: no style")
	}
	stLarge, ok := MeasureRows(image.Rect(0, 0, 1600, 960), rows, large, RowOptions{Rule: 2})
	if !ok {
		t.Fatal("200 %: no style")
	}
	if stLarge.Role != 2*stSmall.Role || stLarge.Meta != 2*stSmall.Meta {
		t.Errorf("roles %v/%v and %v/%v, want twice", stSmall.Role, stLarge.Role, stSmall.Meta, stLarge.Meta)
	}
	if stSmall.MetaLines != 2 || stLarge.MetaLines != stSmall.MetaLines {
		t.Errorf("meta lines %d and %d, want 2", stSmall.MetaLines, stLarge.MetaLines)
	}
	if stLarge.pitch() != 2*stSmall.pitch() {
		t.Errorf("pitch %d at 200 %%, want twice %d", stLarge.pitch(), stSmall.pitch())
	}
}
