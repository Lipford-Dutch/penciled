package calendar

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"

	"github.com/Lipford-Dutch/penciled/internal/slots"
)

// maxRecurrenceSteps bounds the expansion of one recurring event, so a feed
// with a per-second rule cannot keep a sync busy.
const maxRecurrenceSteps = 200000

// parseICS reads an iCalendar feed and returns the busy time in [from, to)
// in UTC. Cancelled and transparent events are free; recurring events are
// expanded with their EXDATE, RDATE and RECURRENCE-ID overrides; all-day and
// floating times are read in loc. Events whose UID own reports true are
// penciled's own bookings and are left out.
func parseICS(r io.Reader, loc *time.Location, from, to time.Time, own func(uid string) bool) ([]slots.Interval, error) {
	cal, err := ical.NewDecoder(r).Decode()
	if err != nil {
		return nil, fmt.Errorf("not a valid iCalendar feed: %v", err)
	}
	// Overridden occurrences, by UID, keyed by their original start.
	overridden := map[string]map[int64]bool{}
	for _, ev := range cal.Events() {
		rid, ok, err := propTime(ev.Component, ical.PropRecurrenceID, loc)
		if err != nil {
			return nil, eventErr(ev.Component, err)
		}
		if ok {
			uid := uidOf(ev.Component)
			if overridden[uid] == nil {
				overridden[uid] = map[int64]bool{}
			}
			overridden[uid][rid.t.Unix()] = true
		}
	}
	var out []slots.Interval
	for _, ev := range cal.Events() {
		uid := uidOf(ev.Component)
		if own(uid) || !isBusy(ev.Component) {
			continue
		}
		ivs, err := eventBusy(ev.Component, loc, from, to, overridden[uid])
		if err != nil {
			return nil, eventErr(ev.Component, err)
		}
		out = append(out, ivs...)
	}
	return out, nil
}

// eventBusy expands one VEVENT (a series or a single occurrence) into the
// intervals that overlap [from, to). skip holds the starts that an override
// replaces.
func eventBusy(ev *ical.Component, loc *time.Location, from, to time.Time, skip map[int64]bool) ([]slots.Interval, error) {
	start, ok, err := propTime(ev, ical.PropDateTimeStart, loc)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil // RFC 5545 allows a VEVENT without DTSTART only with a METHOD; nothing to block
	}
	sp, err := eventSpan(ev, start, loc)
	if err != nil {
		return nil, err
	}
	starts := []time.Time{start.t}
	if ev.Props.Get(ical.PropRecurrenceID) == nil {
		// Look back far enough to catch an occurrence that began before from.
		lo := from.Add(-sp.dur - time.Duration(sp.days+1)*24*time.Hour)
		if starts, err = recurrences(ev, start, loc, lo, to, skip); err != nil {
			return nil, err
		}
	}
	var out []slots.Interval
	for _, s := range starts {
		e := sp.end(s)
		if e.After(s) && s.Before(to) && e.After(from) {
			out = append(out, slots.Interval{Start: s.UTC(), End: e.UTC()})
		}
	}
	return out, nil
}

// recurrences lists the starts of a series in [lo, hi): DTSTART, the RRULE
// and RDATE instances, less EXDATE and overridden instances.
func recurrences(ev *ical.Component, start icsTime, loc *time.Location, lo, hi time.Time, skip map[int64]bool) ([]time.Time, error) {
	set := map[int64]time.Time{start.t.Unix(): start.t}
	if p := ev.Props.Get(ical.PropRecurrenceRule); p != nil {
		// Parse RRULE in start.t.Location() so date-only and floating UNTIL
		// values are evaluated in the event's local time zone rather than UTC
		// (west of UTC, UTC midnight precedes local midnight and drops the
		// final occurrence).
		opt, err := rrule.StrToROptionInLocation(p.Value, start.t.Location())
		if err != nil {
			return nil, fmt.Errorf("RRULE: %v", err)
		}
		opt.Dtstart = start.t
		rule, err := rrule.NewRRule(*opt)
		if err != nil {
			return nil, fmt.Errorf("RRULE: %v", err)
		}
		next := rule.Iterator()
		for n := 0; ; n++ {
			t, ok := next()
			if !ok || !t.Before(hi) {
				break
			}
			if n >= maxRecurrenceSteps {
				return nil, fmt.Errorf("RRULE: more than %d occurrences before the sync window ends", maxRecurrenceSteps)
			}
			if !t.Before(lo) {
				set[t.Unix()] = t
			}
		}
	}
	rdates, err := propTimes(ev, ical.PropRecurrenceDates, loc)
	if err != nil {
		return nil, err
	}
	for _, r := range rdates {
		set[r.t.Unix()] = r.t
	}
	exdates, err := propTimes(ev, ical.PropExceptionDates, loc)
	if err != nil {
		return nil, err
	}
	for _, x := range exdates {
		delete(set, x.t.Unix())
	}
	out := make([]time.Time, 0, len(set))
	for k, t := range set {
		if !skip[k] {
			out = append(out, t)
		}
	}
	return out, nil
}

// isBusy reports whether an event blocks time: not cancelled, not marked
// transparent (free).
func isBusy(ev *ical.Component) bool {
	status, _ := ev.Props.Text(ical.PropStatus)
	transp, _ := ev.Props.Text(ical.PropTransparency)
	return !strings.EqualFold(strings.TrimSpace(status), "CANCELLED") &&
		!strings.EqualFold(strings.TrimSpace(transp), "TRANSPARENT")
}

func uidOf(ev *ical.Component) string {
	uid, _ := ev.Props.Text(ical.PropUID)
	return strings.TrimSpace(uid)
}

func eventErr(ev *ical.Component, err error) error {
	if uid := uidOf(ev); uid != "" {
		return fmt.Errorf("event %s: %w", uid, err)
	}
	return err
}

// ownUID reports whether a feed UID is one of penciled's own events: either an
// emailed invite UID stored on a booking, or a Google Calendar event id X
// published under "X@google.com".
func ownUID(ids map[string]bool) func(string) bool {
	return func(uid string) bool {
		if ids[uid] {
			return true
		}
		if base, domain, ok := strings.Cut(uid, "@"); ok && strings.EqualFold(domain, "google.com") {
			return ids[base]
		}
		return false
	}
}
