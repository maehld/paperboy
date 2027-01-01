package paperboy

import (
	_ "embed"
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The Logs page reads the newest server log lines of state/logs/server and the
// newest stored lines of one display under state/logs/devices/<MAC>/ (ADR 0288).
// It does not poll.

//go:embed ui/logs.html
var logsPageTemplate string

var logsPageTmpl = pageTemplate("logs", logsPageTemplate, nil)

type logsView struct {
	Version    string
	GoVersion  string
	Nav        []navItem // the rail, with the active section (ADR 0152)
	Breadcrumb []crumb   // the path to this page
	FileHint   string
	Lines      []logTableRow
	LogData    template.JS // the same rows as JSON for the field panel
	Error      string

	Devices   []logDeviceOption
	Device    string // selected device id
	DeviceLog []deviceLogTableRow
	LogError  string
}

// logTableRow is one parsed slog line: the three fixed fields and the rest.
type logTableRow struct {
	Time    string
	Level   string
	Message string
	Fields  []logField
}

type logField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Title string `json:"title,omitempty"`
}

type logDeviceOption struct {
	ID, Label string
	Selected  bool
}

type deviceLogTableRow struct {
	When, Level, Source, Message string
}

// handleServerLogs shows the newest server log lines and one device log behind
// the UI password.
func (s *Server) handleServerLogs(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	loc := timezoneOf(cfg)
	version, goVersion := editorVersion(cfg)
	lines, err := readRecentLogLines(cfg.ServerLogDir(), serverLogTailLines)
	v := logsView{
		Version:    version,
		GoVersion:  goVersion,
		Nav:        navFor("Logs"),
		Breadcrumb: crumbPath(crumb{Label: "Logs"}),
		FileHint:   "state/logs/server",
	}
	if err != nil {
		slog.Error("server log read failed", "dir", cfg.ServerLogDir(), "error", err)
		v.Error = "Cannot read the server log: " + err.Error()
	}
	for i := len(lines) - 1; i >= 0; i-- {
		v.Lines = append(v.Lines, parseSlogLine(lines[i], loc))
	}
	if data, err := json.Marshal(v.Lines); err == nil {
		v.LogData = template.JS(data)
	}
	devices := append([]Device(nil), cfg.Devices...)
	sort.Slice(devices, func(i, j int) bool { return devices[i].ID < devices[j].ID })
	selected := r.URL.Query().Get("device")
	found := false
	for _, d := range devices {
		option := logDeviceOption{ID: d.ID, Label: d.ID + " (" + d.stateKey() + ")"}
		if d.ID == selected {
			option.Selected, found = true, true
		}
		v.Devices = append(v.Devices, option)
	}
	if !found && len(devices) > 0 {
		selected = devices[0].ID
		v.Devices[0].Selected = true
	}
	v.Device = selected
	for i := range cfg.Devices {
		if cfg.Devices[i].ID != selected {
			continue
		}
		rows := s.deviceLogTableRows(cfg, &cfg.Devices[i], loc)
		v.DeviceLog = rows
		break
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := logsPageTmpl.Execute(w, v); err != nil {
		slog.Error("server log page rendering failed", "error", err)
	}
}

// parseSlogLine splits one slog text line into its fields. A line that does
// not follow the key=value form becomes a single message cell.
func parseSlogLine(line string, loc *time.Location) logTableRow {
	fields := parseLogFields(line)
	row := logTableRow{}
	for _, field := range fields {
		switch field.Key {
		case "time":
			row.Time = formatLogTime(field.Value, loc)
		case "level":
			row.Level = normalizeLogLevelName(field.Value)
		case "msg":
			row.Message = field.Value
		case "source":
			row.Fields = append(row.Fields, logField{Key: field.Key, Value: shortLogSource(field.Value), Title: field.Value})
		default:
			row.Fields = append(row.Fields, field)
		}
	}
	if row.Message == "" && len(row.Fields) == 0 && row.Time == "" && row.Level == "" {
		row.Message = line
	}
	if row.Level == "" {
		row.Level = "info"
	}
	return row
}

func formatLogTime(value string, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return value
	}
	return t.In(loc).Format("2006-01-02 15:04:05")
}

// normalizeLogLevelName maps the level spellings of slog and the firmware to
// the one lower-case class both log tables style.
func normalizeLogLevelName(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug", "verbose":
		return "debug"
	case "warn", "warning":
		return "warn"
	case "error", "critical":
		return "error"
	}
	return "info"
}

// shortLogSource keeps the file and line of a slog source for the table.
func shortLogSource(value string) string {
	if i := strings.LastIndexByte(value, '/'); i >= 0 && i+1 < len(value) {
		return value[i+1:]
	}
	return value
}

// parseLogFields reads ordered key=value pairs of slog's TextHandler. Quoted
// values use Go string syntax; an unquoted value ends at the next space.
func parseLogFields(line string) []logField {
	var fields []logField
	for i := 0; i < len(line); {
		for i < len(line) && line[i] == ' ' {
			i++
		}
		if i >= len(line) {
			break
		}
		start := i
		for i < len(line) && line[i] != '=' && line[i] != ' ' {
			i++
		}
		if i >= len(line) || line[i] != '=' {
			// Not a structured slog line; let the caller show the raw line.
			return nil
		}
		key := line[start:i]
		i++ // '='
		if i >= len(line) {
			fields = append(fields, logField{Key: key})
			break
		}
		var value string
		if line[i] == '"' {
			qStart := i
			i++
			for i < len(line) {
				if line[i] == '\\' {
					i += 2
					continue
				}
				if line[i] == '"' {
					i++
					break
				}
				i++
			}
			if unquoted, err := strconv.Unquote(line[qStart:i]); err == nil {
				value = unquoted
			} else {
				value = line[qStart:i]
			}
		} else {
			vStart := i
			for i < len(line) && line[i] != ' ' {
				i++
			}
			value = line[vStart:i]
		}
		fields = append(fields, logField{Key: key, Value: value})
	}
	return fields
}

// deviceLogTableRows reads the newest stored lines of one device, newest first.
func (s *Server) deviceLogTableRows(cfg *Config, dev *Device, loc *time.Location) []deviceLogTableRow {
	lines := s.readDeviceLog(dev.stateKey(), deviceLogLimit)
	rows := make([]deviceLogTableRow, 0, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		at := line.At
		if line.Time > 0 {
			at = time.Unix(line.Time, 0)
		}
		level := normalizeLogLevelName(line.Level)
		rows = append(rows, deviceLogTableRow{When: at.In(loc).Format("2006-01-02 15:04:05"),
			Level: level, Source: line.Source, Message: line.Message})
	}
	return rows
}
