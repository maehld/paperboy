package paperboy

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationModeServesPageAndRuns(t *testing.T) {
	dir := writeFormat5Instance(t)
	ok, err := CanMigrate(dir)
	if err != nil || !ok {
		t.Fatalf("CanMigrate = %v, %v", ok, err)
	}
	called := 0
	h, err := NewMigrationHandler(dir, func() error { called++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	handler := h.Handler()

	// Device routes answer 503 while the migration runs.
	req := httptest.NewRequest(http.MethodPost, "/api/device/sync", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("device sync during migration: %d", rec.Code)
	}

	// The page is behind the UI password of the old manifest.
	req = httptest.NewRequest(http.MethodGet, "/ui/migrate", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("migration page without password: %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/ui/migrate", nil)
	req.SetBasicAuth("", "secret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "config/pages/uebersicht.yaml") ||
		!strings.Contains(body, "Migrate now") || !strings.Contains(body, "format 5") {
		t.Fatalf("migration page: %d %s", rec.Code, body)
	}

	// Confirm runs the migration and calls the transition callback.
	req = httptest.NewRequest(http.MethodPost, "/ui/migrate", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("", "secret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui" {
		t.Fatalf("migration post: %d %s %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if called != 1 {
		t.Fatalf("transition callback called %d times", called)
	}
	if format, err := manifestFormat(layoutOf(dir).ManifestPath()); err != nil || format != 6 {
		t.Fatalf("manifest after the UI migration: %d %v", format, err)
	}
	ok, _ = CanMigrate(dir)
	if ok {
		t.Fatal("a format 6 instance still asks for a migration")
	}
}

func TestMigrationModeShowsBlockedPage(t *testing.T) {
	dir := writeFormat5Instance(t)
	l := layoutOf(dir)
	writePageFile(t, filepath.Join(l.Pages, "uebersicht.yaml"), `kind: image
grid: [6, 6]
cells:
  - { at: [0, 0], span: [4, 2], widget: a/a }
  - { at: [4, 0], span: [2, 4], widget: a/b }
  - { at: [2, 4], span: [4, 2], widget: a/c }
  - { at: [0, 2], span: [2, 4], widget: a/d }
  - { at: [2, 2], span: [2, 2], widget: a/e }
`)
	called := 0
	h, err := NewMigrationHandler(dir, func() error { called++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	handler := h.Handler()
	req := httptest.NewRequest(http.MethodGet, "/ui/migrate", nil)
	req.SetBasicAuth("", "secret")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "config/pages/uebersicht.yaml") ||
		!strings.Contains(body, "cannot become split trees") || !strings.Contains(body, `disabled>Migrate now`) {
		t.Fatalf("blocked migration page: %d %s", rec.Code, body)
	}
	req = httptest.NewRequest(http.MethodPost, "/ui/migrate", strings.NewReader(""))
	req.SetBasicAuth("", "secret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || called != 0 {
		t.Fatalf("blocked migration post: %d called=%d", rec.Code, called)
	}
}

func TestCanMigrateRejectsCurrentAndNewer(t *testing.T) {
	dir := writeFormat5Instance(t)
	l := layoutOf(dir)
	if err := os.WriteFile(l.ManifestPath(), []byte("format: 6\nlanguage: en\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := CanMigrate(dir); err != nil || ok {
		t.Fatalf("current format: %v %v", ok, err)
	}
	if err := os.WriteFile(l.ManifestPath(), []byte("format: 7\nlanguage: en\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := CanMigrate(dir); err != nil || ok {
		t.Fatalf("newer format: %v %v", ok, err)
	}
}

func TestMigrationModeRefreshesAfterFix(t *testing.T) {
	dir := writeFormat5Instance(t)
	l := layoutOf(dir)
	pinwheel := `kind: image
grid: [6, 6]
cells:
  - { at: [0, 0], span: [4, 2], widget: a/a }
  - { at: [4, 0], span: [2, 4], widget: a/b }
  - { at: [2, 4], span: [4, 2], widget: a/c }
  - { at: [0, 2], span: [2, 4], widget: a/d }
  - { at: [2, 2], span: [2, 2], widget: a/e }
`
	writePageFile(t, filepath.Join(l.Pages, "uebersicht.yaml"), pinwheel)
	h, err := NewMigrationHandler(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	handler := h.Handler()
	req := httptest.NewRequest(http.MethodGet, "/ui/migrate", nil)
	req.SetBasicAuth("", "secret")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "cannot become split trees") {
		t.Fatalf("blocked page not shown")
	}
	// Fix the file while the handler is running and reload the page.
	writePageFile(t, filepath.Join(l.Pages, "uebersicht.yaml"), `kind: image
grid: [1, 1]
cells:
  - { widget: a/a }
`)
	req = httptest.NewRequest(http.MethodGet, "/ui/migrate", nil)
	req.SetBasicAuth("", "secret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "cannot become split trees") || !strings.Contains(rec.Body.String(), "Migrate now") {
		t.Fatalf("reload kept stale dry-run state: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "disabled>Migrate now") {
		t.Fatalf("confirm stayed disabled after the fix: %s", rec.Body.String())
	}
}
