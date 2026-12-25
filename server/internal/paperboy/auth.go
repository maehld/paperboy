package paperboy

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// requireUI guards the operator UI and its API with the password from
// paperboy.yaml (ADR 0096). Without a configured password the UI stays open
// like before, so an existing instance keeps working; the CSRF check below runs
// either way, because Basic credentials are attached to cross-site form posts.
// A configured ui.hosts list also stops DNS rebinding (ADR 0136).
func (s *Server) requireUI(next http.Handler) http.Handler {
	return requireUIConfig(s.config, next)
}

// requireUIConfig wraps a handler in the UI password, host and CSRF checks of
// ADR 0096 and ADR 0136. The server and the migration page share it.
func requireUIConfig(config func() *Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := config()
		if cfg.UI.LoopbackOnly && !loopbackRequest(r) {
			slog.Info("UI request refused: degraded configuration, loopback only", "path", r.URL.Path, "remote", clientIP(r))
			http.Error(w, "the operator UI is limited to this machine while paperboy.yaml is unusable (ADR 0253)", http.StatusForbidden)
			return
		}
		if hosts := cfg.UI.Hosts; len(hosts) > 0 && !hostAllowed(r.Host, hosts) {
			slog.Info("UI request refused: unknown host", "path", r.URL.Path, "remote", clientIP(r), "host", r.Host)
			http.Error(w, "this host is not in ui.hosts (ADR 0136)", http.StatusForbidden)
			return
		}
		if crossSite(r) {
			slog.Info("UI request refused: cross-site", "path", r.URL.Path, "remote", clientIP(r), "origin", r.Header.Get("Origin"))
			http.Error(w, "cross-site request refused (ADR 0096)", http.StatusForbidden)
			return
		}
		if password := cfg.UI.Password; password != "" && !authorized(r, password) {
			slog.Info("UI request without valid credentials", "path", r.URL.Path, "remote", clientIP(r))
			w.Header().Set("WWW-Authenticate", `Basic realm="Paperboy", charset="UTF-8"`)
			http.Error(w, "the operator UI needs the password from ui.password in paperboy.yaml (ADR 0096)", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// loopbackRequest reports whether the request comes from this machine. It
// reads the connection address, never a forwarding header (ADR 0083).
func loopbackRequest(r *http.Request) bool {
	ip := net.ParseIP(clientIP(r))
	return ip != nil && ip.IsLoopback()
}

// authorized reports whether the request carries the UI password as HTTP Basic
// credentials. The user name is ignored: Paperboy has one operator.
func authorized(r *http.Request, password string) bool {
	_, given, ok := r.BasicAuth()
	if !ok {
		return false
	}
	// Hashing first makes the comparison independent of the length; the
	// plaintext never has to compare equal byte by byte.
	want, got := sha256.Sum256([]byte(password)), sha256.Sum256([]byte(given))
	return subtle.ConstantTimeCompare(want[:], got[:]) == 1
}

// crossSite reports a state-changing request that a browser sends on behalf of
// another site. A form post does not need a preflight, and with the UI password
// in the browser's cache it would even carry the credentials, so every write
// must come from Paperboy's own pages (ADR 0096). Requests without an Origin
// header come from scripts and tools and are allowed.
func crossSite(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return true
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil {
		return true
	}
	return !strings.EqualFold(u.Host, r.Host)
}

// hostAllowed reports whether the request's Host header names one of the
// configured hosts. The comparison ignores case and the port, so both
// "paperboy.local" and "paperboy.local:8090" match (ADR 0136).
func hostAllowed(host string, allowed []string) bool {
	got := hostOnly(host)
	for _, want := range allowed {
		if got == want {
			return true
		}
	}
	return false
}

// hostOnly strips the port and the brackets from a Host header or a configured
// host name and folds the case.
func hostOnly(hostport string) string {
	hostport = strings.TrimSpace(hostport)
	if host, port, err := net.SplitHostPort(hostport); err == nil {
		if _, err := strconv.Atoi(port); err == nil {
			return strings.ToLower(host)
		}
	}
	return strings.ToLower(strings.Trim(hostport, "[]"))
}
