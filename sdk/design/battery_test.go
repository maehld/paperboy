package design

import (
	"bytes"
	"image"
	"math"
	"testing"

	"github.com/maehld/paperboy/sdk/render"
)

func batteryInk(img *image.Paletted, r image.Rectangle) int {
	r = r.Intersect(img.Rect)
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) == 0 {
				n++
			}
		}
	}
	return n
}

func TestDrawBatteryTooSmall(t *testing.T) {
	img := render.NewCanvas(10, 10, 2)
	if DrawBattery(img, image.Rect(0, 0, 3, 2), Battery{Fraction: 1}, 0) {
		t.Fatal("a three-pixel rect has room for a gauge")
	}
	if DrawBattery(img, image.Rect(0, 0, 4, 3), Battery{Fraction: 1}, 0) {
		t.Fatal("a four-by-three rect has room for a gauge")
	}
}

func TestDrawBatterySegments(t *testing.T) {
	const w, h = 240, 80
	r := image.Rect(4, 4, w-4, h-4)
	f, ok := frameBattery(r, Battery{}, 0)
	if !ok {
		t.Fatal("no frame")
	}
	draw := func(fraction float64) int {
		img := render.NewCanvas(w, h, 2)
		if !DrawBattery(img, r, Battery{Fraction: fraction}, 0) {
			t.Fatal("the gauge did not draw")
		}
		return batteryInk(img, f.inner)
	}
	zero := draw(0)
	low, mid, full := draw(0.04)-zero, draw(0.84)-zero, draw(1)-zero
	if zero > 40 {
		t.Errorf("0 %% draws %d pixels, more than the rounded corners", zero)
	}
	if low == 0 {
		t.Error("a low charge shows no segment")
	}
	if mid <= low || full <= mid {
		t.Errorf("the fill does not step up: %d, %d, %d", low, mid, full)
	}
	if want := f.inner.Dx() * f.inner.Dy(); full < want*4/5 {
		t.Errorf("100 %% fills %d of %d pixels", full, want)
	}
	if want := full * 4 / 5; mid < want*9/10 || mid > want*11/10 {
		t.Errorf("84 %% fills %d pixels, four segments are about %d", mid, want)
	}
}

func TestDrawBatteryNoGapOnSmallGauge(t *testing.T) {
	small, ok := frameBattery(image.Rect(0, 0, 60, 20), Battery{}, 4)
	if !ok {
		t.Fatal("no small frame")
	}
	if small.gap != 0 {
		t.Errorf("a small gauge keeps a gap of %d", small.gap)
	}
	large, ok := frameBattery(image.Rect(0, 0, 200, 64), Battery{}, 0)
	if !ok {
		t.Fatal("no large frame")
	}
	if large.gap == 0 {
		t.Error("a tall gauge has no gap between fill and wall")
	}
}

func TestDrawBatterySmallGaugeReachesTheWall(t *testing.T) {
	const w, h = 60, 20
	r := image.Rect(0, 0, w, h)
	f, ok := frameBattery(r, Battery{Fraction: 0.25}, 4)
	if !ok {
		t.Fatal("no frame")
	}
	if f.gap != 0 {
		t.Fatalf("a small gauge keeps a gap of %d", f.gap)
	}
	img := render.NewCanvas(w, h, 2)
	DrawBattery(img, r, Battery{Fraction: 0.25}, 4)
	mid := f.inner.Min.Y + f.inner.Dy()/2
	if img.ColorIndexAt(f.inner.Min.X, mid) != 0 {
		t.Error("the fill does not reach the wall")
	}
	if img.ColorIndexAt(f.inner.Min.X, f.inner.Min.Y) != 0 {
		t.Error("a white pixel sits in the corner")
	}
}

func TestDrawBatteryFirstFillFollowsTheWall(t *testing.T) {
	const w, h = 240, 80
	r := image.Rect(4, 4, w-4, h-4)
	f, _ := frameBattery(r, Battery{Fraction: 0.25}, 0)
	img := render.NewCanvas(w, h, 2)
	fillBattery(img, f.inner, f.line, 0.25)
	clipCorners(img, f.inner, math.Max(f.rad-float64(f.line+f.gap), 1))
	mid := f.inner.Min.Y + f.inner.Dy()/2
	if img.ColorIndexAt(f.inner.Min.X, mid) != 0 {
		t.Error("the first fill does not sit on the wall")
	}
	if img.ColorIndexAt(f.inner.Min.X, f.inner.Min.Y) != 1 {
		t.Error("the first fill squares off the rounded corner")
	}
}

// The gauge is panel-relative: a cell twice as large keeps the same branches
// and the same visible share of ink. The shape floors stay deliberate tokens.
func TestDrawBatteryFollowsTheCellScale(t *testing.T) {
	small := image.Rect(0, 0, 200, 64)
	large := image.Rect(0, 0, 400, 128)
	smallFrame, ok := frameBattery(small, Battery{Fraction: 0.84}, 0)
	if !ok {
		t.Fatal("no small frame")
	}
	largeFrame, ok := frameBattery(large, Battery{Fraction: 0.84}, 0)
	if !ok {
		t.Fatal("no large frame")
	}
	if smallFrame.gap == 0 || largeFrame.gap == 0 {
		t.Errorf("the tall-gauge branch differs: gaps %d and %d", smallFrame.gap, largeFrame.gap)
	}
	if largeFrame.line <= smallFrame.line || largeFrame.nub <= smallFrame.nub {
		t.Errorf("the shape did not grow: lines %d/%d, nubs %d/%d",
			smallFrame.line, largeFrame.line, smallFrame.nub, largeFrame.nub)
	}
	inkAt := func(r image.Rectangle) int {
		img := render.NewCanvas(r.Dx(), r.Dy(), 2)
		if !DrawBattery(img, r, Battery{Fraction: 0.84}, 0) {
			t.Fatalf("the gauge did not draw in %v", r)
		}
		return batteryInk(img, r)
	}
	smallInk, largeInk := inkAt(small), inkAt(large)
	if ratio := float64(largeInk) / float64(smallInk); ratio < 3.6 || ratio > 4.4 {
		t.Errorf("the ink did not scale with the area: %d and %d pixels", smallInk, largeInk)
	}
	missing := render.NewCanvas(large.Dx(), large.Dy(), 2)
	if !DrawBattery(missing, large, Battery{Missing: true}, 0) || batteryInk(missing, large) == 0 {
		t.Error("a missing reading did not draw on the large gauge")
	}
}

// The 32 px short/tall branch is a deliberate shape token: below it the gap
// would eat the fill. It follows the gauge pixels, not the text size, so a
// gauge doubled at 200 % is physically above the floor.
func TestDrawBatteryGapBoundary(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int
		tall bool
	}{
		{"31 px at a body of 16 px", 31, false},
		{"32 px at a body of 16 px", 32, true},
		{"62 px at a body of 32 px", 62, true},
		{"64 px at a body of 32 px", 64, true},
	} {
		f, ok := frameBattery(image.Rect(0, 0, 200, tc.size), Battery{}, 0)
		if !ok {
			t.Fatalf("%s: no frame", tc.name)
		}
		if got := f.gap > 0; got != tc.tall {
			t.Errorf("%s: tall branch = %v, want %v (gap %d)", tc.name, got, tc.tall, f.gap)
		}
	}
}

func TestDrawBatteryCap(t *testing.T) {
	const w, h = 240, 80
	r := image.Rect(4, 4, w-4, h-4)
	f, _ := frameBattery(r, Battery{Fraction: 1}, 0)
	img := render.NewCanvas(w, h, 2)
	DrawBattery(img, r, Battery{Fraction: 1}, 0)
	mid := r.Min.Y + r.Dy()/2
	if img.ColorIndexAt(f.body.Max.X, mid) != 0 {
		t.Error("the cap does not sit on the body")
	}
	nubH := max(4, r.Dy()*2/5)
	top := r.Min.Y + (r.Dy()-nubH)/2
	if img.ColorIndexAt(r.Max.X-1, top) != 1 {
		t.Error("the cap is not rounded on the right")
	}
}

func TestDrawBatteryMissingReading(t *testing.T) {
	const w, h = 240, 80
	r := image.Rect(4, 4, w-4, h-4)
	empty := render.NewCanvas(w, h, 2)
	DrawBattery(empty, r, Battery{Fraction: 0}, 0)
	missing := render.NewCanvas(w, h, 2)
	DrawBattery(missing, r, Battery{Missing: true}, 0)
	f, _ := frameBattery(r, Battery{Missing: true}, 0)
	if missingInk, emptyInk := batteryInk(missing, f.inner), batteryInk(empty, f.inner); missingInk <= emptyInk {
		t.Errorf("a missing reading adds no mark: %d, %d", missingInk, emptyInk)
	}
}

func TestDrawBatteryChargingBolt(t *testing.T) {
	const w, h = 240, 80
	r := image.Rect(4, 4, w-4, h-4)
	over := max(1, r.Dy()*12/100)
	f, ok := frameBattery(r, Battery{Fraction: 0.62, Charging: true}, 0)
	if !ok {
		t.Fatal("no frame")
	}
	f.body = image.Rect(f.body.Min.X, r.Min.Y+over, f.body.Max.X, r.Max.Y-over)
	f.inner = f.body.Inset(f.line + f.gap)
	img := render.NewCanvas(w, h, 2)
	if !DrawBattery(img, r, Battery{Fraction: 0.62, Charging: true}, 0) {
		t.Fatal("the gauge did not draw")
	}

	// The body is empty while the bolt speaks for the state.
	left := image.Rect(f.inner.Min.X, f.inner.Min.Y+f.inner.Dy()/4,
		f.inner.Min.X+f.inner.Dx()/5, f.inner.Max.Y-f.inner.Dy()/4)
	if n := batteryInk(img, left); n != 0 {
		t.Errorf("the charging body keeps %d pixels of fill", n)
	}

	// The bolt stands over the body.
	bw := r.Dx() * 36 / 100
	box := image.Rect(r.Min.X+(r.Dx()-bw)/2, r.Min.Y, r.Min.X+(r.Dx()+bw)/2, r.Max.Y)
	if n := batteryInk(img, image.Rect(box.Min.X, r.Min.Y, box.Max.X, r.Min.Y+over)); n == 0 {
		t.Error("the bolt does not stand over the body")
	}

	// The wall opens around the intersections and stays away from them.
	y := f.body.Min.Y + f.line/2
	x0, x1, good := boltSpan(box, y)
	if !good {
		t.Fatal("no bolt at the top wall")
	}
	gap := max(2, r.Dy()/16)
	if img.ColorIndexAt(x0-gap+1, y) != 1 || img.ColorIndexAt(x1+gap-1, y) != 1 {
		t.Error("the top wall does not open beside the bolt")
	}
	if img.ColorIndexAt(f.body.Min.X+f.body.Dx()/4, y) != 0 {
		t.Error("the top wall is missing away from the bolt")
	}
}

func TestDrawBatteryFullChargeEndsTheBolt(t *testing.T) {
	const w, h = 240, 80
	r := image.Rect(4, 4, w-4, h-4)
	idle := render.NewCanvas(w, h, 2)
	DrawBattery(idle, r, Battery{Fraction: 1}, 0)
	full := render.NewCanvas(w, h, 2)
	DrawBattery(full, r, Battery{Fraction: 1, Charging: true}, 0)
	if !bytes.Equal(full.Pix, idle.Pix) {
		t.Error("a full charging gauge differs from the idle gauge")
	}

	over := max(1, r.Dy()*12/100)
	bw := r.Dx() * 36 / 100
	box := image.Rect(r.Min.X+(r.Dx()-bw)/2, r.Min.Y, r.Min.X+(r.Dx()+bw)/2, r.Max.Y)
	near := render.NewCanvas(w, h, 2)
	DrawBattery(near, r, Battery{Fraction: 0.994, Charging: true}, 0)
	if n := batteryInk(near, image.Rect(box.Min.X, r.Min.Y, box.Max.X, r.Min.Y+over)); n == 0 {
		t.Error("99.4 % charging shows no bolt")
	}
	edge := render.NewCanvas(w, h, 2)
	DrawBattery(edge, r, Battery{Fraction: fullCharge, Charging: true}, 0)
	if !bytes.Equal(edge.Pix, idle.Pix) {
		t.Error("99.5 % charging keeps the bolt")
	}
}

func TestDrawBatteryLevelThickensTheOutline(t *testing.T) {
	r := image.Rect(0, 0, 200, 64)
	ok, warn, critical := 0, 0, 0
	for _, c := range []struct {
		level string
		line  *int
	}{
		{"", &ok},
		{"warn", &warn},
		{"critical", &critical},
	} {
		f, good := frameBattery(r, Battery{Level: c.level}, 0)
		if !good {
			t.Fatal("no frame")
		}
		*c.line = f.line
	}
	if ok >= warn || warn >= critical {
		t.Errorf("outline thickness: ok %d, warn %d, critical %d", ok, warn, critical)
	}
}
