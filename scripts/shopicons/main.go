// Command shopicons regenerates the vector paths of the shared Shopicons from
// the pinned package. It downloads the tarball, checks its hash, parses the
// SVGs and writes sdk/shopicons/icons_gen.go, the license and the README of the
// icon directory.
//
// Run it from the repository root:
//
//	go run ./scripts/shopicons/main.go
//	go run ./scripts/shopicons/main.go -tarball /tmp/shopicons-1.9.1.tgz
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"flag"
	"fmt"
	"go/format"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	version   = "1.9.1"
	tarball   = "https://registry.npmjs.org/@h2d2/shopicons/-/shopicons-" + version + ".tgz"
	wantSHA   = "3f3568a506a659ad878ddcc5fb4d673dfec6afd4a17e6e57fa3470279a44d946"
	generated = "sdk/shopicons/icons_gen.go"
	iconDir   = "sdk/shopicons/icons"
)

// iconSource maps the name used in the widgets to the file in the package.
type iconSource struct {
	name string
	file string
}

var sources = []iconSource{
	{"sun", "package/SVG/Regular/Shopicons_Regular_Sun.svg"},
	{"grid", "package/SVG/Regular/Shopicons_Regular_PowerSupply.svg"},
	{"home", "package/SVG/Regular/Shopicons_Regular_Home.svg"},
	{"car", "package/SVG/Regular/Shopicons_Regular_Car1.svg"},
	{"hub", "package/SVG/Filled/Shopicons_Filled_Lightning.svg"},
	{"battery-empty", "package/SVG/Regular/Shopicons_Regular_BatteryEmpty.svg"},
	{"battery-quarter", "package/SVG/Regular/Shopicons_Regular_BatteryQuarter.svg"},
	{"battery-half", "package/SVG/Regular/Shopicons_Regular_BatteryHalf.svg"},
	{"battery-three-quarters", "package/SVG/Regular/Shopicons_Regular_BatteryThreeQuarters.svg"},
	{"battery-full", "package/SVG/Regular/Shopicons_Regular_BatteryFull.svg"},
	{"battery-charge", "package/SVG/Regular/Shopicons_Regular_BatteryCharge.svg"},
	{"battery-discharge", "package/SVG/Regular/Shopicons_Regular_BatteryDischarge.svg"},
}

func main() {
	var local string
	flag.StringVar(&local, "tarball", "", "read a local tarball instead of downloading")
	flag.Parse()

	data, err := readTarball(local)
	if err != nil {
		fail(err)
	}
	files, err := extract(data)
	if err != nil {
		fail(err)
	}
	shapes := map[string]*shape{}
	for _, src := range sources {
		body, ok := files[src.file]
		if !ok {
			fail(fmt.Errorf("%s is missing from the tarball", src.file))
		}
		s, err := parseSVG(body)
		if err != nil {
			fail(fmt.Errorf("%s: %w", src.file, err))
		}
		shapes[src.name] = s
	}
	if err := writeGenerated(shapes); err != nil {
		fail(err)
	}
	if err := writeLicense(files["package/LICENSE"]); err != nil {
		fail(err)
	}
	if err := writeReadme(); err != nil {
		fail(err)
	}
	fmt.Println("wrote", generated, "and", filepath.Join(iconDir, "LICENSE"))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "shopicons:", err)
	os.Exit(1)
}

func readTarball(local string) ([]byte, error) {
	var data []byte
	var err error
	if local != "" {
		data, err = os.ReadFile(local)
	} else {
		client := &http.Client{Timeout: 30 * time.Second}
		req, e := http.NewRequest(http.MethodGet, tarball, nil)
		if e != nil {
			return nil, e
		}
		req.Header.Set("User-Agent", "paperboy-shopicons/"+version)
		resp, e := client.Do(req)
		if e != nil {
			return nil, e
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("download: %s", resp.Status)
		}
		data, err = io.ReadAll(resp.Body)
	}
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != wantSHA {
		return nil, fmt.Errorf("tarball hash %s, want %s", got, wantSHA)
	}
	return data, nil
}

func extract(data []byte) (map[string][]byte, error) {
	want := map[string]bool{"package/LICENSE": true}
	for _, src := range sources {
		want[src.file] = true
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	out := map[string][]byte{}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimPrefix(h.Name, "./")
		if !want[name] {
			continue
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		out[name] = body
	}
	for name := range want {
		if _, ok := out[name]; !ok {
			return nil, fmt.Errorf("%s is missing from the tarball", name)
		}
	}
	return out, nil
}

// command is one absolute path command in the 48 × 48 space of the SVG.
type command struct {
	op byte // 'M', 'L', 'Q', 'C' or 'Z'
	p  [6]float64
}

type shape struct {
	cmds                   []command
	minX, minY, maxX, maxY float64
	set                    bool
}

func (s *shape) add(op byte, pts ...float64) {
	var c command
	c.op = op
	copy(c.p[:], pts)
	s.cmds = append(s.cmds, c)
	for i := 0; i+1 < len(pts); i += 2 {
		x, y := pts[i], pts[i+1]
		if !s.set {
			s.minX, s.maxX, s.minY, s.maxY, s.set = x, x, y, y, true
			continue
		}
		s.minX, s.maxX = math.Min(s.minX, x), math.Max(s.maxX, x)
		s.minY, s.maxY = math.Min(s.minY, y), math.Max(s.maxY, y)
	}
}

func parseSVG(body []byte) (*shape, error) {
	s := &shape{}
	dec := xml.NewDecoder(bytes.NewReader(body))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "svg":
			if err := checkViewBox(start); err != nil {
				return nil, err
			}
		case "g":
			if attr(start, "transform") != "" {
				return nil, fmt.Errorf("group transform is not supported")
			}
			if fillNone(start) {
				return nil, fmt.Errorf("group fill none is not supported")
			}
			if attr(start, "class") != "" || attr(start, "fill-rule") != "" {
				return nil, fmt.Errorf("group style is not supported")
			}
		case "path":
			if fillNone(start) {
				continue
			}
			if attr(start, "transform") != "" {
				return nil, fmt.Errorf("path transform is not supported")
			}
			if fr := attr(start, "fill-rule"); fr != "" && fr != "nonzero" {
				return nil, fmt.Errorf("fill-rule %q is not supported", fr)
			}
			if f := attr(start, "fill"); f != "" && f != "none" && f != "#000" && f != "#000000" && f != "black" {
				return nil, fmt.Errorf("fill %q is not supported", f)
			}
			if attr(start, "class") != "" || attr(start, "style") != "" {
				return nil, fmt.Errorf("path style is not supported")
			}
			if err := parsePath(s, attr(start, "d")); err != nil {
				return nil, err
			}
		case "rect":
			if fillNone(start) {
				continue
			}
			if attr(start, "rx") != "" || attr(start, "ry") != "" {
				return nil, fmt.Errorf("rounded rect is not supported")
			}
			if attr(start, "class") != "" || attr(start, "style") != "" {
				return nil, fmt.Errorf("rect style is not supported")
			}
			if err := parseRect(s, start); err != nil {
				return nil, err
			}
		case "circle", "ellipse", "line", "polyline", "polygon", "use", "image":
			return nil, fmt.Errorf("element %s is not supported", start.Name.Local)
		}
	}
	if !s.set {
		return nil, fmt.Errorf("no ink")
	}
	return s, nil
}

func checkViewBox(el xml.StartElement) error {
	v := strings.TrimSpace(attr(el, "viewBox"))
	fields := strings.FieldsFunc(v, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	if len(fields) != 4 {
		return fmt.Errorf("viewBox %q, want 0 0 48 48", v)
	}
	var n [4]float64
	for i, f := range fields {
		x, err := strconv.ParseFloat(f, 64)
		if err != nil {
			return err
		}
		n[i] = x
	}
	if n != [4]float64{0, 0, 48, 48} {
		return fmt.Errorf("viewBox %q, want 0 0 48 48", v)
	}
	return nil
}

func fillNone(el xml.StartElement) bool {
	if attr(el, "fill") == "none" {
		return true
	}
	return strings.Contains(strings.ReplaceAll(attr(el, "style"), " ", ""), "fill:none")
}

func attr(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func parseRect(s *shape, el xml.StartElement) error {
	x, y := numberAttr(el, "x"), numberAttr(el, "y")
	w, h := numberAttr(el, "width"), numberAttr(el, "height")
	m := [6]float64{1, 0, 0, 1, 0, 0}
	if v := attr(el, "transform"); v != "" {
		var err error
		m, err = matrix(v)
		if err != nil {
			return err
		}
	}
	pts := [4][2]float64{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	for i := range pts {
		pts[i] = apply(m, pts[i])
	}
	s.add('M', pts[0][0], pts[0][1])
	for _, p := range pts[1:] {
		s.add('L', p[0], p[1])
	}
	s.add('Z')
	return nil
}

func apply(m [6]float64, p [2]float64) [2]float64 {
	return [2]float64{m[0]*p[0] + m[2]*p[1] + m[4], m[1]*p[0] + m[3]*p[1] + m[5]}
}

// matrix parses matrix(a b c d e f). Other transforms do not occur in the six
// SVGs, so an unknown transform fails instead of rendering silently wrong.
func matrix(v string) ([6]float64, error) {
	var m [6]float64
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "matrix(") || !strings.HasSuffix(v, ")") {
		return m, fmt.Errorf("transform %q is not a matrix", v)
	}
	fields := strings.FieldsFunc(v[len("matrix("):len(v)-1], func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	if len(fields) != 6 {
		return m, fmt.Errorf("matrix %q, want six values", v)
	}
	for i, f := range fields {
		n, err := strconv.ParseFloat(f, 64)
		if err != nil {
			return m, err
		}
		m[i] = n
	}
	return m, nil
}

func numberAttr(el xml.StartElement, name string) float64 {
	n, _ := strconv.ParseFloat(attr(el, name), 64)
	return n
}

// pathParser reads the subset of SVG path commands that the Shopicons use, plus
// the smooth variants and arcs, and writes absolute M/L/Q/C/Z commands.
type pathParser struct {
	s   string
	i   int
	out *shape
	err error

	cx, cy float64
	sx, sy float64

	cubicX, cubicY float64
	quadX, quadY   float64
	prev           byte // normalized last command
}

func parsePath(s *shape, d string) error {
	p := &pathParser{s: d, out: s}
	var last byte
	for {
		p.skip()
		if p.i >= len(p.s) {
			break
		}
		c := p.s[p.i]
		if isCommand(c) {
			p.i++
		} else {
			if last == 0 {
				return fmt.Errorf("path starts with a number")
			}
			if last == 'Z' || last == 'z' {
				return fmt.Errorf("number after close path")
			}
			c = last
			if c == 'M' {
				c = 'L'
			} else if c == 'm' {
				c = 'l'
			}
		}
		if err := p.command(c); err != nil {
			return err
		}
		if c == 'M' {
			last = 'L'
		} else if c == 'm' {
			last = 'l'
		} else {
			last = c
		}
	}
	return p.err
}

func isCommand(c byte) bool {
	switch c {
	case 'M', 'm', 'L', 'l', 'H', 'h', 'V', 'v', 'C', 'c', 'S', 's',
		'Q', 'q', 'T', 't', 'A', 'a', 'Z', 'z':
		return true
	}
	return false
}

func (p *pathParser) command(c byte) error {
	switch c {
	case 'M', 'm':
		x, y := p.num(), p.num()
		if c == 'm' {
			x, y = x+p.cx, y+p.cy
		}
		p.out.add('M', x, y)
		p.cx, p.cy, p.sx, p.sy = x, y, x, y
		p.prev = 0
	case 'L', 'l':
		x, y := p.num(), p.num()
		if c == 'l' {
			x, y = x+p.cx, y+p.cy
		}
		p.out.add('L', x, y)
		p.cx, p.cy, p.prev = x, y, 'L'
	case 'H', 'h':
		x := p.num()
		if c == 'h' {
			x += p.cx
		}
		p.out.add('L', x, p.cy)
		p.cx, p.prev = x, 'L'
	case 'V', 'v':
		y := p.num()
		if c == 'v' {
			y += p.cy
		}
		p.out.add('L', p.cx, y)
		p.cy, p.prev = y, 'L'
	case 'C', 'c':
		x1, y1, x2, y2, x, y := p.num(), p.num(), p.num(), p.num(), p.num(), p.num()
		if c == 'c' {
			x1, y1 = x1+p.cx, y1+p.cy
			x2, y2 = x2+p.cx, y2+p.cy
			x, y = x+p.cx, y+p.cy
		}
		p.out.add('C', x1, y1, x2, y2, x, y)
		p.cx, p.cy, p.cubicX, p.cubicY, p.prev = x, y, x2, y2, 'C'
	case 'S', 's':
		x2, y2, x, y := p.num(), p.num(), p.num(), p.num()
		if c == 's' {
			x2, y2 = x2+p.cx, y2+p.cy
			x, y = x+p.cx, y+p.cy
		}
		x1, y1 := p.cx, p.cy
		if p.prev == 'C' || p.prev == 'S' {
			x1, y1 = 2*p.cx-p.cubicX, 2*p.cy-p.cubicY
		}
		p.out.add('C', x1, y1, x2, y2, x, y)
		p.cx, p.cy, p.cubicX, p.cubicY, p.prev = x, y, x2, y2, 'S'
	case 'Q', 'q':
		x1, y1, x, y := p.num(), p.num(), p.num(), p.num()
		if c == 'q' {
			x1, y1 = x1+p.cx, y1+p.cy
			x, y = x+p.cx, y+p.cy
		}
		p.out.add('Q', x1, y1, x, y)
		p.cx, p.cy, p.quadX, p.quadY, p.prev = x, y, x1, y1, 'Q'
	case 'T', 't':
		x, y := p.num(), p.num()
		if c == 't' {
			x, y = x+p.cx, y+p.cy
		}
		x1, y1 := p.cx, p.cy
		if p.prev == 'Q' || p.prev == 'T' {
			x1, y1 = 2*p.cx-p.quadX, 2*p.cy-p.quadY
		}
		p.out.add('Q', x1, y1, x, y)
		p.cx, p.cy, p.quadX, p.quadY, p.prev = x, y, x1, y1, 'T'
	case 'A', 'a':
		rx, ry, rot := p.num(), p.num(), p.num()
		large, sweep := p.flag() != 0, p.flag() != 0
		x, y := p.num(), p.num()
		if c == 'a' {
			x, y = x+p.cx, y+p.cy
		}
		for _, pt := range arcPoints(p.cx, p.cy, rx, ry, rot, large, sweep, x, y) {
			p.out.add('L', pt[0], pt[1])
		}
		p.cx, p.cy, p.prev = x, y, 'L'
	case 'Z', 'z':
		p.out.add('Z')
		p.cx, p.cy, p.prev = p.sx, p.sy, 0
	default:
		return fmt.Errorf("unsupported command %q", c)
	}
	return p.err
}

func (p *pathParser) skip() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r', ',':
			p.i++
		default:
			return
		}
	}
}

func (p *pathParser) num() float64 {
	p.skip()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	digits := false
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
		digits = true
	}
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			digits = true
		}
	}
	if digits && p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		save := p.i
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		exp := false
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			exp = true
		}
		if !exp {
			p.i = save
		}
	}
	if !digits {
		p.err = fmt.Errorf("expected a number at %q", p.s[start:])
		return 0
	}
	v, err := strconv.ParseFloat(p.s[start:p.i], 64)
	if err != nil {
		p.err = err
	}
	return v
}

func (p *pathParser) flag() float64 {
	p.skip()
	if p.i < len(p.s) && (p.s[p.i] == '0' || p.s[p.i] == '1') {
		v := float64(p.s[p.i] - '0')
		p.i++
		return v
	}
	p.err = fmt.Errorf("expected an arc flag at %q", p.s[p.i:])
	return 0
}

// arcPoints samples an SVG elliptical arc as a polyline. The rasterizer fills
// shapes only, so the arc becomes lines; five degrees per segment is smooth at
// the sizes of the icons.
func arcPoints(x1, y1, rx, ry, rot float64, large, sweep bool, x2, y2 float64) [][2]float64 {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || (x1 == x2 && y1 == y2) {
		return [][2]float64{{x2, y2}}
	}
	phi := rot * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p := cos*dx + sin*dy
	y1p := -sin*dx + cos*dy
	lambda := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry)
	if lambda > 1 {
		s := math.Sqrt(lambda)
		rx *= s
		ry *= s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	if den == 0 {
		return [][2]float64{{x2, y2}}
	}
	coef := math.Sqrt(math.Max(0, num/den))
	if large == sweep {
		coef = -coef
	}
	cxp := coef * rx * y1p / ry
	cyp := -coef * ry * x1p / rx
	cx := cos*cxp - sin*cyp + (x1+x2)/2
	cy := sin*cxp + cos*cyp + (y1+y2)/2
	ux, uy := (x1p-cxp)/rx, (y1p-cyp)/ry
	vx, vy := (-x1p-cxp)/rx, (-y1p-cyp)/ry
	start := math.Atan2(uy, ux)
	delta := math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	}
	if sweep && delta < 0 {
		delta += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(delta) / (math.Pi / 36)))
	n = max(4, min(128, n))
	pts := make([][2]float64, 0, n)
	for i := 1; i <= n; i++ {
		t := start + delta*float64(i)/float64(n)
		pts = append(pts, [2]float64{
			cx + rx*math.Cos(t)*cos - ry*math.Sin(t)*sin,
			cy + rx*math.Cos(t)*sin + ry*math.Sin(t)*cos,
		})
	}
	pts[n-1] = [2]float64{x2, y2}
	return pts
}

func writeGenerated(shapes map[string]*shape) error {
	var b strings.Builder
	b.WriteString("// Code generated by scripts/shopicons; DO NOT EDIT.\n")
	fmt.Fprintf(&b, "// Source: @h2d2/shopicons %s (Apache-2.0), see icons/README.md.\n\n", version)
	b.WriteString("package shopicons\n\n")
	b.WriteString("var iconPaths = map[string]iconPath{\n")
	names := make([]string, 0, len(sources))
	for _, src := range sources {
		names = append(names, src.name)
	}
	sort.Strings(names)
	for _, name := range names {
		s := shapes[name]
		fmt.Fprintf(&b, "\t%q: {\n", name)
		fmt.Fprintf(&b, "\t\tbounds: [4]float32{%s, %s, %s, %s},\n",
			f(s.minX), f(s.minY), f(s.maxX), f(s.maxY))
		b.WriteString("\t\tcmds: []iconCmd{\n")
		for _, c := range s.cmds {
			b.WriteString("\t\t\t{'")
			b.WriteByte(c.op)
			b.WriteString("', [6]float32{")
			n := 0
			switch c.op {
			case 'M', 'L':
				n = 2
			case 'Q':
				n = 4
			case 'C':
				n = 6
			}
			for i := 0; i < n; i++ {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(f(c.p[i]))
			}
			b.WriteString("}},\n")
		}
		b.WriteString("\t\t},\n\t},\n")
	}
	b.WriteString("}\n")
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		return err
	}
	return os.WriteFile(generated, src, 0o644)
}

func f(v float64) string {
	s := strconv.FormatFloat(v, 'f', 3, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" {
		s = "0"
	}
	return s
}

func writeLicense(body []byte) error {
	if err := os.MkdirAll(iconDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(iconDir, "LICENSE"), body, 0o644)
}

func writeReadme() error {
	var b strings.Builder
	b.WriteString("# Shopicons\n\n")
	fmt.Fprintf(&b, "The vector paths in `../icons_gen.go` are derived from\n")
	fmt.Fprintf(&b, "[@h2d2/shopicons](https://www.npmjs.com/package/@h2d2/shopicons) %s\n", version)
	b.WriteString("(Apache-2.0). The package's license is in `LICENSE`.\n\n")
	b.WriteString("The evcc plugin and the built-in plugin draw them through `sdk/shopicons`.\n\n")
	b.WriteString("| Icon | Shopicons file |\n|---|---|\n")
	for _, src := range sources {
		fmt.Fprintf(&b, "| `%s` | `%s` |\n", src.name, strings.TrimPrefix(src.file, "package/"))
	}
	b.WriteString("\nRegenerate from the repository root:\n\n")
	b.WriteString("\tgo run ./scripts/shopicons/main.go\n")
	return os.WriteFile(filepath.Join(iconDir, "README.md"), []byte(b.String()), 0o644)
}
