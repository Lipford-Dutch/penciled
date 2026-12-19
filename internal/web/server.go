package web

import (
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"path"
	"strconv"
)

// HealthCheck reports whether one named subsystem is healthy. A failing
// one makes /healthz "degraded"; see StatusCheck for one that can say
// nothing can be booked.
type HealthCheck func() (name string, ok bool, detail string)

// Options configures a Server. Zero values pick sensible defaults.
type Options struct {
	Now  func() time.Time                 // defaults to time.Now
	Logf func(format string, args ...any) // defaults to log.Printf
}

// Server serves the public booking pages and /healthz.
type Server struct {
	svc     *booking.Service
	nowFn   func() time.Time
	logf    func(format string, args ...any)
	assets  *assets
	mux     *http.ServeMux
	admin   http.Handler
	api     http.Handler
	mcp     http.Handler
	limiter *publicLimiter

	healthMu     sync.RWMutex
	healthChecks []StatusCheck
}

// New builds a Server backed by svc.
func New(svc *booking.Service, opts Options) (*Server, error) {
	a, err := loadAssets()
	if err != nil {
		return nil, err
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	logf := opts.Logf
	if logf == nil {
		logf = log.Printf
	}
	s := &Server{
		svc:     svc,
		nowFn:   nowFn,
		logf:    logf,
		assets:  a,
		mux:     http.NewServeMux(),
		limiter: newPublicLimiter(),
	}
	s.registerRoutes()
	return s, nil
}

func (s *Server) now() time.Time {
	return s.nowFn().UTC()
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /llms.txt", s.handleLLMsTxt)
	s.mux.HandleFunc("GET /.well-known/penciled.json", s.handleWellKnown)
	s.mux.HandleFunc("GET /static/brand.css", s.handleBrandCSS)
	s.mux.HandleFunc("GET /static/logo", s.handleLogo)
	s.mux.Handle("GET /static/", s.staticHandler())
	s.mux.HandleFunc("GET /b/{token}", s.handleBookingGet)
	s.mux.HandleFunc("GET /b/{token}/booking.ics", s.handleBookingICS)
	s.mux.HandleFunc("POST /b/{token}/cancel", s.handleBookingCancel)
	s.mux.HandleFunc("POST /b/{token}/reschedule", s.handleBookingReschedule)
	s.mux.HandleFunc("GET /{slug}", s.handleEventTypeGet)
	s.mux.HandleFunc("POST /{slug}", s.handleEventTypePost)
	s.mux.HandleFunc("/", s.handleNotFound)
}

// MountAdmin attaches the owner admin handler at /admin and /admin/.
func (s *Server) MountAdmin(h http.Handler) {
	s.admin = h
}

// MountAPI attaches the owner's REST API handler at /api/v1/ and /api/skill.md.
func (s *Server) MountAPI(h http.Handler) {
	s.api = h
}

// MountMCP attaches the Streamable HTTP MCP handler at /mcp.
func (s *Server) MountMCP(h http.Handler) {
	s.mcp = h
}

// ServeHTTP applies security headers, logs one redacted line per request, and
// dispatches to the admin handler, the API handler, the MCP handler or the
// public route mux.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	setSecurityHeaders(w, r.URL.Path)
	s.setFrameAncestors(w, r.URL.Path)
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	if s.admin != nil && (r.URL.Path == "/admin" || strings.HasPrefix(r.URL.Path, "/admin/")) {
		s.admin.ServeHTTP(rec, r)
	} else if s.api != nil && (r.URL.Path == "/api/skill.md" || r.URL.Path == "/api/v1" || strings.HasPrefix(r.URL.Path, "/api/v1/")) {
		s.api.ServeHTTP(rec, r)
	} else if s.mcp != nil && (r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/")) {
		s.mcp.ServeHTTP(rec, r)
	} else {
		s.mux.ServeHTTP(rec, r)
	}
	s.logf("%s %s %d %s", r.Method, logPath(r.URL.Path), rec.status, time.Since(start).Round(time.Microsecond))
}

func setSecurityHeaders(w http.ResponseWriter, reqPath string) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if reqPath == "/b" || strings.HasPrefix(reqPath, "/b/") ||
		reqPath == "/admin" || strings.HasPrefix(reqPath, "/admin/") {
		h.Set("Cache-Control", "no-store")
	}
	if reqPath == "/admin" || strings.HasPrefix(reqPath, "/admin/") {
		h.Set("X-Robots-Tag", "noindex, nofollow")
	}
}

// logPath is the request path as it is written to the log: cleaned first, so
// that "//b/<token>" (which the mux redirects to /b/<token>) is redacted
// like the real route, then quoted, so that a control character in the path
// (%0a) cannot start a line of its own in the log.
func logPath(p string) string {
	q := strconv.Quote(redactPath(path.Clean("/" + p)))
	return q[1 : len(q)-1]
}

// redactPath replaces the secret segment of /b/<token> with … so tokens are never logged.
func redactPath(p string) string {
	// Any case: /B/<token> is not a route, but a mistyped link must not
	// put its token in the log either.
	if len(p) < 3 || !strings.EqualFold(p[:3], "/b/") {
		return p
	}
	rest := p[3:]
	if rest == "" {
		return p
	}
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		return "/b/…" + rest[i:]
	}
	return "/b/…"
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// AssetPath returns the hashed /static/<hash>/<p> URL for a static asset.
func (s *Server) AssetPath(p string) string {
	return fmt.Sprintf("/static/%s/%s", s.assets.hash, strings.TrimPrefix(p, "/"))
}

// Icon returns the inline SVG for a named Lucide icon.
func (s *Server) Icon(name string) template.HTML {
	return s.assets.icons[name]
}

// IconSm returns the small inline SVG for a named Lucide icon.
func (s *Server) IconSm(name string) template.HTML {
	raw := string(s.assets.icons[name])
	return template.HTML(strings.Replace(raw, `class="icon"`, `class="icon icon--sm"`, 1))
}
