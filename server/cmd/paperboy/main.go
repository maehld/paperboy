package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/maehld/paperboy/server/internal/paperboy"
)

func main() {
	paperboy.ConfigureLogging(os.Stderr)
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := runMigrate(os.Args[2:]); err != nil {
			slog.Error("migration failed", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("startup failed", "error", err)
		os.Exit(1)
	}
}

// runMigrate converts a v3 instance to the role-based layout and an older
// instance to the current format (ADR 0183, ADR 0208, ADR 0261). It never runs from the server: the
// operator stops Paperboy first.
func runMigrate(args []string) error {
	fs := flag.NewFlagSet("paperboy migrate", flag.ExitOnError)
	dir := fs.String("instance", "", "Instance directory to migrate")
	dry := fs.Bool("dry-run", false, "Print the plan and write nothing")
	withState := fs.Bool("with-state", false, "Also copy state/devices/ and state/plugins/ into a v3 snapshot")
	fs.Parse(args)
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if *dir == "" {
		return errors.New("-instance names the instance directory to migrate")
	}
	fmt.Fprintln(os.Stderr, "Stop Paperboy before you migrate an instance.")
	report, err := paperboy.Migrate(paperboy.MigrationOptions{Dir: *dir, DryRun: *dry, WithState: *withState})
	if err != nil {
		return err
	}
	if report.AlreadyCurrent {
		fmt.Printf("the instance is already format %d; nothing to do\n", paperboy.FormatVersion)
		return nil
	}
	if report.FromFormat > 0 {
		fmt.Printf("format %d to %d\n", report.FromFormat, paperboy.FormatVersion)
	}
	prefix := "moved"
	if report.DryRun {
		prefix = "would move"
	}
	for _, line := range report.Moved {
		fmt.Printf("%s: %s\n", prefix, line)
	}
	for _, name := range report.Split {
		fmt.Printf("%s plugin configuration: config/plugins/%s.yaml\n", prefix, name)
	}
	converted := "converted"
	if report.DryRun {
		converted = "would convert"
	}
	for _, name := range report.Displays {
		fmt.Printf("%s display type: %s (text pixels preserved or clamped)\n", converted, name)
	}
	for _, name := range report.Pages {
		fmt.Printf("%s page: %s (point style fields removed)\n", converted, name)
	}
	for _, note := range report.Notes {
		fmt.Println(note)
	}
	for _, device := range report.Battery {
		hardware := device.Hardware
		if hardware == "" {
			hardware = "unknown"
		}
		fmt.Printf("removed battery thresholds of device %s; it now uses the %s profile (%s)\n",
			device.Device, hardware, paperboy.BatteryProfileSummary(device.Hardware))
	}
	for _, line := range report.Skipped {
		fmt.Printf("skipped: %s\n", line)
	}
	if report.Snapshot != "" {
		state := ""
		if report.WithState {
			state = " (with state)"
		}
		fmt.Printf("snapshot: %s%s\n", report.Snapshot, state)
	}
	return nil
}

// switchHandler lets the listener move from the migration page to the normal
// server after a successful migration without a restart (ADR 0261).
type switchHandler struct {
	mu sync.RWMutex
	h  http.Handler
}

func (s *switchHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	h := s.h
	s.mu.RUnlock()
	h.ServeHTTP(w, r)
}

func (s *switchHandler) set(h http.Handler) {
	s.mu.Lock()
	s.h = h
	s.mu.Unlock()
}

func run() error {
	instance := flag.String("instance", "", "Instance directory with config/, state/, bin/ and cache/")
	config := flag.String("config", "", "Deprecated alias for -instance")
	listen := flag.String("listen", ":8090", "HTTP listen address; must be reachable for the displays on Wi-Fi")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flag.Args())
	}
	// -config named the instance directory before v4; it stays for one release.
	dir := *instance
	if *config != "" {
		if dir != "" && dir != *config {
			return errors.New("-instance and -config name different directories")
		}
		dir = *config
	}
	if dir == "" {
		dir = "."
	}
	// Open the daily log before the configuration loads (ADR 0288). A failure
	// keeps stderr and logs the fallback once.
	if lw, err := paperboy.OpenServerLog(os.Stderr, dir); err == nil {
		defer lw.Close()
	}
	if *config != "" {
		slog.Warn("-config is deprecated: use -instance (ADR 0183)")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	box := &switchHandler{}
	cfg, err := paperboy.LoadConfig(dir)
	startMigration := false
	if err != nil {
		// A wrong -instance stays fatal. Only a broken or missing
		// config/paperboy.yaml in an existing instance directory degrades, so
		// the operator can repair it while the server runs (ADR 0047).
		if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
			return err
		}
		if errors.Is(err, paperboy.ErrMigrating) {
			return err
		}
		if errors.Is(err, paperboy.ErrLayout) {
			can, cerr := paperboy.CanMigrate(dir)
			if cerr != nil {
				return cerr
			}
			if !can {
				return err
			}
			startMigration = true
		} else {
			slog.Error("paperboy.yaml not usable; starting degraded (it will be applied without a restart once it is valid)",
				"dir", dir, "error", err)
			cfg = paperboy.DegradedConfig(dir)
		}
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	if startMigration {
		mig, err := paperboy.NewMigrationHandler(dir, func() error {
			newCfg, err := paperboy.LoadConfig(dir)
			if err != nil {
				return err
			}
			srv, err := paperboy.New(newCfg)
			if err != nil {
				return err
			}
			srv.Start(ctx)
			box.set(srv.Handler())
			slog.Info("Paperboy started after migration", "listen", listener.Addr().String(), "display_types", len(newCfg.Profiles), "devices", len(newCfg.Devices))
			return nil
		})
		if err != nil {
			return err
		}
		box.set(mig.Handler())
	} else {
		srv, err := paperboy.New(cfg)
		if err != nil {
			return err
		}
		srv.Start(ctx)
		box.set(srv.Handler())
	}
	server := &http.Server{Handler: box, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: paperboy.DefaultWriteTimeout, IdleTimeout: 60 * time.Second}
	if startMigration {
		slog.Info("Paperboy started in migration mode", "listen", listener.Addr().String())
	} else {
		slog.Info("Paperboy started", "listen", listener.Addr().String(), "display_types", len(cfg.Profiles), "devices", len(cfg.Devices))
		// The operator UI edits pages and plans and shows the instance's content
		// (ADR 0096). Without a password it is open to everyone who reaches this
		// address, which is fine on loopback and worth a warning anywhere else.
		if cfg.UI.LoopbackOnly {
			slog.Warn("the ui section of paperboy.yaml cannot be read; the operator UI accepts loopback clients only (ADR 0253)")
		}
		if cfg.UI.Password == "" && !cfg.UI.LoopbackOnly && !isLoopback(listener.Addr()) {
			slog.Warn("the operator UI has no password: every page, plan and device is open to anyone who can reach this address; set ui.password in paperboy.yaml",
				"listen", listener.Addr().String())
		}
		if len(cfg.UI.Hosts) == 0 && !cfg.UI.LoopbackOnly && !isLoopback(listener.Addr()) {
			slog.Warn("the operator UI accepts every Host header: a web page can reach it through DNS rebinding; set ui.hosts in paperboy.yaml",
				"listen", listener.Addr().String())
		}
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		return server.Shutdown(shutdownCtx)
	}
	return nil
}

// isLoopback reports whether the listener is reachable from this machine only,
// where the unlocked UI is nobody else's business (ADR 0096).
func isLoopback(addr net.Addr) bool {
	tcp, ok := addr.(*net.TCPAddr)
	return ok && tcp.IP.IsLoopback()
}
