package calendar

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"sync"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

const providerGoogle = "google"

// Writer is the booking.Notifier that writes bookings to the Google
// calendar named by [calendar.google] write. Each change marks the booking's
// event pending inside the booking SQLite transaction, then applies it
// serialized per BookingID; a failure is recorded, never undoes the booking,
// and is retried by the background worker and Syncer.
type Writer struct {
	DataDir   string
	Store     *store.Store
	Endpoints Endpoints

	locksMu sync.Mutex
	locks   map[int64]*sync.Mutex
}

var (
	_ booking.Notifier   = (*Writer)(nil)
	_ booking.TxNotifier = (*Writer)(nil)
)

// NewWriter returns the write-back notifier for a data folder.
func NewWriter(dataDir string, st *store.Store, ep Endpoints) *Writer {
	return &Writer{DataDir: dataDir, Store: st, Endpoints: ep}
}

func (w *Writer) bookingLock(id int64) *sync.Mutex {
	w.locksMu.Lock()
	defer w.locksMu.Unlock()
	if w.locks == nil {
		w.locks = make(map[int64]*sync.Mutex)
	}
	m, ok := w.locks[id]
	if !ok {
		m = &sync.Mutex{}
		w.locks[id] = m
	}
	return m
}

// OnBookedTx persists the pending Google write-back row inside the booking tx.
func (w *Writer) OnBookedTx(ctx context.Context, tx *store.Tx, b booking.Booking) error {
	return w.enqueueTx(ctx, tx, b)
}

// OnCancelledTx marks the Google write-back row pending inside the cancel tx.
func (w *Writer) OnCancelledTx(ctx context.Context, tx *store.Tx, b booking.Booking) error {
	return w.enqueueTx(ctx, tx, b)
}

// OnRescheduledTx marks the Google write-back row pending inside the reschedule tx.
func (w *Writer) OnRescheduledTx(ctx context.Context, tx *store.Tx, _, b booking.Booking) error {
	return w.enqueueTx(ctx, tx, b)
}

func (w *Writer) enqueueTx(ctx context.Context, tx *store.Tx, b booking.Booking) error {
	ev, ok, err := tx.CalendarEvent(ctx, b.ID, providerGoogle)
	if err != nil {
		return err
	}
	if !ok {
		cfg, err := config.LoadConfig(w.DataDir)
		if err != nil || cfg.Calendar.Google == nil || cfg.Calendar.Google.Write == "" {
			return nil // write-back is off
		}
		ev = store.CalendarEvent{
			BookingID:  b.ID,
			Provider:   providerGoogle,
			CalendarID: cfg.Calendar.Google.Write,
			EventID:    eventID(b),
		}
	}
	ev.State = store.EventPending
	return tx.PutCalendarEvent(ctx, ev)
}

// Booked writes the new booking's event.
func (w *Writer) Booked(ctx context.Context, b booking.Booking) error { return w.changed(ctx, b) }

// Cancelled deletes the booking's event.
func (w *Writer) Cancelled(ctx context.Context, b booking.Booking) error { return w.changed(ctx, b) }

// Rescheduled moves the booking's event.
func (w *Writer) Rescheduled(ctx context.Context, _, b booking.Booking) error {
	return w.changed(ctx, b)
}

// eventID is the Google event id penciled chooses for a booking: only the
// characters Google allows (a-v, 0-9), and the creation time keeps it unique
// if the database is ever deleted and ids start again.
func eventID(b booking.Booking) string {
	return fmt.Sprintf("penciled%dt%d", b.ID, b.CreatedAt.Unix())
}

func (w *Writer) changed(ctx context.Context, b booking.Booking) error {
	cfg, err := config.LoadConfig(w.DataDir)
	if err != nil {
		return err
	}
	ev, ok, err := w.Store.CalendarEvent(ctx, b.ID, providerGoogle)
	if err != nil {
		return err
	}
	g := cfg.Calendar.Google
	if !ok {
		if g == nil || g.Write == "" {
			return nil // write-back is off
		}
		ev = store.CalendarEvent{BookingID: b.ID, Provider: providerGoogle, CalendarID: g.Write, EventID: eventID(b)}
		ev.State = store.EventPending
		if err := w.Store.PutCalendarEvent(ctx, ev); err != nil {
			return err
		}
	}
	if paused, err := w.Store.IsOutboundPaused(ctx); err != nil {
		return err
	} else if paused {
		return nil
	}
	return w.apply(ctx, cfg, ev)
}

// Retry applies every pending event and returns how many are still pending.
func (w *Writer) Retry(ctx context.Context) (int, error) {
	if paused, err := w.Store.IsOutboundPaused(ctx); err != nil {
		return 0, err
	} else if paused {
		return 0, nil
	}
	cfg, err := config.LoadConfig(w.DataDir)
	if err != nil {
		return 0, err
	}
	pending, err := w.Store.CalendarEvents(ctx, providerGoogle, store.EventPending)
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, ev := range pending {
		if err := w.apply(ctx, cfg, ev); err != nil {
			errs = append(errs, fmt.Errorf("booking %d: %w", ev.BookingID, err))
		}
	}
	return len(errs), errors.Join(errs...)
}

// apply makes the calendar match the booking now in the database: the
// event present while it is confirmed, gone once it is cancelled. Calls for
// the same booking are serialized, and the row is marked done only if the
// booking's UpdatedAt did not change while the remote call was in flight.
func (w *Writer) apply(ctx context.Context, cfg *config.Config, ev store.CalendarEvent) error {
	if paused, err := w.Store.IsOutboundPaused(ctx); err != nil {
		return err
	} else if paused {
		return nil
	}
	mu := w.bookingLock(ev.BookingID)
	mu.Lock()
	defer mu.Unlock()

	updatedAt, err := w.push(ctx, cfg, ev)
	if err != nil {
		ev.State, ev.LastError = store.EventPending, err.Error()
		_ = w.Store.PutCalendarEvent(ctx, ev)
		return err
	}
	if _, perr := w.Store.MarkCalendarEventDone(ctx, ev.BookingID, ev.Provider, updatedAt); perr != nil {
		return perr
	}
	return nil
}

func (w *Writer) push(ctx context.Context, cfg *config.Config, ev store.CalendarEvent) (time.Time, error) {
	if cfg.Calendar.Google == nil {
		return time.Time{}, errors.New("[calendar.google] is not configured")
	}
	b, err := w.Store.ByID(ctx, ev.BookingID)
	if err != nil {
		return time.Time{}, err
	}
	g, err := OpenGoogle(w.DataDir, cfg.Calendar.Google, w.Endpoints)
	if err != nil {
		return b.UpdatedAt, err
	}
	if b.Status != store.StatusConfirmed {
		return b.UpdatedAt, g.remove(ctx, ev.CalendarID, ev.EventID)
	}
	return b.UpdatedAt, g.upsert(ctx, ev.CalendarID, w.event(b, ev.EventID, cfg.Business.TimeFormat))
}

// event is the calendar event for a confirmed booking. A window booking
// spans its arrival window, and says so, in the owner's clock format.
//
// Google Calendar shows a description as HTML, so everything the visitor
// typed is escaped: unescaped, "<ann@example.com>" is read as a tag and
// vanishes, and a note could put a link of the visitor's choosing on the
// owner's calendar. The title and location are plain text there.
func (w *Writer) event(b store.Booking, id, timeFormat string) gEvent {
	name, length, loc := b.EventType, time.Duration(0), time.UTC
	if _, et, err := config.LoadType(w.DataDir, b.EventType); err == nil {
		name, length, loc = et.Name, et.Length, et.Location
	}
	lines := []string{"Booked through penciled (booking " + fmt.Sprint(b.ID) + ").",
		html.EscapeString("With: " + b.Name + " <" + b.Email + ">")}
	if b.Phone != "" {
		lines = append(lines, html.EscapeString("Phone: "+b.Phone))
	}
	summary := name + ": " + b.Name
	if b.Kind == "window" {
		span := config.FormatClock(b.Start.In(loc), timeFormat) + " to " + config.FormatClock(b.End.In(loc), timeFormat)
		summary += " (arrival " + span + ")"
		line := "Arrival window " + span + " " + loc.String() + "."
		if length > 0 {
			line += " The job takes " + minutes(length) + "."
		}
		lines = append(lines, line)
	}
	if b.Note != "" {
		lines = append(lines, html.EscapeString("Note: "+b.Note))
	}
	return gEvent{
		ID: id, Status: "confirmed", Summary: summary, Description: strings.Join(lines, "\n"), Location: b.Address(),
		Start:              gTime{DateTime: b.Start.UTC().Format(time.RFC3339), TimeZone: loc.String()},
		End:                gTime{DateTime: b.End.UTC().Format(time.RFC3339), TimeZone: loc.String()},
		ExtendedProperties: privateProps(b.ID),
	}
}

// minutes writes a whole-minute duration as "1h", "45m" or "1h30m".
func minutes(d time.Duration) string {
	h, m := int(d/time.Hour), int(d%time.Hour/time.Minute)
	switch {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}
