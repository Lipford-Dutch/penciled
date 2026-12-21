package booking

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Open returns the open slots of event type slug starting in [from, to), as
// seen at now: weekly rules minus this type's bookings, other types'
// bookings and external busy time. For a visit type travel uses the flat
// buffer, since the visitor's postal code is not known; see OpenFor.
func (s *Service) Open(ctx context.Context, slug string, from, to, now time.Time) ([]slots.Slot, error) {
	return s.OpenFor(ctx, slug, "", from, to, now)
}

// OpenFor is Open for a visitor at postal. For a visit type a postal code
// outside the service area is an *OutsideAreaError; one in a zone makes
// travel come from the zone table. Other types ignore postal.
func (s *Service) OpenFor(ctx context.Context, slug, postal string, from, to, now time.Time) ([]slots.Slot, error) {
	return s.OpenForCrew(ctx, slug, postal, "", from, to, now)
}

// OpenForCrew is OpenFor restricted to a single crew when crewSlug is non-empty.
func (s *Service) OpenForCrew(ctx context.Context, slug, postal, crewSlug string, from, to, now time.Time) ([]slots.Slot, error) {
	cfg, et, err := s.eventType(slug)
	if err != nil {
		return nil, err
	}
	zone := ""
	if et.NeedsAddress && strings.TrimSpace(postal) != "" {
		if zone, err = areaZone(cfg, postal); err != nil {
			return nil, err
		}
	}
	crewSlug = strings.TrimSpace(crewSlug)
	if crewSlug != "" {
		if !cfg.HasCrews() {
			return nil, &ValidationError{Field: "crew_slug", Msg: "no crews are configured"}
		}
		if !isEligibleCrew(cfg, et, crewSlug) {
			return nil, &ValidationError{Field: "crew_slug", Msg: fmt.Sprintf("crew %q is not available for %s", crewSlug, et.Slug)}
		}
	}
	return s.open(ctx, cfg, et, zone, crewSlug, 0, from, to, now)
}

// OpenForMove returns the slots booking b could be moved to: its own place
// is freed and travel is counted from its address's zone, as Reschedule does.
func (s *Service) OpenForMove(ctx context.Context, b Booking, from, to, now time.Time) ([]slots.Slot, error) {
	cfg, et, err := s.eventType(b.EventType)
	if err != nil {
		return nil, err
	}
	return s.open(ctx, cfg, et, b.Zone, "", b.ID, from, to, now)
}

func (s *Service) open(ctx context.Context, cfg *config.Config, et *config.EventType, zone, crewSlug string, skip int64,
	from, to, now time.Time) ([]slots.Slot, error) {
	lo, hi := lookRange(et, from, to)
	if !cfg.HasCrews() {
		external, err := s.externalBusy(ctx, lo, hi)
		if err != nil {
			return nil, err
		}
		existing, err := s.Store.ConfirmedOverlapping(ctx, lo, hi)
		if err != nil {
			return nil, err
		}
		busy, booked := s.split(et, existing, skip)
		return slots.Open(rulesFor(cfg, et, zone, from, to), append(busy, external...), booked, now, from, to), nil
	}

	eligible := cfg.EligibleCrews(et)
	if crewSlug != "" {
		var filtered []config.Crew
		for _, cr := range eligible {
			if cr.Slug == crewSlug {
				filtered = append(filtered, cr)
			}
		}
		eligible = filtered
	}
	if len(eligible) == 0 {
		return []slots.Slot{}, nil
	}
	existing, err := s.Store.ConfirmedOverlapping(ctx, lo, hi)
	if err != nil {
		return nil, err
	}

	byStart := map[time.Time]slots.Slot{}
	var lastErr error
	okCrews := 0
	for _, cr := range eligible {
		external, err := s.externalBusyForCrew(ctx, cr.Slug, lo, hi)
		if err != nil {
			lastErr = err
			continue
		}
		okCrews++
		busy, booked := s.splitForCrew(et, existing, cr.Slug, skip)
		crewSlots := slots.Open(rulesForCrew(cfg, et, cr, zone, from, to), append(busy, external...), booked, now, from, to)
		for _, sl := range crewSlots {
			if prev, exists := byStart[sl.Start]; exists {
				if sl.Kind == slots.KindWindow {
					prev.CapacityLeft += sl.CapacityLeft
					byStart[sl.Start] = prev
				}
			} else {
				byStart[sl.Start] = sl
			}
		}
	}
	if okCrews == 0 && lastErr != nil {
		return nil, lastErr
	}
	out := make([]slots.Slot, 0, len(byStart))
	for _, sl := range byStart {
		out = append(out, sl)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Start.Equal(out[j].Start) {
			return out[i].End.Before(out[j].End)
		}
		return out[i].Start.Before(out[j].Start)
	})
	return out, nil
}

// rulesFor is et's slot rules, with national holidays, shop date overrides,
// and travel time when et is a visit and the candidate is in zone ("" when
// unknown). Explicit shop overrides win over national holidays.
func rulesFor(cfg *config.Config, et *config.EventType, zone string, from, to time.Time) slots.Rules {
	r := et.SlotRules()
	r.BusinessZone = cfg.Business.Location
	overrides := holidayOverrides(cfg.Business.Holidays, from, to, cfg.Business.Location)
	shopOverrides := cfg.OverrideHours()
	if len(shopOverrides) > 0 {
		if overrides == nil {
			overrides = make(map[string][]slots.TimeRange, len(shopOverrides))
		}
		for date, ranges := range shopOverrides {
			overrides[date] = ranges
		}
	}
	r.Overrides = overrides
	if et.NeedsAddress {
		r.Travel = &slots.Travel{Zone: zone, Buffer: et.TravelBuffer, Table: cfg.Service.TravelTime}
	}
	return r
}

// rulesForCrew returns et's slot rules adjusted for crew cr: if cr defines its
// own weekly hours they are intersected with et's weekly hours, and cr's date
// overrides are intersected with shop overrides (including national holidays).
func rulesForCrew(cfg *config.Config, et *config.EventType, cr config.Crew, zone string, from, to time.Time) slots.Rules {
	r := rulesFor(cfg, et, zone, from, to)
	if cr.HasHours {
		r.Hours = slots.IntersectHours(r.Hours, cr.SlotHours())
	}
	if len(cr.Overrides) > 0 {
		if r.Overrides == nil {
			r.Overrides = make(map[string][]slots.TimeRange, len(cr.Overrides))
		}
		for _, o := range cr.Overrides {
			if shopRanges, exists := r.Overrides[o.Date]; exists {
				r.Overrides[o.Date] = slots.IntersectRanges(shopRanges, o.Ranges())
			} else {
				r.Overrides[o.Date] = o.Ranges()
			}
		}
	}
	return r
}

// splitForCrew splits all existing bookings for crewSlug: bookings on crewSlug
// (or legacy unassigned) are passed to split as usual, and bookings of et on
// other crews are added with OtherCrew=true so daily_cap counts across every
// crew.
func (s *Service) splitForCrew(et *config.EventType, existing []store.Booking, crewSlug string, skip int64) ([]slots.Interval, []slots.Booked) {
	crewExisting := bookingsForCrew(existing, crewSlug)
	busy, booked := s.split(et, crewExisting, skip)
	for _, b := range existing {
		if b.ID == skip || b.CrewSlug == "" || b.CrewSlug == crewSlug {
			continue
		}
		if b.EventType == et.Slug {
			booked = append(booked, slots.Booked{Start: b.Start, End: b.End, OtherCrew: true})
		}
	}
	return busy, booked
}

// bookingsForCrew returns bookings that block crewSlug: those assigned to
// crewSlug plus any legacy unassigned bookings (CrewSlug == "").
func bookingsForCrew(all []store.Booking, crewSlug string) []store.Booking {
	out := make([]store.Booking, 0, len(all))
	for _, b := range all {
		if b.CrewSlug == "" || b.CrewSlug == crewSlug {
			out = append(out, b)
		}
	}
	return out
}

func isEligibleCrew(cfg *config.Config, et *config.EventType, crewSlug string) bool {
	for _, cr := range cfg.EligibleCrews(et) {
		if cr.Slug == crewSlug {
			return true
		}
	}
	return false
}

// lookRange widens [from, to) to every instant whose bookings can affect a
// slot in it: a whole local day either side for the daily cap, plus the
// length and buffers of a job, and another two days for travel to a visit.
func lookRange(et *config.EventType, from, to time.Time) (time.Time, time.Time) {
	pad := 48*time.Hour + et.Length + et.BufferBefore + et.BufferAfter
	if et.NeedsAddress {
		pad += 48 * time.Hour
	}
	return from.Add(-pad), to.Add(pad)
}

// externalBusy collects busy time from every registered BusySource. A
// source that cannot answer makes the result ErrUnavailable, wrapping why.
func (s *Service) externalBusy(ctx context.Context, from, to time.Time) ([]slots.Interval, error) {
	var out []slots.Interval
	for _, src := range s.Busy {
		iv, err := src.Busy(ctx, from, to)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		out = append(out, iv...)
	}
	return out, nil
}

// externalBusyForCrew collects busy time for crewSlug from every registered
// BusySource, using CrewBusySource when implemented.
func (s *Service) externalBusyForCrew(ctx context.Context, crewSlug string, from, to time.Time) ([]slots.Interval, error) {
	var out []slots.Interval
	for _, src := range s.Busy {
		var iv []slots.Interval
		var err error
		if cs, ok := src.(CrewBusySource); ok {
			iv, err = cs.BusyForCrew(ctx, crewSlug, from, to)
		} else {
			iv, err = src.Busy(ctx, from, to)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		out = append(out, iv...)
	}
	return out, nil
}

// split turns stored bookings into engine input: this type's bookings are
// booked, every other type's are busy for their stored [start, end). For a
// visit type, other types' visits are also passed as booked (Other) so
// travel to and from them counts. The booking with id skip (a booking being
// rescheduled) is left out.
func (s *Service) split(et *config.EventType, existing []store.Booking, skip int64) ([]slots.Interval, []slots.Booked) {
	var lengths map[string]time.Duration
	if et.NeedsAddress {
		lengths = s.typeLengths()
	}
	var busy []slots.Interval
	var booked []slots.Booked
	for _, b := range existing {
		if b.ID == skip {
			continue
		}
		v := slots.Booked{Start: b.Start, End: b.End, Visit: b.HasAddress(), Zone: b.Zone, Window: b.Kind == "window"}
		if b.EventType == et.Slug {
			v.Length = et.Length
			booked = append(booked, v)
			continue
		}
		busy = append(busy, slots.Interval{Start: b.Start, End: b.End})
		if et.NeedsAddress && v.Visit {
			v.Other, v.Length = true, lengths[b.EventType]
			booked = append(booked, v)
		}
	}
	return busy, booked
}

// typeLengths maps each event type's slug to its length. A folder with a
// broken file gives an empty map: those jobs then count only their stored
// times, and penciled check names the file.
func (s *Service) typeLengths() map[string]time.Duration {
	out := map[string]time.Duration{}
	_, types, _ := config.Load(s.DataDir)
	for _, t := range types {
		out[t.Slug] = t.Length
	}
	return out
}

// offered reports the open slot that starts exactly at start, if any, for a
// candidate in zone (single-crew mode).
func (s *Service) offered(ctx context.Context, tx *store.Tx, cfg *config.Config, et *config.EventType, zone string,
	start, now time.Time, external []slots.Interval, skip int64) (slots.Slot, bool, error) {
	lo, hi := lookRange(et, start, start.Add(time.Minute))
	existing, err := tx.ConfirmedOverlapping(ctx, lo, hi)
	if err != nil {
		return slots.Slot{}, false, err
	}
	busy, booked := s.split(et, existing, skip)
	for _, sl := range slots.Open(rulesFor(cfg, et, zone, start, start.Add(time.Minute)), append(busy, external...), booked, now, start, start.Add(time.Minute)) {
		if sl.Start.Equal(start) {
			return sl, true, nil
		}
	}
	return slots.Slot{}, false, nil
}

// offeredForCrew reports the open slot starting at start for crew cr given
// preloaded existing bookings and crew-scoped external busy intervals.
func (s *Service) offeredForCrew(cfg *config.Config, et *config.EventType, cr config.Crew, zone string,
	start, now time.Time, existing []store.Booking, external []slots.Interval, skip int64) (slots.Slot, bool) {
	busy, booked := s.splitForCrew(et, existing, cr.Slug, skip)
	for _, sl := range slots.Open(rulesForCrew(cfg, et, cr, zone, start, start.Add(time.Minute)), append(busy, external...), booked, now, start, start.Add(time.Minute)) {
		if sl.Start.Equal(start) {
			return sl, true
		}
	}
	return slots.Slot{}, false
}
