package booking

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Request is what a visitor (or the owner, from the CLI) asks to book.
type Request struct {
	Type     string    // event-type slug
	Start    time.Time // must equal an offered slot start exactly
	Name     string
	Email    string
	TimeZone string // visitor's IANA zone; empty means the event type's zone
	Note     string

	// The customer's address, required for a visit (needs_address) and
	// ignored otherwise.
	Street     string
	City       string
	PostalCode string
}

const (
	maxName = 200
	maxNote = 2000
)

// Book books req.Start if it is still offered at now. One write transaction
// decides, so concurrent requests for the last place get ErrSlotTaken. A
// visit outside the service area is an *OutsideAreaError and books nothing.
func (s *Service) Book(ctx context.Context, req Request, now time.Time) (Booking, error) {
	cfg, et, err := s.eventType(req.Type)
	if err != nil {
		return Booking{}, err
	}
	b, err := validate(req)
	if err != nil {
		return Booking{}, err
	}
	if b, err = withAddress(b, req, cfg, et); err != nil {
		return Booking{}, err
	}
	if b.TimeZone == "" {
		b.TimeZone = et.TimeZone
	}
	if b.CancelToken, err = newToken(); err != nil {
		return Booking{}, err
	}
	if b.RescheduleToken, err = newToken(); err != nil {
		return Booking{}, err
	}
	start := req.Start.UTC()
	// External busy time is fetched before the write lock is taken.
	lo, hi := lookRange(et, start, start.Add(time.Minute))
	external, err := s.externalBusy(ctx, lo, hi)
	if err != nil {
		return Booking{}, err
	}
	err = s.Store.WithTx(ctx, func(tx *store.Tx) error {
		sl, ok, err := s.offered(ctx, tx, cfg, et, b.Zone, start, now, external, 0)
		if err != nil {
			return err
		}
		if !ok {
			return ErrSlotTaken
		}
		b.EventType, b.Kind = et.Slug, et.Kind
		b.Start, b.End = sl.Start, sl.End
		b.Status = StatusConfirmed
		b.CreatedAt, b.UpdatedAt = now.UTC(), now.UTC()
		b, err = tx.Insert(ctx, b)
		return err
	})
	if err != nil {
		return Booking{}, err
	}
	s.notify(ctx, "booked", b.ID, func(nctx context.Context, n Notifier) error { return n.Booked(nctx, b) })
	return b, nil
}

// Cancel cancels a booking by id or by its cancel token. Cancelling a
// cancelled booking returns it with ErrAlreadyCancelled.
func (s *Service) Cancel(ctx context.Context, ref Ref, now time.Time) (Booking, error) {
	var b Booking
	var already bool
	err := s.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		b, err = lookup(ctx, tx, ref, func(b Booking) string { return b.CancelToken })
		if err != nil {
			return err
		}
		if already = b.Status == StatusCancelled; already {
			return nil
		}
		b.Status, b.UpdatedAt = StatusCancelled, now.UTC()
		return tx.Update(ctx, b)
	})
	if err != nil {
		return Booking{}, err
	}
	if already {
		return b, ErrAlreadyCancelled
	}
	s.notify(ctx, "cancelled", b.ID, func(nctx context.Context, n Notifier) error { return n.Cancelled(nctx, b) })
	return b, nil
}

// Reschedule moves a confirmed booking (by id or reschedule token) to
// newStart, which must be offered at now with the booking's own place freed.
// The id, both tokens and the address stay the same; travel is checked again
// from the address's zone.
func (s *Service) Reschedule(ctx context.Context, ref Ref, newStart, now time.Time) (Booking, error) {
	cur, err := s.Get(ctx, ref)
	if err != nil {
		return Booking{}, err
	}
	cfg, et, err := s.eventType(cur.EventType)
	if err != nil {
		return Booking{}, err
	}
	start := newStart.UTC()
	lo, hi := lookRange(et, start, start.Add(time.Minute))
	external, err := s.externalBusy(ctx, lo, hi)
	if err != nil {
		return Booking{}, err
	}
	var old, moved Booking
	err = s.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		old, err = lookup(ctx, tx, ref, func(b Booking) string { return b.RescheduleToken })
		if err != nil {
			return err
		}
		if old.Status != StatusConfirmed {
			return &ValidationError{Field: "booking", Msg: "is cancelled"}
		}
		sl, ok, err := s.offered(ctx, tx, cfg, et, old.Zone, start, now, external, old.ID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrSlotTaken
		}
		moved = old
		moved.Start, moved.End, moved.UpdatedAt = sl.Start, sl.End, now.UTC()
		return tx.Update(ctx, moved)
	})
	if err != nil {
		return Booking{}, err
	}
	s.notify(ctx, "rescheduled", moved.ID, func(nctx context.Context, n Notifier) error { return n.Rescheduled(nctx, old, moved) })
	return moved, nil
}

// lookup loads the booking ref names inside tx. A token must match the
// field want picks (the cancel or the reschedule token).
func lookup(ctx context.Context, tx *store.Tx, ref Ref, want func(Booking) string) (Booking, error) {
	var b Booking
	var err error
	if ref.Token != "" {
		b, err = tx.ByToken(ctx, ref.Token)
		if err == nil && want(b) != ref.Token {
			err = store.ErrNoBooking
		}
	} else {
		b, err = tx.ByID(ctx, ref.ID)
	}
	if errors.Is(err, store.ErrNoBooking) {
		return Booking{}, ref.notFound()
	}
	return b, err
}

// validate checks the visitor fields and returns a partly filled Booking.
func validate(req Request) (Booking, error) {
	b := Booking{
		Name:     strings.TrimSpace(req.Name),
		Email:    strings.TrimSpace(req.Email),
		TimeZone: strings.TrimSpace(req.TimeZone),
		Note:     cleanNote(req.Note),
	}
	if b.Name == "" {
		return b, &ValidationError{Field: "name", Msg: "must not be empty"}
	}
	if len(b.Name) > maxName {
		return b, &ValidationError{Field: "name", Msg: "is too long"}
	}
	// A name ends up in mail headers and calendar events: one line only.
	if strings.IndexFunc(b.Name, unicode.IsControl) >= 0 {
		return b, &ValidationError{Field: "name", Msg: "must be a single line of text"}
	}
	if a, err := mail.ParseAddress(b.Email); err != nil || a.Address != b.Email {
		return b, &ValidationError{Field: "email", Msg: "must be a plain address like name@example.com"}
	}
	if b.TimeZone != "" {
		if _, err := time.LoadLocation(b.TimeZone); err != nil || b.TimeZone == "Local" {
			return b, &ValidationError{Field: "time_zone", Msg: "must be an IANA time zone"}
		}
	}
	if len(b.Note) > maxNote {
		return b, &ValidationError{Field: "note", Msg: "is too long"}
	}
	if req.Start.IsZero() {
		return b, &ValidationError{Field: "start", Msg: "must be set"}
	}
	return b, nil
}

// cleanNote makes a visitor's note safe to store and send on: line endings
// become "\n" (a browser submits a textarea with "\r\n", and a carriage
// return cannot go into a calendar invite), other control characters are
// dropped, and the ends are trimmed.
func cleanNote(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// newToken returns 32 random bytes as unpadded URL-safe base64.
func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
