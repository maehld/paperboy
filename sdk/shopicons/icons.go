// Package shopicons draws the pictograms of the Shopicons set. It is shared by
// the evcc plugin and the built-in plugin, so one charge reads the same in the
// flow, the balance, the status bar, the battery widget and the battery notice.
package shopicons

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/vector"

	"github.com/maehld/paperboy/sdk/render"
)

// The names of the pictograms that the widgets use.
const (
	Sun   = "sun"
	Grid  = "grid"
	Home  = "home"
	Car   = "car"
	Hub   = "hub"
	Empty = "battery-empty"
	// Quarter is the first filled level and the fixed icon of the battery notice.
	Quarter       = "battery-quarter"
	Half          = "battery-half"
	ThreeQuarters = "battery-three-quarters"
	Full          = "battery-full"
	Charge        = "battery-charge"
	Discharge     = "battery-discharge"
)

// BatteryLevel returns the icon for a charge from 0 to 1. The level changes at
// 12.5, 37.5, 62.5 and 87.5 %. A value outside the range clamps to the empty
// or the full icon.
func BatteryLevel(fraction float64) string {
	switch {
	case fraction < 0.125:
		return Empty
	case fraction < 0.375:
		return Quarter
	case fraction < 0.625:
		return Half
	case fraction < 0.875:
		return ThreeQuarters
	}
	return Full
}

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

// Draw fills one pictogram into r. The path is scaled into the largest square
// of r and centred. A pixel with partial coverage becomes a gray tone on a 4-
// or 16-level panel and black or white on a 1-bit panel. ink is the darkest
// tone, so an idle card dims the icon.
func Draw(dst *image.Paletted, name string, r image.Rectangle, ink color.Color) {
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
	at := func(x, y float32) (float32, float32) {
		return x*float32(scale) + float32(ox), y*float32(scale) + float32(oy)
	}

	rasterize(dst, p, size, size, at, image.Rect(r.Min.X+(r.Dx()-size)/2, r.Min.Y+(r.Dy()-size)/2, r.Min.X+(r.Dx()-size)/2+size, r.Min.Y+(r.Dy()-size)/2+size), ink)
}

// DrawRotated draws one pictogram turned 90 degrees clockwise and scaled into
// the whole rectangle. A vertical battery therefore lies like a horizontal
// gauge, with its terminal on the right.
func DrawRotated(dst *image.Paletted, name string, r image.Rectangle, ink color.Color) {
	p, ok := iconPaths[name]
	if !ok || r.Empty() {
		return
	}
	if r.Dx() < 8 || r.Dy() < 8 {
		return
	}
	// Rotate about the centre of the 48 × 48 viewBox: (x, y) -> (48-y, x).
	rot := func(x, y float32) (float32, float32) { return 48 - y, x }
	minX, minY := 48-p.bounds[3], p.bounds[0]
	maxX, maxY := 48-p.bounds[1], p.bounds[2]
	bw, bh := maxX-minX, maxY-minY
	if bw <= 0 || bh <= 0 {
		return
	}
	margin := float64(min(r.Dx(), r.Dy())) * 0.04
	scale := math.Min((float64(r.Dx())-2*margin)/float64(bw), (float64(r.Dy())-2*margin)/float64(bh))
	ox := (float64(r.Dx())-float64(bw)*scale)/2 - float64(minX)*scale
	oy := (float64(r.Dy())-float64(bh)*scale)/2 - float64(minY)*scale
	at := func(x, y float32) (float32, float32) {
		rx, ry := rot(x, y)
		return float32(float64(rx)*scale + ox), float32(float64(ry)*scale + oy)
	}
	rasterize(dst, p, r.Dx(), r.Dy(), at, r, ink)
}

// rasterize fills the path into a mask of w × h and maps its coverage to the
// palette inside dst. at maps a path point to the mask.
func rasterize(dst *image.Paletted, p iconPath, w, h int, at func(x, y float32) (float32, float32), dstRect image.Rectangle, ink color.Color) {
	var rz vector.Rasterizer
	rz.Reset(w, h)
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
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	rz.DrawOp = draw.Src
	rz.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})

	value := int(color.GrayModel.Convert(ink).(color.Gray).Y)
	levels := render.Levels(dst.Palette)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			coverage := int(mask.AlphaAt(x, y).A)
			if coverage == 0 {
				continue
			}
			if levels <= 2 {
				if coverage >= 128 {
					dst.Set(dstRect.Min.X+x, dstRect.Min.Y+y, ink)
				}
				continue
			}
			dst.Set(dstRect.Min.X+x, dstRect.Min.Y+y, color.Gray{uint8(255 - (255-value)*coverage/255)})
		}
	}
}
