// Command layout-spike renders the layout-engine spike of issue #592.
//
// It reads a page spec, asks a running mock instance for every widget's
// declared sizes, and writes temporary pages for a shelf layout and a treemap
// layout. It also renders the page as it is today and a hand-tuned fixed page
// from the spec. The output is a report with the four views per display type.
//
// The command changes no shipped behavior. Start a mock instance first:
//
//	./scripts/screenshots.sh -serve -keep
//
// Then copy the pages of the instance under test into that instance and run:
//
//	go run ./server/cmd/layout-spike -base http://127.0.0.1:PORT \
//	  -instance /tmp/paperboy-screenshots-XXXX/instance -spec server/cmd/layout-spike/pages.yaml
//
// The temporary pages are written into the mock instance only.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/layout"
	"go.yaml.in/yaml/v3"
)

const (
	gridSize    = 80   // both axes of the temporary auto pages
	defaultText = 16.0 // points
)

type spec struct {
	Displays []string   `yaml:"displays"`
	Pages    []pageSpec `yaml:"pages"`
}

type pageSpec struct {
	Name   string               `yaml:"name"`
	Title  string               `yaml:"title"`
	Blocks []blockSpec          `yaml:"blocks"`
	Fixed  map[string]fixedSpec `yaml:"fixed"`
}

type blockSpec struct {
	Widget     string         `yaml:"widget"`
	Args       map[string]any `yaml:"args,omitempty"`
	Shape      string         `yaml:"shape,omitempty"`
	Weight     float64        `yaml:"weight,omitempty"`
	Optional   bool           `yaml:"optional,omitempty"`
	Size       *[2]int        `yaml:"size,omitempty"`
	Min        *[2]float64    `yaml:"min,omitempty"`        // text units the widget needs
	Prioritize string         `yaml:"prioritize,omitempty"` // content, size or balanced
}

type fixedSpec struct {
	Grid     [2]int     `yaml:"grid"`
	TextSize float64    `yaml:"text_size,omitempty"`
	Cells    []cellSpec `yaml:"cells"`
}

type cellSpec struct {
	At     [2]int         `yaml:"at"`
	Span   [2]int         `yaml:"span"`
	Widget string         `yaml:"widget"`
	Args   map[string]any `yaml:"args,omitempty"`
	Style  map[string]any `yaml:"style,omitempty"`
}

// pageFile is what the command writes into the mock instance.
type pageFile struct {
	Title string         `yaml:"title"`
	Kind  string         `yaml:"kind"`
	Grid  [2]int         `yaml:"grid"`
	Style map[string]any `yaml:"style"`
	Cells []cellSpec     `yaml:"cells"`
}

type displayResponse struct {
	Name    string      `json:"name"`
	Display displayInfo `json:"display"`
}

type displayInfo struct {
	Kind      string     `json:"kind"`
	Size      [2]int     `json:"size"`
	PPI       float64    `json:"ppi"`
	StatusBar *statusBar `json:"status_bar"`
}

type statusBar struct {
	Height float64 `json:"height"`
}

type pluginsResponse struct {
	Plugins []pluginInfo `json:"plugins"`
}

type pluginInfo struct {
	Name        string `json:"name"`
	Error       string `json:"error"`
	Description *struct {
		Widgets []widgetInfo `json:"widgets"`
	} `json:"description"`
}

type widgetInfo struct {
	Widget string `json:"widget"`
	Sizes  []struct {
		Columns int `json:"columns"`
		Rows    int `json:"rows"`
	} `json:"sizes"`
}

type block struct {
	layout.Block
	min [2]float64
}

// policy is the spike's proxy for the widget policy of the same name. The
// real implementation would pass it to the plugin, which chooses between more
// data and a larger value inside the same rectangle.
type policy int

const (
	balanced policy = iota
	preferContent
	preferSize
)

type variant struct {
	kind   string
	page   string
	image  string
	kept   []block
	drop   []block
	tight  []block
	placed []layout.Placed
}

func main() {
	base := flag.String("base", "", "base URL of the running mock instance")
	instance := flag.String("instance", "", "instance directory of the running mock instance")
	specPath := flag.String("spec", "server/cmd/layout-spike/pages.yaml", "page spec")
	out := flag.String("out", "layout-spike", "output directory")
	at := flag.String("at", "2026-12-04T14:30", "time for the preview")
	only := flag.String("only", "", "render one page only")
	prefix := flag.String("prefix", "spike", "prefix of the temporary page names")
	flag.Parse()

	if *base == "" || *instance == "" {
		fmt.Fprintln(os.Stderr, "layout-spike: -base and -instance are required")
		os.Exit(2)
	}
	if err := run(*base, *instance, *specPath, *out, *at, *only, *prefix); err != nil {
		fmt.Fprintln(os.Stderr, "layout-spike:", err)
		os.Exit(1)
	}
}

func run(base, instance, specPath, out, at, only, prefix string) error {
	var s spec
	data, err := os.ReadFile(specPath)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return fmt.Errorf("%s: %w", specPath, err)
	}
	if len(s.Pages) == 0 {
		return errors.New("the spec has no pages")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}

	client := &http.Client{Timeout: 90 * time.Second}
	sizes, err := widgetSizes(client, base)
	if err != nil {
		return err
	}
	displays := s.Displays
	if len(displays) == 0 {
		displays = []string{"e1001", "e1003", "sticky", "sticky-portrait"}
	}

	var report reportData
	for _, p := range s.Pages {
		if only != "" && p.Name != only {
			continue
		}
		pageReport, err := renderPage(client, base, instance, out, at, prefix, sizes, displays, p)
		if err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
		report.Pages = append(report.Pages, pageReport)
	}
	if err := writeReport(out, report); err != nil {
		return err
	}
	fmt.Println("report:", filepath.Join(out, "report.html"))
	return nil
}

type reportData struct {
	Pages []pageReport
}

type pageReport struct {
	Name   string
	Title  string
	Blocks []blockSpec
	Rows   []displayReport
}

type displayReport struct {
	Display string
	Views   map[string]variant
	Notes   []string
}

func renderPage(client *http.Client, base, instance, out, at, prefix string, sizes map[string][]layout.Size, displays []string, p pageSpec) (pageReport, error) {
	pr := pageReport{Name: p.Name, Title: p.Title, Blocks: p.Blocks}
	resolved := make([]block, 0, len(p.Blocks))
	for _, b := range p.Blocks {
		lb, err := resolve(b, sizes)
		if err != nil {
			return pr, err
		}
		resolved = append(resolved, lb)
	}
	for _, dname := range displays {
		info, err := display(client, base, dname)
		if err != nil {
			return pr, err
		}
		if info.Kind != "image" {
			continue
		}
		dr := displayReport{Display: dname, Views: map[string]variant{}}

		// The page as the instance serves it today.
		img, err := fetchPreview(client, base, dname, p.Name, at)
		if err != nil {
			return pr, fmt.Errorf("today %s: %w", dname, err)
		}
		file := fmt.Sprintf("%s-%s-today.png", p.Name, dname)
		if err := os.WriteFile(filepath.Join(out, file), img, 0o644); err != nil {
			return pr, err
		}
		dr.Views["today"] = variant{kind: "today", page: p.Name, image: file}

		// The hand-tuned fixed page from the spec.
		if f, ok := p.Fixed[dname]; ok {
			name, file, err := writeFixed(instance, prefix, p.Name, dname, p.Title, f)
			if err != nil {
				return pr, err
			}
			img, err := waitPreview(client, base, dname, name, at)
			if err != nil {
				return pr, fmt.Errorf("fixed %s: %w", dname, err)
			}
			if err := os.WriteFile(filepath.Join(out, file), img, 0o644); err != nil {
				return pr, err
			}
			dr.Views["fixed"] = variant{kind: "fixed", page: name, image: file}
		}

		for _, kind := range []string{"shelf", "treemap"} {
			kept, dropped, placed, tight := autoLayout(resolved, info, kind)
			if len(kept) == 0 {
				dr.Notes = append(dr.Notes, kind+": every block was dropped")
				continue
			}
			name, file, err := writeAuto(instance, prefix, p.Name, dname, kind, p.Title, placed)
			if err != nil {
				return pr, err
			}
			img, err := waitPreview(client, base, dname, name, at)
			if err != nil {
				return pr, fmt.Errorf("%s %s: %w", kind, dname, err)
			}
			if err := os.WriteFile(filepath.Join(out, file), img, 0o644); err != nil {
				return pr, err
			}
			dr.Views[kind] = variant{kind: kind, page: name, image: file, kept: kept, drop: dropped, tight: tight, placed: placed}
			for _, b := range tight {
				dr.Notes = append(dr.Notes, fmt.Sprintf("%s: %s is below its minimum", kind, b.Widget))
			}
		}
		pr.Rows = append(pr.Rows, dr)
	}
	return pr, nil
}

// resolve turns a spec block into a layout block. It uses the declared span
// that best matches the block's shape, unless the spec names a size.
func resolve(b blockSpec, sizes map[string][]layout.Size) (block, error) {
	if b.Widget == "" {
		return block{}, errors.New("block without a widget")
	}
	shape, err := parseShape(b.Shape)
	if err != nil {
		return block{}, fmt.Errorf("%s: %w", b.Widget, err)
	}
	pol, err := parsePolicy(b.Prioritize)
	if err != nil {
		return block{}, fmt.Errorf("%s: %w", b.Widget, err)
	}
	var size layout.Size
	if b.Size != nil {
		size = layout.Size{Columns: b.Size[0], Rows: b.Size[1]}
	} else {
		size = pickSize(sizes[b.Widget], shape, pol)
	}
	if size.Columns < 1 || size.Rows < 1 {
		size = layout.Size{Columns: 3, Rows: 4}
	}
	if b.Shape == "" {
		switch {
		case size.Columns*8 > size.Rows*6*2:
			shape = layout.Wide
		case size.Rows*6 > size.Columns*8*2:
			shape = layout.Tall
		default:
			shape = layout.Square
		}
	}
	mn := defaultMin(shape, pol)
	if b.Min != nil {
		mn = [2]float64{max(b.Min[0], 1), max(b.Min[1], 1)}
	}
	return block{
		Block: layout.Block{
			Widget: b.Widget, Args: b.Args, Size: size, Weight: b.Weight,
			Shape: shape, Optional: b.Optional,
		},
		min: mn,
	}, nil
}

// defaultMin is the text area a block needs before the engine shows it. A
// widget would declare this in describe; the spike writes it in the spec.
func defaultMin(shape layout.Shape, pol policy) [2]float64 {
	var w, h float64
	switch shape {
	case layout.Tall:
		w, h = 10, 6
	case layout.Wide:
		w, h = 10, 3
	default:
		w, h = 8, 4
	}
	switch pol {
	case preferContent:
		h *= 1.2
	case preferSize:
		w *= 1.1
	}
	return [2]float64{w, h}
}

func parsePolicy(s string) (policy, error) {
	switch strings.ToLower(s) {
	case "", "balanced":
		return balanced, nil
	case "content":
		return preferContent, nil
	case "size":
		return preferSize, nil
	default:
		return balanced, fmt.Errorf("unknown prioritize %q", s)
	}
}

func parseShape(s string) (layout.Shape, error) {
	switch strings.ToLower(s) {
	case "", "square":
		return layout.Square, nil
	case "wide":
		return layout.Wide, nil
	case "tall":
		return layout.Tall, nil
	default:
		return layout.Square, fmt.Errorf("unknown shape %q", s)
	}
}

// pickSize chooses the declared span that best matches the shape. A widget
// without sizes gets the common 3 x 4.
func pickSize(sizes []layout.Size, shape layout.Shape, pol policy) layout.Size {
	if len(sizes) == 0 {
		return layout.Size{Columns: 3, Rows: 4}
	}
	best := sizes[0]
	bestScore := 0.0
	for _, s := range sizes {
		ratio := (float64(s.Columns) / 6) / (float64(s.Rows) / 8)
		var score float64
		switch pol {
		case preferContent:
			// More data: the largest area, then the most rows.
			score = (float64(s.Columns) / 6) * (float64(s.Rows) / 8) * 100
			score += float64(s.Rows) / 8
		case preferSize:
			// A larger value: prefer the wide shape with fewer rows.
			score = (float64(s.Columns)/6)*2 - float64(s.Rows)/8
		default:
			switch shape {
			case layout.Wide:
				score = ratio
			case layout.Tall:
				score = -ratio
			default:
				score = -abs(ratio - 1)
			}
		}
		if score > bestScore || bestScore == 0 {
			best, bestScore = s, score
		}
	}
	return best
}

// autoLayout packs the blocks and drops optional blocks that fall below the
// text capacity. It returns the kept blocks, the dropped blocks and the final
// placement.
func autoLayout(blocks []block, d displayInfo, kind string) ([]block, []block, []layout.Placed, []block) {
	grid := [2]int{gridSize, gridSize}
	var dropped []block
	for {
		lb := make([]layout.Block, len(blocks))
		for i := range blocks {
			lb[i] = blocks[i].Block
		}
		var placed []layout.Placed
		if kind == "treemap" {
			placed = layout.Treemap(lb, grid)
		} else {
			placed = layout.Shelf(lb, grid)
		}
		var keep []block
		var drop []block
		var tight []block
		for i, p := range placed {
			fit := fits(p.Rect, d, blocks[i].min)
			if !fit && blocks[i].Optional {
				drop = append(drop, blocks[i])
				continue
			}
			if !fit {
				tight = append(tight, blocks[i])
			}
			keep = append(keep, blocks[i])
		}
		// A required block below its minimum drops the last optional block
		// that still fits, so the required block can grow.
		if len(drop) == 0 && len(tight) > 0 {
			for j := len(keep) - 1; j >= 0; j-- {
				if keep[j].Optional {
					drop = append(drop, keep[j])
					keep = append(keep[:j], keep[j+1:]...)
					break
				}
			}
		}
		if len(drop) == 0 {
			return keep, dropped, placed, tight
		}
		dropped = append(dropped, drop...)
		blocks = keep
		if len(blocks) == 0 {
			return nil, dropped, nil, nil
		}
	}
}

// fits says whether a rectangle has room for the text the block asks for.
func fits(r layout.Rect, d displayInfo, min [2]float64) bool {
	w, h := units(r, d)
	return w >= min[0] && h >= min[1]
}

func units(r layout.Rect, d displayInfo) (float64, float64) {
	content := float64(d.Size[1]) - barHeight(d)
	if content <= 0 {
		content = float64(d.Size[1])
	}
	text := defaultText * d.PPI / 72
	if cap := 0.12 * float64(d.Size[1]); text > cap {
		text = cap
	}
	if text <= 0 {
		text = 16
	}
	return float64(r.W) / gridSize * float64(d.Size[0]) / text,
		float64(r.H) / gridSize * content / text
}

func barHeight(d displayInfo) float64 {
	if d.StatusBar == nil || d.StatusBar.Height <= 0 || d.PPI <= 0 {
		return 0
	}
	h := d.StatusBar.Height * d.PPI / 72
	if h >= float64(d.Size[1]) {
		return 0
	}
	return h
}

func writeAuto(instance, prefix, page, display, kind, title string, placed []layout.Placed) (string, string, error) {
	name := fmt.Sprintf("%s-%s-%s-%s", prefix, page, display, kind)
	cells := make([]cellSpec, 0, len(placed))
	for _, p := range placed {
		cells = append(cells, cellSpec{
			At: [2]int{p.Rect.X, p.Rect.Y}, Span: [2]int{p.Rect.W, p.Rect.H},
			Widget: p.Block.Widget, Args: p.Block.Args,
		})
	}
	pf := pageFile{
		Title: title, Kind: "image", Grid: [2]int{gridSize, gridSize},
		Style: map[string]any{"padding": 4.5, "divider": 0.6},
		Cells: cells,
	}
	if err := writePage(instance, name, pf); err != nil {
		return "", "", err
	}
	return name, name + ".png", nil
}

func writeFixed(instance, prefix, page, display, title string, f fixedSpec) (string, string, error) {
	grid := f.Grid
	if grid[0] < 1 || grid[1] < 1 {
		grid = [2]int{6, 8}
	}
	style := map[string]any{"padding": 4.5, "divider": 0.6}
	if f.TextSize > 0 {
		style["text_size"] = f.TextSize
	}
	name := fmt.Sprintf("%s-%s-%s-fixed", prefix, page, display)
	pf := pageFile{Title: title, Kind: "image", Grid: grid, Style: style, Cells: f.Cells}
	if err := writePage(instance, name, pf); err != nil {
		return "", "", err
	}
	return name, name + ".png", nil
}

func writePage(instance, name string, pf pageFile) error {
	data, err := yaml.Marshal(pf)
	if err != nil {
		return err
	}
	dir := filepath.Join(instance, "config", "pages")
	return os.WriteFile(filepath.Join(dir, name+".yaml"), data, 0o644)
}

var errNotFound = errors.New("preview not found")

func fetchPreview(client *http.Client, base, display, page, at string) ([]byte, error) {
	q := url.Values{"at": {at}}
	u := fmt.Sprintf("%s/api/preview/%s/%s?%s", base, url.PathEscape(display), url.PathEscape(page), q.Encode())
	resp, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		if !bytes.HasPrefix(body, []byte("\x89PNG")) {
			return nil, fmt.Errorf("%s: not a PNG", u)
		}
		return body, nil
	case http.StatusNotFound:
		return nil, errNotFound
	default:
		return nil, fmt.Errorf("%s: %s: %s", u, resp.Status, strings.TrimSpace(string(body)))
	}
}

func waitPreview(client *http.Client, base, display, page, at string) ([]byte, error) {
	deadline := time.Now().Add(20 * time.Second)
	for {
		img, err := fetchPreview(client, base, display, page, at)
		if err == nil {
			return img, nil
		}
		if !errors.Is(err, errNotFound) {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%s did not appear in the preview", page)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func widgetSizes(client *http.Client, base string) (map[string][]layout.Size, error) {
	resp, err := client.Get(base + "/api/plugins")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /api/plugins: %s", resp.Status)
	}
	var list pluginsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, err
	}
	out := map[string][]layout.Size{}
	for _, p := range list.Plugins {
		if p.Error != "" || p.Description == nil {
			continue
		}
		for _, w := range p.Description.Widgets {
			var sizes []layout.Size
			for _, s := range w.Sizes {
				sizes = append(sizes, layout.Size{Columns: s.Columns, Rows: s.Rows})
			}
			out[p.Name+"/"+w.Widget] = sizes
		}
	}
	return out, nil
}

func display(client *http.Client, base, name string) (displayInfo, error) {
	resp, err := client.Get(base + "/api/displays/" + url.PathEscape(name))
	if err != nil {
		return displayInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return displayInfo{}, fmt.Errorf("GET /api/displays/%s: %s", name, resp.Status)
	}
	var d displayResponse
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
		return displayInfo{}, err
	}
	return d.Display, nil
}

func writeReport(out string, data reportData) error {
	var md, h strings.Builder
	h.WriteString(`<!doctype html><meta charset="utf-8"><title>Layout spike</title>
<style>
body{font:15px/1.45 system-ui,sans-serif;margin:24px;max-width:1500px}
h1,h2,h3{line-height:1.2}
table{border-collapse:collapse;margin:0 0 28px}
th,td{border:1px solid #ddd;padding:6px;vertical-align:top;text-align:left}
img{max-width:360px;height:auto;display:block}
ul{margin:4px 0 0 18px;padding:0}
small{color:#555}
</style>
`)
	md.WriteString("# Layout spike\n\n")
	for _, p := range data.Pages {
		h.WriteString("<h2>" + html.EscapeString(p.Name) + "</h2>\n")
		h.WriteString("<p><b>" + html.EscapeString(p.Title) + "</b></p>\n")
		h.WriteString("<p><small>blocks: ")
		for i, b := range p.Blocks {
			if i > 0 {
				h.WriteString(", ")
			}
			h.WriteString(html.EscapeString(b.Widget))
			if b.Prioritize != "" {
				h.WriteString(" [" + html.EscapeString(b.Prioritize) + "]")
			}
			if b.Optional {
				h.WriteString(" (optional)")
			}
		}
		h.WriteString("</small></p>\n")
		h.WriteString("<table><tr><th>display</th><th>today</th><th>fixed</th><th>shelf</th><th>treemap</th></tr>\n")

		md.WriteString("## " + p.Name + "\n\n")
		md.WriteString("| display | today | fixed | shelf | treemap |\n|---|---|---|---|---|\n")
		for _, r := range p.Rows {
			h.WriteString("<tr><th>" + html.EscapeString(r.Display) + "</th>")
			md.WriteString("| " + r.Display + " ")
			for _, kind := range []string{"today", "fixed", "shelf", "treemap"} {
				v, ok := r.Views[kind]
				if !ok {
					h.WriteString("<td>–</td>")
					md.WriteString("| – ")
					continue
				}
				h.WriteString(`<td><a href="` + html.EscapeString(v.image) + `"><img src="` + html.EscapeString(v.image) + `"></a>`)
				if kind == "shelf" || kind == "treemap" {
					h.WriteString("<small><ul>")
					for i, b := range v.kept {
						r := v.placed[i].Rect
						h.WriteString("<li>" + html.EscapeString(b.Widget) + " " + fmt.Sprintf("%dx%d min %.0fx%.0f -> %dx%d", b.Size.Columns, b.Size.Rows, b.min[0], b.min[1], r.W, r.H) + "</li>")
					}
					h.WriteString("</ul>")
					if len(v.drop) > 0 {
						h.WriteString("<br><small>dropped: ")
						for i, b := range v.drop {
							if i > 0 {
								h.WriteString(", ")
							}
							h.WriteString(html.EscapeString(b.Widget))
						}
						h.WriteString("</small>")
					}
					if len(v.tight) > 0 {
						h.WriteString("<br><small>tight: ")
						for i, b := range v.tight {
							if i > 0 {
								h.WriteString(", ")
							}
							h.WriteString(html.EscapeString(b.Widget))
						}
						h.WriteString("</small>")
					}
					h.WriteString("</small>")
				}
				h.WriteString("</td>")
				md.WriteString("| ![" + kind + "](" + v.image + ") ")
			}
			h.WriteString("</tr>\n")
			md.WriteString("|\n")
		}
		h.WriteString("</table>\n")
		for _, r := range p.Rows {
			for _, note := range r.Notes {
				h.WriteString("<p><small>" + html.EscapeString(r.Display) + ": " + html.EscapeString(note) + "</small></p>\n")
			}
		}
		md.WriteString("\n")
	}
	if err := os.WriteFile(filepath.Join(out, "report.html"), []byte(h.String()), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "report.md"), []byte(md.String()), 0o644)
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
