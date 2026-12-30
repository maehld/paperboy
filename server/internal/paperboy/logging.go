package paperboy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
)

// The operator can change the two log levels while Paperboy runs (issue #717,
// ADR 0288). The handlers read these LevelVars on every event, so no restart is
// needed. Console is stderr, file is state/logs/server.
var (
	consoleLogLevel = new(slog.LevelVar)
	fileLogLevel    = new(slog.LevelVar)
	// currentLogLevel is the console level of the older single-level API.
	currentLogLevel = consoleLogLevel
)

// secretRegistry holds the secret literals that must never reach stderr or the
// log file (ADR 0288). Configuration values are replaced on every reload;
// device keys are added as they appear.
type secretRegistry struct {
	mu      sync.RWMutex
	config  map[string]struct{}
	devices map[string]struct{}
}

var logSecrets = &secretRegistry{
	config:  map[string]struct{}{},
	devices: map[string]struct{}{},
}

func (r *secretRegistry) replaceConfig(values []string) {
	next := make(map[string]struct{}, len(values))
	for _, v := range values {
		if v != "" && v != "***" && strings.Trim(v, "*") != "" {
			next[v] = struct{}{}
		}
	}
	r.mu.Lock()
	r.config = next
	r.mu.Unlock()
}

func (r *secretRegistry) addDevice(value string) {
	if value == "" || value == "***" || strings.Trim(value, "*") == "" {
		return
	}
	r.mu.Lock()
	r.devices[value] = struct{}{}
	r.mu.Unlock()
}

func (r *secretRegistry) snapshot() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	all := make([]string, 0, len(r.config)+len(r.devices))
	for s := range r.config {
		all = append(all, s)
	}
	for s := range r.devices {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool {
		if len(all[i]) != len(all[j]) {
			return len(all[i]) > len(all[j])
		}
		return all[i] < all[j]
	})
	return all
}

func (r *secretRegistry) reset() {
	r.mu.Lock()
	r.config = map[string]struct{}{}
	r.devices = map[string]struct{}{}
	r.mu.Unlock()
}

// normalizeLogLevel names the two operator-visible levels: info and debug.
func normalizeLogLevel(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "info":
		return "info", nil
	case "debug":
		return "debug", nil
	default:
		return "", fmt.Errorf("%q: expected info or debug", name)
	}
}

func slogLevelFor(name string) (slog.Level, error) {
	normalized, err := normalizeLogLevel(name)
	if err != nil {
		return slog.LevelInfo, err
	}
	if normalized == "debug" {
		return slog.LevelDebug, nil
	}
	return slog.LevelInfo, nil
}

func levelName(level slog.Level) string {
	if level <= slog.LevelDebug {
		return "debug"
	}
	return "info"
}

// ConfigureLogging installs the server logger on stderr. The command calls it
// before the instance directory is known; tests replace the default logger
// directly.
func ConfigureLogging(w io.Writer) {
	installLogging(w, nil)
}

// OpenServerLog opens the daily server log under the instance and installs the
// redacting logger for stderr and the file (ADR 0288). On failure it keeps
// stderr and logs the error once. The levels start at info until the
// configuration loads and applies its log block.
func OpenServerLog(w io.Writer, instanceDir string) (*LogWriter, error) {
	consoleLogLevel.Set(slog.LevelInfo)
	fileLogLevel.Set(slog.LevelInfo)
	dir := layoutOf(instanceDir).ServerLogDir()
	lw, err := OpenLogWriter(dir, time.Now)
	if err != nil {
		installLogging(w, nil)
		slog.Warn("server log file unavailable; logging to stderr only", "dir", dir, "error", err)
		return nil, err
	}
	installLogging(w, lw)
	return lw, nil
}

func installLogging(console io.Writer, file io.Writer) {
	handlers := []slog.Handler{
		newRedactingHandler(slog.NewTextHandler(console, &slog.HandlerOptions{Level: consoleLogLevel, AddSource: true})),
	}
	if file != nil {
		handlers = append(handlers,
			newRedactingHandler(slog.NewTextHandler(file, &slog.HandlerOptions{Level: fileLogLevel, AddSource: true})))
	}
	slog.SetDefault(slog.New(&fanoutHandler{handlers: handlers}))
}

// applyConfiguredLogging applies the loaded log levels and registers the
// configuration secrets. The loader and New call it at startup and on every
// successful reload (ADR 0288).
func applyConfiguredLogging(cfg *Config) {
	if cfg == nil {
		return
	}
	if err := setConsoleLogLevel(cfg.Log.Console); err != nil {
		consoleLogLevel.Set(slog.LevelInfo)
	}
	if err := setFileLogLevel(cfg.Log.File); err != nil {
		fileLogLevel.Set(slog.LevelInfo)
	}
	logSecrets.replaceConfig(configSecretValues(cfg))
}

func configSecretValues(cfg *Config) []string {
	var values []string
	if cfg.UI.Password != "" {
		values = append(values, cfg.UI.Password)
	}
	if cfg.Download != nil && cfg.Download.Token != "" {
		values = append(values, cfg.Download.Token)
	}
	for _, p := range cfg.Plugins {
		values = append(values, p.secrets...)
	}
	return values
}

func registerDeviceSecret(key string) { logSecrets.addDevice(key) }

// debugLogging reports whether debug events are enabled for at least one
// destination.
func debugLogging() bool {
	return slog.Default().Enabled(context.Background(), slog.LevelDebug)
}

// logLevelName returns the operator-visible name of the console level.
func logLevelName() string { return consoleLogLevelName() }

func consoleLogLevelName() string { return levelName(consoleLogLevel.Level()) }
func fileLogLevelName() string    { return levelName(fileLogLevel.Level()) }

// setLogLevel applies a level name to the console; only info and debug exist
// for the operator. setConsoleLogLevel and setFileLogLevel set one destination
// each.
func setLogLevel(name string) error { return setConsoleLogLevel(name) }

func setConsoleLogLevel(name string) error {
	level, err := slogLevelFor(name)
	if err != nil {
		return err
	}
	consoleLogLevel.Set(level)
	return nil
}

func setFileLogLevel(name string) error {
	level, err := slogLevelFor(name)
	if err != nil {
		return err
	}
	fileLogLevel.Set(level)
	return nil
}

// normalizeConfiguredLevels validates both manifest values and fills the
// default of a missing key with info.
func normalizeConfiguredLevels(log LogConfig) (LogConfig, error) {
	console, err := normalizeLogLevel(log.Console)
	if err != nil {
		return LogConfig{}, fmt.Errorf("console: %w", err)
	}
	file, err := normalizeLogLevel(log.File)
	if err != nil {
		return LogConfig{}, fmt.Errorf("file: %w", err)
	}
	return LogConfig{Console: console, File: file}, nil
}

// fanoutHandler sends one record to every destination whose level permits it.
type fanoutHandler struct {
	handlers []slog.Handler
}

func (h *fanoutHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, child := range h.handlers {
		if child.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (h *fanoutHandler) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, child := range h.handlers {
		if !child.Enabled(ctx, r.Level) {
			continue
		}
		if err := child.Handle(ctx, r); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (h *fanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := make([]slog.Handler, len(h.handlers))
	for i, child := range h.handlers {
		next[i] = child.WithAttrs(attrs)
	}
	return &fanoutHandler{handlers: next}
}

func (h *fanoutHandler) WithGroup(name string) slog.Handler {
	next := make([]slog.Handler, len(h.handlers))
	for i, child := range h.handlers {
		next[i] = child.WithGroup(name)
	}
	return &fanoutHandler{handlers: next}
}

// redactingHandler replaces registered secret literals in messages, attributes
// and errors with *** (ADR 0288).
type redactingHandler struct {
	next slog.Handler
}

func newRedactingHandler(next slog.Handler) slog.Handler {
	return &redactingHandler{next: next}
}

func (h *redactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *redactingHandler) Handle(ctx context.Context, r slog.Record) error {
	return h.next.Handle(ctx, redactRecord(r))
}

func (h *redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	redacted := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		redacted[i] = redactAttr(a)
	}
	return &redactingHandler{next: h.next.WithAttrs(redacted)}
}

func (h *redactingHandler) WithGroup(name string) slog.Handler {
	return &redactingHandler{next: h.next.WithGroup(redactString(name))}
}

func redactRecord(r slog.Record) slog.Record {
	out := slog.NewRecord(r.Time, r.Level, redactString(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(redactAttr(a))
		return true
	})
	return out
}

func redactAttr(a slog.Attr) slog.Attr {
	a.Value = redactValue(a.Value)
	return a
}

func redactValue(v slog.Value) slog.Value {
	v = v.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.StringValue(redactString(v.String()))
	case slog.KindGroup:
		attrs := v.Group()
		out := make([]slog.Attr, len(attrs))
		for i, a := range attrs {
			out[i] = redactAttr(a)
		}
		return slog.GroupValue(out...)
	case slog.KindAny:
		if redacted, changed := redactAny(v.Any()); changed {
			return slog.AnyValue(redacted)
		}
	}
	return v
}

func redactAny(v any) (any, bool) {
	switch x := v.(type) {
	case nil:
		return nil, false
	case string:
		if r := redactString(x); r != x {
			return r, true
		}
	case error:
		s := x.Error()
		if r := redactString(s); r != s {
			return errors.New(r), true
		}
	case []byte:
		s := string(x)
		if r := redactString(s); r != s {
			return []byte(r), true
		}
	case fmt.Stringer:
		s := x.String()
		if r := redactString(s); r != s {
			return r, true
		}
	default:
		s := fmt.Sprint(v)
		if r := redactString(s); r != s {
			return r, true
		}
	}
	return v, false
}

func redactString(s string) string {
	if s == "" {
		return s
	}
	for _, secret := range logSecrets.snapshot() {
		if secret == "" || secret == "***" {
			continue
		}
		s = strings.ReplaceAll(s, secret, "***")
	}
	return s
}
