package slots

import (
	"slices"
	"time"
)

// IntersectRanges returns the sorted overlap of two sets of local wall-clock
// ranges. If either side is empty (a closed day), the result is nil.
func IntersectRanges(a, b []TimeRange) []TimeRange {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	var out []TimeRange
	for _, ra := range a {
		for _, rb := range b {
			s := max(ra.Start, rb.Start)
			e := min(ra.End, rb.End)
			if s < e {
				out = append(out, TimeRange{Start: s, End: e})
			}
		}
	}
	slices.SortFunc(out, func(x, y TimeRange) int {
		if x.Start != y.Start {
			return int(x.Start - y.Start)
		}
		return int(x.End - y.End)
	})
	return out
}

// IntersectHours intersects two weekly hour tables day by day.
func IntersectHours(a, b [7][]TimeRange) [7][]TimeRange {
	var out [7][]TimeRange
	for wd := range out {
		out[wd] = IntersectRanges(a[wd], b[wd])
	}
	return out
}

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
// Without an override, the window must fit entirely inside one of that
// weekday's working-hour ranges.
func (r Rules) windowAllowed(w WindowRule, wd time.Weekday, start, end time.Time) bool {
	if len(w.Days) > 0 && !slices.Contains(w.Days, wd) {
		return false
	}
	if r.overridden(start, end) {
		local := start.In(r.BusinessZone)
		y, m, d := local.Date()
		for _, h := range r.Overrides[local.Format(time.DateOnly)] {
			if !start.Before(resolveLocalCeiling(y, m, d, h.Start, r.BusinessZone)) && !end.After(resolveLocalCeiling(y, m, d, h.End, r.BusinessZone)) {
				return true
			}
		}
		return false
	}
	for _, h := range r.Hours[wd] {
		if w.Start >= h.Start && w.End <= h.End {
			return true
		}
	}
	return false
}
