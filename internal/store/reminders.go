package store

import (
	"context"
	"time"
)

// Reminder statuses (mail_reminders.status).
const (
	ReminderPending   = "pending"
	ReminderSending   = "sending"
	ReminderSent      = "sent"
	ReminderFailed    = "failed"
	ReminderCancelled = "cancelled"
	ReminderSkipped   = "skipped"
)

// Reminder is one reminder email queued for a booking.
type Reminder struct {
	ID           int64
	BookingID    int64
	Lead         time.Duration // how long before BookingStart it is sent
	BookingStart time.Time     // the booking start it was queued for
	DueAt        time.Time     // BookingStart - Lead
	Status       string
	Attempts     int
	NextTryAt    time.Time
	LastError    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const reminderCols = `id, booking_id, lead_minutes, booking_start, due_at, status, attempts,
	next_try_at, last_error, created_at, updated_at`

// ScheduleReminders queues one reminder per lead for a booking starting at
// start. A reminder whose time is not after now is not queued. Scheduling
// the same (booking, lead, start) again never makes a second row: a
// cancelled one comes back to pending, and any other is left as it is, so a
// reminder that was sent is never sent again.
func (tx *Tx) ScheduleReminders(ctx context.Context, bookingID int64, start time.Time, leads []time.Duration, now time.Time) error {
	for _, lead := range leads {
		due := start.Add(-lead)
		if !due.After(now) || lead < time.Minute {
			continue
		}
		_, err := tx.q.ExecContext(ctx, `INSERT INTO mail_reminders
			(booking_id, lead_minutes, booking_start, due_at, status, attempts, next_try_at, last_error, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 0, ?, '', ?, ?)
			ON CONFLICT (booking_id, lead_minutes, booking_start) DO UPDATE SET
				status = excluded.status, attempts = 0, next_try_at = excluded.next_try_at,
				last_error = '', updated_at = excluded.updated_at
			WHERE mail_reminders.status = ?`,
			bookingID, int64(lead/time.Minute), formatTime(start), formatTime(due), ReminderPending,
			formatTime(due), formatTime(now), formatTime(now), ReminderCancelled)
		if err != nil {
			return err
		}
	}
	return nil
}

// CancelReminders stops every reminder of a booking that has not gone out,
// because the booking was cancelled or moved. It returns how many it stopped.
func (tx *Tx) CancelReminders(ctx context.Context, bookingID int64, now time.Time) (int64, error) {
	res, err := tx.q.ExecContext(ctx, `UPDATE mail_reminders SET status = ?, updated_at = ?
		WHERE booking_id = ? AND status = ?`,
		ReminderCancelled, formatTime(now), bookingID, ReminderPending)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DueReminders returns up to limit pending reminders whose next try is at or
// before now, the oldest due first.
func (s *Store) DueReminders(ctx context.Context, now time.Time, limit int) ([]Reminder, error) {
	if limit <= 0 {
		limit = 20
	}
	return s.queryReminders(ctx, `SELECT `+reminderCols+` FROM mail_reminders
		WHERE status = ? AND next_try_at <= ? ORDER BY due_at, id LIMIT ?`,
		ReminderPending, formatTime(now), limit)
}

// Reminders lists every reminder queued for a booking, in queue order.
func (s *Store) Reminders(ctx context.Context, bookingID int64) ([]Reminder, error) {
	return s.queryReminders(ctx, `SELECT `+reminderCols+` FROM mail_reminders
		WHERE booking_id = ? ORDER BY id`, bookingID)
}

// ClaimReminder moves a pending reminder to sending. It reports false when
// another worker, a cancel or a reschedule got to it first; only the caller
// that claimed it may send it.
func (s *Store) ClaimReminder(ctx context.Context, id int64, now time.Time) (bool, error) {
	var n int64
	err := s.WithTx(ctx, func(tx *Tx) error {
		res, err := tx.q.ExecContext(ctx, `UPDATE mail_reminders SET status = ?, updated_at = ?
			WHERE id = ? AND status = ?`, ReminderSending, formatTime(now), id, ReminderPending)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n == 1, err
}

// FinishReminder records the end of one attempt: sent, failed, skipped or
// cancelled for good, or pending again with a retry at nextTry.
func (s *Store) FinishReminder(ctx context.Context, id int64, status string, attempts int, nextTry time.Time, errMsg string, now time.Time) error {
	if nextTry.IsZero() {
		nextTry = now
	}
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE mail_reminders SET status = ?, attempts = ?, next_try_at = ?,
			last_error = ?, updated_at = ? WHERE id = ?`,
			status, attempts, formatTime(nextTry), errMsg, formatTime(now), id)
		return err
	})
}

// SkipReminder marks a pending reminder skipped without trying to send it.
func (s *Store) SkipReminder(ctx context.Context, id int64, reason string, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE mail_reminders SET status = ?, last_error = ?, updated_at = ?
			WHERE id = ? AND status = ?`, ReminderSkipped, reason, formatTime(now), id, ReminderPending)
		return err
	})
}

// FailStuckReminders marks reminders that have been sending since before
// cutoff as failed. They were claimed by a worker that stopped mid-send, so
// it is not known whether they went out; they are never retried, so no one
// gets the same reminder twice.
func (s *Store) FailStuckReminders(ctx context.Context, cutoff, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE mail_reminders SET status = ?,
			last_error = 'interrupted while sending; not retried in case it went out', updated_at = ?
			WHERE status = ? AND updated_at < ?`,
			ReminderFailed, formatTime(now), ReminderSending, formatTime(cutoff))
		return err
	})
}

func (s *Store) queryReminders(ctx context.Context, query string, args ...any) ([]Reminder, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Reminder
	for rows.Next() {
		var r Reminder
		var lead int64
		var start, due, next, created, updated string
		if err := rows.Scan(&r.ID, &r.BookingID, &lead, &start, &due, &r.Status, &r.Attempts,
			&next, &r.LastError, &created, &updated); err != nil {
			return nil, err
		}
		r.Lead = time.Duration(lead) * time.Minute
		for _, p := range []struct {
			dst *time.Time
			src string
		}{{&r.BookingStart, start}, {&r.DueAt, due}, {&r.NextTryAt, next}, {&r.CreatedAt, created}, {&r.UpdatedAt, updated}} {
			if *p.dst, err = parseTime(p.src); err != nil {
				return nil, err
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
