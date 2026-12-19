package booking

import (
	"context"
	"fmt"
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
	return s.open(ctx, cfg, et, zone, 0, from, to, now)
}

// OpenForMove returns the slots booking b could be moved to: its own place
// is freed and travel is counted from its address's zone, as Reschedule does.
func (s *Service) OpenForMove(ctx context.Context, b Booking, from, to, now time.Time) ([]slots.Slot, error) {
	cfg, et, err := s.eventType(b.EventType)
	if err != nil {
		return nil, err
	}
	return s.open(ctx, cfg, et, b.Zone, b.ID, from, to, now)
}

func (s *Service) open(ctx context.Context, cfg *config.Config, et *config.EventType, zone string, skip int64,
	from, to, now time.Time) ([]slots.Slot, error) {
	lo, hi := lookRange(et, from, to)
	external, err := s.externalBusy(ctx, lo, hi)
	if err != nil {
		return nil, err
	}
	existing, err := s.Store.ConfirmedOverlapping(ctx, lo, hi)
	if err != nil {
		return nil, err
	}
	busy, booked := s.split(et, existing, skip)
	return slots.Open(rulesFor(cfg, et, zone), append(busy, external...), booked, now, from, to), nil
}

// rulesFor is et's slot rules, with travel time when et is a visit and the
// candidate is in zone ("" when unknown).
func rulesFor(cfg *config.Config, et *config.EventType, zone string) slots.Rules {
	r := et.SlotRules()
	r.BusinessZone, r.Overrides = cfg.Business.Location, cfg.OverrideHours()
	if et.NeedsAddress {
		r.Travel = &slots.Travel{Zone: zone, Buffer: et.TravelBuffer, Table: cfg.Service.TravelTime}
	}
	return r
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
// candidate in zone.
func (s *Service) offered(ctx context.Context, tx *store.Tx, cfg *config.Config, et *config.EventType, zone string,
	start, now time.Time, external []slots.Interval, skip int64) (slots.Slot, bool, error) {
	lo, hi := lookRange(et, start, start.Add(time.Minute))
	existing, err := tx.ConfirmedOverlapping(ctx, lo, hi)
	if err != nil {
		return slots.Slot{}, false, err
	}
	busy, booked := s.split(et, existing, skip)
	for _, sl := range slots.Open(rulesFor(cfg, et, zone), append(busy, external...), booked, now, start, start.Add(time.Minute)) {
		if sl.Start.Equal(start) {
			return sl, true, nil
		}
	}
	return slots.Slot{}, false, nil
}
