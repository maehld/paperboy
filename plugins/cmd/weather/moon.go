package main

import (
	"fmt"
	"image"
	"image/color"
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
	// moonGlyphs is the number of phase glyphs of the font; the first is the
	// new moon.
	moonGlyphs    = 28
	moonGlyphBase = 0xf095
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

// moonGlyphName names the phase glyph for the icon cache.
func moonGlyphName(i int) string { return fmt.Sprintf("moon-%d", i) }

// moonGlyphIndex chooses one of the 28 glyphs the font carries.
func moonGlyphIndex(phase float64) int {
	i := int(math.Round(phase*moonGlyphs)) % moonGlyphs
	if i < 0 {
		i += moonGlyphs
	}
	return i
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
// than the 28 glyphs: the picture follows the nearest 28th of the cycle, the
// name the nearest eighth. A thin crescent just before the new moon therefore
// still reads "New moon", which is what the eighth stands for.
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

// moon draws the phase glyph beside the localised name, the illuminated share
// and the next main phase.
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
	right := image.Rect(b.Min.X+size+gap, b.Min.Y, b.Max.X, b.Max.Y)
	if size < bodyPx(body, moonGlyphShare) || right.Dx() < bodyPx(body, moonColumnShare) {
		return plugin.TooSmall(wr)
	}
	glyph := image.Rect(b.Min.X, b.Min.Y+(b.Dy()-size)/2, b.Min.X+size, b.Min.Y+(b.Dy()-size)/2+size)
	icon(moonGlyphName(moonGlyphIndex(phase))).Draw(img, glyph, size*85/100, render.Center)

	nameSize, shareSize := max(scale.Title, render.MinSize), max(scale.Body, render.MinSize)
	eventSize := max(scale.Tiny, render.MinSize)
	lineGap := gapPx(body, shareSize)
	eventGap := gapPx(body, eventSize)
	// The event line keeps its Tiny role. It drops when its natural width
	// exceeds the column or when the whole stack does not fit the height.
	event := w.nextMoonText(phase)
	showEvent := render.Measure(event, eventSize, false) <= right.Dx()
	height := int(nameSize) + lineGap + int(shareSize)
	if showEvent {
		if stack := height + eventGap + int(eventSize); stack > b.Dy() {
			showEvent = false
		} else {
			height = stack
		}
	}
	top := b.Min.Y + (b.Dy()-height)/2
	render.Text(img, w.moonName(phase), right.Min.X+right.Dx()/2, top+int(nameSize*0.8), render.Style{
		Size: nameSize, Bold: true, Shrink: true,
	}, right.Dx(), color.Black, render.Center)
	render.Text(img, w.num(illumination*100, 0)+" %", right.Min.X+right.Dx()/2,
		top+int(nameSize)+lineGap+int(shareSize*0.8), render.Style{Size: shareSize},
		right.Dx(), color.Black, render.Center)
	if showEvent {
		render.Text(img, event, right.Min.X+right.Dx()/2,
			top+int(nameSize)+lineGap+int(shareSize)+eventGap+int(eventSize*0.8),
			render.Style{Size: eventSize}, right.Dx(), design.Muted(img), render.Center)
	}
	return nil
}
