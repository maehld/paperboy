package main

import (
	"errors"
	"image"
	"math"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// parityPage is the same logical page at two display scales: the native cell,
// the body text, the padding and the rule of a display type.
type parityPage struct {
	name          string
	width, height int
	body          float64
	pad           int
	rule          int
}

var parityPages = []parityPage{
	{"100 % on 800 × 480", 800, 480, 16, 4, 1},
	{"200 % on 1600 × 960", 1600, 960, 32, 9, 2},
}

// widget asks for a widget in the page's cell with its layout.
func (p parityPage) widget(name string) plugin.WidgetRequest {
	return plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{
		Cell:      plugin.CellSize{Width: p.width, Height: p.height},
		BodyPx:    p.body,
		PaddingPx: p.pad,
		RulePx:    p.rule,
	}}
}

// monthGrid mirrors the month layout: the column width, the row height and the
// top of the weekday heading and of the day grid.
func monthGrid(area image.Rectangle, now time.Time) (x0, headTop, gridTop, cellW, cellH int) {
	titleH := area.Dy() * 12 / 100
	headH := area.Dy() * 7 / 100
	cellW = area.Dx() / 7
	x0 = area.Min.X + (area.Dx()-cellW*7)/2
	headTop = area.Min.Y + titleH
	gridTop = headTop + headH
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	offset := (int(first.Weekday()) + 6) % 7 // Monday first
	days := first.AddDate(0, 1, -1).Day()
	weeks := (offset + days + 6) / 7
	cellH = (area.Max.Y - gridTop) / weeks
	return x0, headTop, gridTop, cellW, cellH
}

// monthDayCell returns the cell of a day in the month grid.
func monthDayCell(x0, gridTop, cellW, cellH int, now, day time.Time) image.Rectangle {
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	offset := (int(first.Weekday()) + 6) % 7 // Monday first
	start := first.AddDate(0, 0, -offset)
	i := dayIndex(start, day)
	c, r := i%7, i/7
	return image.Rect(x0+c*cellW, gridTop+r*cellH, x0+(c+1)*cellW, gridTop+(r+1)*cellH)
}

// TestMonthParityAt100And200 renders the same month page at 100 % and 200 %.
// Both scales draw the seven weekday headings and every day of the month, and
// each page keeps its view: titles on the wide page, blocks on the narrow one.
func TestMonthParityAt100And200(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261105T150000", "DTEND;TZID=Europe/Berlin:20261105T160000", "SUMMARY:Zahnarzt"),
	))
	today := midnight(p.now.In(p.loc))
	for _, tc := range []struct {
		parityPage
		titles bool
	}{
		{parityPage{"titles at 100 %", 800, 480, 16, 4, 1}, true},
		{parityPage{"titles at 200 %", 1600, 960, 32, 9, 2}, true},
		{parityPage{"blocks at 100 %", 300, 240, 16, 4, 1}, false},
		{parityPage{"blocks at 200 %", 600, 480, 32, 9, 2}, false},
	} {
		page := tc.parityPage
		t.Run(page.name, func(t *testing.T) {
			img := render.NewCanvas(page.width, page.height, 4)
			w := page.widget("month")
			if err := p.Render(&plugin.Request{Now: p.now}, w, img); err != nil {
				t.Fatal(err)
			}
			area := img.Rect.Inset(page.pad)
			x0, headTop, gridTop, cellW, cellH := monthGrid(area, p.now)

			// The seven weekday labels, above the header rule.
			for c := range 7 {
				head := image.Rect(x0+c*cellW, headTop, x0+(c+1)*cellW, gridTop-1)
				if !hasInk(img, head, render.Black) {
					t.Errorf("weekday %d has no label", c)
				}
			}

			// Every day of the month keeps its number.
			numSize := min(float64(cellH)*0.32, float64(cellW)*0.42)
			first := time.Date(p.now.Year(), p.now.Month(), 1, 0, 0, 0, 0, p.loc)
			for d := 1; d <= first.AddDate(0, 1, -1).Day(); d++ {
				day := first.AddDate(0, 0, d-1)
				if day.Equal(today) {
					continue
				}
				cell := monthDayCell(x0, gridTop, cellW, cellH, p.now, day)
				num := image.Rect(cell.Min.X, cell.Min.Y, cell.Min.X+cellW/2, cell.Min.Y+int(numSize)+4)
				if !hasInk(img, num, render.Black) {
					t.Errorf("day %d has no number", d)
				}
			}

			// The event of day 5: a title line below the number on the wide
			// page, a bar at the bottom on the narrow page.
			event := time.Date(2026, 11, 5, 0, 0, 0, 0, p.loc)
			cell := monthDayCell(x0, gridTop, cellW, cellH, p.now, event)
			inset := bodyPx(page.body, monthInsetShare)
			numBase := cell.Min.Y + int(numSize) + inset
			top := numBase + inset
			band := image.Rect(cell.Min.X+inset, top, cell.Max.X-inset, top+max(1, int(float64(cellH)*0.22)))
			avail := cell.Max.Y - inset - top
			bw, bh, gap := monthBars(cell, avail, page.body)
			bars := monthBlocks(cell, 1, bw, bh, gap, inset)
			if len(bars) != 1 {
				t.Fatalf("event bars = %v", bars)
			}
			if got := hasInk(img, band, render.Black); got != tc.titles {
				t.Errorf("title line drawn = %v, want %v", got, tc.titles)
			}
			if got := hasInk(img, bars[0], render.Black); got != !tc.titles {
				t.Errorf("event bar drawn = %v, want %v", got, !tc.titles)
			}
		})
	}
}

// A minimum month cell draws no event bar at either scale. The inset and the
// gate under the day number follow the body text, so the doubled cell does not
// grow a bar that the 100 % cell omits.
func TestMonthMinimumCellKeepsTheBarBranch(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261105T150000", "DTEND;TZID=Europe/Berlin:20261105T160000", "SUMMARY:Zahnarzt"),
	))
	var bar []bool
	for _, page := range []parityPage{
		{"minimum at 100 %", 78, 68, 16, 4, 1},
		{"minimum at 200 %", 158, 138, 32, 9, 2},
	} {
		img := render.NewCanvas(page.width, page.height, 2)
		w := page.widget("month")
		if err := p.Render(&plugin.Request{Now: p.now}, w, img); err != nil {
			t.Fatalf("%s: %v", page.name, err)
		}
		area := img.Rect.Inset(page.pad)
		x0, _, gridTop, cellW, cellH := monthGrid(area, p.now)
		event := time.Date(2026, 11, 5, 0, 0, 0, 0, p.loc)
		cell := monthDayCell(x0, gridTop, cellW, cellH, p.now, event)
		// The bars sit at the bottom of the day cell, above the bottom inset.
		bottom := image.Rect(cell.Min.X+1, cell.Min.Y+cellH*3/4, cell.Max.X-1, cell.Max.Y)
		bar = append(bar, hasInk(img, bottom, render.Black))
	}
	if bar[0] != bar[1] {
		t.Errorf("bar at 100 %% = %v, at 200 %% = %v", bar[0], bar[1])
	}
	if bar[0] {
		t.Error("the minimum month cell drew a bar")
	}
}

// The month header rule is the frame token: two pixels at a rule of one and
// four at a rule of two.
func TestMonthHeaderRuleFollowsTheRule(t *testing.T) {
	p := agendaPlugin(t, ics())
	for _, page := range parityPages {
		img := render.NewCanvas(page.width, page.height, 4)
		w := page.widget("month")
		if err := p.Render(&plugin.Request{Now: p.now}, w, img); err != nil {
			t.Fatal(err)
		}
		area := img.Rect.Inset(page.pad)
		x0, _, gridTop, cellW, _ := monthGrid(area, p.now)
		x := x0 + cellW - 2
		got := 0
		for y := gridTop - 4; y < gridTop+6; y++ {
			if img.At(x, y) == render.Black {
				got++
			}
		}
		if want := design.NewPen(page.rule).Frame; got != want {
			t.Errorf("%s: header rule %d px, want %d", page.name, got, want)
		}
	}
}

// TestWeekParityAt100And200 renders the same week page at 100 % and 200 %.
// Both scales draw the seven day headings, the all-day bar on its day and the
// timed event in its column.
func TestWeekParityAt100And200(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T093000", "DTEND;TZID=Europe/Berlin:20261103T103000", "SUMMARY:Standup"),
		vevent("UID:b", "DTSTART;VALUE=DATE:20261104", "DTEND;VALUE=DATE:20261105", "SUMMARY:Feiertag"),
	))
	for _, page := range parityPages {
		t.Run(page.name, func(t *testing.T) {
			img := render.NewCanvas(page.width, page.height, 4)
			w := page.widget("week")
			if err := p.Render(&plugin.Request{Now: p.now}, w, img); err != nil {
				t.Fatal(err)
			}
			area := img.Rect.Inset(page.pad)
			colW := area.Dx() / 7
			x0 := area.Min.X + (area.Dx()-colW*7)/2
			size := max(design.NewScale(page.body, area.Dy()).Tiny, page.body*0.4, render.MinSize)
			lineH := int(size*1.25 + 0.5)
			pad := max(int(math.Round(page.body*0.1)), 2)
			headH := lineH*2 + pad
			top := area.Min.Y + headH

			// The seven day headings.
			for i := range 7 {
				head := image.Rect(x0+i*colW, area.Min.Y, x0+(i+1)*colW, top)
				if !hasInk(img, head, render.Black) {
					t.Errorf("day %d has no heading", i)
				}
			}
			// The all-day bar sits in the Wednesday column, the timed event in
			// the Tuesday column. Every other column stays free below the
			// headings.
			barTop := top + pad
			wed := image.Rect(x0+2*colW+1, barTop+1, x0+3*colW-1, barTop+lineH-1)
			if !hasInk(img, wed, render.Black) {
				t.Error("the all-day bar is missing")
			}
			for _, i := range []int{0, 3, 4} {
				free := image.Rect(x0+i*colW+1, top+1, x0+(i+1)*colW-1, area.Max.Y)
				if hasInk(img, free, render.Black) {
					t.Errorf("day %d has content without an event", i)
				}
			}
			tue := image.Rect(x0+1*colW+1, top+1, x0+2*colW-1, area.Max.Y)
			if !hasInk(img, tue, render.Black) {
				t.Error("the timed event is missing")
			}
		})
	}
}

// TestMonthAndWeekMinimumsFollowTheBody keeps the old pixels at 100 % and
// doubles them at 200 %. One pixel less is too small at both scales.
func TestMonthAndWeekMinimumsFollowTheBody(t *testing.T) {
	p := &calendarPlugin{loc: berlin, lang: "de", now: time.Date(2026, 11, 3, 8, 0, 0, 0, berlin)}
	for _, tc := range []struct {
		name          string
		widget        string
		width, height int
		body          float64
		pad           int
		tooSmall      bool
	}{
		{"month 100 % exact", "month", 78, 68, 16, 4, false},
		{"month 100 % one pixel narrow", "month", 77, 68, 16, 4, true},
		{"month 100 % one pixel short", "month", 78, 67, 16, 4, true},
		{"month 200 % exact", "month", 158, 138, 32, 9, false},
		{"month 200 % one pixel narrow", "month", 157, 138, 32, 9, true},
		{"month 200 % one pixel short", "month", 158, 137, 32, 9, true},
		{"week 100 % exact", "week", 176, 68, 16, 4, false},
		{"week 100 % one pixel narrow", "week", 175, 68, 16, 4, true},
		{"week 100 % one pixel short", "week", 176, 67, 16, 4, true},
		{"week 200 % exact", "week", 354, 138, 32, 9, false},
		{"week 200 % one pixel narrow", "week", 353, 138, 32, 9, true},
		{"week 200 % one pixel short", "week", 354, 137, 32, 9, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := plugin.WidgetRequest{Widget: tc.widget, Layout: plugin.Layout{
				Cell:      plugin.CellSize{Width: tc.width, Height: tc.height},
				BodyPx:    tc.body,
				PaddingPx: tc.pad,
				RulePx:    1,
			}}
			err := p.Render(&plugin.Request{Now: p.now}, w, render.NewCanvas(tc.width, tc.height, 2))
			if got := errors.Is(err, plugin.ErrTooSmall); got != tc.tooSmall {
				t.Errorf("%s: ErrTooSmall = %v, want %v (error %v)", tc.name, got, tc.tooSmall, err)
			}
		})
	}
}

// TestMonthBarsFollowTheBody pins the old bars at 100 % and the doubled bars
// at 200 %. The floors keep a bar and its gap visible; the caps keep a bar
// from filling the day cell.
func TestMonthBarsFollowTheBody(t *testing.T) {
	for _, tc := range []struct {
		name string
		cell image.Rectangle
		body float64
		w    int
		h    int
		gap  int
	}{
		{"floors at 100 %", image.Rect(0, 0, 10, 20), 16, 10, 4, 2},
		{"floors at 200 %", image.Rect(0, 0, 20, 40), 32, 20, 8, 4},
		{"caps at 100 %", image.Rect(0, 0, 100, 140), 16, 20, 12, 4},
		{"caps at 200 %", image.Rect(0, 0, 200, 280), 32, 40, 24, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h, gap := monthBars(tc.cell, 1000, tc.body)
			if w != tc.w || h != tc.h || gap != tc.gap {
				t.Errorf("bars = %d × %d, gap %d, want %d × %d, gap %d", w, h, gap, tc.w, tc.h, tc.gap)
			}
		})
	}
}
