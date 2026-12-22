package booking

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Details is the owner's edit of a customer's details on a booking. The
// address is read only for a visit; Answers replace every intake answer.
type Details struct {
	Name       string
	Email      string
	Phone      string
	Street     string
	City       string
	PostalCode string
	Answers    map[string]string

	// EmailCustomer sends the customer (and the owner) the updated
	// details. It applies only to a confirmed appointment still to come.
	EmailCustomer bool
}

// DetailsResult is a booking after an edit of its details.
type DetailsResult struct {
	Booking Booking
	// OutsideArea is the owner's "outside the service area" message when
	// the edited address is outside it. The edit is kept anyway.
	OutsideArea string
	// Changed is false when nothing differed, so nothing was saved or sent.
	Changed bool
}

// DetailsTxNotifier is an optional interface a Notifier may implement to
// queue durable work (a calendar description update, the optional email)
// inside the transaction that edits a booking's details. upcoming says the
// booking is confirmed and has not ended.
type DetailsTxNotifier interface {
	OnDetailsTx(ctx context.Context, tx *store.Tx, old, updated Booking, upcoming, emailCustomer bool) error
}

// DetailsNotifier is an optional interface a Notifier may implement to act
// after a details edit is committed when AsyncNotify is false.
type DetailsNotifier interface {
	DetailsChanged(ctx context.Context, old, updated Booking, upcoming, emailCustomer bool) error
}

// checkDetails validates d the way the public booking form does and
// returns b with the new details. A visit's address outside the service
// area is not an error: its message is returned and the zone is cleared.
func checkDetails(cfg *config.Config, et *config.EventType, b Booking, d Details) (Booking, string, error) {
	req := Request{Name: d.Name, Email: d.Email, Start: b.Start, Phone: d.Phone,
		Street: d.Street, City: d.City, PostalCode: d.PostalCode}
	v, err := validate(req)
	if err != nil {
		return b, "", err
	}
	b.Name, b.Email = v.Name, v.Email
	outside := ""
	if et.NeedsAddress {
		a, err := withAddress(Booking{}, req, cfg, et)
		var oa *OutsideAreaError
		if errors.As(err, &oa) {
			// Warn, but keep the address: check the phone the same way.
			outside = oa.Message
			a = Booking{Street: strings.TrimSpace(d.Street), City: strings.TrimSpace(d.City), PostalCode: strings.TrimSpace(d.PostalCode)}
			a.Phone = strings.TrimSpace(d.Phone)
			if err = checkPhone(a.Phone, true); err != nil {
				return b, "", err
			}
		} else if err != nil {
			return b, "", err
		}
		b.Street, b.City, b.PostalCode, b.Zone, b.Phone = a.Street, a.City, a.PostalCode, a.Zone, a.Phone
	} else {
		b.Phone = strings.TrimSpace(d.Phone)
		if err := checkPhone(b.Phone, b.Meeting.Method == config.MethodWeCall); err != nil {
			return b, "", err
		}
	}
	answers, bad := CheckAnswers(et.Questions, d.Answers)
	if len(bad) > 0 {
		return b, "", &ValidationError{Field: bad[0].Field(), Msg: bad[0].Msg}
	}
	b.Answers = answers
	return b, outside, nil
}

// checkPhone checks a phone number; an empty one is fine unless required.
func checkPhone(phone string, required bool) error {
	switch {
	case phone == "" && required:
		return &ValidationError{Field: "phone", Msg: "must not be empty"}
	case phone != "" && !config.ValidPhone(phone):
		return &ValidationError{Field: "phone", Msg: "must be a phone number like 555 123 4567"}
	}
	return nil
}

// sameDetails reports whether a and b have the same customer details.
func sameDetails(a, b Booking) bool {
	if a.Name != b.Name || a.Email != b.Email || a.Phone != b.Phone || a.Street != b.Street ||
		a.City != b.City || a.PostalCode != b.PostalCode || a.Zone != b.Zone || len(a.Answers) != len(b.Answers) {
		return false
	}
	for i := range a.Answers {
		if a.Answers[i] != b.Answers[i] {
			return false
		}
	}
	return true
}

// UpdateDetails is the owner editing the customer's details on booking id:
// name, email, phone, a visit's address and the intake answers, checked as
// the public form checks them. A booking.updated webhook is queued. For a
// confirmed appointment still to come the calendar event is rewritten, and
// the customer is emailed only when d.EmailCustomer is set.
func (s *Service) UpdateDetails(ctx context.Context, id int64, d Details, now time.Time) (DetailsResult, error) {
	cur, err := s.Get(ctx, ByID(id))
	if err != nil {
		return DetailsResult{}, err
	}
	cfg, et, err := s.eventType(cur.EventType)
	if err != nil {
		return DetailsResult{}, err
	}
	var res DetailsResult
	var old Booking
	upcoming := false
	err = s.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		if old, err = tx.ByID(ctx, id); err != nil {
			if errors.Is(err, store.ErrNoBooking) {
				return ByID(id).notFound()
			}
			return err
		}
		changed, outside, err := checkDetails(cfg, et, old, d)
		if err != nil {
			return err
		}
		res = DetailsResult{Booking: changed, OutsideArea: outside}
		if sameDetails(old, changed) {
			return nil
		}
		res.Changed = true
		changed.UpdatedAt, changed.ChangedBy = now.UTC(), store.ChangedByOwner
		res.Booking = changed
		if err := tx.UpdateDetails(ctx, changed); err != nil {
			return err
		}
		upcoming = changed.Status == StatusConfirmed && changed.End.After(now)
		for _, n := range s.Notifiers {
			if dn, ok := n.(DetailsTxNotifier); ok {
				if err := dn.OnDetailsTx(ctx, tx, old, changed, upcoming, d.EmailCustomer && upcoming); err != nil {
					return err
				}
			}
		}
		return tx.EnqueueBooking(ctx, "booking.updated", changed)
	})
	if err != nil || !res.Changed {
		return res, err
	}
	s.notifyDetails(ctx, old, res.Booking, upcoming, d.EmailCustomer && upcoming)
	return res, nil
}

// notifyDetails wakes the background worker, or with AsyncNotify off runs
// each DetailsNotifier now.
func (s *Service) notifyDetails(ctx context.Context, old, updated Booking, upcoming, email bool) {
	nctx := context.WithoutCancel(ctx)
	woke := false
	for _, n := range s.Notifiers {
		if s.AsyncNotify {
			if _, ok := n.(DetailsTxNotifier); ok {
				if !woke && s.WakeNotify != nil {
					s.WakeNotify()
					woke = true
				}
				continue
			}
		}
		if dn, ok := n.(DetailsNotifier); ok {
			if err := dn.DetailsChanged(nctx, old, updated, upcoming, email); err != nil {
				s.logf("penciled: booking %d: details notifier: %v", updated.ID, err)
			}
		}
	}
}
