package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

type bookingPageData struct {
	Title         string
	BusinessName  string
	Token         string
	Booking       booking.Booking
	EventName     string
	LengthLabel   string
	IsWindow      bool
	IsConfirmed   bool
	DateLabel     string
	TimeLabel     string
	Promise       string
	TimeZone      string
	CanCancel     bool
	CanReschedule bool
	CanRebook     bool
	ShowCancel    bool
	ShowResched   bool
	Picker        pickerView
	BannerError   string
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
		s.renderError(w, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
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
		s.renderError(w, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}
	_, err = s.svc.Cancel(r.Context(), booking.ByToken(b.CancelToken), s.now())
	if err != nil && !errors.Is(err, booking.ErrAlreadyCancelled) {
		if errors.Is(err, booking.ErrBookingEnded) {
			s.renderBookingPage(w, r, http.StatusBadRequest, token, b, "", "", "", "", "", "This booking has already ended and can no longer be cancelled.")
			return
		}
		s.logf("web: cancel booking %d: %v", b.ID, err)
		s.renderError(w, http.StatusInternalServerError, "", "Something went wrong", "We could not cancel your booking. Please try again.")
		return
	}
	http.Redirect(w, r, "/b/"+token, http.StatusSeeOther)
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
		s.renderError(w, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}

	reqTZ := strings.TrimSpace(r.FormValue("tz"))
	dayParam := strings.TrimSpace(r.FormValue("day"))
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

	_, err = s.svc.RescheduleWithLimit(r.Context(), booking.ByToken(b.RescheduleToken), newStart.UTC(), s.now(), maxReschedules)
	if err != nil {
		if s.paused(w, "", "reschedule booking", err) {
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
			s.renderBookingPage(w, r, http.StatusBadRequest, token, b, "reschedule", reqTZ, dayParam, "", startRaw, ve.Error())
			return
		}
		s.logf("web: reschedule booking %d: %v", b.ID, err)
		s.renderError(w, http.StatusInternalServerError, "", "Something went wrong", "We could not move your booking. Please try again.")
		return
	}
	http.Redirect(w, r, "/b/"+token, http.StatusSeeOther)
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
	timeFormat := config.TimeFormat12h
	eventName := b.EventType
	lengthLabel := ""
	var et *config.EventType

	if cfg, loaded, err := config.LoadType(s.svc.DataDir, b.EventType); err == nil {
		bizName = cfg.Business.Name
		timeFormat = cfg.Business.TimeFormat
		et = loaded
		eventName = loaded.Name
		lengthLabel = formatDuration(loaded.Length)
	} else if cfg, _, err := config.Load(s.svc.DataDir); err == nil {
		bizName = cfg.Business.Name
		timeFormat = cfg.Business.TimeFormat
	}

	tz, loc := resolveZone(b.TimeZone, "UTC")
	st := b.Start.In(loc)
	en := b.End.In(loc)
	timeLabel := formatClock(st, timeFormat)
	if b.Kind == "window" {
		timeLabel = formatWindow(st, en, timeFormat)
	}

	now := s.now()
	isConfirmed := b.Status == booking.StatusConfirmed
	isEnded := !b.End.After(now)
	canCancel := isConfirmed && !isEnded
	canReschedule := isConfirmed && !isEnded && et != nil && et.Enabled
	showCancel := canCancel && action == "cancel"
	showResched := canReschedule && action == "reschedule"

	var pv pickerView
	if showResched {
		pickTZ, pickLoc := resolveZone(reqTZ, tz)
		to := now.Add(time.Duration(et.HowFarAhead+2) * 24 * time.Hour)
		open, err := s.svc.OpenForMove(r.Context(), b, now, to, now)
		if s.paused(w, bizName, "open slots for reschedule "+et.Slug, err) {
			return
		}
		if err != nil {
			s.logf("web: open slots for reschedule %q: %v", et.Slug, err)
			s.renderError(w, http.StatusInternalServerError, bizName, "Something went wrong", "Please try again in a moment.")
			return
		}
		pv = buildPicker(et, open, pickerParams{
			BasePath:      "/b/" + token,
			ActionParam:   "reschedule",
			DayParam:      dayParam,
			MonthParam:    monthParam,
			SelectedStart: selectedStart,
			Zone:          pickTZ,
			Loc:           pickLoc,
			TimeFormat:    timeFormat,
			Now:           now,
		})
	}

	title := "You are booked"
	if !isConfirmed {
		title = "Booking cancelled"
	} else if showResched {
		title = "Reschedule booking"
	}
	if bizName != "" {
		title += " — " + bizName
	}

	s.render(w, status, "booking.html", bookingPageData{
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
		Promise:       promiseSentence(b.Kind, st, en, timeFormat),
		TimeZone:      tz,
		CanCancel:     canCancel,
		CanReschedule: canReschedule,
		CanRebook:     et != nil && et.Enabled,
		ShowCancel:    showCancel,
		ShowResched:   showResched,
		Picker:        pv,
		BannerError:   bannerErr,
	})
}
