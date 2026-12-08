package main

import (
	"image"
	"image/color"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// The prices list keeps render.MinSize as the documented readability floor and
// takes its column shares from the body text, so 100 % and 200 % choose the
// same branch (ADR 0208).
const (
	// listFloor is the smallest list height that still holds one row.
	listFloor = render.MinSize
	// rowFloor is the smallest row: the text with a little air above and below.
	rowFloor = render.MinSize * 1.3
	// nameDistanceShare is the name column in body text above which the
	// distance column stays: 2.5 × BodyPx, 40 px at a body of 16 px.
	nameDistanceShare = 2.5
	// nameShare is the smallest name column in body text: 1.25 × BodyPx,
	// 20 px at a body of 16 px.
	nameShare = 1.25
)

// prices lists the nearest stations: name and open state left, distance and
// price right. The cheapest row is bold.
func (f *fuel) prices(w plugin.WidgetRequest, img *image.Paletted) error {
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	name, err := fuelFrom(w.Arg())
	if err != nil {
		return err
	}
	list := stationsWithFuel(f.cur, name)
	if len(list) == 0 {
		return f.message(w, img, f.t("Keine Preise", "No prices"))
	}
	n := w.Arg().Int("stations", 5)
	n = min(max(n, 1), min(len(list), maxStations))

	base := f.req.TextPx(w)
	head := min(base*0.9, float64(b.Dy())*0.16)
	top := b.Min.Y + int(head*1.5)
	if b.Max.Y-top < listFloor {
		return plugin.TooSmall(w)
	}
	rowH := float64(b.Max.Y-top) / float64(n)
	if rowH < base {
		n = max(int(float64(b.Max.Y-top)/base), 1)
		n = min(n, len(list))
		rowH = float64(b.Max.Y-top) / float64(n)
	}
	if n < 1 || rowH < rowFloor {
		return plugin.TooSmall(w)
	}

	gap := max(w.Layout.PaddingPx, 4)
	rule := max(w.Layout.RulePx, 1)
	nameSize := min(rowH*0.55, base*0.95)
	priceSize := min(rowH*0.62, base*1.05)
	priceW := render.Measure("1,699", priceSize, true)
	distW := render.Measure("99,9 km", nameSize, false)
	nameW := b.Dx() - priceW - distW - 2*gap
	showDist := true
	if float64(nameW) < nameDistanceShare*base {
		showDist = false
		nameW = b.Dx() - priceW - gap
	}
	if float64(nameW) < nameShare*base {
		return plugin.TooSmall(w)
	}

	render.Text(img, fuelLabel(name), b.Min.X, b.Min.Y+int(head),
		render.Style{Size: head, Bold: true, Shrink: true}, b.Dx()-priceW-gap, color.Black, render.Left)
	render.Text(img, "€/l", b.Max.X, b.Min.Y+int(head*0.95),
		render.Style{Size: head * 0.85}, priceW, color.Black, render.Right)

	mark := -1
	if cheap, ok := cheapestStation(list, name); ok {
		for i, s := range list {
			if s.ID == cheap.ID {
				mark = i
				break
			}
		}
	}
	for i, s := range list[:n] {
		rowY := top + int(float64(i)*rowH)
		baseline := rowY + int(rowH*0.72)
		cheap := i == mark
		text := s.label()
		if !s.Open {
			text += " · " + f.t("zu", "closed")
		}
		render.Text(img, text, b.Min.X, baseline,
			render.Style{Size: nameSize, Bold: cheap, Shrink: true}, nameW, color.Black, render.Left)
		v, _ := s.fuel(name)
		price := f.money(v)
		priceW := render.Measure(price, priceSize, cheap)
		if showDist {
			render.Text(img, f.km(s.Dist), b.Max.X-priceW-gap, baseline,
				render.Style{Size: nameSize, Shrink: true}, distW, color.Black, render.Right)
		}
		render.Text(img, price, b.Max.X, baseline,
			render.Style{Size: priceSize, Bold: cheap, Shrink: true}, priceW+2, color.Black, render.Right)
		if i > 0 && rowH > base*1.15 {
			render.HLine(img, b.Min.X, rowY, b.Max.X, rule)
		}
	}
	return nil
}

// cheapest shows one large price: the fuel, the station, the distance, the
// open state and since when the price holds.
func (f *fuel) cheapest(w plugin.WidgetRequest, img *image.Paletted) error {
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	name, err := fuelFrom(w.Arg())
	if err != nil {
		return err
	}
	s, ok := cheapestStation(f.cur, name)
	if !ok {
		return f.message(w, img, f.t("Keine Preise", "No prices"))
	}
	v, _ := s.fuel(name)

	detail := f.km(s.Dist) + " · " + f.openText(s.Open)
	if since := f.lastChange(name); !since.IsZero() {
		detail += " · " + f.t("unverändert seit ", "unchanged since ") + since.In(f.loc).Format("15:04")
	}
	hero := design.Hero{
		Label:   fuelLabel(name) + " · €/l",
		Value:   f.money(v),
		Caption: s.label(),
		Details: []string{detail},
	}
	if !design.DrawHero(img, b, hero, design.NewScale(f.req.TextPx(w), b.Dy())) {
		return plugin.TooSmall(w)
	}
	return nil
}
