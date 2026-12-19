package slots

import "time"

type workSpan struct {
	Interval
	custom bool
}

// Weekly hours and special hours can be in different zones. Generate each
// on its own clock, then discard weekly candidates touching a replaced day.
func (r Rules) workingHours(day time.Time) []workSpan {
	y, m, d := day.Date()
	var out []workSpan
	add := func(hours []TimeRange, loc *time.Location, custom bool) {
		for _, h := range hours {
			start := resolveLocalCeiling(y, m, d, h.Start, loc)
			end := resolveLocalCeiling(y, m, d, h.End, loc)
			out = append(out, workSpan{Interval{start, end}, custom})
		}
	}
	add(r.Hours[day.Weekday()], r.Location, false)
	if len(r.Overrides) > 0 {
		add(r.Overrides[day.Format(time.DateOnly)], r.BusinessZone, true)
	}
	return out
}

func (r Rules) overridden(start, end time.Time) bool {
	if len(r.Overrides) == 0 {
		return false
	}
	_, first := r.Overrides[start.In(r.BusinessZone).Format(time.DateOnly)]
	_, last := r.Overrides[end.Add(-time.Nanosecond).In(r.BusinessZone).Format(time.DateOnly)]
	return first || last
}

// An override can enable an otherwise idle weekday, but cannot change
// explicit weekday restrictions or truncate a promised arrival window.
func (r Rules) windowAllowed(w WindowRule, wd time.Weekday, start, end time.Time) bool {
	active := windowActiveOnDay(w, wd, r.Hours)
	if !r.overridden(start, end) {
		return active
	}
	if len(w.Days) > 0 && !active {
		return false
	}
	local := start.In(r.BusinessZone)
	y, m, d := local.Date()
	for _, h := range r.Overrides[local.Format(time.DateOnly)] {
		if !start.Before(resolveLocalCeiling(y, m, d, h.Start, r.BusinessZone)) && !end.After(resolveLocalCeiling(y, m, d, h.End, r.BusinessZone)) {
			return true
		}
	}
	return false
}
