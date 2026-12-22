package paperboy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// pair performs what the operator does: read the code from the register answer
// and claim it. The next register then takes the key.
func pair(t *testing.T, s *Server, mac string) {
	t.Helper()
	rec := register(t, s, `{"mac":"`+mac+`"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("register before pairing %s: %d %s", mac, rec.Code, rec.Body)
	}
	code, _ := readChallenge(t, rec.Body.Bytes())
	if code == "" {
		t.Fatalf("no pairing code for %s: %d %s", mac, rec.Code, rec.Body)
	}
	// The claim is a UI route, so it needs the password when the instance has one.
	req := httptest.NewRequest(http.MethodPost, "/api/state/devices/"+mac+"/pair", strings.NewReader(`{"code":"`+code+`"}`))
	req.Header.Set("Content-Type", "application/json")
	if password := s.config().UI.Password; password != "" {
		req.SetBasicAuth("", password)
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pairing %s: %d %s", mac, rec.Code, rec.Body)
	}
}

func readChallenge(t *testing.T, body []byte) (code string, expires int) {
	t.Helper()
	var out struct {
		Error     string `json:"error"`
		Code      string `json:"code"`
		ExpiresIn int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("challenge: %v (%s)", err, body)
	}
	return out.Code, out.ExpiresIn
}

// TestPairingFlow: a configured MAC gets a code instead of a key, the operator's
// code hands the key out once, and the next register asks again.
func TestPairingFlow(t *testing.T) {
	s, _ := testServer(t)
	const mac = "aa:bb:cc:dd:ee:01"
	rec := register(t, s, `{"mac":"`+mac+`","hardware":"sticky","firmware":"2.9.0"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("register without pairing: %d %s", rec.Code, rec.Body)
	}
	code, expires := readChallenge(t, rec.Body.Bytes())
	if len(code) != pairLength || expires != int(pairTTL.Seconds()) {
		t.Fatalf("challenge: %q %d (%s)", code, expires, rec.Body)
	}
	for _, r := range code {
		if !strings.ContainsRune(pairAlphabet, r) {
			t.Fatalf("code %q uses a character that is hard to read", code)
		}
	}
	// A second register while the code is valid shows the same code: the panel
	// must not paint a new one every minute.
	if again := register(t, s, `{"mac":"`+mac+`"}`); !strings.Contains(again.Body.String(), code) {
		t.Fatalf("the code changed within its lifetime: %s", again.Body)
	}
	// A wrong code is refused and counted.
	if rec := request(t, s, http.MethodPost, "/api/state/devices/"+mac+"/pair", map[string]string{"code": "ZZZZZZ"}, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong code: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodPost, "/api/state/devices/"+mac+"/pair", map[string]string{"code": code}, nil); rec.Code != http.StatusOK {
		t.Fatalf("pairing: %d %s", rec.Code, rec.Body)
	}
	// The next register takes the key ...
	rec = register(t, s, `{"mac":"`+mac+`"}`)
	var reg struct{ Key string }
	if err := json.Unmarshal(rec.Body.Bytes(), &reg); err != nil || rec.Code != http.StatusOK || reg.Key == "" {
		t.Fatalf("register after pairing: %d %s", rec.Code, rec.Body)
	}
	// ... and only that one: the confirmation is consumed.
	rec = register(t, s, `{"mac":"`+mac+`"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("second register without pairing: %d %s", rec.Code, rec.Body)
	}
}

// TestPairingExpires: an old code is not accepted, and the next register shows
// a new one.
func TestPairingExpires(t *testing.T) {
	s, now := testServer(t)
	const mac = "aa:bb:cc:dd:ee:01"
	rec := register(t, s, `{"mac":"`+mac+`"}`)
	old, _ := readChallenge(t, rec.Body.Bytes())
	*now = now.Add(pairTTL + time.Minute)
	if rec := request(t, s, http.MethodPost, "/api/state/devices/"+mac+"/pair", map[string]string{"code": old}, nil); rec.Code != http.StatusGone {
		t.Fatalf("expired code: %d %s", rec.Code, rec.Body)
	}
	rec = register(t, s, `{"mac":"`+mac+`"}`)
	code, _ := readChallenge(t, rec.Body.Bytes())
	if code == old {
		t.Fatalf("the expired code %q came back", code)
	}
	if rec := request(t, s, http.MethodPost, "/api/state/devices/"+mac+"/pair", map[string]string{"code": code}, nil); rec.Code != http.StatusOK {
		t.Fatalf("new code: %d %s", rec.Code, rec.Body)
	}
}

// TestPairingTries: five wrong codes end the attempt; the display shows a new
// code afterwards.
func TestPairingTries(t *testing.T) {
	s, _ := testServer(t)
	const mac = "aa:bb:cc:dd:ee:01"
	register(t, s, `{"mac":"`+mac+`"}`)
	for i := 0; i < pairTries-1; i++ {
		if rec := request(t, s, http.MethodPost, "/api/state/devices/"+mac+"/pair", map[string]string{"code": "ZZZZZZ"}, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("attempt %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	if rec := request(t, s, http.MethodPost, "/api/state/devices/"+mac+"/pair", map[string]string{"code": "ZZZZZZ"}, nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("last attempt: %d %s", rec.Code, rec.Body)
	}
	// The next register issues a new code with fresh attempts.
	rec := register(t, s, `{"mac":"`+mac+`"}`)
	code, _ := readChallenge(t, rec.Body.Bytes())
	if rec := request(t, s, http.MethodPost, "/api/state/devices/"+mac+"/pair", map[string]string{"code": code}, nil); rec.Code != http.StatusOK {
		t.Fatalf("code after the limit: %d %s", rec.Code, rec.Body)
	}
}

// TestPairChallengeKeepsOneCode: a display repeats its register every 15
// seconds while its setup screen is up. It gets the same code, and only the
// first challenge is fresh, so the journal logs one line per code.
func TestPairChallengeKeepsOneCode(t *testing.T) {
	s, _ := testServer(t)
	now := s.now()
	st := &deviceState{}
	first, challenge, fresh := s.pairChallengeLocked(st, now)
	if !challenge || !fresh || first == "" {
		t.Fatalf("first challenge: %q %v %v", first, challenge, fresh)
	}
	again, challenge, fresh := s.pairChallengeLocked(st, now.Add(time.Minute))
	if !challenge || fresh || again != first {
		t.Fatalf("repeated challenge: %q %v %v, want %q without fresh", again, challenge, fresh, first)
	}
}

// TestPairingNeedsConfiguredDevice: a code belongs to a device file; a state
// file of unclaimed hardware cannot be paired.
func TestPairingNeedsConfiguredDevice(t *testing.T) {
	s, _ := testServer(t)
	const mac = "aa:bb:cc:dd:ee:99"
	if rec := register(t, s, `{"mac":"`+mac+`"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("unknown device: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodPost, "/api/state/devices/"+mac+"/pair", map[string]string{"code": "ABCDEF"}, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("pairing unclaimed hardware: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, s, http.MethodPost, "/api/state/devices/nope/pair", map[string]string{"code": "ABCDEF"}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid MAC: %d %s", rec.Code, rec.Body)
	}
}

// TestPairingInDeviceEditor: the device API names the pairing state, so the
// editor can offer the button and the code.
func TestPairingInDeviceEditor(t *testing.T) {
	cfg, _, err := loadConfigWith(t, "language: de\n", map[string]string{
		"test": "display_type: e1001\nmac: \"aa:bb:cc:dd:ee:01\"\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 11, 15, 12, 0, 0, 0, time.Local) }
	var out struct {
		Pairing pairingInfo `json:"pairing"`
	}
	request(t, s, http.MethodGet, "/api/devices/test", nil, &out)
	if out.Pairing.Paired || out.Pairing.Waiting || out.Pairing.MAC != "AA:BB:CC:DD:EE:01" {
		t.Fatalf("pairing before register: %+v", out.Pairing)
	}
	rec := register(t, s, `{"mac":"aa:bb:cc:dd:ee:01"}`)
	code, _ := readChallenge(t, rec.Body.Bytes())
	out.Pairing = pairingInfo{}
	request(t, s, http.MethodGet, "/api/devices/test", nil, &out)
	if out.Pairing.Paired || !out.Pairing.Waiting {
		t.Fatalf("pairing with a code on the panel: %+v", out.Pairing)
	}
	if rec := request(t, s, http.MethodPost, "/api/state/devices/AA:BB:CC:DD:EE:01/pair", map[string]string{"code": code}, nil); rec.Code != http.StatusOK {
		t.Fatalf("pairing: %d %s", rec.Code, rec.Body)
	}
	out.Pairing = pairingInfo{}
	request(t, s, http.MethodGet, "/api/devices/test", nil, &out)
	if !out.Pairing.Paired || out.Pairing.Waiting {
		t.Fatalf("pairing after the confirmation: %+v", out.Pairing)
	}

	// The confirmation is consumed by a register, which hands out the key.
	rec = register(t, s, `{"mac":"aa:bb:cc:dd:ee:01"}`)
	var reg struct{ Key string }
	if err := json.Unmarshal(rec.Body.Bytes(), &reg); err != nil || rec.Code != http.StatusOK || reg.Key == "" {
		t.Fatalf("register after the confirmation: %d %s", rec.Code, rec.Body)
	}

	// A later register without a key (the device lost it) gets a new code
	// while the old key is still in the state. The display must pair again,
	// and the editor must call it unpaired so the Pair button works (issue #322).
	rec = register(t, s, `{"mac":"aa:bb:cc:dd:ee:01"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("register with an old key and no pairing: %d %s", rec.Code, rec.Body)
	}
	code, _ = readChallenge(t, rec.Body.Bytes())
	out.Pairing = pairingInfo{}
	request(t, s, http.MethodGet, "/api/devices/test", nil, &out)
	if out.Pairing.Paired || !out.Pairing.Waiting {
		t.Fatalf("a waiting code must count as unpaired: %+v", out.Pairing)
	}
	if rec := request(t, s, http.MethodPost, "/api/state/devices/AA:BB:CC:DD:EE:01/pair", map[string]string{"code": code}, nil); rec.Code != http.StatusOK {
		t.Fatalf("pairing again: %d %s", rec.Code, rec.Body)
	}
}

// TestRegisterChallengeWritesNoIdentity: a configured display that still
// waits for pairing gets no hardware or contact fields in its state.
func TestRegisterChallengeWritesNoIdentity(t *testing.T) {
	s, _ := testServer(t)
	const mac = "aa:bb:cc:dd:ee:01"
	rec := registerFrom(t, s, "198.51.100.7:4321",
		`{"mac":"`+mac+`","hardware":"e1003","firmware":"9.9.9","family":"idf","power":"mains","touch":true}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("register before pairing: %d %s", rec.Code, rec.Body)
	}
	code, _ := readChallenge(t, rec.Body.Bytes())
	if code == "" {
		t.Fatalf("no pairing code: %s", rec.Body)
	}
	s.mu.Lock()
	st := s.state["AABBCCDDEE01"]
	s.mu.Unlock()
	if st == nil || st.PairCode != code || st.APIKey != "" || st.Hardware != "" || st.Firmware != "" ||
		st.FirmwareFamily != "" || st.ClientIP != "" || st.ReportedPower != "" || st.TouchReported {
		t.Fatalf("pairing challenge wrote device fields: %+v", st)
	}
}

// TestPairedRegisterWithoutPairingKeepsIdentity: a register without the
// pairing neither changes an already paired display's identity nor rotates
// its waiting pairing code. Only an authorized register updates the fields.
func TestPairedRegisterWithoutPairingKeepsIdentity(t *testing.T) {
	s, _ := testServer(t)
	const mac = "aa:bb:cc:dd:ee:01"
	pair(t, s, mac)
	rec := registerFrom(t, s, "192.0.2.10:1234",
		`{"mac":"`+mac+`","hardware":"sticky","firmware":"0.4.0","family":"esphome","power":"battery"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register after pairing: %d %s", rec.Code, rec.Body)
	}
	var reg struct{ Key string }
	if err := json.Unmarshal(rec.Body.Bytes(), &reg); err != nil || reg.Key == "" {
		t.Fatalf("register key: %v %s", err, rec.Body)
	}
	s.mu.Lock()
	before := *s.state["AABBCCDDEE01"]
	s.mu.Unlock()

	tampered := `{"mac":"` + mac + `","hardware":"e1003","firmware":"9.9.9","family":"idf","power":"mains","touch":true}`
	rec = registerFrom(t, s, "198.51.100.7:4321", tampered)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unpaired register: %d %s", rec.Code, rec.Body)
	}
	code, _ := readChallenge(t, rec.Body.Bytes())
	if code == "" {
		t.Fatalf("no pairing code for the unpaired register: %s", rec.Body)
	}
	s.mu.Lock()
	after := *s.state["AABBCCDDEE01"]
	s.mu.Unlock()
	if after.APIKey != before.APIKey || after.Hardware != "sticky" || after.Firmware != "0.4.0" ||
		after.FirmwareFamily != firmwareFamilyESPHome || after.ClientIP != "192.0.2.10" ||
		after.ReportedPower != powerBattery || after.TouchReported ||
		!after.FirstSeen.Equal(before.FirstSeen) || !after.LastSeen.Equal(before.LastSeen) {
		t.Fatalf("unpaired register changed the paired state: before %+v after %+v", before, after)
	}
	if after.PairCode != code || after.PairTries != 0 || after.PairAuthorized || after.PairExpiry.IsZero() {
		t.Fatalf("pairing challenge: code %q %+v", code, after)
	}

	// A repeated register keeps the waiting code and changes nothing else.
	rec = registerFrom(t, s, "203.0.113.9:5555", tampered)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("repeated unpaired register: %d %s", rec.Code, rec.Body)
	}
	again, _ := readChallenge(t, rec.Body.Bytes())
	if again != code {
		t.Fatalf("the waiting pairing code rotated: %q then %q", code, again)
	}
	s.mu.Lock()
	repeated := *s.state["AABBCCDDEE01"]
	s.mu.Unlock()
	if repeated.PairCode != code || !repeated.PairExpiry.Equal(after.PairExpiry) || repeated.PairTries != 0 ||
		repeated.Hardware != "sticky" || repeated.Firmware != "0.4.0" || repeated.ClientIP != "192.0.2.10" ||
		repeated.ReportedPower != powerBattery {
		t.Fatalf("repeated unpaired register changed the state: %+v", repeated)
	}

	// With the pairing confirmed, the next register updates the identity and
	// keeps the existing key.
	if rec := request(t, s, http.MethodPost, "/api/state/devices/"+mac+"/pair", map[string]string{"code": code}, nil); rec.Code != http.StatusOK {
		t.Fatalf("pairing: %d %s", rec.Code, rec.Body)
	}
	rec = registerFrom(t, s, "198.51.100.7:4321", tampered)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized register: %d %s", rec.Code, rec.Body)
	}
	var againReg struct{ Key string }
	if err := json.Unmarshal(rec.Body.Bytes(), &againReg); err != nil || againReg.Key != reg.Key {
		t.Fatalf("authorized register key: %v %s", err, rec.Body)
	}
	s.mu.Lock()
	authorized := *s.state["AABBCCDDEE01"]
	s.mu.Unlock()
	if authorized.Hardware != "e1003" || authorized.Firmware != "9.9.9" ||
		authorized.FirmwareFamily != firmwareFamilyIDF || authorized.ClientIP != "198.51.100.7" ||
		authorized.ReportedPower != powerMains || !authorized.TouchReported {
		t.Fatalf("authorized register did not update identity: %+v", authorized)
	}
}
