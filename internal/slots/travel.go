package slots

import "time"

// Travel is the travel time kept between visits to customers' addresses.
// Rules.Travel is nil for an event type that is not a visit.
type Travel struct {
	Zone   string        // the candidate's zone; "" when unknown or in no zone
	Buffer time.Duration // flat travel time when the table has no answer
	// Table returns the minutes between two zones and whether a row (or the
	// same-zone default) answers. nil means there is no zone table.
	Table func(from, to string) (time.Duration, bool)
}

// Between returns the travel time between a job in zone and the candidate,
// and whether the zone table gave it (otherwise it is the flat buffer).
func (t *Travel) Between(zone string) (time.Duration, bool) {
	if t.Table != nil && t.Zone != "" && zone != "" {
		if d, ok := t.Table(zone, t.Zone); ok {
			return d, true
		}
	}
	return t.Buffer, false
}

// occupied is the stretch a visit may take, worst case: a window booking can
// start as early as its window opens and finish its length after it closes.
func occupied(v Booked) (time.Time, time.Time) {
	if v.Window {
		return v.Start, v.End.Add(v.Length)
	}
	return v.Start, v.End
}

// travelBlocks turns visits into intervals an exact candidate's padded
// stretch [start-BufferBefore, end+BufferAfter) must not overlap. This
// type's own visits also carry its buffers, so the gap between two jobs is
// both buffers plus the travel between them, in either direction.
func travelBlocks(rules Rules, visits []Booked) []Interval {
	out := make([]Interval, 0, len(visits))
	for _, v := range visits {
		t, _ := rules.Travel.Between(v.Zone)
		start, end := occupied(v)
		if !v.Other {
			start, end = start.Add(-rules.BufferBefore), end.Add(rules.BufferAfter)
		}
		out = append(out, Interval{Start: start.Add(-t), End: end.Add(t)})
	}
	return out
}

// travelFits reports whether the arrival window [wStart, wEnd) can be
// offered next to every visit, worst case: an earlier job may start at the
// end of its window, so the candidate must still be reachable before wEnd;
// a later job must still be reachable after the candidate starts at wEnd.
// Jobs whose times overlap the window are left to capacity and busy time.
func travelFits(rules Rules, visits []Booked, wStart, wEnd time.Time) bool {
	for _, v := range visits {
		if v.Start.Before(wEnd) && wStart.Before(v.End) {
			continue
		}
		t, _ := rules.Travel.Between(v.Zone)
		before, after := rules.BufferBefore, rules.BufferAfter
		if !v.Other {
			before, after = before+rules.BufferAfter, after+rules.BufferBefore
		}
		if !v.End.After(wStart) { // v is earlier
			_, clear := occupied(v)
			if !clear.Add(t + before).Before(wEnd) {
				return false
			}
			continue
		}
		// v is later: the candidate is clear at wEnd + Length.
		clear := wEnd.Add(rules.Length + after + t)
		if v.Window && !clear.Before(v.End) {
			return false
		}
		if !v.Window && clear.After(v.Start) {
			return false
		}
	}
	return true
}
