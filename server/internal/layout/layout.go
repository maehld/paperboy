// Package layout packs image-page blocks into rectangles for the layout
// spike (issue #592). It is not wired into the server.
//
// A block carries a preferred size from the widget's reference span and a
// weight. Shelf builds rows; Treemap splits the page recursively. Both fill
// the available grid without gaps and never overlap.
package layout

import "math"

// Shape is the aspect a block prefers. It guides the treemap split and the
// size choice in the calling tool.
type Shape int

const (
	Square Shape = iota
	Wide
	Tall
)

// Size is a reference span: columns of six and rows of eight.
type Size struct {
	Columns int
	Rows    int
}

// Block is one widget on the page.
type Block struct {
	Widget   string
	Args     map[string]any
	Size     Size
	Weight   float64 // relative area; zero uses the preferred area
	Shape    Shape
	Optional bool
}

// Rect is a rectangle in grid cells.
type Rect struct {
	X int
	Y int
	W int
	H int
}

// Area returns the number of grid cells in r.
func (r Rect) Area() int { return max(r.W, 0) * max(r.H, 0) }

// Placed is a block and the rectangle the packer gave it.
type Placed struct {
	Block Block
	Rect  Rect
}

// want returns the preferred width and height as a fraction of the page.
func (b Block) want() (float64, float64) {
	cols, rows := b.Size.Columns, b.Size.Rows
	if cols <= 0 {
		cols = 3
	}
	if rows <= 0 {
		rows = 4
	}
	return min(float64(cols)/6, 1), min(float64(rows)/8, 1)
}

// weight returns the relative area of the block.
func (b Block) weight() float64 {
	if b.Weight > 0 {
		return b.Weight
	}
	w, h := b.want()
	return w * h
}

// Shelf lays the blocks in rows in page order. Every row is as tall as its
// tallest block, and the rows share the page height in proportion to their
// preferred heights. Within a row the blocks share the width in proportion to
// their preferred widths.
func Shelf(blocks []Block, grid [2]int) []Placed {
	w, h := grid[0], grid[1]
	if w < 1 || h < 1 || len(blocks) == 0 {
		return nil
	}
	type row struct {
		items  []int
		width  float64
		height float64
	}
	var rows []row
	var cur row
	closeRow := func() {
		if len(cur.items) == 0 {
			return
		}
		if cur.height <= 0 {
			cur.height = 1 / float64(len(blocks))
		}
		rows = append(rows, cur)
		cur = row{}
	}
	for i, b := range blocks {
		bw, bh := b.want()
		if len(cur.items) > 0 && cur.width+bw > 1.0001 {
			closeRow()
		}
		cur.items = append(cur.items, i)
		cur.width += bw
		if bh > cur.height {
			cur.height = bh
		}
		if cur.width >= 0.9999 {
			closeRow()
		}
	}
	closeRow()

	totalHeight := 0.0
	for _, r := range rows {
		totalHeight += r.height
	}
	out := make([]Placed, len(blocks))
	y := 0.0
	for ri, r := range rows {
		rowHeight := r.height / totalHeight
		y0 := int(math.Round(y * float64(h)))
		y += rowHeight
		y1 := int(math.Round(y * float64(h)))
		if ri == len(rows)-1 {
			y1 = h
		}
		if y1 <= y0 {
			y1 = y0 + 1
		}
		x := 0.0
		for j, idx := range r.items {
			bw, _ := blocks[idx].want()
			x0 := int(math.Round(x / r.width * float64(w)))
			x += bw
			x1 := int(math.Round(x / r.width * float64(w)))
			if j == len(r.items)-1 {
				x1 = w
			}
			if x1 <= x0 {
				x1 = x0 + 1
			}
			out[idx] = Placed{Block: blocks[idx], Rect: Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}}
		}
	}
	return out
}

// Treemap splits the page recursively. The blocks keep their page order; each
// split takes the contiguous group whose weight is closest to half. The
// dominant block's shape chooses the split direction, so a tall block gets a
// column and a wide block a band.
func Treemap(blocks []Block, grid [2]int) []Placed {
	w, h := grid[0], grid[1]
	if w < 1 || h < 1 || len(blocks) == 0 {
		return nil
	}
	ids := make([]int, len(blocks))
	for i := range ids {
		ids[i] = i
	}
	out := make([]Placed, len(blocks))
	var split func([]int, Rect)
	split = func(group []int, r Rect) {
		if len(group) == 1 {
			out[group[0]] = Placed{Block: blocks[group[0]], Rect: r}
			return
		}
		total := 0.0
		for _, i := range group {
			total += blocks[i].weight()
		}
		best, bestDiff, cum := 1, math.MaxFloat64, 0.0
		for k := 0; k < len(group)-1; k++ {
			cum += blocks[group[k]].weight()
			if diff := math.Abs(cum - total/2); diff < bestDiff {
				best, bestDiff = k+1, diff
			}
		}
		left, right := group[:best], group[best:]
		leftWeight := 0.0
		for _, i := range left {
			leftWeight += blocks[i].weight()
		}
		frac := leftWeight / total
		if dominantShape(blocks, group) == Wide || (dominantShape(blocks, group) == Square && r.W < r.H) {
			cut := r.Y + int(math.Round(frac*float64(r.H)))
			cut = clamp(cut, r.Y+1, r.Y+r.H-1)
			split(left, Rect{X: r.X, Y: r.Y, W: r.W, H: cut - r.Y})
			split(right, Rect{X: r.X, Y: cut, W: r.W, H: r.Y + r.H - cut})
			return
		}
		cut := r.X + int(math.Round(frac*float64(r.W)))
		cut = clamp(cut, r.X+1, r.X+r.W-1)
		split(left, Rect{X: r.X, Y: r.Y, W: cut - r.X, H: r.H})
		split(right, Rect{X: cut, Y: r.Y, W: r.X + r.W - cut, H: r.H})
	}
	split(ids, Rect{W: w, H: h})
	return out
}

// dominantShape returns the shape of the heaviest block in the group.
func dominantShape(blocks []Block, group []int) Shape {
	best := group[0]
	for _, i := range group[1:] {
		if blocks[i].weight() > blocks[best].weight() {
			best = i
		}
	}
	return blocks[best].Shape
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
