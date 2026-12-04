package main

import (
	"testing"

	"github.com/maehld/paperboy/server/internal/layout"
)

func TestPickSizeShape(t *testing.T) {
	sizes := []layout.Size{{Columns: 3, Rows: 3}, {Columns: 6, Rows: 3}}
	if got := pickSize(sizes, layout.Wide, balanced); got != sizes[1] {
		t.Errorf("wide: %+v, want %+v", got, sizes[1])
	}
	if got := pickSize(sizes, layout.Square, balanced); got != sizes[0] {
		t.Errorf("square: %+v, want %+v", got, sizes[0])
	}
}

func TestPickSizePolicy(t *testing.T) {
	sizes := []layout.Size{{Columns: 3, Rows: 4}, {Columns: 3, Rows: 8}, {Columns: 6, Rows: 4}}
	if got := pickSize(sizes, layout.Tall, preferContent); got != sizes[1] {
		t.Errorf("content: %+v, want %+v", got, sizes[1])
	}
	if got := pickSize(sizes, layout.Tall, preferSize); got != sizes[2] {
		t.Errorf("size: %+v, want %+v", got, sizes[2])
	}
}

func TestDefaultMin(t *testing.T) {
	if got := defaultMin(layout.Tall, balanced); got[0] != 10 || got[1] != 6 {
		t.Errorf("tall: %v", got)
	}
	content := defaultMin(layout.Wide, preferContent)
	base := defaultMin(layout.Wide, balanced)
	if content[1] <= base[1] {
		t.Errorf("content min height %v, want more than %v", content[1], base[1])
	}
	size := defaultMin(layout.Square, preferSize)
	plain := defaultMin(layout.Square, balanced)
	if size[0] <= plain[0] {
		t.Errorf("size min width %v, want more than %v", size[0], plain[0])
	}
}

func TestResolveUsesSpecAndSizes(t *testing.T) {
	sizes := map[string][]layout.Size{
		"calendar/agenda": {{Columns: 3, Rows: 4}, {Columns: 3, Rows: 8}},
	}
	b, err := resolve(blockSpec{
		Widget: "calendar/agenda", Shape: "tall", Prioritize: "content",
	}, sizes)
	if err != nil {
		t.Fatal(err)
	}
	if b.Size.Columns != 3 || b.Size.Rows != 8 {
		t.Errorf("size %+v, want 3x8", b.Size)
	}
	if b.min[0] != 10 || b.min[1] < 6 {
		t.Errorf("min %v, want at least 10x6", b.min)
	}

	b, err = resolve(blockSpec{Widget: "x", Size: &[2]int{2, 5}, Min: &[2]float64{4, 3}}, sizes)
	if err != nil {
		t.Fatal(err)
	}
	if b.Size.Columns != 2 || b.Size.Rows != 5 || b.min[0] != 4 || b.min[1] != 3 {
		t.Errorf("spec size/min not used: %+v %v", b.Size, b.min)
	}
}

func TestParsePolicy(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want policy
	}{
		{"", balanced}, {"balanced", balanced}, {"content", preferContent}, {"size", preferSize},
	} {
		got, err := parsePolicy(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("parsePolicy(%q) = %v, %v; want %v", tc.in, got, err, tc.want)
		}
	}
	if _, err := parsePolicy("big"); err == nil {
		t.Error("unknown policy accepted")
	}
}
