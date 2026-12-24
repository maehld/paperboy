package paperboy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// testServerWithPassword is testServer with a UI password (ADR 0096).
func testServerWithPassword(t *testing.T, password string) *Server {
	t.Helper()
	return testServerWithUI(t, UIConfig{Password: password})
}

// testServerWithUI builds a server with an explicit ui section.
func testServerWithUI(t *testing.T, ui UIConfig) *Server {
	t.Helper()
	cfg := &Config{Dir: t.TempDir(), Profiles: map[string]Profile{"small": {Width: 40, Height: 20, PPI: 125, Levels: 4}},
		Devices: []Device{{ID: "test", MAC: "aa:bb:cc:dd:ee:01", Profile: "small", Refresh: Duration(10 * time.Minute)}},
		UI:      ui}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.Local)
	s.now = func() time.Time { return now }
	return s
}

// sampleRequest builds a request that matches a route pattern: path values
// become "x" and the root pattern becomes "/".
func sampleRequest(t *testing.T, pattern string) *http.Request {
	t.Helper()
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		t.Fatalf("route pattern %q has no method", pattern)
	}
	path = strings.ReplaceAll(path, "/{$}", "/")
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") {
			parts[i] = "x"
		}
	}
	return httptest.NewRequest(method, strings.Join(parts, "/"), nil)
}

// TestUIHostAllowlistStopsRebinding: with ui.hosts set, the UI refuses a
// request whose Host names another site, because DNS rebinding makes Origin and
// Host agree (ADR 0136). The check ignores the port and the case.
func TestUIHostAllowlistStopsRebinding(t *testing.T) {
	s := testServerWithUI(t, UIConfig{Hosts: []string{"paperboy.local"}})
	h := s.Handler()
	status := func(host string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := status("evil.example:8090"); code != http.StatusForbidden {
		t.Errorf("rebinding host: %d, want 403", code)
	}
	if code := status("paperboy.local:8090"); code != http.StatusOK {
		t.Errorf("configured host: %d, want 200", code)
	}
	if code := status("PAPERBOY.LOCAL"); code != http.StatusOK {
		t.Errorf("configured host in other case: %d, want 200", code)
	}
}

// TestUISecurityHeaders pins the clickjacking protection: a framed page sends
// same-origin writes and passes the CSRF check, so the browser must refuse the
// frame (ADR 0136).
func TestUISecurityHeaders(t *testing.T) {
	s, _ := testServer(t)
	h := s.Handler()
	for _, path := range []string{"/", "/api/devices"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options %q, want DENY", path, got)
		}
		if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors 'none'") {
			t.Errorf("%s: Content-Security-Policy %q", path, got)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options %q, want nosniff", path, got)
		}
	}
}

// TestUIConfigRejectsAForeignHostEntry keeps a URL out of ui.hosts; the
// comparison expects a bare host name.
func TestUIConfigRejectsAForeignHostEntry(t *testing.T) {
	cfg := &Config{Profiles: map[string]Profile{"small": {Width: 40, Height: 20, PPI: 125, Levels: 4}},
		UI: UIConfig{Hosts: []string{"http://paperboy.local"}}}
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "ui: hosts") {
		t.Fatalf("URL in ui.hosts: %v", err)
	}
}

// TestUIRequiresPassword walks the UI table: every route answers 401 without
// credentials, whatever the handler would do (ADR 0096). A new UI route is
// therefore covered by this test without being listed here.
func TestUIRequiresPassword(t *testing.T) {
	s := testServerWithPassword(t, "geheim")
	h := s.Handler()
	if len(s.uiRoutes()) < 40 {
		t.Fatalf("UI table has only %d routes; did the split drop entries?", len(s.uiRoutes()))
	}
	for _, r := range s.uiRoutes() {
		req := sampleRequest(t, r.pattern)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without credentials: %d, want 401 (%s)", r.pattern, rec.Code, rec.Body)
			continue
		}
		if got := rec.Header().Get("WWW-Authenticate"); !strings.Contains(got, `Basic realm="Paperboy"`) {
			t.Errorf("%s: WWW-Authenticate %q", r.pattern, got)
		}
	}
}

// TestUIDeviceRoutesStayOpen walks the device table: none of those routes may
// run into the UI password, because the firmware sends no Basic credentials
// (ADR 0042, 0096).
func TestUIDeviceRoutesStayOpen(t *testing.T) {
	s := testServerWithPassword(t, "geheim")
	h := s.Handler()
	prefixes := []string{"/api/device/", "/pages/", "/hints/", "/firmware/"}
	for _, r := range s.deviceRoutes() {
		_, path, _ := strings.Cut(r.pattern, " ")
		open := false
		for _, p := range prefixes {
			if strings.HasPrefix(path, p) {
				open = true
			}
		}
		if !open {
			t.Errorf("device route %s is not under %v: is it really a device route?", r.pattern, prefixes)
		}
		req := sampleRequest(t, r.pattern)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("%s hit the UI password: %d %s", r.pattern, rec.Code, rec.Body)
		}
	}
}

// TestUIPasswordAllowsAccess checks the other direction: the right password
// opens the UI, a wrong one does not, and the device registration keeps working
// next to it.
func TestUIPasswordAllowsAccess(t *testing.T) {
	s := testServerWithPassword(t, "geheim")
	h := s.Handler()
	get := func(password string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
		if password != "" {
			req.SetBasicAuth("paperboy", password)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := get(""); code != http.StatusUnauthorized {
		t.Fatalf("no credentials: %d", code)
	}
	if code := get("falsch"); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	if code := get("geheim "); code != http.StatusUnauthorized {
		t.Fatalf("password with trailing space: %d", code)
	}
	if code := get("geheim"); code != http.StatusOK {
		t.Fatalf("right password: %d", code)
	}
	// The device API keeps its own model: pairing and register need no password.
	pair(t, s, "aa:bb:cc:dd:ee:01")
	rec := register(t, s, `{"mac":"aa:bb:cc:dd:ee:01","hardware":"sticky"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"key"`) {
		t.Fatalf("register with a UI password: %d %s", rec.Code, rec.Body)
	}
}

// TestUIWithoutPasswordIsOpen keeps an instance that never set ui.password
// working, which is what every v2 instance does today.
func TestUIWithoutPasswordIsOpen(t *testing.T) {
	s, _ := testServer(t)
	for _, path := range []string{"/ui", "/api/devices", "/api/pages", "/"} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code == http.StatusUnauthorized {
			t.Errorf("%s without a configured password: 401", path)
		}
	}
}

// TestUIWrongMethodStaysOnUISide keeps the classification independent of the
// method: a UI path with a method no UI route accepts answers 401 (and 405 with
// the password), not the device API's 404.
func TestUIWrongMethodStaysOnUISide(t *testing.T) {
	s := testServerWithPassword(t, "geheim")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/pages/x", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/pages/x without credentials: %d, want 401", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/pages/x", nil)
	req.SetBasicAuth("", "geheim")
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/pages/x with credentials: %d, want 405", rec.Code)
	}
}

// TestUICrossSiteWritesRefused blocks the cross-site form post that a browser
// would sign with its cached credentials (ADR 0096). Writes without an Origin
// (curl, tests) stay allowed.
func TestUICrossSiteWritesRefused(t *testing.T) {
	s := testServerWithPassword(t, "geheim")
	cases := []struct {
		name   string
		origin string
		secret string
		want   int
	}{
		{"cross-site with credentials", "http://evil.example", "geheim", http.StatusForbidden},
		{"opaque origin with credentials", "null", "geheim", http.StatusForbidden},
		{"cross-site, fetch metadata", "http://evil.example", "geheim", http.StatusForbidden},
		{"same origin", "http://example.com", "geheim", http.StatusBadRequest},
		{"no origin", "", "geheim", http.StatusBadRequest},
		{"cross-site without credentials", "http://evil.example", "", http.StatusForbidden},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/preview/small", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		if c.name == "cross-site, fetch metadata" {
			req.Header.Set("Sec-Fetch-Site", "cross-site")
		}
		if c.secret != "" {
			req.SetBasicAuth("", c.secret)
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
	}
}

// TestUIReadsIgnoreCrossSite keeps GET requests working from anywhere; the
// origin check only guards writes.
func TestUIReadsIgnoreCrossSite(t *testing.T) {
	s := testServerWithPassword(t, "geheim")
	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	req.Header.Set("Origin", "http://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.SetBasicAuth("", "geheim")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cross-site read: %d", rec.Code)
	}
}

// TestDegradedUIKeepsPasswordAndHosts: when the manifest itself is readable
// but a display or device file breaks LoadConfig, the degraded server keeps
// ui.password and ui.hosts (ADR 0253).
func TestDegradedUIKeepsPasswordAndHosts(t *testing.T) {
	cases := []struct {
		name string
		seed func(t *testing.T, dir string)
	}{
		{"broken display file", func(t *testing.T, dir string) {
			writeDisplayFile(t, dir, "e1001", "size: [\n")
		}},
		{"broken device file", func(t *testing.T, dir string) {
			writeDisplayFile(t, dir, "e1001", reloadDisplay)
			writeDeviceFile(t, dir, "flur", "display_type: [\n")
		}},
		{"broken manifest section", func(t *testing.T, dir string) {
			writeConfig(t, dir, reloadConfig+"unknown_field: 1\nui:\n  password: geheim\n  hosts: [paperboy.local]\n")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, reloadConfig+"ui:\n  password: geheim\n  hosts: [paperboy.local]\n")
			tc.seed(t, dir)
			if _, err := LoadConfig(dir); err == nil {
				t.Fatal("unexpected: broken instance loads")
			}
			cfg := DegradedConfig(dir)
			if cfg.UI.Password != "geheim" || cfg.UI.LoopbackOnly ||
				len(cfg.UI.Hosts) != 1 || cfg.UI.Hosts[0] != "paperboy.local" {
				t.Fatalf("degraded ui: %+v", cfg.UI)
			}
			s, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			h := s.Handler()
			request := func(password, host string) int {
				req := httptest.NewRequest(http.MethodGet, "/api/profiles", nil)
				req.Host = host
				if password != "" {
					req.SetBasicAuth("", password)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				return rec.Code
			}
			if code := request("", "paperboy.local"); code != http.StatusUnauthorized {
				t.Fatalf("degraded UI without password: %d, want 401", code)
			}
			if code := request("falsch", "paperboy.local"); code != http.StatusUnauthorized {
				t.Fatalf("degraded UI with wrong password: %d, want 401", code)
			}
			if code := request("geheim", "evil.example"); code != http.StatusForbidden {
				t.Fatalf("degraded UI with foreign host: %d, want 403", code)
			}
			if code := request("geheim", "paperboy.local"); code != http.StatusOK {
				t.Fatalf("degraded UI with password: %d, want 200", code)
			}
		})
	}
}

// TestDegradedUIReReadsUIOnRetry: a degraded server picks up a ui section that
// becomes readable while another file still breaks LoadConfig (ADR 0253).
func TestDegradedUIReReadsUIOnRetry(t *testing.T) {
	dir := t.TempDir()
	writeDisplayFile(t, dir, "e1001", "size: [\n")
	cfg := DegradedConfig(dir)
	if !cfg.UI.LoopbackOnly {
		t.Fatalf("missing manifest must limit the UI to loopback: %+v", cfg.UI)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	writeConfig(t, dir, reloadConfig+"ui:\n  password: geheim\n")
	req := httptest.NewRequest(http.MethodGet, "/api/profiles", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("remote request after the manifest repair: %d, want 401 (%s)", rec.Code, rec.Body)
	}
}

// TestDegradedUILoopbackOnlyWhenUIUnreadable: when paperboy.yaml or its ui
// section cannot be read, a degraded server refuses remote UI requests and
// keeps serving loopback clients (ADR 0253).
func TestDegradedUILoopbackOnlyWhenUIUnreadable(t *testing.T) {
	cases := []struct {
		name  string
		write func(t *testing.T, dir string)
	}{
		{"missing manifest", func(t *testing.T, dir string) {}},
		{"malformed manifest", func(t *testing.T, dir string) {
			writeConfig(t, dir, "format: 6\nlanguage: [\n")
		}},
		{"unset password variable", func(t *testing.T, dir string) {
			t.Setenv("TEST_UI_PASSWORD_UNSET", "")
			writeConfig(t, dir, reloadConfig+"ui:\n  password: \"${TEST_UI_PASSWORD_UNSET}\"\n")
		}},
		{"invalid host", func(t *testing.T, dir string) {
			writeConfig(t, dir, reloadConfig+"ui:\n  hosts: [\"http://paperboy.local\"]\n")
		}},
		{"unknown ui key", func(t *testing.T, dir string) {
			writeConfig(t, dir, reloadConfig+"ui:\n  passwrod: geheim\n")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.write(t, dir)
			if _, err := LoadConfig(dir); err == nil {
				t.Fatal("unexpected: broken instance loads")
			}
			cfg := DegradedConfig(dir)
			if !cfg.UI.LoopbackOnly {
				t.Fatalf("degraded ui is not loopback only: %+v", cfg.UI)
			}
			s, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			h := s.Handler()
			request := func(remote string) int {
				req := httptest.NewRequest(http.MethodGet, "/api/profiles", nil)
				req.RemoteAddr = remote
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				return rec.Code
			}
			if code := request("192.0.2.10:1234"); code != http.StatusForbidden {
				t.Fatalf("remote request: %d, want 403", code)
			}
			if code := request("127.0.0.1:1234"); code != http.StatusOK {
				t.Fatalf("loopback request: %d, want 200", code)
			}
		})
	}
}

// TestUIPasswordFromEnvironment pins the ${VAR} expansion in ui.password.
func TestUIPasswordFromEnvironment(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	t.Setenv("TEST_UI_PASSWORD", "geheim")
	cfg, _, err := loadInstance(t, validConfig+"ui:\n  password: \"${TEST_UI_PASSWORD}\"\n", validDisplays, validDevices)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UI.Password != "geheim" {
		t.Fatalf("password: %q", cfg.UI.Password)
	}
}

// TestUIPasswordUnsetVariable fails like any other secret (ADR 0049).
func TestUIPasswordUnsetVariable(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	_, _, err := loadInstance(t, validConfig+"ui:\n  password: \"${TEST_UI_PASSWORD_MISSING}\"\n", validDisplays, validDevices)
	if err == nil || !strings.Contains(err.Error(), "TEST_UI_PASSWORD_MISSING") {
		t.Fatalf("unset variable: %v", err)
	}
}
