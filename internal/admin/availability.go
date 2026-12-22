package admin

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type availabilityRow struct {
	Original string
	Date     string
	Label    string
	Closed   bool
	Hours    string
}

type availabilityData struct {
	shellData
	FileHash          string
	Zone              string
	TimeFormat        string
	Rows              []availabilityRow
	ConfirmRemoveDate string
	ConfirmRemoveLbl  string
}

func (h *Handler) handleAvailability(w http.ResponseWriter, r *http.Request) {
	dir := h.svc.DataDir
	hash, err := config.ConfigHash(dir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not read config", "Please try again.")
		return
	}
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", "Please try again.")
		return
	}
	tf := cfg.Business.TimeFormat
	if tf == "" {
		tf = config.TimeFormat12h
	}
	d := availabilityData{
		shellData:  h.newShell(r, "Days off and custom hours", "settings/days-off"),
		FileHash:   hash,
		Zone:       tz.Label(cfg.Business.TimeZone),
		TimeFormat: tf,
	}
	status := http.StatusOK
	var failedRow *availabilityRow
	if r.Method == http.MethodPost {
		original := r.PostForm.Get("original")
		idx := slices.IndexFunc(cfg.Overrides, func(o config.DateOverride) bool { return o.Date == original })
		rawHours := strings.TrimSpace(r.PostForm.Get("hours"))
		o := config.DateOverride{
			Date:   strings.TrimSpace(r.PostForm.Get("date")),
			Label:  strings.TrimSpace(r.PostForm.Get("label")),
			Closed: r.PostForm.Get("mode") == "closed",
		}
		var hoursErr string
		if r.PostForm.Get("action") != "remove" && !o.Closed {
			if rawHours == "" {
				hoursErr = "enter custom hours, like 9:00 AM - 12:00 PM or 09:00-12:00"
			} else {
				ranges, msg := config.ParseTimeRanges(rawHours)
				if msg != "" {
					hoursErr = msg
				} else {
					for _, rg := range ranges {
						o.Hours = append(o.Hours, config.FormatTimeOfDay(rg.Start)+"-"+config.FormatTimeOfDay(rg.End))
					}
				}
			}
		}
		switch {
		case r.PostForm.Get("file_hash") != hash || (original != "" && idx < 0):
			err = config.ErrStale
		case r.PostForm.Get("action") == "remove" && idx >= 0:
			cfg.Overrides = slices.Delete(cfg.Overrides, idx, idx+1)
		case hoursErr != "":
			status = http.StatusBadRequest
			fieldID := "avail_hours_new"
			if original != "" {
				fieldID = "avail_hours_" + original
			}
			addFieldError(&d.shellData, fieldID, "Custom hours", hoursErr)
			failedRow = &availabilityRow{Original: original, Date: o.Date, Label: o.Label, Closed: o.Closed, Hours: rawHours}
		case idx >= 0:
			cfg.Overrides[idx] = o
		default:
			cfg.Overrides = append(cfg.Overrides, o)
		}
		if err == nil && hoursErr == "" {
			_, err = config.SaveConfig(dir, cfg, hash)
		}
		if err == nil && hoursErr == "" {
			http.Redirect(w, r, "/admin/availability?saved=1", http.StatusSeeOther)
			return
		}
		if errors.Is(err, config.ErrStale) {
			h.renderAuthError(w, http.StatusConflict, "Settings changed", "Reload availability and try again.")
			return
		}
		if err != nil {
			status = http.StatusBadRequest
			h.setConfigError(&d.shellData, err)
			failedRow = &availabilityRow{Original: original, Date: o.Date, Label: o.Label, Closed: o.Closed, Hours: rawHours}
		}
		cfg, err = config.LoadConfig(dir)
		if err != nil {
			h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", "Please try again.")
			return
		}
	} else {
		if r.URL.Query().Get("saved") == "1" {
			d.Flash = "Availability saved."
		}
		if rm := strings.TrimSpace(r.URL.Query().Get("remove")); rm != "" {
			if idx := slices.IndexFunc(cfg.Overrides, func(o config.DateOverride) bool { return o.Date == rm }); idx >= 0 {
				d.ConfirmRemoveDate = cfg.Overrides[idx].Date
				d.ConfirmRemoveLbl = cfg.Overrides[idx].Label
			}
		}
	}
	overrides := append([]config.DateOverride(nil), cfg.Overrides...)
	slices.SortFunc(overrides, func(a, b config.DateOverride) int { return strings.Compare(a.Date, b.Date) })
	for _, o := range overrides {
		if failedRow != nil && failedRow.Original == o.Date {
			d.Rows = append(d.Rows, *failedRow)
			continue
		}
		var ranges []config.TimeRange
		for _, r := range o.Ranges() {
			ranges = append(ranges, config.TimeRange{Start: config.TimeOfDay(r.Start), End: config.TimeOfDay(r.End)})
		}
		d.Rows = append(d.Rows, availabilityRow{
			Original: o.Date,
			Date:     o.Date,
			Label:    o.Label,
			Closed:   o.Closed,
			Hours:    config.FormatTimeRanges(ranges, tf),
		})
	}
	newRow := availabilityRow{Closed: true}
	if failedRow != nil && failedRow.Original == "" {
		newRow = *failedRow
	}
	d.Rows = append(d.Rows, newRow)
	h.render(w, status, "availability.html", d)
}
