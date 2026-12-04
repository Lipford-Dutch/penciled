package admin

import (
	"crypto/subtle"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

type signInData struct {
	Title     string
	CSRFToken string
	Next      string
	Error     string
}

func (h *Handler) handleSignInGet(w http.ResponseWriter, r *http.Request) {
	secure := h.secureCookies()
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
	secure := h.secureCookies()
	if err := r.ParseForm(); err != nil {
		h.renderAuthError(w, http.StatusBadRequest, "Invalid form submission", "Please reload the page and try again.")
		return
	}
	if !verifyPreCSRF(r, r.FormValue("csrf_token")) {
		h.renderAuthError(w, http.StatusForbidden, "Form token expired", "Please go back, reload the page and try again.")
		return
	}
	next := safeNextPath(r.FormValue("next"))
	tok, _ := ensurePreCSRF(w, r, secure)

	now := h.now()
	if allowed, retryAfter := h.limiter.Allow(r.RemoteAddr, now); !allowed {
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

	ok, err := CheckPassword(h.svc.DataDir, r.FormValue("password"))
	if err != nil {
		h.logf("admin: check password: %v", err)
	}
	if !ok {
		h.limiter.RecordFailure(r.RemoteAddr, now)
		h.render(w, http.StatusUnauthorized, "signin.html", signInData{
			Title:     "Sign in — penciled",
			CSRFToken: tok,
			Next:      next,
			Error:     "That password is not right. Try again.",
		})
		return
	}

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
	clearSessionCookie(w, h.secureCookies())
	http.Redirect(w, r, "/admin/sign-in", http.StatusSeeOther)
}

type setupData struct {
	Title        string
	CSRFToken    string
	NeedCode     bool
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
	secure := h.secureCookies()
	tok, err := ensurePreCSRF(w, r, secure)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Something went wrong", "Please try again.")
		return
	}
	d := setupData{
		Title:        "Set up penciled",
		CSRFToken:    tok,
		NeedCode:     h.setupCode() != "",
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
	d.Zones = web.ZoneOptions(d.TimeZone)
	h.render(w, http.StatusOK, "setup.html", d)
}

func (h *Handler) handleSetupPost(w http.ResponseWriter, r *http.Request) {
	secure := h.secureCookies()
	if err := r.ParseForm(); err != nil {
		h.renderAuthError(w, http.StatusBadRequest, "Invalid form submission", "Please reload the page and try again.")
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
		NeedCode:     h.setupCode() != "",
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

	if wantCode := h.setupCode(); wantCode != "" {
		gotCode := r.FormValue("setup_code")
		if subtle.ConstantTimeCompare([]byte(gotCode), []byte(wantCode)) != 1 {
			fail(http.StatusForbidden, "The setup code does not match.")
			return
		}
	}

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

	// Load existing config if present so we keep server/service_area settings, or start fresh.
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		cfg = &config.Config{}
	}
	cfg.Business.Name = d.BusinessName
	cfg.Business.TimeZone = d.TimeZone
	if cfg.Business.TimeFormat == "" {
		cfg.Business.TimeFormat = config.TimeFormat24h
	}
	if _, err := config.SaveConfig(h.svc.DataDir, cfg, ""); err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}

	// Create or update the first event type if a name was given.
	if d.TypeName != "" {
		dur, msg := config.ParseDurationMinutes(d.TypeLength, true)
		if msg != "" {
			fail(http.StatusBadRequest, "First event type length: "+msg)
			return
		}
		slug := config.Slugify(d.TypeName)
		if slug == "" || config.IsReservedSlug(slug) {
			slug = config.UniqueSlug(h.svc.DataDir, d.TypeName)
		}
		existingHash, _ := config.EventTypeHash(h.svc.DataDir, slug)
		et := &config.EventType{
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
		if et.Kind == "window" {
			et.Windows = []config.Window{
				{Start: 8 * 60, End: 10 * 60, Capacity: 2},
				{Start: 13 * 60, End: 15 * 60, Capacity: 2},
			}
			if et.NeedsAddress {
				et.TravelBuffer = 30 * time.Minute
			}
		} else {
			et.Step = dur
		}
		if _, err := config.SaveEventType(h.svc.DataDir, et, existingHash); err != nil {
			fail(http.StatusBadRequest, err.Error())
			return
		}
	}

	if err := SetPassword(r.Context(), h.svc.DataDir, h.svc.Store, pw); err != nil {
		h.logf("admin: set password during setup: %v", err)
		fail(http.StatusInternalServerError, "Could not save the owner password.")
		return
	}
	if _, err := h.createSession(r.Context(), w, h.secureCookies()); err != nil {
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
	clearSessionCookie(w, h.secureCookies())
	http.Redirect(w, r, "/admin/sign-in", http.StatusSeeOther)
}

type dashboardData struct {
	shellData
	SetupDone     bool
	PublicURL     string
	TodayCount    int
	UpcomingCount int
	TypesCount    int
	CalendarState string
	CalendarOK    bool
	MailState     string
	MailOK        bool
}

func (h *Handler) handleDashboard(w http.ResponseWriter, r *http.Request) {
	d := dashboardData{
		shellData: h.newShell(r, "Dashboard", "dashboard"),
		SetupDone: r.URL.Query().Get("setup") == "done",
	}
	cfg, types, err := config.Load(h.svc.DataDir)
	if err != nil {
		d.Error = "Could not load configuration: " + err.Error()
		h.render(w, http.StatusOK, "dashboard.html", d)
		return
	}
	d.PublicURL = cfg.Server.BaseURL
	d.TypesCount = len(types)

	now := h.now()
	if sheet, err := h.svc.Day(r.Context(), "", now); err == nil {
		d.TodayCount = len(sheet.Jobs)
	}
	if list, err := h.svc.List(r.Context(), booking.Filter{EndAfter: now}); err == nil {
		d.UpcomingCount = len(list)
	}

	sources := cfg.Calendar.Sources()
	if len(sources) == 0 {
		d.CalendarState = "Not connected"
		d.CalendarOK = true
	} else if states, err := calendar.States(r.Context(), cfg, h.svc.Store); err == nil {
		bad := 0
		for _, st := range states {
			if st.Status != calendar.StatusOK {
				bad++
			}
		}
		if bad == 0 {
			d.CalendarState = fmt.Sprintf("%d connected, all synced", len(states))
			d.CalendarOK = true
		} else {
			d.CalendarState = fmt.Sprintf("%d of %d need attention", bad, len(states))
		}
	}

	if cfg.Mail == nil {
		d.MailState = "Not configured"
		d.MailOK = true
	} else {
		d.MailState = "Configured (" + cfg.Mail.Host + ")"
		d.MailOK = true
	}
	h.render(w, http.StatusOK, "dashboard.html", d)
}
