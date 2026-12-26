package paperboy

import (
	"net/http"
	"time"

	"github.com/maehld/paperboy/server/internal/widget"
)

// DefaultWriteTimeout is the server-wide fallback write deadline. A route with
// a longer task raises its deadline through http.ResponseController.
const DefaultWriteTimeout = 30 * time.Second

const (
	// streamWriteTimeout bounds a response that streams a file at the client's
	// pace, such as a slow OTA firmware download.
	streamWriteTimeout = 15 * time.Minute
	// writeMargin leaves time to encode and write an answer after the plugin
	// budget has run out.
	writeMargin = 30 * time.Second
)

// deadlineKind selects how much write time a route needs beyond the server
// fallback.
type deadlineKind uint8

const (
	deadlineDefault deadlineKind = iota // keep the server fallback
	deadlinePlugin                      // waits for plugin processes
	deadlineStream                      // streams a file at client speed
)

// routeDeadline names the routes that outlive the default write timeout.
// Plugin routes may run two sequential plugin requests: the plan values before
// the state lock and the page composition after it. File streams such as the
// firmware and page downloads follow the client's pace.
func routeDeadline(pattern string) deadlineKind {
	switch pattern {
	case "POST /api/device/sync", "GET /api/device/text",
		"POST /ui/virtual/sync", "GET /api/preview/{display}/{page}",
		"POST /api/preview/{display}", "GET /api/widget/{plugin}/{widget}",
		"GET /api/widget/{plugin}/{widget}/fit",
		"GET /ui/devices/{id}/plan":
		return deadlinePlugin
	case "GET /firmware/{file}",
		"GET /pages/{profile}/{page}/{file}", "GET /hints/{file}",
		"GET /ui/virtual/pages/{profile}/{page}/{file}", "GET /ui/virtual/hints/{file}",
		"GET /api/devices/{id}/image", "GET /ui/system/stats/plugins/{name}/blobs/{blob}":
		return deadlineStream
	}
	return deadlineDefault
}

// writeTimeout computes the write budget of one route. A plugin route gets the
// slowest configured plugin timeout for each of its two phases plus a margin
// for rendering and writing the answer.
func (s *Server) writeTimeout(kind deadlineKind) time.Duration {
	switch kind {
	case deadlinePlugin:
		timeout := time.Duration(widget.DefaultTimeout)
		for _, p := range s.config().Plugins {
			if t := time.Duration(p.Timeout); t > timeout {
				timeout = t
			}
		}
		return 2*timeout + writeMargin
	case deadlineStream:
		return streamWriteTimeout
	default:
		return 0
	}
}

// wrapDeadline raises the write deadline of a route that needs more than the
// server fallback. ResponseController reaches the connection writer; a writer
// that has no deadlines keeps the fallback.
func (s *Server) wrapDeadline(kind deadlineKind, next http.HandlerFunc) http.HandlerFunc {
	if kind == deadlineDefault {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if timeout := s.writeTimeout(kind); timeout > 0 {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout))
		}
		next(w, r)
	}
}
