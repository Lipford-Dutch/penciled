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
// eligible for the booking's event type, and passes the same availability rules
// as booking (hours, overrides, holidays, window capacity, daily cap, travel,
// buffers, and external calendars). It queues a calendar update and a
// booking.reassigned webhook, and does not re-send customer emails.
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
	cr := cfg.CrewBySlug(crewSlug)

	lo, hi := lookRange(et, cur.Start, cur.Start.Add(time.Minute))
	external, err := s.externalBusyForCrew(ctx, crewSlug, lo, hi)
	if err != nil {
		return Booking{}, err
	}

	// Existing confirmed appointments may be reassigned even inside the
	// minimum-notice or horizon window, while all crew availability rules apply.
	etCheck := *et
	etCheck.MinimumNotice = 0
	etCheck.HowFarAhead = 0

	var prev, updated Booking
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
		existing, err := tx.ConfirmedOverlapping(ctx, lo, hi)
		if err != nil {
			return err
		}
		if _, ok := s.offeredForCrew(cfg, &etCheck, *cr, old.Zone, old.Start, now, existing, external, old.ID); !ok {
			return &ReassignError{Reason: s.reassignReason(cfg, &etCheck, *cr, old, existing, external, now)}
		}
		prev = old
		updated = old
		updated.CrewSlug = crewSlug
		updated.ChangedBy = store.ChangedByOwner
		updated.UpdatedAt = now.UTC()
		if err := tx.Update(ctx, updated); err != nil {
			return err
		}
		for _, n := range s.Notifiers {
			if rn, ok := n.(ReassignTxNotifier); ok {
				if err := rn.OnReassignedTx(ctx, tx, old, updated); err != nil {
					return err
				}
			}
		}
		return tx.EnqueueBooking(ctx, "booking.reassigned", updated)
	})
	if err != nil {
		return Booking{}, err
	}
	if prev.ID != 0 {
		s.notifyReassigned(ctx, prev, updated)
	}
	return updated, nil
}

func (s *Service) notifyReassigned(ctx context.Context, old, updated Booking) {
	nctx := context.WithoutCancel(ctx)
	woke := false
	for _, n := range s.Notifiers {
		if s.AsyncNotify {
			if _, ok := n.(ReassignTxNotifier); ok {
				if !woke && s.WakeNotify != nil {
					s.WakeNotify()
					woke = true
				}
				continue
			}
		}
		if rn, ok := n.(ReassignNotifier); ok {
			if err := rn.Reassigned(nctx, old, updated); err != nil {
				s.logf("penciled: booking %d: reassigned notifier: %v", updated.ID, err)
			}
		}
	}
}

// reassignReason returns a plain-language explanation for why cr could not
// take old after offeredForCrew refused it.
func (s *Service) reassignReason(cfg *config.Config, et *config.EventType, cr config.Crew, old Booking, existing []store.Booking, external []slots.Interval, now time.Time) string {
	r := rulesForCrew(cfg, et, cr, old.Zone, old.Start, old.Start.Add(time.Minute))
	if r.BusinessZone != nil && len(r.Overrides) > 0 {
		d := old.Start.In(r.BusinessZone).Format(time.DateOnly)
		if ranges, ok := r.Overrides[d]; ok && len(ranges) == 0 {
			return fmt.Sprintf("%s is closed on that day.", cr.Name)
		}
	}
	etNoCap := *et
	etNoCap.DailyCap = 0
	if _, ok := s.offeredForCrew(cfg, &etNoCap, cr, old.Zone, old.Start, now, nil, nil, old.ID); !ok {
		return fmt.Sprintf("%s is not working during that time.", cr.Name)
	}
	if et.DailyCap > 0 {
		loc := et.Location
		if loc == nil {
			loc = cfg.Business.Location
		}
		lt := old.Start.In(loc)
		y, m, d := lt.Date()
		dayCount := 0
		for _, b := range existing {
			if b.ID == old.ID || b.EventType != et.Slug {
				continue
			}
			by, bm, bd := b.Start.In(loc).Date()
			if by == y && bm == m && bd == d {
				dayCount++
			}
		}
		if dayCount >= et.DailyCap {
			return "The daily appointment limit for this service has been reached on that day."
		}
	}
	if et.Kind == "window" {
		used := 0
		for _, b := range bookingsForCrew(existing, cr.Slug) {
			if b.ID == old.ID || b.EventType != et.Slug {
				continue
			}
			if !b.Start.Before(old.Start) && b.Start.Before(old.End) {
				used++
			}
		}
		loc := et.Location
		if loc == nil {
			loc = cfg.Business.Location
		}
		stLocal := old.Start.In(loc)
		stMin := config.TimeOfDay(stLocal.Hour()*60 + stLocal.Minute())
		for _, w := range et.Windows {
			if w.Start == stMin && used >= w.Capacity {
				return fmt.Sprintf("That arrival window is full for %s.", cr.Name)
			}
		}
	}
	if et.NeedsAddress {
		etNoTravel := *et
		etNoTravel.NeedsAddress = false
		if _, ok := s.offeredForCrew(cfg, &etNoTravel, cr, "", old.Start, now, existing, external, old.ID); ok {
			return fmt.Sprintf("%s does not have enough travel time between appointments.", cr.Name)
		}
	}
	return fmt.Sprintf("%s is already busy during that time.", cr.Name)
}
