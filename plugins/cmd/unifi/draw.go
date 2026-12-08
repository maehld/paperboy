// The status widget of the unifi plugin.

package main

import (
	"fmt"
	"image"
	"strings"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/format"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// The minimum cell sizes follow the body text, so the same logical cell takes
// the same branch at 100 % and 200 % (ADR 0208). The shares reproduce the
// former fixed pixels at a body of 16 px.
const (
	// minWidthShare is the narrowest cell that holds a label and a value, in
	// body text heights. It is 80 px at a body of 16 px.
	minWidthShare = 5
	// minStackShare is the smallest stacked cell that can still hold a label
	// and a value, in body text heights. It is 32 px at a body of 16 px, below
	// the declared minimum of 120x60 after the page padding; Tiles drops lines
	// and shrinks the value on its own.
	minStackShare = 2
	// minRowShare is the smallest row cell, in body text heights. It is 24 px
	// at a body of 16 px.
	minRowShare = 1.5
	// minValueShare is the narrowest value column, in body text heights. It is
	// 12 px at a body of 16 px, two glyphs at render.MinSize.
	minValueShare = 0.75
)

// minCellWidth is the narrowest cell for the stacked and the row layout.
func minCellWidth(s design.Scale) float64 { return s.Body * minWidthShare }

// minStackHeight is the smallest stacked cell height.
func minStackHeight(s design.Scale) float64 { return s.Body * minStackShare }

// minRowHeight is the smallest row cell height.
func minRowHeight(s design.Scale) float64 { return s.Body * minRowShare }

// minValueWidth is the narrowest column for the large value. Two glyphs at
// render.MinSize stay the readability floor; larger text needs a wider column.
func minValueWidth(s design.Scale) float64 {
	return max(2*render.MinSize, s.Body*minValueShare)
}

// wideRow reports whether a cell has the shape of the one-row layout: six
// times wider than tall. The share belongs to the cell, so both scales agree.
func wideRow(r image.Rectangle) bool { return r.Dx() > r.Dy()*6 }

// Render draws the network status. The cell is either a stacked tile (2x2 and
// 3x2) or one row with the value on the left and the status line on the right
// (6x1). The value is the count the focus names; the status line names the most
// important fact.
func (u *unifi) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	u.mu.Lock()
	snap, wan := u.snap, u.wanEnabled
	u.mu.Unlock()

	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	t := func(de, en string) string { return req.T(de, en) }
	scale := design.NewScale(req.TextPx(w), b.Dy())

	switch w.Widget {
	case "status":
		return drawStatus(img, b, snap, wan, w, req, t, scale)
	case "wan":
		return drawWAN(img, b, snap, wan, w, req, t, scale)
	}
	return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
}

// drawStatus draws the counts of the network: one large value, the device
// count as the second number and the status line below.
func drawStatus(img *image.Paletted, b image.Rectangle, snap snapshot, wan bool,
	w plugin.WidgetRequest, req *plugin.Request, t func(de, en string) string, scale design.Scale) error {
	label, count := t("Clients", "Clients"), snap.clients
	if w.Arg().String("focus", "clients") == "devices" {
		label, count = t("Geräte", "Devices"), len(snap.devices)
	}
	value := "–"
	if snap.loaded {
		value = format.Number(float64(count), 0, req.Lang())
	}
	status := ""
	if w.Arg().Bool("detail", true) {
		status = snap.statusLine(wan, t)
	}

	if wideRow(b) {
		return drawRow(img, b, label, value, status, scale, w)
	}
	return drawStacked(img, b, label, value, status, scale, w)
}

// drawStacked draws the label, the value and the status line as one tile. The
// tile label does not shrink with the cell, so a short cell reduces the whole
// scale: the label keeps at most a quarter of the height, and the value stays
// above the label while the status line still fits.
func drawStacked(img *image.Paletted, b image.Rectangle, label, value, status string, s design.Scale, w plugin.WidgetRequest) error {
	if float64(b.Dx()) < minCellWidth(s) || float64(b.Dy()) < minStackHeight(s) {
		return plugin.TooSmall(w)
	}
	if maxLabel := float64(b.Dy()) * 0.24; s.Detail > maxLabel {
		s = s.Scaled(maxLabel / s.Detail)
	}
	// The provider name is the most optional part of the line. Drop it when
	// the cell cannot hold it, so the latency stays readable.
	if render.Measure(status, s.Detail, false) > b.Dx() {
		if i := strings.LastIndex(status, " - "); i >= 0 {
			status = status[i+3:]
		}
	}
	tile := design.Tile{Label: label, Value: value, Detail: status}
	if !design.Tiles(img, b, []design.Tile{tile}, s, design.TileOptions{
		Columns: 1,
		Align:   render.Center,
		Gap:     0,
		Rule:    max(w.Layout.RulePx, 1),
	}) {
		return plugin.TooSmall(w)
	}
	return nil
}

// drawRow draws one row: the label and the large value on the left, the status
// line on the right. A 6x1 cell has no room for the stacked layout.
func drawRow(img *image.Paletted, b image.Rectangle, label, value, status string, s design.Scale, w plugin.WidgetRequest) error {
	if float64(b.Dx()) < minCellWidth(s) || float64(b.Dy()) < minRowHeight(s) {
		return plugin.TooSmall(w)
	}
	gap := max(w.Layout.PaddingPx, 4)
	labelSize := min(s.Detail, float64(b.Dy())*0.45)
	statusSize := min(s.Detail, float64(b.Dy())*0.5)

	labelW := render.Measure(label, labelSize, false)
	valueX := b.Min.X + labelW + gap
	statusW := 0
	if status != "" {
		statusW = min(render.Measure(status, statusSize, false), b.Dx()*3/5)
	}
	valueMaxX := b.Max.X
	if statusW > 0 {
		valueMaxX = b.Max.X - statusW - gap
	}
	if float64(valueMaxX-valueX) < minValueWidth(s) {
		return plugin.TooSmall(w)
	}

	render.TextAt(img, label, b.Min.X, capBaseline(b.Min.Y, b.Dy(), labelSize),
		labelSize, false, render.Black, render.Left)
	if !design.DrawHero(img, image.Rect(valueX, b.Min.Y, valueMaxX, b.Max.Y),
		design.Hero{Value: value}, s) {
		return plugin.TooSmall(w)
	}
	if status != "" {
		text := render.Ellipsize(status, statusSize, false, statusW)
		render.TextAt(img, text, b.Max.X, capBaseline(b.Min.Y, b.Dy(), statusSize),
			statusSize, false, design.Muted(img), render.Right)
	}
	return nil
}

// capBaseline centers the capitals of a line in a box of height h. The design
// package keeps its own helper private; the row layout needs the same anchor.
func capBaseline(top, h int, size float64) int {
	const capShare = 0.72
	return top + int((float64(h)+size*capShare)/2)
}

// drawWAN draws one status for the whole connection: the latency as the large
// value, the provider below it, and a note when the connection is not healthy.
// It never shows a single WAN: the private answer carries one summary for the
// active connection (ADR 0176).
func drawWAN(img *image.Paletted, b image.Rectangle, snap snapshot, wanEnabled bool,
	w plugin.WidgetRequest, req *plugin.Request, t func(de, en string) string, s design.Scale) error {
	if !wanEnabled {
		return fmt.Errorf("the wan widget needs wan: true in the plugin config")
	}
	if float64(b.Dx()) < minCellWidth(s) || float64(b.Dy()) < minRowHeight(s) {
		return plugin.TooSmall(w)
	}
	label := t("Internet", "Internet")
	if !snap.loaded || (snap.wan.ISPName == "" && snap.www.Latency == nil) {
		if !design.Notice(img, b, t("Kein WAN", "No WAN data"), s) {
			return plugin.TooSmall(w)
		}
		return nil
	}

	value, unit := "–", ""
	if snap.www.Status == "ok" && snap.www.Latency != nil {
		value = format.Number(float64(*snap.www.Latency), 0, req.Lang())
		unit = "ms"
	}
	note := ""
	switch {
	case snap.www.Status != "ok":
		note = t("Internet gestört", "Internet is down")
	case snap.wan.Status != "ok":
		note = t("Anschluss gestört", "WAN is down")
	}

	var details []string
	if w.Arg().Bool("speed", true) {
		if down, up := snap.speed(true), snap.speed(false); down != nil && up != nil {
			details = append(details, "↓ "+mbit(*down, req.Lang())+"  ↑ "+mbit(*up, req.Lang()))
		}
	}
	if w.Arg().Bool("traffic", false) {
		details = append(details, "↓ "+rate(snap.wan.RxBytesR, req.Lang())+"  ↑ "+rate(snap.wan.TxBytesR, req.Lang()))
	}
	if w.Arg().Bool("ip", false) && snap.wan.WANIP != "" {
		details = append(details, snap.wan.WANIP)
	}

	if wideRow(b) {
		status := snap.wan.ISPName
		if note != "" {
			status = note
		}
		return drawRow(img, b, label, strings.TrimSpace(value+" "+unit), status, s, w)
	}
	// The design drops details before the caption. Two detail lines are worth
	// more than the provider name, so the provider gives way instead of losing
	// the second line.
	caption := snap.wan.ISPName
	if len(details) > 1 {
		caption = ""
	}
	hero := design.Hero{
		Label: label, Value: value, Unit: unit, Caption: caption,
		Details: details, Note: note, Align: render.Center, Rule: max(w.Layout.RulePx, 1),
	}
	if !design.DrawHero(img, b, hero, s) {
		return plugin.TooSmall(w)
	}
	return nil
}

// mbit writes a speedtest result in Mbit/s.
func mbit(v float64, lang string) string {
	return format.Number(v, 0, lang) + " Mbit/s"
}

// rate writes a byte rate per second in a unit a reader expects.
func rate(v float64, lang string) string {
	switch {
	case v >= 1e6:
		return format.Number(v/1e6, 1, lang) + " MB/s"
	case v >= 1e3:
		return format.Number(v/1e3, 0, lang) + " kB/s"
	default:
		return format.Number(v, 0, lang) + " B/s"
	}
}
