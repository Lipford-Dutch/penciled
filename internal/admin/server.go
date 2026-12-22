package admin

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"crypto/rand"
	"encoding/base32"
	"errors"
	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

//go:embed templates/*.html
var templateFS embed.FS

// Assets provides hashed static asset URLs and inline icons from internal/web.
type Assets interface {
	AssetPath(p string) string
	Icon(name string) template.HTML
	IconSm(name string) template.HTML
}

// Options configures the admin HTTP handler.
type Options struct {
	Now             func() time.Time
	Logf            func(format string, args ...any)
	Assets          Assets
	GoogleEndpoints calendar.Endpoints
	// TriggerSync wakes the background calendar sync loop after calendar
	// settings change or Google OAuth completes.
	TriggerSync func()
	// CalDAVHTTP is the HTTP client for CalDAV calendars; nil means the
	// default (local addresses only with PENCILED_ALLOW_LOCAL_FEEDS=1).
	CalDAVHTTP *http.Client
	// SetupCode is the code first-run setup asks for; nil means the
	// PENCILED_SETUP_CODE environment variable. Whenever it gives "", a code
	// made at start (see Handler.SetupCode) is asked for instead: setup is
	// never open without one.
	SetupCode func() string
}

// RouteInfo describes one registered admin route for testing.
type RouteInfo struct {
	Method string
	Path   string
	Public bool // true only for sign-in and setup
}

// Handler serves /admin and /admin/*.
type Handler struct {
	svc         *booking.Service
	nowFn       func() time.Time
	logf        func(format string, args ...any)
	assets      Assets
	googleEP    calendar.Endpoints
	triggerSync func()
	caldavHTTP  *http.Client
	setupCode   func() string
	ownerCode   func() string // PENCILED_SETUP_CODE (or Options.SetupCode) only, never the generated one
	limiter     *rateLimiter
	authSem     chan struct{} // bounds concurrent PBKDF2 checks
	setupMu     sync.Mutex
	oauthMu     sync.Mutex
	oauthStates map[string]oauthPending
	templates   map[string]*template.Template
	mux         *http.ServeMux
	protected   http.Handler
	routes      []RouteInfo
}

type ctxKey int

const sessionTokenKey ctxKey = 1

func sessionFromContext(ctx context.Context) string {
	v, _ := ctx.Value(sessionTokenKey).(string)
	return v
}

// New constructs an admin Handler backed by svc.
func New(svc *booking.Service, opts Options) (*Handler, error) {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	logf := opts.Logf
	if logf == nil {
		logf = log.Printf
	}
	ownerCode := opts.SetupCode
	if ownerCode == nil {
		ownerCode = func() string { return os.Getenv("PENCILED_SETUP_CODE") }
	}
	generated, err := newSetupCode()
	if err != nil {
		return nil, err
	}
	setupCode := func() string {
		if c := strings.TrimSpace(ownerCode()); c != "" {
			return c
		}
		return generated
	}
	h := &Handler{
		svc:         svc,
		nowFn:       nowFn,
		logf:        logf,
		assets:      opts.Assets,
		googleEP:    opts.GoogleEndpoints,
		triggerSync: opts.TriggerSync,
		caldavHTTP:  opts.CalDAVHTTP,
		setupCode:   setupCode,
		ownerCode:   ownerCode,
		limiter:     newRateLimiter(),
		authSem:     make(chan struct{}, 4),
		oauthStates: make(map[string]oauthPending),
		templates:   make(map[string]*template.Template),
		mux:         http.NewServeMux(),
	}
	if err := h.loadTemplates(); err != nil {
		return nil, err
	}
	h.registerRoutes()
	cop := http.NewCrossOriginProtection()
	h.protected = cop.Handler(http.HandlerFunc(h.dispatch))
	return h, nil
}

func (h *Handler) now() time.Time { return h.nowFn().UTC() }

func (h *Handler) loadTemplates() error {
	assetPath := func(p string) string {
		if h.assets != nil {
			return h.assets.AssetPath(p)
		}
		return "/static/" + strings.TrimPrefix(p, "/")
	}
	iconFn := func(name string) template.HTML {
		if h.assets != nil {
			return h.assets.Icon(name)
		}
		return ""
	}
	iconSmFn := func(name string) template.HTML {
		if h.assets != nil {
			return h.assets.IconSm(name)
		}
		return ""
	}
	funcs := template.FuncMap{
		"asset":      assetPath,
		"icon":       iconFn,
		"iconSm":     iconSmFn,
		"inc":        func(i int) int { return i + 1 },
		"crewHasCal": crewHasCal,
		"zoneLabel":  tz.Label,
		// errorHref links an error message to the field it is about.
		"errorHref": errorHref,
		"fieldErr":  fieldErr,
		// detailsArgs passes the booking page and its details form to "details-form".
		"detailsArgs": func(p bookingDetailData, f *detailsForm) map[string]any {
			return map[string]any{"Page": p, "Form": f}
		},
	}

	authPages := []string{"setup.html", "signin.html", "error.html"}
	for _, p := range authPages {
		t, err := template.New("auth_layout.html").Funcs(funcs).ParseFS(templateFS, "templates/auth_layout.html", "templates/"+p)
		if err != nil {
			return fmt.Errorf("parse admin template %s: %w", p, err)
		}
		h.templates[p] = t
	}
	shellPages := []string{
		"dashboard.html", "password.html", "types.html", "type_form.html",
		"availability.html", "crews.html", "new_booking.html", "business.html", "brand.html", "calendars.html", "mail.html",
		"bookings.html", "booking_detail.html", "day.html", "week.html", "tokens.html", "webhooks.html", "hub.html",
		"outbound_resume.html", "delivery.html", "customer.html",
	}
	// Partials a page uses besides layout.html.
	extras := map[string][]string{
		"day.html":            {"templates/day_close.html", "templates/meeting_cell.html"},
		"bookings.html":       {"templates/meeting_cell.html"},
		"booking_detail.html": {"templates/meeting_cell.html", "templates/details_form.html"},
		"customer.html":       {"templates/meeting_cell.html"},
	}
	for _, p := range shellPages {
		files := append([]string{"templates/layout.html", "templates/" + p}, extras[p]...)
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(templateFS, files...)
		if err != nil {
			return fmt.Errorf("parse admin template %s: %w", p, err)
		}
		h.templates[p] = t
	}
	return nil
}

func (h *Handler) addRoute(method, pattern string, public bool, fn http.HandlerFunc) {
	h.routes = append(h.routes, RouteInfo{Method: method, Path: pattern, Public: public})
	h.mux.HandleFunc(method+" "+pattern, fn)
}

func (h *Handler) registerRoutes() {
	h.addRoute("GET", "/admin/setup", true, h.handleSetupGet)
	h.addRoute("POST", "/admin/setup", true, h.handleSetupPost)
	h.addRoute("GET", "/admin/sign-in", true, h.handleSignInGet)
	h.addRoute("POST", "/admin/sign-in", true, h.handleSignInPost)

	h.addRoute("GET", "/admin", false, h.handleDashboard)
	h.addRoute("GET", "/admin/{$}", false, h.handleDashboard)
	h.addRoute("POST", "/admin/sign-out", false, h.handleSignOut)
	h.addRoute("GET", "/admin/password", false, h.handlePasswordGet)
	h.addRoute("POST", "/admin/password", false, h.handlePasswordPost)
	h.addRoute("GET", "/admin/event-types", false, h.handleTypesList)
	h.addRoute("GET", "/admin/event-types/new", false, h.handleTypeNewGet)
	h.addRoute("POST", "/admin/event-types", false, h.handleTypeCreatePost)
	h.addRoute("GET", "/admin/event-types/{slug}", false, h.handleTypeEditGet)
	h.addRoute("POST", "/admin/event-types/{slug}", false, h.handleTypeEditPost)
	h.addRoute("POST", "/admin/event-types/{slug}/toggle", false, h.handleTypeTogglePost)
	h.addRoute("POST", "/admin/event-types/{slug}/archive", false, h.handleTypeArchivePost)
	h.addRoute("POST", "/admin/event-types/{slug}/restore", false, h.handleTypeRestorePost)
	h.addRoute("POST", "/admin/event-types/{slug}/delete", false, h.handleTypeDeletePost)
	h.addRoute("GET", "/admin/business", false, h.handleBusinessGet)
	h.addRoute("POST", "/admin/business", false, h.handleBusinessPost)
	h.addRoute("GET", "/admin/crews", false, h.handleCrewsGet)
	h.addRoute("POST", "/admin/crews", false, h.handleCrewsPost)
	h.addRoute("GET", "/admin/brand", false, h.handleBrandGet)
	h.addRoute("POST", "/admin/brand", false, h.handleBrandPost)
	h.addRoute("GET", "/admin/calendars", false, h.handleCalendarsGet)
	h.addRoute("POST", "/admin/calendars/ics", false, h.handleICSAddPost)
	h.addRoute("POST", "/admin/calendars/ics/remove", false, h.handleICSRemovePost)
	h.addRoute("POST", "/admin/calendars/google/credentials", false, h.handleGoogleCredsPost)
	h.addRoute("POST", "/admin/calendars/google/start", false, h.handleGoogleStartPost)
	h.addRoute("GET", "/admin/calendars/google/callback", false, h.handleGoogleCallbackGet)
	h.addRoute("POST", "/admin/calendars/google/calendars", false, h.handleGoogleCalendarsPost)
	h.addRoute("POST", "/admin/calendars/google/disconnect", false, h.handleGoogleDisconnectPost)
	h.addRoute("POST", "/admin/calendars/google/remove", false, h.handleGoogleRemovePost)
	h.addRoute("POST", "/admin/calendars/caldav", false, h.handleCalDAVSavePost)
	h.addRoute("POST", "/admin/calendars/caldav/remove", false, h.handleCalDAVRemovePost)
	h.addRoute("POST", "/admin/calendars/sync", false, h.handleCalendarsSyncPost)
	h.addRoute("GET", "/admin/connect", false, h.handleConnectGet)
	h.addRoute("GET", "/admin/integrations", false, h.handleIntegrationsGet)
	h.addRoute("GET", "/admin/mail", false, h.handleMailGet)
	h.addRoute("POST", "/admin/mail", false, h.handleMailPost)
	h.addRoute("POST", "/admin/mail/test", false, h.handleMailTestPost)
	h.addRoute("GET", "/admin/delivery", false, h.handleDeliveryGet)
	h.addRoute("POST", "/admin/delivery/retry", false, h.handleDeliveryRetryPost)
	h.addRoute("POST", "/admin/delivery/retry-all", false, h.handleDeliveryRetryAllPost)
	h.addRoute("GET", "/admin/availability", false, h.handleAvailability)
	h.addRoute("POST", "/admin/availability", false, h.handleAvailability)
	h.addRoute("GET", "/admin/bookings/new", false, h.handleNewBooking)
	h.addRoute("POST", "/admin/bookings", false, h.handleNewBooking)
	h.addRoute("GET", "/admin/bookings", false, h.handleBookingsList)
	h.addRoute("GET", "/admin/bookings/export", false, h.handleBookingsExport)
	h.addRoute("GET", "/admin/bookings/{id}", false, h.handleBookingDetailGet)
	h.addRoute("POST", "/admin/bookings/{id}/cancel", false, h.handleBookingCancelPost)
	h.addRoute("POST", "/admin/bookings/{id}/reschedule", false, h.handleBookingReschedulePost)
	h.addRoute("POST", "/admin/bookings/{id}/crew", false, h.handleBookingCrewPost)
	h.addRoute("POST", "/admin/bookings/{id}/meeting", false, h.handleBookingMeetingPost)
	h.addRoute("POST", "/admin/bookings/{id}/meeting-link", false, h.handleBookingMeetingLinkPost)
	h.addRoute("POST", "/admin/bookings/{id}/details", false, h.handleBookingDetailsPost)
	h.addRoute("POST", "/admin/bookings/{id}/private-note", false, h.handleBookingPrivateNotePost)
	h.addRoute("GET", "/admin/customers", false, h.handleCustomerGet)
	h.addRoute("POST", "/admin/bookings/{id}/on-the-way", false, h.handleBookingOnTheWayPost)
	h.addRoute("POST", "/admin/bookings/{id}/done", false, h.handleBookingDonePost)
	h.addRoute("POST", "/admin/bookings/{id}/on-the-way/undo", false, h.handleBookingOnTheWayUndoPost)
	h.addRoute("POST", "/admin/bookings/{id}/done/undo", false, h.handleBookingDoneUndoPost)
	h.addRoute("GET", "/admin/day", false, h.handleDaySheetGet)
	h.addRoute("POST", "/admin/day/close", false, h.handleDayClosePost)
	h.addRoute("GET", "/admin/week", false, h.handleWeekGet)
	h.addRoute("GET", "/admin/webhooks", false, h.handleWebhooks)
	h.addRoute("POST", "/admin/webhooks", false, h.handleWebhooks)
	h.addRoute("POST", "/admin/webhooks/{id}", false, h.handleWebhookAction)
	h.addRoute("GET", "/admin/tokens", false, h.handleTokensGet)
	h.addRoute("POST", "/admin/tokens", false, h.handleTokensCreatePost)
	h.addRoute("POST", "/admin/tokens/{id}/revoke", false, h.handleTokensRevokePost)
	h.addRoute("GET", "/admin/outbound/resume", false, h.handleOutboundResumeGet)
	h.addRoute("POST", "/admin/outbound/resume", false, h.handleOutboundResumePost)
}

// SetupCode is the code /admin/setup asks for while no owner password
// exists: the owner's own (PENCILED_SETUP_CODE) when set, otherwise one made
// when the handler was created, which `penciled serve` prints in its log.
// Whoever can read the log, and nobody else, can then claim a new install.
func (h *Handler) SetupCode() string { return h.setupCode() }

// newSetupCode returns 80 random bits as four groups of four letters and
// digits, like "k3td-9xwq-4hmn-p7ra": short enough to type from a log line.
func newSetupCode() (string, error) {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	s := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf))
	return s[0:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:16], nil
}

// RegisteredRoutes returns every route registered on the admin handler.
func (h *Handler) RegisteredRoutes() []RouteInfo {
	out := make([]RouteInfo, len(h.routes))
	copy(out, h.routes)
	return out
}

// maxFormBody caps the body of any admin request (1 MB; the largest real
// form is a long list of postal codes).
const maxFormBody = 1 << 20

// renderBadForm answers a form that could not be read: 413 with a plain
// sentence when it was over maxFormBody, 400 otherwise.
func (h *Handler) renderBadForm(w http.ResponseWriter, err error) {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		h.renderAuthError(w, http.StatusRequestEntityTooLarge, "That form is too large", "Nothing was saved. Go back, shorten what you entered and try again.")
		return
	}
	h.renderAuthError(w, http.StatusBadRequest, "Invalid form submission", "Please reload the page and try again.")
}

// ServeHTTP enforces headers, cross-origin protection, setup/auth gates and CSRF.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	// Every admin form is small; sign-in and setup are open to anyone.
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxFormBody)
	}
	h.protected.ServeHTTP(w, r)
}

func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	hasPw := HasPassword(h.svc.DataDir)

	if !hasPw {
		if path != "/admin/setup" {
			http.Redirect(w, r, "/admin/setup", http.StatusSeeOther)
			return
		}
		h.mux.ServeHTTP(w, r)
		return
	}

	// Password exists: /admin/setup is permanently gone.
	if path == "/admin/setup" {
		h.renderAuthError(w, http.StatusNotFound, "Page not found", "That page is not available.")
		return
	}

	// Sign-in page is reachable without a session.
	if path == "/admin/sign-in" {
		h.mux.ServeHTTP(w, r)
		return
	}

	secure := h.secureCookies(r)
	sessToken, ok := h.authenticate(w, r, secure)
	if !ok {
		target := "/admin/sign-in"
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if next := safeNextPath(r.URL.RequestURI()); next != "" && next != "/admin" && next != "/admin/" {
				target += "?next=" + url.QueryEscape(next)
			}
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}

	// Every authenticated POST must carry a valid session-bound CSRF token.
	if r.Method == http.MethodPost {
		// The logo upload is the one multipart form; the body is already
		// capped at maxFormBody, so it is parsed in memory.
		parse := r.ParseForm
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "multipart/form-data" {
			parse = func() error { return r.ParseMultipartForm(maxFormBody) }
		}
		if err := parse(); err != nil {
			h.renderBadForm(w, err)
			return
		}
		if !verifySessionCSRF(sessToken, r.FormValue("csrf_token")) {
			h.renderAuthError(w, http.StatusForbidden, "Form token expired", "Please go back, reload the page and try again.")
			return
		}
	}

	ctx := context.WithValue(r.Context(), sessionTokenKey, sessToken)
	h.mux.ServeHTTP(w, r.WithContext(ctx))
}

// safeNextPath allows only same-site /admin paths and rejects absolute or protocol-relative URLs.
func safeNextPath(p string) string {
	if p == "" || !strings.HasPrefix(p, "/admin") || strings.HasPrefix(p, "//") {
		return ""
	}
	if strings.ContainsAny(p, "\r\n\\") {
		return ""
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return ""
	}
	return p
}

func (h *Handler) render(w http.ResponseWriter, status int, name string, data any) {
	tmpl, ok := h.templates[name]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		h.logf("admin: render %s: %v", name, err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (h *Handler) renderAuthError(w http.ResponseWriter, status int, heading, message string) {
	h.render(w, status, "error.html", map[string]any{
		"Title":   heading + " — penciled",
		"Heading": heading,
		"Message": message,
	})
}

// shellData holds common fields for all authenticated admin pages.
type shellData struct {
	Title          string
	BusinessName   string
	Section        string // top-level nav: "dashboard", "today", "appointments", "services", "connect", "settings"
	Sub            string // sub-navigation under connect and settings, such as "business" or "crews"
	ShowVisits     bool   // false in meetings mode: on-site features are hidden from the owner
	CSRFToken      string
	Flash          string
	Error          string
	FieldErrors    map[string]string
	ErrorItems     []errorItem
	OutboundPaused bool
	OutboundReason string
	OutboundHeld   string // what the pause holds back, with counts
}

// newShell fills the page frame. section is a top-level nav key, optionally
// followed by "/" and a sub-navigation key ("settings/crews").
func (h *Handler) newShell(r *http.Request, title, section string) shellData {
	biz := "penciled"
	showVisits := true
	if cfg, err := config.LoadConfig(h.svc.DataDir); err == nil {
		if cfg.Business.Name != "" {
			biz = cfg.Business.Name
		}
		showVisits = cfg.Business.ShowsVisits()
	}
	top, sub, _ := strings.Cut(section, "/")
	sh := shellData{
		Title:        title + " — " + biz,
		BusinessName: biz,
		Section:      top,
		Sub:          sub,
		ShowVisits:   showVisits,
		CSRFToken:    sessionCSRFToken(sessionFromContext(r.Context())),
	}
	if h.svc != nil && h.svc.Store != nil {
		if inst, err := h.svc.Store.InstanceState(r.Context()); err == nil && inst.OutboundPaused {
			sh.OutboundPaused = true
			sh.OutboundReason = inst.OutboundPausedReason
			if held, err := h.svc.Store.HeldOutbound(r.Context()); err == nil {
				sh.OutboundHeld = heldSummary(held)
			}
		}
	}
	if r.URL.Query().Get("outbound") == "resumed" {
		sh.Flash = "Sending resumed. Held emails, calendar writes and webhooks go out now."
	}
	return sh
}
