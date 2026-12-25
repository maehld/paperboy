package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// The widget minimums follow the page's body text (ADR 0208). Each share
// reproduces the former absolute value at a body of 16 px, so the 100 % output
// stays the same and a doubled display keeps every branch. Only the one-pixel
// floor is a deliberate ink token: a smaller cell cannot draw.
const (
	minInkPx = 1

	minCellWidthShare  = 2.5  // 40 px at a body of 16 px
	minCellHeightShare = 1.25 // 20 px at a body of 16 px
	minGapShare        = 2.0 / 16.0
	minTightGapShare   = 1.0 / 16.0
)

// bodyPx returns a minimum length as a share of the body text, rounded and at
// least one pixel.
func bodyPx(body, share float64) int {
	return max(minInkPx, int(math.Round(body*share)))
}

// cellFits reports whether the inner rectangle of a cell keeps the room a
// widget needs. heightShare is the minimum height as a multiple of the body
// text, so a cell and its text scale together (ADR 0208).
func cellFits(b image.Rectangle, body, heightShare float64) bool {
	return b.Dx() >= bodyPx(body, minCellWidthShare) && b.Dy() >= bodyPx(body, heightShare)
}

// lineGap is the space between the parts of a widget: a share of the body
// text, with a floor that keeps them apart. The floor follows the body text,
// so a doubled cell keeps the same gap.
func lineGap(body, share, floorShare float64) int {
	return max(int(math.Round(body*share)), bodyPx(body, floorShare))
}

// Render draws one widget on an image display.
func (m *myskoda) Render(_ *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	switch w.Widget {
	case "values":
		return m.drawValuesWidget(w, img)
	case "profiles":
		return m.drawProfiles(w, img)
	case "car":
		return m.drawCar(w, img)
	}
	return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
}

// meterHeight sizes the state-of-charge bar like the evcc loadpoint bar.
func meterHeight(height int, s design.Scale) int {
	return max(int(float64(height)*0.22), int(s.Body*0.3), 4)
}

// meter builds a state-of-charge bar with the target marker. The bar fills
// solid while the car charges and shaded otherwise.
func (m *myskoda) meter(soc int) design.Meter {
	out := design.Meter{Fraction: float64(soc) / 100, Fill: "shade"}
	if m.chargingInProgress() {
		out.Fill = "solid"
	}
	if target, ok := m.targetSoC(); ok {
		out.Target = float64(target) / 100
	}
	return out
}

// drawProfiles lists the saved charging profiles with their target and times.
func (m *myskoda) drawProfiles(w plugin.WidgetRequest, img *image.Paletted) error {
	b := img.Rect.Inset(w.Layout.PaddingPx)
	body := m.req.TextPx(w)
	if !cellFits(b, body, minCellHeightShare) {
		return plugin.TooSmall(w)
	}
	scale := design.NewScale(body, b.Dy())
	list := m.profileList(w.Arg().Int("max", 2))
	if len(list) == 0 {
		render.Text(img, m.t("Keine Ladepläne", "No charging plans"), b.Min.X, b.Min.Y+int(scale.Body),
			render.Style{Size: scale.Body, Shrink: true}, b.Dx(), color.Black, render.Left)
		return nil
	}
	gap := lineGap(body, 0.05, minTightGapShare)
	rule := max(w.Layout.RulePx, 1)
	y := b.Min.Y
	nameSize := scale.Detail
	timeSize := scale.Tiny
	current := m.currentProfile()
	for _, p := range list {
		lineH := int(nameSize*1.15) + int(timeSize*1.15) + gap
		if y+lineH > b.Max.Y+gap {
			break
		}
		name := p.Name
		if current != nil && current.Name == p.Name {
			name = "* " + name
		}
		target := ""
		if p.Settings.TargetSoC != nil {
			target = fmt.Sprintf("%d %%", *p.Settings.TargetSoC)
		}
		rightW := 0
		if target != "" {
			rightW = render.Measure(target, nameSize, true) + gap*2
			render.TextAt(img, target, b.Max.X, y+int(nameSize), nameSize, true, color.Black, render.Right)
		}
		render.Text(img, name, b.Min.X, y+int(nameSize), render.Style{Size: nameSize, Bold: true, Shrink: true},
			b.Dx()-rightW, color.Black, render.Left)
		y += int(nameSize*1.15) + gap
		times := m.profileTimes(p)
		render.Text(img, times, b.Min.X, y+int(timeSize), render.Style{Size: timeSize, Shrink: true},
			b.Dx(), color.Black, render.Left)
		y += int(timeSize*1.15) + gap
		if rule > 0 {
			render.HLine(img, b.Min.X, y-gap/2-rule/2, b.Max.X, rule)
		}
	}
	return nil
}

// profileList returns at most n profiles.
func (m *myskoda) profileList(n int) []chargingProfile {
	n = min(max(n, 1), 5)
	if m.cur.ChargingProfiles == nil {
		return nil
	}
	return m.cur.ChargingProfiles.Profiles[:min(n, len(m.cur.ChargingProfiles.Profiles))]
}

// profileTimes joins the enabled preferred charging times and timers.
func (m *myskoda) profileTimes(p chargingProfile) string {
	var parts []string
	for _, t := range p.PreferredChargingTimes {
		if t.Enabled {
			parts = append(parts, t.Start+"–"+t.End)
		}
	}
	for _, t := range p.Timers {
		if !t.Enabled {
			continue
		}
		line := t.Time
		switch {
		case t.Type == "RECURRING" && len(t.RecurringOn) > 0:
			line = dayShort(t.RecurringOn, m.lang) + " " + line
		case t.OneOffDay != "":
			line = dayShort([]string{t.OneOffDay}, m.lang) + " " + line
		}
		parts = append(parts, line)
	}
	if len(parts) == 0 {
		return m.t("keine Ladezeiten", "no charging times")
	}
	return strings.Join(parts, ", ")
}

var dayNames = map[string][7]string{
	"de": {"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"},
	"en": {"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
}

// dayShort names weekdays, joined with commas.
func dayShort(days []string, lang string) string {
	names, ok := dayNames[lang]
	if !ok {
		names = dayNames["en"]
	}
	short := [7]string{"SUNDAY", "MONDAY", "TUESDAY", "WEDNESDAY", "THURSDAY", "FRIDAY", "SATURDAY"}
	var out []string
	for _, d := range days {
		for i, full := range short {
			if d == full {
				out = append(out, names[i])
				break
			}
		}
	}
	return strings.Join(out, " ")
}

// drawCar draws the vehicle overview: the state of charge, range and meter,
// the name with an optional plate and render image, and the charging line
// while the car charges.
func (m *myskoda) drawCar(w plugin.WidgetRequest, img *image.Paletted) error {
	b := img.Rect.Inset(w.Layout.PaddingPx)
	body := m.req.TextPx(w)
	if b.Empty() || b.Dx() < bodyPx(body, minCellWidthShare) {
		return plugin.TooSmall(w)
	}
	scale := design.NewScale(body, b.Dy())
	args := w.Arg()

	name := m.carName()
	plate := ""
	if args.Bool("plate", false) {
		plate = strings.TrimSpace(m.cur.LicensePlate)
	}
	soc, hasSoC := m.soc()
	rangeKM, hasRange := m.rangeKM()
	charging := m.carChargingLine(args.String("eta", "finish"))

	type carFlags struct {
		image, plate, meter, rangeOn, charging bool
	}
	type carLayout struct {
		flags                carFlags
		scale                design.Scale
		gap                  int
		big, rangeSize       float64
		barH, headerH, mainH int
		total                int
		content, imageArea   image.Rectangle
		showImage, showPlate bool
		showRange            bool
		plateW               int
	}
	layout := func(flags carFlags, cur design.Scale) (carLayout, bool) {
		l := carLayout{flags: flags, scale: cur}
		gap := lineGap(cur.Body, 0.1, minGapShare)
		l.gap = gap
		l.content = b
		if flags.image && m.img != nil && m.img.img != nil {
			if b.Dy()*2 >= b.Dx() {
				// A tall cell puts the image above the values.
				l.imageArea = image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+b.Dy()*55/100)
				l.content.Min.Y = l.imageArea.Max.Y + gap*2
			} else {
				// A wide cell puts the image left of the values.
				l.imageArea = image.Rect(b.Min.X, b.Min.Y, b.Min.X+b.Dx()*32/100, b.Max.Y)
				l.content.Min.X = l.imageArea.Max.X + gap*2
			}
			l.showImage = true
		}
		if l.content.Empty() {
			return l, false
		}
		if flags.plate && plate != "" {
			l.plateW = render.Measure(plate, cur.Detail, false) + gap*2
			l.showPlate = render.Measure(name, cur.Body, true)+gap*2 <= l.content.Dx()-l.plateW
		}
		if hasSoC || (flags.rangeOn && hasRange) {
			l.big = max(min(cur.Hero, float64(l.content.Dx())*0.45), cur.Body)
			l.rangeSize = max(min(cur.Title, l.big*0.6), cur.Detail)
			l.mainH = int(l.big * 1.05)
		}
		l.headerH = int(cur.Body * 1.15)
		l.total = l.headerH
		if l.mainH > 0 {
			l.total += gap + l.mainH
		}
		if flags.meter && hasSoC {
			l.barH = meterHeight(l.content.Dy(), cur)
			l.total += gap + l.barH
		}
		if flags.charging && charging != "" {
			chargingH := int(cur.Detail * 1.15)
			l.total += gap + chargingH
		}
		if l.total > l.content.Dy() {
			return l, false
		}
		if flags.rangeOn && hasRange {
			if hasSoC {
				socW := render.Measure(fmt.Sprintf("%d %%", soc), l.big, true)
				rangeW := render.Measure(fmt.Sprintf("%d km", rangeKM), l.rangeSize, true)
				l.showRange = socW+gap+rangeW <= l.content.Dx()
			} else {
				l.showRange = true
			}
		}
		return l, true
	}

	flags := carFlags{
		image:    args.Bool("image", false),
		plate:    args.Bool("plate", false),
		meter:    hasSoC,
		rangeOn:  hasRange,
		charging: charging != "",
	}
	var chosen carLayout
	fits := false
	// Drop optional parts before shrinking the type, so the name and state of
	// charge stay readable in a short cell.
	for _, drop := range []func(*carFlags){
		func(f *carFlags) { f.image = false },
		func(f *carFlags) { f.plate = false },
		func(f *carFlags) { f.meter = false },
		func(f *carFlags) { f.charging = false },
	} {
		if l, ok := layout(flags, scale); ok {
			chosen, fits = l, true
			break
		}
		drop(&flags)
	}
	if !fits {
		if l, ok := layout(flags, scale); ok {
			chosen, fits = l, true
		}
	}
	if !fits {
		cur := scale
		for i := 0; i < 12; i++ {
			l, ok := layout(flags, cur)
			if ok {
				chosen, fits = l, true
				break
			}
			if cur.Body <= render.MinSize || l.total <= 0 {
				break
			}
			next := cur.Scaled(float64(l.content.Dy()) / float64(l.total))
			if next.Body == cur.Body {
				break
			}
			cur = next
		}
	}
	if !fits {
		return plugin.TooSmall(w)
	}

	if chosen.showImage {
		drawPicture(img, chosen.imageArea, m.img.img)
	}
	y := chosen.content.Min.Y + max((chosen.content.Dy()-chosen.total)/2, 0)
	if chosen.showPlate {
		render.TextAt(img, plate, chosen.content.Max.X, y+int(chosen.scale.Body), chosen.scale.Detail, false,
			design.Muted(img), render.Right)
	}
	nameW := chosen.content.Dx()
	if chosen.showPlate {
		nameW -= chosen.plateW
	}
	render.Text(img, name, chosen.content.Min.X, y+int(chosen.scale.Body),
		render.Style{Size: chosen.scale.Body, Bold: true, Shrink: true}, nameW, color.Black, render.Left)
	y += chosen.headerH
	if chosen.mainH > 0 {
		y += chosen.gap
		if hasSoC {
			maxW := chosen.content.Dx()
			if chosen.showRange {
				maxW = chosen.content.Dx() * 55 / 100
			}
			render.Text(img, fmt.Sprintf("%d %%", soc), chosen.content.Min.X, y+int(chosen.big),
				render.Style{Size: chosen.big, Bold: true, Shrink: true}, maxW, color.Black, render.Left)
		}
		if chosen.showRange {
			maxW := chosen.content.Dx()
			if hasSoC {
				maxW = chosen.content.Dx() * 40 / 100
			}
			render.Text(img, fmt.Sprintf("%d km", rangeKM), chosen.content.Max.X, y+int(chosen.big),
				render.Style{Size: chosen.rangeSize, Bold: true, Shrink: true}, maxW, color.Black, render.Right)
		}
		y += chosen.mainH
	}
	if chosen.flags.meter && hasSoC {
		y += chosen.gap
		wall := design.NewPen(w.Layout.RulePx).Frame
		bar := image.Rect(chosen.content.Min.X, y, chosen.content.Max.X, y+chosen.barH)
		design.DrawMeter(img, bar, m.meter(soc), wall)
		y += chosen.barH
	}
	if chosen.flags.charging && charging != "" {
		y += chosen.gap
		render.Text(img, charging, chosen.content.Min.X, y+int(chosen.scale.Detail),
			render.Style{Size: chosen.scale.Detail, Shrink: true}, chosen.content.Dx(), color.Black, render.Left)
	}
	return nil
}

// carChargingLine names the charging state, power and finish while the car
// charges. It is empty in every other state.
func (m *myskoda) carChargingLine(eta string) string {
	if !m.chargingInProgress() {
		return ""
	}
	parts := []string{m.chargeState()}
	if p, ok := m.power(); ok {
		parts = append(parts, m.num(p, 1)+" kW")
	}
	switch eta {
	case "none":
	case "remaining":
		if r := m.remaining(); r != "" {
			parts = append(parts, m.t("noch ", "left ")+r)
		}
	default:
		if phrase := m.finishPhrase(); phrase != "" {
			parts = append(parts, phrase)
		}
	}
	return strings.Join(parts, " · ")
}

// drawPicture scales src into r keeping its proportions and dithers it onto the
// palette's gray levels; a smooth picture would otherwise collapse into flat
// areas at 4 levels.
func drawPicture(img *image.Paletted, r image.Rectangle, src image.Image) {
	sb := src.Bounds()
	if sb.Empty() || r.Empty() {
		return
	}
	w, h := r.Dx(), r.Dy()
	if sb.Dx()*h > sb.Dy()*w {
		h = max(sb.Dy()*w/sb.Dx(), 1)
	} else {
		w = max(sb.Dx()*h/sb.Dy(), 1)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Rect, src, sb, xdraw.Over, nil)
	at := image.Rect(0, 0, w, h).Add(image.Pt(r.Min.X+(r.Dx()-w)/2, r.Min.Y+(r.Dy()-h)/2))
	draw.Draw(img, at, render.Dither(dst, render.Levels(img.Palette)), image.Point{}, draw.Src)
}

// thousands writes a number with the separator of the language: a dot in
// German, a comma in English.
func (m *myskoda) thousands(v int64) string {
	s := strconv.FormatInt(v, 10)
	sep := ","
	if m.lang == "de" {
		sep = "."
	}
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var out []byte
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, sep...)
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}
