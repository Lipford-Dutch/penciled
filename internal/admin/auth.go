package admin

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

func (h *Handler) clientKey(r *http.Request) string {
	var trusted []string
	if cfg, err := config.LoadConfig(h.svc.DataDir); err == nil {
		trusted = cfg.Server.TrustedProxies
	}
	return clientKeyFor(r, trusted)
}

type signInData struct {
	Title     string
	CSRFToken string
	Next      string
	Error     string
}

func (h *Handler) handleSignInGet(w http.ResponseWriter, r *http.Request) {
	secure := h.secureCookies(r)
	if _, ok := h.authenticate(w, r, secure); ok {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	tok, err := ensurePreCSRF(w, r, secure)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Something went wrong", "Please try again.")
		return
	}
	h.render(w, http.StatusOK, "signin.html", signInData{
		Title:     "Sign in — penciled",
		CSRFToken: tok,
		Next:      safeNextPath(r.URL.Query().Get("next")),
	})
}

func (h *Handler) handleSignInPost(w http.ResponseWriter, r *http.Request) {
	secure := h.secureCookies(r)
	if err := r.ParseForm(); err != nil {
		h.renderBadForm(w, err)
		return
	}
	if !verifyPreCSRF(r, r.FormValue("csrf_token")) {
		h.renderAuthError(w, http.StatusForbidden, "Form token expired", "Please go back, reload the page and try again.")
		return
	}
	next := safeNextPath(r.FormValue("next"))
	tok, _ := ensurePreCSRF(w, r, secure)

	now := h.now()
	allowed, retryAfter, refund := h.limiter.Reserve(h.clientKey(r), now)
	if !allowed {
		secs := int(math.Ceil(retryAfter.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		h.render(w, http.StatusTooManyRequests, "signin.html", signInData{
			Title:     "Sign in — penciled",
			CSRFToken: tok,
			Next:      next,
			Error:     fmt.Sprintf("Too many sign-in attempts. Wait %d seconds and try again.", secs),
		})
		return
	}

	// Bound concurrent PBKDF2 checks so a parallel burst cannot exhaust CPU.
	select {
	case h.authSem <- struct{}{}:
		defer func() { <-h.authSem }()
	case <-r.Context().Done():
		refund()
		return
	}

	ok, err := CheckPassword(h.svc.DataDir, r.FormValue("password"))
	if err != nil {
		h.logf("admin: check password: %v", err)
	}
	if !ok {
		h.render(w, http.StatusUnauthorized, "signin.html", signInData{
			Title:     "Sign in — penciled",
			CSRFToken: tok,
			Next:      next,
			Error:     "That password is not right. Try again.",
		})
		return
	}
	refund()

	if _, err := h.createSession(r.Context(), w, secure); err != nil {
		h.logf("admin: create session: %v", err)
		h.renderAuthError(w, http.StatusInternalServerError, "Something went wrong", "Please try again.")
		return
	}
	if next == "" {
		next = "/admin"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (h *Handler) handleSignOut(w http.ResponseWriter, r *http.Request) {
	sessToken := sessionFromContext(r.Context())
	if sessToken != "" {
		_ = h.svc.Store.DeleteAdminSession(r.Context(), hashSessionToken(sessToken))
	}
	clearSessionCookie(w, h.secureCookies(r))
	http.Redirect(w, r, "/admin/sign-in", http.StatusSeeOther)
}

type setupData struct {
	Title        string
	CSRFToken    string
	NeedCode     bool
	SetupCode    string // filled in for the desktop app only (see prefillSetupCode)
	Error        string
	BusinessName string
	TimeZone     string
	Zones        []string
	TypeName     string
	TypeKind     string
	TypeLength   string
	NeedsAddress bool
}

func (h *Handler) handleSetupGet(w http.ResponseWriter, r *http.Request) {
	secure := h.secureCookies(r)
	tok, err := ensurePreCSRF(w, r, secure)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Something went wrong", "Please try again.")
		return
	}
	d := setupData{
		Title:        "Set up penciled",
		CSRFToken:    tok,
		NeedCode:     true,
		BusinessName: "My Business",
		TimeZone:     "America/New_York",
		TypeName:     "Estimate visit",
		TypeKind:     "window",
		TypeLength:   "1h",
		NeedsAddress: true,
	}
	if cfg, err := config.LoadConfig(h.svc.DataDir); err == nil {
		if cfg.Business.Name != "" {
			d.BusinessName = cfg.Business.Name
		}
		if cfg.Business.TimeZone != "" {
			d.TimeZone = cfg.Business.TimeZone
		}
	}
	d.SetupCode = h.prefillSetupCode(r)
	d.Zones = web.ZoneOptions(d.TimeZone)
	h.render(w, http.StatusOK, "setup.html", d)
}

func (h *Handler) handleSetupPost(w http.ResponseWriter, r *http.Request) {
	secure := h.secureCookies(r)
	if err := r.ParseForm(); err != nil {
		h.renderBadForm(w, err)
		return
	}
	if !verifyPreCSRF(r, r.FormValue("csrf_token")) {
		h.renderAuthError(w, http.StatusForbidden, "Form token expired", "Please go back, reload the page and try again.")
		return
	}
	tok, _ := ensurePreCSRF(w, r, secure)

	d := setupData{
		Title:        "Set up penciled",
		CSRFToken:    tok,
		NeedCode:     true,
		BusinessName: strings.TrimSpace(r.FormValue("business_name")),
		TimeZone:     strings.TrimSpace(r.FormValue("time_zone")),
		TypeName:     strings.TrimSpace(r.FormValue("type_name")),
		TypeKind:     strings.TrimSpace(r.FormValue("type_kind")),
		TypeLength:   strings.TrimSpace(r.FormValue("type_length")),
		NeedsAddress: r.FormValue("needs_address") == "1",
	}
	if d.TypeKind == "" {
		d.TypeKind = "window"
	}
	if d.TypeLength == "" {
		d.TypeLength = "1h"
	}
	d.Zones = web.ZoneOptions(d.TimeZone)

	fail := func(status int, msg string) {
		d.Error = msg
		h.render(w, status, "setup.html", d)
	}

	h.setupMu.Lock()
	defer h.setupMu.Unlock()

	if HasPassword(h.svc.DataDir) {
		h.renderAuthError(w, http.StatusNotFound, "Page not found", "That page is not available.")
		return
	}

	now := h.now()
	allowed, retryAfter, refund := h.limiter.Reserve(h.clientKey(r), now)
	if !allowed {
		secs := int(math.Ceil(retryAfter.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		fail(http.StatusTooManyRequests, fmt.Sprintf("Too many attempts. Wait %d seconds and try again.", secs))
		return
	}

	// Setup always needs the code: the owner's, or the one in the server log.
	{
		gotSum := sha256.Sum256([]byte(strings.TrimSpace(r.FormValue("setup_code"))))
		wantSum := sha256.Sum256([]byte(h.setupCode()))
		if subtle.ConstantTimeCompare(gotSum[:], wantSum[:]) != 1 {
			fail(http.StatusForbidden, "The setup code does not match. It is in the log penciled wrote when it started, on the line that mentions /admin/setup.")
			return
		}
	}
	refund()

	pw := r.FormValue("password")
	pwConfirm := r.FormValue("password_confirm")
	if err := ValidatePassword(pw); err != nil {
		fail(http.StatusBadRequest, err.Error()+".")
		return
	}
	if pw != pwConfirm {
		fail(http.StatusBadRequest, "The two passwords do not match.")
		return
	}

	// Build and validate config and first event type BEFORE writing anything.
	// Refuse to silently overwrite an existing corrupt config.toml.
	cfgPath := filepath.Join(h.svc.DataDir, "config.toml")
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		if _, statErr := os.Stat(cfgPath); statErr == nil || !errors.Is(statErr, os.ErrNotExist) {
			fail(http.StatusInternalServerError, "Existing config.toml could not be parsed ("+err.Error()+"). Fix or remove config.toml before completing setup.")
			return
		}
		cfg = &config.Config{}
	}
	cfg.Business.Name = d.BusinessName
	cfg.Business.TimeZone = d.TimeZone
	if cfg.Business.TimeFormat == "" {
		cfg.Business.TimeFormat = config.TimeFormat12h
	}
	if err := config.ValidateConfig(h.svc.DataDir, cfg); err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}

	var firstET *config.EventType
	var existingHash string
	if d.TypeName != "" {
		dur, msg := config.ParseDurationMinutes(d.TypeLength, true)
		if msg != "" {
			fail(http.StatusBadRequest, "First event type length: enter a whole number of minutes or hours, like 30m, 1h or 1h30m.")
			return
		}
		// The same bounded, never-reserved slug the event types page makes.
		slug := config.UniqueSlug(h.svc.DataDir, d.TypeName)
		existingHash, _ = config.EventTypeHash(h.svc.DataDir, slug)
		firstET = &config.EventType{
			Slug:          slug,
			Name:          d.TypeName,
			Kind:          d.TypeKind,
			Length:        dur,
			MinimumNotice: 24 * time.Hour,
			HowFarAhead:   21,
			Enabled:       true,
			NeedsAddress:  d.NeedsAddress,
			Hours:         defaultWeekdayHours(),
		}
		if firstET.Kind == "window" {
			firstET.Windows = []config.Window{
				{Start: 8 * 60, End: 10 * 60, Capacity: 2},
				{Start: 13 * 60, End: 15 * 60, Capacity: 2},
			}
			if firstET.NeedsAddress {
				firstET.TravelBuffer = 30 * time.Minute
			}
		} else {
			firstET.Step = dur
		}
		if err := config.ValidateEventType(cfg, firstET); err != nil {
			fail(http.StatusBadRequest, err.Error())
			return
		}
	}

	// Create password hash exclusively first; remove it if a subsequent file write fails.
	if err := CreatePasswordExclusive(r.Context(), h.svc.DataDir, h.svc.Store, pw); err != nil {
		if errors.Is(err, ErrPasswordExists) {
			h.renderAuthError(w, http.StatusNotFound, "Page not found", "That page is not available.")
			return
		}
		h.logf("admin: set password during setup: %v", err)
		fail(http.StatusInternalServerError, "Could not save the owner password.")
		return
	}

	if _, err := config.SaveConfig(h.svc.DataDir, cfg, ""); err != nil {
		_ = os.Remove(PasswordFilePath(h.svc.DataDir))
		fail(http.StatusBadRequest, err.Error())
		return
	}
	if firstET != nil {
		if _, err := config.SaveEventType(h.svc.DataDir, firstET, existingHash); err != nil {
			_ = os.Remove(PasswordFilePath(h.svc.DataDir))
			fail(http.StatusBadRequest, err.Error())
			return
		}
	}

	if _, err := h.createSession(r.Context(), w, h.secureCookies(r)); err != nil {
		h.logf("admin: create session after setup: %v", err)
		h.renderAuthError(w, http.StatusInternalServerError, "Something went wrong", "Please sign in.")
		return
	}
	http.Redirect(w, r, "/admin?setup=done", http.StatusSeeOther)
}

func defaultWeekdayHours() [7][]config.TimeRange {
	var hrs [7][]config.TimeRange
	r := []config.TimeRange{{Start: 8 * 60, End: 17 * 60}}
	for _, wd := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday} {
		hrs[wd] = r
	}
	return hrs
}

type passwordPageData struct {
	shellData
}

func (h *Handler) handlePasswordGet(w http.ResponseWriter, r *http.Request) {
	d := passwordPageData{shellData: h.newShell(r, "Change password", "settings")}
	h.render(w, http.StatusOK, "password.html", d)
}

func (h *Handler) handlePasswordPost(w http.ResponseWriter, r *http.Request) {
	d := passwordPageData{shellData: h.newShell(r, "Change password", "settings")}
	cur := r.FormValue("current_password")
	next := r.FormValue("new_password")
	confirm := r.FormValue("confirm_password")

	ok, err := CheckPassword(h.svc.DataDir, cur)
	if err != nil {
		h.logf("admin: check password: %v", err)
	}
	if !ok {
		d.Error = "Your current password is not right."
		h.render(w, http.StatusBadRequest, "password.html", d)
		return
	}
	if err := ValidatePassword(next); err != nil {
		d.Error = err.Error() + "."
		h.render(w, http.StatusBadRequest, "password.html", d)
		return
	}
	if next != confirm {
		d.Error = "The two new passwords do not match."
		h.render(w, http.StatusBadRequest, "password.html", d)
		return
	}
	if err := SetPassword(r.Context(), h.svc.DataDir, h.svc.Store, next); err != nil {
		h.logf("admin: change password: %v", err)
		d.Error = "Could not save the new password."
		h.render(w, http.StatusInternalServerError, "password.html", d)
		return
	}
	clearSessionCookie(w, h.secureCookies(r))
	http.Redirect(w, r, "/admin/sign-in", http.StatusSeeOther)
}

type dashboardData struct {
	shellData
	SetupDone      bool
	PublicURL      string
	BaseURLWarning string
	MailOff        bool // bookings are taken but nobody is emailed
	MailWarning    string
	Checklist      []checkItem // empty once everything needed is done
	TodayCount     int
	UpcomingCount  int
	TypesCount     int
	CalendarState  string
	CalendarStatus string // "active", "attention", "paused" (neutral)
	MailState      string
	MailStatus     string // "active", "attention", "paused" (neutral)
}

// checkItem is one line of the checklist that follows first-run setup.
type checkItem struct {
	Done  bool
	Title string
	Why   string
	Href  string
	Link  string
}

// setupChecklist is what is left to do before strangers should book. It
// stays on the dashboard until all of it but the calendar, which a shop may
// do without, is done; just after setup it always shows.
func setupChecklist(cfg *config.Config, calendarOK, booked, justSetUp bool) []checkItem {
	items := []checkItem{
		{cfg.Mail != nil, "Turn on mail", "So you and your customers hear about each booking.", "/admin/mail", "Set up mail"},
		{calendarOK, "Connect a calendar (optional)", "So nobody can book a time you are already busy.", "/admin/calendars", "Connect a calendar"},
		{!isLoopbackBaseURL(cfg.Server.BaseURL), "Set your public address", "So links in mail open on your customers' phones.", "/admin/business#base_url", "Set the address"},
		{booked, "Make a test booking", "Book yourself once, then cancel it, to see what customers see.", cfg.Server.BaseURL, "Open your booking page"},
	}
	if justSetUp || !items[0].Done || !items[2].Done || !items[3].Done {
		return items
	}
	return nil
}

func hostWithoutPort(hostport string) string {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return hostport
	}
	return h
}

func isLoopbackBaseURL(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	return config.IsLoopbackHost(u.Hostname())
}

func (h *Handler) handleDashboard(w http.ResponseWriter, r *http.Request) {
	d := dashboardData{
		shellData:      h.newShell(r, "Dashboard", "dashboard"),
		SetupDone:      r.URL.Query().Get("setup") == "done",
		CalendarStatus: "paused",
		MailStatus:     "paused",
	}
	cfg, types, err := config.Load(h.svc.DataDir)
	if err != nil {
		d.Error = "Could not load configuration: " + err.Error()
		h.render(w, http.StatusOK, "dashboard.html", d)
		return
	}
	d.PublicURL = cfg.Server.BaseURL
	reqHost := hostWithoutPort(r.Host)
	if reqHost != "" && !config.IsLoopbackHost(reqHost) && isLoopbackBaseURL(cfg.Server.BaseURL) {
		d.BaseURLWarning = fmt.Sprintf("Your public booking link is still set to %s, while you opened this page at %s. Set the public address in Settings so booking links, emails and Google sign-in use the right URL.", cfg.Server.BaseURL, r.Host)
	}
	d.TypesCount = len(types)

	now := h.now()
	if sheet, err := h.svc.Day(r.Context(), "", now); err == nil {
		d.TodayCount = len(sheet.Jobs)
	}
	if list, err := h.svc.List(r.Context(), booking.Filter{EndAfter: now}); err == nil {
		d.UpcomingCount = len(list)
	}

	booked := false
	if all, err := h.svc.List(r.Context(), booking.Filter{IncludeCancelled: true}); err == nil {
		booked = len(all) > 0
	}

	sources := cfg.Calendar.Sources()
	if len(sources) == 0 {
		d.CalendarState = "Not connected"
		d.CalendarStatus = "paused"
	} else if states, err := calendar.States(r.Context(), cfg, h.svc.Store); err == nil {
		bad := 0
		for _, st := range states {
			if st.Status != calendar.StatusOK {
				bad++
			}
		}
		if bad == 0 {
			d.CalendarState = fmt.Sprintf("%d connected, all synced", len(states))
			d.CalendarStatus = "active"
		} else {
			d.CalendarState = fmt.Sprintf("%d of %d need attention", bad, len(states))
			d.CalendarStatus = "attention"
		}
	}

	if cfg.Mail == nil {
		d.MailOff = true
		d.MailState = "Not configured"
		d.MailStatus = "paused"
	} else if failed, err := h.svc.Store.FailedMailCount(r.Context()); err == nil && failed > 0 {
		d.MailState = fmt.Sprintf("%d delivery failure(s)", failed)
		d.MailStatus = "attention"
		d.MailWarning = fmt.Sprintf("%d booking email(s) failed to deliver. Check SMTP settings and Bookings for details.", failed)
	} else {
		d.MailState = "Configured (" + cfg.Mail.Host + ")"
		d.MailStatus = "active"
	}
	d.Checklist = setupChecklist(cfg, d.CalendarStatus == "active", booked, d.SetupDone)
	h.render(w, http.StatusOK, "dashboard.html", d)
}
