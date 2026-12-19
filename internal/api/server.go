package api

import (
	"context"
	_ "embed"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/ops"
)

// Prefix is where the handler is mounted.
const Prefix = "/api/v1/"

//go:embed openapi.json
var openAPIDoc []byte

// Options configures a Handler. Zero values pick sensible defaults.
type Options struct {
	Now  func() time.Time                 // defaults to time.Now
	Logf func(format string, args ...any) // defaults to log.Printf
}

// Handler serves /api/v1. It is the HTTP edge of internal/ops: it reads
// the bearer token, routes, decodes bodies and maps results and errors to
// JSON and problem+json. Every rule about what a token may do lives in ops.
type Handler struct {
	ops     *ops.Service
	dataDir string
	logf    func(format string, args ...any)
	mux     *http.ServeMux
}

// New builds the API handler backed by svc.
func New(svc *booking.Service, opts Options) *Handler {
	logf := opts.Logf
	if logf == nil {
		logf = log.Printf
	}
	h := &Handler{
		ops:     ops.New(svc, ops.Options{Now: opts.Now, Logf: logf}),
		dataDir: svc.DataDir,
		logf:    logf,
		mux:     http.NewServeMux(),
	}
	h.routes()
	return h
}

// route is one endpoint: its pattern, the operation it serves (whose scope
// it needs) and its handler. getOpenAPI is the one route that is no
// operation: it answers any valid token.
type route struct {
	method, path string
	op           ops.Op
	fn           http.HandlerFunc
}

// opGetOpenAPI is the document itself, which any valid token may read.
var opGetOpenAPI = ops.Op{Name: "getOpenAPI", Scope: ""}

func (h *Handler) table() []route {
	return []route{
		{"GET", "/api/v1/openapi.json", opGetOpenAPI, h.getOpenAPI},
		{"GET", "/api/v1/token", ops.OpGetToken, h.getToken},
		{"GET", "/api/v1/types", ops.OpListEventTypes, h.listTypes},
		{"GET", "/api/v1/types/{slug}", ops.OpGetEventType, h.getType},
		{"GET", "/api/v1/types/{slug}/slots", ops.OpListSlots, h.listSlots},
		{"GET", "/api/v1/bookings", ops.OpListBookings, h.listBookings},
		{"POST", "/api/v1/bookings", ops.OpCreateBooking, h.createBooking},
		{"GET", "/api/v1/bookings/{id}", ops.OpGetBooking, h.getBooking},
		{"POST", "/api/v1/bookings/{id}/cancel", ops.OpCancelBooking, h.cancelBooking},
		{"POST", "/api/v1/bookings/{id}/reschedule", ops.OpRescheduleBooking, h.rescheduleBooking},
		{"GET", "/api/v1/day", ops.OpGetDaySheet, h.getDay},
	}
}

func (h *Handler) routes() {
	for _, rt := range h.table() {
		h.mux.Handle(rt.method+" "+rt.path, h.requireScope(rt.op, rt.fn))
	}
}

type ctxKey struct{}

// callerFrom returns the caller that authenticated r.
func callerFrom(r *http.Request) ops.Caller {
	c, _ := r.Context().Value(ctxKey{}).(ops.Caller)
	return c
}

// ServeHTTP authenticates the bearer token, then routes. Nothing under
// /api/v1 or /api/skill.md, the OpenAPI document included, answers without a valid token.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, c))
	if r.URL.Path == "/api/skill.md" {
		h.handleSkillMD(w, r)
		return
	}
	if _, pattern := h.mux.Handler(r); pattern == "" {
		h.noRoute(w, r)
		return
	}
	h.mux.ServeHTTP(w, r)
}

// authenticate checks "Authorization: Bearer pen_v1_...". Cookies are never
// looked at, so an admin session cannot be used here, nor a token there.
func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (ops.Caller, bool) {
	deny := func(detail string) (ops.Caller, bool) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="penciled"`)
		writeProblem(w, problem(http.StatusUnauthorized, CodeUnauthorized, detail))
		return ops.Caller{}, false
	}
	scheme, raw, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return deny("send an API token as \"Authorization: Bearer pen_v1_...\"; make one with `penciled tokens create`")
	}
	c, err := h.ops.Authenticate(r.Context(), strings.TrimSpace(raw))
	if errors.Is(err, ops.ErrUnauthorized) {
		return deny(ops.ErrUnauthorized.Error())
	}
	if err != nil {
		writeProblem(w, h.fromError(err))
		return ops.Caller{}, false
	}
	return c, true
}

// requireScope answers 403 unless the request's caller may run op. The
// operation checks again; this answers first, with the HTTP header.
func (h *Handler) requireScope(op ops.Op, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !callerFrom(r).Can(op) {
			h.insufficientScope(w, op.Scope)
			return
		}
		next(w, r)
	})
}

func (h *Handler) insufficientScope(w http.ResponseWriter, scope string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="penciled", error="insufficient_scope", scope="`+scope+`"`)
	writeProblem(w, problem(http.StatusForbidden, CodeInsufficientScope,
		"this token lacks the \""+scope+"\" scope"))
}

// noRoute answers a path no route matches (404) or one that exists for
// other methods (405 with Allow), as problem+json.
func (h *Handler) noRoute(w http.ResponseWriter, r *http.Request) {
	var allow []string
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		probe := r.Clone(r.Context())
		probe.Method = m
		if _, pattern := h.mux.Handler(probe); pattern != "" {
			allow = append(allow, m)
		}
	}
	if len(allow) == 0 {
		writeProblem(w, problem(http.StatusNotFound, CodeNotFound, "no such endpoint; see /api/v1/openapi.json"))
		return
	}
	w.Header().Set("Allow", strings.Join(allow, ", "))
	writeProblem(w, problem(http.StatusMethodNotAllowed, CodeMethodNotAllowed, ""))
}

func (h *Handler) getOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(openAPIDoc)
}
