package calendar

import (
	"fmt"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

// icsTime is one DTSTART, DTEND, RECURRENCE-ID, RDATE or EXDATE value.
type icsTime struct {
	t      time.Time
	allDay bool // a DATE value: local midnight in the business zone
}

// parseICSTime reads a date or date-time value. A DATE and a floating time
// are read in loc (the business zone); a TZID is resolved with the IANA
// database, and an unknown one is an error rather than a guess.
func parseICSTime(value string, params ical.Params, loc *time.Location) (icsTime, error) {
	value = strings.TrimSpace(value)
	if params.Get(ical.ParamValue) == string(ical.ValueDate) || len(value) == len("20060102") {
		t, err := time.ParseInLocation("20060102", value, loc)
		if err != nil {
			return icsTime{}, fmt.Errorf("invalid date %q", value)
		}
		return icsTime{t: t, allDay: true}, nil
	}
	if strings.HasSuffix(value, "Z") {
		t, err := time.Parse("20060102T150405Z", value)
		if err != nil {
			return icsTime{}, fmt.Errorf("invalid date-time %q", value)
		}
		return icsTime{t: t}, nil
	}
	if tzid := strings.Trim(params.Get(ical.ParamTimezoneID), `"`); tzid != "" {
		zone, err := time.LoadLocation(strings.TrimPrefix(tzid, "/"))
		if err != nil || tzid == "Local" {
			return icsTime{}, fmt.Errorf("unknown TZID %q (not an IANA time zone)", tzid)
		}
		loc = zone
	}
	t, err := time.ParseInLocation("20060102T150405", value, loc)
	if err != nil {
		return icsTime{}, fmt.Errorf("invalid date-time %q", value)
	}
	return icsTime{t: t}, nil
}

// propTime parses the single-valued property name of comp; ok is false when
// it is absent.
func propTime(comp *ical.Component, name string, loc *time.Location) (icsTime, bool, error) {
	p := comp.Props.Get(name)
	if p == nil {
		return icsTime{}, false, nil
	}
	t, err := parseICSTime(p.Value, p.Params, loc)
	if err != nil {
		return icsTime{}, false, fmt.Errorf("%s: %w", name, err)
	}
	return t, true, nil
}

// propTimes parses every value of a list property such as EXDATE or RDATE,
// which may repeat and may hold comma-separated values. An RDATE period
// (start/end) counts by its start.
func propTimes(comp *ical.Component, name string, loc *time.Location) ([]icsTime, error) {
	var out []icsTime
	for _, p := range comp.Props.Values(name) {
		for _, v := range strings.Split(p.Value, ",") {
			v, _, _ = strings.Cut(v, "/")
			if strings.TrimSpace(v) == "" {
				continue
			}
			t, err := parseICSTime(v, p.Params, loc)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			out = append(out, t)
		}
	}
	return out, nil
}

// span is how long each occurrence of an event lasts: whole local days for
// an all-day event (so a day across a DST change is still the whole day),
// otherwise an exact duration.
type span struct {
	days int
	dur  time.Duration
}

// end returns the end of an occurrence starting at start.
func (s span) end(start time.Time) time.Time {
	if s.days > 0 {
		return time.Date(start.Year(), start.Month(), start.Day()+s.days, 0, 0, 0, 0, start.Location())
	}
	return start.Add(s.dur)
}

// eventSpan works out an event's span from DTEND, or DURATION, or the
// defaults of RFC 5545 (one day for a DATE start, nothing for a date-time).
func eventSpan(comp *ical.Component, start icsTime, loc *time.Location) (span, error) {
	end, ok, err := propTime(comp, ical.PropDateTimeEnd, loc)
	if err != nil {
		return span{}, err
	}
	if ok {
		if start.allDay {
			s, e := start.t, end.t
			days := int(time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, time.UTC).
				Sub(time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, time.UTC)) / (24 * time.Hour))
			return span{days: days}, nil
		}
		return span{dur: end.t.Sub(start.t)}, nil
	}
	if p := comp.Props.Get(ical.PropDuration); p != nil {
		d, err := p.Duration()
		if err != nil {
			return span{}, fmt.Errorf("DURATION: %v", err)
		}
		if start.allDay && d%(24*time.Hour) == 0 {
			return span{days: int(d / (24 * time.Hour))}, nil
		}
		return span{dur: d}, nil
	}
	if start.allDay {
		return span{days: 1}, nil
	}
	return span{}, nil
}
