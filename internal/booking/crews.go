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

// fetchCrewBusy loads external busy intervals for each candidate crew before
// taking the SQLite write lock. If every candidate fails, the last error is
// returned; otherwise failed crews are recorded in errs and skipped inside
// the transaction (fail-closed per crew).
func (s *Service) fetchCrewBusy(ctx context.Context, candidates []config.Crew, lo, hi time.Time) (map[string][]slots.Interval, map[string]error, error) {
	ext := make(map[string][]slots.Interval, len(candidates))
	errs := make(map[string]error)
	var lastErr error
	okCount := 0
	for _, cr := range candidates {
		iv, err := s.externalBusyForCrew(ctx, cr.Slug, lo, hi)
		if err != nil {
			errs[cr.Slug] = err
			lastErr = err
			continue
		}
		ext[cr.Slug] = iv
		okCount++
	}
	if okCount == 0 && lastErr != nil {
		return nil, nil, lastErr
	}
	return ext, errs, nil
}

// pickCrewSlot finds a free crew for start among candidates inside tx.
// When preferCrew is non-empty and free, it is chosen first (keeping a
// rescheduled booking on its current crew when possible). Otherwise the
// free crew with the fewest confirmed bookings on that local day wins,
// breaking ties by config order.
func (s *Service) pickCrewSlot(
	ctx context.Context,
	tx *store.Tx,
	cfg *config.Config,
	et *config.EventType,
	candidates []config.Crew,
	zone string,
	start, now time.Time,
	crewExternal map[string][]slots.Interval,
	crewBusyErr map[string]error,
	skip int64,
	preferCrew string,
) (slots.Slot, string, bool, error) {
	lo, hi := lookRange(et, start, start.Add(time.Minute))
	existing, err := tx.ConfirmedOverlapping(ctx, lo, hi)
	if err != nil {
		return slots.Slot{}, "", false, err
	}

	loc := et.Location
	if loc == nil {
		loc = cfg.Business.Location
	}
	dayLocal := start.In(loc)
	dayY, dayM, dayD := dayLocal.Year(), dayLocal.Month(), dayLocal.Day()

	countOnDay := func(crewSlug string) int {
		n := 0
		for _, b := range existing {
			if b.ID == skip || b.CrewSlug != crewSlug {
				continue
			}
			lt := b.Start.In(loc)
			if lt.Year() == dayY && lt.Month() == dayM && lt.Day() == dayD {
				n++
			}
		}
		return n
	}

	var bestSlot slots.Slot
	bestCrew := ""
	bestLoad := -1
	for _, cr := range candidates {
		if crewBusyErr[cr.Slug] != nil {
			continue
		}
		sl, ok := s.offeredForCrew(cfg, et, cr, zone, start, now, existing, crewExternal[cr.Slug], skip)
		if !ok {
			continue
		}
		if preferCrew != "" && cr.Slug == preferCrew {
			return sl, cr.Slug, true, nil
		}
		load := countOnDay(cr.Slug)
		if bestCrew == "" || load < bestLoad {
			bestSlot = sl
			bestCrew = cr.Slug
			bestLoad = load
		}
	}
	if bestCrew == "" {
		return slots.Slot{}, "", false, nil
	}
	return bestSlot, bestCrew, true, nil
}

// ReassignCrew moves a confirmed booking to crewSlug if that crew is active,
// eligible for the booking's event type, and has no overlapping booking or
// external calendar busy interval. It does not re-send customer emails.
func (s *Service) ReassignCrew(ctx context.Context, id int64, crewSlug string, now time.Time) (Booking, error) {
	crewSlug = strings.TrimSpace(crewSlug)
	cur, err := s.Get(ctx, ByID(id))
	if err != nil {
		return Booking{}, err
	}
	if cur.Status != StatusConfirmed {
		return Booking{}, &ValidationError{Field: "booking", Msg: "is cancelled"}
	}
	cfg, et, err := s.eventType(cur.EventType)
	if err != nil {
		return Booking{}, err
	}
	if !cfg.HasCrews() {
		return Booking{}, &ValidationError{Field: "crew_slug", Msg: "no crews are configured"}
	}
	if !isEligibleCrew(cfg, et, crewSlug) {
		return Booking{}, &ValidationError{Field: "crew_slug", Msg: fmt.Sprintf("crew %q is not available for %s", crewSlug, et.Slug)}
	}
	if cur.CrewSlug == crewSlug {
		return cur, nil
	}

	padStart := cur.Start.Add(-et.BufferBefore)
	padEnd := cur.End.Add(et.BufferAfter)
	external, err := s.externalBusyForCrew(ctx, crewSlug, padStart, padEnd)
	if err != nil {
		return Booking{}, err
	}

	var updated Booking
	err = s.Store.WithTx(ctx, func(tx *store.Tx) error {
		old, err := tx.ByID(ctx, id)
		if err != nil {
			if err == store.ErrNoBooking {
				return ByID(id).notFound()
			}
			return err
		}
		if old.Status != StatusConfirmed {
			return &ValidationError{Field: "booking", Msg: "is cancelled"}
		}
		if old.CrewSlug == crewSlug {
			updated = old
			return nil
		}
		for _, iv := range external {
			if iv.Start.Before(padEnd) && iv.End.After(padStart) {
				return ErrSlotTaken
			}
		}
		overlapping, err := tx.ConfirmedOverlapping(ctx, padStart, padEnd)
		if err != nil {
			return err
		}
		for _, other := range bookingsForCrew(overlapping, crewSlug) {
			if other.ID == old.ID {
				continue
			}
			// For exact slots or another event type, overlap with the padded span conflicts.
			if other.EventType != et.Slug || et.Kind != "window" {
				if other.Start.Before(padEnd) && other.End.After(padStart) {
					return ErrSlotTaken
				}
			}
		}
		updated = old
		updated.CrewSlug = crewSlug
		updated.ChangedBy = store.ChangedByOwner
		updated.UpdatedAt = now.UTC()
		return tx.Update(ctx, updated)
	})
	if err != nil {
		return Booking{}, err
	}
	return updated, nil
}
