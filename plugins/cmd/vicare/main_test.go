package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

func f(v float64) *float64 { return &v }

// testSnapshot is one moment of a Vitocal 250-A with two circuits, hot water
// and a heat pump compressor.
func testSnapshot() *snapshot {
	return &snapshot{
		Updated: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC),
		Outside: f(4.2),
		Boiler:  f(52.0),
		Return:  f(38.0),
		Circuits: []circuit{
			{Index: 0, Room: f(21.5), RoomTarget: f(22.0), Supply: f(41.8), Target: f(45.2),
				Program: "normal", Mode: "dhwAndHeating", Curve: &curve{Slope: 0.6, Shift: 4}},
			{Index: 1, Room: f(19.0), RoomTarget: f(18.0), Supply: f(31.0), Target: f(33.4), Program: "reduced"},
		},
		DHW:        &dhw{Temp: f(48.0), Target: f(50.0), Charging: true, Mode: "balanced"},
		Compressor: &compressor{Active: true, Hours: f(13651.9), Starts: f(4012)},
	}
}

// testPlugin returns a plugin with a prepared snapshot, as Prepare leaves it.
func testPlugin(t *testing.T, lang string) *vicare {
	t.Helper()
	v := &vicare{
		client: &http.Client{}, clientID: "client", seedRefresh: "seed",
		base: defaultBase, iam: defaultIAM, refresh: 10 * time.Minute,
		model: "Vitocal 250-A", roles: []string{"type:heatpump"},
	}
	v.req = &plugin.Request{Language: lang, Timezone: "Europe/Berlin",
		Now: time.Date(2026, 11, 28, 10, 30, 0, 0, time.UTC)}
	v.loc, v.lang, v.cur = v.req.Location(), lang, testSnapshot()
	v.curModel, v.curRoles = v.model, v.roles
	return v
}

func TestConfigureChecksTheKeys(t *testing.T) {
	v := &vicare{}
	if err := v.Configure(plugin.Values{"client_id": "c", "refresh_token": "r"}, &plugin.Request{Version: 10}); err != nil {
		t.Fatal(err)
	}
	if v.clientID != "c" || v.seedRefresh != "r" || v.refresh != 10*time.Minute {
		t.Fatalf("configured %+v", v)
	}

	// E-mail and password alone seed the token chain; no refresh token is
	// needed.
	p := &vicare{}
	if err := p.Configure(plugin.Values{"client_id": "c", "email": "me@example.com", "password": "secret"},
		&plugin.Request{Version: 10}); err != nil {
		t.Fatal(err)
	}
	if p.email != "me@example.com" || p.password != "secret" || p.seedRefresh != "" {
		t.Fatalf("configured %+v", p)
	}

	cases := []struct {
		name string
		cfg  plugin.Values
		want string
	}{
		{"missing client", plugin.Values{"refresh_token": "r"}, "client_id"},
		{"missing token", plugin.Values{"client_id": "c"}, "refresh_token"},
		{"empty client", plugin.Values{"client_id": " ", "refresh_token": "r"}, "client_id"},
		{"unknown key", plugin.Values{"client_id": "c", "refresh_token": "r", "vin": "x"}, "vin"},
		{"bad refresh", plugin.Values{"client_id": "c", "refresh_token": "r", "refresh": "soon"}, "refresh"},
		{"email without password", plugin.Values{"client_id": "c", "email": "me@example.com"}, "password"},
		{"password without email", plugin.Values{"client_id": "c", "password": "secret"}, "email"},
	}
	for _, c := range cases {
		if err := (&vicare{}).Configure(c.cfg, &plugin.Request{Version: 10}); err == nil ||
			!strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}

func TestConfigureRejectsAnOldProtocol(t *testing.T) {
	err := (&vicare{}).Configure(plugin.Values{"client_id": "c", "refresh_token": "r"}, &plugin.Request{Version: 8})
	if err == nil || !strings.Contains(err.Error(), "protocol 9") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigureRaisesAShortRefresh(t *testing.T) {
	v := &vicare{}
	if err := v.Configure(plugin.Values{"client_id": "c", "refresh_token": "r", "refresh": "1m"},
		&plugin.Request{Version: 10}); err != nil {
		t.Fatal(err)
	}
	if v.refresh != minRefresh {
		t.Fatalf("refresh = %v", v.refresh)
	}
}

func configurePlugin(t *testing.T, cfg plugin.Values) *vicare {
	t.Helper()
	v := &vicare{base: defaultBase, iam: defaultIAM}
	if err := v.Configure(cfg, &plugin.Request{Version: 10}); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFingerprintFollowsTheConfiguration(t *testing.T) {
	a := configurePlugin(t, plugin.Values{"client_id": "c", "refresh_token": "r"})
	b := configurePlugin(t, plugin.Values{"client_id": "c", "refresh_token": "r", "device": "0"})
	c := configurePlugin(t, plugin.Values{"client_id": "c", "refresh_token": "other"})
	if a.fingerprint() != configurePlugin(t, plugin.Values{"client_id": "c", "refresh_token": "r"}).fingerprint() {
		t.Fatal("the same configuration must have the same fingerprint")
	}
	if a.fingerprint() == b.fingerprint() || a.fingerprint() == c.fingerprint() {
		t.Fatal("another configuration must have another fingerprint")
	}
	// Discovered IDs do not change the fingerprint of the configuration.
	before := a.fingerprint()
	a.installation, a.gateway, a.device, a.identified = "1", "GW", "0", true
	if a.fingerprint() != before {
		t.Fatal("discovered IDs must not change the fingerprint")
	}
}

func TestLoadStateTakesOverTheSnapshotAndTokens(t *testing.T) {
	v := configurePlugin(t, plugin.Values{"client_id": "c", "refresh_token": "r"})
	st := storedState{
		Version: stateVersion, Key: v.fingerprint(),
		Installation: "1", Gateway: "GW", Device: "0", Model: "Vitocal",
		Identified: true,
		Tokens:     &tokens{Access: "a", Refresh: "rotated", Expiry: time.Now().Add(time.Hour)},
		FetchedAt:  time.Now().Add(-time.Minute),
		Snapshot:   testSnapshot(),
	}
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.LoadState(data, nil); err != nil {
		t.Fatal(err)
	}
	if v.snap == nil || v.tokens == nil || v.tokens.Refresh != "rotated" ||
		v.installation != "1" || v.gateway != "GW" || v.device != "0" || !v.identified {
		t.Fatalf("loaded %+v", v)
	}

	other := configurePlugin(t, plugin.Values{"client_id": "c", "refresh_token": "another"})
	if err := other.LoadState(data, nil); err != nil {
		t.Fatal(err)
	}
	if other.snap != nil || other.tokens != nil {
		t.Fatal("a state of another configuration must be ignored")
	}
}

func TestStateSurvivesRestartAfterDiscovery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/iot/v2/equipment/installations"):
			w.Write([]byte(installationsAnswer()))
		case strings.Contains(r.URL.Path, "/features"):
			w.Write([]byte(featuresJSON))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := plugin.Values{"client_id": "client", "refresh_token": "seed", "base": srv.URL, "iam": srv.URL}
	first := configurePlugin(t, cfg)
	first.client = srv.Client()
	first.tokens = &tokens{Access: "a", Refresh: "rotated", Expiry: time.Now().Add(time.Hour)}
	if _, _, err := first.fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if first.installation != "111" || first.gateway != "GW1" || first.device != "0" || !first.identified {
		t.Fatalf("discovered %q %q %q identified=%v", first.installation, first.gateway, first.device, first.identified)
	}
	data := first.State()
	if data == nil {
		t.Fatal("discovery queued no state")
	}

	restarted := configurePlugin(t, cfg)
	if err := restarted.LoadState(data, nil); err != nil {
		t.Fatal(err)
	}
	if restarted.installation != "111" || restarted.gateway != "GW1" || restarted.device != "0" ||
		!restarted.identified || restarted.tokens == nil || restarted.tokens.Refresh != "rotated" {
		t.Fatalf("restarted plugin loaded %+v", restarted)
	}
}

func TestStateReportsPendingOnlyOnce(t *testing.T) {
	v := configurePlugin(t, plugin.Values{"client_id": "c", "refresh_token": "r"})
	v.mu.Lock()
	v.fetched = time.Now()
	v.queueLocked()
	v.mu.Unlock()
	data := v.State()
	if data == nil {
		t.Fatal("no state")
	}
	var st storedState
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	if st.Version != stateVersion || st.Key != v.fingerprint() {
		t.Fatalf("state = %+v", st)
	}
	if again := v.State(); again != nil {
		t.Fatal("the state was reported twice without a change")
	}
}

func TestDescribeDeclaresWidgetsAndValues(t *testing.T) {
	d := (&vicare{}).Describe()
	if d.Title != "ViCare" || d.Version != version() {
		t.Fatalf("description = %+v", d)
	}
	names := map[string]bool{}
	for _, w := range d.Widgets {
		names[w.Widget] = true
		if len(w.Sizes) == 0 || w.MinWidth == 0 || len(w.Kinds) == 0 {
			t.Errorf("%s: incomplete declaration %+v", w.Widget, w)
		}
	}
	for _, want := range []string{"heating", "values", "dhw", "burner", "overview", "curve"} {
		if !names[want] {
			t.Errorf("widget %q is not declared", want)
		}
	}
	if names["temperatures"] || names["status"] {
		t.Errorf("temperatures and status are replaced by values: %v", names)
	}
	values := map[string]bool{}
	for _, val := range d.Values {
		values[val.Name] = true
	}
	for _, want := range []string{"outside", "room", "room_target", "flow", "flow_target", "dhw", "dhw_target",
		"return", "boiler", "burner", "program", "state", "error", "curve_slope", "curve_shift"} {
		if !values[want] {
			t.Errorf("value %q is not declared", want)
		}
	}
}

func TestValues(t *testing.T) {
	v := testPlugin(t, "de")
	req := &plugin.Request{Language: "de", Values: []string{
		"outside", "room", "room_target", "flow", "flow_target", "dhw", "dhw_target",
		"return", "boiler", "burner", "program", "state", "error", "curve_slope", "curve_shift", "model", "updated",
	}}
	got, err := v.Values(req)
	if err != nil {
		t.Fatal(err)
	}
	if n := got["outside"].Number; n == nil || *n != 4.2 {
		t.Errorf("outside = %+v", got["outside"])
	}
	if n := got["room_target"].Number; n == nil || *n != 22 {
		t.Errorf("room_target = %+v", got["room_target"])
	}
	if n := got["return"].Number; n == nil || *n != 38 {
		t.Errorf("return = %+v", got["return"])
	}
	if n := got["boiler"].Number; n == nil || *n != 52 {
		t.Errorf("boiler = %+v", got["boiler"])
	}
	if n := got["flow"].Number; n == nil || *n != 41.8 {
		t.Errorf("flow = %+v", got["flow"])
	}
	if n := got["curve_slope"].Number; n == nil || *n != 0.6 {
		t.Errorf("curve_slope = %+v", got["curve_slope"])
	}
	if s := got["program"].Text; s == nil || *s != "Normal" {
		t.Errorf("program = %+v", got["program"])
	}
	if s := got["burner"].Text; s == nil || *s != "Kompressor an" {
		t.Errorf("burner = %+v", got["burner"])
	}
	if e := got["state"].Enum; e == nil || *e != "ok" {
		t.Errorf("state = %+v", got["state"])
	}
	if s := got["error"].Text; s == nil || *s != "–" {
		t.Errorf("error = %+v", got["error"])
	}
	if s := got["model"].Text; s == nil || *s != "Vitocal 250-A" {
		t.Errorf("model = %+v", got["model"])
	}
	if _, err := v.Values(&plugin.Request{Values: []string{"nope"}}); err == nil {
		t.Fatal("an unknown value must fail")
	}
}

func TestValuesFlowTargetFallsBackToTheCurve(t *testing.T) {
	v := testPlugin(t, "de")
	v.cur.Circuits[0].Target = nil
	got, err := v.Values(&plugin.Request{Language: "de", Values: []string{"flow_target"}})
	if err != nil {
		t.Fatal(err)
	}
	if n := got["flow_target"].Number; n == nil {
		t.Fatalf("flow_target = %+v", got["flow_target"])
	}
}

func TestValuesReportErrors(t *testing.T) {
	v := testPlugin(t, "en")
	v.cur.Errors = []message{{Code: "F.518", Description: "sensor"}}
	got, err := v.Values(&plugin.Request{Language: "en", Values: []string{"state"}})
	if err != nil {
		t.Fatal(err)
	}
	if e := got["state"].Enum; e == nil || *e != "error" {
		t.Fatalf("state = %+v", got["state"])
	}
}
