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
	ReturnTo   string
	MultiCrew  bool
	CrewFilter string
	CrewLinks  []crewFilterLink
	Groups     []dayCrewGroup // populated when MultiCrew && CrewFilter == ""
	Items      []dayItem
}

type dayItem struct {
	ID           int64
	IsTravel     bool
	TravelText   string
	When         string
	Name         string
	EventName    string
	CrewName     string
	Email        string
	Phone        string
	PhoneURI     template.URL
	Address      string
	MapsURL      template.URL
	Note         string
	Answers      []booking.Answer
	OnTheWayAt   string
	OnTheWayNote string
	CompletedAt  string
}

func (h *Handler) handleDaySheetGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	crewFilter := strings.TrimSpace(r.URL.Query().Get("crew"))
	if crewFilter != "" && cfg.CrewBySlug(crewFilter) == nil {
		crewFilter = ""
	}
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
	d := daySheetData{
		shellData:  h.newShell(r, "Day sheet "+dateISO, "day"),
		DateISO:    dateISO,
		DateLabel:  sheet.Date.Format("Monday, January 2, 2006"),
		Summary:    daySummary(sheet, tf),
		TimeZone:   sheet.Location.String(),
		PrevHref:   link(sheet.Date.AddDate(0, 0, -1), crewFilter),
		TodayHref:  todayHref,
		NextHref:   link(sheet.Date.AddDate(0, 0, 1), crewFilter),
		ReturnTo:   link(sheet.Date, crewFilter),
		MultiCrew:  cfg.MultiCrew(),
		CrewFilter: crewFilter,
	}
	switch r.URL.Query().Get("flash") {
	case "on_the_way":
		d.Flash = `"On the way" status recorded.`
	case "done":
		d.Flash = `Booking marked "Done".`
	}

	if cfg.MultiCrew() {
		d.CrewLinks = append(d.CrewLinks, crewFilterLink{
			Slug: "", Name: "All crews", Href: link(sheet.Date, ""), Active: crewFilter == "",
		})
		for _, cr := range cfg.Crews {
			d.CrewLinks = append(d.CrewLinks, crewFilterLink{
				Slug: cr.Slug, Name: cr.Name, Href: link(sheet.Date, cr.Slug), Active: crewFilter == cr.Slug,
			})
		}
	}

	buildItems := func(jobs []booking.DayJob) []dayItem {
		var items []dayItem
		for _, j := range jobs {
			if j.TravelSource != booking.TravelNone {
				items = append(items, dayItem{IsTravel: true, TravelText: travelText(j)})
			}
			st, en := j.Start.In(sheet.Location), j.End.In(sheet.Location)
			when := config.FormatClock(st, tf) + " to " + config.FormatClock(en, tf)
			if j.Kind != "window" {
				when = config.FormatClock(st, tf)
			}
			items = append(items, dayItem{
				ID:           j.ID,
				When:         when,
				Name:         j.Name,
				EventName:    j.EventName,
				CrewName:     crewNameFor(cfg, j.CrewSlug),
				Email:        j.Email,
				Phone:        j.Phone,
				PhoneURI:     telLink(j.Phone),
				Address:      j.Address(),
				MapsURL:      mapsLink(r, j.Address()),
				Note:         j.Note,
				Answers:      j.Answers,
				OnTheWayAt:   formatStatusTime(j.OnTheWaySent, sheet.Location, tf),
				OnTheWayNote: j.OnTheWayNote,
				CompletedAt:  formatStatusTime(j.CompletedAt, sheet.Location, tf),
			})
		}
		return items
	}

	d.Items = buildItems(sheet.Jobs)

	if cfg.MultiCrew() && crewFilter == "" && len(sheet.Jobs) > 0 {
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
