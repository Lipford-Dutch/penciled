package web

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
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
	svc    *booking.Service
	nowFn  func() time.Time
	logf   func(format string, args ...any)
	assets *assets
	mux    *http.ServeMux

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
		svc:    svc,
		nowFn:  nowFn,
		logf:   logf,
		assets: a,
		mux:    http.NewServeMux(),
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
	s.mux.Handle("GET /static/", s.staticHandler())
	s.mux.HandleFunc("GET /b/{token}", s.handleBookingGet)
	s.mux.HandleFunc("POST /b/{token}/cancel", s.handleBookingCancel)
	s.mux.HandleFunc("POST /b/{token}/reschedule", s.handleBookingReschedule)
	s.mux.HandleFunc("GET /day/{secret}", s.handleDaySheet)
	s.mux.HandleFunc("GET /{slug}", s.handleEventTypeGet)
	s.mux.HandleFunc("POST /{slug}", s.handleEventTypePost)
	s.mux.HandleFunc("/", s.handleNotFound)
}

// ServeHTTP applies security headers, logs one redacted line per request, and
// dispatches to the route mux.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	setSecurityHeaders(w, r.URL.Path)
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	s.mux.ServeHTTP(rec, r)
	s.logf("%s %s %d %s", r.Method, redactPath(r.URL.Path), rec.status, time.Since(start).Round(time.Microsecond))
}

func setSecurityHeaders(w http.ResponseWriter, reqPath string) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if reqPath == "/b" || strings.HasPrefix(reqPath, "/b/") || strings.HasPrefix(reqPath, "/day/") {
		h.Set("Cache-Control", "no-store")
	}
	if strings.HasPrefix(reqPath, "/day/") {
		h.Set("X-Robots-Tag", "noindex, nofollow")
	}
}

// redactPath replaces the secret segment of /b/<token> and /day/<secret>
// with … so tokens and secrets are never logged.
func redactPath(p string) string {
	for _, prefix := range []string{"/b/", "/day/"} {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok || rest == "" {
			continue
		}
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			return prefix + "…" + rest[i:]
		}
		return prefix + "…"
	}
	return p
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
