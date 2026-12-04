package web

import (
	"fmt"
	"sort"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// formatClock formats a time in 12h or 24h clock according to timeFormat.
func formatClock(t time.Time, timeFormat string) string {
	return config.FormatClock(t, timeFormat)
}

// formatDateLong formats a visitor-facing absolute date ("Thursday, December 10, 2026").
func formatDateLong(t time.Time) string {
	return t.Format("Monday, January 2, 2006")
}

// formatWindow formats an arrival window using "to", never a dash ("8:00 to 10:00").
func formatWindow(start, end time.Time, timeFormat string) string {
	return formatClock(start, timeFormat) + " to " + formatClock(end, timeFormat)
}

// formatDuration formats a whole-minute duration for visitors ("30 min", "60 min").
func formatDuration(d time.Duration) string {
	return fmt.Sprintf("%d min", int(d/time.Minute))
}

// windowLabel describes an event type's arrival window length when uniform.
func windowLabel(et *config.EventType) string {
	if len(et.Windows) == 0 {
		return "Arrival window"
	}
	span := et.Windows[0].End - et.Windows[0].Start
	for _, w := range et.Windows[1:] {
		if w.End-w.Start != span {
			return "Arrival window"
		}
	}
	if span > 0 && span%60 == 0 {
		h := int(span / 60)
		return fmt.Sprintf("%d-hour arrival window", h)
	}
	return fmt.Sprintf("%d-min arrival window", int(span))
}

// promiseSentence states what a confirmed booking promises in the visitor's zone.
func promiseSentence(kind string, start, end time.Time, timeFormat string) string {
	day := formatDateLong(start)
	if kind == "window" {
		return fmt.Sprintf("We will arrive between %s and %s on %s.", formatClock(start, timeFormat), formatClock(end, timeFormat), day)
	}
	return fmt.Sprintf("We will meet at %s on %s.", formatClock(start, timeFormat), day)
}

// resolveZone validates a requested IANA zone name, falling back to defaultZone.
func resolveZone(requested, defaultZone string) (string, *time.Location) {
	if requested != "" && requested != "Local" {
		if loc, err := time.LoadLocation(requested); err == nil {
			return requested, loc
		}
	}
	if defaultZone != "" && defaultZone != "Local" {
		if loc, err := time.LoadLocation(defaultZone); err == nil {
			return defaultZone, loc
		}
	}
	return "UTC", time.UTC
}

var commonZones = []string{
	"UTC",
	"America/New_York",
	"America/Chicago",
	"America/Denver",
	"America/Los_Angeles",
	"America/Anchorage",
	"Pacific/Honolulu",
	"America/Toronto",
	"America/Vancouver",
	"America/Sao_Paulo",
	"Europe/London",
	"Europe/Dublin",
	"Europe/Paris",
	"Europe/Berlin",
	"Europe/Amsterdam",
	"Europe/Madrid",
	"Europe/Rome",
	"Europe/Stockholm",
	"Europe/Warsaw",
	"Europe/Athens",
	"Asia/Dubai",
	"Asia/Kolkata",
	"Asia/Singapore",
	"Asia/Tokyo",
	"Asia/Seoul",
	"Australia/Sydney",
	"Pacific/Auckland",
}

// ZoneOptions returns a sorted list of common IANA zones including extra zones.
func ZoneOptions(extra ...string) []string { return zoneOptions(extra...) }

// zoneOptions returns a sorted list of common IANA zones including extra zones.
func zoneOptions(extra ...string) []string {
	seen := make(map[string]bool, len(commonZones)+len(extra))
	out := make([]string, 0, len(commonZones)+len(extra))
	for _, z := range commonZones {
		if !seen[z] {
			seen[z] = true
			out = append(out, z)
		}
	}
	for _, z := range extra {
		if z != "" && !seen[z] {
			seen[z] = true
			out = append(out, z)
		}
	}
	sort.Strings(out)
	return out
}
