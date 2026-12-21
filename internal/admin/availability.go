package admin

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type availabilityData struct {
	shellData
	FileHash, Zone string
	Rows           []config.DateOverride
}

func (h *Handler) handleAvailability(w http.ResponseWriter, r *http.Request) {
	dir := h.svc.DataDir
	hash, err := config.ConfigHash(dir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not read config", err.Error())
		return
	}
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	d := availabilityData{shellData: h.newShell(r, "Days off and custom hours", "settings/days-off"), FileHash: hash, Zone: tz.Label(cfg.Business.TimeZone)}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		original := r.PostForm.Get("original")
		idx := slices.IndexFunc(cfg.Overrides, func(o config.DateOverride) bool { return o.Date == original })
		o := config.DateOverride{Date: r.PostForm.Get("date"), Label: strings.TrimSpace(r.PostForm.Get("label")), Closed: r.PostForm.Get("mode") == "closed"}
		if !o.Closed {
			for _, part := range strings.Split(r.PostForm.Get("hours"), ",") {
				o.Hours = append(o.Hours, strings.TrimSpace(part))
			}
		}
		switch {
		case r.PostForm.Get("file_hash") != hash || (original != "" && idx < 0):
			err = config.ErrStale
		case r.PostForm.Get("action") == "remove" && idx >= 0:
			cfg.Overrides = slices.Delete(cfg.Overrides, idx, idx+1)
		case idx >= 0:
			cfg.Overrides[idx] = o
		default:
			cfg.Overrides = append(cfg.Overrides, o)
		}
		if err == nil {
			_, err = config.SaveConfig(dir, cfg, hash)
		}
		if err == nil {
			http.Redirect(w, r, "/admin/availability?saved=1", http.StatusSeeOther)
			return
		}
		if errors.Is(err, config.ErrStale) {
			h.renderAuthError(w, http.StatusConflict, "Settings changed", "Reload availability and try again.")
			return
		}
		status = http.StatusBadRequest
		d.Error = err.Error()
		// Keep the identity of the saved row on a failed edit.
		cfg, err = config.LoadConfig(dir)
		if err != nil {
			h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
			return
		}
	} else if r.URL.Query().Get("saved") == "1" {
		d.Flash = "Availability saved."
	}
	d.Rows = cfg.Overrides
	slices.SortFunc(d.Rows, func(a, b config.DateOverride) int { return strings.Compare(a.Date, b.Date) })
	d.Rows = append(d.Rows, config.DateOverride{Closed: true})
	h.render(w, status, "availability.html", d)
}
