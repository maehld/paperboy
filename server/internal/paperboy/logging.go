package paperboy

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// The operator can change the log level while Paperboy runs (issue #717). The
// handler reads this LevelVar on every event, so no restart is needed.
var currentLogLevel = new(slog.LevelVar)

// ConfigureLogging installs the server logger with the process-wide level. The
// command calls it once at startup; tests replace the default logger directly.
func ConfigureLogging(w io.Writer) {
	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: currentLogLevel})))
}

// debugLogging reports whether debug events are enabled right now.
func debugLogging() bool {
	return slog.Default().Enabled(context.Background(), slog.LevelDebug)
}

// logLevelName returns the operator-visible name of the current level.
func logLevelName() string {
	if currentLogLevel.Level() <= slog.LevelDebug {
		return "debug"
	}
	return "info"
}

// setLogLevel applies a level name; only info and debug exist for the operator.
func setLogLevel(name string) error {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "info":
		currentLogLevel.Set(slog.LevelInfo)
	case "debug":
		currentLogLevel.Set(slog.LevelDebug)
	default:
		return fmt.Errorf("log level %q: expected info or debug", name)
	}
	return nil
}
