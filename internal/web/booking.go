package web

import (
	"errors"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type bookingPageData struct {
	chrome
	Title         string
	BusinessName  string
	Token         string
	Booking       booking.Booking
	EventName     string
	LengthLabel   string
	IsWindow      bool
	IsConfirmed   bool
	IsPast        bool // confirmed and over: shown, never changed
	Emailed       bool // the visitor's mail has gone out or is about to
	ShowZone      bool // offer the time zone switcher (meetings only)
	DetectZone    bool // include tz.js on reschedule GET when no ?tz= was given
	DateLabel     string
	TimeLabel     string
	Promise       string
	TimeZone      string
	TimeZoneLabel string
	CanCancel     bool
	CanReschedule bool
	CanRebook     bool
	ShowCancel    bool
	ShowResched   bool
	Picker        pickerView
	BannerError   string
	Carry         []hiddenField // the embed flag, kept by GET forms

	// Inside the event type's cancel_cutoff the visitor can no longer
	// change the booking online and is told how to reach the owner. The same
	// when the cutoff cannot be read (CutoffUnknown).
	Locked, CutoffUnknown bool
	CanDownload           bool // the .ics needs config.toml

	CutoffNote string // the rule, shown while changes are still open
	Phone      string
	PhoneURI   template.URL
	Email      string

	Meeting           *meetingBlock     // how they meet, after booking; nil when the booking has no method
	MeetingFields     meetingFieldsData // the meeting choice on the reschedule form
	OwnerCancelReason string            // shown on a cancelled booking only when the owner cancelled and wrote it
}

// meetingFieldsData is what the "meeting-fields" template reads.
type meetingFieldsData struct {
	Meeting      meetingForm
	FieldErrors  map[string]string
	NeedsAddress bool
	Form         formValues
}

func (s *Server) handleBookingGet(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	b, err := s.svc.Get(r.Context(), booking.ByToken(token))
	if err != nil {
		if errors.Is(err, booking.ErrNotFound) {
			s.handleNotFound(w, r)
			return
		}
		s.logf("web: get booking: %v", err)
		s.renderError(w, r, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}
	q := r.URL.Query()
	s.renderBookingPage(w, r, http.StatusOK, token, b, q.Get("action"), q.Get("tz"), q.Get("day"), q.Get("month"), "", "")
}

// A booking has two secret links, one mailed as "cancel" and one as
// "reschedule", and both open the same page, which offers both actions. So
// over HTTP either token may do either: the handlers find the booking by
// whichever token was given and then act with the token the service asks
// for. Holding one link is holding the booking.
func (s *Server) handleBookingCancel(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if !s.parseBody(w, r, "") {
		return
	}
	b, err := s.svc.Get(r.Context(), booking.ByToken(token))
	if err != nil {
		if errors.Is(err, booking.ErrNotFound) {
			s.handleNotFound(w, r)
			return
		}
		s.logf("web: get booking for cancel: %v", err)
		s.renderError(w, r, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}
	if status, msg := s.changeRefused(b, "cancel", s.now()); msg != "" {
		s.renderBookingPage(w, r, status, token, b, "", "", "", "", "", msg)
		return
	}
	reason := r.FormValue("reason")
	_, err = s.svc.CancelWithReason(r.Context(), booking.ByToken(b.CancelToken), reason, s.now())
	if err != nil && !errors.Is(err, booking.ErrAlreadyCancelled) {
		if errors.Is(err, booking.ErrBookingEnded) {
			s.renderBookingPage(w, r, http.StatusBadRequest, token, b, "", "", "", "", "", "This booking has already ended and can no longer be cancelled.")
			return
		}
		var ve *booking.ValidationError
		if errors.As(err, &ve) {
			s.renderBookingPage(w, r, http.StatusBadRequest, token, b, "cancel", "", "", "", "", "Reason must be at most 500 characters.")
			return
		}
		s.logf("web: cancel booking %d: %v", b.ID, err)
		s.renderError(w, r, http.StatusInternalServerError, "", "Something went wrong", "We could not cancel your booking. Please try again.")
		return
	}
	http.Redirect(w, r, withEmbed("/b/"+token, isEmbed(r)), http.StatusSeeOther)
}

func (s *Server) handleBookingReschedule(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if !s.parseBody(w, r, "") {
		return
	}
	b, err := s.svc.Get(r.Context(), booking.ByToken(token))
	if err != nil {
		if errors.Is(err, booking.ErrNotFound) {
			s.handleNotFound(w, r)
			return
		}
		s.logf("web: get booking for reschedule: %v", err)
		s.renderError(w, r, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}

	reqTZ := strings.TrimSpace(r.FormValue("tz"))
	dayParam := strings.TrimSpace(r.FormValue("day"))
	if status, msg := s.changeRefused(b, "reschedule", s.now()); msg != "" {
		s.renderBookingPage(w, r, status, token, b, "", reqTZ, dayParam, "", "", msg)
		return
	}
	startRaw := strings.TrimSpace(r.FormValue("start"))
	if startRaw == "" {
		s.renderBookingPage(w, r, http.StatusBadRequest, token, b, "reschedule", reqTZ, dayParam, "", "", "Pick a new time before confirming.")
		return
	}
	newStart, err := time.Parse(time.RFC3339, startRaw)
	if err != nil {
		s.renderBookingPage(w, r, http.StatusBadRequest, token, b, "reschedule", reqTZ, dayParam, "", startRaw, "Pick a valid time from the list.")
		return
	}

	maxReschedules := config.DefaultMaxReschedulesPerBooking
	if cfg, cerr := config.LoadConfig(s.svc.DataDir); cerr == nil {
		maxReschedules = cfg.Server.MaxReschedulesPerBooking
	}

	_, err = s.svc.RescheduleMeeting(r.Context(), booking.ByToken(b.RescheduleToken), newStart.UTC(), s.now(), maxReschedules, rescheduleChoice(r))
	if err != nil {
		if s.paused(w, r, "", "reschedule booking", err) {
			return
		}
		if errors.Is(err, booking.ErrBookingEnded) {
			s.renderBookingPage(w, r, http.StatusBadRequest, token, b, "", reqTZ, dayParam, "", "", "This booking has already ended and can no longer be rescheduled.")
			return
		}
		if errors.Is(err, booking.ErrTooManyReschedules) {
			s.renderBookingPage(w, r, http.StatusTooManyRequests, token, b, "", reqTZ, dayParam, "", "", "This booking has reached the maximum number of reschedules.")
			return
		}
		if errors.Is(err, booking.ErrSlotTaken) {
			s.renderBookingPage(w, r, http.StatusConflict, token, b, "reschedule", reqTZ, dayParam, "", startRaw, takenMessage(b.Kind))
			return
		}
		var ve *booking.ValidationError
		if errors.As(err, &ve) {
			msg := "Could not reschedule this booking. Please pick another time."
			if ve.Field == "booking" && ve.Msg == "is cancelled" {
				msg = "This booking has already been cancelled."
			} else if ve.Field == "phone" {
				msg = "Enter the phone number we should call, like 555 123 4567."
			} else if ve.Field == "meeting" {
				msg = "Choose how you would like to meet."
			} else if ve.Msg != "" {
				msg = strings.ToUpper(ve.Msg[:1]) + ve.Msg[1:] + "."
			}
			s.renderBookingPage(w, r, http.StatusBadRequest, token, b, "reschedule", reqTZ, dayParam, "", startRaw, msg)
			return
		}
		s.logf("web: reschedule booking %d: %v", b.ID, err)
		s.renderError(w, r, http.StatusInternalServerError, "", "Something went wrong", "We could not move your booking. Please try again.")
		return
	}
	http.Redirect(w, r, withEmbed("/b/"+token, isEmbed(r)), http.StatusSeeOther)
}

// emailed reports whether the visitor's mail about b has gone out, or is
// queued with mail still on. The page says so only then.
func (s *Server) emailed(r *http.Request, b booking.Booking) bool {
	st, err := s.svc.Store.VisitorMail(r.Context(), b.ID)
	if err != nil {
		s.logf("web: mail state of booking %d: %v", b.ID, err)
		return false
	}
	if st == store.MailStatusPending {
		cfg, err := config.LoadConfig(s.svc.DataDir)
		return err == nil && cfg.Mail != nil
	}
	return st == store.MailStatusSent
}

// handleBookingICS serves a confirmed booking as a file to save to a
// calendar. It has the UID of the mailed invite, so a calendar that gets
// both keeps one event.
func (s *Server) handleBookingICS(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	b, err := s.svc.Get(r.Context(), booking.ByToken(token))
	if errors.Is(err, booking.ErrNotFound) || (err == nil && b.Status != booking.StatusConfirmed) {
		s.handleNotFound(w, r)
		return
	}
	var cfg *config.Config
	if err == nil {
		cfg, err = config.LoadConfig(s.svc.DataDir)
	}
	if err != nil {
		s.logf("web: booking calendar file: %v", err)
		s.renderError(w, r, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}
	name, zone := b.EventType, b.TimeZone
	if _, et, err := config.LoadType(s.svc.DataDir, b.EventType); err == nil {
		name = et.Name
		if et.NeedsAddress {
			zone = et.TimeZone
		}
	}
	_, loc := resolveZone(zone, cfg.Business.TimeZone)
	desc := promiseSentence(b.Kind, b.Start.In(loc), b.End.In(loc), cfg.Business.TimeFormat) + "\n" +
		booking.ViewMeeting(b, cfg.Business.Name).Text() +
		"Change or cancel: " + cfg.Server.BaseURL + "/b/" + token
	body, err := mail.BuildICS(mail.ICSParams{
		Booking: b, EventName: name, BusinessName: cfg.Business.Name, BaseURL: cfg.Server.BaseURL,
		Sequence: b.RescheduleCount, Now: b.UpdatedAt, Description: desc, Download: true,
	})
	if err != nil {
		s.logf("web: booking %d calendar file: %v", b.ID, err)
		s.renderError(w, r, http.StatusInternalServerError, cfg.Business.Name, "Something went wrong", "Please try again in a moment.")
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="booking.ics"`)
	_, _ = w.Write(body)
}

func (s *Server) renderBookingPage(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	token string,
	b booking.Booking,
	action, reqTZ, dayParam, monthParam, selectedStart, bannerErr string,
) {
	bizName := ""
	var bizCfg *config.Config
	timeFormat := config.TimeFormat12h
	eventName := b.EventType
	lengthLabel := ""
	var et *config.EventType

	if cfg, loaded, err := config.LoadType(s.svc.DataDir, b.EventType); err == nil {
		bizCfg = cfg
		bizName = cfg.Business.Name
		timeFormat = cfg.Business.TimeFormat
		et = loaded
		eventName = loaded.Name
		lengthLabel = formatDuration(loaded.Length)
	} else if cfg, err := config.LoadConfig(s.svc.DataDir); err == nil {
		bizCfg = cfg
		bizName = cfg.Business.Name
		timeFormat = cfg.Business.TimeFormat
	}

	tzName, loc := resolveZone(b.TimeZone, "UTC")
	if et != nil && et.NeedsAddress {
		tzName, loc = pickerZone(et, "")
	}
	st := b.Start.In(loc)
	en := b.End.In(loc)
	timeLabel := config.FormatClock(st, timeFormat)
	if b.Kind == "window" {
		timeLabel = formatWindow(st, en, timeFormat)
	}

	now := s.now()
	isConfirmed := b.Status == booking.StatusConfirmed
	isEnded := isOver(b, now)
	locked, cutoffUnknown := false, false
	if isConfirmed && !isEnded {
		var cutoffErr error
		locked, cutoffErr = s.lockedByCutoff(b, now)
		cutoffUnknown = cutoffErr != nil
	}
	canCancel := isConfirmed && !isEnded && !locked
	canReschedule := isConfirmed && !isEnded && !locked && et != nil && et.Enabled && !et.Archived
	showCancel := canCancel && action == "cancel"
	showResched := canReschedule && action == "reschedule"

	var pv pickerView
	if showResched {
		pickTZ, pickLoc := tzName, loc
		if !et.NeedsAddress {
			pickTZ, pickLoc = resolveZone(reqTZ, tzName)
		}
		to := now.Add(time.Duration(et.HowFarAhead+2) * 24 * time.Hour)
		open, err := s.svc.OpenForMove(r.Context(), b, now, to, now)
		if s.paused(w, r, bizName, "open slots for reschedule "+et.Slug, err) {
			return
		}
		if err != nil {
			s.logf("web: open slots for reschedule %q: %v", et.Slug, err)
			s.renderError(w, r, http.StatusInternalServerError, bizName, "Something went wrong", "Please try again in a moment.")
			return
		}
		pv = buildPicker(et, open, pickerParams{
			BasePath:      "/b/" + token,
			ActionParam:   "reschedule",
			DayParam:      dayParam,
			MonthParam:    monthParam,
			SelectedStart: selectedStart,
			Extra:         prefill{}.carry(isEmbed(r), false),
			Zone:          pickTZ,
			Loc:           pickLoc,
			TimeFormat:    timeFormat,
			Now:           now,
		})
	}

	title := "You are booked"
	if !isConfirmed {
		title = "Booking cancelled"
	} else if isEnded {
		title = "Past booking"
	} else if showResched {
		title = "Reschedule booking"
	}
	if bannerErr != "" {
		title = "Error: " + title
	}
	if bizName != "" {
		title += " — " + bizName
	}

	promise := promiseSentence(b.Kind, st, en, timeFormat)
	if isEnded {
		promise = pastSentence(b.Kind, st, en, timeFormat)
	}
	data := bookingPageData{
		Title:         title,
		BusinessName:  bizName,
		Token:         token,
		Booking:       b,
		EventName:     eventName,
		LengthLabel:   lengthLabel,
		IsWindow:      b.Kind == "window",
		IsConfirmed:   isConfirmed,
		DateLabel:     formatDateLong(st),
		TimeLabel:     timeLabel,
		IsPast:        isConfirmed && isEnded,
		Emailed:       s.emailed(r, b),
		ShowZone:      et == nil || !et.NeedsAddress,
		DetectZone:    showResched && (et == nil || !et.NeedsAddress) && reqTZ == "" && r.Method == http.MethodGet,
		Promise:       promise,
		TimeZone:      tzName,
		TimeZoneLabel: tz.Label(tzName),
		CanCancel:     canCancel,
		CanReschedule: canReschedule,
		CanRebook:     et != nil && et.Enabled && !et.Archived,
		ShowCancel:    showCancel,
		ShowResched:   showResched,
		Picker:        pv,
		BannerError:   bannerErr,
		Carry:         hiddenFields(prefill{}.carry(isEmbed(r), false)),
		Locked:        locked,
		CutoffUnknown: cutoffUnknown,
		CanDownload:   bizCfg != nil,
	}
	if canCancel || canReschedule {
		data.CutoffNote = cutoffNote(et)
	}
	if bizCfg != nil {
		data.Phone, data.Email = bizCfg.Business.Phone, bizCfg.Business.Email
		data.PhoneURI = template.URL(config.PhoneURI(bizCfg.Business.Phone)) // digits only
	}
	if !isConfirmed && b.ChangedBy == booking.ChangedByOwner {
		data.OwnerCancelReason = strings.TrimSpace(b.CancelReason)
	}
	data.Meeting = newMeetingBlock(b, bizName)
	if showResched && bizCfg != nil {
		data.MeetingFields = rescheduleMeetingFields(r, b, et.MeetingsFor(bizCfg.Business))
	}
	s.render(w, r, status, "booking.html", &data)
}

// isOver reports whether b is finished: its end has passed, or the owner has
// marked it done. The service refuses a visitor's change to either.
func isOver(b booking.Booking, now time.Time) bool {
	return !b.End.After(now) || !b.CompletedAt.IsZero()
}

// lockedByCutoff reports whether the cutoff closes online changes to b at
// now. It reads the cutoff alone, so an error in some other setting does not
// matter here. A type that is gone has no cutoff. When the cutoff itself
// cannot be read it returns true and the reason.
func (s *Server) lockedByCutoff(b booking.Booking, now time.Time) (bool, error) {
	cutoff, err := config.LoadCancelCutoff(s.svc.DataDir, b.EventType)
	if err != nil && !errors.Is(err, config.ErrNotFound) {
		return true, err
	}
	return booking.InsideCutoff(cutoff, b.Start, now), nil
}

// changeRefused returns the status and banner for a visitor who may not do
// what ("cancel" or "reschedule") to b online at now, and "" when they may.
// Moving a booking also needs every setting its new time depends on.
func (s *Server) changeRefused(b booking.Booking, what string, now time.Time) (int, string) {
	if b.Status != booking.StatusConfirmed || isOver(b, now) {
		return 0, ""
	}
	locked, err := s.lockedByCutoff(b, now)
	if locked && err == nil {
		return http.StatusForbidden, lockedMessage(what)
	}
	if err == nil && what == "reschedule" {
		if _, _, terr := config.LoadType(s.svc.DataDir, b.EventType); !errors.Is(terr, config.ErrNotFound) {
			err = terr
		}
	}
	if err != nil {
		s.logf("web: %s booking %d refused, settings for %q did not load: %v", what, b.ID, b.EventType, err)
		return http.StatusServiceUnavailable, "We cannot " + what + " this booking online right now. Please contact us directly."
	}
	return 0, ""
}

// lockedMessage is the banner for a visitor who tried to change a booking
// inside its cutoff.
func lockedMessage(what string) string {
	return "It is too close to the start to " + what + " this booking online. Please contact us directly."
}
