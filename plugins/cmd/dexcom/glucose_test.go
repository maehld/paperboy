package main

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// glucoseTestLayout mirrors the server: the body text sets the padding and the
// rule, and the cell is the widget's cell in panel pixels.
func glucoseTestLayout(width, height int, body float64) plugin.Layout {
	return plugin.Layout{
		Cell:      plugin.CellSize{Width: width, Height: height},
		BodyPx:    body,
		PaddingPx: int(math.Round(0.28 * body)),
		RulePx:    max(1, int(math.Round(0.04*body))),
	}
}

// glucoseTestFit builds the glucose fitting inputs for a current reading with
// an earlier value for the change and a trend.
func glucoseTestFit(t *testing.T, width, height int, body float64, sign string) (*dexcom, *plugin.Request, plugin.WidgetRequest, glucoseFit) {
	t.Helper()
	return glucoseTestFitAt(t, width, height, body, sign, 120, "SingleDown", 0)
}

// glucoseTestFitAt places the newest reading at the given value, trend and age,
// so a test can reach the high, low, urgent and stale states.
func glucoseTestFitAt(t *testing.T, width, height int, body float64, sign string, value float64, trend string, age time.Duration) (*dexcom, *plugin.Request, plugin.WidgetRequest, glucoseFit) {
	t.Helper()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	lastAt := now.Add(-age)
	d := &dexcom{unit: unitMGDL, set: map[string]float64{}}
	d.readings = []reading{
		{at: lastAt.Add(-20 * time.Minute), value: value + 7, trend: "Flat"},
		{at: lastAt.Add(-15 * time.Minute), value: value + 7, trend: "Flat"},
		{at: lastAt.Add(-10 * time.Minute), value: value + 3, trend: trend},
		{at: lastAt, value: value, trend: trend},
	}
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: now}
	w := plugin.WidgetRequest{
		Widget: "glucose", Layout: glucoseTestLayout(width, height, body),
		Args: map[string]any{"sign": sign},
	}
	l, err := d.limits()
	if err != nil {
		t.Fatal(err)
	}
	b := image.Rect(0, 0, width, height).Inset(w.Layout.PaddingPx)
	last, ok := current(d.readings, req.Now)
	if !ok {
		t.Fatal("no current reading")
	}
	lvl := level(last.value, l)
	if req.Now.Sub(last.at) > staleAfter {
		lvl = ""
	}
	fit := d.glucoseFitFor(req, w, b, l, d.readings, last, lvl)
	return d, req, w, fit
}

// glucoseBadge is the inverted box of an out-of-range value with its ring.
func glucoseBadge(fit glucoseFit, frame glucoseFrame) image.Rectangle {
	box := image.Rect(frame.x-fit.b.Dy()/28, frame.baseline-int(math.Round(frame.size*0.80)),
		frame.x+frame.total+fit.b.Dy()/28, frame.baseline+int(math.Round(frame.size*0.18)))
	return box.Inset(-fit.ring)
}

// assertGlucoseInside keeps the value, its badge and every other element inside
// the inner cell, so a grown value cannot clip them.
func assertGlucoseInside(t *testing.T, fit glucoseFit, frame glucoseFrame) {
	t.Helper()
	if frame.x-fit.pad < fit.b.Min.X || frame.x+frame.total+fit.pad > fit.b.Max.X {
		t.Errorf("the value spans %d..%d outside %v", frame.x-fit.pad, frame.x+frame.total+fit.pad, fit.b)
	}
	top := frame.baseline - int(math.Round(frame.size*0.80)) - fit.ring
	bottom := frame.baseline + int(math.Round(frame.size*0.18)) + fit.ring
	if top < fit.b.Min.Y || bottom > fit.b.Max.Y {
		t.Errorf("the value spans %d..%d outside %v", top, bottom, fit.b)
	}
	if frame.showSign {
		cy := frame.baseline - int(math.Round(frame.size*0.36))
		box := image.Rect(frame.signX, cy-frame.signH/2, frame.signX+frame.signW, cy+frame.signH/2)
		if !box.In(fit.b) {
			t.Errorf("the smiley %v is outside %v", box, fit.b)
		}
	}
	if frame.arrowSize > 0 {
		cx := frame.x + frame.tw + fit.b.Dy()/16 + frame.arrowSize/2
		cy := frame.baseline - int(math.Round(frame.size*0.34))
		box := image.Rect(cx-frame.arrowSize/2, cy-frame.arrowSize/2,
			cx+frame.arrowSize/2, cy+frame.arrowSize/2)
		if !box.In(fit.b) {
			t.Errorf("the arrow %v is outside %v", box, fit.b)
		}
	}
	if !image.Rect(fit.b.Min.X, fit.subBaseline-int(math.Round(fit.subSize)), fit.b.Max.X,
		fit.subBaseline+int(math.Round(fit.subSize*0.2))).In(fit.b) {
		t.Errorf("the change line at %d is outside %v", fit.subBaseline, fit.b)
	}
	if !image.Rect(fit.b.Min.X, fit.barY-3, fit.b.Max.X, fit.b.Max.Y).In(fit.b) {
		t.Errorf("the band at %d is outside %v", fit.barY, fit.b)
	}
}

// assertGlucoseParts checks the value and each other element on the image, not
// only that the cell holds ink.
func assertGlucoseParts(t *testing.T, img *image.Paletted, fit glucoseFit, frame glucoseFrame, arrow, sign bool) {
	t.Helper()
	assertGlucoseInside(t, fit, frame)
	if sign {
		if !frame.showSign {
			t.Fatal("the smiley is missing")
		}
		cy := frame.baseline - int(math.Round(frame.size*0.36))
		box := image.Rect(frame.signX, cy-frame.signH/2, frame.signX+frame.signW, cy+frame.signH/2)
		if !hasInk(img, box) {
			t.Errorf("the smiley is missing in %v", box)
		}
	}
	if arrow && frame.arrowSize > 0 {
		cx := frame.x + frame.tw + fit.b.Dy()/16 + frame.arrowSize/2
		cy := frame.baseline - int(frame.size*0.34)
		box := image.Rect(cx-frame.arrowSize/2, cy-frame.arrowSize/2,
			cx+frame.arrowSize/2, cy+frame.arrowSize/2)
		if !hasInk(img, box) {
			t.Errorf("the trend arrow is missing in %v", box)
		}
	}
	if fit.lvl != "" {
		badge := glucoseBadge(fit, frame)
		if !badge.In(fit.b) {
			t.Errorf("the badge %v is outside %v", badge, fit.b)
		}
		if !hasInk(img, badge) {
			t.Errorf("the badge is missing in %v", badge)
		}
	}
	age := image.Rect(fit.b.Min.X+fit.b.Dx()/2, fit.b.Min.Y, fit.b.Max.X,
		fit.b.Min.Y+int(math.Round(fit.small*1.3)))
	if !hasInk(img, age) {
		t.Errorf("the age is missing in %v", age)
	}
	sub := image.Rect(fit.b.Min.X, fit.subBaseline-int(math.Round(fit.subSize)),
		fit.b.Max.X, fit.subBaseline+int(math.Round(fit.subSize*0.2)))
	if !hasInk(img, sub) {
		t.Errorf("the change is missing in %v", sub)
	}
	band := image.Rect(fit.b.Min.X, fit.barY-3, fit.b.Max.X, fit.b.Max.Y)
	if !hasInk(img, band) {
		t.Errorf("the band is missing in %v", band)
	}
}

// The reading starts at the hero rule and grows into the cell. The e1003 cell
// reaches the hero's share of the cell height, the Sticky cell its own cap and
// a narrow cell the width. Every other element stays complete.
func TestGlucoseValueGrowsWithTheCell(t *testing.T) {
	cases := []struct {
		name          string
		width, height int
		body          float64
		sign          string
		min, max      float64
	}{
		{"e1003 4x4", 1248, 702, 50.56, "solid", 246, 300},
		{"e1003 4x4 with status bar", 1248, 664, 50.56, "solid", 275, 280},
		{"Sticky 4x4", 533, 240, 52.48, "none", 95, 110},
		{"wide full page", 1872, 1404, 50.56, "solid", 450, 620},
		{"narrow", 600, 702, 50.56, "solid", 140, 180},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, req, w, fit := glucoseTestFit(t, c.width, c.height, c.body, c.sign)
			size := fit.valueSize()
			if size < c.min || size > c.max {
				t.Fatalf("the reading is %.1f px, want %.0f..%.0f (hero %.1f, cap %.1f)",
					size, c.min, c.max, fit.hero, fit.cap)
			}
			img := render.NewCanvas(c.width, c.height, 4)
			if err := d.Render(req, w, img); err != nil {
				t.Fatal(err)
			}
			assertGlucoseParts(t, img, fit, fit.valueFrame(size), true, c.sign != "none")
		})
	}
}

// The e1003 cell and the same cell at 200 % both take the hero's share of the
// cell height, so the reading doubles with the display scale.
func TestGlucoseValueKeepsTheScale(t *testing.T) {
	smallD, smallReq, smallW, smallFit := glucoseTestFit(t, 1248, 702, 50.56, "solid")
	small := smallFit.valueSize()
	largeD, largeReq, largeW, largeFit := glucoseTestFit(t, 2496, 1404, 101.12, "solid")
	large := largeFit.valueSize()
	if small < 246 || small > 300 {
		t.Errorf("the 100 %% reading is %.1f px, want 246..300", small)
	}
	if large < 490 || large > 650 {
		t.Errorf("the 200 %% reading is %.1f px, want 490..650", large)
	}
	if ratio := large / small; ratio < 1.8 || ratio > 2.2 {
		t.Errorf("the reading grew by %.2f from %.0f to %.0f px, want about 2",
			ratio, small, large)
	}
	for _, c := range []struct {
		name string
		d    *dexcom
		req  *plugin.Request
		w    plugin.WidgetRequest
		fit  glucoseFit
		size float64
	}{
		{"100 %", smallD, smallReq, smallW, smallFit, small},
		{"200 %", largeD, largeReq, largeW, largeFit, large},
	} {
		img := render.NewCanvas(c.w.Layout.Cell.Width, c.w.Layout.Cell.Height, 4)
		if err := c.d.Render(c.req, c.w, img); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		assertGlucoseParts(t, img, c.fit, c.fit.valueFrame(c.size), true, true)
	}
}

// A cell where the smiley already does not fit the hero keeps the hero size and
// the optional-chrome rule instead of growing the reading.
func TestGlucoseValueStaysAtTheHeroWithoutItsChrome(t *testing.T) {
	d, req, w, fit := glucoseTestFit(t, 800, 138, 50.56, "solid")
	size := fit.valueSize()
	hero := float64(max(int(math.Round(fit.hero)), render.MinSize))
	if size > hero {
		t.Errorf("the reading grew to %.1f px without a smiley, want the hero %.1f", size, hero)
	}
	if fit.heroFrame().showSign {
		t.Error("the smiley fits the short cell")
	}
	img := render.NewCanvas(800, 138, 4)
	if err := d.Render(req, w, img); err != nil {
		t.Fatal(err)
	}
}

// A Sticky cell with a requested outline smiley is too short for the face. It
// keeps the hero value of 88 px and drops the smiley as the optional chrome.
func TestGlucoseStickyOutlineDropsTheSmiley(t *testing.T) {
	d, req, w, fit := glucoseTestFit(t, 533, 240, 52.48, "outline")
	size := fit.valueSize()
	if size != 88 {
		t.Errorf("the reading is %.1f px, want the hero 88", size)
	}
	frame := fit.valueFrame(size)
	if frame.showSign {
		t.Error("the smiley fits the Sticky cell")
	}
	img := render.NewCanvas(533, 240, 4)
	if err := d.Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	assertGlucoseParts(t, img, fit, frame, true, false)
}

// Every out-of-range badge and ring stays inside the grown e1003 cell with the
// status bar. The stale reading keeps its size without a badge and arrow.
func TestGlucoseBadgesStayInsideTheCell(t *testing.T) {
	cases := []struct {
		name  string
		value float64
		trend string
		age   time.Duration
		lvl   string
	}{
		{"high", 210, "SingleUp", 0, "high"},
		{"low", 60, "SingleDown", 0, "low"},
		{"urgent", 40, "DoubleDown", 0, "urgent"},
		{"stale", 120, "Flat", 16 * time.Minute, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, req, w, fit := glucoseTestFitAt(t, 1248, 664, 50.56, "solid", c.value, c.trend, c.age)
			if fit.lvl != c.lvl {
				t.Fatalf("the level is %q, want %q", fit.lvl, c.lvl)
			}
			size := fit.valueSize()
			if size <= fit.hero {
				t.Errorf("the reading is %.1f px, want a grown value above %.1f", size, fit.hero)
			}
			frame := fit.valueFrame(size)
			img := render.NewCanvas(1248, 664, 4)
			if err := d.Render(req, w, img); err != nil {
				t.Fatal(err)
			}
			assertGlucoseParts(t, img, fit, frame, c.name != "stale", true)
			if c.lvl != "" {
				badge := glucoseBadge(fit, frame)
				if !badge.In(fit.b) {
					t.Errorf("the badge %v is outside %v", badge, fit.b)
				}
				if !hasInk(img, badge) {
					t.Errorf("the badge is missing in %v", badge)
				}
			}
		})
	}
}
