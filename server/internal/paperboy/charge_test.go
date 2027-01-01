package paperboy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestChargeEpisodeStartAndEnd checks that a charging episode opens with the
// first gauge current above the idle threshold and closes with the next one
// below it, keeping the charge of both ends (issue #205).
func TestChargeEpisodeStartAndEnd(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	start := *now

	ma, percent := 568.0, 41.0
	dev.req.Battery = &syncBattery{Volts: 3.72, Percent: &percent, MA: &ma}
	displayPage(t, s, dev)

	key, err := deviceStateKey(planDeviceMAC)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	st := s.state[key]
	episode, last := st.Charge, st.LastCharge
	s.mu.Unlock()
	if episode == nil || !episode.Start.Equal(start) || !episode.End.IsZero() {
		t.Fatalf("running episode: %+v", episode)
	}
	if episode.From == nil || episode.From.Percent == nil || *episode.From.Percent != 41 {
		t.Fatalf("charge at the start: %+v", episode.From)
	}
	if last != nil {
		t.Fatalf("no episode has finished yet: %+v", last)
	}

	// A charge current that stays high keeps the same episode open.
	*now = now.Add(time.Hour)
	percent = 46
	displayPage(t, s, dev)
	s.mu.Lock()
	episode = s.state[key].Charge
	s.mu.Unlock()
	if episode == nil || !episode.Start.Equal(start) {
		t.Fatalf("an ongoing charge must keep its start: %+v", episode)
	}

	// The charger terminates: the episode ends with this sync's reading.
	*now = now.Add(time.Hour)
	ma, percent = 0, 50
	displayPage(t, s, dev)
	s.mu.Lock()
	st = s.state[key]
	episode, last = st.Charge, st.LastCharge
	s.mu.Unlock()
	if episode != nil {
		t.Fatalf("the episode must be closed: %+v", episode)
	}
	if last == nil || !last.Start.Equal(start) || !last.End.Equal(*now) {
		t.Fatalf("finished episode: %+v", last)
	}
	if last.From == nil || last.From.Percent == nil || *last.From.Percent != 41 {
		t.Fatalf("charge at the start: %+v", last.From)
	}
	if last.To == nil || last.To.Percent == nil || *last.To.Percent != 50 {
		t.Fatalf("charge at the end: %+v", last.To)
	}
	if got, hint := chargeText(*st, s.now()); got != "just now · 41 → 50 %" || hint != "" {
		t.Fatalf("details line %q with hint %q", got, hint)
	}
}

// TestChargeEpisodeFromChargerState checks that the charger's own state opens
// and closes an episode when the hardware reports one, and that a reading with
// neither a charger state nor a gauge current opens none (issue #630).
func TestChargeEpisodeFromChargerState(t *testing.T) {
	now := time.Date(2026, time.October, 21, 8, 0, 0, 0, time.UTC)
	yes, no := true, false
	percent := 41.0
	st := &deviceState{}
	trackCharge(st, &syncBattery{Volts: 3.72, Percent: &percent, Charging: &yes}, now)
	if st.Charge == nil || !st.Charge.Start.Equal(now) {
		t.Fatalf("the charger state must open an episode: %+v", st.Charge)
	}
	percent = 50
	trackCharge(st, &syncBattery{Volts: 4.02, Percent: &percent, Charging: &no}, now.Add(2*time.Hour))
	if st.Charge != nil || st.LastCharge == nil || !st.LastCharge.End.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("the charger state must close the episode: %+v %+v", st.Charge, st.LastCharge)
	}

	plain := &deviceState{}
	trackCharge(plain, &syncBattery{Volts: 3.9}, now)
	if plain.Charge != nil || plain.LastCharge != nil {
		t.Fatalf("a plain reading must not open an episode: %+v", plain)
	}
}

// TestChargeSourceNameHasNoSeries checks that only a reported charger state or
// gauge current names a stored charge source.
func TestChargeSourceNameHasNoSeries(t *testing.T) {
	yes, no := true, false
	ma := 500.0
	for _, c := range []struct {
		name string
		b    *syncBattery
		want string
	}{
		{"charger on", &syncBattery{Charging: &yes}, "charger"},
		{"charger off", &syncBattery{Charging: &no}, "charger"},
		{"gauge", &syncBattery{MA: &ma}, "gauge"},
		{"neither", &syncBattery{Volts: 3.9}, ""},
		{"nil", nil, ""},
	} {
		if got := chargeSourceName(c.b); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestLegacyEpisodeCloseSources checks that closing an old episode never
// stores a series source, keeps a reported close source, and omits an empty
// source from the JSON (ADR 0293).
func TestLegacyEpisodeCloseSources(t *testing.T) {
	now := time.Date(2026, time.October, 21, 8, 0, 0, 0, time.UTC)
	no := false
	ma := 0.0
	for _, c := range []struct {
		name   string
		source string
		close  *syncBattery
		want   string
	}{
		{"empty episode, plain close", "", &syncBattery{Volts: 3.9}, ""},
		{"series episode, plain close", "series", &syncBattery{Volts: 3.9}, ""},
		{"empty episode, charger close", "", &syncBattery{Volts: 3.9, Charging: &no}, "charger"},
		{"empty episode, gauge close", "", &syncBattery{Volts: 3.9, MA: &ma}, "gauge"},
	} {
		st := &deviceState{Charge: &chargeEpisode{Start: now.Add(-time.Hour), Source: c.source}}
		row := trackCharge(st, c.close, now)
		if row == nil || row.Source != c.want {
			t.Fatalf("%s: row = %+v, want source %q", c.name, row, c.want)
		}
		if st.LastCharge == nil || st.LastCharge.Source != c.want {
			t.Fatalf("%s: state source = %+v, want %q", c.name, st.LastCharge, c.want)
		}
		data, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "series") {
			t.Fatalf("%s: charge row stored a series source: %s", c.name, data)
		}
		if c.want == "" && strings.Contains(string(data), `"source"`) {
			t.Fatalf("%s: empty source was not omitted: %s", c.name, data)
		}
		if c.want != "" && !strings.Contains(string(data), `"source":"`+c.want+`"`) {
			t.Fatalf("%s: row misses source %q: %s", c.name, c.want, data)
		}
	}
}

// TestChargeText checks the details line: only what the hardware reported is
// shown, so a gauge without a percentage falls back to the voltage.
func TestChargeText(t *testing.T) {
	now := time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)
	start, end := now.Add(-3*time.Hour), now.Add(-2*time.Hour)
	low, high := 41.0, 50.0
	episode := func(from, to *chargeReading) *chargeEpisode {
		return &chargeEpisode{Start: start, From: from, End: end, To: to}
	}
	for _, c := range []struct {
		name string
		st   deviceState
		want string
	}{
		{"percent", deviceState{LastCharge: episode(
			&chargeReading{Percent: &low, Volts: "3.72"},
			&chargeReading{Percent: &high, Volts: "4.02"})}, "2 h ago · 41 → 50 %"},
		{"voltage without a percentage", deviceState{LastCharge: episode(
			&chargeReading{Volts: "3.72"}, &chargeReading{Volts: "4.02"})}, "2 h ago · 3.72 → 4.02 V"},
		{"no reading", deviceState{LastCharge: episode(nil, nil)}, "2 h ago"},
		{"never charged", deviceState{}, ""},
	} {
		if got, _ := chargeText(c.st, now); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestInferredCharge checks that hardware without a charger state or a gauge
// shows the age of the newest rise of the hourly series, and that the tooltip
// marks the value as estimated (issue #630).
func TestInferredCharge(t *testing.T) {
	now := runtimeStart.Add(4 * time.Hour)
	// 40 % to 55 % in two hours, then flat: the charge ends at the top.
	charge := deviceState{BatteryHistory: history(time.Hour, 40, 48, 55, 55)}
	got, hint := chargeText(charge, now)
	if got != "2 h ago" {
		t.Fatalf("inferred charge %q, want %q", got, "2 h ago")
	}
	if !strings.Contains(hint, "Estimated from the hourly battery series") {
		t.Fatalf("inferred charge needs a hint: %q", hint)
	}
	if !strings.Contains(hint, "no charger or gauge") {
		t.Fatalf("hint must name the source: %q", hint)
	}

	// A reported episode wins over the series, even when the series shows a
	// rise too.
	reported := charge
	end := runtimeStart.Add(2 * time.Hour)
	reported.LastCharge = &chargeEpisode{End: end}
	if got, hint := chargeText(reported, now); got != "2 h ago" || hint != "" {
		t.Fatalf("a reported charge must win: %q %q", got, hint)
	}

	// A rise below the threshold is no charge.
	small := deviceState{BatteryHistory: history(time.Hour, 40, 44, 45, 45)}
	if got, hint := chargeText(small, now); got != "" || hint != "" {
		t.Fatalf("a small rise is no charge: %q %q", got, hint)
	}
}

// TestChargeEpisodeSurvivesRestart checks that an episode in the state file is
// still there after a restart, so a charge that ends while Paperboy is down is
// counted at the next sync.
func TestChargeEpisodeSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, time.October, 21, 8, 0, 0, 0, time.UTC)
	percent, ma := 41.0, 568.0
	st := &deviceState{APIKey: "key-1"}
	trackCharge(st, &syncBattery{Volts: 3.72, Percent: &percent, MA: &ma}, now)
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AABBCCDDEE01.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := loadDeviceStates(dir)
	if err != nil {
		t.Fatal(err)
	}
	restarted := loaded["AABBCCDDEE01"]
	if restarted == nil || restarted.Charge == nil || !restarted.Charge.Start.Equal(now) {
		t.Fatalf("episode after restart: %+v", restarted)
	}
	// The charge ended while the service was down: the next sync closes it.
	trackCharge(restarted, &syncBattery{Volts: 4.02, Percent: &percent, MA: new(float64)}, now.Add(6*time.Hour))
	if restarted.Charge != nil || restarted.LastCharge == nil || !restarted.LastCharge.End.Equal(now.Add(6*time.Hour)) {
		t.Fatalf("episode closed after restart: %+v %+v", restarted.Charge, restarted.LastCharge)
	}
}

// TestDashboardLastCharge checks that the card's details name the last charge.
func TestDashboardLastCharge(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	ma, percent := 568.0, 41.0
	dev.req.Battery = &syncBattery{Volts: 3.72, Percent: &percent, MA: &ma}
	displayPage(t, s, dev)

	body := htmlRequest(t, s, "/ui/devices/test").Body.String()
	if strings.Contains(body, "Last charge") {
		t.Fatalf("a running charge adds no line: %s", body)
	}

	*now = now.Add(2 * time.Hour)
	ma, percent = 0, 50
	displayPage(t, s, dev)
	body = htmlRequest(t, s, "/ui/devices/test").Body.String()
	for _, want := range []string{"<dt>Last charge</dt>", "just now · 41 → 50 %"} {
		if !strings.Contains(body, want) {
			t.Fatalf("device card misses %q: %s", want, body)
		}
	}
}

// TestDashboardInferredCharge checks that hardware without a charger state or a
// gauge gets a Last charge line from the hourly series, with a tooltip that
// marks it as estimated (issue #630).
func TestDashboardInferredCharge(t *testing.T) {
	s, now := planServer(t, testPlan)
	dev := planDevice(t, s)
	for i, percent := range []float64{40, 48, 56, 60, 60} {
		if i > 0 {
			*now = now.Add(time.Hour)
		}
		p := percent
		dev.req.Battery = &syncBattery{Volts: 3.9, Percent: &p}
		displayPage(t, s, dev)
	}
	body := htmlRequest(t, s, "/ui/devices/test").Body.String()
	for _, want := range []string{
		"<dt>Last charge</dt>",
		`title="Estimated from the hourly battery series: no charger or gauge reports this charge."`,
		"1 h ago",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("device card misses %q: %s", want, body)
		}
	}
}
