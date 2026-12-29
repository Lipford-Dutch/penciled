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
	h.registerRoutes(h.mux.HandleFunc)
	cop := http.NewCrossOriginProtection()
	h.protected = cop.Handler(http.HandlerFunc(h.dispatch))
	return h, nil
}

func (h *Handler) now() time.Time { return h.nowFn().UTC() }

func (h *Handler) loadTemplates() error {
	funcs := template.FuncMap{
		"asset":      h.assets.AssetPath,
		"icon":       h.assets.Icon,
		"iconSm":     h.assets.IconSm,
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

func (h *Handler) registerRoutes(handle func(string, func(http.ResponseWriter, *http.Request))) {
	handle("GET /admin/setup", h.handleSetupGet)
	handle("POST /admin/setup", h.handleSetupPost)
	handle("GET /admin/sign-in", h.handleSignInGet)
	handle("POST /admin/sign-in", h.handleSignInPost)

	handle("GET /admin", h.handleDashboard)
	handle("GET /admin/{$}", h.handleDashboard)
	handle("POST /admin/sign-out", h.handleSignOut)
	handle("GET /admin/password", h.handlePasswordGet)
	handle("POST /admin/password", h.handlePasswordPost)
	handle("GET /admin/event-types", h.handleTypesList)
	handle("GET /admin/event-types/new", h.handleTypeNewGet)
	handle("POST /admin/event-types", h.handleTypeCreatePost)
	handle("GET /admin/event-types/{slug}", h.handleTypeEditGet)
	handle("POST /admin/event-types/{slug}", h.handleTypeEditPost)
	handle("POST /admin/event-types/{slug}/toggle", h.handleTypeTogglePost)
	handle("POST /admin/event-types/{slug}/archive", h.handleTypeArchivePost)
	handle("POST /admin/event-types/{slug}/restore", h.handleTypeRestorePost)
	handle("POST /admin/event-types/{slug}/delete", h.handleTypeDeletePost)
	handle("GET /admin/business", h.handleBusinessGet)
	handle("POST /admin/business", h.handleBusinessPost)
	handle("GET /admin/crews", h.handleCrewsGet)
	handle("POST /admin/crews", h.handleCrewsPost)
	handle("GET /admin/brand", h.handleBrandGet)
	handle("POST /admin/brand", h.handleBrandPost)
	handle("GET /admin/calendars", h.handleCalendarsGet)
	handle("POST /admin/calendars/ics", h.handleICSAddPost)
	handle("POST /admin/calendars/ics/remove", h.handleICSRemovePost)
	handle("POST /admin/calendars/google/credentials", h.handleGoogleCredsPost)
	handle("POST /admin/calendars/google/start", h.handleGoogleStartPost)
	handle("GET /admin/calendars/google/callback", h.handleGoogleCallbackGet)
	handle("POST /admin/calendars/google/calendars", h.handleGoogleCalendarsPost)
	handle("POST /admin/calendars/google/disconnect", h.handleGoogleDisconnectPost)
	handle("POST /admin/calendars/google/remove", h.handleGoogleRemovePost)
	handle("POST /admin/calendars/caldav", h.handleCalDAVSavePost)
	handle("POST /admin/calendars/caldav/remove", h.handleCalDAVRemovePost)
	handle("POST /admin/calendars/sync", h.handleCalendarsSyncPost)
	handle("GET /admin/connect", h.handleConnectGet)
	handle("GET /admin/integrations", h.handleIntegrationsGet)
	handle("GET /admin/mail", h.handleMailGet)
	handle("POST /admin/mail", h.handleMailPost)
	handle("POST /admin/mail/test", h.handleMailTestPost)
	handle("GET /admin/delivery", h.handleDeliveryGet)
	handle("POST /admin/delivery/retry", h.handleDeliveryRetryPost)
	handle("POST /admin/delivery/retry-all", h.handleDeliveryRetryAllPost)
	handle("GET /admin/availability", h.handleAvailability)
	handle("POST /admin/availability", h.handleAvailability)
	handle("GET /admin/bookings/new", h.handleNewBooking)
	handle("POST /admin/bookings", h.handleNewBooking)
	handle("GET /admin/bookings", h.handleBookingsList)
	handle("GET /admin/bookings/export", h.handleBookingsExport)
	handle("GET /admin/bookings/{id}", h.handleBookingDetailGet)
	handle("POST /admin/bookings/{id}/cancel", h.handleBookingCancelPost)
	handle("POST /admin/bookings/{id}/reschedule", h.handleBookingReschedulePost)
	handle("POST /admin/bookings/{id}/crew", h.handleBookingCrewPost)
	handle("POST /admin/bookings/{id}/meeting", h.handleBookingMeetingPost)
	handle("POST /admin/bookings/{id}/meeting-link", h.handleBookingMeetingLinkPost)
	handle("POST /admin/bookings/{id}/details", h.handleBookingDetailsPost)
	handle("POST /admin/bookings/{id}/private-note", h.handleBookingPrivateNotePost)
	handle("GET /admin/customers", h.handleCustomerGet)
	handle("POST /admin/bookings/{id}/on-the-way", h.handleBookingOnTheWayPost)
	handle("POST /admin/bookings/{id}/done", h.handleBookingDonePost)
	handle("POST /admin/bookings/{id}/on-the-way/undo", h.handleBookingOnTheWayUndoPost)
	handle("POST /admin/bookings/{id}/done/undo", h.handleBookingDoneUndoPost)
	handle("GET /admin/day", h.handleDaySheetGet)
	handle("POST /admin/day/close", h.handleDayClosePost)
	handle("GET /admin/week", h.handleWeekGet)
	handle("GET /admin/webhooks", h.handleWebhooks)
	handle("POST /admin/webhooks", h.handleWebhooks)
	handle("POST /admin/webhooks/{id}", h.handleWebhookAction)
	handle("GET /admin/tokens", h.handleTokensGet)
	handle("POST /admin/tokens", h.handleTokensCreatePost)
	handle("POST /admin/tokens/{id}/revoke", h.handleTokensRevokePost)
	handle("GET /admin/outbound/resume", h.handleOutboundResumeGet)
	handle("POST /admin/outbound/resume", h.handleOutboundResumePost)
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
		biz = cfg.Business.Name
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
	if inst, err := h.svc.Store.InstanceState(r.Context()); err == nil && inst.OutboundPaused {
		sh.OutboundPaused = true
		sh.OutboundReason = inst.OutboundPausedReason
		if held, err := h.svc.Store.HeldOutbound(r.Context()); err == nil {
			sh.OutboundHeld = heldSummary(held)
		}
	}
	if r.URL.Query().Get("outbound") == "resumed" {
		sh.Flash = "Sending resumed. Held emails, calendar writes and webhooks go out now."
	}
	return sh
}
