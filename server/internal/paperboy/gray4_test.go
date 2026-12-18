package paperboy

import (
	"bytes"
	"image"
	"image/color"
	"net/http"
	"testing"
)

func TestEncodeGray4LevelsAndPacking(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 2))
	shades := []color.NRGBA{
		{0, 0, 0, 255},       // level 0 black
		{85, 85, 85, 255},    // level 1 dark gray
		{170, 170, 170, 255}, // level 2 light gray
		{255, 255, 255, 255}, // level 3 white
		{42, 42, 42, 255},    // below 43: black
		{43, 43, 43, 255},    // at 43: dark gray
		{128, 128, 128, 255}, // at 128: light gray
		{213, 213, 213, 255}, // at 213: white
	}
	for x, c := range shades {
		img.SetNRGBA(x, 0, c)
		img.SetNRGBA(x, 1, c)
	}
	got, err := encodeGray4(img)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("len = %d, want 4 bytes (stride 2 * rows 2)", len(got))
	}
	// Pixels 0..3: 0,1,2,3 -> 00 01 10 11 = 0x1b.
	// Pixels 4..7: 0,1,2,3 -> 00 01 10 11 = 0x1b.
	if got[0] != 0x1b || got[1] != 0x1b || got[2] != 0x1b || got[3] != 0x1b {
		t.Fatalf("packed bytes = %x, want 1b 1b 1b 1b", got)
	}
}

func TestEncodeGray4PadsPartialByte(t *testing.T) {
	img := image.NewPaletted(image.Rect(0, 0, 5, 1), color.Palette{
		color.Gray{0}, color.Gray{255}})
	for i := range img.Pix {
		img.Pix[i] = 1
	}
	img.SetColorIndex(0, 0, 0)
	got, err := encodeGray4(img)
	if err != nil {
		t.Fatal(err)
	}
	// 5 pixels use 2 bytes; the trailing three bits stay zero.
	if len(got) != 2 || got[0] != 0x3f || got[1] != 0xc0 {
		t.Fatalf("got %x, want 3f c0", got)
	}
}

func TestGray4PageIs96KiB(t *testing.T) {
	img := image.NewPaletted(image.Rect(0, 0, 800, 480), color.Palette{
		color.Gray{0}, color.Gray{85}, color.Gray{170}, color.Gray{255}})
	for y := 0; y < 480; y++ {
		for x := 0; x < 800; x++ {
			img.SetColorIndex(x, y, uint8(y/120))
		}
	}
	got, err := encodeGray4(img)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 800*480/4 {
		t.Fatalf("len = %d, want %d", len(got), 800*480/4)
	}
	// Row 0 is black (0), row 120 is dark gray (0x55), row 240 is light gray
	// (0xaa) and row 360 is white (0xff).
	stride := 800 / 4
	for _, tc := range []struct {
		row  int
		want byte
	}{{0, 0x00}, {120, 0x55}, {240, 0xaa}, {360, 0xff}} {
		if got[tc.row*stride] != tc.want || got[tc.row*stride+stride-1] != tc.want {
			t.Errorf("row %d = %x..%x, want %x", tc.row, got[tc.row*stride], got[tc.row*stride+stride-1], tc.want)
		}
	}
}

func TestRenderedImageAsGray4(t *testing.T) {
	s, _ := testServer(t)
	img := image.NewPaletted(image.Rect(0, 0, 20, 10), color.Palette{
		color.Gray{0}, color.Gray{85}, color.Gray{170}, color.Gray{255}})
	for y := 0; y < 10; y++ {
		for x := 0; x < 20; x++ {
			img.SetColorIndex(x, y, uint8(x/5))
		}
	}
	data := encodePNG(img)
	s.rendered["small/eins"] = &renderedPage{data: data, hash: hashBytes(data)}
	planDevice(t, s) // the download needs a device key (ADR 0097)

	rec := fetchImage(t, s, "/pages/small/eins/"+hashBytes(data)+".png?format=gray4")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("gray4 response: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	want, err := encodeGray4(img)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rec.Body.Bytes(), want) || rec.Header().Get("Content-Length") != "50" {
		t.Fatalf("body = %x, header %q, want %x", rec.Body.Bytes(), rec.Header().Get("Content-Length"), want)
	}

	// Without the parameter the same URL stays a PNG for browsers.
	rec = fetchImage(t, s, "/pages/small/eins/"+hashBytes(data)+".png")
	if rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("plain response: %q", rec.Header().Get("Content-Type"))
	}
}
