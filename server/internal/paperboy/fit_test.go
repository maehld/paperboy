package paperboy

import (
	"encoding/json"
	"image"
	"net/http"
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
)

// fitPlugin draws Box between 20 × 10 and all content at 60 × 30.
type fitPlugin struct{}

func (fitPlugin) Describe() plugin.Description {
	return plugin.Description{Widgets: []plugin.WidgetInfo{{Widget: "box", Title: "Box", Kinds: []string{plugin.KindImage}}}}
}
func (fitPlugin) Configure(plugin.Values, *plugin.Request) error { return nil }
func (fitPlugin) Render(*plugin.Request, plugin.WidgetRequest, *image.Paletted) error {
	return nil
}
func (fitPlugin) RenderFit(_ *plugin.Request, w plugin.WidgetRequest, _ *image.Paletted) (bool, bool, error) {
	c := w.Layout.Cell
	if c.Width < 20 || c.Height < 10 {
		return false, false, plugin.TooSmall(w)
	}
	return c.Width >= 60 && c.Height >= 30, true, nil
}

func TestWidgetFitEndpoint(t *testing.T) {
	s, _ := testServer(t)
	s.config().Profiles["fit"] = Profile{Width: 200, Height: 100, Levels: 2}
	s.widgets.Builtin["fit"] = fitPlugin{}

	for _, tc := range []struct {
		path           string
		min, preferred int
	}{
		{"/api/widget/fit/box/fit?display=fit&width=80&height=40&axis=height", 10, 30},
		{"/api/widget/fit/box/fit?display=fit&width=80&height=40&axis=width", 20, 60},
	} {
		rec := preview(t, s, tc.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.path, rec.Code, rec.Body)
		}
		var got widgetFit
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Min == nil || *got.Min != tc.min || got.Preferred == nil || *got.Preferred != tc.preferred {
			t.Errorf("%s = %+v, want min %d preferred %d", tc.path, got, tc.min, tc.preferred)
		}
	}
	// A widget too small even at the display size has no measured value.
	s.config().Profiles["tiny"] = Profile{Width: 10, Height: 10, Levels: 2}
	rec := preview(t, s, "/api/widget/fit/box/fit?display=tiny&width=10&height=10&axis=height")
	if rec.Code != http.StatusOK {
		t.Fatalf("tiny: %d %s", rec.Code, rec.Body)
	}
	var none widgetFit
	if err := json.Unmarshal(rec.Body.Bytes(), &none); err != nil {
		t.Fatal(err)
	}
	if none.Min != nil || none.Preferred != nil {
		t.Errorf("tiny widget reported %+v", none)
	}
	for _, bad := range []string{
		"/api/widget/fit/box/fit?display=fit&axis=diagonal",
		"/api/widget/fit/box/fit?display=fit&width=80&height=40",
	} {
		if rec := preview(t, s, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
}
