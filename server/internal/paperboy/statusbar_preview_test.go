package paperboy

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	"github.com/maehld/paperboy/server/internal/builtin"
	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/reading"
)

// TestWriteStatusBarPreviews writes the three messages from issue #556 with the
// real renderer. It skips unless PREVIEW_DIR is set.
func TestWriteStatusBarPreviews(t *testing.T) {
	dir := os.Getenv("PREVIEW_DIR")
	if dir == "" {
		t.Skip("set PREVIEW_DIR")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 3, 7, 58, 0, 0, time.UTC)
	pct := 18.0
	status := &plugin.ServerStatus{CurrentDeviceStatus: &plugin.DeviceStatus{
		ID: "sticky", Display: "e1001", Status: "ok", Power: "battery",
		Battery: &plugin.BatteryStatus{Percent: &pct, Volts: 3.45, Level: "warn"},
		Readings: map[string]plugin.Reading{
			reading.Temperature: {Value: 21.5, Taken: now},
			reading.Humidity:    {Value: 45, Taken: now},
		},
	}}
	ctx := func() page.Context { return page.Context{Now: now, Page: 2, Pages: 3, ServerStatus: status} }
	stale := ctx()
	battery := ctx()
	battery.Message, battery.MessageKind = "Akku schwach – bitte laden – noch 12 h", "battery"
	action := ctx()
	action.Message, action.MessageKind = "Aktion fehlgeschlagen: calendar", "action"
	for _, tc := range []struct {
		name          string
		ctx           page.Context
		stale         bool
		width, height int
	}{
		{"stale.png", stale, true, 800, 480},
		{"battery.png", battery, false, 800, 480},
		{"action.png", action, false, 800, 480},
		{"action-narrow.png", action, false, 400, 300},
	} {
		tmpl, err := page.Parse(strings.NewReader(previewPage))
		if err != nil {
			t.Fatal(err)
		}
		d := page.Display{Width: tc.width, Height: tc.height, Levels: 4, PPI: 125, Language: "de", Timezone: time.UTC,
			StatusBar: &page.StatusBar{Height: 24, Temperature: true, Humidity: true, Clock: "time", Battery: true}}
		tc.ctx.Widgets = previewSource(t, now, status, tc.stale)
		img, err := tmpl.RenderImage(d, tc.ctx)
		if err != nil {
			t.Fatal(err)
		}
		writePreview(t, filepath.Join(dir, tc.name), img)
	}
}

const previewPage = `
title: Übersicht
kind: image
grid: [6, 8]
style: { padding: 4.5, rule: 0.6, divider: 0.6 }
cells:
  - { at: [0, 0], span: [6, 2], widget: calendar/agenda }
  - { at: [0, 2], span: [3, 3], widget: weather/current }
  - { at: [3, 2], span: [3, 3], widget: energy/flow }
  - { at: [0, 5], span: [6, 3], widget: news/feed }
`

func previewSource(t *testing.T, now time.Time, status *plugin.ServerStatus, stale bool) page.WidgetSource {
	labels := map[string]string{
		"calendar/agenda": "Agenda",
		"weather/current": "Wetter",
		"energy/flow":     "Energie",
		"news/feed":       "Nachrichten",
	}
	return func(b page.Batch) []page.Result {
		out := make([]page.Result, len(b.Widgets))
		for i, w := range b.Widgets {
			img := render.NewCanvas(w.Width, w.Height, b.Levels)
			if w.Plugin == builtin.Name && w.Widget == "status-bar" {
				req := &plugin.Request{Language: "de", Timezone: "UTC", Now: now, Page: b.Page, ServerStatus: status}
				if err := (builtin.Plugin{}).Render(req, plugin.WidgetRequest{
					Widget: w.Widget, Width: w.Width, Height: w.Height, Style: w.Style, Args: w.Args,
				}, img); err != nil {
					t.Errorf("status bar: %v", err)
				}
				out[i] = page.Result{Image: img}
				continue
			}
			render.FillColor(img, img.Rect.Inset(1), color.Gray{Y: 238})
			render.Text(img, labels[w.Plugin+"/"+w.Widget], img.Rect.Min.X+10, img.Rect.Min.Y+img.Rect.Dy()/2+6,
				render.Style{Size: min(22, float64(img.Rect.Dy())/4), Bold: true, Shrink: true},
				img.Rect.Dx()-20, color.Black, render.Left)
			out[i] = page.Result{Image: img, Stale: stale && w.Plugin == "calendar"}
		}
		return out
	}
}

func writePreview(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
