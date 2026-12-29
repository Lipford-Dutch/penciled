package admin

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// closeDayView is the "Close this day" card on the schedule.
type closeDayView struct {
	Date, Label  string
	Closed       bool // the date already has a closed override
	Confirm      bool // ?action=close: the confirm step
	Appointments []closeDayAppointment
	Unknown      bool // the appointments could not be read, so the card says so
	CSRFToken    string
}

type closeDayAppointment struct {
	ID                  int64
	When, Name, Service string
}

// closeDay builds the card for the schedule of sheet's date. On the confirm
// step it lists every confirmed appointment on that date, whatever crew.
func (h *Handler) closeDay(r *http.Request, cfg *config.Config, sheet booking.DaySheet, crewFilter, csrf string) closeDayView {
	date := sheet.Date.Format("2006-01-02")
	v := closeDayView{Date: date, Label: sheet.Date.Format("Monday, January 2"), CSRFToken: csrf}
	v.Closed = slices.ContainsFunc(cfg.Overrides, func(o config.DateOverride) bool { return o.Date == date && o.Closed })
	v.Confirm = !v.Closed && r.URL.Query().Get("action") == "close"
	if !v.Confirm {
		return v
	}
	jobs := sheet.Jobs
	if crewFilter != "" {
		all, err := h.svc.DayForCrew(r.Context(), date, "", h.now())
		if err != nil {
			h.logf("admin: close day: %v", err)
			v.Unknown = true
			return v
		}
		jobs = all.Jobs
	}
	for _, j := range jobs {
		v.Appointments = append(v.Appointments, closeDayAppointment{
			ID:      j.ID,
			When:    config.FormatClock(j.Start.In(sheet.Location), cfg.Business.TimeFormat),
			Name:    j.Name,
			Service: scheduleServiceName(j),
		})
	}
	return v
}

// handleDayClosePost adds a closed date override for the posted date, or
// turns that date's custom hours into closed. Appointments already on the
// date are kept.
func (h *Handler) handleDayClosePost(w http.ResponseWriter, r *http.Request) {
	date := r.PostFormValue("date")
	if _, err := time.Parse("2006-01-02", date); err != nil {
		h.renderAuthError(w, http.StatusBadRequest, "That date is not valid", "Use a date like 2027-03-12.")
		return
	}
	dir := h.svc.DataDir
	hash, err := config.ConfigHash(dir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not read settings", err.Error())
		return
	}
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load settings", err.Error())
		return
	}
	if i := slices.IndexFunc(cfg.Overrides, func(o config.DateOverride) bool { return o.Date == date }); i >= 0 {
		cfg.Overrides[i].Closed = true
		cfg.Overrides[i].Hours = nil
	} else {
		cfg.Overrides = append(cfg.Overrides, config.DateOverride{Date: date, Closed: true})
	}
	if _, err := config.SaveConfig(dir, cfg, hash); err != nil {
		if errors.Is(err, config.ErrStale) {
			h.renderAuthError(w, http.StatusConflict, "Settings changed", "Reload the schedule and try again.")
			return
		}
		h.renderAuthError(w, http.StatusBadRequest, "Could not close this day", err.Error())
		return
	}
	http.Redirect(w, r, "/admin/day?"+url.Values{"date": {date}, "flash": {"day_closed"}}.Encode(), http.StatusSeeOther)
}
