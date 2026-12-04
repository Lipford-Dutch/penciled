package booking

import (
	"context"
	"fmt"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Open returns the open slots of event type slug starting in [from, to), as
// seen at now: weekly rules minus this type's bookings, other types'
// bookings and external busy time.
func (s *Service) Open(ctx context.Context, slug string, from, to, now time.Time) ([]slots.Slot, error) {
	et, err := s.eventType(slug)
	if err != nil {
		return nil, err
	}
	lo, hi := lookRange(et, from, to)
	external, err := s.externalBusy(ctx, lo, hi)
	if err != nil {
		return nil, err
	}
	existing, err := s.Store.ConfirmedOverlapping(ctx, lo, hi)
	if err != nil {
		return nil, err
	}
	busy, booked := split(et.Slug, existing, 0)
	return slots.Open(et.SlotRules(), append(busy, external...), booked, now, from, to), nil
}

// lookRange widens [from, to) to every instant whose bookings can affect a
// slot in it: a whole local day either side for the daily cap, plus the
// length and buffers of a job.
func lookRange(et *config.EventType, from, to time.Time) (time.Time, time.Time) {
	pad := 48*time.Hour + et.Length + et.BufferBefore + et.BufferAfter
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
// booked, every other type's are busy for their stored [start, end). The
// booking with id skip (a booking being rescheduled) is left out.
func split(slug string, existing []store.Booking, skip int64) ([]slots.Interval, []slots.Booked) {
	var busy []slots.Interval
	var booked []slots.Booked
	for _, b := range existing {
		switch {
		case b.ID == skip:
		case b.EventType == slug:
			booked = append(booked, slots.Booked{Start: b.Start, End: b.End})
		default:
			busy = append(busy, slots.Interval{Start: b.Start, End: b.End})
		}
	}
	return busy, booked
}

// offered reports the open slot that starts exactly at start, if any.
func offered(ctx context.Context, tx *store.Tx, et *config.EventType, start, now time.Time,
	external []slots.Interval, skip int64) (slots.Slot, bool, error) {
	lo, hi := lookRange(et, start, start.Add(time.Minute))
	existing, err := tx.ConfirmedOverlapping(ctx, lo, hi)
	if err != nil {
		return slots.Slot{}, false, err
	}
	busy, booked := split(et.Slug, existing, skip)
	for _, sl := range slots.Open(et.SlotRules(), append(busy, external...), booked, now, start, start.Add(time.Minute)) {
		if sl.Start.Equal(start) {
			return sl, true, nil
		}
	}
	return slots.Slot{}, false, nil
}
