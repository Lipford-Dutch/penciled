package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	indexedKeyRe = regexp.MustCompile(`^([a-z_.]+)\[(\d+)\](?:\.(.+))?$`)
	dayLabels    = map[string]string{
		"mon": "Monday",
		"tue": "Tuesday",
		"wed": "Wednesday",
		"thu": "Thursday",
		"fri": "Friday",
		"sat": "Saturday",
		"sun": "Sunday",
	}
	fieldLabels = map[string]string{
		"business.name":                      "Business name",
		"business.phone":                     "Business phone",
		"business.email":                     "Business email",
		"business.office_address":            "Office address",
		"business.time_zone":                 "Default time zone",
		"business.time_format":               "Clock format",
		"business.holidays":                  "National holidays",
		"business.mode":                      "How you meet customers",
		"server.addr":                        "Listen address",
		"server.base_url":                    "Public booking address",
		"server.trusted_proxies":             "Trusted proxies",
		"server.max_bookings_per_ip":         "Appointments per internet address, per hour",
		"server.max_upcoming_per_email":      "Upcoming appointments per email address",
		"server.max_reschedules_per_booking": "Times a customer can move one appointment",
		"service_area.postal_codes":          "Served postal codes",
		"service_area.outside_message":       "Outside-area message",
		"mail.host":                          "SMTP host",
		"mail.port":                          "Port",
		"mail.security":                      "Security",
		"mail.username":                      "Username",
		"mail.password_file":                 "Password",
		"mail.password_env":                  "Password",
		"mail.from":                          "From address",
		"mail.owner_to":                      "Owner notification address",
		"calendar.refresh":                   "Calendar refresh",
		"calendar.google.client_id":          "Client ID",
		"calendar.google.client_secret_file": "Client secret",
		"calendar.google.client_secret_env":  "Client secret",
		"calendar.google.busy":               "Busy calendars",
		"calendar.google.write":              "Write calendar",
		"brand.accent":                       "Accent color",
		"brand.logo":                         "Logo",
		"embed.allowed_origins":              "Allowed sites",
		"name":                               "Name",
		"slug":                               "Link name",
		"description":                        "Description",
		"kind":                               "Scheduling style",
		"length":                             "Appointment length",
		"step":                               "Spacing between start times",
		"buffer_before":                      "Prep time before",
		"buffer_after":                       "Buffer after",
		"minimum_notice":                     "Minimum notice",
		"how_far_ahead":                      "How far ahead",
		"cancel_cutoff":                      "Online changes close",
		"daily_cap":                          "Daily cap",
		"time_zone":                          "Time zone override",
		"travel_buffer":                      "Fallback travel time",
		"reminders":                          "Reminder emails",
		"crews":                              "Eligible crews",
		"windows":                            "Arrival windows",
	}
)

// FieldLabel returns the plain-language form label for a config FieldError key.
// For example, "hours.mon" becomes "Monday hours", "mail.port" becomes "Port",
// and "service_area.travel[0].minutes" becomes "Travel row 1 minutes".
func FieldLabel(key string) string {
	if lbl, ok := fieldLabels[key]; ok {
		return lbl
	}
	if strings.HasPrefix(key, "hours.") {
		day := strings.TrimPrefix(key, "hours.")
		if d, ok := dayLabels[day]; ok {
			return d + " hours"
		}
	}
	if m := indexedKeyRe.FindStringSubmatch(key); m != nil {
		prefix, idxStr, rest := m[1], m[2], m[3]
		n, _ := strconv.Atoi(idxStr)
		n++ // 1-based for humans
		return indexedFieldLabel(prefix, n, rest)
	}
	return ""
}

func indexedFieldLabel(prefix string, n int, rest string) string {
	switch prefix {
	case "windows":
		return rowPartLabel(fmt.Sprintf("Window %d", n), rest, map[string]string{
			"start": "start", "end": "end", "capacity": "appointments per window", "days": "days",
		})
	case "service_area.zones", "zones":
		return rowPartLabel(fmt.Sprintf("Zone %d", n), rest, map[string]string{
			"name": "name", "postal_codes": "postal codes",
		})
	case "service_area.travel", "travel":
		return rowPartLabel(fmt.Sprintf("Travel row %d", n), rest, map[string]string{
			"from": "from zone", "to": "to zone", "minutes": "minutes",
		})
	case "question":
		return rowPartLabel(fmt.Sprintf("Question %d", n), rest, map[string]string{
			"id": "key", "label": "question", "kind": "answer type", "options": "options",
		})
	case "override":
		return fmt.Sprintf("Date override %d", n)
	case "calendar.ics":
		return rowPartLabel("ICS feed", rest, map[string]string{
			"name": "short name", "url": "feed address",
		})
	case "calendar.caldav":
		return rowPartLabel("CalDAV calendar", rest, map[string]string{
			"name": "short name", "url": "calendar address", "username": "username",
			"password_file": "password", "password_env": "password",
		})
	case "crews":
		if strings.HasPrefix(rest, "hours.") {
			if d, ok := dayLabels[strings.TrimPrefix(rest, "hours.")]; ok {
				return fmt.Sprintf("Crew %d %s hours", n, d)
			}
		}
		return rowPartLabel(fmt.Sprintf("Crew %d", n), rest, map[string]string{
			"name": "name", "slug": "slug", "calendars": "calendars",
		})
	}
	return ""
}

func rowPartLabel(base, rest string, parts map[string]string) string {
	if rest == "" {
		return base
	}
	if p, ok := parts[rest]; ok {
		return base + " " + p
	}
	return base
}

// Plain formats the FieldError for the owner UI, replacing raw file paths and
// TOML keys with the form's own labels.
func (e FieldError) Plain() string {
	if lbl := FieldLabel(e.Key); lbl != "" {
		return lbl + ": " + e.Msg
	}
	return e.Msg
}
