package calendar

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

const providerGoogle = "google"

// Writer is the booking.Notifier that writes bookings to the Google
// calendar named by [calendar.google] write. Each change marks the booking's
// event pending and tries once; a failure is recorded, never undoes the
// booking, and is retried by the Syncer on each tick.
type Writer struct {
	DataDir   string
	Store     *store.Store
	Endpoints Endpoints
}

var _ booking.Notifier = (*Writer)(nil)

// NewWriter returns the write-back notifier for a data folder.
func NewWriter(dataDir string, st *store.Store, ep Endpoints) *Writer {
	return &Writer{DataDir: dataDir, Store: st, Endpoints: ep}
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
	}
	ev.State = store.EventPending
	if err := w.Store.PutCalendarEvent(ctx, ev); err != nil {
		return err
	}
	return w.apply(ctx, cfg, ev)
}

// Retry applies every pending event and returns how many are still pending.
func (w *Writer) Retry(ctx context.Context) (int, error) {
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
// event present while it is confirmed, gone once it is cancelled.
func (w *Writer) apply(ctx context.Context, cfg *config.Config, ev store.CalendarEvent) error {
	err := w.push(ctx, cfg, ev)
	ev.State, ev.LastError = store.EventDone, ""
	if err != nil {
		ev.State, ev.LastError = store.EventPending, err.Error()
	}
	if perr := w.Store.PutCalendarEvent(ctx, ev); perr != nil && err == nil {
		err = perr
	}
	return err
}

func (w *Writer) push(ctx context.Context, cfg *config.Config, ev store.CalendarEvent) error {
	if cfg.Calendar.Google == nil {
		return errors.New("[calendar.google] is not configured")
	}
	b, err := w.Store.ByID(ctx, ev.BookingID)
	if err != nil {
		return err
	}
	g, err := OpenGoogle(w.DataDir, cfg.Calendar.Google, w.Endpoints)
	if err != nil {
		return err
	}
	if b.Status != store.StatusConfirmed {
		return g.remove(ctx, ev.CalendarID, ev.EventID)
	}
	return g.upsert(ctx, ev.CalendarID, w.event(b, ev.EventID, cfg.Business.TimeFormat))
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
