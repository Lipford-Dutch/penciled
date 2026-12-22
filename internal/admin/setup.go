package admin

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type setupData struct {
	Title        string
	CSRFToken    string
	NeedCode     bool
	SetupCode    string // filled in for the desktop app only (see prefillSetupCode)
	Error        string
	FieldErrors  map[string]string
	ErrorItems   []errorItem
	BusinessName string
	TimeZone     string
	GuessZone    bool // let setup.js pick the browser's zone (first visit only)
	Zones        []tz.Group
	Mode         string // "meetings", "visits", "both" or "" (not chosen yet)
	VideoURL     string // optional fixed video link for the first intro call
	Holidays     bool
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
		GuessZone:    true,
		Holidays:     true,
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
	d.Zones = tz.Groups(d.TimeZone)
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
		Mode:         strings.TrimSpace(r.FormValue("mode")),
		VideoURL:     strings.TrimSpace(r.FormValue("video_url")),
		Holidays:     r.FormValue("holidays") == config.HolidaysUS,
	}
	d.Zones = tz.Groups(d.TimeZone)

	fail := func(status int, msg string) {
		d.Error = msg
		h.render(w, status, "setup.html", d)
	}
	failField := func(status int, fieldID, label, msg string) {
		var sh shellData
		addFieldError(&sh, fieldID, label, msg)
		d.Error = sh.Error
		d.FieldErrors = sh.FieldErrors
		d.ErrorItems = sh.ErrorItems
		h.render(w, status, "setup.html", d)
	}
	failConfig := func(status int, err error) {
		var sh shellData
		h.setConfigError(&sh, err)
		d.Error = sh.Error
		d.FieldErrors = sh.FieldErrors
		d.ErrorItems = sh.ErrorItems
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
			failField(http.StatusForbidden, "setup_code", "Setup code", "does not match. It is in the log penciled wrote when it started, on the line that mentions /admin/setup.")
			return
		}
	}
	refund()

	pw := r.FormValue("password")
	pwConfirm := r.FormValue("password_confirm")
	if err := ValidatePassword(pw); err != nil {
		failField(http.StatusBadRequest, "password", "Password", err.Error()+".")
		return
	}
	if pw != pwConfirm {
		failField(http.StatusBadRequest, "password_confirm", "Confirm password", "the two passwords do not match.")
		return
	}
	mode := d.Mode
	if mode == "" {
		mode = config.ModeBoth
	}
	if mode != config.ModeMeetings && mode != config.ModeVisits && mode != config.ModeBoth {
		failField(http.StatusBadRequest, "mode", "", "Choose how you meet customers.")
		return
	}
	if d.VideoURL != "" && !config.ValidVideoURL(d.VideoURL) {
		failField(http.StatusBadRequest, "video_url", "Video link", "enter a link starting with https://, or leave it empty.")
		return
	}

	// Build and validate the settings and first service BEFORE writing anything.
	// Refuse to silently overwrite existing settings that cannot be read.
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		if _, statErr := os.Stat(filepath.Join(h.svc.DataDir, "config.toml")); statErr == nil || !errors.Is(statErr, os.ErrNotExist) {
			h.logf("admin: setup: existing config.toml: %v", err)
			fail(http.StatusInternalServerError, "penciled's existing settings could not be read. Fix or remove them (see the server log), then finish setup.")
			return
		}
		cfg = &config.Config{}
	}
	cfg.Business.Name = d.BusinessName
	cfg.Business.TimeZone = d.TimeZone
	cfg.Business.Mode = mode
	cfg.Business.Holidays = ""
	if d.Holidays {
		cfg.Business.Holidays = config.HolidaysUS
	}
	if cfg.Business.TimeFormat == "" {
		cfg.Business.TimeFormat = config.TimeFormat12h
	}
	if err := config.ValidateConfig(h.svc.DataDir, cfg); err != nil {
		failConfig(http.StatusBadRequest, err)
		return
	}
	first := firstService(mode, d.VideoURL)
	if _, err := os.Stat(filepath.Join(h.svc.DataDir, "types", first.Slug+".toml")); err == nil {
		first = nil // the data folder already has it; keep the owner's copy
	} else if err := config.ValidateEventType(cfg, first); err != nil {
		failConfig(http.StatusBadRequest, err)
		return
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
		failConfig(http.StatusBadRequest, err)
		return
	}
	if first != nil {
		if _, err := config.SaveEventType(h.svc.DataDir, first, ""); err != nil {
			_ = os.Remove(PasswordFilePath(h.svc.DataDir))
			failConfig(http.StatusBadRequest, err)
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

// firstService is the service setup creates for the chosen mode: a
// 30-minute intro call for meetings (and both), on videoURL when given and
// otherwise as "We call you", or an estimate visit in two-hour arrival
// windows at the customer's address.
func firstService(mode, videoURL string) *config.EventType {
	if mode == config.ModeVisits {
		hours := weekdayHours(8*60, 17*60)
		return &config.EventType{
			Slug: "estimate-visit", Name: "Estimate visit", Kind: "window",
			Length: time.Hour, MinimumNotice: 24 * time.Hour, HowFarAhead: 21,
			Enabled: true, NeedsAddress: true, TravelBuffer: 30 * time.Minute,
			Meetings: []config.Meeting{{Method: config.MethodAddress}},
			Hours:    hours,
			Windows: []config.Window{
				{Start: 8 * 60, End: 10 * 60, Capacity: 1},
				{Start: 10 * 60, End: 12 * 60, Capacity: 1},
				{Start: 13 * 60, End: 15 * 60, Capacity: 1},
				{Start: 15 * 60, End: 17 * 60, Capacity: 1},
			},
		}
	}
	meeting := config.Meeting{Method: config.MethodWeCall}
	if videoURL != "" {
		meeting = config.Meeting{Method: config.MethodVideo, URL: videoURL}
	}
	return &config.EventType{
		Slug: "intro-call", Name: "Intro call", Kind: "exact",
		Length: 30 * time.Minute, Step: 30 * time.Minute,
		MinimumNotice: 4 * time.Hour, HowFarAhead: 30, Enabled: true,
		Hours:    weekdayHours(9*60, 17*60),
		Meetings: []config.Meeting{meeting},
	}
}

// defaultWeekdayHours is Monday to Friday, 08:00 to 17:00.
func defaultWeekdayHours() [7][]config.TimeRange { return weekdayHours(8*60, 17*60) }

func weekdayHours(start, end config.TimeOfDay) [7][]config.TimeRange {
	var hrs [7][]config.TimeRange
	for _, wd := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday} {
		hrs[wd] = []config.TimeRange{{Start: start, End: end}}
	}
	return hrs
}
