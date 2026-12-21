package web

import (
	"fmt"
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

// formatDuration formats a whole-minute duration for visitors ("30 min", "1 hr", "1 hr 30 min").
func formatDuration(d time.Duration) string {
	mins := int(d / time.Minute)
	if mins < 60 {
		return fmt.Sprintf("%d min", mins)
	}
	h, m := mins/60, mins%60
	if m == 0 {
		return fmt.Sprintf("%d hr", h)
	}
	return fmt.Sprintf("%d hr %d min", h, m)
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

// pickerZone is the zone a type's times are shown in. A visit happens at the
// customer's door, so its times are always the event type's own; a meeting
// follows the visitor.
func pickerZone(et *config.EventType, requested string) (string, *time.Location) {
	if et.NeedsAddress {
		requested = ""
	}
	return resolveZone(requested, et.TimeZone)
}

// pastSentence is promiseSentence for a booking that is over.
func pastSentence(kind string, start, end time.Time, timeFormat string) string {
	if kind == "window" {
		return fmt.Sprintf("This visit was booked for %s on %s.", formatWindow(start, end, timeFormat), formatDateLong(start))
	}
	return fmt.Sprintf("This meeting was booked for %s on %s.", formatClock(start, timeFormat), formatDateLong(start))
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

// spanLabel says a whole-minute span the way a visitor reads it: "2 days",
// "24 hours", "1 hour 30 minutes", "45 minutes".
func spanLabel(d time.Duration) string {
	mins := int(d / time.Minute)
	plural := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	switch {
	case mins >= 48*60 && mins%(24*60) == 0:
		return plural(mins/(24*60), "day")
	case mins >= 60 && mins%60 == 0:
		return plural(mins/60, "hour")
	case mins > 60:
		return plural(mins/60, "hour") + " " + plural(mins%60, "minute")
	default:
		return plural(mins, "minute")
	}
}

// cutoffNote tells a visitor until when they can change a booking online,
// or "" when the event type has no cancel_cutoff.
func cutoffNote(et *config.EventType) string {
	if et == nil || et.CancelCutoff <= 0 {
		return ""
	}
	return "You can cancel or reschedule online until " + spanLabel(et.CancelCutoff) + " before the start."
}
