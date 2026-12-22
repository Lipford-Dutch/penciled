package calendar

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

const providerGoogle = "google"

var errCalendarRemoved = errors.New("calendar removed")

// Writer is the booking.Notifier that writes bookings to the Google
// calendar named by [calendar.google] write and to the [[calendar.caldav]]
// calendar with write = true. Each change marks the booking's event row of
// each provider pending inside the booking SQLite transaction, then applies
// it serialized per BookingID; a failure is recorded, never undoes the
// booking, and is retried by the background worker and Syncer (CalDAV rows
// with a bounded backoff).
type Writer struct {
	DataDir       string
	Store         *store.Store
	Endpoints     Endpoints
	CalDAVHTTP    *http.Client     // nil means the default CalDAV client
	Now           func() time.Time // nil means time.Now; used for retry backoff
	OnMeetingLink func()           // optional hook called when a new Google Meet link is stored

	locksMu sync.Mutex
	locks   map[int64]*sync.Mutex
}

var (
	_ booking.Notifier           = (*Writer)(nil)
	_ booking.TxNotifier         = (*Writer)(nil)
	_ booking.ReassignNotifier   = (*Writer)(nil)
	_ booking.ReassignTxNotifier = (*Writer)(nil)
)

// CalDAV write retries wait retryBase after the first failure, doubling up
// to retryMax.
const (
	retryBase = 30 * time.Second
	retryMax  = 15 * time.Minute
)

func retryDelay(attempts int) time.Duration {
	d := retryBase
	for i := 1; i < attempts && d < retryMax; i++ {
		d *= 2
	}
	return min(d, retryMax)
}

// NewWriter returns the write-back notifier for a data folder.
func NewWriter(dataDir string, st *store.Store, ep Endpoints) *Writer {
	return &Writer{DataDir: dataDir, Store: st, Endpoints: ep}
}

func (w *Writer) now() time.Time {
	if w.Now != nil {
		return w.Now().UTC()
	}
	return time.Now().UTC()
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

// OnBookedTx persists the pending write-back rows inside the booking tx.
func (w *Writer) OnBookedTx(ctx context.Context, tx *store.Tx, b booking.Booking) error {
	return w.enqueueTx(ctx, tx, b)
}

// OnCancelledTx marks the write-back rows pending inside the cancel tx.
func (w *Writer) OnCancelledTx(ctx context.Context, tx *store.Tx, b booking.Booking) error {
	return w.enqueueTx(ctx, tx, b)
}

// OnRescheduledTx marks the write-back rows pending inside the reschedule tx.
func (w *Writer) OnRescheduledTx(ctx context.Context, tx *store.Tx, _, b booking.Booking) error {
	return w.enqueueTx(ctx, tx, b)
}

// OnReassignedTx marks the write-back rows pending inside the reassign tx.
func (w *Writer) OnReassignedTx(ctx context.Context, tx *store.Tx, _, b booking.Booking) error {
	return w.enqueueTx(ctx, tx, b)
}

var writeProviders = []string{providerGoogle, providerCalDAV}

// target is the calendar a provider writes new bookings to; ok is false when
// that provider's write-back is off.
func target(cfg *config.Config, provider string) (string, bool) {
	if cfg == nil {
		return "", false
	}
	switch provider {
	case providerGoogle:
		if g := cfg.Calendar.Google; g != nil && g.Write != "" {
			return g.Write, true
		}
	case providerCalDAV:
		if d := cfg.Calendar.CalDAVWriter(); d != nil {
			return d.Name, true
		}
	}
	return "", false
}

// pendingRows marks the event row of each provider pending, creating it when
// that provider's write-back is on, and returns the rows. A booking change
// resets the retry backoff.
func (w *Writer) pendingRows(ctx context.Context, b booking.Booking, get func(context.Context, int64, string) (store.CalendarEvent, bool, error), put func(context.Context, store.CalendarEvent) error) ([]store.CalendarEvent, error) {
	var cfg *config.Config
	loaded := false
	var out []store.CalendarEvent
	for _, p := range writeProviders {
		ev, ok, err := get(ctx, b.ID, p)
		if err != nil {
			return nil, err
		}
		if ok && ev.State == store.EventAbandoned {
			continue
		}
		if !ok {
			if !loaded {
				cfg, _ = config.LoadConfig(w.DataDir)
				loaded = true
			}
			cal, on := target(cfg, p)
			if !on {
				continue // write-back is off
			}
			ev = store.CalendarEvent{BookingID: b.ID, Provider: p, CalendarID: cal, EventID: eventID(b)}
		}
		ev.State, ev.Attempts, ev.NextTry = store.EventPending, 0, time.Time{}
		if err := put(ctx, ev); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, nil
}

func (w *Writer) enqueueTx(ctx context.Context, tx *store.Tx, b booking.Booking) error {
	_, err := w.pendingRows(ctx, b, tx.CalendarEvent, tx.PutCalendarEvent)
	return err
}

// Booked writes the new booking's event.
func (w *Writer) Booked(ctx context.Context, b booking.Booking) error { return w.changed(ctx, b) }

// Cancelled deletes the booking's event.
func (w *Writer) Cancelled(ctx context.Context, b booking.Booking) error { return w.changed(ctx, b) }

// Rescheduled moves the booking's event.
func (w *Writer) Rescheduled(ctx context.Context, _, b booking.Booking) error {
	return w.changed(ctx, b)
}

// Reassigned updates the booking's event with the new crew.
func (w *Writer) Reassigned(ctx context.Context, _, b booking.Booking) error {
	return w.changed(ctx, b)
}

// eventID is the event id penciled chooses for a booking: only the
// characters Google allows (a-v, 0-9), and the creation time keeps it unique
// if the database is ever deleted and ids start again. It is also the UID
// and resource name of a CalDAV event.
func eventID(b booking.Booking) string {
	return fmt.Sprintf("penciled%dt%d", b.ID, b.CreatedAt.Unix())
}

func (w *Writer) changed(ctx context.Context, b booking.Booking) error {
	cfg, err := config.LoadConfig(w.DataDir)
	if err != nil {
		return err
	}
	rows, err := w.pendingRows(ctx, b, w.Store.CalendarEvent, w.Store.PutCalendarEvent)
	if err != nil {
		return err
	}
	if paused, err := w.Store.IsOutboundPaused(ctx); err != nil {
		return err
	} else if paused {
		return nil
	}
	var errs []error
	for _, ev := range rows {
		errs = append(errs, w.apply(ctx, cfg, ev))
	}
	return errors.Join(errs...)
}

// Retry applies every pending event that is due and returns how many are
// still pending after failing. A CalDAV row that failed waits out its
// backoff first.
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
	pending, err := w.Store.CalendarEvents(ctx, "", store.EventPending)
	if err != nil {
		return 0, err
	}
	now := w.now()
	var errs []error
	for _, ev := range pending {
		if ev.Provider == providerCalDAV && ev.NextTry.After(now) {
			continue
		}
		if err := w.apply(ctx, cfg, ev); err != nil {
			errs = append(errs, fmt.Errorf("booking %d (%s): %w", ev.BookingID, ev.Provider, err))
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
		if errors.Is(err, errCalendarRemoved) {
			ev.State, ev.LastError, ev.NextTry = store.EventAbandoned, err.Error(), time.Time{}
			_ = w.Store.PutCalendarEvent(ctx, ev)
			return nil
		}
		ev.State, ev.LastError = store.EventPending, err.Error()
		if ev.Provider == providerCalDAV {
			ev.Attempts++
			ev.NextTry = w.now().Add(retryDelay(ev.Attempts))
		}
		_ = w.Store.PutCalendarEvent(ctx, ev)
		return err
	}
	if _, perr := w.Store.MarkCalendarEventDone(ctx, ev.BookingID, ev.Provider, updatedAt); perr != nil {
		return perr
	}
	return nil
}

func (w *Writer) push(ctx context.Context, cfg *config.Config, ev store.CalendarEvent) (time.Time, error) {
	switch ev.Provider {
	case providerGoogle:
		if cfg.Calendar.Google == nil {
			return time.Time{}, fmt.Errorf("[calendar.google] is not configured: %w", errCalendarRemoved)
		}
	case providerCalDAV:
		if cfg.Calendar.CalDAVByName(ev.CalendarID) == nil {
			return time.Time{}, fmt.Errorf("[[calendar.caldav]] %q is not configured: %w", ev.CalendarID, errCalendarRemoved)
		}
	default:
		return time.Time{}, fmt.Errorf("unknown calendar provider %q", ev.Provider)
	}
	b, err := w.Store.ByID(ctx, ev.BookingID)
	if err != nil {
		return time.Time{}, err
	}
	if ev.Provider == providerCalDAV {
		c, err := OpenCalDAV(w.DataDir, cfg.Calendar.CalDAVByName(ev.CalendarID), w.CalDAVHTTP)
		if err != nil {
			return b.UpdatedAt, err
		}
		if b.Status != store.StatusConfirmed {
			return b.UpdatedAt, c.remove(ctx, ev.EventID)
		}
		summary, desc := w.eventText(b, cfg.Business.TimeFormat, func(s string) string { return s })
		return b.UpdatedAt, c.put(ctx, ev.EventID, caldavEvent(b, ev.EventID, summary, desc, booking.EventLocation(b), w.now()))
	}
	g, err := OpenGoogle(w.DataDir, cfg.Calendar.Google, w.Endpoints)
	if err != nil {
		return b.UpdatedAt, err
	}
	if b.Status != store.StatusConfirmed {
		return b.UpdatedAt, g.remove(ctx, ev.CalendarID, ev.EventID)
	}
	created, err := g.upsert(ctx, ev.CalendarID, w.event(b, ev.EventID, cfg.Business.TimeFormat))
	if err != nil {
		return b.UpdatedAt, err
	}
	if b.Meeting.Method == config.MethodGoogleMeet && b.Meeting.URL == "" {
		link := meetLink(created)
		if link == "" {
			if conferenceFailed(created) {
				return b.UpdatedAt, errors.New("google calendar: Google Meet link creation failed")
			}
			return b.UpdatedAt, errors.New("google calendar: event created without a Google Meet link")
		}
		changed, err := w.Store.SetBookingMeetingURL(ctx, b.ID, link, cfg.Mail != nil, w.now())
		if err != nil {
			return b.UpdatedAt, err
		}
		if changed && w.OnMeetingLink != nil {
			w.OnMeetingLink()
		}
	}
	return b.UpdatedAt, nil
}

// event is the Google Calendar event for a confirmed booking.
//
// Google Calendar shows a description as HTML, so everything the visitor
// typed is escaped: unescaped, "<ann@example.com>" is read as a tag and
// vanishes, and a note could put a link of the visitor's choosing on the
// owner's calendar. The title and location are plain text there.
func (w *Writer) event(b store.Booking, id, timeFormat string) gEvent {
	summary, desc := w.eventText(b, timeFormat, html.EscapeString)
	loc := time.UTC
	if _, et, err := config.LoadType(w.DataDir, b.EventType); err == nil {
		loc = et.Location
	}
	ev := gEvent{
		ID: id, Status: "confirmed", Summary: summary, Description: desc, Location: booking.EventLocation(b),
		Start:              gTime{DateTime: b.Start.UTC().Format(time.RFC3339), TimeZone: loc.String()},
		End:                gTime{DateTime: b.End.UTC().Format(time.RFC3339), TimeZone: loc.String()},
		ExtendedProperties: privateProps(b.ID),
	}
	if b.Meeting.Method == config.MethodGoogleMeet && b.Meeting.URL == "" {
		ev.ConferenceData = &gConferenceData{
			CreateRequest: &gConferenceCreate{
				RequestID:             id,
				ConferenceSolutionKey: &gConferenceSolution{Type: "hangoutsMeet"},
			},
		}
	}
	return ev
}

// eventText is the title and description of a confirmed booking's event. A
// window booking spans its arrival window, and says so, in the owner's
// clock format. esc escapes what the visitor typed for the description.
func (w *Writer) eventText(b store.Booking, timeFormat string, esc func(string) string) (string, string) {
	name, length, loc := b.EventType, time.Duration(0), time.UTC
	if _, et, err := config.LoadType(w.DataDir, b.EventType); err == nil {
		name, length, loc = et.Name, et.Length, et.Location
	}
	lines := []string{"Booked through penciled (booking " + fmt.Sprint(b.ID) + ").",
		esc("With: " + b.Name + " <" + b.Email + ">")}
	if b.CrewSlug != "" {
		crewLabel := b.CrewSlug
		if cfg, err := config.LoadConfig(w.DataDir); err == nil {
			if cr := cfg.CrewBySlug(b.CrewSlug); cr != nil {
				crewLabel = cr.Name
			}
		}
		lines = append(lines, esc("Crew: "+crewLabel))
	}
	if b.Phone != "" {
		lines = append(lines, esc("Phone: "+b.Phone))
	}
	for _, l := range booking.ViewMeeting(b, "").OwnerLines() {
		lines = append(lines, esc(l))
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
		lines = append(lines, esc("Note: "+b.Note))
	}
	return summary, strings.Join(lines, "\n")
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
