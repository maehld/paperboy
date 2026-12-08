package design

import "testing"

func TestNewPen(t *testing.T) {
	for _, tc := range []struct{ rule, hairline, frame int }{
		{0, 1, 2},
		{1, 1, 2},
		{2, 1, 4},
		{3, 1, 6},
	} {
		p := NewPen(tc.rule)
		if p.Hairline != tc.hairline || p.Rule != max(tc.rule, 1) || p.Frame != tc.frame {
			t.Errorf("NewPen(%d) = %+v", tc.rule, p)
		}
	}
}
