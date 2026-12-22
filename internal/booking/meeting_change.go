package booking

import (
	"context"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// applyMeeting puts meeting on b; "We call you" also takes the phone.
// Keeping Google Meet across a reschedule preserves its existing link.
func applyMeeting(b Booking, meeting Meeting, phone string) Booking {
	if b.Meeting.Method == config.MethodGoogleMeet && meeting.Method == config.MethodGoogleMeet && meeting.URL == "" {
		meeting.URL = b.Meeting.URL
	}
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

// SetMeetingURL sets a confirmed Google Meet booking's join link by hand.
// The link must pass config.ValidVideoURL. If mail is on, any waiting
// confirmation email is released or a follow-up "Your meeting link" email is
// queued.
func (s *Service) SetMeetingURL(ctx context.Context, ref Ref, rawURL string, now time.Time) (Booking, error) {
	u := strings.TrimSpace(rawURL)
	if !config.ValidVideoURL(u) {
		return Booking{}, &ValidationError{Field: "meeting_url", Msg: "must be a link starting with https://"}
	}
	cfg, _ := config.LoadConfig(s.DataDir)
	mailOn := cfg != nil && cfg.Mail != nil
	var changed Booking
	err := s.Store.WithTx(ctx, func(tx *store.Tx) error {
		old, err := lookup(ctx, tx, ref, func(b Booking) string { return b.RescheduleToken })
		if err != nil {
			return err
		}
		if old.Status != StatusConfirmed {
			return &ValidationError{Field: "booking", Msg: "is cancelled"}
		}
		if old.Meeting.Method != config.MethodGoogleMeet {
			return &ValidationError{Field: "meeting_url", Msg: "only applies to Google Meet appointments"}
		}
		changed = old
		changed.Meeting.URL = u
		changed.UpdatedAt, changed.ChangedBy = now.UTC(), ref.changedBy()
		if err := tx.Update(ctx, changed); err != nil {
			return err
		}
		if mailOn {
			if err := tx.NotifyMeetingLinkMail(ctx, changed.ID, true, now.UTC()); err != nil {
				return err
			}
		}
		return tx.EnqueueBooking(ctx, "booking.updated", changed)
	})
	if err != nil {
		return Booking{}, err
	}
	if s.WakeNotify != nil {
		s.WakeNotify()
	}
	return changed, nil
}
