package design

import (
	"image"
	"image/color"
	"math"

	"github.com/maehld/paperboy/sdk/render"
)

// RuleMode selects where a list draws its dividers.
type RuleMode int

const (
	// RuleBetween draws a divider above every row but the first.
	RuleBetween RuleMode = iota
	// RuleHeadings draws a divider above every group heading but the first.
	RuleHeadings
	// RuleNone draws no divider.
	RuleNone
)

// Row is one line of a list. The plugin owns the text, the data and the
// language; the component owns the hierarchy, the columns, the truncation and
// the dividers.
//
// The primary line uses the display type's row role. A group heading uses
// Detail, capped at the row role, and the meta lines use Tiny. A lead column
// and up to two right columns frame the primary line. The detail of the
// primary line and the note drop before the title is shortened.
type Row struct {
	Heading     bool   // a group heading: Detail, bold, with an optional note
	Lead        string // a left column: a time, a line or a number
	Title       string // the primary line
	Detail      string // appended after the title, e.g. a location or an age
	Meta        string // the muted second line, e.g. an age and a source
	Sub         string // the muted third line, e.g. a summary
	Note        string // after the title, e.g. "+3 more"; the count is the plugin's
	Right       string // a right column, e.g. the time of a departure
	RightDetail string // a right column at Tiny, e.g. the delay of a departure
	TitleBold   bool   // the primary line is bold
	LeadBold    bool   // the lead column is bold
	LeadBadge   bool   // the lead column draws as the shared badge
	RightBold   bool   // the right column is bold
	Alarm       bool   // the right detail is bold, e.g. a failure
	Muted       bool   // the secondary ink; a one-bit panel strikes the title
	Strike      bool   // strike the title through on every panel
}

// RowOptions configures one list. Header draws a header at Detail with a rule.
// Role is the row role; zero uses the body role. Limit caps the entries; zero
// shows all that fit. The list lays out the entries it shows, so a hidden row
// does not force a size and the limit adds no row count. Mode selects where the
// dividers sit. Rule is the width of a divider; zero uses one pixel, and
// RuleNone removes the dividers.
type RowOptions struct {
	Header string
	Rule   int
	Role   float64
	Limit  int
	Mode   RuleMode
	// Fixed keeps the row role and shortens a long title. A list that drops
	// optional content first sets it; a list that shrinks the title leaves it
	// false. A cell below one row is too small.
	Fixed bool
}

// RowStyle is the resolved presentation of one list. A plugin that owns the
// layout of its rows, such as a day group, builds it with MeasureRows and draws
// each row with DrawRow. Do not build a literal: MeasureRows sets the gap and
// the columns.
type RowStyle struct {
	Role        float64 // the primary line and the columns
	Detail      float64 // a group heading
	Meta        float64 // the muted second and third line
	Rule        int
	Lead        int // the lead column
	Right       int // the right column
	RightDetail int // the right detail column
	MetaLines   int // 0, 1 or 2
	gap         int
}

// Rows draws a list into r. It draws the header, fits as many rows as the cell
// holds at the natural pitch and returns that count; the plugin reports the
// rest as "+N more". It returns zero when not even one row fits.
func Rows(dst *image.Paletted, r image.Rectangle, rows []Row, s Scale, o RowOptions) int {
	if r.Empty() || len(rows) == 0 {
		return 0
	}
	if o.Limit > 0 && len(rows) > o.Limit {
		rows = rows[:o.Limit]
	}
	top := RowHeader(dst, r, o.Header, s, o.Rule)
	area := image.Rect(r.Min.X, top, r.Max.X, r.Max.Y)
	if area.Empty() {
		return 0
	}
	// Choose the longest prefix that fits. A row below the fold must not
	// shrink the visible rows, and a row with a meta line may reduce the
	// count. Measure each prefix from the smallest possible count down, so the
	// style follows the rows that are drawn. The smallest role bounds the
	// prefixes that can fit.
	n := len(rows)
	if maxRows := area.Dy() / max(RowPitch(s.Tiny, max(o.Rule, 1)), 1); maxRows < n {
		n = maxRows
	}
	var st RowStyle
	for ; n >= 1; n-- {
		candidate, ok := MeasureRows(area, rows[:n], s, o)
		if ok && n <= area.Dy()/candidate.pitch() {
			st = candidate
			break
		}
	}
	if n == 0 {
		return 0
	}
	rowH, blockTop := placeRows(area.Dy(), n, st)
	for i := range n {
		box := image.Rect(area.Min.X, area.Min.Y+blockTop+i*rowH, area.Max.X, area.Min.Y+blockTop+(i+1)*rowH)
		divider := (o.Mode == RuleBetween && i > 0) || (o.Mode == RuleHeadings && i > 0 && rows[i].Heading)
		DrawRow(dst, box, rows[i], st, divider)
	}
	return n
}

// RowHeader draws a list header at Detail with a rule and returns the top of
// the first row. An empty header returns r.Min.Y and draws nothing.
func RowHeader(dst *image.Paletted, r image.Rectangle, header string, s Scale, rule int) int {
	if header == "" {
		return r.Min.Y
	}
	rule = max(rule, 1)
	size := s.Detail
	render.Text(dst, render.Ellipsize(header, size, true, r.Dx()), r.Min.X, r.Min.Y+int(size),
		render.Style{Size: size, Bold: true, Shrink: true}, r.Dx(), color.Black, render.Left)
	top := r.Min.Y + int(size*1.6)
	render.HLine(dst, r.Min.X, top, r.Max.X, rule)
	return top + rule + int(s.Body*0.2)
}

// MeasureRows resolves the row style for the rows in r. It shrinks the row
// role until the widest title fits, unless Fixed is set. It drops the meta
// lines; when one row still does not fit at the role, it returns false.
func MeasureRows(r image.Rectangle, rows []Row, s Scale, o RowOptions) (RowStyle, bool) {
	if r.Empty() || len(rows) == 0 {
		return RowStyle{}, false
	}
	rule := max(o.Rule, 1)
	role := o.Role
	if role <= 0 {
		role = s.Body
	}
	st := newRowStyle(r, rows, s, role, rule, !o.Fixed)
	for st.MetaLines > 0 && st.pitch() > r.Dy() {
		st.MetaLines--
	}
	if st.pitch() > r.Dy() {
		return RowStyle{}, false
	}
	return st, true
}

// DrawRow draws one row into box with the resolved style. divider draws a rule
// at the top of the box. It reports whether it drew; an empty box draws
// nothing.
func DrawRow(dst *image.Paletted, box image.Rectangle, row Row, st RowStyle, divider bool) bool {
	if box.Empty() {
		return false
	}
	if divider {
		render.HLine(dst, box.Min.X, box.Min.Y, box.Max.X, max(st.Rule, 1))
	}
	if row.Heading {
		drawRowHeading(dst, box, row, st)
		return true
	}
	levels := render.Levels(dst.Palette)
	var ink color.Color = color.Black
	if row.Muted && levels >= 4 {
		ink = Muted(dst)
	}
	strike := row.Strike || (row.Muted && levels < 4)

	titleH := int(st.Role * 0.95)
	metaStep := rowMetaStep(st.Meta)
	metaLines := st.MetaLines
	room := box.Dy() - titleH - rowMetaAir(st.Role)
	if metaStep > 0 && room >= metaStep {
		metaLines = min(metaLines, room/metaStep)
	} else {
		metaLines = 0
	}
	contentH := titleH + metaLines*metaStep
	if metaLines > 0 {
		contentH += rowMetaAir(st.Role)
	}
	top := box.Min.Y + max((box.Dy()-contentH)/2, 0)
	baseline := top + titleH

	if row.Lead != "" && st.Lead > 0 {
		if row.LeadBadge {
			drawBadgeAt(dst, image.Rect(box.Min.X, top, box.Min.X+st.Lead, top+lineHeight(st.Role)),
				row.Lead, st.Role)
		} else {
			render.Text(dst, row.Lead, box.Min.X, baseline,
				render.Style{Size: st.Role, Bold: row.LeadBold, Shrink: true}, st.Lead, ink, render.Left)
		}
	}
	if row.RightDetail != "" && st.RightDetail > 0 {
		x := box.Max.X
		if st.Right > 0 {
			x -= st.Right + st.gap
		}
		size := min(st.Meta, st.Role)
		render.Text(dst, row.RightDetail, x, baseline,
			render.Style{Size: size, Bold: row.Alarm, Shrink: true}, st.RightDetail, ink, render.Right)
	}
	if row.Right != "" && st.Right > 0 {
		render.Text(dst, row.Right, box.Max.X, baseline,
			render.Style{Size: st.Role, Bold: row.RightBold, Shrink: true}, st.Right, ink, render.Right)
	}

	textX := box.Min.X + st.titleOffset()
	rightEdge := box.Max.X - st.rightOffset()
	width := max(rightEdge-textX, 0)
	text, _ := primary(row, st, width)
	render.TextAt(dst, text, textX, baseline, st.Role, row.TitleBold, ink, render.Left)

	if row.Note != "" {
		noteSize := min(st.Meta, st.Role)
		x := textX + render.Measure(text, st.Role, row.TitleBold) + st.gap
		if st.noteFits(row.Note, x, rightEdge) {
			render.TextAt(dst, "· "+row.Note, x, baseline, noteSize, false, ink, render.Left)
		}
	}

	lines := [2]string{row.Meta, row.Sub}
	for i := 0; i < metaLines && i < len(lines); i++ {
		if lines[i] == "" {
			continue
		}
		y := baseline + (i+1)*metaStep
		render.Text(dst, render.Ellipsize(lines[i], st.Meta, false, box.Max.X-textX), textX, y,
			render.Style{Size: st.Meta}, box.Max.X-textX, Muted(dst), render.Left)
	}

	if strike {
		strikeTitle(dst, textX, baseline, text, st.Role, row.TitleBold, width)
	}
	return true
}

// primary returns the primary text for a row whose column is width pixels: the
// title with its detail when both fit, else the title. It reports whether the
// title had to be shortened.
func primary(row Row, st RowStyle, width int) (text string, cut bool) {
	text = row.Title
	if row.Detail != "" {
		full := row.Title + " · " + row.Detail
		if render.Measure(full, st.Role, row.TitleBold) <= width {
			text = full
		}
	}
	cut = render.Measure(text, st.Role, row.TitleBold) > width
	return render.Ellipsize(text, st.Role, row.TitleBold, width), cut
}

// drawRowHeading draws a group heading at Detail, centered in its row. The note
// follows the heading in the secondary ink.
func drawRowHeading(dst *image.Paletted, box image.Rectangle, row Row, st RowStyle) {
	size := min(st.Detail, st.Role)
	titleH := int(size * 0.95)
	baseline := box.Min.Y + max((box.Dy()-titleH)/2, 0) + titleH
	levels := render.Levels(dst.Palette)
	var ink color.Color = color.Black
	if row.Muted && levels >= 4 {
		ink = Muted(dst)
	}
	title := render.Ellipsize(row.Title, size, true, box.Dx())
	render.TextAt(dst, title, box.Min.X, baseline, size, true, ink, render.Left)
	if row.Strike || (row.Muted && levels < 4) {
		strikeTitle(dst, box.Min.X, baseline, title, size, true, box.Dx())
	}
	if row.Note == "" {
		return
	}
	noteSize := min(st.Meta, size)
	note := "· " + row.Note
	x := box.Min.X + render.Measure(title, size, true) + max(int(size*0.6), 2)
	if render.Measure(note, noteSize, false) <= box.Max.X-x {
		render.TextAt(dst, note, x, baseline, noteSize, false, Muted(dst), render.Left)
	}
}

// newRowStyle resolves the role, the columns and the meta lines of a list.
// Unless shrink is false, it shrinks the role until the widest title fits the
// primary column, down to Micro.
func newRowStyle(r image.Rectangle, rows []Row, s Scale, role float64, rule int, shrink bool) RowStyle {
	st := RowStyle{
		Role:      role,
		Detail:    min(s.Detail, role),
		Meta:      s.Tiny,
		Rule:      rule,
		MetaLines: rowMetaLines(rows),
		gap:       max(int(role*0.5), 2),
	}
	if !shrink {
		st.Lead, st.Right, st.RightDetail = rowColumns(rows, r.Dx(), st)
		return st
	}
	for {
		st.Lead, st.Right, st.RightDetail = rowColumns(rows, r.Dx(), st)
		if rowTitlesFit(rows, r.Dx(), st) || st.Role <= s.Micro {
			return st
		}
		st.Role = max(st.Role-1, s.Micro)
		st.gap = max(int(st.Role*0.5), 2)
	}
}

// rowMetaLines is the number of meta lines the rows use.
func rowMetaLines(rows []Row) int {
	meta, sub := false, false
	for _, row := range rows {
		meta = meta || row.Meta != ""
		sub = sub || row.Sub != ""
	}
	switch {
	case sub:
		return 2
	case meta:
		return 1
	}
	return 0
}

// rowColumns measures the lead and right columns of the list. Each column is
// capped so that the primary line keeps the rest.
func rowColumns(rows []Row, width int, st RowStyle) (lead, right, rightDetail int) {
	for _, row := range rows {
		if row.Heading {
			continue
		}
		if row.LeadBadge {
			w, _ := badgeBoxAt(row.Lead, st.Role)
			lead = max(lead, w)
		} else {
			lead = max(lead, render.Measure(row.Lead, st.Role, row.LeadBold))
		}
		right = max(right, render.Measure(row.Right, st.Role, row.RightBold))
		rightDetail = max(rightDetail, render.Measure(row.RightDetail, min(st.Meta, st.Role), row.Alarm))
	}
	gaps := 0
	for _, w := range [3]int{lead, right, rightDetail} {
		if w > 0 {
			gaps++
		}
	}
	// The primary line keeps three row heights. While the measured columns
	// fit, they keep their width; otherwise the right detail drops first and
	// the lead and the right column share the rest.
	minTitle := min(width, max(int(st.Role*3), 1))
	room := max(width-gaps*st.gap-minTitle, 0)
	if lead+right+rightDetail > room {
		rightDetail = max(room-lead-right, 0)
		if lead+right > room {
			lead = min(lead, room/2)
			right = min(right, room-lead)
		}
	}
	return lead, right, rightDetail
}

// rowTitlesFit reports whether every title fits the primary column.
func rowTitlesFit(rows []Row, width int, st RowStyle) bool {
	room := st.TitleWidth(width)
	for _, row := range rows {
		if row.Heading || row.Title == "" {
			continue
		}
		if render.Measure(row.Title, st.Role, row.TitleBold) > room {
			return false
		}
	}
	return true
}

// strikeTitle draws a line through the lower-case letters of a title.
func strikeTitle(dst *image.Paletted, x, baseline int, text string, size float64, bold bool, width int) {
	if text == "" {
		return
	}
	y := baseline - int(math.Round(size*0.28))
	w := min(render.Measure(text, size, bold), width)
	render.HLine(dst, x, y, x+w+2, max(1, int(math.Round(size/16))))
}

// titleOffset is the left inset of the primary line.
func (st RowStyle) titleOffset() int {
	if st.Lead > 0 {
		return st.Lead + st.gap
	}
	return 0
}

// rightOffset is the room that the right columns take.
func (st RowStyle) rightOffset() int {
	w := 0
	if st.RightDetail > 0 {
		w += st.RightDetail + st.gap
	}
	if st.Right > 0 {
		w += st.Right + st.gap
	}
	return w
}

// noteFits reports whether the note fits after the primary line that ends at x.
func (st RowStyle) noteFits(note string, x, rightEdge int) bool {
	return render.Measure("· "+note, min(st.Meta, st.Role), false) <= rightEdge-x
}

// TitleWidth returns the room for the primary line in a row of width pixels.
func (st RowStyle) TitleWidth(width int) int {
	return max(width-st.titleOffset()-st.rightOffset(), 0)
}

// Pitch is the natural height of one row: the primary line, the meta lines
// with their air and a divider. A plugin that owns its layout gives every row
// box at least this height.
func (st RowStyle) Pitch() int { return st.pitch() }

// pitch is the natural height of one row.
func (st RowStyle) pitch() int {
	return rowPitch(st.Role, st.Meta, st.Rule, st.MetaLines)
}

// placeRows distributes n rows over height and centers a short block. A row
// keeps its natural pitch; more height adds rows.
func placeRows(height, n int, st RowStyle) (rowH, top int) {
	rowH = max(min(height/n, st.pitch()), 1)
	top = max((height-n*rowH)/2, 0)
	return rowH, top
}
