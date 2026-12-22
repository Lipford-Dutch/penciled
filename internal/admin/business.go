package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type zoneFormRow struct {
	Name  string
	Codes string
}

type travelRow struct {
	From    string
	To      string
	Minutes string
}

type businessFormData struct {
	shellData
	FileHash       string
	BusinessName   string
	BusinessPhone  string
	BusinessEmail  string
	OfficeAddress  string
	MaxPerIP       string
	MaxPerEmail    string
	MaxReschedules string
	TimeZone       string
	TimeFormat     string
	Holidays       string
	Mode           string
	BaseURL        string
	ZonesList      []tz.Group
	PostalCodes    string
	OutsideMessage string
	ServiceZones   []zoneFormRow
	TravelRows     []travelRow
	StaleConflict  bool
	CurrentOnDisk  string
}

func (h *Handler) handleBusinessGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh, _ := config.ConfigHash(h.svc.DataDir)
	d := configToBusinessForm(h.newShell(r, "Business settings", "settings/business"), cfg, fh)
	if r.URL.Query().Get("saved") == "1" {
		d.Flash = "Business settings saved."
	}
	h.render(w, http.StatusOK, "business.html", d)
}

func (h *Handler) handleBusinessPost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	d := parseBusinessForm(r, h.newShell(r, "Business settings", "settings/business"))

	switch r.FormValue("action") {
	case "add_zone":
		d.ServiceZones = append(d.ServiceZones, zoneFormRow{})
		h.render(w, http.StatusOK, "business.html", d)
		return
	case "add_travel":
		d.TravelRows = append(d.TravelRows, travelRow{})
		h.render(w, http.StatusOK, "business.html", d)
		return
	}

	nextCfg := *cfg
	nextCfg.Business.Name = d.BusinessName
	nextCfg.Business.TimeZone = d.TimeZone
	nextCfg.Business.TimeFormat = d.TimeFormat
	if _, sent := r.PostForm["mode"]; sent {
		nextCfg.Business.Mode = d.Mode
	}
	if _, sent := r.PostForm["holidays"]; sent {
		nextCfg.Business.Holidays = d.Holidays
	}
	// An emptied field clears the address (links then use the address the
	// request came in on); a form without the field leaves it alone.
	if _, sent := r.PostForm["base_url"]; sent {
		nextCfg.Server.BaseURL = d.BaseURL
	}

	if _, sent := r.PostForm["business_phone"]; sent {
		nextCfg.Business.Phone = d.BusinessPhone
	}
	if _, sent := r.PostForm["office_address"]; sent {
		nextCfg.Business.Office = d.OfficeAddress
	}
	if _, sent := r.PostForm["business_email"]; sent {
		nextCfg.Business.Email = d.BusinessEmail
	}
	limits := [3]int{nextCfg.Server.MaxBookingsPerIP, nextCfg.Server.MaxUpcomingPerEmail, nextCfg.Server.MaxReschedulesPerBooking}
	for i, f := range []struct{ name, label, value string }{
		{"max_bookings_per_ip", "Appointments per internet address, per hour", d.MaxPerIP},
		{"max_upcoming_per_email", "Upcoming appointments per email address", d.MaxPerEmail},
		{"max_reschedules_per_booking", "Times a customer can move one appointment", d.MaxReschedules},
	} {
		if _, sent := r.PostForm[f.name]; !sent {
			continue
		}
		n, err := strconv.Atoi(f.value)
		if err != nil || n < 0 {
			addFieldError(&d.shellData, f.name, f.label, "must be 0 (no limit) or a whole number")
			continue
		}
		limits[i] = n
	}
	if len(d.ErrorItems) > 0 {
		h.render(w, http.StatusBadRequest, "business.html", d)
		return
	}
	nextCfg.Server.SetLimits(limits[0], limits[1], limits[2])

	// In meetings mode the service area is not on the form: keep it as it is.
	if _, sent := r.PostForm["postal_codes"]; sent {
		area := serviceAreaFromForm(&d)
		if len(d.ErrorItems) > 0 {
			h.render(w, http.StatusBadRequest, "business.html", d)
			return
		}
		nextCfg.Service = area
	}

	_, err = config.SaveConfig(h.svc.DataDir, &nextCfg, d.FileHash)
	if errors.Is(err, config.ErrStale) {
		freshHash, _ := config.ConfigHash(h.svc.DataDir)
		d.FileHash = freshHash
		d.StaleConflict = true
		if cur, lerr := config.LoadConfig(h.svc.DataDir); lerr == nil {
			d.CurrentOnDisk = string(config.FormatConfig(cur))
		}
		d.Error = "These settings changed since you opened this page. Review the current settings below and save again to overwrite them."
		h.render(w, http.StatusConflict, "business.html", d)
		return
	}
	if err != nil {
		h.setConfigError(&d.shellData, err)
		h.render(w, http.StatusBadRequest, "business.html", d)
		return
	}
	if saved, lerr := config.LoadConfig(h.svc.DataDir); lerr == nil && h.svc.Store != nil {
		_, _, _ = h.svc.Store.ReconcileOrigin(r.Context(), saved.Server.BaseURL, h.now())
	}
	http.Redirect(w, r, "/admin/business?saved=1", http.StatusSeeOther)
}
