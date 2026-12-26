package paperboy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/format"
	"github.com/maehld/paperboy/server/internal/page"
)

// widgetQuery is one widget preview request, resolved against a display type.
type widgetQuery struct {
	profile string
	p       Profile
	req     page.WidgetRequest
}

// widgetArgs reads the query keys arg.<name>; a value that is valid JSON
// (numbers, booleans, lists) keeps its type, everything else is a string.
// A repeated key takes its last value, as a checkbox after its hidden
// "false" input does.
func widgetArgs(q url.Values) map[string]any {
	args := map[string]any{}
	for k, vs := range q {
		name, ok := strings.CutPrefix(k, "arg.")
		if !ok || len(vs) == 0 {
			continue
		}
		raw := vs[len(vs)-1]
		var v any
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			v = raw
		}
		args[name] = v
	}
	return args
}

// parseWidgetQuery resolves display, pixel size and arguments. Without a size
// the widget gets half the display width and height. A text display has no
// widgets; its pages are built from values (ADR 0111, 0125).
func (s *Server) parseWidgetQuery(cfg *Config, pluginName, widgetName string, q url.Values) (widgetQuery, error) {
	var wq widgetQuery
	if !page.ValidName(pluginName) || !page.ValidName(widgetName) {
		return wq, errors.New("invalid plugin or widget name")
	}
	wq.profile = q.Get("display")
	p, ok := cfg.Profiles[wq.profile]
	if !ok {
		return wq, fmt.Errorf("unknown display type %q", wq.profile)
	}
	if p.text() {
		return wq, errors.New("a text display has no widgets; a text page is built from values")
	}
	wq.p = p
	w, h := max(1, p.Width/2), max(1, p.Height/2)
	if q.Get("width") != "" || q.Get("height") != "" {
		var err1, err2 error
		w, err1 = strconv.Atoi(q.Get("width"))
		h, err2 = strconv.Atoi(q.Get("height"))
		if err1 != nil || err2 != nil || w < 1 || h < 1 || w > p.Width || h > p.Height {
			return wq, fmt.Errorf("width and height must be within the display (%dx%d)", p.Width, p.Height)
		}
	}
	d := s.display(cfg, wq.profile, p)
	wq.req = page.WidgetRequest{Plugin: pluginName, Widget: widgetName, Args: widgetArgs(q), Layout: page.LayoutFor(d, w, h)}
	return wq, nil
}

// fetchWidget asks the plugin for one widget, like a page with one cell.
func (s *Server) fetchWidget(ctx context.Context, cfg *Config, wq widgetQuery) page.Result {
	d := s.display(cfg, wq.profile, wq.p)
	levels := d.Levels
	if levels < 2 {
		levels = 2
	}
	b := page.Batch{Levels: levels, Charset: d.Charset, Widgets: []page.WidgetRequest{wq.req},
		Page:         plugin.PageInfo{Title: wq.req.Plugin + "/" + wq.req.Widget, Number: 1, Count: 1, Width: d.Width, Height: d.Height},
		ServerStatus: s.statusSnapshot(cfg, wq.profile, "", selectedDeviceIDsFor(wq.req.Plugin, wq.req.Widget, wq.req.Args), s.now())}
	if out := s.widgets.Fetch(ctx, b); len(out) == 1 {
		return out[0]
	}
	return page.Result{Err: errors.New("no result")}
}

// handleWidget renders one widget of a plugin on its own as a PNG. A failing
// widget is answered with the same notice a page shows in its cell.
func (s *Server) handleWidget(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	wq, err := s.parseWidgetQuery(cfg, r.PathValue("plugin"), r.PathValue("widget"), r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	res := s.fetchWidget(r.Context(), cfg, wq)
	label := wq.req.Plugin + "/" + wq.req.Widget
	if res.Err != nil {
		w.Header().Set("X-Widget-Error", format.FirstLine(res.Err.Error()))
	}
	w.Header().Set("Cache-Control", "no-store")
	levels := wq.p.Levels
	if levels < 2 {
		levels = 2
	}
	writePNG(w, encodePNG(page.WidgetImage(res, wq.req.Layout.Cell.Width, wq.req.Layout.Cell.Height, levels, label)))
}

// widgetFit is the answer of the editor sizing probe (ADR 0280). Values are
// base pixels at text scale 100 % along the requested axis.
type widgetFit struct {
	Min       *int `json:"min,omitempty"`
	Preferred *int `json:"preferred,omitempty"`
}

// handleWidgetFit finds the smallest base-pixel size along the requested axis
// where the widget draws, and the smallest where it reports all content drawn.
// It probes the plugin without caching the trial renders.
func (s *Server) handleWidgetFit(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	q := r.URL.Query()
	axis := q.Get("axis")
	if axis != "height" && axis != "width" {
		http.Error(w, "axis must be width or height", http.StatusBadRequest)
		return
	}
	wq, err := s.parseWidgetQuery(cfg, r.PathValue("plugin"), r.PathValue("widget"), q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	scale := wq.p.TextScale
	if scale <= 0 {
		scale = 1
	}
	axisMax := wq.p.Height
	if axis == "width" {
		axisMax = wq.p.Width
	}
	maxBase := max(1, int(float64(axisMax)/scale))
	for maxBase > 1 && int(math.Round(float64(maxBase)*scale)) > axisMax {
		maxBase--
	}
	for int(math.Round(float64(maxBase+1)*scale)) <= axisMax {
		maxBase++
	}
	d := s.display(cfg, wq.profile, wq.p)
	levels := d.Levels
	if levels < 2 {
		levels = 2
	}
	probed := map[int]page.Result{}
	probe := func(base int) page.Result {
		if res, ok := probed[base]; ok {
			return res
		}
		actual := max(1, int(math.Round(float64(base)*scale)))
		width, height := wq.req.Layout.Cell.Width, wq.req.Layout.Cell.Height
		if axis == "height" {
			height = actual
		} else {
			width = actual
		}
		cell := page.WidgetRequest{Plugin: wq.req.Plugin, Widget: wq.req.Widget, Args: wq.req.Args,
			Layout: page.LayoutFor(d, width, height)}
		b := page.Batch{Levels: levels, Charset: d.Charset, Widgets: []page.WidgetRequest{cell},
			Page:         plugin.PageInfo{Title: wq.req.Plugin + "/" + wq.req.Widget, Number: 1, Count: 1, Width: d.Width, Height: d.Height},
			ServerStatus: s.statusSnapshot(cfg, wq.profile, "", selectedDeviceIDsFor(cell.Plugin, cell.Widget, cell.Args), s.now())}
		out := s.widgets.Probe(r.Context(), b)
		var res page.Result
		if len(out) == 1 {
			res = out[0]
		} else {
			res = page.Result{Err: errors.New("no result")}
		}
		probed[base] = res
		return res
	}
	out := widgetFit{}
	if upper := probe(maxBase); upper.Err == nil {
		lo, hi := 1, maxBase
		for lo < hi {
			mid := (lo + hi) / 2
			if probe(mid).Err == nil {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		minBase := lo
		out.Min = &minBase
		if upper.Complete != nil && *upper.Complete {
			lo, hi = minBase, maxBase
			for lo < hi {
				mid := (lo + hi) / 2
				res := probe(mid)
				if res.Err == nil && res.Complete != nil && *res.Complete {
					hi = mid
				} else {
					lo = mid + 1
				}
			}
			pref := lo
			out.Preferred = &pref
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// ---- widgets page ----

// handleWidgetsPage is the widgets page: the page editor without a page — the
// palette and the inspector of the editor around one widget, its rendered
// preview and the cell to paste into a page (ADR 0055, 0068). The link keeps
// the widget, its size and its args, so a view can be shared. The page offers
// image display types only; text pages are authored in the page editor
// (ADR 0124).
func (s *Server) handleWidgetsPage(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	q := r.URL.Query()
	version, goVersion := editorVersion(cfg)
	v := editorPageView{Version: version, GoVersion: goVersion, WidgetsPage: true,
		Nav:        navFor("Playground"),
		Breadcrumb: crumbPath(crumb{Label: "Playground"}),
	}
	display, fellBack := playgroundDisplay(cfg, q.Get("display"))
	switch {
	case display == "" && len(displayNames(cfg)) == 0:
		v.Error = "no display type is configured; add one under displays/"
		renderEditorPage(w, v, http.StatusBadRequest)
		return
	case display == "":
		// Every configured display type is a text display: the Playground has
		// no widgets to offer (ADR 0124).
		v.NoImageDisplay = true
		renderEditorPage(w, v, http.StatusOK)
		return
	}
	v.Display = display
	v.TextFallback = fellBack
	p := cfg.Profiles[display]
	// The display type switch keeps the widget, its size and its args, so
	// changing the display type does not drop the cell (issue #171).
	link := widgetLinkParams(q)
	for _, n := range imageDisplayNames(cfg) {
		link.Set("display", n)
		v.Displays = append(v.Displays, displayLink{Name: n, Selected: n == display,
			URL: "/ui/playground?" + link.Encode()})
	}
	width, height := 0, 0
	if q.Get("width") != "" || q.Get("height") != "" {
		w, errW := strconv.Atoi(q.Get("width"))
		h, errH := strconv.Atoi(q.Get("height"))
		if errW == nil && errH == nil && w >= 1 && h >= 1 && w <= p.Width && h <= p.Height {
			width, height = w, h
		}
	}
	v.Data = widgetsStateData(cfg, display, p, q.Get("widget"), width, height, widgetArgValues(q))
	renderEditorPage(w, v, http.StatusOK)
}

// playgroundDisplay picks the display type of the Playground: the requested
// image type, else the first image type. A requested text type falls back and
// asks for the notice that names the page editor (ADR 0124).
func playgroundDisplay(cfg *Config, requested string) (name string, fellBack bool) {
	if p, ok := cfg.Profiles[requested]; ok && !p.text() {
		return requested, false
	}
	names := imageDisplayNames(cfg)
	if len(names) == 0 {
		return "", false
	}
	if p, ok := cfg.Profiles[requested]; ok && p.text() {
		fellBack = true
	}
	return names[0], fellBack
}

// widgetArgValues reads the non-empty arg.<name> values the operator chose for
// one widget; empty fields keep the default and a repeated key takes its last
// value (checkbox after its hidden "false").
func widgetArgValues(q url.Values) map[string]string {
	out := map[string]string{}
	for k, vs := range q {
		name, ok := strings.CutPrefix(k, "arg.")
		if !ok || len(vs) == 0 {
			continue
		}
		raw := strings.TrimSpace(vs[len(vs)-1])
		if raw == "" {
			continue
		}
		out[name] = raw
	}
	return out
}

// widgetLinkParams collects what the widgets page link carries besides the
// display type: the widget, its pixel size and its args. The display type
// switch and `updateURL` in the script use it, so a switched or edited view
// keeps the preview size.
func widgetLinkParams(q url.Values) url.Values {
	out := url.Values{}
	for _, k := range []string{"widget", "width", "height"} {
		if v := strings.TrimSpace(q.Get(k)); v != "" {
			out.Set(k, v)
		}
	}
	for name, raw := range widgetArgValues(q) {
		out.Set("arg."+name, raw)
	}
	return out
}
