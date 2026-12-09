package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/vector"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/render"
)

// The flow and balance widgets draw the same pictograms. The paths come from
// the Shopicons set (Apache-2.0) and are filled at the target size, so an icon
// stays sharp from 20 to 60 pixels and its edges take the gray levels of the
// panel. icons_gen.go holds the paths; scripts/shopicons regenerates them.

// iconPath is one pictogram in the 48 × 48 space of the Shopicons source.
type iconPath struct {
	bounds [4]float32 // min x, min y, max x, max y
	cmds   []iconCmd
}

// iconCmd is one absolute path command: M and L use two values, Q four and C
// six. Z closes the path.
type iconCmd struct {
	op byte
	p  [6]float32
}

// fillDisc fills a circle.
func fillDisc(img *image.Paletted, cx, cy, r float64, c color.Color) {
	if r <= 0 {
		return
	}
	pts := make([]fpt, 0, 40)
	for i := 0; i < 40; i++ {
		a := 2 * math.Pi * float64(i) / 40
		pts = append(pts, fpt{cx + r*math.Cos(a), cy + r*math.Sin(a)})
	}
	fillPolygon(img, c, pts...)
}

// fillRoundRect fills a rectangle with rounded corners.
func fillRoundRect(img *image.Paletted, r image.Rectangle, rad float64, c color.Color) {
	rad = math.Min(rad, math.Min(float64(r.Dx()), float64(r.Dy()))/2)
	render.FillColor(img, image.Rect(r.Min.X+int(rad), r.Min.Y, r.Max.X-int(rad), r.Max.Y), c)
	render.FillColor(img, image.Rect(r.Min.X, r.Min.Y+int(rad), r.Max.X, r.Max.Y-int(rad)), c)
	fillDisc(img, float64(r.Min.X)+rad, float64(r.Min.Y)+rad, rad, c)
	fillDisc(img, float64(r.Max.X)-rad, float64(r.Min.Y)+rad, rad, c)
	fillDisc(img, float64(r.Min.X)+rad, float64(r.Max.Y)-rad, rad, c)
	fillDisc(img, float64(r.Max.X)-rad, float64(r.Max.Y)-rad, rad, c)
}

// roundFrameInk draws the outline of a rounded rectangle in c. The interior
// stays white, so a dimmed frame keeps the card's white inside.
func roundFrameInk(img *image.Paletted, r image.Rectangle, rad float64, t int, c color.Color) {
	fillRoundRect(img, r, rad, c)
	inner := image.Rect(r.Min.X+t, r.Min.Y+t, r.Max.X-t, r.Max.Y-t)
	fillRoundRect(img, inner, math.Max(rad-float64(t), 0), color.White)
}

// recolorBlack replaces black ink in r with c. The white gaps of a gauge stay
// white, so its shape survives on a dimmed card.
func recolorBlack(img *image.Paletted, r image.Rectangle, c color.Color) {
	if g := color.GrayModel.Convert(c).(color.Gray); g.Y == 0 {
		return
	}
	r = r.Intersect(img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if g := color.GrayModel.Convert(img.At(x, y)).(color.Gray); g.Y == 0 {
				img.Set(x, y, c)
			}
		}
	}
}

// drawFlowBattery draws the state of charge with the shared gauge in the card's
// ink. The flow shows charging and discharging with its arrows and the power
// value, so the icon carries no bolt and no level.
func drawFlowBattery(img *image.Paletted, r image.Rectangle, soc float64, c color.Color) {
	s := math.Min(float64(r.Dx()), float64(r.Dy()))
	if s < 10 {
		return
	}
	body := rectAt(float64(r.Min.X)+s*0.16, float64(r.Min.Y)+s*0.32, s*0.72, s*0.36)
	design.DrawBattery(img, body, design.Battery{Fraction: soc / 100}, max(1, int(math.Round(s*0.075))))
	recolorBlack(img, r, c)
}

// drawFlowIcon fills one pictogram into r. The path is scaled into the box,
// filled with the vector rasterizer and mapped to the palette: a pixel with
// partial coverage becomes a gray tone on a 4- or 16-level panel and black or
// white on a 1-bit panel. c is the darkest tone, so an idle card dims the icon.
func drawFlowIcon(img *image.Paletted, name string, r image.Rectangle, c color.Color) {
	p, ok := iconPaths[name]
	if !ok || r.Empty() {
		return
	}
	size := min(r.Dx(), r.Dy())
	if size < 8 {
		return
	}
	bw := float64(p.bounds[2] - p.bounds[0])
	bh := float64(p.bounds[3] - p.bounds[1])
	if bw <= 0 || bh <= 0 {
		return
	}
	margin := float64(size) * 0.04
	scale := (float64(size) - 2*margin) / math.Max(bw, bh)
	ox := (float64(size)-bw*scale)/2 - float64(p.bounds[0])*scale
	oy := (float64(size)-bh*scale)/2 - float64(p.bounds[1])*scale
	s32, ox32, oy32 := float32(scale), float32(ox), float32(oy)
	at := func(x, y float32) (float32, float32) { return x*s32 + ox32, y*s32 + oy32 }

	var rz vector.Rasterizer
	rz.Reset(size, size)
	for _, cmd := range p.cmds {
		switch cmd.op {
		case 'M':
			x, y := at(cmd.p[0], cmd.p[1])
			rz.MoveTo(x, y)
		case 'L':
			x, y := at(cmd.p[0], cmd.p[1])
			rz.LineTo(x, y)
		case 'Q':
			x1, y1 := at(cmd.p[0], cmd.p[1])
			x, y := at(cmd.p[2], cmd.p[3])
			rz.QuadTo(x1, y1, x, y)
		case 'C':
			x1, y1 := at(cmd.p[0], cmd.p[1])
			x2, y2 := at(cmd.p[2], cmd.p[3])
			x, y := at(cmd.p[4], cmd.p[5])
			rz.CubeTo(x1, y1, x2, y2, x, y)
		case 'Z':
			rz.ClosePath()
		}
	}
	mask := image.NewAlpha(image.Rect(0, 0, size, size))
	rz.DrawOp = draw.Src
	rz.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})

	ink := int(color.GrayModel.Convert(c).(color.Gray).Y)
	levels := render.Levels(img.Palette)
	x0 := r.Min.X + (r.Dx()-size)/2
	y0 := r.Min.Y + (r.Dy()-size)/2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			cov := int(mask.AlphaAt(x, y).A)
			if cov == 0 {
				continue
			}
			if levels <= 2 {
				if cov >= 128 {
					img.Set(x0+x, y0+y, c)
				}
				continue
			}
			img.Set(x0+x, y0+y, color.Gray{uint8(255 - (255-ink)*cov/255)})
		}
	}
}

// rectAt rounds a float rectangle to pixels.
func rectAt(x, y, w, h float64) image.Rectangle {
	return image.Rect(int(math.Round(x)), int(math.Round(y)), int(math.Round(x+w)), int(math.Round(y+h)))
}
