package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Duration units accepted by admin forms.
const (
	UnitMinutes = "m"
	UnitHours   = "h"
	UnitDays    = "d"
)

// SplitDuration breaks a whole-minute duration into a number and unit ("m", "h",
// or "d") for the admin form's number + unit select inputs.
func SplitDuration(d time.Duration) (int, string) {
	if d <= 0 {
		return 0, UnitMinutes
	}
	if d%(24*time.Hour) == 0 {
		return int(d / (24 * time.Hour)), UnitDays
	}
	if d%time.Hour == 0 {
		return int(d / time.Hour), UnitHours
	}
	return int(d / time.Minute), UnitMinutes
}

// ParseDurationParts parses a number and unit ("m", "h", "d") from an admin
// form into a time.Duration. When unit is empty, it falls back to Go duration
// syntax (like "30m" or "1h30m") so older clients and scripts keep working.
func ParseDurationParts(valStr, unit string, requiredPositive bool) (time.Duration, string) {
	valStr = strings.TrimSpace(valStr)
	unit = strings.TrimSpace(unit)
	if valStr == "" {
		if requiredPositive {
			return 0, "must not be empty"
		}
		return 0, ""
	}
	if unit == "" {
		return parseDurationMinutes(valStr, requiredPositive)
	}
	n, err := strconv.Atoi(valStr)
	if err != nil {
		return 0, "enter a whole number"
	}
	if requiredPositive && n <= 0 {
		return 0, "must be greater than 0"
	}
	if !requiredPositive && n < 0 {
		return 0, "must be 0 or greater"
	}
	var mult time.Duration
	switch unit {
	case UnitMinutes:
		mult = time.Minute
	case UnitHours:
		mult = time.Hour
	case UnitDays:
		mult = 24 * time.Hour
	default:
		return 0, "choose minutes, hours or days"
	}
	return time.Duration(n) * mult, ""
}

// ParseFlexibleTimeOfDay parses either 24-hour ("08:00", "8:00", "17:30",
// "24:00") or 12-hour ("8am", "8:00 AM", "12pm", "5:30 p.m.") wall-clock times.
func ParseFlexibleTimeOfDay(s string, allow24 bool) (TimeOfDay, string) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, "enter a time, like 8:00 AM or 08:00"
	}
	// Try canonical 24-hour first when no AM/PM marker is present.
	norm := strings.ToLower(raw)
	norm = strings.ReplaceAll(norm, ".", "")
	norm = strings.TrimSpace(norm)

	var ampm string
	switch {
	case strings.HasSuffix(norm, "am"):
		ampm = "am"
		norm = strings.TrimSpace(strings.TrimSuffix(norm, "am"))
	case strings.HasSuffix(norm, "pm"):
		ampm = "pm"
		norm = strings.TrimSpace(strings.TrimSuffix(norm, "pm"))
	}

	var hStr, mStr string
	if a, b, ok := strings.Cut(norm, ":"); ok {
		hStr, mStr = strings.TrimSpace(a), strings.TrimSpace(b)
		if len(mStr) != 2 {
			return 0, fmt.Sprintf("invalid time %q (use e.g. 8:00 AM or 08:00)", raw)
		}
	} else if ampm != "" {
		// 12-hour shorthand without minutes, like "8am" or "12pm".
		hStr, mStr = norm, "00"
	} else {
		return 0, fmt.Sprintf("invalid time %q (use e.g. 8:00 AM or 08:00)", raw)
	}

	h, err1 := strconv.Atoi(hStr)
	m, err2 := strconv.Atoi(mStr)
	if err1 != nil || err2 != nil || m < 0 || m > 59 {
		return 0, fmt.Sprintf("invalid time %q (use e.g. 8:00 AM or 08:00)", raw)
	}

	if ampm != "" {
		if h < 1 || h > 12 {
			return 0, fmt.Sprintf("invalid time %q (12-hour times must be 1 to 12)", raw)
		}
		if ampm == "am" {
			if h == 12 {
				if m == 0 && allow24 {
					return TimeOfDay(24 * 60), ""
				}
				h = 0
			}
		} else {
			if h != 12 {
				h += 12
			}
		}
		return TimeOfDay(h*60 + m), ""
	}

	if h == 24 && m == 0 && allow24 {
		return TimeOfDay(24 * 60), ""
	}
	if h < 0 || h > 23 {
		return 0, fmt.Sprintf("invalid time %q (use e.g. 8:00 AM or 08:00)", raw)
	}
	return TimeOfDay(h*60 + m), ""
}

// FormatTimeOfDayClock formats t in the owner's time_format ("12h" or "24h").
func FormatTimeOfDayClock(t TimeOfDay, timeFormat string) string {
	if timeFormat == TimeFormat24h {
		return formatTimeOfDay(t)
	}
	if t == 0 || t == 24*60 {
		return "12:00 AM"
	}
	h := int(t) / 60
	m := int(t) % 60
	ampm := "AM"
	if h >= 12 {
		ampm = "PM"
	}
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	return fmt.Sprintf("%d:%02d %s", h12, m, ampm)
}

// FormatTimeRanges formats a day's time ranges in the owner's time_format.
func FormatTimeRanges(ranges []TimeRange, timeFormat string) string {
	if len(ranges) == 0 {
		return ""
	}
	parts := make([]string, len(ranges))
	sep := "-"
	if timeFormat != TimeFormat24h {
		sep = " - "
	}
	for i, r := range ranges {
		parts[i] = FormatTimeOfDayClock(r.Start, timeFormat) + sep + FormatTimeOfDayClock(r.End, timeFormat)
	}
	return strings.Join(parts, ", ")
}

// ParseTimeRanges parses comma-separated wall-clock ranges like
// "8am-12pm, 1pm-5pm" or "08:00-12:00, 13:00-17:00".
func ParseTimeRanges(input string) ([]TimeRange, string) {
	var out []TimeRange
	for _, part := range strings.Split(input, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		a, b, ok := strings.Cut(item, "-")
		if !ok {
			return nil, fmt.Sprintf("invalid range %q (use e.g. 8:00 AM - 5:00 PM or 08:00-17:00)", item)
		}
		st, m1 := ParseFlexibleTimeOfDay(a, false)
		if m1 != "" {
			return nil, m1
		}
		en, m2 := ParseFlexibleTimeOfDay(b, true)
		if m2 != "" {
			return nil, m2
		}
		if en <= st {
			return nil, fmt.Sprintf("end time must be after start time in %q", item)
		}
		out = append(out, TimeRange{Start: st, End: en})
	}
	return out, ""
}
