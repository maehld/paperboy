package main

import (
	"fmt"
	"image"
	"math"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// The synodic month and the new moon of 2000-01-06 18:14 UTC, which anchor the
// phase computation.
const (
	synodicMonth = 29.530588853 // days
	newMoonEpoch = 947182440    // unix seconds

	// moonDiscShare is the share of the glyph box the disc fills.
	moonDiscShare = 85.0 / 100.0
	// moonOutlineDivisor gives the outline width: one pixel per 32 pixels of
	// diameter, at least one pixel.
	moonOutlineDivisor = 32
	// moonSamples is the supersampling grid per axis for the disc edges.
	moonSamples = 4
)

// moonPhase returns the position in the synodic month, 0 new to 1 just before
// the next new moon, and the illuminated share of the disc.
func moonPhase(now time.Time) (phase, illumination float64) {
	phase = math.Mod((float64(now.Unix())-newMoonEpoch)/(synodicMonth*86400), 1)
	if phase < 0 {
		phase++
	}
	return phase, (1 - math.Cos(2*math.Pi*phase)) / 2
}

// moonNames are the eight named phases, in order from the new moon.
var moonNames = [8][2]string{
	{"Neumond", "New moon"},
	{"Zunehmende Sichel", "Waxing crescent"},
	{"Erstes Viertel", "First quarter"},
	{"Zunehmender Mond", "Waxing gibbous"},
	{"Vollmond", "Full moon"},
	{"Abnehmender Mond", "Waning gibbous"},
	{"Letztes Viertel", "Last quarter"},
	{"Abnehmende Sichel", "Waning crescent"},
}

// moonName names the phase in the request language. The eight names are wider
// than the continuous picture: the picture follows the exact phase, the name
// the nearest eighth. A thin crescent just before the new moon therefore still
// reads "New moon", which is what the eighth stands for.
func (w *weather) moonName(phase float64) string {
	i := int(math.Floor(phase*8+0.5)) % 8
	if w.req.Lang() == "de" {
		return moonNames[i][0]
	}
	return moonNames[i][1]
}

// nextMoonEvent returns the next of the two main phases and how many days away
// it is. The phase is the position in the synodic month; the result is strictly
// the event after now, so a full moon reports the next new moon.
func nextMoonEvent(phase float64) (full bool, days float64) {
	phase = math.Mod(phase, 1)
	if phase < 0 {
		phase++
	}
	toFull := (0.5 - phase) * synodicMonth
	if toFull <= 0 {
		toFull += synodicMonth
	}
	toNew := (1 - phase) * synodicMonth
	if toFull < toNew {
		return true, toFull
	}
	return false, toNew
}

// nextMoonText names the next main phase in the request language, e.g.
// "Full moon in 3 days".
func (w *weather) nextMoonText(phase float64) string {
	full, days := nextMoonEvent(phase)
	name := w.t("Neumond", "New moon")
	if full {
		name = w.t("Vollmond", "Full moon")
	}
	switch d := int(math.Round(days)); d {
	case 0:
		return fmt.Sprintf("%s %s", name, w.t("heute", "today"))
	case 1:
		return fmt.Sprintf("%s %s", name, w.t("in 1 Tag", "in 1 day"))
	default:
		return fmt.Sprintf(w.t("%s in %d Tagen", "%s in %d days"), name, d)
	}
}

// drawMoon draws the lunar disc for phase inside box. It fills the dark side
// light gray on panels with gray levels and draws the illuminated part black.
// A one-bit panel has no gray, so it outlines the whole disc instead. The
// terminator is the projected ellipse of the phase circle.
func drawMoon(img *image.Paletted, box image.Rectangle, phase float64) {
	if box.Empty() {
		return
	}
	diameter := max(1, int(float64(min(box.Dx(), box.Dy()))*moonDiscShare))
	radius := float64(diameter) / 2
	cx := float64(box.Min.X) + float64(box.Dx())/2
	cy := float64(box.Min.Y) + float64(box.Dy())/2
	outline := float64(max(1, diameter/moonOutlineDivisor))
	inner := max(0, radius-outline) / radius
	inner2 := inner * inner

	grayIdx := -1
	if len(img.Palette) >= 4 {
		grayIdx = img.Palette.Index(render.LightGray)
	}
	blackIdx := img.Palette.Index(render.Black)

	cos := math.Cos(2 * math.Pi * phase)
	waxing := phase <= 0.5
	const samples = moonSamples
	const total = samples * samples

	x0 := max(box.Min.X, img.Rect.Min.X)
	x1 := min(box.Max.X, img.Rect.Max.X)
	y0 := max(box.Min.Y, img.Rect.Min.Y)
	y1 := min(box.Max.Y, img.Rect.Max.Y)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			inside, lit, ring := 0, 0, 0
			for sy := 0; sy < samples; sy++ {
				dy := (float64(y) + (float64(sy)+0.5)/samples - cy) / radius
				if dy < -1 || dy > 1 {
					continue
				}
				for sx := 0; sx < samples; sx++ {
					dx := (float64(x) + (float64(sx)+0.5)/samples - cx) / radius
					d2 := dx*dx + dy*dy
					if d2 > 1 {
						continue
					}
					inside++
					if d2 >= inner2 {
						ring++
					}
					term := math.Sqrt(max(0, 1-dy*dy))
					if waxing {
						if dx > cos*term {
							lit++
						}
					} else if dx < -cos*term {
						lit++
					}
				}
			}
			if inside*2 < total {
				continue
			}
			switch {
			case lit*2 >= total:
				img.SetColorIndex(x, y, uint8(blackIdx))
			case grayIdx >= 0:
				img.SetColorIndex(x, y, uint8(grayIdx))
			case ring*2 >= total:
				img.SetColorIndex(x, y, uint8(blackIdx))
			}
		}
	}
}

// moon draws the phase disc beside the localised name, the illuminated share
// and the next main phase. The disc and the text column are centred as one
// group so a wide cell has no lopsided empty space.
func (w *weather) moon(wr plugin.WidgetRequest, img *image.Paletted) error {
	b := img.Rect.Inset(wr.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(wr)
	}
	body := w.req.TextPx(wr)
	scale := design.NewScale(body, b.Dy())
	phase, illumination := moonPhase(w.req.Now)

	size := min(b.Dy(), b.Dx()/2)
	gap := gapPx(body, scale.Body)
	remaining := b.Dx() - size - gap
	if size < bodyPx(body, moonGlyphShare) || remaining < bodyPx(body, moonColumnShare) {
		return plugin.TooSmall(wr)
	}

	nameSize, shareSize := max(scale.Title, render.MinSize), max(scale.Body, render.MinSize)
	eventSize := max(scale.Tiny, render.MinSize)
	lineGap := gapPx(body, shareSize)
	eventGap := gapPx(body, eventSize)
	name := w.moonName(phase)
	share := w.num(illumination*100, 0) + " %"
	event := w.nextMoonText(phase)
	eventWidth := render.Measure(event, eventSize, false)
	showEvent := eventWidth <= remaining
	height := int(nameSize) + lineGap + int(shareSize)
	if showEvent {
		if stack := height + eventGap + int(eventSize); stack > b.Dy() {
			showEvent = false
		} else {
			height = stack
		}
	}

	column := max(render.Measure(name, nameSize, true), render.Measure(share, shareSize, false))
	if showEvent {
		column = max(column, eventWidth)
	}
	column = min(column, remaining)
	group := size + gap + column
	left := b.Min.X + (b.Dx()-group)/2
	glyph := image.Rect(left, b.Min.Y+(b.Dy()-size)/2, left+size, b.Min.Y+(b.Dy()-size)/2+size)
	drawMoon(img, glyph, phase)

	center := left + size + gap + column/2
	top := b.Min.Y + (b.Dy()-height)/2
	render.Text(img, name, center, top+int(nameSize*0.8), render.Style{
		Size: nameSize, Bold: true, Shrink: true,
	}, column, render.Black, render.Center)
	render.Text(img, share, center, top+int(nameSize)+lineGap+int(shareSize*0.8),
		render.Style{Size: shareSize}, column, render.Black, render.Center)
	if showEvent {
		render.Text(img, event, center,
			top+int(nameSize)+lineGap+int(shareSize)+eventGap+int(eventSize*0.8),
			render.Style{Size: eventSize}, column, design.Muted(img), render.Center)
	}
	return nil
}
