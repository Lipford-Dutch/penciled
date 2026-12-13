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
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Prefix is where the handler is mounted.
const Prefix = "/api/v1/"

// touchEvery is how often a token's last-used time is written, at most.
const touchEvery = time.Minute

//go:embed openapi.json
var openAPIDoc []byte

// Options configures a Handler. Zero values pick sensible defaults.
type Options struct {
	Now  func() time.Time                 // defaults to time.Now
	Logf func(format string, args ...any) // defaults to log.Printf
}

// Handler serves /api/v1.
type Handler struct {
	svc   *booking.Service
	nowFn func() time.Time
	logf  func(format string, args ...any)
	mux   *http.ServeMux
}

// New builds the API handler backed by svc.
func New(svc *booking.Service, opts Options) *Handler {
	h := &Handler{svc: svc, nowFn: opts.Now, logf: opts.Logf, mux: http.NewServeMux()}
	if h.nowFn == nil {
		h.nowFn = time.Now
	}
	if h.logf == nil {
		h.logf = log.Printf
	}
	h.routes()
	return h
}

func (h *Handler) now() time.Time { return h.nowFn().UTC() }

// route is one endpoint: its pattern, the scope it needs ("" means any
// valid token) and its handler.
type route struct {
	method, path, scope string
	fn                  http.HandlerFunc
}

func (h *Handler) table() []route {
	return []route{
		{"GET", "/api/v1/openapi.json", "", h.getOpenAPI},
		{"GET", "/api/v1/token", "", h.getToken},
		{"GET", "/api/v1/types", ScopeRead, h.listTypes},
		{"GET", "/api/v1/types/{slug}", ScopeRead, h.getType},
		{"GET", "/api/v1/types/{slug}/slots", ScopeRead, h.listSlots},
		{"GET", "/api/v1/bookings", ScopeRead, h.listBookings},
		{"POST", "/api/v1/bookings", ScopeBook, h.createBooking},
		{"GET", "/api/v1/bookings/{id}", ScopeRead, h.getBooking},
		{"POST", "/api/v1/bookings/{id}/cancel", ScopeBook, h.cancelBooking},
		{"POST", "/api/v1/bookings/{id}/reschedule", ScopeBook, h.rescheduleBooking},
		{"GET", "/api/v1/day", ScopeRead, h.getDay},
	}
}

func (h *Handler) routes() {
	for _, rt := range h.table() {
		h.mux.Handle(rt.method+" "+rt.path, h.requireScope(rt.scope, rt.fn))
	}
}

type ctxKey struct{}

// tokenFrom returns the token that authenticated r.
func tokenFrom(r *http.Request) store.APIToken {
	t, _ := r.Context().Value(ctxKey{}).(store.APIToken)
	return t
}

// ServeHTTP authenticates the bearer token, then routes. Nothing under
// /api/v1, the OpenAPI document included, answers without a valid token.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	tok, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, tok))
	if _, pattern := h.mux.Handler(r); pattern == "" {
		h.noRoute(w, r)
		return
	}
	h.mux.ServeHTTP(w, r)
}

// authenticate checks "Authorization: Bearer pen_v1_...". Cookies are never
// looked at, so an admin session cannot be used here, nor a token there.
func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (store.APIToken, bool) {
	deny := func(detail string) (store.APIToken, bool) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="penciled"`)
		writeProblem(w, problem(http.StatusUnauthorized, CodeUnauthorized, detail))
		return store.APIToken{}, false
	}
	scheme, raw, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return deny("send an API token as \"Authorization: Bearer pen_v1_...\"; make one with `penciled tokens create`")
	}
	raw = strings.TrimSpace(raw)
	if !wellFormed(raw) {
		return deny("the API token is not valid")
	}
	tok, err := h.svc.Store.APITokenByHash(r.Context(), HashToken(raw))
	if errors.Is(err, store.ErrNoAPIToken) || (err == nil && !tok.Active()) {
		return deny("the API token is not valid")
	}
	if err != nil {
		writeProblem(w, h.fromError(err))
		return store.APIToken{}, false
	}
	now := h.now()
	if now.Sub(tok.LastUsed) >= touchEvery {
		if err := h.svc.Store.TouchAPIToken(r.Context(), tok.ID, now); err != nil {
			h.logf("penciled: api: token %d: last used: %v", tok.ID, err)
		}
	}
	return tok, true
}

// requireScope answers 403 unless the request's token holds scope.
func (h *Handler) requireScope(scope string, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if scope != "" && !HasScope(tokenFrom(r).Scopes, scope) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="penciled", error="insufficient_scope", scope="`+scope+`"`)
			writeProblem(w, problem(http.StatusForbidden, CodeInsufficientScope,
				"this token lacks the \""+scope+"\" scope"))
			return
		}
		next(w, r)
	})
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
