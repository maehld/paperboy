package render

import (
	"image/color"
	"sync"
	"testing"
)

func TestClean(t *testing.T) {
	for _, tc := range []struct {
		name    string
		in      string
		want    string
		changed bool
	}{
		{"empty", "", "", false},
		{"plain", "Kaffee", "Kaffee", false},
		{"spaces stay", "  Kaffee  ", "  Kaffee  ", false},
		{"spaces stay with emoji", "  Kaffee ☕  ", "  Kaffee ☕  ", false},
		{"single emoji", "☕", "☕", false},
		{"coffee with selector", "☕\uFE0F", "☕", true},
		{"coffee with text selector", "☕\uFE0E", "☕", true},
		{"emoji in text stays", "Kaffee ☕ mit Anna", "Kaffee ☕ mit Anna", false},
		{"emoji at the start", "🎂 Geburtstag", "🎂 Geburtstag", false},
		{"emoji at the end", "Geburtstag 🎂", "Geburtstag 🎂", false},
		{"two emoji", "🎂🎉", "🎂🎉", false},
		{"emoji joins words", "Kaffee☕mit", "Kaffee☕mit", false},
		{"space before comma", "Kaffee ☕, Anna", "Kaffee ☕, Anna", false},
		{"text presentation", "❤️", "❤", true},
		{"copyright", "©️", "©", true},
		{"trademark", "™️", "™", true},
		{"skin tone keeps the base", "👍🏽", "👍", true},
		{"zwj family", "👨‍👩‍👧", "", true},
		{"zwj profession", "👩‍💻", "", true},
		{"flag", "🇩🇪", "", true},
		{"keycap", "1️⃣", "", true},
		{"tag flag", "🏴\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F", "", true},
		{"unknown emoji", "\U0001FAE9", "", true},
		{"orphan variation selector", "A\uFE0F", "A", true},
		{"orphan keycap mark", "A\u20E3", "A", true},
		{"orphan marks after a base", "❤\U0001F1E9\uFE0E\u20E3", "❤", true},
		{"unknown emoji in text", "Kaffee \U0001FAE9 mit Anna", "Kaffee mit Anna", true},
		{"unknown emoji at the start", "\U0001FAE9 Geburtstag", "Geburtstag", true},
		{"unknown emoji at the end", "Geburtstag \U0001FAE9", "Geburtstag", true},
		{"unknown emoji joins words", "Kaffee\U0001FAE9mit", "Kaffee mit", true},
		{"unknown emoji before comma", "Kaffee \U0001FAE9, Anna", "Kaffee, Anna", true},
		{"non-emoji symbol stays", "✓", "✓", false},
		{"chinese stays", "中文", "中文", false},
		{"mixed scripts and unknown emoji", "中文 \U0001FAE9", "中文", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := Clean(tc.in)
			if got != tc.want {
				t.Errorf("Clean(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if changed != tc.changed {
				t.Errorf("Clean(%q) changed = %v, want %v", tc.in, changed, tc.changed)
			}
			if again, _ := Clean(got); again != got {
				t.Errorf("Clean is not idempotent: %q became %q", got, again)
			}
		})
	}
}

func TestIsPictograph(t *testing.T) {
	for _, tc := range []struct {
		r    rune
		want bool
	}{
		{'☕', true},
		{'❤', true},
		{'✓', false},
		{'中', false},
		{'\U0001FAE9', true},
		{0x1F1E9, false}, // a regional indicator is not Extended_Pictographic
	} {
		if got := isPictograph(tc.r); got != tc.want {
			t.Errorf("isPictograph(%U) = %v, want %v", tc.r, got, tc.want)
		}
	}
}

func TestMeasureCleans(t *testing.T) {
	if got, want := Measure("Kaffee \U0001FAE9 mit Anna", 16, false), Measure("Kaffee mit Anna", 16, false); got != want {
		t.Errorf("Measure with an unknown emoji = %d, want %d", got, want)
	}
	if got, want := Measure("👍🏽", 16, false), Measure("👍", 16, false); got != want {
		t.Errorf("Measure with a skin tone = %d, want %d", got, want)
	}
	for _, s := range []string{"🇩🇪", "👨‍👩‍👧", "1️⃣", "\U0001FAE9"} {
		if got := Measure(s, 16, false); got != 0 {
			t.Errorf("Measure(%q) = %d, want 0", s, got)
		}
	}
	for _, s := range []string{"☕", "🎂"} {
		if got := Measure(s, 16, false); got == 0 {
			t.Errorf("Measure(%q) = 0, want the Noto advance", s)
		}
	}
}

func TestTextAtDrawsEmoji(t *testing.T) {
	if ink := drawingInk(t, "☕", 24); ink == 0 {
		t.Errorf("☕ drew no pixels")
	}
	if ink := drawingInk(t, "🇩🇪", 24); ink != 0 {
		t.Errorf("a flag drew %d pixels, want none", ink)
	}
	if ink := drawingInk(t, "🎂", 24); ink == 0 {
		t.Errorf("🎂 drew no pixels")
	}
	// A non-emoji rune without a glyph keeps its box.
	if ink := drawingInk(t, "✓", 24); ink == 0 {
		t.Errorf("✓ drew no pixels, want the box")
	}
}

func drawingInk(t *testing.T, s string, size float64) int {
	t.Helper()
	img := NewCanvas(64, 48, 2)
	TextAt(img, s, 4, 36, size, false, color.Black, Left)
	ink := 0
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			if img.ColorIndexAt(x, y) == 0 {
				ink++
			}
		}
	}
	return ink
}

func TestEmojiFacesAreSafeForConcurrentUse(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			img := NewCanvas(160, 32, 4)
			size := float64(10 + i%4)
			for n := 0; n < 30; n++ {
				Text(img, "Kaffee ☕ 👍🏽 🇩🇪", 2, 22, Style{Size: size, Shrink: true}, 150, Black, Left)
				_ = Measure("☕ 👍🏽", size, false)
				_ = Ellipsize("Kaffee ☕ mit Anna", size, false, 80)
				_, _ = Clean("👨‍👩‍👧 ☕")
			}
		}(i)
	}
	wg.Wait()
}

func TestFallbackUsesNoto(t *testing.T) {
	// A private-use rune is in neither face, so it keeps the .notdef advance.
	// The coffee must differ, otherwise the fallback is not active.
	noto := Measure("☕", 24, false)
	box := Measure("\U000F0000", 24, false)
	if noto <= box {
		t.Errorf("Measure(☕) = %d, notdef = %d, want the Noto advance", noto, box)
	}
	if got, want := drawingInk(t, "☕", 24), drawingInk(t, "\U000F0000", 24); got == want {
		t.Errorf("☕ and the .notdef box both drew %d pixels", got)
	}
	if a, ok := Face(24, false).GlyphAdvance('☕'); !ok || a <= 0 {
		t.Errorf("GlyphAdvance(☕) = %d, %v", a, ok)
	}
}
