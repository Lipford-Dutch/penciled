package config

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

var dayNames = map[string]time.Weekday{
	"sun": time.Sunday,
	"mon": time.Monday,
	"tue": time.Tuesday,
	"wed": time.Wednesday,
	"thu": time.Thursday,
	"fri": time.Friday,
	"sat": time.Saturday,
}

func undecodedErrors(rel string, md toml.MetaData) []FieldError {
	keys := md.Undecoded()
	if len(keys) == 0 {
		return nil
	}
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = k.String()
	}
	sort.Strings(names)
	errs := make([]FieldError, len(names))
	for i, k := range names {
		errs[i] = FieldError{File: rel, Key: k, Msg: "unknown key"}
	}
	return errs
}

var reservedSlugs = map[string]bool{
	"b":       true,
	"static":  true,
	"healthz": true,
	"admin":   true,
	"api":     true,
	"mcp":     true,
}

func isReservedSlug(s string) bool {
	return reservedSlugs[s]
}

func validSlug(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if i == 0 && !isAlnum {
			return false
		}
		if !isAlnum && c != '-' {
			return false
		}
	}
	return true
}

func parseLocation(tz string) (*time.Location, string) {
	if tz == "" {
		return nil, "must not be empty"
	}
	if tz == "Local" {
		return nil, "must be an IANA time zone, not Local"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Sprintf("invalid IANA time zone %q", tz)
	}
	return loc, ""
}

func parseDurationMinutes(s string, requiredPositive bool) (time.Duration, string) {
	if s == "" {
		if requiredPositive {
			return 0, "must not be empty"
		}
		return 0, ""
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Sprintf("invalid duration %q", s)
	}
	if requiredPositive && d <= 0 {
		return 0, "must be greater than 0"
	}
	if !requiredPositive && d < 0 {
		return 0, "must not be negative"
	}
	if d%time.Minute != 0 {
		return 0, "must be a whole number of minutes"
	}
	return d, ""
}

func parseCancelCutoff(s string) (time.Duration, string) {
	d, msg := parseDurationMinutes(s, false)
	if msg == "" && d > MaxCancelCutoff {
		return 0, "must be at most 720h (30 days)"
	}
	return d, msg
}

func parseDays(s string) (int, string) {
	if s == "" {
		return 0, "must not be empty"
	}
	if !strings.HasSuffix(s, "d") {
		return 0, `must be a whole number of days like "21d"`
	}
	n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
	if err != nil || n <= 0 {
		return 0, `must be a positive whole number of days like "21d"`
	}
	return n, ""
}

func parseTimeOfDay(s string, allow24 bool) (TimeOfDay, string) {
	if len(s) != 5 || s[2] != ':' {
		return 0, fmt.Sprintf("invalid time %q (want HH:MM)", s)
	}
	h, err1 := strconv.Atoi(s[0:2])
	m, err2 := strconv.Atoi(s[3:5])
	if err1 != nil || err2 != nil || m < 0 || m > 59 {
		return 0, fmt.Sprintf("invalid time %q (want HH:MM)", s)
	}
	if h == 24 && m == 0 && allow24 {
		return TimeOfDay(24 * 60), ""
	}
	if h < 0 || h > 23 {
		return 0, fmt.Sprintf("invalid time %q (want HH:MM)", s)
	}
	return TimeOfDay(h*60 + m), ""
}

func parseHours(rel string, raw rawHours) ([7][]TimeRange, []FieldError) {
	var out [7][]TimeRange
	var errs []FieldError
	days := []struct {
		name string
		wd   time.Weekday
		vals []string
	}{
		{"mon", time.Monday, raw.Mon},
		{"tue", time.Tuesday, raw.Tue},
		{"wed", time.Wednesday, raw.Wed},
		{"thu", time.Thursday, raw.Thu},
		{"fri", time.Friday, raw.Fri},
		{"sat", time.Saturday, raw.Sat},
		{"sun", time.Sunday, raw.Sun},
	}
	for _, d := range days {
		key := "hours." + d.name
		for _, item := range d.vals {
			parts := strings.Split(item, "-")
			if len(parts) != 2 {
				errs = append(errs, FieldError{File: rel, Key: key, Msg: fmt.Sprintf("invalid range %q (want HH:MM-HH:MM)", item)})
				continue
			}
			start, msg1 := parseTimeOfDay(parts[0], false)
			if msg1 != "" {
				errs = append(errs, FieldError{File: rel, Key: key, Msg: msg1})
				continue
			}
			end, msg2 := parseTimeOfDay(parts[1], true)
			if msg2 != "" {
				errs = append(errs, FieldError{File: rel, Key: key, Msg: msg2})
				continue
			}
			if end <= start {
				errs = append(errs, FieldError{File: rel, Key: key, Msg: fmt.Sprintf("range %q end must be after start", item)})
				continue
			}
			out[d.wd] = append(out[d.wd], TimeRange{Start: start, End: end})
		}
	}
	return out, errs
}

func parseWindows(rel string, raw []rawWindow) ([]Window, []FieldError) {
	out := make([]Window, 0, len(raw))
	var errs []FieldError
	for i, rw := range raw {
		prefix := fmt.Sprintf("windows[%d]", i)
		start, msg1 := parseTimeOfDay(rw.Start, false)
		if msg1 != "" {
			errs = append(errs, FieldError{File: rel, Key: prefix + ".start", Msg: msg1})
		}
		end, msg2 := parseTimeOfDay(rw.End, true)
		if msg2 != "" {
			errs = append(errs, FieldError{File: rel, Key: prefix + ".end", Msg: msg2})
		}
		if msg1 == "" && msg2 == "" && end <= start {
			errs = append(errs, FieldError{File: rel, Key: prefix + ".end", Msg: "end must be after start"})
		}
		if rw.Capacity <= 0 {
			errs = append(errs, FieldError{File: rel, Key: prefix + ".capacity", Msg: "must be greater than 0"})
		}
		var days []time.Weekday
		for _, dn := range rw.Days {
			wd, ok := dayNames[dn]
			if !ok {
				errs = append(errs, FieldError{File: rel, Key: prefix + ".days", Msg: fmt.Sprintf("unknown day %q", dn)})
				continue
			}
			days = append(days, wd)
		}
		out = append(out, Window{Start: start, End: end, Capacity: rw.Capacity, Days: days})
	}
	return out, errs
}
