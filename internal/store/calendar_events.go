package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Calendar event write-back states.
const (
	EventPending   = "pending" // the calendar does not yet match the booking
	EventDone      = "done"
	EventAbandoned = "abandoned" // the calendar was removed before the write succeeded
)

// CalendarEvent links a booking to the event written for it on a calendar.
type CalendarEvent struct {
	BookingID  int64
	Provider   string // "google" or "caldav"
	CalendarID string // a Google calendar id, or the [[calendar.caldav]] name
	EventID    string // chosen by penciled, so a retry cannot duplicate it
	State      string
	LastError  string
	Attempts   int       // failures since the last success or booking change
	NextTry    time.Time // zero means at once
}

const calendarEventCols = `booking_id, provider, calendar_id, event_id, state, last_error, attempts, next_attempt_at`

func scanCalendarEvent(sc interface{ Scan(...any) error }) (CalendarEvent, error) {
	var e CalendarEvent
	var next string
	err := sc.Scan(&e.BookingID, &e.Provider, &e.CalendarID, &e.EventID, &e.State, &e.LastError, &e.Attempts, &next)
	if err == nil && next != "" {
		e.NextTry, err = time.Parse(time.RFC3339Nano, next)
	}
	return e, err
}

// CalendarEvent returns the event row of a booking for provider; ok is false
// when there is none.
func (s *Store) CalendarEvent(ctx context.Context, bookingID int64, provider string) (CalendarEvent, bool, error) {
	return calendarEvent(ctx, s.db, bookingID, provider)
}

// CalendarEvent returns the event row of a booking for provider inside tx.
func (tx *Tx) CalendarEvent(ctx context.Context, bookingID int64, provider string) (CalendarEvent, bool, error) {
	return calendarEvent(ctx, tx.q, bookingID, provider)
}

func calendarEvent(ctx context.Context, q querier, bookingID int64, provider string) (CalendarEvent, bool, error) {
	e, err := scanCalendarEvent(q.QueryRowContext(ctx, `SELECT `+calendarEventCols+`
		FROM calendar_events WHERE booking_id = ? AND provider = ?`, bookingID, provider))
	if errors.Is(err, sql.ErrNoRows) {
		return CalendarEvent{}, false, nil
	}
	return e, err == nil, err
}

// PutCalendarEvent inserts or replaces the event row of e.BookingID and e.Provider.
func (s *Store) PutCalendarEvent(ctx context.Context, e CalendarEvent) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		return tx.PutCalendarEvent(ctx, e)
	})
}

// PutCalendarEvent inserts or replaces the event row inside tx.
func (tx *Tx) PutCalendarEvent(ctx context.Context, e CalendarEvent) error {
	next := ""
	if !e.NextTry.IsZero() {
		next = e.NextTry.UTC().Format(time.RFC3339Nano)
	}
	_, err := tx.q.ExecContext(ctx, `INSERT INTO calendar_events (`+calendarEventCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (booking_id, provider) DO UPDATE SET calendar_id = excluded.calendar_id,
		event_id = excluded.event_id, state = excluded.state, last_error = excluded.last_error,
		attempts = excluded.attempts, next_attempt_at = excluded.next_attempt_at`,
		e.BookingID, e.Provider, e.CalendarID, e.EventID, e.State, e.LastError, e.Attempts, next)
	return err
}

// MarkCalendarEventDone marks the event row done only if the booking's
// updated_at still equals expectedUpdatedAt. If the booking was modified
// concurrently while the write-back was in flight, the row stays pending and
// updated is false.
func (s *Store) MarkCalendarEventDone(ctx context.Context, bookingID int64, provider string, expectedUpdatedAt time.Time) (bool, error) {
	var updated bool
	err := s.WithTx(ctx, func(tx *Tx) error {
		res, err := tx.q.ExecContext(ctx, `UPDATE calendar_events
			SET state = ?, last_error = '', attempts = 0, next_attempt_at = ''
			WHERE booking_id = ? AND provider = ?
			  AND EXISTS (SELECT 1 FROM bookings WHERE id = ? AND updated_at = ?)`,
			EventDone, bookingID, provider, bookingID, formatTime(expectedUpdatedAt))
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		updated = n > 0
		return nil
	})
	return updated, err
}

// AbandonCalendarEvents marks every pending event row for provider and
// calendarID (or every calendar of provider when calendarID is "") as
// abandoned, returning the number of rows updated.
func (s *Store) AbandonCalendarEvents(ctx context.Context, provider, calendarID, reason string) (int64, error) {
	var n int64
	err := s.WithTx(ctx, func(tx *Tx) error {
		res, err := tx.q.ExecContext(ctx, `UPDATE calendar_events
			SET state = ?, last_error = ?, next_attempt_at = ''
			WHERE provider = ? AND (? = '' OR calendar_id = ?) AND state = ?`,
			EventAbandoned, reason, provider, calendarID, calendarID, EventPending)
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		return nil
	})
	return n, err
}

// CalendarEvents lists the event rows of provider (of every provider when
// provider is ""), all of them when state is "", ordered by booking id.
func (s *Store) CalendarEvents(ctx context.Context, provider, state string) ([]CalendarEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+calendarEventCols+`
		FROM calendar_events WHERE (? = '' OR provider = ?) AND (? = '' OR state = ?) ORDER BY booking_id, provider`,
		provider, provider, state, state)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CalendarEvent{}
	for rows.Next() {
		e, err := scanCalendarEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
