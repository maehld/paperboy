package main

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// countInk counts the pixels that are not white.
func countInk(img *image.Paletted) int {
	n := 0
	for _, p := range img.Pix {
		if int(p) != len(img.Palette)-1 {
			n++
		}
	}
	return n
}

// TestFlowHomeKeepsItsCentre checks the placement: the home card stays in the
// middle with one or three loadpoints, and moves up only when a row would
// cross the bottom padding.
func TestFlowHomeKeepsItsCentre(t *testing.T) {
	const (
		cy    = 240.0
		cardH = 100.0
		rowH  = 20.0
		gap   = 10.0
	)
	b := image.Rect(0, 0, 800, 480)
	one, rowsOne := flowPlacement(b, cy, cardH, rowH, gap, 1)
	three, rowsThree := flowPlacement(b, cy, cardH, rowH, gap, 3)
	if one != three || one != cy-cardH/2 {
		t.Errorf("home y = %v with one and %v with three, want %v", one, three, cy-cardH/2)
	}
	if len(rowsOne) != 1 || len(rowsThree) != 3 {
		t.Fatalf("rows = %d and %d, want 1 and 3", len(rowsOne), len(rowsThree))
	}
	if rowsThree[0] != one+cardH+gap {
		t.Errorf("first row y = %v, want %v", rowsThree[0], one+cardH+gap)
	}

	low := image.Rect(0, 0, 800, 260)
	top, rows := flowPlacement(low, 130, cardH, rowH, gap, 3)
	if last := rows[len(rows)-1] + rowH; last > float64(low.Max.Y) {
		t.Errorf("the last row ends at %v, below %v", last, low.Max.Y)
	}
	if top >= 130-cardH/2 {
		t.Errorf("the group did not move up: home y = %v", top)
	}
}

// TestFlowGeometry checks the scaled cards, hub, gaps and border of the
// design canvas. The geometry follows the padded content rect, so the boxes
// also fit the minimal cell with the e1003 padding.
func TestFlowGeometry(t *testing.T) {
	tests := []struct {
		name   string
		cell   image.Rectangle
		area   image.Rectangle
		side   float64
		mid    float64
		cardH  float64
		hub    float64
		rowH   float64
		gap    float64
		stroke float64
		head   float64
		radius float64
		pad    int
		border int
	}{
		{"half cell, padding 11", image.Rect(0, 0, 800, 240), image.Rect(11, 11, 789, 229), 300, 186.72, 56.68, 52.32, 22.672, 7.5, 2, 7.8, 10, 11, 2},
		{"e1001, padding 11", image.Rect(0, 0, 800, 480), image.Rect(11, 11, 789, 469), 300, 275, 110, 77.8, 30, 7.5, 2, 7.8, 10, 11, 2},
		{"e1003, padding 23", image.Rect(0, 0, 1872, 1404), image.Rect(23, 23, 1849, 1381), 702, 643.5, 257.4, 182.6, 70.2, 17.55, 4.68, 18.252, 23.4, 26, 4},
		{"minimal cell, padding 23", image.Rect(0, 0, 240, 180), image.Rect(23, 23, 217, 157), 81, 81, 33, 19.4, 9, 2.25, 1, 2.34, 3, 3, 1},
	}
	for _, tt := range tests {
		g := flowGeometryFor(tt.cell, tt.area)
		if math.Abs(g.sideW-tt.side) > 1e-6 || math.Abs(g.midW-tt.mid) > 1e-6 ||
			math.Abs(g.cardH-tt.cardH) > 1e-6 || math.Abs(g.hubD-tt.hub) > 1e-6 ||
			math.Abs(g.rowH-tt.rowH) > 1e-6 || math.Abs(g.gap-tt.gap) > 1e-6 ||
			math.Abs(g.stroke-tt.stroke) > 1e-6 || math.Abs(g.head-tt.head) > 1e-6 ||
			math.Abs(g.radius-tt.radius) > 1e-6 || g.pad != tt.pad || g.border != tt.border {
			t.Errorf("%s: %+v, want side %v mid %v cardH %v hub %v rowH %v gap %v stroke %v head %v radius %v pad %d border %d",
				tt.name, g, tt.side, tt.mid, tt.cardH, tt.hub, tt.rowH, tt.gap, tt.stroke, tt.head, tt.radius, tt.pad, tt.border)
		}
		// Two side cards and the hub must fit the width, the top and bottom
		// cards and the hub must fit the height.
		if 2*g.sideW+g.hubD >= float64(tt.area.Dx()) || 2*g.cardH+g.hubD >= float64(tt.area.Dy()) {
			t.Errorf("%s: the boxes fill the area and leave no room: %+v", tt.name, g)
		}
	}
}

// TestFlowRowBounds checks that the charger rows start under the home card
// and pass a battery card on its right side only when their block reaches
// into it.
func TestFlowRowBounds(t *testing.T) {
	home := &flowNode{rect: image.Rect(489, 185, 789, 295)}
	battery := &flowNode{rect: image.Rect(262, 359, 537, 469)}
	rows := []*flowNode{
		{rect: image.Rect(489, 302, 789, 332)},
		{rect: image.Rect(489, 334, 789, 364)},
	}
	if x0, x1 := flowRowBounds(home, battery, rows, 7.5); x0 != 545 || x1 != 789 {
		t.Errorf("rows over the battery = %d..%d, want 545..789", x0, x1)
	}
	if x0, x1 := flowRowBounds(home, battery, rows[:1], 7.5); x0 != 489 || x1 != 789 {
		t.Errorf("rows above the battery = %d..%d, want 489..789", x0, x1)
	}
	highBattery := &flowNode{rect: image.Rect(614, 1124, 1258, 1381)}
	highHome := &flowNode{rect: image.Rect(1147, 573, 1849, 830)}
	highRows := []*flowNode{
		{rect: image.Rect(1147, 870, 1849, 940)},
		{rect: image.Rect(1147, 950, 1849, 1020)},
	}
	if x0, _ := flowRowBounds(highHome, highBattery, highRows, 17.5); x0 != 1147 {
		t.Errorf("rows above a wide battery = %d, want 1147", x0)
	}
	if x0, x1 := flowRowBounds(home, nil, rows, 7.5); x0 != 489 || x1 != 789 {
		t.Errorf("rows without a battery = %d..%d, want 489..789", x0, x1)
	}
}

// TestFlowBorder checks that the card frame keeps one pixel on a tiny cell
// and gets visibly thicker on a large one.
func TestFlowBorder(t *testing.T) {
	for _, tc := range []struct {
		cell, area image.Rectangle
		want       int
	}{
		{image.Rect(0, 0, 240, 180), image.Rect(23, 23, 217, 157), 1},
		{image.Rect(0, 0, 800, 240), image.Rect(11, 11, 789, 229), 2},
		{image.Rect(0, 0, 800, 480), image.Rect(11, 11, 789, 469), 2},
		{image.Rect(0, 0, 1872, 1404), image.Rect(23, 23, 1849, 1381), 4},
	} {
		if got := flowGeometryFor(tc.cell, tc.area).border; got != tc.want {
			t.Errorf("border of %v = %d, want %d", tc.cell, got, tc.want)
		}
	}
}

// TestFlowTextSizes checks the text cap: a card uses the page's Body and Title
// roles, and both shrink only when the card cannot hold the two lines.
func TestFlowTextSizes(t *testing.T) {
	e1001 := design.NewScale(39, 480)
	label, value := flowTextSizes(e1001, 88)
	if math.Abs(label-39) > 1e-9 || math.Abs(value-48.75) > 1e-9 {
		t.Fatalf("e1001 card text = %v/%v, want 39/48.75", label, value)
	}
	e1003 := design.NewScale(80, 1404)
	label, value = flowTextSizes(e1003, 205)
	if math.Abs(label-80) > 1e-9 || math.Abs(value-100) > 1e-9 {
		t.Fatalf("e1003 card text = %v/%v, want 80/100", label, value)
	}

	// A short card shrinks both lines until they fit, never below the
	// smallest drawn text and never above the roles.
	for _, innerH := range []int{13, 20, 40, 60, 80} {
		label, value = flowTextSizes(e1001, innerH)
		need := label*flowLabelShare + value*flowValueShare
		if need > float64(innerH)+1e-9 {
			t.Errorf("inner height %d: the text needs %v", innerH, need)
		}
		if label < render.MinSize || value < render.MinSize || value > e1001.Title {
			t.Errorf("inner height %d: text sizes %v/%v", innerH, label, value)
		}
		if label > value {
			t.Errorf("inner height %d: label %v above value %v", innerH, label, value)
		}
	}
}

// TestFlowCardLabel keeps the battery state of charge in both languages. The
// English label shrinks by one pixel steps before the short form drops the
// state of charge.
func TestFlowCardLabel(t *testing.T) {
	english := &flowNode{label: "Battery 40 %", short: "Battery"}
	if label, size := flowCardLabel(english, 80, 455); label != "Battery 40 %" || size != 79 {
		t.Errorf("e1003 English battery label = %q at %v, want the full label at 79", label, size)
	}
	if label, size := flowCardLabel(english, 39, 196); label != "Battery 40 %" || size != 34 {
		t.Errorf("e1001 English battery label = %q at %v, want the full label at 34", label, size)
	}
	full := &flowNode{label: "Battery 100 %", short: "Battery"}
	if label, size := flowCardLabel(full, 39, 196); label != "Battery 100 %" || size != 31 {
		t.Errorf("e1001 English full battery = %q at %v, want the full label at 31", label, size)
	}
	german := &flowNode{label: "Akku 40 %", short: "Akku"}
	if label, size := flowCardLabel(german, 80, 455); label != "Akku 40 %" || size != 80 {
		t.Errorf("e1003 German battery label = %q at %v, want the full label at 80", label, size)
	}
	if label, size := flowCardLabel(german, 39, 196); label != "Akku 40 %" || size != 39 {
		t.Errorf("e1001 German battery label = %q at %v, want the full label at 39", label, size)
	}
	fullGerman := &flowNode{label: "Akku 100 %", short: "Akku"}
	if label, size := flowCardLabel(fullGerman, 39, 196); label != "Akku 100 %" || size != 36 {
		t.Errorf("e1001 German full battery = %q at %v, want the full label at 36", label, size)
	}
	long := &flowNode{label: "A very long vehicle name", short: "Car"}
	if label, size := flowCardLabel(long, 20, 60); label != "Car" || size != 20 {
		t.Errorf("a too-wide label = %q at %v, want the short label at 20", label, size)
	}
}

// TestFlowFullScreen renders the flow on the two large display profiles with
// three loadpoints, as current power and as a period.
func TestFlowFullScreen(t *testing.T) {
	profiles := []struct {
		name, file    string
		width, height int
		pad           int
		textPx        float64
	}{
		{"e1001 at 1.5 m", "e1001-1.5m", 800, 480, 11, 39},
		{"e1003 at 1.7 m", "e1003-1.7m", 1872, 1404, 23, 80},
	}
	for _, p := range profiles {
		t.Run(p.name+"/now", func(t *testing.T) {
			e := flowFixture(t, "flow_two_loadpoints")
			e.cur.Loadpoints[2].Charging = true
			e.cur.Loadpoints[2].ChargePower = 1500
			if lps := len(e.cur.activeLoadpoints()); lps != 3 {
				t.Fatalf("active loadpoints = %d, want 3", lps)
			}
			renderFlowImage(t, e, p.width, p.height, p.pad, p.textPx, nil, p.file+"-now")
		})
		t.Run(p.name+"/week", func(t *testing.T) {
			e := periodFixture(t)
			e.cur.Loadpoints[2].Charging = true
			e.cur.Loadpoints[2].ChargePower = 1500
			e.hist["loadpoint:Carport"] = []energyPoint{energyDay(2026, 11, 18, 2, 5)}
			e.hist["loadpoint:Street"] = []energyPoint{energyDay(2026, 11, 18, 1, 5)}
			m, err := e.flowModel(plugin.WidgetRequest{Args: map[string]any{"period": "week"}})
			if err != nil || m.lps != 3 {
				t.Fatalf("period loadpoints = %d, %v; want 3", m.lps, err)
			}
			renderFlowImage(t, e, p.width, p.height, p.pad, p.textPx, map[string]any{"period": "week"}, p.file+"-week")
		})
	}
}

// TestFlowMinimalCellWithPadding renders the smallest accepted cell with the
// large e1003 padding. The padded geometry keeps the side cards and the hub
// apart, and the horizontal links stay drawable.
func TestFlowMinimalCellWithPadding(t *testing.T) {
	e := flowFixture(t, "flow_two_loadpoints")
	e.cur.Loadpoints[2].Charging = true
	e.cur.Loadpoints[2].ChargePower = 1500
	img := renderFlowImage(t, e, 240, 180, 23, 16, nil, "minimal")

	g := flowGeometryFor(image.Rect(0, 0, 240, 180), image.Rect(23, 23, 217, 157))
	cy := 90
	gridRight := 23 + int(math.Round(g.sideW))
	hubLeft := 120 - int(math.Round(g.hubD/2))
	link := image.Rect(gridRight+1, cy-2, hubLeft, cy+3)
	if link.Dx() < 1 || inkIn(img, link) == 0 {
		t.Errorf("horizontal link %v has no ink: %d pixels", link, inkIn(img, link))
	}
}

// TestFlowEmptyContent rejects a cell whose padding leaves no content.
func TestFlowEmptyContent(t *testing.T) {
	e := flowFixture(t, "flow_two_loadpoints")
	img := render.NewCanvas(240, 180, 4)
	w := plugin.WidgetRequest{Widget: "flow",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 240, Height: 180}, PaddingPx: 120, RulePx: 2, BodyPx: 16}}
	if err := e.Render(e.req, w, img); !errors.Is(err, plugin.ErrTooSmall) {
		t.Fatalf("empty content: error = %v, want ErrTooSmall", err)
	}
}

// inkIn counts the pixels that are not white in r.
func inkIn(img *image.Paletted, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != uint8(len(img.Palette)-1) {
				n++
			}
		}
	}
	return n
}

// renderFlowImage renders one flow and checks that it leaves ink.
func renderFlowImage(t *testing.T, e *evcc, width, height, pad int, textPx float64, args map[string]any, file string) *image.Paletted {
	t.Helper()
	img := render.NewCanvas(width, height, 4)
	w := plugin.WidgetRequest{Widget: "flow",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: width, Height: height},
			PaddingPx: pad, RulePx: 2, BodyPx: textPx},
		Args: args}
	if err := e.Render(e.req, w, img); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	if !hasInk(img) {
		t.Errorf("%s: empty", file)
	}
	if ink := countInk(img); ink < width*height/100 {
		t.Errorf("%s: only %d pixels are drawn", file, ink)
	}
	if dir := os.Getenv("FLOW_PNG_DIR"); dir != "" {
		f, _ := os.Create(filepath.Join(dir, file+".png"))
		png.Encode(f, img)
		f.Close()
	}
	return img
}

func flowFixture(t *testing.T, name string) *evcc {
	body, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := parseState(body)
	if err != nil {
		t.Fatal(err)
	}
	req := &plugin.Request{Language: "en", Timezone: "UTC", Page: plugin.PageInfo{Height: 480}}
	return &evcc{cur: s, req: req, lang: "en"}
}

func TestFlowValues(t *testing.T) {
	want := map[string][3]float64{
		"flow_export":              {6200, 400, -2100},
		"flow_import":              {0, 1500, 5200},
		"flow_battery_charging":    {3700, 700, 0},
		"flow_battery_discharging": {0, 1200, 0},
		"flow_no_battery":          {4600, 800, -100},
		"flow_no_loadpoint":        {2000, 900, -1100},
		"flow_two_loadpoints":      {5000, 600, 500},
		"flow_discharge_export":    {0, 800, -2200},
	}
	for name, exp := range want {
		e := flowFixture(t, name)
		values, err := e.Values(&plugin.Request{Values: []string{"pv", "home", "grid", "battery-power", "loadpoint-power"}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for i, key := range []string{"pv", "home", "grid"} {
			v := values[key]
			if v.Number == nil || math.Abs(*v.Number-exp[i]) > 0.001 {
				t.Errorf("%s/%s = %+v, want %v", name, key, v, exp[i])
			}
		}
	}
}

// TestFlowLinksWithoutBattery checks the node and link mapping when evcc knows
// no home battery. The home card always exists and gets its own link with the
// home power and idle state, with or without active loadpoints.
func TestFlowLinksWithoutBattery(t *testing.T) {
	tests := []struct {
		name, fixture string
		prepare       func(*state)
		lps           int
	}{
		{"without loadpoint", "flow_no_battery", func(s *state) { s.Loadpoints = nil }, 0},
		{"with one loadpoint", "flow_no_battery", nil, 1},
		{"with an idle home", "flow_no_battery", func(s *state) { s.HomePower = 5 }, 1},
		{"with two loadpoints", "flow_two_loadpoints", func(s *state) { s.Battery = nil }, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := flowFixture(t, tt.fixture)
			if tt.prepare != nil {
				tt.prepare(e.cur)
			}
			m := e.flowNow()
			if m.battery != -1 {
				t.Fatalf("battery index = %d, want -1", m.battery)
			}
			if m.lps != tt.lps {
				t.Fatalf("loadpoints = %d, want %d", m.lps, tt.lps)
			}
			if want := m.home + 1 + m.lps; len(m.nodes) != want {
				t.Fatalf("nodes = %d, want %d", len(m.nodes), want)
			}
			home := m.nodes[m.home]
			homeNet := -e.cur.HomePower
			homeIdle := math.Abs(homeNet) < flowIdle
			if home.icon != "home" || home.net != homeNet || home.idle != homeIdle {
				t.Fatalf("home node = %+v, want net %v, idle %v", home, homeNet, homeIdle)
			}
			for i, lp := range e.cur.activeLoadpoints() {
				n := m.nodes[m.home+1+i]
				net := -lp.ChargePower
				if n.icon != "car" || n.net != net || n.idle != (math.Abs(net) < flowIdle) {
					t.Errorf("loadpoint %d = %+v, want net %v, idle %v", i, n, net, math.Abs(net) < flowIdle)
				}
			}

			placeFlowNodes(m)
			const (
				cx, cy            = 200.0, 150.0
				hubTop, hubBottom = 100.0, 200.0
				hubLeft, hubRight = 150.0, 250.0
				linkGap           = 7.5
			)
			links := flowLinks(m, cx, cy, hubTop, hubBottom, hubLeft, hubRight, linkGap)
			byNode := make(map[*flowNode]*flowLink, len(links))
			for i := range links {
				byNode[links[i].node] = &links[i]
			}
			homeLink := byNode[home]
			if homeLink == nil {
				t.Fatal("the home card has no link")
			}
			start := homeLink.path[0]
			wantStart := fpt{float64(home.rect.Min.X) - linkGap, float64(home.rect.Min.Y+home.rect.Max.Y) / 2}
			if start != wantStart {
				t.Errorf("home link starts at %v, want %v at the home card", start, wantStart)
			}
			if end := homeLink.path[len(homeLink.path)-1]; end != (fpt{hubRight + linkGap, cy}) {
				t.Errorf("home link ends at %v, want the hub at %v", end, fpt{hubRight + linkGap, cy})
			}
			// Loadpoints are text rows below the home, so only the PV, grid,
			// battery and home cards have links.
			for i := range e.cur.activeLoadpoints() {
				if l := byNode[m.nodes[m.home+1+i]]; l != nil {
					t.Errorf("loadpoint %d has a link", i)
				}
			}
			renderFlowImage(t, e, 400, 300, 8, 20, nil, "no-battery-"+strings.ReplaceAll(tt.name, " ", "-"))
		})
	}
}

// placeFlowNodes puts the cards of a model into a fixed 400 x 300 cell, so a
// link test can check the paths without the full render.
func placeFlowNodes(m *flowModel) {
	m.nodes[m.pv].rect = image.Rect(140, 0, 260, 90)
	m.nodes[m.grid].rect = image.Rect(0, 100, 130, 200)
	if m.battery >= 0 {
		m.nodes[m.battery].rect = image.Rect(140, 210, 260, 300)
	}
	m.nodes[m.home].rect = image.Rect(270, 100, 400, 200)
	for i, n := range m.nodes[m.home+1:] {
		n.rect = image.Rect(270, 200+i*30, 400, 220+i*30)
	}
}

func TestFlowImage(t *testing.T) {
	for _, name := range []string{"flow_export", "flow_import", "flow_battery_charging", "flow_battery_discharging", "flow_no_battery", "flow_no_loadpoint", "flow_two_loadpoints", "flow_discharge_export"} {
		for _, levels := range []int{2, 4, 16} {
			for _, size := range [][3]int{{400, 300, 20}, {400, 180, 16}, {700, 500, 20}, {792, 232, 20}, {260, 230, 16}} {
				e := flowFixture(t, name)
				img := render.NewCanvas(size[0], size[1], levels)
				w := plugin.WidgetRequest{Widget: "flow", Layout: plugin.Layout{
					Cell: plugin.CellSize{Width: size[0], Height: size[1]}, PaddingPx: 8, RulePx: 1, BodyPx: float64(size[2])}}
				if err := e.Render(e.req, w, img); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if !hasInk(img) {
					t.Errorf("%s: empty", name)
				}
				if dir := os.Getenv("FLOW_PNG_DIR"); dir != "" {
					f, _ := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d-%dx%d.png", name, levels, size[0], size[1])))
					png.Encode(f, img)
					f.Close()
				}
			}
		}
	}
}

func TestSplitFlows(t *testing.T) {
	names := map[int]string{splitPV: "pv", splitGrid: "grid", splitBattery: "battery", splitHome: "home"}
	want := map[string]string{
		"flow_export":              "pv>home 400|pv>lp0 3700|pv>grid 2100",
		"flow_import":              "grid>home 1500|grid>lp0 3700",
		"flow_battery_charging":    "pv>home 700|pv>battery 3000",
		"flow_battery_discharging": "battery>home 1200",
		"flow_no_battery":          "pv>home 800|pv>lp0 3700|pv>grid 100",
		"flow_no_loadpoint":        "pv>home 900|pv>grid 1100",
		"flow_two_loadpoints":      "pv>home 600|pv>lp0 3700|pv>lp1 700|battery>lp1 800|grid>lp1 500",
		"flow_discharge_export":    "battery>home 800|battery>grid 2200",
	}
	name := func(i int) string {
		if n, ok := names[i]; ok {
			return n
		}
		return fmt.Sprintf("lp%d", i-splitLP)
	}
	for fixture, exp := range want {
		s := flowFixture(t, fixture).cur
		var lps []float64
		for _, lp := range s.activeLoadpoints() {
			lps = append(lps, lp.ChargePower)
		}
		bat := 0.0
		if s.hasBattery() {
			bat = s.Battery.Power
		}
		var got []string
		for _, sh := range splitFlows(s.PVPower, s.gridPower(), bat, s.HomePower, lps) {
			got = append(got, fmt.Sprintf("%s>%s %.0f", name(sh.from), name(sh.to), sh.power))
		}
		if g := strings.Join(got, "|"); g != exp {
			t.Errorf("%s: got %q want %q", fixture, g, exp)
		}
	}
}
