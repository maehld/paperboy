package paperboy

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// keyServer is a server with two display types and one device each, so a test
// can check that a key only reaches its own pages (ADR 0097).
func keyServer(t *testing.T, password string) *Server {
	t.Helper()
	cfg := &Config{Dir: t.TempDir(),
		Profiles: map[string]Profile{
			"small": {Width: 20, Height: 10, PPI: 125},
			"other": {Width: 20, Height: 10, PPI: 125},
		},
		Devices: []Device{
			{ID: "test", MAC: "aa:bb:cc:dd:ee:01", Profile: "small", Refresh: Duration(10 * time.Minute)},
			{ID: "zwei", MAC: "aa:bb:cc:dd:ee:02", Profile: "other", Refresh: Duration(10 * time.Minute)},
			{ID: "drei", MAC: "aa:bb:cc:dd:ee:03", Profile: "small", Refresh: Duration(10 * time.Minute)},
		},
		UI: UIConfig{Password: password}}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 11, 13, 12, 0, 0, 0, time.Local) }
	return s
}

// registerKey pairs a device and returns its key.
func registerKey(t *testing.T, s *Server, mac string) string {
	t.Helper()
	pair(t, s, mac)
	rec := register(t, s, `{"mac":"`+mac+`","hardware":"sticky"}`)
	var out struct{ Key string }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out.Key == "" {
		t.Fatalf("register %s: %d %s", mac, rec.Code, rec.Body)
	}
	return out.Key
}

// storeTestPage registers a rendered page of a display type.
func storeTestPage(s *Server, profile, name string) *renderedPage {
	return storeTestPageFor(s, profile, name, "")
}

// storeTestPageFor registers a rendered page; a non-empty device makes it a
// device-scoped render (ADR 0115). The pixels depend on the identity, so
// different pages and types get different hashes.
func storeTestPageFor(s *Server, profile, name, device string) *renderedPage {
	img := image.NewPaletted(image.Rect(0, 0, 20, 10), color.Palette{color.Gray{0}, color.Gray{255}})
	seed := hashBytes([]byte(profile + "/" + name + "/" + device))
	for i := range img.Pix {
		img.Pix[i] = uint8((int(seed[i%len(seed)]) + i) % 2)
	}
	data := encodePNG(img)
	rp := &renderedPage{data: data, hash: hashBytes(data), profile: profile, page: name, device: device,
		pix: img.Pix, rect: img.Rect}
	if device != "" {
		rp.key = profile + "/" + name + "/" + device
	}
	s.storePage(profile, name, rp)
	return rp
}

func imageRequest(t *testing.T, s *Server, key, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// TestPageDownloadsNeedTheDeviceKey walks what a page and a notice download do
// without, with a wrong and with another device's key (ADR 0097).
func TestPageDownloadsNeedTheDeviceKey(t *testing.T) {
	s := keyServer(t, "")
	key := registerKey(t, s, "aa:bb:cc:dd:ee:01")
	other := registerKey(t, s, "aa:bb:cc:dd:ee:02")
	rp := storeTestPage(s, "small", "eins")
	hint := s.notice("small", placeholderImage())

	for _, c := range []struct {
		name, key, path string
		want            int
	}{
		{"page without a key", "", "/pages/small/eins/" + rp.hash + ".png", http.StatusUnauthorized},
		{"page with a wrong key", "falsch", "/pages/small/eins/" + rp.hash + ".png", http.StatusUnauthorized},
		{"page of the own type", key, "/pages/small/eins/" + rp.hash + ".png", http.StatusOK},
		{"page of another type", other, "/pages/small/eins/" + rp.hash + ".png", http.StatusForbidden},
		{"notice without a key", "", hint.path, http.StatusUnauthorized},
		{"notice of the own type", key, hint.path, http.StatusOK},
		{"notice of another type", other, hint.path, http.StatusForbidden},
	} {
		rec := imageRequest(t, s, c.key, c.path)
		if rec.Code != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
		if rec.Code == http.StatusUnauthorized && rec.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("%s: a page download must not ask for the UI password", c.name)
		}
	}
	// The QOI the firmware asks for is behind the same check.
	rec := imageRequest(t, s, "", "/pages/small/eins/"+rp.hash+".png?format=qoi")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("qoi without a key: %d", rec.Code)
	}
}

// TestPageDownloadMatchesDisplayTypePageAndDevice refuses a known hash when
// the render belongs to another display type, page or device (ADR 0097, 0115).
func TestPageDownloadMatchesDisplayTypePageAndDevice(t *testing.T) {
	s := keyServer(t, "")
	small := registerKey(t, s, "aa:bb:cc:dd:ee:01")
	other := registerKey(t, s, "aa:bb:cc:dd:ee:02")
	drei := registerKey(t, s, "aa:bb:cc:dd:ee:03")
	eins := storeTestPage(s, "small", "eins")
	zwei := storeTestPage(s, "small", "zwei")
	foreign := storeTestPage(s, "other", "eins")
	ownScoped := storeTestPageFor(s, "small", "scoped", "test")
	otherScoped := storeTestPageFor(s, "small", "scoped", "drei")
	virtualScoped := storeTestPageFor(s, "small", "scoped", virtualDeviceID)

	for _, c := range []struct {
		name, key, path string
		want            int
	}{
		{"own shared page", small, "/pages/small/eins/" + eins.hash + ".png", http.StatusOK},
		{"hash of another display type on own path", small, "/pages/small/eins/" + foreign.hash + ".png", http.StatusNotFound},
		{"hash of another page", small, "/pages/small/eins/" + zwei.hash + ".png", http.StatusNotFound},
		{"another page path with own hash", small, "/pages/small/zwei/" + eins.hash + ".png", http.StatusNotFound},
		{"own device-scoped render", small, "/pages/small/scoped/" + ownScoped.hash + ".png", http.StatusOK},
		{"device-scoped render of another device", drei, "/pages/small/scoped/" + ownScoped.hash + ".png", http.StatusNotFound},
		{"other device-only render", small, "/pages/small/scoped/" + otherScoped.hash + ".png", http.StatusNotFound},
		{"virtual render on the device route", small, "/pages/small/scoped/" + virtualScoped.hash + ".png", http.StatusNotFound},
		{"other type asks for its own page", other, "/pages/other/eins/" + foreign.hash + ".png", http.StatusOK},
		{"other type asks for small page", other, "/pages/small/eins/" + eins.hash + ".png", http.StatusForbidden},
		{"virtual display reads its scoped render", "", "/ui/virtual/pages/small/scoped/" + virtualScoped.hash + ".png", http.StatusOK},
		{"virtual display asks for a real device render", "", "/ui/virtual/pages/small/scoped/" + ownScoped.hash + ".png", http.StatusNotFound},
	} {
		rec := imageRequest(t, s, c.key, c.path)
		if rec.Code != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
	}
}

// placeholderImage is a small paletted page for a notice.
func placeholderImage() *image.Paletted {
	img := image.NewPaletted(image.Rect(0, 0, 20, 10), color.Palette{color.Gray{0}, color.Gray{255}})
	return img
}

// TestDeviceImageServesTheLastPage gives the dashboard the image the panel
// received, behind the UI password, although the page route needs the device
// key (ADR 0040, 0097).
func TestDeviceImageServesTheLastPage(t *testing.T) {
	s := keyServer(t, "geheim")
	registerKey(t, s, "aa:bb:cc:dd:ee:01")
	rp := storeTestPage(s, "small", "eins")

	dev := s.config().Devices[0]
	s.mu.Lock()
	st := s.state[dev.stateKey()]
	st.LastPage, st.LastPageKind, st.LastPageHash = "eins", "page", rp.hash
	s.mu.Unlock()

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/devices/test/image", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("without the UI password: %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/devices/test/image", nil)
	req.SetBasicAuth("", "geheim")
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("last image: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !bytes.Equal(rec.Body.Bytes(), rp.data) {
		t.Fatal("the route must serve the image the device received")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache header: %q", rec.Header().Get("Cache-Control"))
	}
	// The dashboard names the pixel hash, and only that URL may be cached: the
	// page keeps its picture instead of fetching it on every tick (ADR 0106).
	for _, c := range []struct{ query, want string }{
		{"?h=" + rp.hash, "private, max-age=31536000, immutable"},
		{"?h=fremd", "no-store"},
		{"", "no-store"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/devices/test/image"+c.query, nil)
		req.SetBasicAuth("", "geheim")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%q: %d", c.query, rec.Code)
			continue
		}
		if got := rec.Header().Get("Cache-Control"); got != c.want {
			t.Errorf("%q: cache header %q, want %q", c.query, got, c.want)
		}
	}
	// An unknown device and a device without a served image are 404.
	for _, path := range []string{"/api/devices/unbekannt/image", "/api/devices/zwei/image"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.SetBasicAuth("", "geheim")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, rec.Code)
		}
	}
}

// TestDeviceImageServesANotice covers the notice kind, whose profile is checked
// against the device (ADR 0097).
func TestDeviceImageServesANotice(t *testing.T) {
	s := keyServer(t, "geheim")
	registerKey(t, s, "aa:bb:cc:dd:ee:01")
	hint := s.notice("small", placeholderImage())

	dev := s.config().Devices[0]
	s.mu.Lock()
	st := s.state[dev.stateKey()]
	st.LastPage, st.LastPageKind, st.LastPageHash = "", "notice", hint.hash
	s.mu.Unlock()

	req := httptest.NewRequest(http.MethodGet, "/api/devices/test/image", nil)
	req.SetBasicAuth("", "geheim")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("notice image: %d", rec.Code)
	}
	// A notice of the other display type is not shown on this card.
	s.mu.Lock()
	s.hints[hint.hash] = hintPage{data: []byte("fremd"), profile: "other"}
	s.mu.Unlock()
	req = httptest.NewRequest(http.MethodGet, "/api/devices/test/image", nil)
	req.SetBasicAuth("", "geheim")
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("notice of another type: %d", rec.Code)
	}
}
