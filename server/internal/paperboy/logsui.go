package paperboy

import (
	_ "embed"
	"log/slog"
	"net/http"
)

// The server log page reads the newest lines of state/logs/server by seeking
// backwards from the newest part (ADR 0288). It does not poll.

//go:embed ui/logs.html
var logsPageTemplate string

var logsPageTmpl = pageTemplate("logs", logsPageTemplate, nil)

type logsView struct {
	Version    string
	GoVersion  string
	Nav        []navItem // the rail, with the active section (ADR 0152)
	Breadcrumb []crumb   // the path to this page
	FileHint   string
	Lines      []string
	Error      string
}

// handleServerLogs shows the newest server log lines behind the UI password.
func (s *Server) handleServerLogs(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	version, goVersion := editorVersion(cfg)
	lines, err := readRecentLogLines(cfg.ServerLogDir(), serverLogTailLines)
	v := logsView{
		Version:    version,
		GoVersion:  goVersion,
		Nav:        navFor("Logs"),
		Breadcrumb: crumbPath(crumb{Label: "Logs"}),
		FileHint:   "state/logs/server",
		Lines:      lines,
	}
	if err != nil {
		slog.Error("server log read failed", "dir", cfg.ServerLogDir(), "error", err)
		v.Error = "Cannot read the server log: " + err.Error()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := logsPageTmpl.Execute(w, v); err != nil {
		slog.Error("server log page rendering failed", "error", err)
	}
}
