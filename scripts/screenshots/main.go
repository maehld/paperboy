// Command screenshots renders the documentation pictures: the example pages
// and every widget of the shipped plugins. It builds Paperboy and the plugins,
// starts a mock of every upstream service and writes the PNGs that the plugin
// documents embed.
//
// Run it from the repository root. The tool belongs to no module, so Go starts
// it from its files:
//
//	go run ./scripts/screenshots/main.go ./scripts/screenshots/mock.go
//	go run ./scripts/screenshots/main.go ./scripts/screenshots/mock.go -only weather
//	go run ./scripts/screenshots/main.go ./scripts/screenshots/mock.go -serve
//
// The -serve flag starts the instance and prints its address on stdout, so
// scripts/ui-shots.mjs can take pictures of the operator pages. The instance
// stops when stdin closes or the process gets a signal.
//
// The mock keeps the pictures stable and needs no credentials. xkcd and the
// Pokémon card show placeholder art, because the repository ships neither the
// comic nor the sprites.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// pageShots maps a plugin to the example pages its documentation shows. A page
// that ends in .lcd2004 is a text page for the 20x4 display.
var pageShots = map[string][]string{
	"weather":    {"wetter", "himmel", "werte-kurz"},
	"evcc":       {"energie", "energie-woche", "ertrag", "werte-kurz"},
	"calendar":   {"kalender", "woche", "geburtstage", "geburtstage.lcd2004"},
	"departures": {"abfahrten", "abfahrten.lcd2004"},
	"pokedex":    {"pokemon"},
	"xkcd":       {"comic"},
	"magic":      {"magic"},
	"myskoda":    {"auto", "auto.lcd2004"},
	"vicare":     {"heizung", "heizung.lcd2004"},
	"countdown":  {"countdown", "countdown.lcd2004"},
	"rss":        {"nachrichten"},
	"dexcom":     {"glukose", "glukose-profil", "glukose-kinder", "glukose.lcd2004"},
	"fuel":       {"spritpreise"},
	"flight":     {"flug"},
	"paperboy":   {"status", "geburtstag", "hinweise"},
	"prusalink":  {"drucker", "drucker.lcd2004"},
	"unifi":      {"netzwerk", "netzwerk.lcd2004"},
	"armory":     {"wow", "wow-ausruestung"},
	"timetable":  {"stundenplan", "stundenplan-tag", "stundenplan.lcd2004"},
	"qr":         {"qr"},
}

// widgetArgs overrides the arguments of a widget preview where the plugin
// needs one to draw something useful.
// widgetAltShots renders a widget in a second cell size, named
// <widget>-<name>.png, where the other size changes the layout. The file name
// part stays as the docs link it.
type widgetAltShot struct {
	Name          string
	Width, Height int
}

var widgetAltShots = map[string]widgetAltShot{
	"armory/character": {"3x8", 400, 480},
	"dexcom/ranges":    {"2x5", 266, 300},
}

var widgetArgs = map[string]map[string]string{
	"countdown/countdown":   {"label": "Weihnachten", "date": "12-24", "since": "01-01", "style": "marks"},
	"departures/departures": {"via": `["Hauptbahnhof"]`},
	"dexcom/graph":          {"mark": "both"},
	"dexcom/glucose":        {"sign": "outline"},
	"fuel/history":          {"span": "24h", "mark": "both"},
	"myskoda/car":           {"image": "true", "plate": "true"},
	"paperboy/banner":       {"emoji": "🎂", "title": "Happy Birthday", "subtitle": "Anna"},
	"paperboy/header":       {"title": "Übersicht"},
	"paperboy/title":        {"title": "Übersicht"},
	"qr/contact":            {"name": "Anna Beispiel", "org": "Paperboy", "phone": "+49 170 1234567", "email": "anna@example.com", "label": "Kontakt"},
	"qr/text":               {"text": "Hallo Paperboy!", "label": "Text"},
	"qr/url":                {"url": "https://github.com/maehld/paperboy", "label": "paperboy"},
	"qr/wifi":               {"ssid": "Gaeste", "password": "willkommen", "label": "WLAN"},
	"timetable/week":        {"child": "anna"},
	"weather/hours":         {"mark": "both"},
	"weather/values":        {"title": "Wetter"},
}

// plugins are the shipped plugins: the directories under plugins/cmd/ with a
// VERSION file. The built-in plugin needs no program.
var plugins = []string{
	"calendar", "countdown", "departures", "dexcom", "evcc", "flight", "fuel",
	"myskoda", "pokedex", "prusalink", "rss", "unifi", "vicare", "weather", "xkcd",
	"armory", "timetable", "magic", "qr",
}

func main() {
	out := flag.String("out", "docs/images/plugins", "output directory for the PNGs")
	only := flag.String("only", "", "render one plugin only")
	keep := flag.Bool("keep", false, "keep the temporary instance")
	bin := flag.String("bin", "", "use built binaries from this directory instead of building")
	serve := flag.Bool("serve", false, "start the instance and wait instead of rendering (for a browser tool)")
	flag.Parse()

	if err := run(*out, *only, *bin, *keep, *serve); err != nil {
		fmt.Fprintln(os.Stderr, "screenshots:", err)
		os.Exit(1)
	}
}

func run(out, only, binDir string, keep, serve bool) error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "paperboy-screenshots-")
	if err != nil {
		return err
	}
	if keep {
		fmt.Println("instance:", tmp)
	} else {
		defer os.RemoveAll(tmp)
	}

	instance := filepath.Join(tmp, "instance")
	if err := prepareInstance(root, instance, binDir); err != nil {
		return err
	}
	paperboy, err := build(root, tmp, instance, binDir)
	if err != nil {
		return err
	}

	m := newMock(root)
	mux := http.NewServeMux()
	mux.Handle("/", m)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	upstream := &http.Server{Handler: mux}
	go upstream.Serve(ln)
	defer upstream.Close()
	m.base = "http://" + ln.Addr().String()
	// The unifi plugin expects an https controller; a second listener serves
	// the same mock over TLS. The plugin accepts its self-signed certificate
	// through insecure: true.
	tlsUpstream := httptest.NewTLSServer(mux)
	defer tlsUpstream.Close()
	if err := writeConfig(instance, m.base, tlsUpstream.URL); err != nil {
		return err
	}
	if err := seedState(instance, m.base); err != nil {
		return err
	}

	logFile, err := os.Create(filepath.Join(tmp, "paperboy.log"))
	if err != nil {
		return err
	}
	defer logFile.Close()
	addr := freeAddr()
	cmd := exec.Command(paperboy, "-instance", instance, "-listen", addr)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	base := "http://" + addr
	if err := waitReady(base, logFile); err != nil {
		return fmt.Errorf("%w (log: %s)", err, filepath.Join(tmp, "paperboy.log"))
	}

	if serve {
		// A browser tool (scripts/ui-shots.mjs) takes the pictures. Print the
		// address, then keep the instance alive until stdin closes or the tool
		// gets a signal.
		fmt.Println("paperboy=" + base)
		if keep {
			fmt.Println("instance=" + instance)
		}
		waitForStop()
		return nil
	}

	if err := render(out, root, base, only); err != nil {
		return fmt.Errorf("%w (log: %s)", err, filepath.Join(tmp, "paperboy.log"))
	}
	return nil
}

// repoRoot walks up until it finds go.work.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.work not found")
		}
		dir = parent
	}
}

// build builds Paperboy and the plugins. With binDir the programs are taken
// from there.
func build(root, tmp, instance, binDir string) (string, error) {
	paperboy := filepath.Join(binDir, "paperboy")
	pluginsDir := filepath.Join(instance, "bin", "plugins")
	if binDir == "" {
		paperboy = filepath.Join(tmp, "paperboy")
		if err := goBuild(root, paperboy, "./server/cmd/paperboy"); err != nil {
			return "", err
		}
		for _, name := range plugins {
			if err := goBuild(root, filepath.Join(pluginsDir, name), "./plugins/cmd/"+name); err != nil {
				return "", err
			}
		}
		return paperboy, nil
	}
	abs, err := filepath.Abs(binDir)
	if err != nil {
		return "", err
	}
	for _, name := range plugins {
		if err := copyFile(filepath.Join(abs, name), filepath.Join(pluginsDir, name)); err != nil {
			return "", err
		}
	}
	return filepath.Join(abs, "paperboy"), nil
}

func goBuild(root, target, pkg string) error {
	fmt.Fprintln(os.Stderr, "building", pkg)
	cmd := exec.Command("go", "build", "-o", target, pkg)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("go build %s: %v\n%s", pkg, err, out)
	}
	return nil
}

// prepareInstance copies the examples and creates the directories Paperboy
// expects (ADR 0183).
func prepareInstance(root, instance, binDir string) error {
	for _, dir := range []string{"displays", "pages", "plans", "devices"} {
		if err := copyTree(filepath.Join(root, "examples", dir), filepath.Join(instance, "config", dir)); err != nil {
			return err
		}
	}
	for _, dir := range []string{"config/plugins", "bin/plugins"} {
		if err := os.MkdirAll(filepath.Join(instance, filepath.FromSlash(dir)), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// writeConfig writes config/paperboy.yaml and one file per plugin. Every plugin
// that reaches a remote service points at the mock; unifi points at its TLS
// listener.
func writeConfig(instance, base, tlsBase string) error {
	manifest := `format: 6
language: de
timezone: Europe/Berlin
defaults:
  refresh: 5m
`
	plugins := map[string]string{
		"weather":   fmt.Sprintf("config: {lat: 52.52, lon: 13.405, base: %q, refresh: 1h}\n", base),
		"evcc":      fmt.Sprintf("config: {url: %q}\n", base),
		"fuel":      fmt.Sprintf("config: {apikey: demo, lat: 52.52, lon: 13.405, radius: 5, base: %q}\n", base),
		"flight":    fmt.Sprintf("config: {lat: 52.52, lon: 13.405, radius: 25, base: %q, refresh: 10m, locations: [{label: BER, lat: 52.3667, lon: 13.5033}]}\n", base),
		"pokedex":   fmt.Sprintf("config: {pokemon: pikachu, base: %q}\n", base+"/api/v2"),
		"xkcd":      fmt.Sprintf("config: {comic: 927, base: %q}\n", base),
		"magic":     fmt.Sprintf("config: {mode: cards, cards: [Test Card], base: %q}\n", base+"/magic"),
		"countdown": "config: {}\n",
		"qr":        "config: {}\n",
		"dexcom": fmt.Sprintf(`config:
  account_name: demo@example.com
  password: demo
  app_id: d89443d2-327c-4a6f-89e5-496bbb0317db
  region: eu
  base: %q
  unit: mg/dL
  refresh: 5m
`, base),
		"departures": fmt.Sprintf(`config:
  base: %q
  stops:
    - {name: Marktplatz, stop: "Demo, Marktplatz"}
    - {name: Hauptbahnhof, stop: "Demo, Hauptbahnhof"}
  walk_minutes: 4
`, base+"/efa"),
		"myskoda":   fmt.Sprintf("config: {api_key: demo, vin: TMBJB9NY5RF999999, base: %q, refresh: 1h}\n", base),
		"vicare":    fmt.Sprintf("config: {client_id: demo, refresh_token: demo, base: %q, iam: %q, refresh: 10m}\n", base, base),
		"prusalink": fmt.Sprintf("config: {url: %q, api_key: demo, refresh: 1m}\n", base),
		"unifi":     fmt.Sprintf("config: {url: %q, api_key: demo, insecure: true, refresh: 1m}\n", tlsBase),
		"armory": fmt.Sprintf(`config:
  region: eu
  characters: [Thrall@frostwolf]
  client_id: demo
  client_secret: demo
  base: %q
  api_base: %q
  oauth_base: %q
`, base, base, base),
		"rss": fmt.Sprintf(`config:
  feeds:
    - {name: Tagesschau, url: %q}
    - {name: Heise, url: %q}
`, base+"/feeds/tagesschau.xml", base+"/feeds/heise.xml"),
		"calendar": fmt.Sprintf(`config:
  caldav: %q
  carddav: %q
  user: demo@example.com
  password: demo
  calendars: [Privat, Arbeit]
`, base+"/cal", base+"/card"),
		"timetable": `config:
  children:
    anna:
      periods: ["08:00", "08:45", "09:45", "10:30", "11:30", "12:15"]
      week:
        mon: [Mathe, Mathe, Deutsch, Englisch, Sport, Kunst]
        tue: [Bio, Chemie, Mathe, Mathe, Erdkunde, Musik]
        wed: [Deutsch, Deutsch, Englisch, Geschichte, Physik, ""]
        thu: [Mathe, Informatik, Informatik, Kunst, Sport, ""]
        fri: [Englisch, Biologie, Chemie, Religion, "-", ""]
    ben:
      periods: ["08:00", "08:50", "09:55", "10:45", "11:45"]
      duration: 50m
      week:
        mon: [Sachunterricht, Sachunterricht, Deutsch, Mathe, Sport]
        tue: [Mathe, Deutsch, Englisch, Kunst, Musik]
        wed: [Deutsch, Mathe, Sachunterricht, Sport, ""]
        thu: [Englisch, Mathe, Deutsch, Sachunterricht, Religion]
        fri: [Mathe, Englisch, Kunst, Musik, "-"]
`,
	}
	dir := filepath.Join(instance, "config", "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(instance, "config", "paperboy.yaml"), []byte(manifest), 0o644); err != nil {
		return err
	}
	for name, text := range plugins {
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// seedState fills the fuel history, which grows one point per refresh. The
// picture of the history widget shows a day of changes instead of one point.
// It also fills the dexcom history, so the profile and the ranges cover two
// weeks instead of the day the mock answers.
func seedState(instance, base string) error {
	dir := filepath.Join(instance, "state", "plugins", "fuel")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	nowUnix := time.Now().Unix()
	series := map[string][]map[string]any{}
	for i, name := range []string{"diesel", "e5", "e10"} {
		var points []map[string]any
		price := 1.789 + float64(i)*0.15
		for h := 48; h >= 0; h-- {
			if h%3 != 0 {
				continue
			}
			price += float64((h*7+i*3)%5-2) * 0.004
			points = append(points, map[string]any{"at": nowUnix - int64(h)*3600, "price": round3(price)})
		}
		series[name] = points
	}
	state := map[string]any{"version": 1, "key": fuelKey(), "series": series}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), data, 0o644); err != nil {
		return err
	}
	if err := seedDexcom(instance); err != nil {
		return err
	}

	// Device state makes the built-in device widgets show rows instead of
	// "?" (ADR 0115). LastSeen also keeps the plan demand alive. The readings
	// give the reading widget and the values of ADR 0163 a value in the docs.
	devices := filepath.Join(instance, "state", "devices")
	if err := os.MkdirAll(devices, 0o755); err != nil {
		return err
	}
	now := time.Now()
	readings := map[string]any{
		"temperature": map[string]any{"value": 21.5, "at": now},
		"humidity":    map[string]any{"value": 45.0, "at": now},
	}
	for mac, extra := range map[string]map[string]any{
		"AABBCCDDEE01": {"hardware": "e1001", "firmware": "v1.4.2", "battery_voltage": "3.89",
			"battery_percent": 76.0, "battery_mah": 3050.0, "battery_ma": -38.0, "rssi": "-67",
			"readings": readings, "wake_events": wakeEvents(now, 10*time.Minute, "uebersicht", false)},
		"AABBCCDDEE02": {"hardware": "esp32-lcd2004", "firmware": "v1.4.2", "rssi": "-54",
			"reported_power": "mains", "wake_events": wakeEvents(now, 5*time.Minute, "hinweise", true)},
	} {
		st := map[string]any{
			"api_key": "demo", "first_seen": now.AddDate(0, -2, 0),
			"last_seen": now.Add(-90 * time.Second), "last_refresh": 600,
			"rule": "tag", "page": 0,
		}
		for k, v := range extra {
			st[k] = v
		}
		data, err := json.Marshal(st)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(devices, mac+".json"), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// wakeEvents builds a day of wake events for the documentation pictures. A
// few entries carry a reason besides the plan timer, so the wake timeline
// shows its icons; the text display never paints a redraw.
func wakeEvents(now time.Time, interval time.Duration, page string, text bool) []map[string]any {
	var out []map[string]any
	start := now.Add(-24 * time.Hour)
	total := int((24*time.Hour + interval - 1) / interval)
	refresh := int(interval / time.Second)
	for i, at := 0, start; at.Before(now); i, at = i+1, at.Add(interval) {
		reason, awake := "timer", 8000
		timerSource := "ceiling"
		switch {
		case i == total-3:
			reason, awake, timerSource = "button", 10000, "plugin_hint"
		case i == total-2:
			reason, awake = "motion", 9000
		case i == 3 || i == 4 || i == 5:
			reason, awake = "button", 10000
		case i == 20:
			reason, awake = "motion", 9000
		case i == 60:
			reason, awake = "expose", 12000
		case i == 100:
			reason, awake = "powercycle", 20000
		}
		sleep := int64(interval / time.Millisecond)
		if i == 0 {
			sleep = 0
		}
		out = append(out, map[string]any{
			"at": at, "reason": reason, "sleep_ms": sleep, "awake_ms": awake,
			"page": page, "kind": "page", "redraw": !text && i%2 == 0,
			"refresh_s": refresh, "timer_source": timerSource,
		})
	}
	return out
}

// seedDexcom writes thirteen days of readings with a gap of four days, so the
// profile covers ten of fourteen days. The last 24 hours come from the mock.
func seedDexcom(instance string) error {
	dir := filepath.Join(instance, "state", "plugins", "dexcom")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	now := time.Now().UTC()
	type hour struct {
		minutes, values []int
	}
	hours := map[int64]*hour{}
	var keys []int64
	add := func(at time.Time) {
		h := at.Truncate(time.Hour).Unix()
		entry := hours[h]
		if entry == nil {
			entry = &hour{}
			hours[h] = entry
			keys = append(keys, h)
		}
		entry.minutes = append(entry.minutes, at.Minute())
		entry.values = append(entry.values, int(math.Round(demoGlucose(at)*10)))
	}
	// Days 13 to 1 back, without days 3 to 6: ten days with readings.
	for day := 13; day >= 1; day-- {
		if day >= 3 && day <= 6 {
			continue
		}
		from := now.Add(-time.Duration(day+1) * 24 * time.Hour)
		to := now.Add(-time.Duration(day) * 24 * time.Hour)
		for at := from.Truncate(time.Hour); at.Before(to); at = at.Add(5 * time.Minute) {
			if at.Before(from) {
				continue
			}
			add(at)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	history := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		history = append(history, map[string]any{
			"h": k, "m": hours[k].minutes, "v": hours[k].values})
	}
	state := map[string]any{
		"version": 2,
		"region":  "eu",
		"account": "demo@example.com",
		"history": history,
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "state.json"), data, 0o644)
}

// demoGlucose draws a plausible day with three meals and a day-to-day
// variation, in the unit of the mock account.
func demoGlucose(at time.Time) float64 {
	minute := float64(at.Hour()*60 + at.Minute())
	day := float64(at.Unix()/86400) / 3
	v := 125 + 28*math.Sin(2*math.Pi*(minute-300)/1440)
	v += 55 * math.Exp(-math.Pow((minute-480)/45, 2))
	v += 110 * math.Exp(-math.Pow((minute-780)/50, 2))
	v += 60 * math.Exp(-math.Pow((minute-1140)/55, 2))
	v -= 60 * math.Exp(-math.Pow((minute-180)/40, 2))
	v += 18 * math.Sin(day)
	v += 9 * math.Sin(float64(at.Unix())/2700)
	return math.Max(45, math.Min(295, v))
}

// fuelKey is the fingerprint of the demo location and key, as the plugin
// computes it.
func fuelKey() string {
	sum := sha256Sum(fmt.Sprintf("%s|%.5f|%.5f|%.2f", "demo", 52.52, 13.405, 5.0))
	return sum
}

// render fetches every page and widget that the docs show.
func render(out, root, base, only string) error {
	client := &http.Client{Timeout: 2 * time.Minute}
	for plugin, pages := range pageShots {
		if only != "" && plugin != only {
			continue
		}
		dir := filepath.Join(out, plugin)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		for _, page := range pages {
			display, device := "e1001", "wohnzimmer"
			file := page
			text := strings.HasSuffix(page, ".lcd2004") || page == "hinweise"
			if strings.HasSuffix(page, ".lcd2004") {
				display, device = "lcd2004", "lcd"
				file = strings.TrimSuffix(page, ".lcd2004")
			}
			if page == "hinweise" {
				display, device = "lcd2004", "lcd"
			}
			name := "page-" + file
			if text {
				name += "-lcd2004"
			}
			u := fmt.Sprintf("%s/api/preview/%s/%s?device=%s", base, display, file, device)
			data, err := getBody(client, u)
			if err != nil {
				return fmt.Errorf("%s: %w", page, err)
			}
			if text {
				// A text display answers its lines, not a PNG. The docs show
				// them as a code block that keeps the characters exact.
				if err := os.WriteFile(filepath.Join(dir, name+".txt"), data, 0o644); err != nil {
					return err
				}
				fmt.Println("text", plugin+"/"+name)
				continue
			}
			if !bytes.HasPrefix(data, []byte("\x89PNG")) {
				return fmt.Errorf("%s: not a PNG", page)
			}
			if err := os.WriteFile(filepath.Join(dir, name+".png"), data, 0o644); err != nil {
				return err
			}
			fmt.Println("page", plugin+"/"+name)
		}
	}
	widgets, err := describe(client, base)
	if err != nil {
		return err
	}
	for _, p := range widgets {
		if only != "" && p.Name != only {
			continue
		}
		dir := filepath.Join(out, p.Name)
		for _, w := range p.Description.Widgets {
			width, height := widgetShotSize()
			q := url.Values{"display": {"e1001"}, "width": {width}, "height": {height}, "device": {"wohnzimmer"}}
			for k, v := range widgetArgs[p.Name+"/"+w.Widget] {
				q.Set("arg."+k, v)
			}
			u := fmt.Sprintf("%s/api/widget/%s/%s?%s", base, p.Name, w.Widget, q.Encode())
			data, err := getBody(client, u)
			if err != nil {
				return fmt.Errorf("%s/%s: %w", p.Name, w.Widget, err)
			}
			if err := os.WriteFile(filepath.Join(dir, w.Widget+".png"), data, 0o644); err != nil {
				return err
			}
			fmt.Println("widget", p.Name+"/"+w.Widget)
			if alt, ok := widgetAltShots[p.Name+"/"+w.Widget]; ok {
				q := url.Values{"display": {"e1001"}, "width": {strconv.Itoa(alt.Width)}, "height": {strconv.Itoa(alt.Height)}, "device": {"wohnzimmer"}}
				for k, v := range widgetArgs[p.Name+"/"+w.Widget] {
					q.Set("arg."+k, v)
				}
				u := fmt.Sprintf("%s/api/widget/%s/%s?%s", base, p.Name, w.Widget, q.Encode())
				data, err := getBody(client, u)
				if err != nil {
					return fmt.Errorf("%s/%s %s: %w", p.Name, w.Widget, alt.Name, err)
				}
				name := w.Widget + "-" + alt.Name + ".png"
				if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
					return err
				}
				fmt.Println("widget", p.Name+"/"+name)
			}
		}
	}
	return nil
}

type pluginList struct {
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
}

// widgetShotSize picks a cell for the docs screenshot: a wide default of 400 ×
// 240 on the e1001, capped to the panel.
func widgetShotSize() (string, string) {
	return strconv.Itoa(400), strconv.Itoa(240)
}

// describe reads GET /api/plugins, which also starts every plugin once.
func describe(client *http.Client, base string) ([]pluginInfo, error) {
	var body pluginList
	resp, err := client.Get(base + "/api/plugins")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /api/plugins: %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	var out []pluginInfo
	for _, p := range body.Plugins {
		if p.Error != "" || p.Description == nil {
			fmt.Fprintf(os.Stderr, "plugin %s: %s\n", p.Name, p.Error)
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// getBody fetches a preview and reports a widget error header.
func getBody(client *http.Client, u string) ([]byte, error) {
	resp, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s: %s", u, resp.Status, strings.TrimSpace(string(data)))
	}
	if msg := resp.Header.Get("X-Widget-Error"); msg != "" {
		fmt.Fprintf(os.Stderr, "warning: %s: %s\n", u, msg)
	}
	return data, nil
}

// waitForStop blocks until stdin closes or the process gets a signal, so a
// caller can start the instance, take its pictures and stop it again.
func waitForStop() {
	done := make(chan struct{})
	go func() {
		io.Copy(io.Discard, os.Stdin)
		close(done)
	}()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	select {
	case <-done:
	case <-signals:
	}
}

// waitReady waits until the server answers the plugin list. That request also
// starts every plugin, so the first page render has its data.
func waitReady(base string, log *os.File) error {
	client := &http.Client{Timeout: 3 * time.Minute}
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(base + "/api/plugins")
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	log.Seek(0, io.SeekStart)
	sc := bufio.NewScanner(io.LimitReader(log, 4000))
	var tail []string
	for sc.Scan() {
		tail = append(tail, sc.Text())
	}
	return fmt.Errorf("paperboy did not answer in time: %s", strings.Join(tail, " | "))
}

// freeAddr takes a free loopback port.
func freeAddr() string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "127.0.0.1:8090"
	}
	defer ln.Close()
	return ln.Addr().String()
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o755)
}
