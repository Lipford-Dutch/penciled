package slots

import (
	"sort"
	"time"
)

// Kind distinguishes exact-start slots from arrival windows.
type Kind string

const (
	KindExact  Kind = "exact"
	KindWindow Kind = "window"
)

// TimeOfDay is a local wall-clock time as minutes since midnight (0..1440).
// 1440 represents 24:00 (end of day).
type TimeOfDay int

// TimeRange is a local half-open wall-clock range [Start, End).
type TimeRange struct {
	Start TimeOfDay
	End   TimeOfDay
}

// WindowRule defines one arrival window on a window-kind event type.
type WindowRule struct {
	Start    TimeOfDay
	End      TimeOfDay
	Capacity int
	Days     []time.Weekday // empty means every weekday that has hours
}

// Rules holds the scheduling rules for one event type.
type Rules struct {
	BusinessZone  *time.Location
	Overrides     map[string][]TimeRange // business date, empty for a day off
	Kind          Kind
	Location      *time.Location
	Length        time.Duration
	Step          time.Duration // exact only; defaults to Length if <= 0
	BufferBefore  time.Duration
	BufferAfter   time.Duration
	MinimumNotice time.Duration
	HowFarAhead   int // whole days; 0 means no horizon limit
	DailyCap      int // 0 means no cap
	Enabled       bool
	Hours         [7][]TimeRange // indexed by time.Weekday (Sunday=0..Saturday=6)
	Windows       []WindowRule
	Travel        *Travel // nil: not a visit to an address, no travel time
}

// Interval is a half-open UTC time interval [Start, End).
type Interval struct {
	Start time.Time
	End   time.Time
}

// Booked is an existing booking. Without Other it is one of this event
// type's own bookings; the travel fields matter only when Rules.Travel is set.
type Booked struct {
	Start time.Time
	End   time.Time

	Visit     bool          // a job at the customer's address, so travel applies
	Zone      string        // the visit's zone; "" when its postal code is in none
	Window    bool          // Start and End are the edges of an arrival window
	Length    time.Duration // time on site of a window booking
	Other     bool          // another event type's visit: counted for travel only
	OtherCrew bool          // this event type's booking on another crew: counted for daily_cap only
}

// Slot is an open bookable slot returned by Open.
type Slot struct {
	Start        time.Time // UTC
	End          time.Time // UTC
	Kind         Kind
	CapacityLeft int // > 0 for window slots, 0 for exact slots
}

type localDate struct {
	y int
	m time.Month
	d int
}

// Open computes all open slots for rules within [from, to) given external busy
// intervals, existing bookings for this event type, and the caller's clock now.
// Results are in UTC, sorted by Start, and unique by Start.
func Open(rules Rules, busy []Interval, booked []Booked, now, from, to time.Time) []Slot {
	if !rules.Enabled || rules.Location == nil || rules.Length <= 0 {
		return []Slot{}
	}
	nowUTC := now.UTC()
	fromUTC := from.UTC()
	toUTC := to.UTC()
	if !toUTC.After(fromUTC) {
		return []Slot{}
	}

	earliest := nowUTC.Add(rules.MinimumNotice)
	var hasHorizon bool
	var horizon time.Time
	if rules.HowFarAhead > 0 {
		hasHorizon = true
		horizon = nowUTC.Add(time.Duration(rules.HowFarAhead) * 24 * time.Hour)
	}

	// Count this type's bookings per local calendar date for daily_cap.
	// Other types' visits only take part in travel time.
	bookedPerDay := make(map[localDate]int, len(booked))
	bookedUTC := make([]Booked, 0, len(booked))
	var visits []Booked
	for _, b := range booked {
		b.Start, b.End = b.Start.UTC(), b.End.UTC()
		if b.OtherCrew {
			lt := b.Start.In(rules.Location)
			bookedPerDay[localDate{lt.Year(), lt.Month(), lt.Day()}]++
			continue
		}
		if rules.Travel != nil && b.Visit {
			visits = append(visits, b)
		}
		if b.Other {
			continue
		}
		bookedUTC = append(bookedUTC, Booked{Start: b.Start, End: b.End})
		lt := b.Start.In(rules.Location)
		bookedPerDay[localDate{lt.Year(), lt.Month(), lt.Day()}]++
	}

	// Iterate local dates from one day before fromLocal through one day after
	// toLocal so timezone/DST boundaries never miss a valid slot.
	fromLoc := fromUTC.In(rules.Location)
	toLoc := toUTC.In(rules.Location)
	startDay := time.Date(fromLoc.Year(), fromLoc.Month(), fromLoc.Day()-1, 0, 0, 0, 0, time.UTC)
	endDay := time.Date(toLoc.Year(), toLoc.Month(), toLoc.Day()+1, 0, 0, 0, 0, time.UTC)

	// Business and event dates can differ by two days across the date line.
	if len(rules.Overrides) > 0 && rules.BusinessZone != rules.Location {
		startDay = startDay.AddDate(0, 0, -1)
		endDay = endDay.AddDate(0, 0, 1)
	}
	var out []Slot
	switch rules.Kind {
	case KindExact:
		out = openExact(rules, busy, bookedUTC, visits, bookedPerDay, startDay, endDay, fromUTC, toUTC, earliest, horizon, hasHorizon)
	case KindWindow:
		out = openWindow(rules, busy, bookedUTC, visits, bookedPerDay, startDay, endDay, fromUTC, toUTC, earliest, horizon, hasHorizon)
	default:
		return []Slot{}
	}

	return sortAndDedupe(out)
}

func openExact(
	rules Rules,
	busy []Interval,
	booked []Booked,
	visits []Booked,
	bookedPerDay map[localDate]int,
	startDay, endDay time.Time,
	fromUTC, toUTC, earliest, horizon time.Time,
	hasHorizon bool,
) []Slot {
	step := rules.Step
	if step <= 0 {
		step = rules.Length
	}

	// Combine external busy intervals and padded booked jobs.
	blocked := make([]Interval, 0, len(busy)+len(booked))
	blocked = append(blocked, busy...)
	for _, b := range booked {
		blocked = append(blocked, Interval{
			Start: b.Start.Add(-rules.BufferBefore),
			End:   b.End.Add(rules.BufferAfter),
		})
	}
	blocked = append(blocked, travelBlocks(rules, visits)...)
	merged := mergeIntervals(blocked)

	var out []Slot
	for day := startDay; !day.After(endDay); day = day.AddDate(0, 0, 1) {
		for _, span := range rules.workingHours(day) {
			for cand := span.Start; !cand.Add(rules.Length).After(span.End); cand = cand.Add(step) {
				if !span.custom && rules.overridden(cand, cand.Add(rules.Length)) {
					continue
				}
				if rules.DailyCap > 0 {
					local := cand.In(rules.Location)
					if bookedPerDay[localDate{local.Year(), local.Month(), local.Day()}] >= rules.DailyCap {
						continue
					}
				}
				if cand.Before(fromUTC) || !cand.Before(toUTC) {
					continue
				}
				if cand.Before(earliest) {
					continue
				}
				if hasHorizon && !cand.Before(horizon) {
					continue
				}
				padStart := cand.Add(-rules.BufferBefore)
				padEnd := cand.Add(rules.Length + rules.BufferAfter)
				if overlapsAny(merged, padStart, padEnd) {
					continue
				}
				out = append(out, Slot{
					Start: cand,
					End:   cand.Add(rules.Length),
					Kind:  KindExact,
				})
			}
		}
	}
	return out
}

func openWindow(
	rules Rules,
	busy []Interval,
	booked []Booked,
	visits []Booked,
	bookedPerDay map[localDate]int,
	startDay, endDay time.Time,
	fromUTC, toUTC, earliest, horizon time.Time,
	hasHorizon bool,
) []Slot {
	mergedBusy := mergeIntervals(busy)

	var out []Slot
	for day := startDay; !day.After(endDay); day = day.AddDate(0, 0, 1) {
		y, m, d := day.Year(), day.Month(), day.Day()
		if rules.DailyCap > 0 && bookedPerDay[localDate{y, m, d}] >= rules.DailyCap {
			continue
		}
		wd := day.Weekday()
		for _, w := range rules.Windows {
			wStart, ok1 := resolveLocalExact(y, m, d, w.Start, rules.Location)
			wEnd, ok2 := resolveLocalExact(y, m, d, w.End, rules.Location)
			if !ok1 || !ok2 || !wEnd.After(wStart) {
				continue
			}
			if !rules.windowAllowed(w, wd, wStart, wEnd) {
				continue
			}
			if wStart.Before(fromUTC) || !wStart.Before(toUTC) {
				continue
			}
			if wStart.Before(earliest) {
				continue
			}
			if hasHorizon && !wStart.Before(horizon) {
				continue
			}
			used := 0
			for _, b := range booked {
				if !b.Start.Before(wStart) && b.Start.Before(wEnd) {
					used++
				}
			}
			capLeft := w.Capacity - used
			if capLeft <= 0 {
				continue
			}
			if !travelFits(rules, visits, wStart, wEnd) {
				continue
			}
			if !hasFreeStretch(mergedBusy, wStart, wEnd, rules.Length, rules.BufferBefore, rules.BufferAfter) {
				continue
			}
			out = append(out, Slot{
				Start:        wStart,
				End:          wEnd,
				Kind:         KindWindow,
				CapacityLeft: capLeft,
			})
		}
	}
	return out
}

func sortAndDedupe(in []Slot) []Slot {
	if len(in) == 0 {
		return []Slot{}
	}
	sort.Slice(in, func(i, j int) bool {
		if in[i].Start.Equal(in[j].Start) {
			return in[i].End.Before(in[j].End)
		}
		return in[i].Start.Before(in[j].Start)
	})
	out := in[:1]
	for _, s := range in[1:] {
		if s.Start.Equal(out[len(out)-1].Start) {
			continue
		}
		out = append(out, s)
	}
	return out
}
