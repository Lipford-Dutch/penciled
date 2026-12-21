package booking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

const maxStatusNote = 200

// StatusHold is how long a job-status email and webhook wait before they go
// out. Until then the owner can undo the status and nothing is sent.
const StatusHold = 2 * time.Minute

var (
	// ErrStatusNotVisit means the appointment is not at the customer's address.
	ErrStatusNotVisit = errors.New(`"On the way" and "Done" are only for appointments at the customer's address`)
	// ErrOnTheWayNotToday means "On the way" was asked for on another day or after the appointment ended.
	ErrOnTheWayNotToday = errors.New(`"On the way" can only be sent on the day of the appointment, before it ends`)
	// ErrDoneTooEarly means "Done" was asked for before the appointment started.
	ErrDoneTooEarly = errors.New(`"Done" can only be marked once the appointment has started`)
	// ErrUndoTooLate means the hold has passed and the status message went out.
	ErrUndoTooLate = errors.New("the status message has already gone out and cannot be undone")
	// ErrBookingDone means a customer tried to change an appointment marked done.
	// It wraps ErrBookingEnded, so callers that handle that handle this too.
	ErrBookingDone = fmt.Errorf("appointment is marked done: %w", ErrBookingEnded)
)

// StatusActions says which job-status actions the owner may take on b at
// now: "On the way" only on the appointment's own day (in the business
// zone) before it ends, "Done" from its start onward, and both only for a
// confirmed appointment at the customer's address.
type StatusActions struct {
	OnTheWay, Done bool
	Visit          bool
}

// StatusAllowed returns the StatusActions for b at now.
func (s *Service) StatusAllowed(b Booking, now time.Time) StatusActions {
	cfg, visit := s.statusConfig(b)
	return statusActions(cfg, visit, b, now)
}

func (s *Service) statusConfig(b Booking) (*config.Config, bool) {
	if cfg, et, err := s.eventType(b.EventType); err == nil {
		return cfg, et.NeedsAddress
	}
	cfg, err := config.LoadConfig(s.DataDir)
	if err != nil {
		cfg = &config.Config{}
	}
	return cfg, b.HasAddress()
}

func statusActions(cfg *config.Config, visit bool, b Booking, now time.Time) StatusActions {
	a := StatusActions{Visit: visit}
	if !visit || b.Status != StatusConfirmed {
		return a
	}
	loc := cfg.Business.Location
	if loc == nil {
		loc = time.UTC
	}
	day := func(t time.Time) string { return t.In(loc).Format(time.DateOnly) }
	a.OnTheWay = day(now) == day(b.Start) && now.Before(b.End)
	a.Done = !now.Before(b.Start)
	return a
}

// StatusHeld reports whether a status set at at is still inside its hold.
func StatusHeld(at, now time.Time) bool {
	return !at.IsZero() && now.Before(at.Add(StatusHold))
}

// SendOnTheWay records that the owner or crew is on the way to a visit and
// queues the "on the way" email and booking.on_the_way webhook, held for
// StatusHold. A second call returns the booking and ErrAlreadySent.
func (s *Service) SendOnTheWay(ctx context.Context, id int64, note string, now time.Time) (Booking, error) {
	note = cleanNote(note)
	if len(note) > maxStatusNote {
		return Booking{}, &ValidationError{Field: "note", Msg: "is too long (at most 200 characters)"}
	}
	return s.setJobStatus(ctx, id, store.MailKindOnTheWay, note, now)
}

// MarkDone records that a visit is complete and queues the completion email
// and booking.completed webhook, held for StatusHold. A second call returns
// the booking and ErrAlreadySent.
func (s *Service) MarkDone(ctx context.Context, id int64, now time.Time) (Booking, error) {
	return s.setJobStatus(ctx, id, store.MailKindCompleted, "", now)
}

// UndoOnTheWay clears "On the way" within its hold and drops the queued
// email and webhook. After the hold it returns ErrUndoTooLate.
func (s *Service) UndoOnTheWay(ctx context.Context, id int64, now time.Time) (Booking, error) {
	return s.undoJobStatus(ctx, id, store.MailKindOnTheWay, now)
}

// UndoDone clears "Done" within its hold and drops the queued email and
// webhook. After the hold it returns ErrUndoTooLate.
func (s *Service) UndoDone(ctx context.Context, id int64, now time.Time) (Booking, error) {
	return s.undoJobStatus(ctx, id, store.MailKindCompleted, now)
}

func webhookKind(mailKind string) string {
	if mailKind == store.MailKindOnTheWay {
		return store.WebhookOnTheWay
	}
	return store.WebhookCompleted
}

func (s *Service) setJobStatus(ctx context.Context, id int64, mailKind, note string, now time.Time) (Booking, error) {
	var b Booking
	var already bool
	at := now.UTC()
	err := s.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		if b, err = tx.ByID(ctx, id); err != nil {
			if errors.Is(err, store.ErrNoBooking) {
				return ByID(id).notFound()
			}
			return err
		}
		if b.Status != StatusConfirmed {
			return &ValidationError{Field: "booking", Msg: "is cancelled"}
		}
		cfg, visit := s.statusConfig(b)
		allowed := statusActions(cfg, visit, b, at)
		switch {
		case !visit:
			return ErrStatusNotVisit
		case mailKind == store.MailKindOnTheWay && !b.OnTheWaySent.IsZero(),
			mailKind == store.MailKindCompleted && !b.CompletedAt.IsZero():
			already = true
			return nil
		case mailKind == store.MailKindOnTheWay && !allowed.OnTheWay:
			return ErrOnTheWayNotToday
		case mailKind == store.MailKindCompleted && !allowed.Done:
			return ErrDoneTooEarly
		}
		if mailKind == store.MailKindOnTheWay {
			b.OnTheWaySent, b.OnTheWayNote = at, note
		} else {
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
		return tx.EnqueueBookingHeld(ctx, webhookKind(mailKind), b, at.Add(StatusHold))
	})
	if err != nil {
		return Booking{}, err
	}
	if already {
		return b, ErrAlreadySent
	}
	return b, nil
}

func (s *Service) undoJobStatus(ctx context.Context, id int64, mailKind string, now time.Time) (Booking, error) {
	var b Booking
	at := now.UTC()
	err := s.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		if b, err = tx.ByID(ctx, id); err != nil {
			if errors.Is(err, store.ErrNoBooking) {
				return ByID(id).notFound()
			}
			return err
		}
		set := b.OnTheWaySent
		if mailKind == store.MailKindCompleted {
			set = b.CompletedAt
		}
		if set.IsZero() {
			return nil // nothing to undo
		}
		if !StatusHeld(set, at) {
			return ErrUndoTooLate
		}
		if mailKind == store.MailKindOnTheWay {
			b.OnTheWaySent, b.OnTheWayNote = time.Time{}, ""
		} else {
			b.CompletedAt = time.Time{}
		}
		b.UpdatedAt = at
		if err := tx.Update(ctx, b); err != nil {
			return err
		}
		return tx.DropHeldStatus(ctx, b.ID, mailKind, webhookKind(mailKind))
	})
	if err != nil {
		return Booking{}, err
	}
	return b, nil
}
