package booking

import (
	"context"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// applyMeeting puts meeting on b; "We call you" also takes the phone.
func applyMeeting(b Booking, meeting Meeting, phone string) Booking {
	b.Meeting = meeting
	if meeting.Method == config.MethodWeCall {
		b.Phone = phone
	}
	return b
}

// ChangeMeeting is the owner changing how a confirmed booking happens. The
// time stays; the customer is sent the update as for a reschedule, the
// calendar event is rewritten and a booking.updated webhook is queued.
func (s *Service) ChangeMeeting(ctx context.Context, ref Ref, choice MeetingChoice, now time.Time) (Booking, error) {
	cur, err := s.Get(ctx, ref)
	if err != nil {
		return Booking{}, err
	}
	cfg, et, err := s.eventType(cur.EventType)
	if err != nil {
		return Booking{}, err
	}
	meeting, phone, err := chooseMeeting(cfg, et, choice.Method, choice.Phone)
	if err != nil {
		return Booking{}, err
	}
	var old, changed Booking
	same := false
	err = s.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		old, err = lookup(ctx, tx, ref, func(b Booking) string { return b.RescheduleToken })
		if err != nil {
			return err
		}
		if old.Status != StatusConfirmed {
			return &ValidationError{Field: "booking", Msg: "is cancelled"}
		}
		changed = applyMeeting(old, meeting, phone)
		if same = changed.Meeting == old.Meeting && changed.Phone == old.Phone; same {
			return nil
		}
		changed.UpdatedAt, changed.ChangedBy = now.UTC(), ref.changedBy()
		if err := tx.Update(ctx, changed); err != nil {
			return err
		}
		for _, n := range s.Notifiers {
			if tn, ok := n.(TxNotifier); ok {
				if err := tn.OnRescheduledTx(ctx, tx, old, changed); err != nil {
					return err
				}
			}
		}
		return tx.EnqueueBooking(ctx, "booking.updated", changed)
	})
	if err != nil {
		return Booking{}, err
	}
	if same {
		return changed, nil
	}
	s.notify(ctx, "rescheduled", changed.ID, func(nctx context.Context, n Notifier) error { return n.Rescheduled(nctx, old, changed) })
	return changed, nil
}
