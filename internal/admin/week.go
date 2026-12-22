package admin

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type weekViewData struct {
	shellData
	MondayISO    string
	RangeLabel   string
	Summary      string
	TimeZone     string
	PrevHref     string
	ThisWeekHref string
	NextHref     string
	DayHref      string
	MultiCrew    bool
	CrewFilter   string
	CrewLinks    []crewFilterLink
	Days         [7]weekDayCol
}

type weekDayCol struct {
	DateISO     string
	DayName     string
	DateShort   string
	DayHref     string
	IsToday     bool
	Closed      bool
	Holiday     bool
	ClosedLabel string
	Items       []weekItem
}

type weekItem struct {
	ID        int64
	When      string
	Name      string
	EventName string
	CrewName  string
	Meeting   string // how they meet ("Video call"); "" for a visit or none
	Href      string
}

func (h *Handler) handleWeekGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	visits := cfg.Business.ShowsVisits()
	multiCrew := visits && cfg.MultiCrew()
	crewFilter := strings.TrimSpace(r.URL.Query().Get("crew"))
	if !visits || (crewFilter != "" && cfg.CrewBySlug(crewFilter) == nil) {
		crewFilter = ""
	}

	sheet, err := h.svc.WeekForCrew(r.Context(), r.URL.Query().Get("date"), crewFilter, h.now())
	var ve *booking.ValidationError
	if errors.As(err, &ve) {
		h.renderAuthError(w, http.StatusBadRequest, "That date is not valid", "Use a date like 2027-03-12.")
		return
	}
	if err != nil {
		h.logf("admin: week view: %v", err)
		h.renderAuthError(w, http.StatusInternalServerError, "Something went wrong", "Please try again in a moment.")
		return
	}

	tf := cfg.Business.TimeFormat
	weekLink := func(d time.Time, crew string) string {
		v := url.Values{"date": {d.Format(time.DateOnly)}}
		if crew != "" {
			v.Set("crew", crew)
		}
		return "/admin/week?" + v.Encode()
	}
	dayLink := func(d time.Time, crew string) string {
		v := url.Values{"date": {d.Format(time.DateOnly)}}
		if crew != "" {
			v.Set("crew", crew)
		}
		return "/admin/day?" + v.Encode()
	}
	thisWeekHref := "/admin/week"
	if crewFilter != "" {
		thisWeekHref = "/admin/week?" + url.Values{"crew": {crewFilter}}.Encode()
	}

	todayISO := h.now().In(sheet.Location).Format(time.DateOnly)
	total := 0
	var cols [7]weekDayCol
	for i, wd := range sheet.Days {
		dateISO := wd.Date.Format(time.DateOnly)
		items := make([]weekItem, 0, len(wd.Jobs))
		for _, j := range wd.Jobs {
			st, en := j.Start.In(sheet.Location), j.End.In(sheet.Location)
			when := config.FormatClock(st, tf)
			if j.Kind == "window" {
				when = config.FormatClock(st, tf) + "–" + config.FormatClock(en, tf)
			}
			items = append(items, weekItem{
				ID:        j.ID,
				When:      when,
				Name:      j.Name,
				EventName: j.EventName,
				CrewName:  crewNameFor(cfg, j.CrewSlug),
				Meeting:   meetingLabel(j.Booking),
				Href:      fmt.Sprintf("/admin/bookings/%d", j.ID),
			})
		}
		total += len(items)
		cols[i] = weekDayCol{
			DateISO:     dateISO,
			DayName:     wd.Date.Format("Monday"),
			DateShort:   wd.Date.Format("Jan 2"),
			DayHref:     dayLink(wd.Date, crewFilter),
			IsToday:     dateISO == todayISO,
			Closed:      wd.Closed,
			Holiday:     wd.Holiday,
			ClosedLabel: formatClosedLabel(wd),
			Items:       items,
		}
	}

	d := weekViewData{
		shellData:    h.newShell(r, "Week of "+sheet.Monday.Format(time.DateOnly), "today"),
		MondayISO:    sheet.Monday.Format(time.DateOnly),
		RangeLabel:   weekRangeLabel(sheet.Monday, sheet.Sunday),
		Summary:      weekSummary(total),
		TimeZone:     tz.Label(sheet.Location.String()),
		PrevHref:     weekLink(sheet.Monday.AddDate(0, 0, -7), crewFilter),
		ThisWeekHref: thisWeekHref,
		NextHref:     weekLink(sheet.Monday.AddDate(0, 0, 7), crewFilter),
		DayHref:      dayLink(sheet.Monday, crewFilter),
		MultiCrew:    multiCrew,
		CrewFilter:   crewFilter,
		Days:         cols,
	}

	if multiCrew {
		d.CrewLinks = append(d.CrewLinks, crewFilterLink{
			Slug: "", Name: "All crews", Href: weekLink(sheet.Monday, ""), Active: crewFilter == "",
		})
		for _, cr := range cfg.Crews {
			d.CrewLinks = append(d.CrewLinks, crewFilterLink{
				Slug: cr.Slug, Name: cr.Name, Href: weekLink(sheet.Monday, cr.Slug), Active: crewFilter == cr.Slug,
			})
		}
	}

	h.render(w, http.StatusOK, "week.html", d)
}

func formatClosedLabel(wd booking.WeekDay) string {
	if !wd.Closed {
		return ""
	}
	if wd.Holiday {
		return "Holiday · " + wd.ClosedLabel
	}
	if wd.ClosedLabel != "" && wd.ClosedLabel != "Closed" {
		return "Closed · " + wd.ClosedLabel
	}
	return "Closed"
}

func weekSummary(n int) string {
	switch n {
	case 0:
		return "No appointments"
	case 1:
		return "1 appointment"
	}
	return fmt.Sprintf("%d appointments", n)
}

func weekRangeLabel(mon, sun time.Time) string {
	if mon.Year() != sun.Year() {
		return mon.Format("January 2, 2006") + " – " + sun.Format("January 2, 2006")
	}
	if mon.Month() != sun.Month() {
		return mon.Format("January 2") + " – " + sun.Format("January 2, 2006")
	}
	return mon.Format("January 2") + " – " + sun.Format("2, 2006")
}
