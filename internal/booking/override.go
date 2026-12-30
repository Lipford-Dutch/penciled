package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Conflict is something already in the way of a "Book anyway" time: another
// appointment, or busy time on a calendar.
type Conflict struct {
	Start, End time.Time // zero when the busy time could not be read
	What       string    // "Ann Lee · Intro call", "Busy on a calendar"
}

// overrideSpan is the [start, end) an owner's "Book anyway" request asks for.
func overrideSpan(et *config.EventType, start, end time.Time) (time.Time, time.Time, error) {
	start = start.UTC()
	if start.IsZero() {
		return start, end, &ValidationError{Field: "start", Msg: "must be set"}
	}
	if et.Kind != "window" {
		return start, start.Add(et.Length), nil
	}
	end = end.UTC()
	if !end.After(start) {
		return start, end, &ValidationError{Field: "end", Msg: "must be after the start"}
	}
	if end.Sub(start) > 24*time.Hour {
		return start, end, &ValidationError{Field: "end", Msg: "must be within a day of the start"}
	}
	return start, end, nil
}

// Conflicts lists the appointments and calendar busy time that overlap
// [start, end) for a "Book anyway" of event type slug (start and end as for
// Request.Override). With crews and crewSlug set, only that crew's
// appointments and calendars count. A calendar that cannot be read is listed
// as a conflict with no time.
func (s *Service) Conflicts(ctx context.Context, slug string, start, end time.Time, crewSlug string) ([]Conflict, error) {
	cfg, et, err := s.eventType(slug)
	if err != nil {
		return nil, err
	}
	if start, end, err = overrideSpan(et, start, end); err != nil {
		return nil, err
	}
	crewSlug = strings.TrimSpace(crewSlug)
	existing, err := s.Store.ConfirmedOverlapping(ctx, start, end)
	if err != nil {
		return nil, err
	}
	names := s.typeNames()
	var out []Conflict
	for _, b := range existing {
		if crewSlug != "" && cfg.HasCrews() && b.CrewSlug != crewSlug {
			continue
		}
		name := names[b.EventType]
		if name == "" {
			name = MissingServiceLabel(b.EventType)
		}
		out = append(out, Conflict{Start: b.Start, End: b.End, What: b.Name + " · " + name})
	}
	var busy []Conflict
	if cfg.HasCrews() && crewSlug != "" {
		iv, err := s.externalBusyForCrew(ctx, crewSlug, start, end)
		busy = busyConflicts(iv, err, start, end)
	} else {
		iv, err := s.externalBusy(ctx, start, end)
		busy = busyConflicts(iv, err, start, end)
	}
	return append(out, busy...), nil
}

func busyConflicts(iv []slots.Interval, err error, start, end time.Time) []Conflict {
	if err != nil {
		return []Conflict{{What: "A calendar could not be read, so its busy time is unknown"}}
	}
	var out []Conflict
	for _, v := range iv {
		if v.Start.Before(end) && v.End.After(start) {
			out = append(out, Conflict{Start: v.Start, End: v.End, What: "Busy on a calendar"})
		}
	}
	return out
}

// typeNames maps each event type's slug to its name.
func (s *Service) typeNames() map[string]string {
	out := map[string]string{}
	_, types, _ := config.Load(s.DataDir)
	for _, t := range types {
		out[t.Slug] = t.Name
	}
	return out
}

// bookAnyway books req for the owner at the time asked, without the public
// rules. b holds the checked customer fields. The service area still
// applies to a visit (withAddress checked it), and an idempotency key still
// returns the first booking.
func (s *Service) bookAnyway(ctx context.Context, req Request, b Booking, cfg *config.Config, et *config.EventType, now time.Time) (Booking, error) {
	if !req.Admin {
		return Booking{}, &ValidationError{Field: "override", Msg: "is for the owner only"}
	}
	start, end, err := overrideSpan(et, req.Start, req.End)
	if err != nil {
		return Booking{}, err
	}
	crew := strings.TrimSpace(req.CrewSlug)
	switch {
	case crew != "" && !cfg.HasCrews():
		return Booking{}, &ValidationError{Field: "crew_slug", Msg: "no crews are configured"}
	case crew != "" && !isEligibleCrew(cfg, et, crew):
		return Booking{}, &ValidationError{Field: "crew_slug", Msg: fmt.Sprintf("crew %q is not available for %s", crew, et.Slug)}
	}
	var replayed bool
	err = s.Store.WithTx(ctx, func(tx *store.Tx) error {
		if req.IdempotencyKey != "" {
			existing, ierr := tx.BookingByIdempotencyKey(ctx, req.IdempotencyKey)
			if ierr == nil {
				b, replayed = existing, true
				return nil
			}
			if !errors.Is(ierr, store.ErrNoBooking) {
				return ierr
			}
		}
		b.EventType, b.Kind, b.CrewSlug = et.Slug, et.Kind, crew
		b.Start, b.End = start, end
		var err error
		b, err = s.insertBooked(ctx, tx, b, req, now)
		return err
	})
	if err != nil {
		return Booking{}, err
	}
	if !replayed {
		s.notify(ctx, "booked", b.ID, func(nctx context.Context, n Notifier) error { return n.Booked(nctx, b) })
	}
	return b, nil
}
