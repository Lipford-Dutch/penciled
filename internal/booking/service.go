// Package booking is the booking lifecycle: open slots, book, cancel,
// reschedule, look up and list. The CLI and the web pages call only this
// package; it uses config for event types, slots for the arithmetic and store
// for the bookings.
package booking

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Booking is a stored booking. Its tokens are secrets: show them only to the
// visitor who made it.
type Booking = store.Booking

// Who last moved or cancelled a booking (Booking.ChangedBy).
const (
	ChangedByVisitor = store.ChangedByVisitor
	ChangedByOwner   = store.ChangedByOwner
)

// Statuses a booking can have.
const (
	StatusConfirmed = store.StatusConfirmed
	StatusCancelled = store.StatusCancelled
)

var (
	// ErrSlotTaken means the requested start is not an open slot (any more).
	ErrSlotTaken = errors.New("slot is not open")
	// ErrNotFound means no such event type or booking.
	ErrNotFound = errors.New("not found")
	// ErrAlreadyCancelled is returned by Cancel, with the booking, when it
	// was cancelled before. Callers may treat it as success.
	ErrAlreadyCancelled = errors.New("booking was already cancelled")
	// ErrUnavailable means a busy source (a calendar that has never synced)
	// could not answer, so no slot can be offered or taken. It wraps the cause.
	ErrUnavailable = errors.New("booking is unavailable")
	// ErrBookingEnded means a visitor tried to cancel or reschedule a booking
	// whose end time has already passed.
	ErrBookingEnded = errors.New("booking has already ended")
	// ErrTooManyBookings means the visitor's email already has the maximum
	// number of upcoming confirmed bookings.
	ErrTooManyBookings = errors.New("too many upcoming bookings for this email")
	// ErrTooManyReschedules means the booking has reached its reschedule limit.
	ErrTooManyReschedules = errors.New("booking has reached the maximum number of reschedules")
	// ErrAlreadySent means a one-shot job-status notification ("on the way" or "done")
	// was already sent for this booking.
	ErrAlreadySent = errors.New("status email already sent")
)

// ValidationError is a bad field in a request.
type ValidationError struct {
	Field string
	Msg   string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Msg }

// ReassignError is returned when a crew cannot take an existing appointment.
// It wraps ErrSlotTaken so callers checking errors.Is(err, ErrSlotTaken) match.
type ReassignError struct {
	Reason string
}

func (e *ReassignError) Error() string { return e.Reason }
func (e *ReassignError) Unwrap() error { return ErrSlotTaken }

// BusySource reports busy time from outside penciled, such as a calendar.
type BusySource interface {
	Busy(ctx context.Context, from, to time.Time) ([]slots.Interval, error)
}

// CrewBusySource is an optional interface a BusySource may implement to report
// busy time scoped to a single crew (that crew's bound calendars plus any
// unbound shop-wide calendars).
type CrewBusySource interface {
	BusyForCrew(ctx context.Context, crewSlug string, from, to time.Time) ([]slots.Interval, error)
}

// Notifier hears about each change after it is committed. An error is logged
// and never undoes the change.
type Notifier interface {
	Booked(ctx context.Context, b Booking) error
	Cancelled(ctx context.Context, b Booking) error
	Rescheduled(ctx context.Context, old, updated Booking) error
}

// TxNotifier is an optional interface a Notifier may implement to persist
// durable work (mail outbox, calendar write-back) inside the booking's SQLite
// transaction before commit.
type TxNotifier interface {
	OnBookedTx(ctx context.Context, tx *store.Tx, b Booking) error
	OnCancelledTx(ctx context.Context, tx *store.Tx, b Booking) error
	OnRescheduledTx(ctx context.Context, tx *store.Tx, old, updated Booking) error
}

// StatusTxNotifier is an optional interface a Notifier may implement to
// enqueue a job-status email ("on_the_way" or "completed") inside the SQLite
// transaction.
type StatusTxNotifier interface {
	OnStatusTx(ctx context.Context, tx *store.Tx, kind string, b Booking, note string) error
}

// StatusNotifier is an optional interface a Notifier may implement to deliver
// a job-status email synchronously when AsyncNotify is false.
type StatusNotifier interface {
	StatusSent(ctx context.Context, kind string, b Booking, note string) error
}

// ReassignTxNotifier is an optional interface a Notifier may implement to
// persist durable work (such as a calendar event update) inside the reassign
// transaction before commit.
type ReassignTxNotifier interface {
	OnReassignedTx(ctx context.Context, tx *store.Tx, old, updated Booking) error
}

// ReassignNotifier is an optional interface a Notifier may implement to react
// synchronously when a booking is reassigned and AsyncNotify is false.
type ReassignNotifier interface {
	Reassigned(ctx context.Context, old, updated Booking) error
}

// Service runs the booking lifecycle for one data folder. Event types are
// read from the files on each call, so edits apply without a restart.
type Service struct {
	DataDir     string
	Store       *store.Store
	Busy        []BusySource
	Notifiers   []Notifier
	AsyncNotify bool // when true, TxNotifiers are processed by a background worker instead of blocking callers
	WakeNotify  func()
	Logf        func(format string, args ...any) // nil means log.Printf
}

// Ref names a booking by id or by one of its tokens.
type Ref struct {
	ID    int64
	Token string
}

// ByID refers to a booking by its id (owner use).
func ByID(id int64) Ref { return Ref{ID: id} }

// ByToken refers to a booking by a secret token (visitor use).
func ByToken(token string) Ref { return Ref{Token: token} }

// changedBy says who acts through r: a token is the visitor's, an id the owner's.
func (r Ref) changedBy() string {
	if r.Token != "" {
		return store.ChangedByVisitor
	}
	return store.ChangedByOwner
}

// eventType loads the config and one event type, mapping a missing one to
// ErrNotFound.
func (s *Service) eventType(slug string) (*config.Config, *config.EventType, error) {
	cfg, et, err := config.LoadType(s.DataDir, slug)
	if errors.Is(err, config.ErrNotFound) {
		return nil, nil, fmt.Errorf("event type %q: %w", slug, ErrNotFound)
	}
	return cfg, et, err
}

// Get returns the booking for a cancel or reschedule token, or by id.
func (s *Service) Get(ctx context.Context, ref Ref) (Booking, error) {
	var b Booking
	var err error
	if ref.Token != "" {
		b, err = s.Store.ByToken(ctx, ref.Token)
	} else {
		b, err = s.Store.ByID(ctx, ref.ID)
	}
	if errors.Is(err, store.ErrNoBooking) {
		return Booking{}, ref.notFound()
	}
	return b, err
}

// notFound is ErrNotFound naming the booking (never the token).
func (r Ref) notFound() error {
	if r.Token != "" {
		return fmt.Errorf("booking: %w", ErrNotFound)
	}
	return fmt.Errorf("booking %d: %w", r.ID, ErrNotFound)
}

// Filter selects bookings for List.
type Filter = store.ListFilter

// List returns bookings matching f, ordered by start.
func (s *Service) List(ctx context.Context, f Filter) ([]Booking, error) {
	return s.Store.List(ctx, f)
}

func (s *Service) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// notify calls fn on every notifier with a context detached from caller
// cancellation (so a visitor disconnecting right after POST does not abort
// mail or calendar write-back) and logs each error. When AsyncNotify is true,
// TxNotifiers already persisted their work in the booking transaction and
// WakeNotify is called instead of blocking the caller.
func (s *Service) notify(ctx context.Context, what string, id int64, fn func(context.Context, Notifier) error) {
	nctx := context.WithoutCancel(ctx)
	woke := false
	for _, n := range s.Notifiers {
		if s.AsyncNotify {
			if _, ok := n.(TxNotifier); ok {
				if !woke && s.WakeNotify != nil {
					s.WakeNotify()
					woke = true
				}
				continue
			}
		}
		if err := fn(nctx, n); err != nil {
			s.logf("penciled: booking %d: %s notifier: %v", id, what, err)
		}
	}
}
