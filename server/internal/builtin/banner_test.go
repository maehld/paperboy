package builtin

import (
	"errors"
	"image"
	"math"
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

func bannerWidget(w, h, padding int, args map[string]any) plugin.WidgetRequest {
	return plugin.WidgetRequest{
		Widget: "banner",
		Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: w, Height: h},
			PaddingPx: padding,
			BodyPx:    16,
		},
		Args: args,
	}
}

func renderBanner(t *testing.T, img *image.Paletted, w, h, padding int, args map[string]any) {
	t.Helper()
	req := &plugin.Request{Language: "en"}
	if err := (Plugin{}).Render(req, bannerWidget(w, h, padding, args), img); err != nil {
		t.Fatalf("banner: %v", err)
	}
}

func bannerInkBox(img *image.Paletted) (box image.Rectangle, dark int) {
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) != 0 {
				continue
			}
			dark++
			if dark == 1 {
				box = image.Rect(x, y, x, y)
				continue
			}
			if x < box.Min.X {
				box.Min.X = x
			}
			if y < box.Min.Y {
				box.Min.Y = y
			}
			if x > box.Max.X {
				box.Max.X = x
			}
			if y > box.Max.Y {
				box.Max.Y = y
			}
		}
	}
	return box, dark
}

func TestBannerDescribed(t *testing.T) {
	for _, w := range (Plugin{}).Describe().Widgets {
		if w.Widget != "banner" {
			continue
		}
		title, ok := w.Args["title"]
		if !ok || !title.Required {
			t.Errorf("banner title arg: %+v", title)
		}
		if _, ok := w.Args["emoji"]; !ok {
			t.Error("banner has no emoji arg")
		}
		if _, ok := w.Args["subtitle"]; !ok {
			t.Error("banner has no subtitle arg")
		}
		if inv, ok := w.Args["invert"]; !ok || inv.Default != false {
			t.Errorf("banner invert arg: %+v", inv)
		}
		full := false
		for _, s := range w.Sizes {
			if s.Columns == 6 && s.Rows == 8 {
				full = true
			}
		}
		if !full {
			t.Errorf("banner sizes do not include 6x8: %+v", w.Sizes)
		}
		return
	}
	t.Fatal("banner is not described")
}

func TestBannerEmojiOnlyFitsAShortCell(t *testing.T) {
	img := render.NewCanvas(100, 12, 2)
	renderBanner(t, img, 100, 12, 0, map[string]any{"emoji": "🎂"})
	if _, dark := bannerInkBox(img); dark == 0 {
		t.Fatal("the emoji drew no ink")
	}
}

func TestBannerFitsAnEmojiToTheCell(t *testing.T) {
	img := render.NewCanvas(200, 150, 2)
	renderBanner(t, img, 200, 150, 0, map[string]any{"emoji": "🎂"})
	box, dark := bannerInkBox(img)
	if dark == 0 {
		t.Fatal("the emoji drew no ink")
	}
	if box.Dx()+1 < 120 || box.Dy()+1 < 135 {
		t.Fatalf("the emoji is too small: %dx%d in a 200x150 cell", box.Dx()+1, box.Dy()+1)
	}
	cx := float64(box.Min.X+box.Max.X) / 2
	cy := float64(box.Min.Y+box.Max.Y) / 2
	if math.Abs(cx-99.5) > 2 || math.Abs(cy-74.5) > 2 {
		t.Errorf("the emoji is not centered: box %v", box)
	}
}

func TestBannerDrawsEmojiTitleAndSubtitle(t *testing.T) {
	img := render.NewCanvas(400, 300, 2)
	renderBanner(t, img, 400, 300, 8, map[string]any{
		"emoji": "🎂", "title": "Happy Birthday", "subtitle": "Anna"})
	box, dark := bannerInkBox(img)
	if dark == 0 {
		t.Fatal("the banner drew no ink")
	}
	if box.Dx()+1 < 100 || box.Dy()+1 < 100 {
		t.Fatalf("the banner content is tiny: %v", box)
	}
	// Nothing may enter the padding.
	inner := img.Rect.Inset(8)
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if image.Pt(x, y).In(inner) {
				continue
			}
			if img.ColorIndexAt(x, y) == 0 {
				t.Fatalf("ink in the padding at (%d, %d)", x, y)
			}
		}
	}
	// Emoji on top, text below: the widest ink of the lower half is text,
	// and ink appears in both halves.
	top, bottom := 0, 0
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) != 0 {
				continue
			}
			if y < img.Rect.Min.Y+img.Rect.Dy()/2 {
				top++
			} else {
				bottom++
			}
		}
	}
	if top == 0 || bottom == 0 {
		t.Errorf("emoji and text must both draw: top=%d bottom=%d", top, bottom)
	}
}

func TestBannerInvertDrawsWhiteOnBlack(t *testing.T) {
	img := render.NewCanvas(240, 140, 2)
	renderBanner(t, img, 240, 140, 8, map[string]any{
		"emoji": "🎉", "title": "Party", "subtitle": "Today", "invert": true})
	white := uint8(len(img.Palette) - 1)
	if got := img.ColorIndexAt(0, 0); got != 0 {
		t.Errorf("corner index = %d, want the black background", got)
	}
	light := 0
	for _, v := range img.Pix {
		if v == white {
			light++
		}
	}
	if light == 0 {
		t.Fatal("invert drew no white ink")
	}
}

func TestBannerDropsUnsupportedEmoji(t *testing.T) {
	withFlag := render.NewCanvas(240, 120, 2)
	renderBanner(t, withFlag, 240, 120, 8, map[string]any{"emoji": "🇩🇪", "title": "Hallo"})
	without := render.NewCanvas(240, 120, 2)
	renderBanner(t, without, 240, 120, 8, map[string]any{"title": "Hallo"})
	if _, dark := bannerInkBox(withFlag); dark == 0 {
		t.Fatal("the title drew no ink")
	}
	for i := range withFlag.Pix {
		if withFlag.Pix[i] != without.Pix[i] {
			t.Fatalf("an unsupported emoji changed the layout at pixel %d", i)
		}
	}
}

func TestBannerShrinksAndEllipsizesWideText(t *testing.T) {
	img := render.NewCanvas(100, 40, 2)
	renderBanner(t, img, 100, 40, 4, map[string]any{
		"title": "Happy Birthday to a Very Long Name", "subtitle": "Many guests"})
	box, dark := bannerInkBox(img)
	if dark == 0 {
		t.Fatal("the banner drew no ink")
	}
	if !box.In(img.Rect.Inset(4)) {
		t.Errorf("the text left the padding: %v", box)
	}
}

func TestBannerFitsMultilineText(t *testing.T) {
	img := render.NewCanvas(240, 140, 2)
	renderBanner(t, img, 240, 140, 8, map[string]any{
		"title": "Happy\\nBirthday", "subtitle": "Anna"})
	if _, dark := bannerInkBox(img); dark == 0 {
		t.Fatal("multiline banner drew no ink")
	}
}

func TestBannerTooSmall(t *testing.T) {
	req := &plugin.Request{Language: "en"}
	w := bannerWidget(10, 10, 8, map[string]any{"title": "x"})
	if err := (Plugin{}).Render(req, w, render.NewCanvas(10, 10, 2)); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("a 10x10 cell: error = %v, want ErrTooSmall", err)
	}
	img := render.NewCanvas(100, 4, 2)
	if err := (Plugin{}).Render(req, bannerWidget(100, 4, 0, map[string]any{"title": "x"}), img); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("a 100x4 cell: error = %v, want ErrTooSmall", err)
	}
}
