package slots

import (
	"sort"
	"time"
)

// mergeIntervals normalizes intervals to UTC, drops empty/inverted ones, and
// merges overlapping or touching intervals into a sorted slice.
func mergeIntervals(in []Interval) []Interval {
	if len(in) == 0 {
		return nil
	}
	valid := make([]Interval, 0, len(in))
	for _, iv := range in {
		s, e := iv.Start.UTC(), iv.End.UTC()
		if e.After(s) {
			valid = append(valid, Interval{Start: s, End: e})
		}
	}
	if len(valid) == 0 {
		return nil
	}
	sort.Slice(valid, func(i, j int) bool {
		if valid[i].Start.Equal(valid[j].Start) {
			return valid[i].End.Before(valid[j].End)
		}
		return valid[i].Start.Before(valid[j].Start)
	})
	merged := valid[:1]
	for _, iv := range valid[1:] {
		last := &merged[len(merged)-1]
		if !iv.Start.After(last.End) {
			if iv.End.After(last.End) {
				last.End = iv.End
			}
		} else {
			merged = append(merged, iv)
		}
	}
	return merged
}

// overlapsAny reports whether [start, end) overlaps any interval in a sorted,
// merged slice of intervals. Touching endpoints do not overlap.
func overlapsAny(merged []Interval, start, end time.Time) bool {
	if !end.After(start) || len(merged) == 0 {
		return false
	}
	// First interval whose End is strictly after start.
	idx := sort.Search(len(merged), func(i int) bool {
		return merged[i].End.After(start)
	})
	return idx < len(merged) && merged[idx].Start.Before(end)
}

// hasFreeStretch reports whether there is at least one job start t in
// [winStart, winEnd) such that [t-bufBefore, t+length+bufAfter) overlaps no
// interval in busy (which must be sorted and merged).
func hasFreeStretch(busy []Interval, winStart, winEnd time.Time, length, bufBefore, bufAfter time.Duration) bool {
	if !winEnd.After(winStart) || length <= 0 {
		return false
	}
	need := bufBefore + length + bufAfter
	cursor := winStart.Add(-bufBefore)
	limit := winEnd.Add(-bufBefore) // t < winEnd  <=>  t-bufBefore < limit

	for _, iv := range busy {
		if !iv.End.After(cursor) {
			continue
		}
		if iv.Start.After(cursor) {
			if cursor.Before(limit) && !iv.Start.Before(cursor.Add(need)) {
				return true
			}
		}
		if iv.End.After(cursor) {
			cursor = iv.End
		}
		if !cursor.Before(limit) {
			return false
		}
	}
	return cursor.Before(limit)
}

// wallKey packs a local calendar minute into a comparable integer for DST gap search.
type wallKey struct {
	y int
	m time.Month
	d int
	h int
	n int
}

func (a wallKey) less(b wallKey) bool {
	if a.y != b.y {
		return a.y < b.y
	}
	if a.m != b.m {
		return a.m < b.m
	}
	if a.d != b.d {
		return a.d < b.d
	}
	if a.h != b.h {
		return a.h < b.h
	}
	return a.n < b.n
}

func targetWall(y int, m time.Month, d int, tod TimeOfDay) wallKey {
	if tod == 24*60 {
		next := time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC)
		return wallKey{next.Year(), next.Month(), next.Day(), 0, 0}
	}
	return wallKey{y, m, d, int(tod) / 60, int(tod) % 60}
}

// resolveLocalExact converts a local wall-clock time on (y, m, d) to UTC.
// Returns false if that local wall-clock time does not exist (spring-forward gap).
// For a repeated local hour (fall back), Go's time.Date returns the earlier instant.
func resolveLocalExact(y int, m time.Month, d int, tod TimeOfDay, loc *time.Location) (time.Time, bool) {
	w := targetWall(y, m, d, tod)
	t := time.Date(w.y, w.m, w.d, w.h, w.n, 0, 0, loc)
	if t.Year() != w.y || t.Month() != w.m || t.Day() != w.d || t.Hour() != w.h || t.Minute() != w.n {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// resolveLocalCeiling converts a local wall-clock time on (y, m, d) to UTC.
// If the local time falls inside a spring-forward gap, it returns the first
// real UTC instant whose local wall-clock time is at or after the target.
func resolveLocalCeiling(y int, m time.Month, d int, tod TimeOfDay, loc *time.Location) time.Time {
	if u, ok := resolveLocalExact(y, m, d, tod, loc); ok {
		return u
	}
	w := targetWall(y, m, d, tod)
	approx := time.Date(w.y, w.m, w.d, w.h, w.n, 0, 0, loc).UTC().Truncate(time.Minute)
	// Binary search minute-by-minute across [approx-3h, approx+3h] for the DST transition.
	lo := approx.Add(-3 * time.Hour)
	hi := approx.Add(3 * time.Hour)
	mins := int(hi.Sub(lo) / time.Minute)
	offset := sort.Search(mins, func(i int) bool {
		lt := lo.Add(time.Duration(i) * time.Minute).In(loc)
		cur := wallKey{lt.Year(), lt.Month(), lt.Day(), lt.Hour(), lt.Minute()}
		return !cur.less(w)
	})
	return lo.Add(time.Duration(offset) * time.Minute)
}
