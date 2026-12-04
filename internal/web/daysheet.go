package web

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

type daySheetData struct {
	Title        string
	BusinessName string
	DateLabel    string // "Friday, March 12, 2027"
	Summary      string // "3 jobs · 8:00 to 15:00"
	TimeZone     string
	PrevHref     string
	TodayHref    string
	NextHref     string
	Items        []dayItem
}

// dayItem is one job, or the travel line before it.
type dayItem struct {
	IsTravel   bool
	TravelText string // "90 min · zone table"
	When       string // "8:00 to 10:00" or "16:00"
	Name       string
	EventName  string
	Email      string
	Address    string
	Note       string
}

// handleDaySheet serves the owner's day sheet at /day/<secret>. A missing,
// short or wrong secret answers exactly like an unknown page.
func (s *Server) handleDaySheet(w http.ResponseWriter, r *http.Request) {
	secret := r.PathValue("secret")
	if !s.daySecretOK(secret) {
		s.handleNotFound(w, r)
		return
	}
	s.renderDaySheet(w, r, "/day/"+secret)
}

// daySecretOK compares given with the configured secret in constant time.
func (s *Server) daySecretOK(given string) bool {
	cfg, err := config.LoadConfig(s.svc.DataDir)
	if err != nil {
		return false
	}
	want, err := cfg.Server.DaySheetSecret(s.svc.DataDir)
	if err != nil {
		if !errors.Is(err, config.ErrNoDaySheet) {
			s.logf("web: day sheet: %v", err)
		}
		return false
	}
	return subtle.ConstantTimeCompare([]byte(given), []byte(want)) == 1
}

// renderDaySheet renders the day sheet for ?date= (default today). It does
// not know how the owner was recognised; base is the page's own path.
func (s *Server) renderDaySheet(w http.ResponseWriter, r *http.Request, base string) {
	cfg, err := config.LoadConfig(s.svc.DataDir)
	if err != nil {
		s.logf("web: day sheet: %v", err)
		s.renderError(w, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}
	sheet, err := s.svc.Day(r.Context(), r.URL.Query().Get("date"), s.now())
	var ve *booking.ValidationError
	if errors.As(err, &ve) {
		s.renderError(w, http.StatusBadRequest, cfg.Business.Name, "That date is not valid", "Use a date like 2027-03-12.")
		return
	}
	if err != nil {
		s.logf("web: day sheet: %v", err)
		s.renderError(w, http.StatusInternalServerError, cfg.Business.Name, "Something went wrong", "Please try again in a moment.")
		return
	}
	link := func(d time.Time) string { return base + "?" + url.Values{"date": {d.Format("2006-01-02")}}.Encode() }
	data := daySheetData{
		Title:        "Day sheet " + sheet.Date.Format("2006-01-02") + " — " + cfg.Business.Name,
		BusinessName: cfg.Business.Name,
		DateLabel:    formatDateLong(sheet.Date),
		Summary:      daySummary(sheet, cfg.Business.TimeFormat),
		TimeZone:     sheet.Location.String(),
		PrevHref:     link(sheet.Date.AddDate(0, 0, -1)),
		TodayHref:    base,
		NextHref:     link(sheet.Date.AddDate(0, 0, 1)),
	}
	for _, j := range sheet.Jobs {
		if j.TravelSource != booking.TravelNone {
			data.Items = append(data.Items, dayItem{IsTravel: true, TravelText: travelText(j)})
		}
		st, en := j.Start.In(sheet.Location), j.End.In(sheet.Location)
		when := formatClock(st, cfg.Business.TimeFormat) + " to " + formatClock(en, cfg.Business.TimeFormat)
		if j.Kind != "window" {
			when = formatClock(st, cfg.Business.TimeFormat)
		}
		data.Items = append(data.Items, dayItem{When: when, Name: j.Name, EventName: j.EventName,
			Email: j.Email, Address: j.Address(), Note: j.Note})
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, http.StatusOK, "day.html", data)
}

// travelText says how much travel was allowed before a job and where it
// came from ("90 min · zone table").
func travelText(j booking.DayJob) string {
	src := "flat buffer"
	if j.TravelSource == booking.TravelTable {
		src = "zone table"
	}
	return fmt.Sprintf("%d min · %s", int(j.Travel/time.Minute), src)
}

// daySummary is "3 jobs · 8:00 to 15:00", from the first start to the last end.
func daySummary(sheet booking.DaySheet, timeFormat string) string {
	n := len(sheet.Jobs)
	switch n {
	case 0:
		return "No jobs"
	case 1:
		return "1 job · " + span(sheet, timeFormat)
	}
	return fmt.Sprintf("%d jobs · %s", n, span(sheet, timeFormat))
}

func span(sheet booking.DaySheet, timeFormat string) string {
	first, last := sheet.Jobs[0].Start, sheet.Jobs[0].End
	for _, j := range sheet.Jobs {
		if j.End.After(last) {
			last = j.End
		}
	}
	return formatClock(first.In(sheet.Location), timeFormat) + " to " + formatClock(last.In(sheet.Location), timeFormat)
}
