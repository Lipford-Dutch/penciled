package booking

import (
	"context"
	"errors"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

const maxStatusNote = 200

// SendOnTheWay records that the owner/crew is on the way for a confirmed
// booking, enqueues the "on the way" email via the SQLite mail outbox (when
// mail is configured) and emits a booking.on_the_way webhook event.
// Calling it a second time for the same booking returns the booking and
// ErrAlreadySent without enqueueing another email or webhook.
func (s *Service) SendOnTheWay(ctx context.Context, id int64, note string, now time.Time) (Booking, error) {
	note = cleanNote(note)
	if len(note) > maxStatusNote {
		return Booking{}, &ValidationError{Field: "note", Msg: "is too long (at most 200 characters)"}
	}
	return s.sendJobStatus(ctx, id, store.MailKindOnTheWay, "booking.on_the_way", note, now)
}

// MarkDone records that a confirmed booking is complete, enqueues the
// completion email via the SQLite mail outbox (when mail is configured) and
// emits a booking.completed webhook event. Calling it a second time returns
// the booking and ErrAlreadySent without enqueueing another email or webhook.
func (s *Service) MarkDone(ctx context.Context, id int64, now time.Time) (Booking, error) {
	return s.sendJobStatus(ctx, id, store.MailKindCompleted, "booking.completed", "", now)
}

func (s *Service) sendJobStatus(ctx context.Context, id int64, mailKind, webhookKind, note string, now time.Time) (Booking, error) {
	var b Booking
	var already bool
	err := s.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		b, err = tx.ByID(ctx, id)
		if errors.Is(err, store.ErrNoBooking) {
			return ByID(id).notFound()
		}
		if err != nil {
			return err
		}
		if b.Status != StatusConfirmed {
			return &ValidationError{Field: "booking", Msg: "is cancelled"}
		}
		at := now.UTC()
		switch mailKind {
		case store.MailKindOnTheWay:
			if !b.OnTheWaySent.IsZero() {
				already = true
				return nil
			}
			b.OnTheWaySent = at
			b.OnTheWayNote = note
		case store.MailKindCompleted:
			if !b.CompletedAt.IsZero() {
				already = true
				return nil
			}
			b.CompletedAt = at
		}
		b.UpdatedAt = at
		if err := tx.Update(ctx, b); err != nil {
			return err
		}
		for _, n := range s.Notifiers {
			if stn, ok := n.(StatusTxNotifier); ok {
				if err := stn.OnStatusTx(ctx, tx, mailKind, b, note); err != nil {
					return err
				}
			}
		}
		return tx.EnqueueBooking(ctx, webhookKind, b)
	})
	if err != nil {
		return Booking{}, err
	}
	if already {
		return b, ErrAlreadySent
	}
	nctx := context.WithoutCancel(ctx)
	woke := false
	for _, n := range s.Notifiers {
		if s.AsyncNotify {
			if _, ok := n.(StatusTxNotifier); ok {
				if !woke && s.WakeNotify != nil {
					s.WakeNotify()
					woke = true
				}
				continue
			}
		}
		if sn, ok := n.(StatusNotifier); ok {
			if err := sn.StatusSent(nctx, mailKind, b, note); err != nil {
				s.logf("penciled: booking %d: %s notifier: %v", b.ID, mailKind, err)
			}
		}
	}
	return b, nil
}
