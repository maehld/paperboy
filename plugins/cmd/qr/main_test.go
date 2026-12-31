package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	qrcode "rsc.io/qr"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

func testRequest(widget string, args map[string]any, width, height int) (*plugin.Request, plugin.WidgetRequest) {
	req := &plugin.Request{
		Language: "de", Timezone: "Europe/Berlin", Now: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC),
		Levels: 4, Page: plugin.PageInfo{Width: width, Height: height},
	}
	w := plugin.WidgetRequest{
		Widget: widget, Args: args,
		Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: width, Height: height},
			PaddingPx: 8, RulePx: 1, BodyPx: 16,
		},
	}
	return req, w
}

func grayAt(img *image.Paletted, x, y int) uint8 {
	return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y
}

func inkBounds(img *image.Paletted) (image.Rectangle, int) {
	box := image.Rectangle{}
	ink := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if grayAt(img, x, y) == 0 {
				ink++
				pt := image.Pt(x, y)
				if box.Empty() {
					box = image.Rectangle{Min: pt, Max: pt.Add(image.Pt(1, 1))}
				} else {
					box = box.Union(image.Rectangle{Min: pt, Max: pt.Add(image.Pt(1, 1))})
				}
			}
		}
	}
	return box, ink
}

func TestDescribe(t *testing.T) {
	d := (qrPlugin{}).Describe()
	if d.Title == "" || d.Version != version() {
		t.Fatalf("description: %+v", d)
	}
	want := map[string][]string{
		"text":    {"text", "label", "ec"},
		"url":     {"url", "label", "ec"},
		"wifi":    {"ssid", "password", "security", "hidden", "label", "ec"},
		"contact": {"name", "org", "title", "phone", "email", "url", "label", "ec"},
	}
	if len(d.Widgets) != len(want) {
		t.Fatalf("widgets: %+v", d.Widgets)
	}
	for _, w := range d.Widgets {
		keys, ok := want[w.Widget]
		if !ok {
			t.Errorf("unexpected widget %q", w.Widget)
			continue
		}
		if len(w.Args) != len(keys) {
			t.Errorf("%s: args %v, want %v", w.Widget, w.Args, keys)
		}
		for _, k := range keys {
			if _, ok := w.Args[k]; !ok {
				t.Errorf("%s: missing arg %q", w.Widget, k)
			}
		}
		if len(w.Kinds) != 1 || w.Kinds[0] != plugin.KindImage {
			t.Errorf("%s: kinds %v", w.Widget, w.Kinds)
		}
		delete(want, w.Widget)
	}
}

func TestWifiPayload(t *testing.T) {
	cases := []struct {
		ssid, password, security string
		hidden                   bool
		want                     string
	}{
		{"Gaeste", "willkommen", "WPA", false, "WIFI:T:WPA;S:Gaeste;P:willkommen;;"},
		{`Cafe;Bar`, `a:b,c"d\e`, "WPA", false, `WIFI:T:WPA;S:Cafe\;Bar;P:a\:b\,c\"d\\e;;`},
		{"Old", "secret", "WEP", true, "WIFI:T:WEP;S:Old;P:secret;H:true;;"},
		{"Open", "", "nopass", false, "WIFI:T:nopass;S:Open;;"},
	}
	for _, c := range cases {
		if got := wifiPayload(c.ssid, c.password, c.security, c.hidden); got != c.want {
			t.Errorf("%s: got %q, want %q", c.ssid, got, c.want)
		}
	}
}

func TestVcardPayload(t *testing.T) {
	got := vcardPayload(contact{
		name: "Anna Beispiel", org: "Paperboy", title: "Dev", phone: "+49 170 1234567",
		email: "anna@example.com", url: "https://example.com",
	})
	want := "BEGIN:VCARD\r\n" +
		"VERSION:3.0\r\n" +
		"N:Anna Beispiel;;;;\r\n" +
		"FN:Anna Beispiel\r\n" +
		"ORG:Paperboy\r\n" +
		"TITLE:Dev\r\n" +
		"TEL;TYPE=CELL:+49 170 1234567\r\n" +
		"EMAIL:anna@example.com\r\n" +
		"URL:https://example.com\r\n" +
		"END:VCARD\r\n"
	if got != want {
		t.Errorf("vcard:\n%q\nwant\n%q", got, want)
	}
	minimal := vcardPayload(contact{name: "A;B,C\\D\nE"})
	wantMin := "BEGIN:VCARD\r\nVERSION:3.0\r\nN:A\\;B\\,C\\\\D\\nE;;;;\r\nFN:A\\;B\\,C\\\\D\\nE\r\nEND:VCARD\r\n"
	if minimal != wantMin {
		t.Errorf("escaped vcard = %q, want %q", minimal, wantMin)
	}
}

func TestArgsFor(t *testing.T) {
	good := []struct {
		widget string
		args   map[string]any
		text   string
		label  string
		ec     qrcode.Level
	}{
		{"text", map[string]any{"text": "hallo", "label": " Text ", "ec": "H"}, "hallo", "Text", qrcode.H},
		{"url", map[string]any{"url": "https://example.com"}, "https://example.com", "", qrcode.M},
		{"wifi", map[string]any{"ssid": "Gaeste", "password": "willkommen"}, "WIFI:T:WPA;S:Gaeste;P:willkommen;;", "", qrcode.M},
		{"wifi", map[string]any{"ssid": "Open", "security": "nopass"}, "WIFI:T:nopass;S:Open;;", "", qrcode.M},
		{"contact", map[string]any{"name": " Anna ", "email": " a@b.de "}, "BEGIN:VCARD\r\nVERSION:3.0\r\nN:Anna;;;;\r\nFN:Anna\r\nEMAIL:a@b.de\r\nEND:VCARD\r\n", "", qrcode.M},
	}
	for _, c := range good {
		req, w := testRequest(c.widget, c.args, 300, 200)
		_ = req
		got, err := argsFor(w)
		if err != nil {
			t.Errorf("%s %v: %v", c.widget, c.args, err)
			continue
		}
		if got.text != c.text || got.label != c.label || got.ec != c.ec {
			t.Errorf("%s %v = %+v", c.widget, c.args, got)
		}
	}

	bad := []struct {
		widget string
		args   map[string]any
		want   string
	}{
		{"text", map[string]any{}, "text is required"},
		{"text", map[string]any{"text": "  "}, "text: empty"},
		{"url", map[string]any{"url": ""}, "url: empty"},
		{"wifi", map[string]any{}, "ssid is required"},
		{"wifi", map[string]any{"ssid": ""}, "ssid: empty"},
		{"wifi", map[string]any{"ssid": "x"}, "password is required"},
		{"wifi", map[string]any{"ssid": "x", "security": "nopass", "password": "p"}, "password must be empty"},
		{"wifi", map[string]any{"ssid": "x", "security": "WPA3"}, "is not one of"},
		{"contact", map[string]any{}, "name is required"},
		{"contact", map[string]any{"name": " "}, "name: empty"},
		{"text", map[string]any{"text": "x", "ec": "Z"}, "is not one of"},
		{"text", map[string]any{"text": "x", "extra": 1}, "unknown keys: extra"},
	}
	for _, c := range bad {
		_, w := testRequest(c.widget, c.args, 300, 200)
		_, err := argsFor(w)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %v: err %v, want %q", c.widget, c.args, err, c.want)
		}
	}
	_, w := testRequest("nope", nil, 300, 200)
	if _, err := argsFor(w); !errors.Is(err, plugin.ErrUnknownWidget) {
		t.Errorf("unknown widget: %v", err)
	}
}

func TestRenderAllWidgets(t *testing.T) {
	cases := map[string]map[string]any{
		"text":    {"text": "Hallo Paperboy!", "label": "Text"},
		"url":     {"url": "https://github.com/maehld/paperboy", "label": "paperboy"},
		"wifi":    {"ssid": "Gaeste", "password": "willkommen", "label": "WLAN"},
		"contact": {"name": "Anna Beispiel", "phone": "+49 170 1234567", "email": "anna@example.com", "label": "Kontakt"},
	}
	for _, levels := range []int{2, 4, 16} {
		for widget, args := range cases {
			req, w := testRequest(widget, args, 400, 240)
			img := render.NewCanvas(400, 240, levels)
			complete, known, err := (qrPlugin{}).RenderFit(req, w, img)
			if err != nil {
				t.Fatalf("%s levels %d: %v", widget, levels, err)
			}
			if !known || !complete {
				t.Errorf("%s levels %d: known=%v complete=%v", widget, levels, known, complete)
			}
			box, ink := inkBounds(img)
			if ink == 0 || box.Empty() {
				t.Errorf("%s levels %d drew nothing", widget, levels)
			}
			if grayAt(img, 0, 0) != 255 {
				t.Errorf("%s levels %d: corner is not white", widget, levels)
			}
			if err := (qrPlugin{}).Render(req, w, render.NewCanvas(400, 240, levels)); err != nil {
				t.Errorf("%s levels %d Render: %v", widget, levels, err)
			}
		}
	}
}

func TestQRGeometryAndQuietZone(t *testing.T) {
	req, w := testRequest("text", map[string]any{"text": "A"}, 200, 200)
	img := render.NewCanvas(200, 200, 2)
	complete, known, err := (qrPlugin{}).RenderFit(req, w, img)
	if err != nil || !known || !complete {
		t.Fatalf("RenderFit: complete=%v known=%v err=%v", complete, known, err)
	}
	code, err := qrcode.Encode("A", qrcode.M)
	if err != nil {
		t.Fatal(err)
	}
	box, _ := inkBounds(img)
	side := box.Dx()
	if box.Dy() != side {
		t.Fatalf("ink box %v is not square", box)
	}
	if side%code.Size != 0 {
		t.Fatalf("ink side %d is not a whole number of %d modules", side, code.Size)
	}
	module := side / code.Size
	if module < minModulePx {
		t.Fatalf("module size %d below minimum", module)
	}
	// The black box sits inside the quiet zone and is centred in the cell.
	quiet := module * quietModules
	if box.Min.X < quiet || box.Min.Y < quiet || box.Max.X > 200-quiet || box.Max.Y > 200-quiet {
		t.Errorf("ink box %v leaves no %d px quiet zone", box, quiet)
	}
	wantMin := (200 - (code.Size+2*quietModules)*module) / 2
	if box.Min.X-quiet < wantMin-1 || box.Min.X-quiet > wantMin+1 {
		t.Errorf("code x = %d, want about %d", box.Min.X-quiet, wantMin)
	}
	// Every module matches the encoded matrix.
	topLeft := image.Pt(box.Min.X, box.Min.Y)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			g := grayAt(img, topLeft.X+x*module+module/2, topLeft.Y+y*module+module/2)
			if got := g == 0; got != code.Black(x, y) {
				t.Fatalf("module (%d,%d) = %v, want %v", x, y, got, code.Black(x, y))
			}
		}
	}
}

func TestLabelDropsBeforeTheCodeShrinks(t *testing.T) {
	// A version 1 code with quiet zone takes 29 modules. At 62 px high and
	// module size 2 it fits without a label; the label would leave too little
	// height.
	req, w := testRequest("text", map[string]any{"text": "A", "label": "Caption"}, 100, 62)
	w.Layout.PaddingPx = 0
	img := render.NewCanvas(100, 62, 2)
	complete, known, err := (qrPlugin{}).RenderFit(req, w, img)
	if err != nil {
		t.Fatalf("RenderFit: %v", err)
	}
	if !known || complete {
		t.Errorf("known=%v complete=%v, want known without the label", known, complete)
	}
	code, err := qrcode.Encode("A", qrcode.M)
	if err != nil {
		t.Fatal(err)
	}
	box, _ := inkBounds(img)
	if want := code.Size * 2; box.Dy() != want {
		t.Errorf("code height %d, want %d (symbol at 2 px per module)", box.Dy(), want)
	}
}

func TestLabelEllipsizedIsNotComplete(t *testing.T) {
	req, w := testRequest("text", map[string]any{"text": "A", "label": strings.Repeat("long caption ", 20)}, 90, 100)
	img := render.NewCanvas(90, 100, 2)
	complete, known, err := (qrPlugin{}).RenderFit(req, w, img)
	if err != nil || !known {
		t.Fatalf("RenderFit: known=%v err=%v", known, err)
	}
	if complete {
		t.Error("a truncated label must report complete=false")
	}
	if _, ink := inkBounds(img); ink == 0 {
		t.Error("nothing drawn")
	}
}

func TestRenderErrors(t *testing.T) {
	_, small := testRequest("text", map[string]any{"text": "A"}, 40, 40)
	if err := (qrPlugin{}).Render(nil, small, render.NewCanvas(40, 40, 2)); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("too small: %v", err)
	}
	_, long := testRequest("text", map[string]any{"text": strings.Repeat("a", 4000)}, 400, 400)
	if err := (qrPlugin{}).Render(nil, long, render.NewCanvas(400, 400, 2)); err == nil || errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("too long: %v", err)
	}
}

func TestRenderViaProtocol(t *testing.T) {
	req, base := testRequest("text", map[string]any{"text": "Hallo", "label": "Text"}, 400, 240)
	req.Action, req.Levels = plugin.ActionRender, 4
	req.Widgets = []plugin.WidgetRequest{
		base,
		func() plugin.WidgetRequest {
			w := base
			w.Widget = "url"
			w.Args = map[string]any{"url": "https://example.com"}
			return w
		}(),
		func() plugin.WidgetRequest {
			w := base
			w.Widget = "wifi"
			w.Args = map[string]any{"ssid": "Gaeste", "password": "willkommen"}
			return w
		}(),
		func() plugin.WidgetRequest {
			w := base
			w.Widget = "contact"
			w.Args = map[string]any{"name": "Anna Beispiel"}
			return w
		}(),
	}
	m := plugin.Handle(qrPlugin{}, req)
	if m.Error != "" || len(m.Widgets) != 4 {
		t.Fatalf("%+v", m)
	}
	for i, res := range m.Widgets {
		if res.Error != "" || len(res.PNG) == 0 {
			t.Fatalf("widget %d: %+v", i, res)
		}
		if res.Complete == nil || !*res.Complete {
			t.Errorf("widget %d: complete=%v", i, res.Complete)
		}
		img, err := png.Decode(bytes.NewReader(res.PNG))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != 400 || img.Bounds().Dy() != 240 {
			t.Errorf("widget %d: size %v", i, img.Bounds())
		}
	}
}
