package admin

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

// serviceAreaFromForm builds [service_area] from the form, recording field
// errors on d when a travel row has a non-numeric minute value.
func serviceAreaFromForm(d *businessFormData) config.ServiceArea {
	area := config.ServiceArea{
		PostalCodes:    splitCodes(d.PostalCodes),
		OutsideMessage: d.OutsideMessage,
	}
	for _, zr := range d.ServiceZones {
		if zr.Name == "" && zr.Codes == "" {
			continue
		}
		area.Zones = append(area.Zones, config.Zone{Name: zr.Name, PostalCodes: splitCodes(zr.Codes)})
	}
	for i, tr := range d.TravelRows {
		if tr.From == "" && tr.To == "" && tr.Minutes == "" {
			continue
		}
		mins, err := strconv.Atoi(tr.Minutes)
		if err != nil {
			addFieldError(&d.shellData, fmt.Sprintf("travel_minutes_%d", i), fmt.Sprintf("Travel row %d minutes", i+1), "must be a whole number of minutes")
			continue
		}
		area.Travel = append(area.Travel, config.TravelEntry{From: tr.From, To: tr.To, Minutes: mins})
	}
	return area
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
		OfficeAddress:  cfg.Business.Office,
		MaxPerIP:       strconv.Itoa(cfg.Server.MaxBookingsPerIP),
		MaxPerEmail:    strconv.Itoa(cfg.Server.MaxUpcomingPerEmail),
		MaxReschedules: strconv.Itoa(cfg.Server.MaxReschedulesPerBooking),
		TimeZone:       cfg.Business.TimeZone,
		TimeFormat:     cfg.Business.TimeFormat,
		Holidays:       cfg.Business.Holidays,
		Mode:           cfg.Business.Mode,
		BaseURL:        cfg.Server.BaseURL,
		ZonesList:      tz.Groups(cfg.Business.TimeZone),
		PostalCodes:    strings.Join(cfg.Service.PostalCodes, ", "),
		OutsideMessage: cfg.Service.OutsideMessage,
		ServiceZones:   sz,
		TravelRows:     tr,
	}
}

func parseBusinessForm(r *http.Request, sh shellData) businessFormData {
	zone := strings.TrimSpace(r.FormValue("time_zone"))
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
		OfficeAddress:  strings.TrimSpace(r.FormValue("office_address")),
		MaxPerIP:       strings.TrimSpace(r.FormValue("max_bookings_per_ip")),
		MaxPerEmail:    strings.TrimSpace(r.FormValue("max_upcoming_per_email")),
		MaxReschedules: strings.TrimSpace(r.FormValue("max_reschedules_per_booking")),
		TimeZone:       zone,
		TimeFormat:     tf,
		Holidays:       strings.TrimSpace(r.FormValue("holidays")),
		Mode:           strings.TrimSpace(r.FormValue("mode")),
		BaseURL:        strings.TrimSpace(r.FormValue("base_url")),
		ZonesList:      tz.Groups(zone),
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
