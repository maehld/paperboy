package main

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

func testDeparture(line string, at time.Time, key string) departure {
	return departure{Line: line, Destination: line + " Ziel", Planned: at, PlatformKey: key}
}

type testGroup struct {
	label string
	key   string
	lines []string
	offs  []int
}

func testSections(start time.Time, groups ...testGroup) []directionSection {
	out := make([]directionSection, 0, len(groups))
	for _, g := range groups {
		sec := directionSection{label: g.label, key: g.key}
		for i, line := range g.lines {
			sec.deps = append(sec.deps, testDeparture(line, start.Add(time.Duration(g.offs[i])*time.Minute), g.key))
		}
		out = append(out, sec)
	}
	return out
}

func sectionLines(sections []directionSection) [][2]any {
	out := make([][2]any, len(sections))
	for i, sec := range sections {
		var lines []string
		for _, d := range sec.deps {
			lines = append(lines, d.Line)
		}
		out[i] = [2]any{sec.label, lines}
	}
	return out
}

func departureLines(deps []departure) []string {
	out := make([]string, len(deps))
	for i, d := range deps {
		out[i] = d.Line
	}
	return out
}

func itemLines(items []departureItem, used []departure) []string {
	out := make([]string, len(items))
	for i, item := range items {
		if item.isHeading {
			out[i] = "[" + item.heading + "]"
		} else {
			out[i] = used[item.dep].Line
		}
	}
	return out
}

func TestBalanceFrequentAndSparseGroups(t *testing.T) {
	start := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	sections := testSections(start,
		testGroup{"A", "a", []string{"A1", "A2", "A3", "A4", "A5"}, []int{1, 2, 3, 4, 5}},
		testGroup{"B", "b", []string{"B10", "B50"}, []int{10, 50}},
	)
	for _, tc := range []struct {
		n    int
		want []string
	}{
		{1, []string{"A1"}},
		{2, []string{"A1", "B10"}},
		{3, []string{"A1", "A2", "B10"}},
		{4, []string{"A1", "A2", "A3", "B10"}},
		{5, []string{"A1", "A2", "A3", "A4", "B10"}},
		{6, []string{"A1", "A2", "A3", "A4", "A5", "B10"}},
		{9, []string{"A1", "A2", "A3", "A4", "A5", "B10", "B50"}},
		{0, nil},
	} {
		if got := departureLines(balancedDepartures(sections, tc.n)); !slices.Equal(got, tc.want) {
			t.Errorf("n=%d: departures = %v, want %v", tc.n, got, tc.want)
		}
	}

	groups := balanceGroups(sections, 4)
	want := [][2]any{{"A", []string{"A1", "A2", "A3"}}, {"B", []string{"B10"}}}
	if got := sectionLines(groups); !reflect.DeepEqual(got, want) {
		t.Errorf("n=4 groups = %v, want %v", got, want)
	}
}

func TestBalanceMoreGroupsThanRows(t *testing.T) {
	start := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	// Sections are in display order C, D, A, B; their next departures are at
	// minutes 3, 4, 1 and 2.
	sections := testSections(start,
		testGroup{"C", "c", []string{"C1", "C2"}, []int{3, 7}},
		testGroup{"D", "d", []string{"D1", "D2"}, []int{4, 8}},
		testGroup{"A", "a", []string{"A1", "A2"}, []int{1, 5}},
		testGroup{"B", "b", []string{"B1", "B2"}, []int{2, 6}},
	)
	for _, tc := range []struct {
		n    int
		want []string
	}{
		{1, []string{"A1"}},
		{2, []string{"A1", "B1"}},
		{3, []string{"A1", "B1", "C1"}},
		{4, []string{"A1", "B1", "C1", "D1"}},
		{5, []string{"A1", "B1", "C1", "D1", "A2"}},
	} {
		if got := departureLines(balancedDepartures(sections, tc.n)); !slices.Equal(got, tc.want) {
			t.Errorf("n=%d: departures = %v, want %v", tc.n, got, tc.want)
		}
	}

	// The chosen groups keep their display order.
	groups := balanceGroups(sections, 3)
	want := [][2]any{
		{"C", []string{"C1"}},
		{"A", []string{"A1"}},
		{"B", []string{"B1"}},
	}
	if got := sectionLines(groups); !reflect.DeepEqual(got, want) {
		t.Errorf("n=3 groups = %v, want %v", got, want)
	}
}

func TestBalanceTiesKeepDisplayOrder(t *testing.T) {
	start := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	sections := testSections(start,
		testGroup{"A", "a", []string{"A1"}, []int{5}},
		testGroup{"B", "b", []string{"B1"}, []int{5}},
	)
	if got := departureLines(balancedDepartures(sections, 1)); !slices.Equal(got, []string{"A1"}) {
		t.Errorf("one row = %v, want the first section's departure", got)
	}
	if got := departureLines(balancedDepartures(sections, 2)); !slices.Equal(got, []string{"A1", "B1"}) {
		t.Errorf("two rows = %v, want both in display order", got)
	}
}

func TestLayoutItemsMergedBalances(t *testing.T) {
	start := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	v := &stopView{
		directions: []direction{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}},
	}
	deps := []departure{
		testDeparture("A1", start.Add(1*time.Minute), "a"),
		testDeparture("A2", start.Add(2*time.Minute), "a"),
		testDeparture("A3", start.Add(3*time.Minute), "a"),
		testDeparture("A4", start.Add(4*time.Minute), "a"),
		testDeparture("A5", start.Add(5*time.Minute), "a"),
		testDeparture("B10", start.Add(10*time.Minute), "b"),
	}
	for _, tc := range []struct {
		rows, limit, max int
		want             []string
	}{
		{4, 0, 10, []string{"A1", "A2", "A3", "B10"}},
		{3, 0, 10, []string{"A1", "A2", "B10"}},
		{2, 0, 10, []string{"A1", "B10"}},
		{1, 0, 10, []string{"A1"}},
		{4, 2, 10, []string{"A1", "B10"}},
		{4, 3, 10, []string{"A1", "A2", "B10"}},
		{4, 0, 2, []string{"A1", "B10"}},
		{4, 0, 1, []string{"A1"}},
		{0, 0, 10, nil},
	} {
		items, used := v.layoutItems(deps, tc.rows, tc.limit, tc.max, false)
		if got := departureLines(used); !slices.Equal(got, tc.want) {
			t.Errorf("rows=%d limit=%d max=%d: used = %v, want %v", tc.rows, tc.limit, tc.max, got, tc.want)
		}
		if len(items) != len(used) {
			t.Errorf("rows=%d limit=%d max=%d: %d items for %d departures", tc.rows, tc.limit, tc.max, len(items), len(used))
		}
		for i, item := range items {
			if item.isHeading || item.dep != i {
				t.Errorf("rows=%d limit=%d max=%d: item %d = %+v", tc.rows, tc.limit, tc.max, i, item)
			}
		}
	}
}

func TestLayoutItemsGroupedHeadingSpace(t *testing.T) {
	start := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	v := &stopView{
		directions: []direction{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}, {Key: "c", Label: "C"}},
	}
	two := []departure{
		testDeparture("A1", start.Add(1*time.Minute), "a"),
		testDeparture("A2", start.Add(2*time.Minute), "a"),
		testDeparture("A3", start.Add(3*time.Minute), "a"),
		testDeparture("B10", start.Add(10*time.Minute), "b"),
		testDeparture("B20", start.Add(20*time.Minute), "b"),
	}
	three := append(append([]departure{}, two...), testDeparture("C30", start.Add(30*time.Minute), "c"))
	for _, tc := range []struct {
		name        string
		deps        []departure
		rows, limit int
		want        []string
	}{
		{"two groups four rows", two, 4, 0, []string{"[A]", "A1", "[B]", "B10"}},
		{"two groups five rows", two, 5, 0, []string{"[A]", "A1", "A2", "[B]", "B10"}},
		{"two groups three rows", two, 3, 0, []string{"[A]", "A1", "A2"}},
		{"two groups two rows", two, 2, 0, []string{"[A]", "A1"}},
		{"two groups one row", two, 1, 0, []string{"A1"}},
		{"three groups six rows", three, 6, 0, []string{"[A]", "A1", "[B]", "B10", "[C]", "C30"}},
		{"three groups seven rows", three, 7, 0, []string{"[A]", "A1", "A2", "[B]", "B10", "[C]", "C30"}},
		{"three groups five rows", three, 5, 0, []string{"[A]", "A1", "A2", "[B]", "B10"}},
		{"limit two", three, 10, 2, []string{"[A]", "A1", "[B]", "B10"}},
		{"limit three", three, 10, 3, []string{"[A]", "A1", "[B]", "B10", "[C]", "C30"}},
		{"limit four", three, 10, 4, []string{"[A]", "A1", "A2", "[B]", "B10", "[C]", "C30"}},
		{"limit one", three, 10, 1, []string{"[A]", "A1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items, used := v.layoutItems(tc.deps, tc.rows, tc.limit, 10, true)
			if got := itemLines(items, used); !slices.Equal(got, tc.want) {
				t.Errorf("items = %v, want %v", got, tc.want)
			}
			if len(items) > tc.rows {
				t.Errorf("%d items exceed %d rows", len(items), tc.rows)
			}
			if tc.limit > 0 && len(used) > tc.limit {
				t.Errorf("%d departures exceed limit %d", len(used), tc.limit)
			}
		})
	}
}

func balanceStop(max int) (*departures, *stop, *plugin.Request) {
	start := now
	p := &departures{max: max}
	s := &stop{
		spec: stopSpec{Name: "Stop"},
		name: "Beispielstadt, Marktplatz",
		directions: []direction{
			{Key: "a", Label: "A (N)"},
			{Key: "b", Label: "B (S)"},
		},
		data: []departure{
			testDeparture("A1", start.Add(1*time.Minute), "a"),
			testDeparture("A2", start.Add(2*time.Minute), "a"),
			testDeparture("A3", start.Add(3*time.Minute), "a"),
			testDeparture("A4", start.Add(4*time.Minute), "a"),
			testDeparture("B10", start.Add(10*time.Minute), "b"),
			testDeparture("B20", start.Add(20*time.Minute), "b"),
		},
	}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin", Now: now}
	return p, s, req
}

func TestViewBalancesConfiguredMaximum(t *testing.T) {
	for _, tc := range []struct {
		max     int
		want    []string
		allWant int
	}{
		{1, []string{"A1"}, 6},
		{2, []string{"A1", "B10"}, 6},
		{3, []string{"A1", "A2", "B10"}, 6},
		{4, []string{"A1", "A2", "A3", "B10"}, 6},
		{8, []string{"A1", "A2", "A3", "A4", "B10", "B20"}, 6},
	} {
		p, s, _ := balanceStop(tc.max)
		v := p.view(s, now)
		if got := departureLines(v.list); !slices.Equal(got, tc.want) {
			t.Errorf("max=%d: list = %v, want %v", tc.max, got, tc.want)
		}
		if len(v.all) != tc.allWant {
			t.Errorf("max=%d: all = %d, want %d", tc.max, len(v.all), tc.allWant)
		}
	}
	// A config filter runs before the balance: the filtered-out direction
	// does not keep a row.
	p, s, _ := balanceStop(3)
	p.dirs = []string{"A"}
	if got := departureLines(p.view(s, now).list); !slices.Equal(got, []string{"A1", "A2", "A3"}) {
		t.Errorf("directions filter = %v, want only A", got)
	}
}

func TestSelectedDirectionSelectionAndBalance(t *testing.T) {
	p, s, _ := balanceStop(3)
	p.stops = []*stop{s}
	p.views = map[string]*stopView{s.spec.Name: p.view(s, now)}
	sections := func(w plugin.WidgetRequest) (*stopView, error) {
		return p.selected(w)
	}
	v, err := sections(plugin.WidgetRequest{Widget: "departures"})
	if err != nil {
		t.Fatal(err)
	}
	if got := departureLines(v.list); !slices.Equal(got, []string{"A1", "A2", "B10"}) {
		t.Errorf("all directions = %v", got)
	}
	v, err = sections(plugin.WidgetRequest{Widget: "departures", Args: map[string]any{"direction": []any{"B (S)"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := departureLines(v.list); !slices.Equal(got, []string{"B10", "B20"}) {
		t.Errorf("B only = %v", got)
	}
	v, err = sections(plugin.WidgetRequest{Widget: "departures", Args: map[string]any{"direction": []any{"A (N)"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := departureLines(v.list); !slices.Equal(got, []string{"A1", "A2", "A3"}) {
		t.Errorf("A only = %v", got)
	}
	v, err = sections(plugin.WidgetRequest{Widget: "departures", Args: map[string]any{
		"direction": []any{"B (S)", "A (N)"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := departureLines(v.list); !slices.Equal(got, []string{"A1", "A2", "B10"}) {
		t.Errorf("A and B maximum = %v", got)
	}
	if got := v.sections(v.all); len(got) != 2 || got[0].label != "B (S)" || got[1].label != "A (N)" {
		t.Errorf("selected direction order = %+v", got)
	}
}

func TestLayoutGroupedAppliesMaxWithHeadings(t *testing.T) {
	start := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	p := &departures{max: 3}
	s := &stop{
		spec: stopSpec{Name: "Stop"},
		name: "Beispielstadt, Marktplatz",
		directions: []direction{
			{Key: "a", Label: "A (N)"},
			{Key: "b", Label: "B (S)"},
			{Key: "c", Label: "C (O)"},
		},
		data: []departure{
			testDeparture("A1", start.Add(1*time.Minute), "a"),
			testDeparture("A2", start.Add(2*time.Minute), "a"),
			testDeparture("A3", start.Add(3*time.Minute), "a"),
			testDeparture("B10", start.Add(10*time.Minute), "b"),
			testDeparture("B20", start.Add(20*time.Minute), "b"),
			testDeparture("C30", start.Add(30*time.Minute), "c"),
		},
	}
	p.stops = []*stop{s}
	p.views = map[string]*stopView{s.spec.Name: p.view(s, start)}
	w := plugin.WidgetRequest{Widget: "departures", Args: map[string]any{"groups": true}}
	v, err := p.selected(w)
	if err != nil {
		t.Fatal(err)
	}
	if got := departureLines(v.list); !slices.Equal(got, []string{"A1", "B10", "C30"}) {
		t.Fatalf("capped view list = %v, want one per group", got)
	}
	items, used := p.layout(v, 5, 0, true)
	want := []string{"[A (N)]", "A1", "A2", "[B (S)]", "B10"}
	if got := itemLines(items, used); !slices.Equal(got, want) {
		t.Errorf("items = %v, want %v", got, want)
	}
	if got := departureLines(used); !slices.Equal(got, []string{"A1", "A2", "B10"}) {
		t.Errorf("used = %v, want three departures", got)
	}
}

func TestValuesUseBalancedList(t *testing.T) {
	p, s, req := balanceStop(4)
	p.stops = []*stop{s}
	p.views = map[string]*stopView{s.spec.Name: p.view(s, now)}
	p.req = req
	values, err := p.Values(&plugin.Request{Values: []string{"departures", "next", "next-at", "next-in"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"A1 A1 Ziel 1",
		"A2 A2 Ziel 2",
		"A3 A3 Ziel 3",
		"B10 B10 Ziel 10",
	}
	if got := values["departures"].Text; got == nil || !slices.Equal(splitLines(*got), want) {
		t.Errorf("departures = %v, want %v", got, want)
	}
	if got := values["next"].Text; got == nil || *got != "A1 A1 Ziel" {
		t.Errorf("next = %v", got)
	}
	if got := values["next-at"].Timestamp; got == nil || *got != now.Add(time.Minute).Format(time.RFC3339) {
		t.Errorf("next-at = %v", got)
	}
	if got := values["next-in"].Duration; got == nil || *got != 60 {
		t.Errorf("next-in = %v", got)
	}

	values, err = p.Values(&plugin.Request{Values: []string{"departures", "next"},
		ValueArgs: plugin.Values{"direction": []any{"B (S)"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := values["departures"].Text; got == nil ||
		!slices.Equal(splitLines(*got), []string{"B10 B10 Ziel 10", "B20 B20 Ziel 20"}) {
		t.Errorf("filtered departures = %v", got)
	}
	if got := values["next"].Text; got == nil || *got != "B10 B10 Ziel" {
		t.Errorf("filtered next = %v", got)
	}
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i := range len(s) {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
