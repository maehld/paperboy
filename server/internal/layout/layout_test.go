package layout

import "testing"

func TestShelfEqualSquares(t *testing.T) {
	blocks := []Block{
		{Size: Size{3, 4}},
		{Size: Size{3, 4}},
		{Size: Size{3, 4}},
		{Size: Size{3, 4}},
	}
	got := Shelf(blocks, [2]int{80, 80})
	check(t, got, [2]int{80, 80})
	for i, p := range got {
		if p.Rect.W != 40 || p.Rect.H != 40 {
			t.Errorf("block %d: rect %+v, want 40x40", i, p.Rect)
		}
	}
}

func TestShelfWideRows(t *testing.T) {
	blocks := []Block{
		{Size: Size{6, 3}},
		{Size: Size{6, 2}},
		{Size: Size{6, 2}},
	}
	got := Shelf(blocks, [2]int{80, 80})
	check(t, got, [2]int{80, 80})
	for i, p := range got {
		if p.Rect.W != 80 {
			t.Errorf("block %d: width %d, want 80", i, p.Rect.W)
		}
	}
	if got[0].Rect.Y != 0 || got[1].Rect.Y <= got[0].Rect.Y || got[2].Rect.Y <= got[1].Rect.Y {
		t.Errorf("rows are not in order: %+v", got)
	}
}

func TestTreemapTallAndTwo(t *testing.T) {
	blocks := []Block{
		{Size: Size{3, 8}, Shape: Tall},
		{Size: Size{3, 4}, Shape: Square},
		{Size: Size{3, 4}, Shape: Square},
	}
	got := Treemap(blocks, [2]int{80, 80})
	check(t, got, [2]int{80, 80})
	if got[0].Rect != (Rect{X: 0, Y: 0, W: 40, H: 80}) {
		t.Errorf("tall block: %+v, want 0,0 40x80", got[0].Rect)
	}
	if got[1].Rect != (Rect{X: 40, Y: 0, W: 40, H: 40}) {
		t.Errorf("first square: %+v, want 40,0 40x40", got[1].Rect)
	}
	if got[2].Rect != (Rect{X: 40, Y: 40, W: 40, H: 40}) {
		t.Errorf("second square: %+v, want 40,40 40x40", got[2].Rect)
	}
}

func TestTreemapWideRows(t *testing.T) {
	blocks := []Block{
		{Size: Size{6, 3}, Shape: Wide},
		{Size: Size{6, 2}, Shape: Wide},
		{Size: Size{6, 2}, Shape: Wide},
	}
	got := Treemap(blocks, [2]int{80, 80})
	check(t, got, [2]int{80, 80})
	for i, p := range got {
		if p.Rect.W != 80 {
			t.Errorf("block %d: width %d, want 80", i, p.Rect.W)
		}
	}
	if got[0].Rect.Y != 0 || got[1].Rect.Y <= got[0].Rect.Y || got[2].Rect.Y <= got[1].Rect.Y {
		t.Errorf("rows are not in order: %+v", got)
	}
}

func TestTreemapMixedHasNoGaps(t *testing.T) {
	blocks := []Block{
		{Size: Size{3, 4}, Shape: Square},
		{Size: Size{6, 2}, Shape: Wide},
		{Size: Size{3, 4}, Shape: Tall},
		{Size: Size{2, 2}, Shape: Square},
		{Size: Size{3, 4}, Shape: Square},
	}
	for _, grid := range [][2]int{{80, 80}, {60, 50}, {40, 20}} {
		check(t, Treemap(blocks, grid), grid)
	}
}

func TestShelfOneBlock(t *testing.T) {
	got := Shelf([]Block{{Size: Size{3, 4}}}, [2]int{80, 80})
	check(t, got, [2]int{80, 80})
	if got[0].Rect != (Rect{X: 0, Y: 0, W: 80, H: 80}) {
		t.Errorf("rect %+v, want the whole page", got[0].Rect)
	}
}

func check(t *testing.T, placed []Placed, grid [2]int) {
	t.Helper()
	seen := make([][]bool, grid[1])
	for y := range seen {
		seen[y] = make([]bool, grid[0])
	}
	for _, p := range placed {
		r := p.Rect
		if r.X < 0 || r.Y < 0 || r.W < 1 || r.H < 1 || r.X+r.W > grid[0] || r.Y+r.H > grid[1] {
			t.Fatalf("rect %+v outside %v", r, grid)
		}
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				if seen[y][x] {
					t.Fatalf("overlap at %d,%d: %+v", x, y, placed)
				}
				seen[y][x] = true
			}
		}
	}
	for y := range seen {
		for x := range seen[y] {
			if !seen[y][x] {
				t.Fatalf("gap at %d,%d: %+v", x, y, placed)
			}
		}
	}
}
