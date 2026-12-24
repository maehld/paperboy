package paperboy

import (
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The migration UI of ADR 0261: a supported older instance starts in migration
// mode instead of refusing to start. The page shows a dry run, then runs the
// same migration as paperboy migrate, snapshots config/ and swaps it in. On
// success the callback switches the listener to the normal server.

//go:embed ui/migrate.html
var migrateTemplate string

var migrateTmpl = template.Must(template.New("migrate").Parse(migrateTemplate))

// MigrationHandler serves the migration page and nothing else of the operator
// UI. Device routes answer 503; after a successful run it switches to the
// normal server through onDone.
type MigrationHandler struct {
	dir    string
	layout Layout
	cfg    *Config
	onDone func() error

	manifest      string
	mu            sync.Mutex
	running       bool
	current       bool
	report        *MigrationReport
	blocked       []string
	dryErr        string
	transitionErr string
	readOnly      bool
}

// CanMigrate reports whether dir is a complete instance of a supported older
// format that Migrate can convert. A half-migrated instance is not.
func CanMigrate(dir string) (bool, error) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	if !fi.IsDir() {
		return false, nil
	}
	l := layoutOf(dir)
	if _, err := os.Stat(filepath.Join(l.StateDir, migratingMarker)); err == nil {
		return false, nil
	}
	if _, err := os.Stat(l.ManifestPath()); err == nil {
		format, err := manifestFormat(l.ManifestPath())
		if err != nil {
			return false, err
		}
		return format == 4 || format == format5Version, nil
	}
	if _, err := os.Stat(filepath.Join(dir, configFileName)); err == nil {
		if _, err := os.Stat(l.Config); err == nil {
			return false, nil
		}
		return true, nil
	}
	return false, nil
}

// NewMigrationHandler prepares the migration page with a dry-run report. dir
// is the instance directory; onDone switches the listener to the normal server
// after a successful migration.
func NewMigrationHandler(dir string, onDone func() error) (*MigrationHandler, error) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	l := layoutOf(dir)
	manifest := l.ManifestPath()
	from := format5Version
	if _, err := os.Stat(manifest); err != nil {
		manifest = filepath.Join(dir, configFileName)
		from = 3
	}
	ui, ok := uiFromManifest(manifest)
	ui.LoopbackOnly = !ok
	h := &MigrationHandler{
		dir:      dir,
		layout:   l,
		cfg:      &Config{Layout: l, UI: ui},
		onDone:   onDone,
		manifest: manifest,
		readOnly: !writableMigration(l, manifest),
	}
	if format, err := manifestFormat(l.ManifestPath()); err == nil && format > 0 {
		from = format
	}
	h.report = &MigrationReport{FromFormat: from}
	if from == FormatVersion {
		h.current = true
		h.report.AlreadyCurrent = true
		return h, nil
	}
	h.refresh()
	return h, nil
}

// refresh runs the dry run again, so a page fixed by hand appears on the next
// reload of /ui/migrate.
func (h *MigrationHandler) refresh() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.readOnly = !writableMigration(h.layout, h.manifest)
	if h.running || h.current || h.transitionErr != "" || h.report == nil || h.report.AlreadyCurrent {
		return
	}
	from := h.report.FromFormat
	rep, err := Migrate(MigrationOptions{Dir: h.dir, DryRun: true})
	if err != nil {
		h.report = &MigrationReport{FromFormat: from}
		var blocked *migrationBlockedError
		if errors.As(err, &blocked) {
			h.blocked = append([]string(nil), blocked.Pages...)
			h.dryErr = ""
		} else {
			h.blocked = nil
			h.dryErr = err.Error()
		}
		return
	}
	if rep.AlreadyCurrent {
		h.current = true
	}
	h.report = rep
	h.blocked = nil
	h.dryErr = ""
}

// writableMigration makes a conservative check before the page enables the
// confirm button. The migration writes config/, moves config/ in the instance
// root and writes state/migrations/ and the migration marker. The real run
// still reports an I/O error if a write fails.
func writableMigration(l Layout, manifest string) bool {
	for _, path := range []string{l.Config, manifest, l.Dir, l.StateDir, l.MigrationsDir} {
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return false
		}
		if info.Mode().Perm()&0o222 == 0 {
			return false
		}
	}
	return true
}

type migrateView struct {
	From     int
	Target   int
	Report   *MigrationReport
	Blocked  []string
	Error    string
	ReadOnly bool
	Current  bool
}

func (h *MigrationHandler) view() migrateView {
	h.mu.Lock()
	defer h.mu.Unlock()
	errText := h.dryErr
	if h.transitionErr != "" {
		errText = h.transitionErr
	}
	current := h.current || (h.report != nil && h.report.AlreadyCurrent)
	return migrateView{From: h.report.FromFormat, Target: FormatVersion, Report: h.report, Blocked: h.blocked, Error: errText, ReadOnly: h.readOnly, Current: current}
}

// Handler serves the migration page, its assets and the migration POST. Any
// other route answers 503, so devices keep their screen and retry later.
func (h *MigrationHandler) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ui/migrate", h.servePage)
	mux.HandleFunc("POST /ui/migrate", h.serveRun)
	mux.HandleFunc("GET /ui/tokens.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(uiTokens)
	})
	mux.HandleFunc("GET /ui/ui.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(uiCSS)
	})
	mux.HandleFunc("GET /ui/logo.svg", func(w http.ResponseWriter, r *http.Request) { serveSVG(w, uiLogo) })
	mux.HandleFunc("GET /ui/favicon.svg", func(w http.ResponseWriter, r *http.Request) { serveSVG(w, uiFavicon) })
	ui := requireUIConfig(func() *Config { return h.cfg }, mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if _, pattern := mux.Handler(r); pattern != "" {
			ui.ServeHTTP(w, r)
			return
		}
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && (r.URL.Path == "/" || r.URL.Path == "/ui" || r.URL.Path == "/ui/") {
			http.Redirect(w, r, "/ui/migrate", http.StatusFound)
			return
		}
		if isDevicePath(r.URL.Path) {
			w.Header().Set("Retry-After", "30")
			http.Error(w, "Paperboy is migrating the instance; retry shortly", http.StatusServiceUnavailable)
			return
		}
		http.Error(w, "Paperboy is migrating the instance; open /ui/migrate", http.StatusServiceUnavailable)
	})
}

func isDevicePath(path string) bool {
	return strings.HasPrefix(path, "/api/device/") || strings.HasPrefix(path, "/pages/") ||
		strings.HasPrefix(path, "/hints/") || strings.HasPrefix(path, "/firmware/")
}

func (h *MigrationHandler) servePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	h.refresh()
	if err := migrateTmpl.Execute(w, h.view()); err != nil {
		slog.Error("migration page rendering failed", "error", err)
	}
}

func (h *MigrationHandler) serveRun(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	// A migration of a large instance may take longer than the server write
	// timeout, so this request lifts its own deadline.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	h.refresh()
	h.mu.Lock()
	if h.running {
		h.mu.Unlock()
		http.Error(w, "a migration is already running", http.StatusConflict)
		return
	}
	if h.current || (h.report != nil && h.report.AlreadyCurrent) {
		h.mu.Unlock()
		h.servePageStatus(w, r, http.StatusConflict)
		return
	}
	if h.readOnly {
		h.mu.Unlock()
		http.Error(w, "the configuration directory is not writeable", http.StatusForbidden)
		return
	}
	if len(h.blocked) > 0 || h.dryErr != "" {
		h.mu.Unlock()
		http.Error(w, "the dry run reported problems; reload the migration page", http.StatusConflict)
		return
	}
	h.running = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.running = false
		h.mu.Unlock()
	}()
	rep, err := Migrate(MigrationOptions{Dir: h.dir})
	if err != nil {
		var blocked *migrationBlockedError
		h.mu.Lock()
		from := h.report.FromFormat
		h.report = &MigrationReport{FromFormat: from}
		if errors.As(err, &blocked) {
			h.blocked = append([]string(nil), blocked.Pages...)
			h.dryErr = ""
		} else {
			h.blocked = nil
			h.dryErr = err.Error()
		}
		h.mu.Unlock()
		h.servePageStatus(w, r, http.StatusConflict)
		return
	}
	h.mu.Lock()
	h.current = true
	h.report = &MigrationReport{FromFormat: rep.FromFormat, AlreadyCurrent: true, Snapshot: rep.Snapshot}
	h.blocked = nil
	h.dryErr = ""
	h.mu.Unlock()
	if h.onDone != nil {
		if err := h.onDone(); err != nil {
			h.mu.Lock()
			h.transitionErr = fmt.Sprintf("the migration finished, but the server did not reload: %v. Restart Paperboy to serve the migrated instance.", err)
			h.mu.Unlock()
			h.servePageStatus(w, r, http.StatusInternalServerError)
			return
		}
	}
	http.Redirect(w, r, "/ui", http.StatusSeeOther)
}

func (h *MigrationHandler) servePageStatus(w http.ResponseWriter, r *http.Request, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := migrateTmpl.Execute(w, h.view()); err != nil {
		slog.Error("migration page rendering failed", "error", err)
	}
}
