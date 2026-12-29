package admin

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type dayCrewGroup struct {
	Slug    string
	Name    string
	Summary string
	Items   []dayItem
}

type daySheetData struct {
	shellData
	DateISO    string
	DateLabel  string
	Summary    string
	TimeZone   string
	PrevHref   string
	TodayHref  string
	NextHref   string
	WeekHref   string
	ReturnTo   string
	MultiCrew  bool
	CrewFilter string
	CrewLinks  []crewFilterLink
	Groups     []dayCrewGroup // populated when MultiCrew && CrewFilter == ""
	Items      []dayItem
	Close      closeDayView
}

type dayItem struct {
	ID         int64
	IsTravel   bool
	TravelText string
	When       string
	Name       string
	EventName  string
	CrewName   string
	Email      string
	Phone      string
	PhoneURI   template.URL
	Address    string
	MapsURL    template.URL
	Meeting    *meetingCell
	Note       string
	Private    string // the owner's private note
	Answers    []booking.Answer
	CSRFToken  string // for the item's status forms
	ReturnTo   string // the schedule, for the status forms
	jobStatusView
}

// crewFilterFor returns the crew the page's crew filter picks, or "" for every
// crew. A page without the filter (one crew, or meetings mode) never applies
// one from the address, which would hide appointments with nothing saying so.
func crewFilterFor(r *http.Request, cfg *config.Config) string {
	slug := strings.TrimSpace(r.URL.Query().Get("crew"))
	if !cfg.Business.ShowsVisits() || !cfg.MultiCrew() || cfg.CrewBySlug(slug) == nil {
		return ""
	}
	return slug
}

func (h *Handler) handleDaySheetGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	crewFilter := crewFilterFor(r, cfg)
	sheet, err := h.svc.DayForCrew(r.Context(), r.URL.Query().Get("date"), crewFilter, h.now())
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
	visits := cfg.Business.ShowsVisits() // meetings mode hides crews, travel and visit status
	multiCrew := visits && cfg.MultiCrew()
	dateISO := sheet.Date.Format("2006-01-02")
	link := func(d time.Time, crew string) string {
		v := url.Values{"date": {d.Format("2006-01-02")}}
		if crew != "" {
			v.Set("crew", crew)
		}
		return "/admin/day?" + v.Encode()
	}
	todayHref := "/admin/day"
	if crewFilter != "" {
		todayHref = "/admin/day?" + url.Values{"crew": {crewFilter}}.Encode()
	}
	weekVals := url.Values{"date": {dateISO}}
	if crewFilter != "" {
		weekVals.Set("crew", crewFilter)
	}
	d := daySheetData{
		shellData:  h.newShell(r, "Schedule "+dateISO, "today"),
		DateISO:    dateISO,
		DateLabel:  sheet.Date.Format("Monday, January 2, 2006"),
		Summary:    daySummary(sheet, tf),
		TimeZone:   tz.Label(sheet.Location.String()),
		PrevHref:   link(sheet.Date.AddDate(0, 0, -1), crewFilter),
		TodayHref:  todayHref,
		NextHref:   link(sheet.Date.AddDate(0, 0, 1), crewFilter),
		WeekHref:   "/admin/week?" + weekVals.Encode(),
		ReturnTo:   link(sheet.Date, crewFilter),
		MultiCrew:  multiCrew,
		CrewFilter: crewFilter,
	}
	d.Flash = statusFlash(r.URL.Query().Get("flash"))
	if r.URL.Query().Get("flash") == "day_closed" {
		d.Flash = "This day is closed to new appointments. Appointments already on it are kept."
	}
	d.Close = h.closeDay(r, cfg, sheet, crewFilter, d.CSRFToken)

	if multiCrew {
		d.CrewLinks = append(d.CrewLinks, crewFilterLink{
			Slug: "", Name: "All crews", Href: link(sheet.Date, ""), Active: crewFilter == "",
		})
		for _, cr := range cfg.Crews {
			d.CrewLinks = append(d.CrewLinks, crewFilterLink{
				Slug: cr.Slug, Name: cr.Name, Href: link(sheet.Date, cr.Slug), Active: crewFilter == cr.Slug,
			})
		}
	}

	ids := make([]int64, len(sheet.Jobs))
	for i, j := range sheet.Jobs {
		ids[i] = j.ID
	}
	private, err := h.svc.Store.PrivateNotes(r.Context(), ids)
	if err != nil {
		h.logf("admin: day sheet private notes: %v", err)
	}
	buildItems := func(jobs []booking.DayJob) []dayItem {
		var items []dayItem
		for _, j := range jobs {
			if visits && j.TravelSource != booking.TravelNone {
				items = append(items, dayItem{IsTravel: true, TravelText: travelText(j)})
			}
			status := h.jobStatus(j.Booking, sheet.Location, tf)
			status.ShowStatus = status.ShowStatus && visits
			st, en := j.Start.In(sheet.Location), j.End.In(sheet.Location)
			when := config.FormatClock(st, tf) + " to " + config.FormatClock(en, tf)
			if j.Kind != "window" {
				when = config.FormatClock(st, tf)
			}
			items = append(items, dayItem{
				ID:            j.ID,
				When:          when,
				Name:          j.Name,
				EventName:     j.EventName,
				CrewName:      crewNameFor(cfg, j.CrewSlug),
				Email:         j.Email,
				Phone:         j.Phone,
				PhoneURI:      telLink(j.Phone),
				Address:       j.Address(),
				MapsURL:       mapsLink(r, j.Address()),
				Meeting:       meetingCellFor(r, j.Booking),
				Note:          j.Note,
				Private:       private[j.ID],
				Answers:       j.Answers,
				CSRFToken:     d.CSRFToken,
				ReturnTo:      d.ReturnTo,
				jobStatusView: status,
			})
		}
		return items
	}

	d.Items = buildItems(sheet.Jobs)

	if multiCrew && crewFilter == "" && len(sheet.Jobs) > 0 {
		byCrew := map[string][]booking.DayJob{}
		for _, j := range sheet.Jobs {
			byCrew[j.CrewSlug] = append(byCrew[j.CrewSlug], j)
		}
		seen := map[string]bool{}
		for _, cr := range cfg.Crews {
			seen[cr.Slug] = true
			jobs := byCrew[cr.Slug]
			sub := booking.DaySheet{Date: sheet.Date, Location: sheet.Location, TimeFormat: tf, Jobs: jobs}
			d.Groups = append(d.Groups, dayCrewGroup{
				Slug:    cr.Slug,
				Name:    cr.Name,
				Summary: daySummary(sub, tf),
				Items:   buildItems(jobs),
			})
		}
		if unassigned := byCrew[""]; len(unassigned) > 0 {
			sub := booking.DaySheet{Date: sheet.Date, Location: sheet.Location, TimeFormat: tf, Jobs: unassigned}
			d.Groups = append(d.Groups, dayCrewGroup{
				Slug:    "",
				Name:    "Unassigned",
				Summary: daySummary(sub, tf),
				Items:   buildItems(unassigned),
			})
		}
		for slug, jobs := range byCrew {
			if slug != "" && !seen[slug] {
				sub := booking.DaySheet{Date: sheet.Date, Location: sheet.Location, TimeFormat: tf, Jobs: jobs}
				d.Groups = append(d.Groups, dayCrewGroup{
					Slug:    slug,
					Name:    slug,
					Summary: daySummary(sub, tf),
					Items:   buildItems(jobs),
				})
			}
		}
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
		return "No appointments"
	case 1:
		return "1 appointment · " + daySpan(sheet, tf)
	}
	return fmt.Sprintf("%d appointments · %s", n, daySpan(sheet, tf))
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
