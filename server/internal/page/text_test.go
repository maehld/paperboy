package page

import (
	"strings"
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
)

func TestComposeTextCellKeepsLeadingDigits(t *testing.T) {
	cases := []struct {
		name    string
		charset string
		label   string
		value   string
		unit    string
		width   int
		mode    string
		want    string
	}{
		{"right cuts the end", "", "", "12345", "", 3, AlignRight, "12…"},
		{"decimal cuts the end", "", "", "12345", "", 3, AlignDecimal, "12…"},
		{"right keeps the unit before cutting the value", "", "", "12345", "kW", 6, AlignRight, "12… kW"},
		{"right drops the label first", "", "L", "12345", "kW", 9, AlignRight, " 12345 kW"},
		{"decimal drops the label first", "", "L", "12345", "kW", 10, AlignDecimal, "L 12345 kW"},
		{"ascii has no room for the ellipsis and keeps digits", "ascii", "", "12345", "", 3, AlignRight, "123"},
		{"ascii cuts with three dots when they fit", "ascii", "", "12345", "", 4, AlignRight, "1..."},
		{"a cell smaller than the unit shows the value", "", "", "12345", "kW", 2, AlignRight, "1…"},
	}
	for _, tc := range cases {
		if got := composeTextCell(tc.charset, tc.label, tc.value, tc.unit, tc.width, tc.mode); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTextValueOverflowKeepsLeadingDigits(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [3, 1], value: a/n, align: right }
  - { at: [0, 1], span: [3, 1], value: a/n, align: decimal }
`))
	if err != nil {
		t.Fatal(err)
	}
	spec := plugin.ValueSpec{Name: "n", Type: plugin.ValueNumber, Precision: 0}
	src := valueSource(map[string]ValueResult{
		"a/n": {Value: plugin.NumberValue(12345), Spec: spec},
	})
	text, err := tmpl.RenderText(Display{Width: 3, Height: 2, Text: true}, Context{Values: src})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"12…", "12…"}
	if strings.Join(text.Lines, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %q, want %q", text.Lines, want)
	}
}

func TestTextSmallNegativeRoundsToZero(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [10, 1], value: a/neg }
  - { at: [0, 1], span: [10, 1], value: a/neg, scale: kW }
`))
	if err != nil {
		t.Fatal(err)
	}
	spec := plugin.ValueSpec{Name: "neg", Type: plugin.ValueNumber, Unit: "W", Precision: 1,
		Progression: []plugin.UnitStep{{Unit: "kW", Factor: 1000, Precision: 1}}}
	src := valueSource(map[string]ValueResult{
		"a/neg": {Value: plugin.NumberValue(-0.001), Spec: spec},
	})
	text, err := tmpl.RenderText(Display{Width: 10, Height: 2, Text: true, Language: "de"}, Context{Values: src})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"0,0 W", "0,0 kW"}
	for i, line := range text.Lines {
		if got := strings.TrimRight(line, " "); got != want[i] {
			t.Errorf("line %d = %q, want %q", i+1, got, want[i])
		}
	}
}
