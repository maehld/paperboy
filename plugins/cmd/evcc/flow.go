package main

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// activeLoadpoints are the charging points that take part in the flow: the ones
// that charge or draw power.
func (s *state) activeLoadpoints() []*loadpoint {
	var out []*loadpoint
	for i := range s.Loadpoints {
		lp := &s.Loadpoints[i]
		if lp.Charging || lp.ChargePower > flowIdle {
			out = append(out, lp)
		}
	}
	return out
}

// flowIdle is the power in watts below which a flow counts as no flow.
const flowIdle = 10

// flowIdleEnergy is the energy in kWh below which a period shows no flow.
const flowIdleEnergy = 0.05

func lpName(lp *loadpoint) string {
	if lp.VehicleTitle != "" {
		return lp.VehicleTitle
	}
	return lp.Title
}

// hasBattery reports whether evcc knows a home battery.
func (s *state) hasBattery() bool { return s.Battery != nil && s.Battery.Capacity > 0 }

// Indices of the sources and sinks in splitFlows; loadpoint i is splitLP+i.
// They are not node indices, because a flow model leaves out the battery and
// the loadpoints when evcc reports none.
const (
	splitPV = iota
	splitGrid
	splitBattery
	splitHome
	splitLP
)

// flowShare is the power flowing from one node to another.
type flowShare struct {
	from, to int
	power    float64
}

// splitFlows divides evcc's measurements into flows between pairs of nodes,
// the way Home Assistant's energy distribution does. Sources are PV, grid
// import (grid > 0) and battery discharge (battery > 0); sinks are the home,
// the loadpoints, battery charging and grid export. The sources are spent in
// this order, each filling the sinks in the order given:
//
//  1. PV: home, loadpoints, battery, grid (export).
//  2. Battery discharge: home, loadpoints, grid (export).
//  3. Grid import: home, loadpoints, battery.
//
// So PV serves the consumers first and charges the battery or exports only
// what is left, and a deficit is covered by the battery before the grid.
// Measurements rarely balance exactly; a remainder on either side is dropped.
func splitFlows(pv, grid, battery, home float64, lps []float64) []flowShare {
	need := make([]float64, splitLP+len(lps))
	need[splitHome] = max(home, 0)
	need[splitBattery] = max(-battery, 0)
	need[splitGrid] = max(-grid, 0)
	consumers := []int{splitHome}
	for i, p := range lps {
		need[splitLP+i] = max(p, 0)
		consumers = append(consumers, splitLP+i)
	}
	var out []flowShare
	spend := func(from int, have float64, extra ...int) {
		for _, to := range append(append([]int{}, consumers...), extra...) {
			p := math.Min(have, need[to])
			if p > 0 {
				out = append(out, flowShare{from, to, p})
				have -= p
				need[to] -= p
			}
		}
	}
	spend(splitPV, max(pv, 0), splitBattery, splitGrid)
	spend(splitBattery, max(battery, 0), splitGrid)
	spend(splitGrid, max(grid, 0), splitBattery)
	return out
}

// flowNode is one box of the flow diagram.
type flowNode struct {
	icon, label, short, value string
	net                       float64 // positive flows into the hub
	soc                       float64 // state of charge of a battery
	hasSOC                    bool
	idle                      bool
	rect                      image.Rectangle
}

// flowModel is the topology and the values of one flow: current power or the
// energy of a period. The role indices map the optional battery and the
// loadpoints to their places in the variable nodes slice.
type flowModel struct {
	nodes   []*flowNode
	pv      int // index of the PV node
	grid    int // index of the grid node
	battery int // index of the battery, or -1
	home    int // index of the home node
	lps     int // number of loadpoints at the end of nodes
	energy  bool
}

// flow draws the energy flow: the hub in the middle, PV above, the battery
// below, the grid left and the home right. Loadpoints are text lines below the
// home and hang on a thin tree. A link is drawn only while power or energy
// flows; an idle node keeps its card and value, but has no line.
func (e *evcc) flow(w plugin.WidgetRequest, img *image.Paletted) error {
	m, err := e.flowModel(w)
	if err != nil {
		return err
	}
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	// The graphic scale sizes the diagram, so its minimum is a pixel floor of
	// the drawing, not a share of the body text: the cards, the hub, the link
	// gaps, one card line and one row box per charger line at the readability
	// floor must fit the cell.
	g := flowGeometryFor(img.Rect, b)
	if !g.fits(b, m.lps) {
		return plugin.TooSmall(w)
	}
	s := design.NewScale(e.req.TextPx(w), img.Rect.Dy())
	W, H := float64(b.Dx()), float64(b.Dy())
	cx := float64(b.Min.X) + W/2
	cy := float64(b.Min.Y) + H/2

	nlp := m.lps
	nodes := m.nodes
	pv, grid, home := nodes[m.pv], nodes[m.grid], nodes[m.home]
	var bat *flowNode
	if m.battery >= 0 {
		bat = nodes[m.battery]
	}
	lpn := nodes[m.home+1:]

	pv.rect = rectAt(cx-g.midW/2, float64(b.Min.Y), g.midW, g.cardH)
	if bat != nil {
		bat.rect = rectAt(cx-g.midW/2, float64(b.Max.Y)-g.cardH, g.midW, g.cardH)
	}
	grid.rect = rectAt(float64(b.Min.X), cy-g.cardH/2, g.sideW, g.cardH)

	// The chargers are text lines, so they need far less height than cards. A
	// group that does not fit shrinks its rows before the home card moves.
	rowH := g.rowH
	groupH := g.cardH + float64(nlp)*rowH + float64(nlp)*g.gap
	if groupH > H && nlp > 0 {
		rowH = math.Max((H-g.cardH-float64(nlp)*g.gap)/float64(nlp), 10)
	}
	homeTop, rowY := flowPlacement(b, cy, g.cardH, rowH, g.gap, nlp)
	home.rect = rectAt(float64(b.Max.X)-g.sideW, homeTop, g.sideW, g.cardH)
	for i, n := range lpn {
		n.rect = rectAt(float64(b.Max.X)-g.sideW, rowY[i], g.sideW, rowH)
	}

	hubTop, hubBottom := cy-g.hubD/2, cy+g.hubD/2
	hubLeft, hubRight := cx-g.hubD/2, cx+g.hubD/2

	// Every link keeps the same clearance to the box it leaves and to the box
	// or hub it reaches. The head lies inside that length, so the arrow counts
	// into the line and never makes the gap smaller.
	for _, l := range flowLinks(m, cx, cy, hubTop, hubBottom, hubLeft, hubRight, g.gap) {
		e.flowArrow(img, l.path, l.node.net, g.stroke, g.head, l.node.idle)
	}

	// Hub: a circle with the inverter bolt.
	fillDisc(img, cx, cy, g.hubD/2, color.Black)
	fillDisc(img, cx, cy, g.hubD/2-g.ring, color.White)
	drawFlowIcon(img, "hub", rectAt(cx-g.hubD*0.40, cy-g.hubD*0.40, g.hubD*0.80, g.hubD*0.80), color.Black)

	for i, n := range nodes {
		if n == nil || i > m.home {
			continue
		}
		e.flowCard(img, n, s, g)
	}

	// Active chargers are plain text lines below the home; no line joins them,
	// so nothing runs into the vehicle names. A row starts under the home but
	// keeps clear of a battery card below the hub.
	x0, x1 := flowRowBounds(home, bat, lpn, g.gap)
	for _, n := range lpn {
		e.flowTextRow(img, n, x0, x1, s)
	}
	return nil
}

// flowLink is one link of the diagram: the node it belongs to and the path
// from that node to the hub.
type flowLink struct {
	node *flowNode
	path []fpt
}

// flowLinks builds the links between the placed cards and the hub. Every link
// belongs to the node it leaves, so the arrow uses that node's own power and
// idle state.
func flowLinks(m *flowModel, cx, cy, hubTop, hubBottom, hubLeft, hubRight, linkGap float64) []flowLink {
	nodes := m.nodes
	pv, grid, home := nodes[m.pv], nodes[m.grid], nodes[m.home]
	links := []flowLink{
		{pv, []fpt{{cx, float64(pv.rect.Max.Y) + linkGap}, {cx, hubTop - linkGap}}},
	}
	if m.battery >= 0 {
		bat := nodes[m.battery]
		links = append(links, flowLink{bat, []fpt{{cx, float64(bat.rect.Min.Y) - linkGap}, {cx, hubBottom + linkGap}}})
	}
	links = append(links, flowLink{grid, []fpt{{float64(grid.rect.Max.X) + linkGap, cy}, {hubLeft - linkGap, cy}}})
	homeY := float64(home.rect.Min.Y+home.rect.Max.Y) / 2
	laneX := (hubRight + float64(home.rect.Min.X)) / 2
	links = append(links, flowLink{home, []fpt{{float64(home.rect.Min.X) - linkGap, homeY}, {laneX, homeY}, {laneX, cy}, {hubRight + linkGap, cy}}})
	return links
}

// flowRowBounds returns the horizontal range of the loadpoint rows. They
// start under the home card. A block that reaches into the battery card
// passes it on its right side, so the two never overlap.
func flowRowBounds(home, battery *flowNode, rows []*flowNode, gap float64) (int, int) {
	x0 := home.rect.Min.X
	if battery == nil || x0 >= battery.rect.Max.X {
		return x0, home.rect.Max.X
	}
	for _, n := range rows {
		if n.rect.Overlaps(battery.rect) {
			x0 = battery.rect.Max.X + int(math.Round(gap))
			break
		}
	}
	return x0, home.rect.Max.X
}

// flowCanvas is the design canvas of the diagram: a full-width, half-height
// cell of the reference grid. Cards, gaps, padding, the hub, the arrows and
// the border scale from this canvas; the page's text scale caps the type.
var flowCanvas = design.Canvas{Width: 800, Height: 240}

// Lengths on the flow canvas, in pixels.
const (
	flowSideW  = 300.0
	flowCardH  = 110.0
	flowHubD   = 100.0
	flowRowH   = 30.0
	flowGap    = 7.5
	flowStroke = 2.0
	flowHead   = 7.8
	flowPad    = 11.0
	flowRadius = 10.0
	flowRing   = 3.0

	// flowBorder is the design thickness of a card frame. It stays at least
	// one pixel and gets visibly thicker on a large cell.
	flowBorder = 1.5
)

// Shares of the text sizes that place the two lines of a card. The label uses
// its line height, the value its line height and the gap between the lines.
const (
	flowLabelShare = 0.72
	flowValueShare = 1.07
	// flowLabelFloor is the smallest share of a card label before the short
	// form replaces it. A quarter of the role keeps "Battery 100 %" in the
	// e1001 card.
	flowLabelFloor = 0.75
	// flowLabelMin is the readability floor of a card label: the smallest
	// text that the renderer draws. It can end the shrink but does not follow
	// the layout.
	flowLabelMin = render.MinSize
)

// flowGeometry holds the scaled lengths of one diagram. The graphic scale
// sizes the boxes; the type scale caps the text separately.
type flowGeometry struct {
	sideW, midW, cardH, hubD, rowH float64
	gap, stroke, head, radius      float64
	ring                           float64
	pad, border                    int
}

// flowGeometryFor scales the design canvas of cell into its padded content
// area. The scale follows the cell, but the side cards clamp to the content
// so a small padded cell never pushes them into the hub.
func flowGeometryFor(cell, area image.Rectangle) flowGeometry {
	g := design.NewGraphic(cell, flowCanvas)
	W, H := float64(area.Dx()), float64(area.Dy())
	gap := math.Max(g.Px(flowGap), 1)
	cardH := math.Min(H*0.26, g.Px(flowCardH))
	hubD := math.Min(math.Min(H*0.24, W*0.10), g.Px(flowHubD))
	// Reserve one pixel after the two link gaps, so the horizontal links to
	// the hub keep a drawable length in a small padded cell.
	clamp := math.Floor((W-hubD)/2-2*gap) - 1
	sideW := math.Min(g.Px(flowSideW), math.Max(clamp, 0))
	return flowGeometry{
		sideW:  sideW,
		cardH:  cardH,
		midW:   math.Min(math.Max(W*0.24, cardH*2.5), sideW),
		hubD:   hubD,
		rowH:   math.Min(cardH*0.40, g.Px(flowRowH)),
		gap:    gap,
		stroke: math.Max(g.Px(flowStroke), 1),
		head:   math.Max(g.Px(flowHead), 2),
		radius: g.Px(flowRadius),
		ring:   math.Max(g.Px(flowRing), 1),
		pad:    max(int(math.Round(g.Px(flowPad))), 2),
		border: g.Border(flowBorder),
	}
}

// flowTextFloor is the inner height a card needs for its label and its value
// at the smallest drawn text.
const flowTextFloor = flowLabelMin * (flowLabelShare + flowValueShare)

// flowRowFloor is the smallest row box of a charger line: one text line at the
// readability floor with its line height.
const flowRowFloor = 8 // ceil(render.MinSize * 1.18)

// fits reports whether the diagram has room for its cards, the hub, one link
// gap at each end of a link, one card line at the readability floor and, with
// loadpoints, one row box per charger line. It is a structural floor in pixels:
// the graphic scale sizes the geometry, so the page's body text does not decide
// it. The side cards cannot fail here, because flowGeometryFor already clamps
// them to the content width.
func (g flowGeometry) fits(area image.Rectangle, rows int) bool {
	if g.cardH-2*float64(g.pad) < flowTextFloor {
		return false
	}
	if 2*g.cardH+g.hubD+4*g.gap > float64(area.Dy()) {
		return false
	}
	return rows == 0 || g.rowH >= flowRowFloor
}

// flowPlacement keeps the home card at the vertical centre. The loadpoint rows
// sit below it, and the whole group moves up only when the last row would
// cross the bottom padding.
func flowPlacement(b image.Rectangle, cy, cardH, rowH, gap float64, n int) (float64, []float64) {
	top := cy - cardH/2
	groupH := cardH + float64(n)*(rowH+gap)
	switch {
	case groupH > float64(b.Dy()):
		top = float64(b.Min.Y)
	case top+groupH > float64(b.Max.Y):
		top -= top + groupH - float64(b.Max.Y)
	}
	rows := make([]float64, n)
	for i := range rows {
		rows[i] = top + cardH + gap + float64(i)*(rowH+gap)
	}
	return top, rows
}

// flowArrow draws the link of one node. Every path runs from the node to the
// hub; negative power leaves the hub, so the arrowhead belongs at the node.
func (e *evcc) flowArrow(img *image.Paletted, path []fpt, net, stroke, head float64, idle bool) {
	if idle || len(path) < 2 {
		return
	}
	if net < 0 {
		r := make([]fpt, len(path))
		for i := range path {
			r[i] = path[len(path)-1-i]
		}
		path = r
	}
	// Drop repeated points: arrowPath takes the head from the last segment.
	clean := path[:0]
	for _, p := range path {
		if len(clean) == 0 || math.Hypot(clean[len(clean)-1].x-p.x, clean[len(clean)-1].y-p.y) > 0.5 {
			clean = append(clean, p)
		}
	}
	if len(clean) < 2 {
		return
	}
	arrowPath(img, clean, stroke, head)
}

// flowModel builds the nodes for the widget's period.
func (e *evcc) flowModel(w plugin.WidgetRequest) (*flowModel, error) {
	period := w.Arg().String("period", "now")
	if period == "now" {
		return e.flowNow(), nil
	}
	return e.flowPeriod(period)
}

// flowNow reads the current power from /api/state.
func (e *evcc) flowNow() *flowModel {
	s := e.cur
	grid := s.gridPower()
	gridLabel := e.t("Netz", "Grid")
	switch {
	case grid >= flowIdle:
		gridLabel = e.t("Netzbezug", "Grid import")
	case grid <= -flowIdle:
		gridLabel = e.t("Einspeisung", "Grid export")
	}
	lps := s.activeLoadpoints()
	if len(lps) > 3 {
		lps = lps[:3]
	}
	m := &flowModel{battery: -1, lps: len(lps)}
	m.pv = len(m.nodes)
	m.nodes = append(m.nodes, &flowNode{icon: "sun", label: "PV", short: "PV", value: e.power(s.PVPower), net: s.PVPower})
	m.grid = len(m.nodes)
	m.nodes = append(m.nodes, &flowNode{icon: "grid", label: gridLabel, short: e.t("Netz", "Grid"), value: e.power(grid), net: grid})
	if s.hasBattery() {
		m.battery = len(m.nodes)
		m.nodes = append(m.nodes, &flowNode{icon: "battery",
			label: e.t("Akku ", "Battery ") + e.num(s.Battery.SoC, 0) + " %",
			short: e.t("Akku", "Battery"),
			value: e.power(s.Battery.Power), net: s.Battery.Power,
			soc: s.Battery.SoC, hasSOC: true})
	}
	m.home = len(m.nodes)
	m.nodes = append(m.nodes, &flowNode{icon: "home", label: e.t("Haus", "Home"), short: e.t("Haus", "Home"), value: e.power(s.HomePower), net: -s.HomePower})
	for _, lp := range lps {
		n := &flowNode{icon: "car", label: lpName(lp), short: lpName(lp), value: e.power(lp.ChargePower), net: -lp.ChargePower}
		if lp.VehicleSoC > 0 {
			n.label += " " + e.num(lp.VehicleSoC, 0) + " %"
		}
		m.nodes = append(m.nodes, n)
	}
	for _, n := range m.nodes {
		n.idle = math.Abs(n.net) < flowIdle
	}
	return m
}

// flowPeriod sums the energy history of a period. It uses the same categories
// as the history widget and the same day buckets.
func (e *evcc) flowPeriod(period string) (*flowModel, error) {
	from, to, ok := e.periodRange(period)
	if !ok {
		return nil, fmt.Errorf("unknown period %q", period)
	}
	days, _, histErr := e.historyData()
	if days == nil {
		if histErr != nil {
			return nil, fmt.Errorf("evcc history: %w", histErr)
		}
		return nil, errors.New("evcc history is still loading")
	}
	row := historyRow{from: from, to: to}
	sum := func(key, metric string) float64 {
		list, ok := days[key]
		if !ok {
			return 0
		}
		return e.historySum(list, row, metric)
	}
	imported, exported := sum("grid", "energy"), sum("grid", "return")
	charged, discharged := sum("battery", "energy"), sum("battery", "return")
	pv, home := sum("pv", "energy"), sum("home", "energy")
	grid := imported - exported
	battery := discharged - charged

	s := e.cur
	var lps []*loadpoint
	for i := range s.Loadpoints {
		if i >= 3 {
			break
		}
		lp := &s.Loadpoints[i]
		if sum(loadpointKey(lp.Title), "energy") < flowIdleEnergy {
			continue
		}
		lps = append(lps, lp)
	}
	m := &flowModel{battery: -1, lps: len(lps), energy: true}
	gridLabel := e.t("Netz", "Grid")
	switch {
	case grid >= flowIdleEnergy:
		gridLabel = e.t("Netzbezug", "Grid import")
	case grid <= -flowIdleEnergy:
		gridLabel = e.t("Einspeisung", "Grid export")
	}
	m.pv = len(m.nodes)
	m.nodes = append(m.nodes, &flowNode{icon: "sun", label: "PV", short: "PV", value: e.kwhShort(pv), net: pv})
	m.grid = len(m.nodes)
	m.nodes = append(m.nodes, &flowNode{icon: "grid", label: gridLabel, short: e.t("Netz", "Grid"), value: e.kwhShort(math.Abs(grid)), net: grid})
	if s.hasBattery() {
		m.battery = len(m.nodes)
		m.nodes = append(m.nodes, &flowNode{icon: "battery", label: e.t("Akku", "Battery"), short: e.t("Akku", "Battery"),
			value: e.kwhShort(math.Abs(battery)), net: battery})
	}
	m.home = len(m.nodes)
	m.nodes = append(m.nodes, &flowNode{icon: "home", label: e.t("Haus", "Home"), short: e.t("Haus", "Home"), value: e.kwhShort(math.Abs(home)), net: -home})
	for _, lp := range lps {
		energy := sum(loadpointKey(lp.Title), "energy")
		m.nodes = append(m.nodes, &flowNode{icon: "car", label: lpName(lp), short: lpName(lp), value: e.kwhShort(math.Abs(energy)), net: -energy})
	}
	for _, n := range m.nodes {
		n.idle = math.Abs(n.net) < flowIdleEnergy
	}
	return m, nil
}

// kwhShort formats an energy of the flow. Above 10 kWh the decimal would only
// cost room in a small cell.
func (e *evcc) kwhShort(v float64) string {
	if math.Abs(v) >= 10 {
		return e.grouped(v) + " kWh"
	}
	return e.num(v, 1) + " kWh"
}

// flowInk returns the ink of a node. An idle node dims to dark gray on a panel
// with more than two gray levels; a 1-bit panel keeps it black.
func flowInk(img *image.Paletted, n *flowNode) color.Color {
	if n.idle && render.Levels(img.Palette) > 2 {
		return render.DarkGray
	}
	return color.Black
}

// flowCard draws one node as a rounded card with an icon, label and value.
// The label uses the Body role, the value the Title role; both shrink only
// when the card cannot hold them.
func (e *evcc) flowCard(img *image.Paletted, n *flowNode, s design.Scale, g flowGeometry) {
	r := n.rect
	if r.Empty() {
		return
	}
	ink := flowInk(img, n)
	pad := g.pad
	rad := math.Min(float64(r.Dy())*0.18, g.radius)
	fillRoundRect(img, r, rad, color.White)
	roundFrameInk(img, r, rad, g.border, ink)
	innerH := r.Dy() - 2*pad
	if innerH <= 0 {
		return
	}
	labelSz, valueSz := flowTextSizes(s, innerH)
	iw := float64(innerH) * 0.72
	if iw < 10 || float64(r.Dx()) < iw+3*float64(pad) {
		iw = 0
	}
	tx0 := r.Min.X + pad
	if iw > 0 {
		// The icon occupies a square that is centred on the card's vertical
		// axis, not a full-height box that leaves it at the top.
		iconY := float64(r.Min.Y+pad) + (float64(innerH)-iw)/2
		iconRect := rectAt(float64(r.Min.X+pad), iconY, iw, iw)
		if n.hasSOC && n.icon == "battery" {
			drawFlowBattery(img, iconRect, n.soc, ink)
		} else {
			drawFlowIcon(img, n.icon, iconRect, ink)
		}
		tx0 += int(iw) + pad/2
	}
	textW := r.Max.X - pad - tx0
	label, labelSz := flowCardLabel(n, labelSz, textW)
	tcx := tx0 + textW/2
	th := labelSz*flowLabelShare + valueSz*flowValueShare
	top := float64(r.Min.Y+r.Max.Y)/2 - th/2
	render.Text(img, label, tcx, int(math.Round(top+labelSz*flowLabelShare)), render.Style{Size: labelSz, Shrink: true}, textW, ink, render.Center)
	render.Text(img, n.value, tcx, int(math.Round(top+th)), render.Style{Size: valueSz, Bold: true, Shrink: true}, textW, ink, render.Center)
}

// flowCardLabel returns the label and its size for a card. A label shrinks by
// one pixel at a time, up to a quarter, before the short form drops its
// content, such as the battery's state of charge.
func flowCardLabel(n *flowNode, size float64, textW int) (string, float64) {
	label := n.label
	if n.short == "" {
		return label, size
	}
	floor := max(size*flowLabelFloor, flowLabelMin)
	for s := size; s >= floor; s-- {
		if render.Measure(label, s, false) <= textW {
			return label, s
		}
	}
	if render.Measure(n.short, size, false) <= textW {
		return n.short, size
	}
	return label, size
}

// flowTextSizes returns the label and value sizes of a card. The label uses
// the Body role and the value the Title role. Both shrink together, never
// below the smallest drawn text, until the two lines fit the inner height.
func flowTextSizes(s design.Scale, innerH int) (label, value float64) {
	if innerH <= 0 {
		return flowLabelMin, flowLabelMin
	}
	need := s.Body*flowLabelShare + s.Title*flowValueShare
	if need > float64(innerH) {
		s = s.Scaled(float64(innerH) / need)
	}
	return s.Body, s.Title
}

// flowTextRow draws one charger below the home.
func (e *evcc) flowTextRow(img *image.Paletted, n *flowNode, x0, x1 int, s design.Scale) {
	r := n.rect
	labelSz := math.Min(float64(r.Dy())*0.52, s.Body)
	valueSz := math.Min(float64(r.Dy())*0.62, s.Title)
	cy := float64(r.Min.Y+r.Max.Y) / 2
	valueW := min(render.Measure(n.value, valueSz, true), int(float64(x1-x0)*0.60))
	labelW := x1 - x0 - valueW - 6
	label := n.label
	if n.short != "" && render.Measure(label, labelSz, false) > labelW && render.Measure(n.short, labelSz, false) <= labelW {
		label = n.short
	}
	ink := flowInk(img, n)
	render.Text(img, label, x0, int(math.Round(cy+labelSz*0.36)), render.Style{Size: labelSz, Shrink: true}, labelW, ink, render.Left)
	render.Text(img, n.value, x1, int(math.Round(cy+valueSz*0.36)), render.Style{Size: valueSz, Bold: true, Shrink: true}, valueW, ink, render.Right)
}

// fpt is a point with sub-pixel precision.
type fpt struct{ x, y float64 }

func sub(a, b fpt) fpt { return fpt{a.x - b.x, a.y - b.y} }

func unit(p fpt) fpt {
	l := math.Hypot(p.x, p.y)
	if l == 0 {
		return fpt{}
	}
	return fpt{p.x / l, p.y / l}
}

// arrowPath draws a polyline of the given thickness with a filled head at its
// last point; every segment is a polygon symmetric around its centre line and
// the joints are filled, so the line has no gaps.
func arrowPath(img *image.Paletted, pts []fpt, thickness, head float64) {
	n := len(pts)
	last := sub(pts[n-1], pts[n-2])
	l := math.Hypot(last.x, last.y)
	if l < 1 {
		return
	}
	head = math.Min(head, l*0.6)
	u := unit(last)
	base := fpt{pts[n-1].x - u.x*head, pts[n-1].y - u.y*head}
	shaft := append(append([]fpt{}, pts[:n-1]...), fpt{base.x + u.x*0.5, base.y + u.y*0.5})
	t := thickness / 2
	for i := 0; i+1 < len(shaft); i++ {
		a, z := shaft[i], shaft[i+1]
		d := unit(sub(z, a))
		nx, ny := -d.y*t, d.x*t
		fillPolygon(img, color.Black, fpt{a.x + nx, a.y + ny}, fpt{z.x + nx, z.y + ny}, fpt{z.x - nx, z.y - ny}, fpt{a.x - nx, a.y - ny})
		if i > 0 {
			var joint []fpt
			for k := 0; k < 8; k++ {
				ang := float64(k) * math.Pi / 4
				joint = append(joint, fpt{a.x + t*math.Cos(ang), a.y + t*math.Sin(ang)})
			}
			fillPolygon(img, color.Black, joint...)
		}
	}
	half := math.Max(head*0.55, thickness*1.1)
	nx, ny := -u.y, u.x
	fillPolygon(img, color.Black, pts[n-1], fpt{base.x + nx*half, base.y + ny*half}, fpt{base.x - nx*half, base.y - ny*half})
}

// fillPolygon fills a convex polygon, sampling pixel centres.
func fillPolygon(img *image.Paletted, c color.Color, pts ...fpt) {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		minX, maxX = math.Min(minX, p.x), math.Max(maxX, p.x)
		minY, maxY = math.Min(minY, p.y), math.Max(maxY, p.y)
	}
	for y := int(math.Floor(minY)); y <= int(math.Ceil(maxY)); y++ {
		for x := int(math.Floor(minX)); x <= int(math.Ceil(maxX)); x++ {
			if !image.Pt(x, y).In(img.Rect) {
				continue
			}
			fx, fy := float64(x)+0.5, float64(y)+0.5
			pos, neg := false, false
			for i, p := range pts {
				q := pts[(i+1)%len(pts)]
				d := (q.x-p.x)*(fy-p.y) - (q.y-p.y)*(fx-p.x)
				pos = pos || d > 1e-9
				neg = neg || d < -1e-9
			}
			if !(pos && neg) {
				img.Set(x, y, c)
			}
		}
	}
}
