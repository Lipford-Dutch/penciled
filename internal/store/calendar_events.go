package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Calendar event write-back states.
const (
	EventPending = "pending" // the calendar does not yet match the booking
	EventDone    = "done"
)

// CalendarEvent links a booking to the event written for it on a calendar.
type CalendarEvent struct {
	BookingID  int64
	Provider   string // "google"
	CalendarID string
	EventID    string // chosen by penciled, so a retry cannot duplicate it
	State      string
	LastError  string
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
	var e CalendarEvent
	err := q.QueryRowContext(ctx, `SELECT booking_id, provider, calendar_id, event_id, state, last_error
		FROM calendar_events WHERE booking_id = ? AND provider = ?`, bookingID, provider).
		Scan(&e.BookingID, &e.Provider, &e.CalendarID, &e.EventID, &e.State, &e.LastError)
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
	_, err := tx.q.ExecContext(ctx, `INSERT INTO calendar_events
		(booking_id, provider, calendar_id, event_id, state, last_error) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (booking_id, provider) DO UPDATE SET calendar_id = excluded.calendar_id,
		event_id = excluded.event_id, state = excluded.state, last_error = excluded.last_error`,
		e.BookingID, e.Provider, e.CalendarID, e.EventID, e.State, e.LastError)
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
			SET state = ?, last_error = ''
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

// CalendarEvents lists the event rows of provider, all of them when state is
// "", ordered by booking id.
func (s *Store) CalendarEvents(ctx context.Context, provider, state string) ([]CalendarEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT booking_id, provider, calendar_id, event_id, state, last_error
		FROM calendar_events WHERE provider = ? AND (? = '' OR state = ?) ORDER BY booking_id`,
		provider, state, state)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CalendarEvent{}
	for rows.Next() {
		var e CalendarEvent
		if err := rows.Scan(&e.BookingID, &e.Provider, &e.CalendarID, &e.EventID, &e.State, &e.LastError); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
