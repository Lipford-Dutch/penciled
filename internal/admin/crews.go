package admin

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

type crewFormRow struct {
	Slug      string
	Name      string
	Active    bool
	Calendars []string
	Hours     []dayHoursRow
	HasHours  bool
}

type crewsPageData struct {
	shellData
	FileHash      string
	Crews         []crewFormRow
	Sources       []string // configured busy calendar sources (e.g. "ics:truck-1", "caldav:truck-1", "google:primary")
	NewHours      []dayHoursRow
	StaleConflict bool
	CurrentOnDisk string
}

func (h *Handler) handleCrewsGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh, _ := config.ConfigHash(h.svc.DataDir)
	d := h.buildCrewsData(r, cfg, fh)
	switch r.URL.Query().Get("saved") {
	case "add":
		d.Flash = "Crew added to config.toml."
	case "update":
		d.Flash = "Crew updated in config.toml."
	case "remove":
		d.Flash = "Crew removed from config.toml."
	}
	h.render(w, http.StatusOK, "crews.html", d)
}

func (h *Handler) handleCrewsPost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh := r.PostFormValue("file_hash")
	nextCfg := *cfg
	nextCfg.Crews = append([]config.Crew(nil), cfg.Crews...)

	action := r.PostFormValue("action")
	switch action {
	case "add":
		name := strings.TrimSpace(r.PostFormValue("name"))
		slug := strings.TrimSpace(r.PostFormValue("slug"))
		if slug == "" && name != "" {
			slug = config.Slugify(name)
		}
		hours, hasHours, hErr := parseOptionalHoursForm(r)
		if hErr != "" {
			d := h.buildCrewsData(r, cfg, fh)
			d.Error = hErr
			h.render(w, http.StatusBadRequest, "crews.html", d)
			return
		}
		cr := config.Crew{
			Slug:      slug,
			Name:      name,
			Active:    r.PostFormValue("active") == "1",
			Calendars: cleanCalendarSelections(r.PostForm["calendars"]),
			Hours:     hours,
			HasHours:  hasHours,
		}
		nextCfg.Crews = append(nextCfg.Crews, cr)

	case "update":
		slug := strings.TrimSpace(r.PostFormValue("slug"))
		idx := slices.IndexFunc(nextCfg.Crews, func(c config.Crew) bool { return c.Slug == slug })
		if idx < 0 {
			d := h.buildCrewsData(r, cfg, fh)
			d.Error = "Crew not found."
			h.render(w, http.StatusNotFound, "crews.html", d)
			return
		}
		hours, hasHours, hErr := parseOptionalHoursForm(r)
		if hErr != "" {
			d := h.buildCrewsData(r, cfg, fh)
			d.Error = hErr
			h.render(w, http.StatusBadRequest, "crews.html", d)
			return
		}
		cr := nextCfg.Crews[idx]
		cr.Name = strings.TrimSpace(r.PostFormValue("name"))
		cr.Active = r.PostFormValue("active") == "1"
		cr.Calendars = cleanCalendarSelections(r.PostForm["calendars"])
		cr.Hours = hours
		cr.HasHours = hasHours
		nextCfg.Crews[idx] = cr

	case "remove":
		slug := strings.TrimSpace(r.PostFormValue("slug"))
		idx := slices.IndexFunc(nextCfg.Crews, func(c config.Crew) bool { return c.Slug == slug })
		if idx < 0 {
			d := h.buildCrewsData(r, cfg, fh)
			d.Error = "Crew not found."
			h.render(w, http.StatusNotFound, "crews.html", d)
			return
		}
		nextCfg.Crews = slices.Delete(nextCfg.Crews, idx, idx+1)

	default:
		d := h.buildCrewsData(r, cfg, fh)
		d.Error = "Unknown action."
		h.render(w, http.StatusBadRequest, "crews.html", d)
		return
	}

	_, err = config.SaveConfig(h.svc.DataDir, &nextCfg, fh)
	if errors.Is(err, config.ErrStale) {
		freshHash, _ := config.ConfigHash(h.svc.DataDir)
		d := h.buildCrewsData(r, cfg, freshHash)
		d.StaleConflict = true
		d.CurrentOnDisk = string(config.FormatConfig(cfg))
		d.Error = "config.toml changed on disk since you opened this page. Review the current file below and try again."
		h.render(w, http.StatusConflict, "crews.html", d)
		return
	}
	if err != nil {
		d := h.buildCrewsData(r, cfg, fh)
		d.Error = err.Error()
		h.render(w, http.StatusBadRequest, "crews.html", d)
		return
	}
	http.Redirect(w, r, "/admin/crews?saved="+action, http.StatusSeeOther)
}

func (h *Handler) buildCrewsData(r *http.Request, cfg *config.Config, fh string) crewsPageData {
	d := crewsPageData{
		shellData: h.newShell(r, "Crews", "settings"),
		FileHash:  fh,
		Sources:   cfg.Calendar.Sources(),
		NewHours:  emptyHoursRows(),
	}
	for _, cr := range cfg.Crews {
		var rows []dayHoursRow
		if cr.HasHours {
			rows = hoursToRows(cr.Hours)
		} else {
			rows = emptyHoursRows()
		}
		d.Crews = append(d.Crews, crewFormRow{
			Slug:      cr.Slug,
			Name:      cr.Name,
			Active:    cr.Active,
			Calendars: cr.Calendars,
			Hours:     rows,
			HasHours:  cr.HasHours,
		})
	}
	return d
}

func emptyHoursRows() []dayHoursRow {
	var zero [7][]config.TimeRange
	return hoursToRows(zero)
}

func cleanCalendarSelections(raw []string) []string {
	var out []string
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// parseOptionalHoursForm parses Mon..Sun hours fields. If every day is blank,
// hasHours is false (the crew falls back to shop/event-type hours).
func parseOptionalHoursForm(r *http.Request) ([7][]config.TimeRange, bool, string) {
	var out [7][]config.TimeRange
	anySet := false
	for _, d := range adminWeekdays {
		val := strings.TrimSpace(r.PostFormValue("hours_" + d.key))
		if val == "" {
			continue
		}
		anySet = true
		for _, part := range strings.Split(val, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			a, b, ok := strings.Cut(part, "-")
			if !ok {
				return out, false, d.label + " hours: invalid range " + part + " (use HH:MM-HH:MM)"
			}
			st, msg1 := config.ParseTimeOfDay(strings.TrimSpace(a), false)
			if msg1 != "" {
				return out, false, d.label + " hours: " + msg1
			}
			en, msg2 := config.ParseTimeOfDay(strings.TrimSpace(b), true)
			if msg2 != "" {
				return out, false, d.label + " hours: " + msg2
			}
			if en <= st {
				return out, false, d.label + " hours: end must be after start"
			}
			out[d.wd] = append(out[d.wd], config.TimeRange{Start: st, End: en})
		}
	}
	return out, anySet, ""
}

// crewHasCal is a template helper for checking whether a crew has a calendar bound.
func crewHasCal(cals []string, src string) bool {
	return slices.Contains(cals, src)
}

// stripRemovedCalendar removes source from every crew's Calendars slice so
// deleting an ICS/CalDAV/Google calendar never fails crew validation.
func stripRemovedCalendar(cfg *config.Config, source string) {
	for i := range cfg.Crews {
		cfg.Crews[i].Calendars = slices.DeleteFunc(cfg.Crews[i].Calendars, func(s string) bool { return s == source })
	}
}

// crewNameFor returns the crew's display name from cfg, or slug if not found.
func crewNameFor(cfg *config.Config, slug string) string {
	if slug == "" {
		return ""
	}
	if cfg != nil {
		if cr := cfg.CrewBySlug(slug); cr != nil {
			return cr.Name
		}
	}
	return slug
}

// formatStatusTime formats a job-status timestamp in loc using timeFormat.
func formatStatusTime(t time.Time, loc *time.Location, tf string) string {
	if t.IsZero() {
		return ""
	}
	return config.FormatClock(t.In(loc), tf)
}
