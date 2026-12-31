package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Mail log constants.
const (
	MailKindConfirmation = "confirmation"
	MailKindOnTheWay     = "on_the_way"
	MailKindCompleted    = "completed"
	MailKindMeetingLink  = "meeting_link"

	MailRoleVisitor = "visitor"
	MailRoleOwner   = "owner"

	MailStatusSent    = "sent"
	MailStatusFailed  = "failed"
	MailStatusOff     = "off"
	MailStatusPending = "pending"
	MailStatusSkipped = "skipped"
)

// MailOutboxJob is one durable async mail delivery job in mail_outbox.
type MailOutboxJob struct {
	ID        int64
	BookingID int64
	Kind      string
	OldStart  time.Time
	OldEnd    time.Time
	Note      string
	Status    string
	// BookingStart is the booking start a job-status mail was queued for;
	// zero for other kinds. A start that no longer matches skips the mail.
	BookingStart time.Time
	Attempts     int
	NextTryAt    time.Time
	LastError    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// Which of the two emails of the job have gone out.
	VisitorSent, OwnerSent bool
}

// Sent reports whether the email to role has gone out in an earlier try. It is
// false without a job.
func (j *MailOutboxJob) Sent(role string) bool {
	return j != nil && (role == MailRoleVisitor && j.VisitorSent || role == MailRoleOwner && j.OwnerSent)
}

// MailLog is one row of the mail_log table.
type MailLog struct {
	ID            int64
	BookingID     int64
	Kind          string
	RecipientRole string
	Status        string
	Error         string
	At            time.Time
}

// MailSummary is the aggregated latest mail status for one booking.
type MailSummary struct {
	Status string // "sent", "failed", or "off"
	Error  string // non-empty when Status is "failed"
}

// RecordMail inserts one mail delivery attempt into mail_log.
func (s *Store) RecordMail(ctx context.Context, m MailLog) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `INSERT INTO mail_log
			(booking_id, kind, recipient_role, status, error, at)
			VALUES (?, ?, ?, ?, ?, ?)`,
			m.BookingID, m.Kind, m.RecipientRole, m.Status, m.Error, formatTime(m.At))
		return err
	})
}

// NextICSSequence allocates the next iCalendar SEQUENCE number for bookingID.
// The first call returns 0; each subsequent call increments by 1.
func (s *Store) NextICSSequence(ctx context.Context, bookingID int64) (int, error) {
	var seq int
	err := s.WithTx(ctx, func(tx *Tx) error {
		return tx.q.QueryRowContext(ctx, `INSERT INTO booking_ics (booking_id, sequence)
			VALUES (?, 0)
			ON CONFLICT(booking_id) DO UPDATE SET sequence = sequence + 1
			RETURNING sequence`, bookingID).Scan(&seq)
	})
	return seq, err
}

// MailLogs returns every mail_log entry for bookingID in insertion order.
func (s *Store) MailLogs(ctx context.Context, bookingID int64) ([]MailLog, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, booking_id, kind, recipient_role, status, error, at
		FROM mail_log WHERE booking_id = ? ORDER BY id`, bookingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailLog{}
	for rows.Next() {
		var m MailLog
		var at string
		if err := rows.Scan(&m.ID, &m.BookingID, &m.Kind, &m.RecipientRole, &m.Status, &m.Error, &at); err != nil {
			return nil, err
		}
		t, err := parseTime(at)
		if err != nil {
			return nil, fmt.Errorf("mail_log %d: %w", m.ID, err)
		}
		m.At = t
		out = append(out, m)
	}
	return out, rows.Err()
}

// LatestMailStatus returns the latest mail status for each booking id in ids.
// Bookings with no mail_log entries are omitted from the map (callers treat
// missing entries as MailStatusOff). If either the latest visitor or latest
// owner delivery failed, the booking's status is MailStatusFailed.
func (s *Store) LatestMailStatus(ctx context.Context, ids []int64) (map[int64]MailSummary, error) {
	out := make(map[int64]MailSummary, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	q := `SELECT m.booking_id, m.status, m.error
		FROM mail_log m
		JOIN (
			SELECT booking_id, recipient_role, MAX(id) AS max_id
			FROM mail_log
			WHERE booking_id IN (` + strings.Join(placeholders, ",") + `)
			GROUP BY booking_id, recipient_role
		) latest ON m.id = latest.max_id
		ORDER BY m.booking_id, m.id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var status, errMsg string
		if err := rows.Scan(&id, &status, &errMsg); err != nil {
			return nil, err
		}
		cur, exists := out[id]
		if !exists {
			out[id] = MailSummary{Status: status, Error: errMsg}
			continue
		}
		if status == MailStatusFailed {
			if cur.Status != MailStatusFailed {
				out[id] = MailSummary{Status: MailStatusFailed, Error: errMsg}
			} else if errMsg != "" && cur.Error == "" {
				cur.Error = errMsg
				out[id] = cur
			}
		}
	}
	return out, rows.Err()
}

// VisitorMail says whether the visitor's latest mail about a booking has
// gone out (MailStatusSent), waits for its first try (MailStatusPending),
// could not be sent (MailStatusFailed), or was never asked for because mail
// is off (MailStatusOff).
func (s *Store) VisitorMail(ctx context.Context, bookingID int64) (string, error) {
	var kind, status string
	var attempts int
	var visitorSent bool
	err := s.db.QueryRowContext(ctx, `SELECT kind, status, attempts, visitor_sent FROM mail_outbox
		WHERE booking_id = ? AND status <> ? ORDER BY id DESC LIMIT 1`, bookingID, MailStatusSkipped).Scan(&kind, &status, &attempts, &visitorSent)
	if errors.Is(err, sql.ErrNoRows) {
		return MailStatusOff, nil
	}
	if err != nil {
		return "", err
	}
	if status == MailStatusPending && attempts == 0 && !visitorSent {
		return MailStatusPending, nil
	}
	// The job covers both mails; the log says how the visitor's own went.
	var logged string
	err = s.db.QueryRowContext(ctx, `SELECT status FROM mail_log
		WHERE booking_id = ? AND kind = ? AND recipient_role = ? ORDER BY id DESC LIMIT 1`,
		bookingID, kind, MailRoleVisitor).Scan(&logged)
	if errors.Is(err, sql.ErrNoRows) {
		return MailStatusOff, nil
	}
	return logged, err
}

// EnqueueMail inserts a pending mail delivery job inside tx.
func (tx *Tx) EnqueueMail(ctx context.Context, job MailOutboxJob) (int64, error) {
	oldStart, oldEnd, bookingStart := "", "", ""
	if !job.BookingStart.IsZero() {
		bookingStart = formatTime(job.BookingStart)
	}
	if !job.OldStart.IsZero() {
		oldStart = formatTime(job.OldStart)
	}
	if !job.OldEnd.IsZero() {
		oldEnd = formatTime(job.OldEnd)
	}
	now := job.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nextTry := job.NextTryAt
	if nextTry.IsZero() {
		nextTry = now
	}
	res, err := tx.q.ExecContext(ctx, `INSERT INTO mail_outbox
		(booking_id, kind, old_start, old_end, note, booking_start, status, attempts, next_try_at, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, '', ?, ?)`,
		job.BookingID, job.Kind, oldStart, oldEnd, job.Note, bookingStart, MailStatusPending, formatTime(nextTry), formatTime(now), formatTime(now))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// DueMailOutbox returns up to limit pending mail jobs whose next_try_at <= now.
func (s *Store) DueMailOutbox(ctx context.Context, now time.Time, limit int) ([]MailOutboxJob, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, booking_id, kind, old_start, old_end, note, booking_start, status, attempts, next_try_at, last_error, created_at, updated_at, visitor_sent, owner_sent
		FROM mail_outbox WHERE status = ? AND next_try_at <= ? ORDER BY id LIMIT ?`,
		MailStatusPending, formatTime(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MailOutboxJob
	for rows.Next() {
		var j MailOutboxJob
		var oldStart, oldEnd, bookingStart, nextTry, created, updated string
		if err := rows.Scan(&j.ID, &j.BookingID, &j.Kind, &oldStart, &oldEnd, &j.Note, &bookingStart, &j.Status, &j.Attempts, &nextTry, &j.LastError, &created, &updated, &j.VisitorSent, &j.OwnerSent); err != nil {
			return nil, err
		}
		if oldStart != "" {
			if j.OldStart, err = parseTime(oldStart); err != nil {
				return nil, err
			}
		}
		if oldEnd != "" {
			if j.OldEnd, err = parseTime(oldEnd); err != nil {
				return nil, err
			}
		}
		if bookingStart != "" {
			if j.BookingStart, err = parseTime(bookingStart); err != nil {
				return nil, err
			}
		}
		if j.NextTryAt, err = parseTime(nextTry); err != nil {
			return nil, err
		}
		if j.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		if j.UpdatedAt, err = parseTime(updated); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// MarkMailRecipientSent notes that the job's email to one recipient has gone
// out, so that no later try, by itself or by hand, sends it again.
func (s *Store) MarkMailRecipientSent(ctx context.Context, id int64, role string) error {
	column := "visitor_sent"
	if role == MailRoleOwner {
		column = "owner_sent"
	}
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE mail_outbox SET `+column+` = 1 WHERE id = ?`, id)
		return err
	})
}

// MarkMailOutboxSent marks job id as sent.
func (s *Store) MarkMailOutboxSent(ctx context.Context, id int64, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE mail_outbox SET status = ?, last_error = '', updated_at = ? WHERE id = ?`,
			MailStatusSent, formatTime(now), id)
		return err
	})
}

// MarkMailOutboxRetry records a failed attempt and schedules a retry at nextTryAt.
func (s *Store) MarkMailOutboxRetry(ctx context.Context, id int64, attempts int, nextTryAt time.Time, errMsg string, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE mail_outbox SET status = ?, attempts = ?, next_try_at = ?, last_error = ?, updated_at = ? WHERE id = ?`,
			MailStatusPending, attempts, formatTime(nextTryAt), errMsg, formatTime(now), id)
		return err
	})
}

// MarkMailOutboxFailed permanently marks job id as failed after exhausting retries.
func (s *Store) MarkMailOutboxFailed(ctx context.Context, id int64, attempts int, errMsg string, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE mail_outbox SET status = ?, attempts = ?, last_error = ?, updated_at = ? WHERE id = ?`,
			MailStatusFailed, attempts, errMsg, formatTime(now), id)
		return err
	})
}

// PendingMailCount returns the number of mail outbox jobs currently pending delivery.
func (s *Store) PendingMailCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_outbox WHERE status = ?`, MailStatusPending).Scan(&n)
	return n, err
}

// FailedMailCount returns the number of mail outbox jobs that permanently failed
// plus any pending jobs that have already failed at least one attempt.
func (s *Store) FailedMailCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_outbox
		WHERE status = ? OR (status = ? AND attempts > 0)`,
		MailStatusFailed, MailStatusPending).Scan(&n)
	return n, err
}
