package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/web"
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
	MaxPerIP       string
	MaxPerEmail    string
	MaxReschedules string
	TimeZone       string
	TimeFormat     string
	Holidays       string
	BaseURL        string
	ZonesList      []string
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
		d.Flash = "Business settings saved to config.toml."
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
	if _, sent := r.PostForm["business_email"]; sent {
		nextCfg.Business.Email = d.BusinessEmail
	}
	limits := [3]int{nextCfg.Server.MaxBookingsPerIP, nextCfg.Server.MaxUpcomingPerEmail, nextCfg.Server.MaxReschedulesPerBooking}
	for i, f := range []struct{ name, value string }{
		{"max_bookings_per_ip", d.MaxPerIP},
		{"max_upcoming_per_email", d.MaxPerEmail},
		{"max_reschedules_per_booking", d.MaxReschedules},
	} {
		if _, sent := r.PostForm[f.name]; !sent {
			continue
		}
		n, err := strconv.Atoi(f.value)
		if err != nil || n < 0 {
			d.Error = f.name + ": must be 0 (no limit) or a whole number"
			h.render(w, http.StatusBadRequest, "business.html", d)
			return
		}
		limits[i] = n
	}
	nextCfg.Server.SetLimits(limits[0], limits[1], limits[2])

	area := config.ServiceArea{
		PostalCodes:    splitCodes(d.PostalCodes),
		OutsideMessage: d.OutsideMessage,
	}
	for _, zr := range d.ServiceZones {
		if zr.Name == "" && zr.Codes == "" {
			continue
		}
		area.Zones = append(area.Zones, config.Zone{
			Name:        zr.Name,
			PostalCodes: splitCodes(zr.Codes),
		})
	}
	for i, tr := range d.TravelRows {
		if tr.From == "" && tr.To == "" && tr.Minutes == "" {
			continue
		}
		mins, err := strconv.Atoi(tr.Minutes)
		if err != nil {
			d.Error = fmt.Sprintf("service_area.travel[%d].minutes: must be a whole number of minutes", i)
			h.render(w, http.StatusBadRequest, "business.html", d)
			return
		}
		area.Travel = append(area.Travel, config.TravelEntry{
			From:    tr.From,
			To:      tr.To,
			Minutes: mins,
		})
	}
	nextCfg.Service = area

	_, err = config.SaveConfig(h.svc.DataDir, &nextCfg, d.FileHash)
	if errors.Is(err, config.ErrStale) {
		freshHash, _ := config.ConfigHash(h.svc.DataDir)
		d.FileHash = freshHash
		d.StaleConflict = true
		if cur, lerr := config.LoadConfig(h.svc.DataDir); lerr == nil {
			d.CurrentOnDisk = string(config.FormatConfig(cur))
		}
		d.Error = "config.toml changed on disk since you opened this page. Review the current file below and save again to overwrite it."
		h.render(w, http.StatusConflict, "business.html", d)
		return
	}
	if err != nil {
		d.Error = err.Error()
		h.render(w, http.StatusBadRequest, "business.html", d)
		return
	}
	if saved, lerr := config.LoadConfig(h.svc.DataDir); lerr == nil && h.svc.Store != nil {
		_, _, _ = h.svc.Store.ReconcileOrigin(r.Context(), saved.Server.BaseURL, h.now())
	}
	http.Redirect(w, r, "/admin/business?saved=1", http.StatusSeeOther)
}

func configToBusinessForm(sh shellData, cfg *config.Config, hash string) businessFormData {
	sz := make([]zoneFormRow, 0, len(cfg.Service.Zones))
	for _, z := range cfg.Service.Zones {
		sz = append(sz, zoneFormRow{
			Name:  z.Name,
			Codes: strings.Join(z.PostalCodes, ", "),
		})
	}
	tr := make([]travelRow, 0, len(cfg.Service.Travel))
	for _, t := range cfg.Service.Travel {
		tr = append(tr, travelRow{
			From:    t.From,
			To:      t.To,
			Minutes: strconv.Itoa(t.Minutes),
		})
	}
	return businessFormData{
		shellData:      sh,
		FileHash:       hash,
		BusinessName:   cfg.Business.Name,
		BusinessPhone:  cfg.Business.Phone,
		BusinessEmail:  cfg.Business.Email,
		MaxPerIP:       strconv.Itoa(cfg.Server.MaxBookingsPerIP),
		MaxPerEmail:    strconv.Itoa(cfg.Server.MaxUpcomingPerEmail),
		MaxReschedules: strconv.Itoa(cfg.Server.MaxReschedulesPerBooking),
		TimeZone:       cfg.Business.TimeZone,
		TimeFormat:     cfg.Business.TimeFormat,
		Holidays:       cfg.Business.Holidays,
		BaseURL:        cfg.Server.BaseURL,
		ZonesList:      web.ZoneOptions(cfg.Business.TimeZone),
		PostalCodes:    strings.Join(cfg.Service.PostalCodes, ", "),
		OutsideMessage: cfg.Service.OutsideMessage,
		ServiceZones:   sz,
		TravelRows:     tr,
	}
}

func parseBusinessForm(r *http.Request, sh shellData) businessFormData {
	tz := strings.TrimSpace(r.FormValue("time_zone"))
	tf := strings.TrimSpace(r.FormValue("time_format"))
	if tf == "" {
		tf = config.TimeFormat12h
	}

	zNames := r.Form["zone_name"]
	zCodes := r.Form["zone_codes"]
	zn := len(zNames)
	if len(zCodes) > zn {
		zn = len(zCodes)
	}
	var sz []zoneFormRow
	for i := 0; i < zn; i++ {
		row := zoneFormRow{
			Name:  strings.TrimSpace(sliceAt(zNames, i)),
			Codes: strings.TrimSpace(sliceAt(zCodes, i)),
		}
		if row.Name != "" || row.Codes != "" {
			sz = append(sz, row)
		}
	}

	tFrom := r.Form["travel_from"]
	tTo := r.Form["travel_to"]
	tMin := r.Form["travel_minutes"]
	tn := len(tFrom)
	if len(tTo) > tn {
		tn = len(tTo)
	}
	if len(tMin) > tn {
		tn = len(tMin)
	}
	var tr []travelRow
	for i := 0; i < tn; i++ {
		row := travelRow{
			From:    strings.TrimSpace(sliceAt(tFrom, i)),
			To:      strings.TrimSpace(sliceAt(tTo, i)),
			Minutes: strings.TrimSpace(sliceAt(tMin, i)),
		}
		if row.From != "" || row.To != "" || row.Minutes != "" {
			tr = append(tr, row)
		}
	}

	return businessFormData{
		shellData:      sh,
		FileHash:       r.FormValue("file_hash"),
		BusinessName:   strings.TrimSpace(r.FormValue("business_name")),
		BusinessPhone:  strings.TrimSpace(r.FormValue("business_phone")),
		BusinessEmail:  strings.TrimSpace(r.FormValue("business_email")),
		MaxPerIP:       strings.TrimSpace(r.FormValue("max_bookings_per_ip")),
		MaxPerEmail:    strings.TrimSpace(r.FormValue("max_upcoming_per_email")),
		MaxReschedules: strings.TrimSpace(r.FormValue("max_reschedules_per_booking")),
		TimeZone:       tz,
		TimeFormat:     tf,
		Holidays:       strings.TrimSpace(r.FormValue("holidays")),
		BaseURL:        strings.TrimSpace(r.FormValue("base_url")),
		ZonesList:      web.ZoneOptions(tz),
		PostalCodes:    strings.TrimSpace(r.FormValue("postal_codes")),
		OutsideMessage: strings.TrimSpace(r.FormValue("outside_message")),
		ServiceZones:   sz,
		TravelRows:     tr,
	}
}

func splitCodes(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ';'
	}) {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
