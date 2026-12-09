package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// The minimum sizes follow the body text, so a cell doubled at 200 % takes the
// same branch (ADR 0208). At a body of 16 px each share reproduces the former
// pixel value.
const (
	offlineMinWidthShare        = 2.5   // 40 px: room for a word
	printerMinWidthShare        = 9.375 // 150 px: state and message above the temperatures
	printerMinHeightShare       = 3.2   // 51 px: header, message and two temperature rows
	temperatureRowMinWidthShare = 2.5   // 40 px: a label and its value
	temperaturesMinWidthShare   = 8.75  // 140 px: label and value on one line
	temperaturesMinHeightShare  = 2.6   // 41 px: two rows with their gauges
	progressTextMinWidthShare   = 3.125 // 50 px: state and remaining time beside the ring
	barMinShare                 = 0.125 // 2 px: the frame and the fill stay visible
	gaugeMinWidthShare          = 0.25  // 4 px: the gauge shows a wall and a fill
	gaugeMinHeightShare         = 0.125 // 2 px: the gauge keeps its wall
)

// The progress ring is a graphic, not text. Its wall and its value fit the
// ring itself, so the cell minimum stays a fixed pixel value instead of a share
// of the body text (ADR 0208). A short cell keeps the ring and drops the
// optional text lines beside it.
const (
	progressMinWidthPx  = 130 // the ring and its optional text
	progressMinHeightPx = 90  // the ring with its value
)

// Fixed tokens keep ink visible at any scale. They do not follow the type.
const (
	barHeightFloorPx = 5 // a shallower bar has no frame and no fill
	gapFloorPx       = 2 // a label stays off its value
	tickFloorPx      = 2 // a target tick stays visible
)

// sharePx returns a share of the body text in whole pixels. A threshold that
// follows the type keeps the same branch at 100 % and 200 % (ADR 0208).
func sharePx(body, share float64) int {
	return int(max(body, 0) * share)
}

// Render draws one widget. A printer that does not answer fills the cell with
// a short notice instead of an error.
func (p *prusalink) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	switch w.Widget {
	case "printer", "progress", "temperatures":
	default:
		return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
	}
	if p.snap.offline() {
		return drawOffline(req, w, img)
	}
	switch w.Widget {
	case "printer":
		return p.drawPrinter(req, w, img)
	case "progress":
		return p.drawProgress(req, w, img)
	}
	return p.drawTemperatures(req, w, img)
}

// drawOffline fills the cell with the offline notice, so a switched-off
// printer looks the same in every widget.
func drawOffline(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	inner := img.Rect.Inset(max(w.Layout.PaddingPx, 0))
	base := max(req.TextPx(w), render.MinSize)
	size := min(base, float64(inner.Dy())*0.5)
	if inner.Dx() < sharePx(base, offlineMinWidthShare) || size < render.MinSize {
		return plugin.TooSmall(w)
	}
	baseline := inner.Min.Y + (inner.Dy()+int(size*0.72))/2
	render.Text(img, req.T("Drucker offline", "Printer offline"),
		inner.Min.X+inner.Dx()/2, baseline,
		render.Style{Size: size, Bold: true, Shrink: true}, inner.Dx(), render.Black, render.Center)
	return nil
}

// stateLabel names the printer state in the page's language.
func stateLabel(req *plugin.Request, state string) string {
	switch strings.ToUpper(state) {
	case "IDLE":
		return req.T("Bereit", "Idle")
	case "BUSY":
		return req.T("Beschäftigt", "Busy")
	case "PRINTING":
		return req.T("Druckt", "Printing")
	case "PAUSED":
		return req.T("Pausiert", "Paused")
	case "FINISHED":
		return req.T("Fertig", "Finished")
	case "STOPPED":
		return req.T("Gestoppt", "Stopped")
	case "ERROR":
		return req.T("Fehler", "Error")
	case "ATTENTION":
		return req.T("Handlung nötig", "Attention needed")
	case "READY":
		return req.T("Bereit", "Ready")
	}
	return req.T("Unbekannt", "Unknown")
}

// durationText shortens a duration to hours and minutes. A round value names
// no minutes.
func durationText(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	if m < 1 {
		return "< 1 min"
	}
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

// tempText writes the current temperature and, when it has a target, the
// target after a slash.
func tempText(cur, target *float64) string {
	if cur == nil {
		return "–"
	}
	s := strconv.Itoa(int(math.Round(*cur)))
	if target != nil && *target > 0 {
		s += "/" + strconv.Itoa(int(math.Round(*target)))
	}
	return s + " °C"
}

func (p *prusalink) drawPrinter(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	inner := img.Rect.Inset(max(w.Layout.PaddingPx, 0))
	base := max(req.TextPx(w), render.MinSize)
	if inner.Dx() < sharePx(base, printerMinWidthShare) || inner.Dy() < sharePx(base, printerMinHeightShare) {
		return plugin.TooSmall(w)
	}
	rule := max(w.Layout.RulePx, 1)
	muted := design.Muted(img)
	scale := design.NewScale(req.TextPx(w), inner.Dy())
	d := p.snap
	running := d.running()

	y := inner.Min.Y
	headerSize := scale.Detail
	stateWidth := inner.Dx()
	if running {
		if rem, ok := d.remaining(); ok {
			txt := durationText(rem)
			remSize := scale.Tiny
			tw := render.Measure(txt, remSize, true)
			if tw+int(base*0.5) < inner.Dx()/2 {
				render.Text(img, txt, inner.Max.X, y+int(remSize), render.Style{Size: remSize, Bold: true}, tw+4, render.Black, render.Right)
				stateWidth -= tw + int(base*0.5)
			}
		}
	}
	render.Text(img, stateLabel(req, d.state()), inner.Min.X, y+int(headerSize), render.Style{Size: headerSize, Bold: true, Shrink: true}, stateWidth, render.Black, render.Left)
	y += int(headerSize * 1.4)

	small := scale.Tiny
	if msg := d.message(); msg != "" && inner.Max.Y-y > int(small*3) {
		render.Text(img, render.Ellipsize(msg, small, false, inner.Dx()), inner.Min.X, y+int(small), render.Style{Size: small}, inner.Dx(), muted, render.Left)
		y += int(small * 1.3)
	}
	if name := d.jobName(); name != "" && inner.Max.Y-y > int(small*4) {
		render.Text(img, render.Ellipsize(name, small, false, inner.Dx()), inner.Min.X, y+int(small), render.Style{Size: small}, inner.Dx(), muted, render.Left)
		y += int(small * 1.3)
	} else if !running && inner.Max.Y-y > int(small*4) {
		render.Text(img, req.T("kein Auftrag", "no job"), inner.Min.X, y+int(small), render.Style{Size: small}, inner.Dx(), muted, render.Left)
		y += int(small * 1.3)
	}

	// The temperatures sit at the bottom; the bar takes the middle of the
	// room that is left, so a tall cell does not collect blank space.
	rowH := int(base * 1.7)
	bottom := inner.Max.Y - rowH
	if bottom < y || rowH < int(base) {
		return nil
	}
	if pct, ok := d.progress(); ok && running {
		barH := max(int(base*0.22), barHeightFloorPx)
		top := y + (bottom-y-barH)/2
		if top >= y {
			drawBar(img, image.Rect(inner.Min.X, top, inner.Max.X, top+barH), pct/100, rule, base)
		}
	}
	tempRow(img, image.Rect(inner.Min.X, bottom, inner.Min.X+inner.Dx()/2, inner.Max.Y), scale, muted,
		req.T("Düse", "Nozzle"), d.status.Printer.TempNozzle, d.status.Printer.TargetNozzle)
	tempRow(img, image.Rect(inner.Min.X+inner.Dx()/2, bottom, inner.Max.X, inner.Max.Y), scale, muted,
		req.T("Bett", "Bed"), d.status.Printer.TempBed, d.status.Printer.TargetBed)
	return nil
}

// tempRow draws one label with its temperature, either label above value or on
// one line when the widget is flat.
func tempRow(img *image.Paletted, r image.Rectangle, scale design.Scale, muted color.Color, label string, cur, target *float64) {
	if r.Dx() < sharePx(scale.Body, temperatureRowMinWidthShare) || r.Dy() < int(scale.Body) {
		return
	}
	labelSize := scale.Tiny
	valueSize := scale.Detail
	value := tempText(cur, target)
	if r.Dy() >= int(scale.Body*1.7) {
		render.Text(img, label, r.Min.X, r.Min.Y+int(labelSize), render.Style{Size: labelSize}, r.Dx(), muted, render.Left)
		render.Text(img, value, r.Min.X, r.Min.Y+int(labelSize)+int(valueSize*1.05), render.Style{Size: valueSize, Bold: true, Shrink: true}, r.Dx(), render.Black, render.Left)
		return
	}
	render.Text(img, label, r.Min.X, r.Min.Y+int(valueSize), render.Style{Size: labelSize}, r.Dx()/2, muted, render.Left)
	render.Text(img, value, r.Max.X, r.Min.Y+int(valueSize), render.Style{Size: valueSize, Bold: true, Shrink: true}, r.Dx()/2, render.Black, render.Right)
}

// progressLine is one line of the text block beside the progress ring.
type progressLine struct {
	text  string
	size  float64
	bold  bool
	color color.Color
}

// progressTextHeight is the pitch of a progress text block.
func progressTextHeight(lines []progressLine) int {
	height := 0
	for _, l := range lines {
		height += int(l.size * 1.35)
	}
	return height
}

// progressTextFits reports whether the block, including the ascent of its
// first line and the descent of its last line, stays inside inner.
func progressTextFits(lines []progressLine, inner image.Rectangle) bool {
	height := progressTextHeight(lines)
	if height > inner.Dy() {
		return false
	}
	y := inner.Min.Y + (inner.Dy()-height)/2
	for _, l := range lines {
		y += int(l.size * 1.05)
		m := render.Face(l.size, l.bold).Metrics()
		if y-m.Ascent.Round() < inner.Min.Y || y+m.Descent.Round() > inner.Max.Y {
			return false
		}
		y += int(l.size * 0.3)
	}
	return true
}

func (p *prusalink) drawProgress(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	inner := img.Rect.Inset(max(w.Layout.PaddingPx, 0))
	base := max(req.TextPx(w), render.MinSize)
	if inner.Dx() < progressMinWidthPx || inner.Dy() < progressMinHeightPx {
		return plugin.TooSmall(w)
	}
	d := p.snap
	muted := design.Muted(img)
	scale := design.NewScale(req.TextPx(w), inner.Dy())

	if !d.running() {
		bigSize := max(min(scale.Title, float64(inner.Dy())*0.32), render.MinSize)
		mid := inner.Min.Y + inner.Dy()/2
		render.Text(img, stateLabel(req, d.state()), inner.Min.X+inner.Dx()/2, mid,
			render.Style{Size: bigSize, Bold: true, Shrink: true}, inner.Dx(), render.Black, render.Center)
		sub := d.jobName()
		if sub == "" {
			sub = req.T("kein Auftrag", "no job")
		}
		subSize := scale.Tiny
		render.Text(img, render.Ellipsize(sub, subSize, false, inner.Dx()), inner.Min.X+inner.Dx()/2, mid+int(subSize*1.6),
			render.Style{Size: subSize}, inner.Dx(), muted, render.Center)
		return nil
	}

	pct, ok := d.progress()
	if !ok {
		pct = 0
	}
	pct = min(max(pct, 0), 100)
	size := min(inner.Dy(), inner.Dx()*3/5)
	top := inner.Min.Y + (inner.Dy()-size)/2
	ring := image.Rect(inner.Min.X, top, inner.Min.X+size, top+size)
	// The ring is a graphic: its value fits the ring itself. Cap the body so
	// the shared ring floor accepts the fixed cell minimum even at a large text
	// scale. The one-pixel margin keeps the rounded floor inside the ring
	// (ADR 0208).
	ringScale := design.NewScale(min(scale.Body, float64(size-1)/design.MinRingShare), inner.Dy())
	if !design.DrawProgressRing(img, ring, design.ProgressRing{
		Fraction: pct / 100,
		Value:    strconv.Itoa(int(math.Round(pct))),
		Unit:     "%",
	}, ringScale) {
		return plugin.TooSmall(w)
	}

	x := inner.Min.X + size + int(float64(size)*0.12)
	width := inner.Max.X - x
	if width < sharePx(base, progressTextMinWidthShare) {
		return nil
	}
	lines := []progressLine{{stateLabel(req, d.state()), scale.Detail, true, render.Black}}
	if rem, ok := d.remaining(); ok {
		lines = append(lines, progressLine{durationText(rem), scale.Detail, true, render.Black})
	}
	if name := d.jobName(); name != "" {
		lines = append(lines, progressLine{render.Ellipsize(name, scale.Tiny, false, width), scale.Tiny, false, muted})
	}
	// Drop the optional lines from the back until the block fits the inner
	// height. The status alone must fit, else the widget is too small.
	for len(lines) > 1 && !progressTextFits(lines, inner) {
		lines = lines[:len(lines)-1]
	}
	if !progressTextFits(lines, inner) {
		return plugin.TooSmall(w)
	}
	height := progressTextHeight(lines)
	y := inner.Min.Y + (inner.Dy()-height)/2
	for _, l := range lines {
		y += int(l.size * 1.05)
		render.Text(img, l.text, x, y, render.Style{Size: l.size, Bold: l.bold, Shrink: true}, width, l.color, render.Left)
		y += int(l.size * 0.3)
	}
	return nil
}

func (p *prusalink) drawTemperatures(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	inner := img.Rect.Inset(max(w.Layout.PaddingPx, 0))
	base := max(req.TextPx(w), render.MinSize)
	if inner.Dx() < sharePx(base, temperaturesMinWidthShare) || inner.Dy() < sharePx(base, temperaturesMinHeightShare) {
		return plugin.TooSmall(w)
	}
	rule := max(w.Layout.RulePx, 1)
	muted := design.Muted(img)
	scale := design.NewScale(req.TextPx(w), inner.Dy())
	d := p.snap
	rows := []struct {
		label  string
		cur    *float64
		target *float64
		max    float64
	}{
		{req.T("Düse", "Nozzle"), d.status.Printer.TempNozzle, d.status.Printer.TargetNozzle, 300},
		{req.T("Bett", "Bed"), d.status.Printer.TempBed, d.status.Printer.TargetBed, 120},
	}
	rowH := inner.Dy() / len(rows)
	labelSize := scale.Detail
	barH := max(int(scale.Body*0.22), barHeightFloorPx)
	for i, row := range rows {
		top := inner.Min.Y + i*rowH
		value := tempText(row.cur, row.target)
		valueSize := tempValueSize(scale, rowH, row.label, value, inner.Dx())
		group := int(valueSize) + int(base*0.3) + barH
		start := top + max((rowH-group)/2, 0)
		baseline := start + int(valueSize)
		valueW := render.Measure(value, valueSize, true)
		room := inner.Dx() - valueW - tempGap(labelSize)
		if label := render.Ellipsize(row.label, labelSize, false, room); label != "" {
			render.TextAt(img, label, inner.Min.X, baseline, labelSize, false, muted, render.Left)
		}
		render.Text(img, value, inner.Max.X, baseline, render.Style{Size: valueSize, Bold: true, Shrink: true},
			inner.Dx(), render.Black, render.Right)
		barTop := start + int(valueSize) + int(base*0.3)
		var valueTemp, tick float64
		if row.cur != nil {
			valueTemp = *row.cur
		}
		if row.target != nil {
			tick = *row.target
		}
		drawGauge(img, image.Rect(inner.Min.X, barTop, inner.Max.X, barTop+barH), valueTemp, tick, row.max, rule, base)
	}
	return nil
}

// tempGap is the smallest distance between a temperature label and its value.
func tempGap(labelSize float64) int {
	return max(int(math.Round(labelSize*0.12)), gapFloorPx)
}

// tempValueSize picks the largest value role that leaves the full label a gap.
// The value never drops below Detail for a label; a value that still does not
// fit shrinks to the rect, and the label takes what is left.
func tempValueSize(scale design.Scale, rowH int, label, value string, width int) float64 {
	cap := max(min(scale.Title, float64(rowH)*0.35), render.MinSize)
	need := render.Measure(label, scale.Detail, false) + tempGap(scale.Detail)
	for _, size := range []float64{cap, scale.Body, scale.Detail} {
		if size > cap+0.5 || size < scale.Detail-0.5 {
			continue
		}
		if render.Measure(value, size, true)+need <= width {
			return size
		}
	}
	return max(min(cap, scale.Detail), render.MinSize)
}

// drawBar draws an outlined bar with its filled part. A zero ratio shows the
// empty track.
func drawBar(img *image.Paletted, r image.Rectangle, ratio float64, rule int, body float64) {
	if r.Dx() <= sharePx(body, barMinShare) || r.Dy() <= sharePx(body, barMinShare) {
		return
	}
	drawFrame(img, r, rule)
	inner := image.Rect(r.Min.X+rule, r.Min.Y+rule, r.Max.X-rule, r.Max.Y-rule)
	width := int(float64(inner.Dx()) * min(max(ratio, 0), 1))
	if width <= 0 {
		return
	}
	fillPart(img, image.Rect(inner.Min.X, inner.Min.Y, inner.Min.X+width, inner.Max.Y))
}

// drawGauge draws a scale from zero to max: the value fills the bar and the
// target is a tick, so a heating nozzle is visible before it reaches the
// target.
func drawGauge(img *image.Paletted, r image.Rectangle, value, target, full float64, rule int, body float64) {
	if r.Dx() <= sharePx(body, gaugeMinWidthShare) || r.Dy() <= sharePx(body, gaugeMinHeightShare) || full <= 0 {
		return
	}
	drawFrame(img, r, rule)
	inner := image.Rect(r.Min.X+rule, r.Min.Y+rule, r.Max.X-rule, r.Max.Y-rule)
	if inner.Dx() <= 0 || inner.Dy() <= 0 {
		return
	}
	if width := int(float64(inner.Dx()) * min(max(value/full, 0), 1)); width > 0 {
		fillPart(img, image.Rect(inner.Min.X, inner.Min.Y, inner.Min.X+width, inner.Max.Y))
	}
	if target > 0 {
		x := inner.Min.X + int(float64(inner.Dx())*min(max(target/full, 0), 1))
		x = min(max(x, inner.Min.X), inner.Max.X-max(rule, tickFloorPx))
		render.FillColor(img, image.Rect(x, r.Min.Y, x+max(rule, tickFloorPx), r.Max.Y), render.Black)
	}
}

func drawFrame(img *image.Paletted, r image.Rectangle, rule int) {
	render.HLine(img, r.Min.X, r.Min.Y, r.Max.X, rule)
	render.HLine(img, r.Min.X, r.Max.Y-rule, r.Max.X, rule)
	render.VLine(img, r.Min.X, r.Min.Y, r.Max.Y, rule)
	render.VLine(img, r.Max.X-rule, r.Min.Y, r.Max.Y, rule)
}

// fillPart fills the inside of a bar. A one-bit panel gets rows instead of a
// gray tone, so the filled part stays visible.
func fillPart(img *image.Paletted, r image.Rectangle) {
	if render.Levels(img.Palette) >= 4 {
		render.FillColor(img, r, render.DarkGray)
		return
	}
	render.Fill(img, r, "shade")
}
