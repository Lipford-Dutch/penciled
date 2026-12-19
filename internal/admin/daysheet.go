package admin

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

type daySheetData struct {
	shellData
	DateISO   string
	DateLabel string
	Summary   string
	TimeZone  string
	PrevHref  string
	TodayHref string
	NextHref  string
	Items     []dayItem
}

type dayItem struct {
	ID         int64
	IsTravel   bool
	TravelText string
	When       string
	Name       string
	EventName  string
	Email      string
	Phone      string
	PhoneURI   template.URL
	Address    string
	MapsURL    template.URL
	Note       string
	Answers    []booking.Answer
}

func (h *Handler) handleDaySheetGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	sheet, err := h.svc.Day(r.Context(), r.URL.Query().Get("date"), h.now())
	var ve *booking.ValidationError
	if errors.As(err, &ve) {
		h.renderAuthError(w, http.StatusBadRequest, "That date is not valid", "Use a date like 2027-03-12.")
		return
	}
	if err != nil {
		h.logf("admin: day sheet: %v", err)
		h.renderAuthError(w, http.StatusInternalServerError, "Something went wrong", "Please try again in a moment.")
		return
	}

	tf := cfg.Business.TimeFormat
	link := func(d time.Time) string {
		return "/admin/day?" + url.Values{"date": {d.Format("2006-01-02")}}.Encode()
	}
	d := daySheetData{
		shellData: h.newShell(r, "Day sheet "+sheet.Date.Format("2006-01-02"), "day"),
		DateISO:   sheet.Date.Format("2006-01-02"),
		DateLabel: sheet.Date.Format("Monday, January 2, 2006"),
		Summary:   daySummary(sheet, tf),
		TimeZone:  sheet.Location.String(),
		PrevHref:  link(sheet.Date.AddDate(0, 0, -1)),
		TodayHref: "/admin/day",
		NextHref:  link(sheet.Date.AddDate(0, 0, 1)),
	}
	for _, j := range sheet.Jobs {
		if j.TravelSource != booking.TravelNone {
			d.Items = append(d.Items, dayItem{IsTravel: true, TravelText: travelText(j)})
		}
		st, en := j.Start.In(sheet.Location), j.End.In(sheet.Location)
		when := config.FormatClock(st, tf) + " to " + config.FormatClock(en, tf)
		if j.Kind != "window" {
			when = config.FormatClock(st, tf)
		}
		d.Items = append(d.Items, dayItem{
			ID:        j.ID,
			When:      when,
			Name:      j.Name,
			EventName: j.EventName,
			Email:     j.Email,
			Phone:     j.Phone,
			PhoneURI:  telLink(j.Phone),
			Address:   j.Address(),
			MapsURL:   mapsLink(r, j.Address()),
			Note:      j.Note,
			Answers:   j.Answers,
		})
	}
	h.render(w, http.StatusOK, "day.html", d)
}

func travelText(j booking.DayJob) string {
	src := "flat buffer"
	if j.TravelSource == booking.TravelTable {
		src = "zone table"
	}
	return fmt.Sprintf("%d min · %s", int(j.Travel/time.Minute), src)
}

func daySummary(sheet booking.DaySheet, tf string) string {
	n := len(sheet.Jobs)
	switch n {
	case 0:
		return "No jobs"
	case 1:
		return "1 job · " + daySpan(sheet, tf)
	}
	return fmt.Sprintf("%d jobs · %s", n, daySpan(sheet, tf))
}

func daySpan(sheet booking.DaySheet, tf string) string {
	first, last := sheet.Jobs[0].Start, sheet.Jobs[0].End
	for _, j := range sheet.Jobs {
		if j.End.After(last) {
			last = j.End
		}
	}
	return config.FormatClock(first.In(sheet.Location), tf) + " to " + config.FormatClock(last.In(sheet.Location), tf)
}
