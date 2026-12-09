package design

import (
	"image"
	"image/color"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/maehld/paperboy/sdk/render"
)

const (
	// trendTitleShare caps the title row of a chart on a short cell. Without
	// it a Sticky cell keeps the full Detail size and the plot nearly
	// vanishes.
	trendTitleShare = 0.16
	// trendAxisShare caps the axis labels against the capped title, so the
	// bottom row keeps its share of the cell too.
	trendAxisShare = 0.7
	// trendAxisOverhang is the share of the axis size a top value label
	// reaches above the plot. The label sits 0.35 above its grid line and
	// its ascent reaches 0.95 above the baseline.
	trendAxisOverhang = 0.6
	// trendLabelShare is the smallest title column in body text heights. It
	// keeps the label readable beside a current value or a legend.
	trendLabelShare = 2.5
	// trendAxisGutterShare is the space between the value labels and the
	// plot, in body text heights.
	trendAxisGutterShare = 0.375
	// trendTickGapShare is the space below the plot for the time ticks,
	// relative to the axis size. trendTickGapMin keeps it visible.
	trendTickGapShare = 0.27
	trendTickGapMin   = 3
)

// SeriesStyle is how a trend series is drawn.
type SeriesStyle int

const (
	// Line connects the points with a line.
	Line SeriesStyle = iota
	// Area fills the columns below the line.
	Area
	// Step holds a value until the next point.
	Step
	// Bars draws one bar per point.
	Bars
)

// Point is one sample of a series. Fill overrides the fill of its bar.
type Point struct {
	At    time.Time
	Value float64
	Fill  string
}

// Range is a value range, for the trend axis or for a series with its own
// scale.
type Range struct {
	Min, Max float64
}

// Series is one data series of a trend.
type Series struct {
	Points []Point
	Style  SeriesStyle
	// Fill is shade (default), hatch, solid or none.
	Fill string
	// Scale maps the series onto its own range. Without it the series uses
	// the trend's axis range.
	Scale *Range
	// Halo draws a white edge around a line, so bars below it do not hide it.
	Halo  bool
	Width int
}

// Mark is a labelled point in a trend, such as the highest reading of a day.
// The plugin chooses the point and formats the label.
type Mark struct {
	At    time.Time
	Value float64
	// Scale maps the mark onto a series' own range. Without it the mark uses
	// the trend's axis range.
	Scale *Range
	Label string
}

// LegendItem is one entry of a trend legend.
type LegendItem struct {
	Label string
	Fill  string
}

// Trend is a chart of one or more series over time. Label, Current and Legend
// occupy the title row; the axis margins follow the type scale.
type Trend struct {
	From, To time.Time
	Series   []Series
	// Range fixes the value axis. Without it the axis follows the series
	// that has no Scale of its own.
	Range *Range
	// Axis draws the value labels and the bottom line.
	Axis bool
	// Grid draws a line at the minimum, the middle and the maximum.
	Grid bool
	// Ticks are the time marks of the bottom axis. Without them the chart
	// uses the start, the middle and the end.
	Ticks      []time.Time
	TickFormat func(time.Time) string
	Now        time.Time
	// Marks label single points, such as the extrema of a series. A mark
	// outside the trend span is not drawn.
	Marks   []Mark
	Label   string
	Current string
	Legend  []LegendItem
	Format  func(float64) string
	// BarGap is the space between two bars in pixels; default 1.
	BarGap int
}

// DrawTrend draws a trend into r and returns false when r is too small.
func DrawTrend(dst *image.Paletted, r image.Rectangle, t Trend, s Scale) bool {
	from, to := trendSpan(t)
	if from.IsZero() || to.IsZero() || !to.After(from) {
		return false
	}
	lo, hi, ok := trendRange(t)
	if !ok {
		return false
	}
	if t.Range != nil {
		lo, hi = t.Range.Min, t.Range.Max
	}
	if hi < lo {
		lo, hi = hi, lo
	}
	if hi == lo {
		pad := math.Abs(lo) * 0.05
		if pad == 0 {
			pad = 1
		}
		lo, hi = lo-pad, hi+pad
	}

	format := t.Format
	if format == nil {
		format = defaultFormat
	}
	yValues := []float64{lo, (lo + hi) / 2, hi}
	p, ok := planTrend(t, r, s, yValues, format)
	if !ok {
		return false
	}
	titleSize, axisSize := p.titleSize, p.axisSize
	plot := p.plot

	if p.title {
		if t.Label != "" {
			drawLine(dst, t.Label, image.Rect(r.Min.X, r.Min.Y, p.labelRight, r.Max.Y),
				r.Min.Y, titleSize, true, render.Black, render.Left)
		}
		if t.Current != "" {
			drawLine(dst, t.Current, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Max.Y),
				r.Min.Y, titleSize, true, render.Black, render.Right)
		}
		if p.legend {
			drawLegend(dst, r, t.Legend, titleSize, p.legendRight)
		}
	}

	xAt := func(at time.Time) int {
		f := float64(at.Sub(from)) / float64(to.Sub(from))
		return plot.Min.X + int(math.Round(f*float64(plot.Dx()-1)))
	}
	yAt := func(v float64, lo, hi float64) int {
		f := (v - lo) / (hi - lo)
		f = min(max(f, 0), 1)
		return plot.Max.Y - int(math.Round(f*float64(plot.Dy()-1)))
	}

	if t.Grid {
		for _, v := range yValues {
			render.HLine(dst, plot.Min.X, yAt(v, lo, hi), plot.Max.X, 1)
		}
	}
	if p.axis {
		render.HLine(dst, plot.Min.X, plot.Max.Y, plot.Max.X, 1)
		for _, v := range yValues {
			y := yAt(v, lo, hi)
			render.TextAt(dst, format(v), plot.Min.X-4, y+int(math.Round(axisSize*0.35)),
				axisSize, false, render.Black, render.Right)
		}
	}
	ticks := t.Ticks
	if len(ticks) == 0 && t.Axis {
		ticks = []time.Time{from, from.Add(to.Sub(from) / 2), to}
	}
	if !p.ticks {
		ticks = nil
	}
	tickFormat := t.TickFormat
	if tickFormat == nil {
		tickFormat = func(at time.Time) string { return at.Format("15:04") }
	}
	for i, at := range ticks {
		if at.Before(from) || at.After(to) {
			continue
		}
		x := xAt(at)
		render.VLine(dst, x, plot.Max.Y, plot.Max.Y+3, 1)
		align := render.Center
		switch i {
		case 0:
			align = render.Left
		case len(ticks) - 1:
			align = render.Right
		}
		render.TextAt(dst, tickFormat(at), x, r.Max.Y-2, axisSize, false, render.Black, align)
	}
	if !t.Now.IsZero() && !t.Now.Before(from) && !t.Now.After(to) {
		render.Segment(dst, xAt(t.Now), plot.Min.Y, xAt(t.Now), plot.Max.Y, 1, true)
	}
	for _, se := range t.Series {
		slo, shi := lo, hi
		if se.Scale != nil {
			slo, shi = se.Scale.Min, se.Scale.Max
		}
		if shi <= slo {
			continue
		}
		drawSeries(dst, plot, se, slo, shi, xAt, yAt, t.BarGap)
	}
	var used []image.Rectangle
	var ink *markInk
	if len(t.Marks) > 0 {
		ink = newMarkInk(dst, plot)
	}
	for _, m := range t.Marks {
		if m.At.IsZero() || m.At.Before(from) || m.At.After(to) {
			continue
		}
		mlo, mhi := lo, hi
		if m.Scale != nil {
			mlo, mhi = m.Scale.Min, m.Scale.Max
		}
		if mhi <= mlo {
			continue
		}
		at := image.Pt(xAt(m.At), yAt(m.Value, mlo, mhi))
		at, inPlot := clampMark(plot, at)
		if !inPlot {
			continue
		}
		box, free, ok := markPlacement(ink, plot, at, m.Label, axisSize, used)
		if ok {
			used = append(used, box)
		}
		// Another label must not cover this dot either.
		used = append(used, markDotRect(plot, at))
		drawMark(dst, plot, at, m.Label, axisSize, box, free, ok)
	}
	return true
}

// trendChrome names the optional parts of a trend that the layout may drop.
type trendChrome struct {
	title, legend, ticks, axis bool
}

// trendPlan is the resolved layout of a trend. The optional chrome drops in
// this order before the plot loses its room: the legend, the time ticks, the
// value labels, the title. The title and the top value label never overlap
// because the plot leaves the label's ascent above its top edge.
type trendPlan struct {
	titleSize, axisSize float64
	titleH              int
	overhang            int
	leftW               int
	bottom              int
	title               bool
	legend              bool
	ticks               bool
	axis                bool
	labelRight          int
	legendRight         int
	plot                image.Rectangle
}

// planTrend resolves the chrome and the plot of a trend. It returns false
// when not even the bare plot has room.
func planTrend(t Trend, r image.Rectangle, s Scale, yValues []float64, format func(float64) string) (trendPlan, bool) {
	titleSize, axisSize := trendSizes(s.Detail, s.Micro, r.Dy())
	canTitle := t.Label != "" || t.Current != "" || len(t.Legend) > 0
	ticks := len(t.Ticks) > 0 || t.Axis
	legend := len(t.Legend) > 0
	candidates := []trendChrome{
		{title: canTitle, legend: legend, ticks: ticks, axis: t.Axis},
		{title: canTitle, ticks: ticks, axis: t.Axis},
		{title: canTitle, axis: t.Axis},
		{title: canTitle},
		{},
	}
	for _, c := range candidates {
		p := trendPlan{titleSize: titleSize, axisSize: axisSize}
		if c.title {
			rightW := 0
			if t.Current != "" {
				rightW = render.Measure(t.Current, titleSize, true)
			}
			legendRight := r.Max.X
			if t.Current != "" {
				legendRight -= rightW + gap(titleSize)
			}
			labelLeft := 0
			if c.legend {
				w := measureLegend(t.Legend, titleSize, r.Dx())
				if w > 0 && legendRight-w >= r.Min.X {
					labelLeft = legendRight - w
					p.legend = true
					p.legendRight = legendRight
				}
			}
			p.title = t.Label != "" || t.Current != "" || p.legend
			p.labelRight = r.Max.X - rightW
			if labelLeft > 0 {
				p.labelRight = min(p.labelRight, labelLeft-gap(titleSize))
			}
			if t.Current != "" || p.legend {
				// The title needs room for the value or the legend.
				if p.labelRight < r.Min.X+trendLabelMin(s) {
					p.labelRight = r.Min.X + trendLabelMin(s)
				}
			}
			p.labelRight = min(p.labelRight, r.Max.X)
			if p.title {
				p.titleH = lineHeight(titleSize)
			}
		}
		if c.axis {
			for _, v := range yValues {
				p.leftW = max(p.leftW, render.Measure(format(v), axisSize, false))
			}
			p.leftW += trendAxisGutter(s)
			p.overhang = int(math.Ceil(axisSize * trendAxisOverhang))
		}
		p.axis = c.axis
		p.ticks = c.ticks
		switch {
		case c.ticks:
			p.bottom = lineHeight(axisSize) + trendTickGap(axisSize)
		case c.axis:
			// The bottom value label still needs its descent below the plot.
			p.bottom = p.overhang
		}
		top := r.Min.Y + p.overhang
		if p.titleH > 0 {
			top += p.titleH + 2
		}
		p.plot = image.Rect(r.Min.X+p.leftW, top, r.Max.X, r.Max.Y-p.bottom)
		if p.plot.Dx() >= 20 && p.plot.Dy() >= 20 {
			return p, true
		}
	}
	return trendPlan{}, false
}

// trendSizes caps the title row and the axis labels by the cell height. A
// short cell keeps enough room for the plot; a tall one keeps the type scale.
func trendSizes(title, axis float64, height int) (float64, float64) {
	capped := min(title, float64(height)*trendTitleShare)
	capped = max(capped, render.MinSize)
	if capped < title {
		axis = min(axis, capped*trendAxisShare)
	}
	return capped, max(axis, render.MinSize)
}

// trendLabelMin returns the smallest title column in pixels.
func trendLabelMin(s Scale) int {
	return int(math.Round(s.Body * trendLabelShare))
}

// trendAxisGutter returns the space between the value labels and the plot.
func trendAxisGutter(s Scale) int {
	return int(math.Round(s.Body * trendAxisGutterShare))
}

// trendTickGap returns the space below the plot for the time ticks. It never
// falls below a visible three pixels.
func trendTickGap(axisSize float64) int {
	return max(int(math.Round(axisSize*trendTickGapShare)), trendTickGapMin)
}

// Extrema returns the lowest and the highest point of a series. A series
// without points answers ok false.
func Extrema(points []Point) (low, high Point, ok bool) {
	if len(points) == 0 {
		return Point{}, Point{}, false
	}
	low, high = points[0], points[0]
	for _, p := range points[1:] {
		if p.Value < low.Value {
			low = p
		}
		if p.Value > high.Value {
			high = p
		}
	}
	return low, high, true
}

// ExtremaMarks returns the marks of the extrema of a series. Mode is "min",
// "max", "both" or anything else for no marks. Format labels one value.
func ExtremaMarks(mode string, points []Point, format func(float64) string) []Mark {
	low, high, ok := Extrema(points)
	if !ok {
		return nil
	}
	var out []Mark
	if mode == "min" || mode == "both" {
		out = append(out, Mark{At: low.At, Value: low.Value, Label: format(low.Value)})
	}
	if mode == "max" || mode == "both" {
		out = append(out, Mark{At: high.At, Value: high.Value, Label: format(high.Value)})
	}
	return out
}

// DrawMark draws a dot at at and, when it fits, the label beside it. The label
// goes to the nearest free place in the plot and a leader line joins it to the
// dot; the white box is a fallback when the series leave no place free. The
// dot always stays. DrawMark reports whether the dot was inside the plot.
func DrawMark(dst *image.Paletted, plot image.Rectangle, at image.Point, label string, size float64) bool {
	if plot.Empty() || at.X < plot.Min.X || at.X > plot.Max.X ||
		at.Y < plot.Min.Y || at.Y > plot.Max.Y {
		return false
	}
	at, ok := clampMark(plot, at)
	if !ok {
		return false
	}
	box, free, withLabel := markPlacement(newMarkInk(dst, plot), plot, at, label, size, nil)
	drawMark(dst, plot, at, label, size, box, free, withLabel)
	return true
}

// drawMark draws the leader line, the dot and, when withLabel is set, the
// label. A label that is not free gets a white box, so the series below does
// not hide it.
func drawMark(dst *image.Paletted, plot image.Rectangle, at image.Point, label string,
	size float64, box image.Rectangle, free, withLabel bool) {
	if withLabel {
		end := nearestPoint(box, at)
		render.Segment(dst, at.X, at.Y, end.X, end.Y, 1, false)
	}
	drawDot(dst, plot, at)
	if !withLabel {
		return
	}
	size = max(size, render.MinSize)
	if !free {
		render.FillColor(dst, box, render.White)
	}
	render.TextAt(dst, label, box.Min.X+box.Dx()/2, box.Min.Y+int(math.Round(size*0.8)),
		size, false, render.Black, render.Center)
}

// drawDot draws the dot of a mark with a white edge, so a line or a bar below
// does not hide it.
func drawDot(dst *image.Paletted, plot image.Rectangle, at image.Point) {
	dot := markDot(plot)
	render.FillColor(dst, image.Rect(at.X-dot-1, at.Y-dot-1, at.X+dot+2, at.Y+dot+2), render.White)
	render.FillColor(dst, image.Rect(at.X-dot, at.Y-dot, at.X+dot+1, at.Y+dot+1), render.Black)
}

// markPlacement finds the nearest free rectangle for a label. A rectangle is
// free when the drawn series leave it white. The search prefers the side away
// from the curve: above a point in the upper half, below one in the lower half.
// A free place on the other side beats a place on the series. Without a free
// place the nearest rectangle comes back with free false.
func markPlacement(ink *markInk, plot image.Rectangle, at image.Point, label string, size float64,
	used []image.Rectangle) (image.Rectangle, bool, bool) {
	if label == "" || plot.Empty() {
		return image.Rectangle{}, false, false
	}
	size = max(size, render.MinSize)
	pad := max(int(math.Round(size*0.15)), 1)
	w := render.Measure(label, size, false) + 2*pad
	h := int(math.Round(size*0.8)) + 2*pad
	if w > plot.Dx() || h > plot.Dy() {
		return image.Rectangle{}, false, false
	}
	stepX := max(int(math.Round(size)), 4)
	stepY := max(int(math.Round(size*0.5)), 3)
	dot := markDotRect(plot, at)
	above := at.Y < plot.Min.Y+plot.Dy()/2
	penalty := plot.Dx() + plot.Dy()
	var box image.Rectangle
	var free, found bool
	best := math.MaxInt
	for y := plot.Min.Y; y+h <= plot.Max.Y; y += stepY {
		for x := plot.Min.X; x+w <= plot.Max.X; x += stepX {
			b := image.Rect(x, y, x+w, y+h)
			if b.Overlaps(dot) || overlaps(b, used) {
				continue
			}
			ok := ink == nil || ink.count(b) == 0
			score := rectDistance(b, at)
			if (above && b.Max.Y > at.Y) || (!above && b.Min.Y < at.Y) {
				score += penalty
			}
			switch {
			case !found:
				free, box, best, found = ok, b, score, true
			case ok && !free:
				free, box, best = true, b, score
			case ok == free && score < best:
				box, best = b, score
			}
		}
	}
	return box, free, found
}

// nearestPoint returns the point of r that is closest to at.
func nearestPoint(r image.Rectangle, at image.Point) image.Point {
	return image.Pt(
		min(max(at.X, r.Min.X), r.Max.X-1),
		min(max(at.Y, r.Min.Y), r.Max.Y-1))
}

// rectDistance returns the distance from at to the nearest edge of r.
func rectDistance(r image.Rectangle, at image.Point) int {
	dx := max(r.Min.X-at.X, at.X-(r.Max.X-1), 0)
	dy := max(r.Min.Y-at.Y, at.Y-(r.Max.Y-1), 0)
	return dx + dy
}

// overlaps reports whether r overlaps any of the rectangles.
func overlaps(r image.Rectangle, list []image.Rectangle) bool {
	for _, o := range list {
		if r.Overlaps(o) {
			return true
		}
	}
	return false
}

// markDotRect is the area of a mark dot with its white edge.
func markDotRect(plot image.Rectangle, at image.Point) image.Rectangle {
	dot := markDot(plot)
	return image.Rect(at.X-dot-1, at.Y-dot-1, at.X+dot+2, at.Y+dot+2)
}

// markInk counts the pixels of the series in a rectangle, so a label can seek
// a free place. The zero value counts nothing.
type markInk struct {
	rect   image.Rectangle
	stride int
	sum    []int
}

// newMarkInk builds the prefix sum of the non-white pixels in r.
func newMarkInk(dst *image.Paletted, r image.Rectangle) *markInk {
	r = r.Intersect(dst.Rect)
	if r.Empty() {
		return nil
	}
	w, h := r.Dx()+1, r.Dy()+1
	m := &markInk{rect: r, stride: w, sum: make([]int, w*h)}
	white := len(dst.Palette) - 1
	for y := 0; y < h-1; y++ {
		row, at := 0, dst.PixOffset(r.Min.X, r.Min.Y+y)
		for x := 0; x < w-1; x++ {
			if int(dst.Pix[at+x]) != white {
				row++
			}
			m.sum[(y+1)*w+x+1] = m.sum[y*w+x+1] + row
		}
	}
	return m
}

// count returns the number of non-white pixels inside r.
func (m *markInk) count(r image.Rectangle) int {
	if m == nil {
		return 0
	}
	r = r.Intersect(m.rect)
	if r.Empty() {
		return 0
	}
	x0, y0 := r.Min.X-m.rect.Min.X, r.Min.Y-m.rect.Min.Y
	x1, y1 := r.Max.X-m.rect.Min.X, r.Max.Y-m.rect.Min.Y
	return m.sum[y1*m.stride+x1] - m.sum[y0*m.stride+x1] -
		m.sum[y1*m.stride+x0] + m.sum[y0*m.stride+x0]
}

// markDot is the radius of a mark dot.
func markDot(plot image.Rectangle) int {
	return max(plot.Dy()/80, 2)
}

// clampMark moves a point inside the plot so the dot does not cover the axis
// or the frame. It answers false when the plot is smaller than the dot.
func clampMark(plot image.Rectangle, at image.Point) (image.Point, bool) {
	dot := markDot(plot)
	if plot.Dx() <= 2*dot || plot.Dy() <= 2*dot {
		return at, false
	}
	at.X = min(max(at.X, plot.Min.X+dot), plot.Max.X-dot)
	at.Y = min(max(at.Y, plot.Min.Y+dot), plot.Max.Y-dot)
	return at, true
}

// trendSpan returns the time range of the trend.
func trendSpan(t Trend) (time.Time, time.Time) {
	from, to := t.From, t.To
	if !from.IsZero() && !to.IsZero() {
		return from, to
	}
	var lo, hi time.Time
	for _, se := range t.Series {
		for _, p := range se.Points {
			if p.At.IsZero() {
				continue
			}
			if lo.IsZero() || p.At.Before(lo) {
				lo = p.At
			}
			if hi.IsZero() || p.At.After(hi) {
				hi = p.At
			}
		}
	}
	if from.IsZero() {
		from = lo
	}
	if to.IsZero() {
		to = hi
	}
	return from, to
}

// trendRange returns the value range of the series that share the axis.
func trendRange(t Trend) (float64, float64, bool) {
	lo, hi := math.Inf(1), math.Inf(-1)
	found := false
	for _, se := range t.Series {
		if se.Scale != nil {
			continue
		}
		for _, p := range se.Points {
			lo, hi = min(lo, p.Value), max(hi, p.Value)
			found = true
		}
	}
	if !found {
		for _, se := range t.Series {
			if se.Scale != nil {
				return se.Scale.Min, se.Scale.Max, true
			}
		}
	}
	return lo, hi, found
}

// drawSeries draws one series.
func drawSeries(dst *image.Paletted, plot image.Rectangle, se Series, lo, hi float64,
	xAt func(time.Time) int, yAt func(float64, float64, float64) int, barGap int) {
	points := append([]Point(nil), se.Points...)
	sort.SliceStable(points, func(i, j int) bool { return points[i].At.Before(points[j].At) })
	if len(points) == 0 {
		return
	}
	width := se.Width
	if width < 1 {
		width = 2
	}
	switch se.Style {
	case Bars:
		if barGap < 0 {
			barGap = 0
		}
		if barGap == 0 {
			barGap = 1
		}
		for i, p := range points {
			x0 := xAt(p.At)
			x1 := x0 + max(plot.Dx()/max(len(points), 1), 2)
			if i+1 < len(points) {
				x1 = xAt(points[i+1].At)
			}
			w := max(x1-x0-barGap, 2)
			top := yAt(p.Value, lo, hi)
			fill := p.Fill
			if fill == "" {
				fill = se.Fill
			}
			if fill == "" {
				fill = "shade"
			}
			fillRect(dst, image.Rect(x0, top, x0+w, plot.Max.Y), fill)
		}
	case Area:
		for i := 0; i+1 < len(points); i++ {
			a, b := points[i], points[i+1]
			x0, x1 := xAt(a.At), xAt(b.At)
			if x1 <= x0 {
				continue
			}
			for x := max(x0, plot.Min.X); x < min(x1, plot.Max.X); x++ {
				f := float64(x-x0) / float64(x1-x0)
				v := a.Value + (b.Value-a.Value)*f
				top := yAt(v, lo, hi)
				fill := se.Fill
				if fill == "" {
					fill = "shade"
				}
				fillRect(dst, image.Rect(x, top, x+1, plot.Max.Y), fill)
			}
		}
	case Step:
		for i := 1; i < len(points); i++ {
			a, b := points[i-1], points[i]
			x0, x1 := xAt(a.At), xAt(b.At)
			y0, y1 := yAt(a.Value, lo, hi), yAt(b.Value, lo, hi)
			if se.Halo {
				colorSegment(dst, x0, y0, x1, y0, width+2, render.White)
				colorSegment(dst, x1, y0, x1, y1, width+2, render.White)
			}
			render.Segment(dst, x0, y0, x1, y0, width, false)
			render.Segment(dst, x1, y0, x1, y1, width, false)
		}
	default: // Line
		if len(points) == 1 {
			p := points[0]
			x, y := xAt(p.At), yAt(p.Value, lo, hi)
			fillRect(dst, image.Rect(x-width/2, y-width/2, x-width/2+width+1, y-width/2+width+1), "solid")
			return
		}
		if se.Halo {
			for i := 1; i < len(points); i++ {
				a, b := points[i-1], points[i]
				colorSegment(dst, xAt(a.At), yAt(a.Value, lo, hi), xAt(b.At), yAt(b.Value, lo, hi),
					width+2, render.White)
			}
		}
		for i := 1; i < len(points); i++ {
			a, b := points[i-1], points[i]
			render.Segment(dst, xAt(a.At), yAt(a.Value, lo, hi), xAt(b.At), yAt(b.Value, lo, hi),
				width, false)
		}
	}
}

// Sparkline draws a compact trend without axes or labels, for a tile or a
// hero.
func Sparkline(dst *image.Paletted, r image.Rectangle, values []float64, style SeriesStyle, fill string) bool {
	if len(values) == 0 || r.Empty() {
		return false
	}
	lo, hi := values[0], values[0]
	for _, v := range values {
		lo, hi = min(lo, v), max(hi, v)
	}
	if hi == lo {
		hi = lo + 1
	}
	yAt := func(v float64) int {
		f := (v - lo) / (hi - lo)
		return r.Max.Y - 1 - int(math.Round(f*float64(r.Dy()-1)))
	}
	if style == Bars {
		w := max(r.Dx()/len(values)-1, 1)
		for i, v := range values {
			x := r.Min.X + i*r.Dx()/len(values)
			if fill == "" {
				fill = "solid"
			}
			fillRect(dst, image.Rect(x, yAt(v), x+w, r.Max.Y), fill)
		}
		return true
	}
	xAt := func(i int) int {
		if len(values) == 1 {
			return r.Min.X + r.Dx()/2
		}
		return r.Min.X + i*(r.Dx()-1)/(len(values)-1)
	}
	if len(values) == 1 {
		// One reading is a valid sparkline. A dot at the center keeps the
		// promise that a true return left ink in the rectangle.
		x, y := xAt(0), yAt(values[0])
		dot := image.Rect(x-1, y-1, x+2, y+2).Intersect(r)
		if dot.Empty() || dot.Intersect(dst.Rect).Empty() {
			return false
		}
		fillRect(dst, dot, "solid")
		return true
	}
	for i := 1; i < len(values); i++ {
		render.Segment(dst, xAt(i-1), yAt(values[i-1]), xAt(i), yAt(values[i]), 2, false)
	}
	return true
}

// measureLegend returns the width of a legend or 0 when it does not fit.
func measureLegend(items []LegendItem, size float64, maxWidth int) int {
	square := int(math.Round(size * 1.1))
	gap := int(math.Round(size * 0.5))
	total := 0
	for _, it := range items {
		total += square + gap + render.Measure(it.Label, size, false) + gap
	}
	if total > maxWidth*3/5 {
		return 0
	}
	return total
}

// drawLegend draws a legend right-aligned at right and returns its left edge.
func drawLegend(dst *image.Paletted, r image.Rectangle, items []LegendItem, size float64, right int) int {
	width := measureLegend(items, size, r.Dx())
	if width == 0 {
		return 0
	}
	square := int(math.Round(size * 1.1))
	gap := int(math.Round(size * 0.5))
	x := right - width
	if x < r.Min.X {
		return 0
	}
	left := x
	top := r.Min.Y + max((lineHeight(size)-square)/2, 0)
	base := r.Min.Y + int(math.Round(size*0.95))
	for _, it := range items {
		fill := it.Fill
		if fill == "" {
			fill = "shade"
		}
		fillRect(dst, image.Rect(x, top, x+square, top+square), fill)
		x += square + gap
		w := render.Measure(it.Label, size, false)
		render.TextAt(dst, it.Label, x, base, size, false, render.Black, render.Left)
		x += w + gap
	}
	return left
}

// defaultFormat formats a value for an axis label.
func defaultFormat(v float64) string {
	if v == math.Trunc(v) {
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}

// colorSegment draws a line in one colour.
func colorSegment(dst *image.Paletted, x0, y0, x1, y1, thickness int, c color.Color) {
	if thickness < 1 {
		return
	}
	steps := max(absInt(x1-x0), absInt(y1-y0), 1)
	for i := 0; i <= steps; i++ {
		x := x0 + (x1-x0)*i/steps
		y := y0 + (y1-y0)*i/steps
		render.FillColor(dst, image.Rect(x, y, x+thickness, y+thickness), c)
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
