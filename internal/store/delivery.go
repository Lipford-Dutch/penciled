package store

import (
	"context"
	"encoding/json"
	"slices"
	"time"
)

// Delivery item kinds and states for the owner's delivery page.
const (
	DeliveryKindMail     = "mail"
	DeliveryKindReminder = "reminder"
	DeliveryKindCalendar = "calendar"
	DeliveryKindWebhook  = "webhook"

	DeliveryStateFailed   = "failed"
	DeliveryStateRetrying = "retrying"
	DeliveryStateHeld     = "held"
)

// DeliveryItem is one failed, retrying or held outbound item (email, reminder,
// calendar write or webhook delivery).
type DeliveryItem struct {
	Kind      string
	ID        int64
	Provider  string        // "google" or "caldav" for calendar items
	SubKind   string        // mail kind, calendar id, or webhook event
	Lead      time.Duration // reminder only
	BookingID int64         // 0 when not tied to a single appointment
	State     string        // "failed", "retrying" or "held"
	Attempts  int
	Leased    bool // a webhook send may still be in progress
	Error     string
	At        time.Time
}

// DeliveryItems returns all failed, retrying and held outbound items.
// Skipped items are not failures and are excluded.
func (s *Store) DeliveryItems(ctx context.Context, now time.Time) ([]DeliveryItem, error) {
	paused, err := s.IsOutboundPaused(ctx)
	if err != nil {
		return nil, err
	}
	var items []DeliveryItem

	if list, err := s.deliveryMailItems(ctx, paused, now); err != nil {
		return nil, err
	} else {
		items = append(items, list...)
	}
	if list, err := s.deliveryReminderItems(ctx, paused, now); err != nil {
		return nil, err
	} else {
		items = append(items, list...)
	}
	if list, err := s.deliveryCalendarItems(ctx, paused); err != nil {
		return nil, err
	} else {
		items = append(items, list...)
	}
	if list, err := s.deliveryWebhookItems(ctx, paused, now); err != nil {
		return nil, err
	} else {
		items = append(items, list...)
	}

	rank := func(st string) int {
		switch st {
		case DeliveryStateFailed:
			return 0
		case DeliveryStateRetrying:
			return 1
		default:
			return 2
		}
	}
	slices.SortFunc(items, func(a, b DeliveryItem) int {
		if ra, rb := rank(a.State), rank(b.State); ra != rb {
			return ra - rb
		}
		if !a.At.Equal(b.At) {
			if a.At.After(b.At) {
				return -1
			}
			return 1
		}
		if a.ID > b.ID {
			return -1
		}
		if a.ID < b.ID {
			return 1
		}
		return 0
	})
	return items, nil
}

func (s *Store) deliveryMailItems(ctx context.Context, paused bool, now time.Time) ([]DeliveryItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, booking_id, kind, status, attempts, next_try_at, last_error, updated_at
		FROM mail_outbox WHERE status IN (?, ?) ORDER BY id DESC`,
		MailStatusFailed, MailStatusPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeliveryItem
	for rows.Next() {
		var id, bid int64
		var kind, status, nextStr, lastErr, updStr string
		var attempts int
		if err := rows.Scan(&id, &bid, &kind, &status, &attempts, &nextStr, &lastErr, &updStr); err != nil {
			return nil, err
		}
		nextTry, _ := parseTime(nextStr)
		upd, _ := parseTime(updStr)
		var state string
		switch {
		case status == MailStatusFailed:
			state = DeliveryStateFailed
		case attempts > 0:
			state = DeliveryStateRetrying
		case paused || nextTry.After(now):
			state = DeliveryStateHeld
		default:
			continue
		}
		out = append(out, DeliveryItem{
			Kind:      DeliveryKindMail,
			ID:        id,
			SubKind:   kind,
			BookingID: bid,
			State:     state,
			Attempts:  attempts,
			Error:     lastErr,
			At:        upd,
		})
	}
	return out, rows.Err()
}

func (s *Store) deliveryReminderItems(ctx context.Context, paused bool, now time.Time) ([]DeliveryItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, booking_id, lead_minutes, status, attempts, due_at, last_error, updated_at
		FROM mail_reminders WHERE status IN (?, ?) ORDER BY id DESC`,
		ReminderFailed, ReminderPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeliveryItem
	for rows.Next() {
		var id, bid, leadMin int64
		var status, dueStr, lastErr, updStr string
		var attempts int
		if err := rows.Scan(&id, &bid, &leadMin, &status, &attempts, &dueStr, &lastErr, &updStr); err != nil {
			return nil, err
		}
		due, _ := parseTime(dueStr)
		upd, _ := parseTime(updStr)
		var state string
		switch {
		case status == ReminderFailed:
			state = DeliveryStateFailed
		case attempts > 0:
			state = DeliveryStateRetrying
		case paused && !due.After(now):
			state = DeliveryStateHeld
		default:
			continue
		}
		out = append(out, DeliveryItem{
			Kind:      DeliveryKindReminder,
			ID:        id,
			Lead:      time.Duration(leadMin) * time.Minute,
			BookingID: bid,
			State:     state,
			Attempts:  attempts,
			Error:     lastErr,
			At:        upd,
		})
	}
	return out, rows.Err()
}

func (s *Store) deliveryCalendarItems(ctx context.Context, paused bool) ([]DeliveryItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.booking_id, e.provider, e.calendar_id, e.last_error, e.attempts, e.next_attempt_at, b.updated_at, b.meeting_method, b.meeting_url
		FROM calendar_events e
		JOIN bookings b ON b.id = e.booking_id
		WHERE e.state = ? ORDER BY e.booking_id DESC, e.provider`, EventPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeliveryItem
	for rows.Next() {
		var bid int64
		var provider, calID, lastErr, nextStr, bUpdStr, meetMethod, meetURL string
		var attempts int
		if err := rows.Scan(&bid, &provider, &calID, &lastErr, &attempts, &nextStr, &bUpdStr, &meetMethod, &meetURL); err != nil {
			return nil, err
		}
		at, _ := parseTime(bUpdStr)
		if nextStr != "" {
			if nt, err := time.Parse(time.RFC3339Nano, nextStr); err == nil {
				at = nt
			}
		}
		var state string
		switch {
		case attempts > 0 || lastErr != "":
			state = DeliveryStateFailed
		case paused:
			state = DeliveryStateHeld
		default:
			continue
		}
		subKind := calID
		if provider == "google" && meetMethod == "google_meet" && meetURL == "" {
			subKind = calID + " · Google Meet link"
		}
		out = append(out, DeliveryItem{
			Kind:      DeliveryKindCalendar,
			ID:        bid,
			Provider:  provider,
			SubKind:   subKind,
			BookingID: bid,
			State:     state,
			Attempts:  attempts,
			Error:     lastErr,
			At:        at,
		})
	}
	return out, rows.Err()
}

// A large clock correction can strand even the first send. A visit status
// held for undo has no lease, so neither retry button can release it.
const stalledWebhook = "(lease_id <> '' AND next_attempt_at > ?)"

func (s *Store) deliveryWebhookItems(ctx context.Context, paused bool, now time.Time) ([]DeliveryItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.id, d.event_type, d.payload, d.status, d.attempts, d.next_attempt_at, d.last_error, d.booking_id, w.name,
		d.lease_id <> '', `+stalledWebhook+`
		FROM webhook_deliveries d
		JOIN webhooks w ON w.id = d.webhook_id
		WHERE w.enabled = 1 AND d.status IN ('failed', 'pending') ORDER BY d.id DESC`, now.Add(maxWebhookLeaseAhead).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeliveryItem
	for rows.Next() {
		var id, nextUnix, bid int64
		var eventType, payload, status, lastErr, hookName string
		var attempts int
		var leased, stalled bool
		if err := rows.Scan(&id, &eventType, &payload, &status, &attempts, &nextUnix, &lastErr, &bid, &hookName, &leased, &stalled); err != nil {
			return nil, err
		}
		var state string
		switch {
		case status == "failed":
			state = DeliveryStateFailed
		case attempts > 0 || stalled:
			state = DeliveryStateRetrying
		case paused || nextUnix > now.Unix():
			state = DeliveryStateHeld
		default:
			continue
		}
		if bid == 0 {
			bid = webhookPayloadBookingID(payload)
		}
		var at time.Time
		if nextUnix > 0 {
			at = time.Unix(nextUnix, 0).UTC()
		}
		out = append(out, DeliveryItem{
			Kind:      DeliveryKindWebhook,
			Leased:    status == "pending" && leased && !stalled,
			ID:        id,
			SubKind:   hookName + " · " + eventType,
			BookingID: bid,
			State:     state,
			Attempts:  attempts,
			Error:     lastErr,
			At:        at,
		})
	}
	return out, rows.Err()
}

func webhookPayloadBookingID(payload string) int64 {
	var env struct {
		Data struct {
			BookingID int64 `json:"booking_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(payload), &env); err == nil {
		return env.Data.BookingID
	}
	return 0
}

// FailedDeliveryCount returns the count of failed or retrying outbound items
// across email, reminders, calendar writes and enabled webhooks.
func (s *Store) FailedDeliveryCount(ctx context.Context, now time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM mail_outbox WHERE status = ? OR (status = ? AND attempts > 0)) +
		(SELECT COUNT(*) FROM mail_reminders WHERE status = ? OR (status = ? AND attempts > 0)) +
		(SELECT COUNT(*) FROM calendar_events WHERE state = ? AND (attempts > 0 OR last_error <> '')) +
		(SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id
			WHERE w.enabled = 1 AND (d.status = 'failed' OR (d.status = 'pending' AND (d.attempts > 0 OR `+stalledWebhook+`))))`,
		MailStatusFailed, MailStatusPending,
		ReminderFailed, ReminderPending,
		EventPending, now.Add(maxWebhookLeaseAhead).Unix()).Scan(&n)
	return n, err
}

// Allow the clock to step back during a send. Only Retry uses this margin.
// Workers still reclaim interrupted sends after the original minute.
const maxWebhookLeaseAhead = webhookLease + 5*time.Minute

// An older server can leave a lease ID on a failed row.
const retryWebhook = `UPDATE webhook_deliveries
	SET status = 'pending', attempts = 0, next_attempt_at = ?1, lease_id = '', last_error = '', last_status_code = 0
	WHERE (status = 'failed' OR (status = 'pending' AND
		((attempts > 0 AND (lease_id = '' OR next_attempt_at <= ?1)) OR ` + stalledWebhook + `)))`

// RetryDeliveryItem resets one failed or retrying outbound item so the
// background worker tries it again immediately.
func (s *Store) RetryDeliveryItem(ctx context.Context, kind string, id int64, provider string, now time.Time) (bool, error) {
	started := time.Now()
	var updated bool
	err := s.WithTx(ctx, func(tx *Tx) error {
		ts := formatTime(now)
		var res interface{ RowsAffected() (int64, error) }
		var err error
		switch kind {
		case DeliveryKindMail:
			res, err = tx.q.ExecContext(ctx, `UPDATE mail_outbox
				SET status = ?, attempts = 0, next_try_at = ?, last_error = '', updated_at = ?
				WHERE id = ? AND status IN (?, ?)`,
				MailStatusPending, ts, ts, id, MailStatusFailed, MailStatusPending)
		case DeliveryKindReminder:
			res, err = tx.q.ExecContext(ctx, `UPDATE mail_reminders
				SET status = ?, attempts = 0, next_try_at = ?, last_error = '', updated_at = ?
				WHERE id = ? AND status IN (?, ?)`,
				ReminderPending, ts, ts, id, ReminderFailed, ReminderPending)
		case DeliveryKindCalendar:
			res, err = tx.q.ExecContext(ctx, `UPDATE calendar_events
				SET attempts = 0, next_attempt_at = '', last_error = ''
				WHERE booking_id = ? AND provider = ? AND state = ?`,
				id, provider, EventPending)
		case DeliveryKindWebhook:
			// A worker may have claimed the row while we waited for the write lock.
			res, err = tx.q.ExecContext(ctx, retryWebhook+" AND id = ?", now.Unix(), now.Add(time.Since(started)+maxWebhookLeaseAhead).Unix(), id)
		default:
			return nil
		}
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		updated = n > 0
		return nil
	})
	return updated, err
}

// RetryAllFailedDeliveries resets every failed or retrying outbound item so
// the background workers try them again immediately.
func (s *Store) RetryAllFailedDeliveries(ctx context.Context, now time.Time) (int64, error) {
	started := time.Now()
	var total int64
	err := s.WithTx(ctx, func(tx *Tx) error {
		total = 0
		ts := formatTime(now)
		stmts := []struct {
			q    string
			args []any
		}{
			{`UPDATE mail_outbox SET status = ?, attempts = 0, next_try_at = ?, last_error = '', updated_at = ?
				WHERE status = ? OR (status = ? AND attempts > 0)`,
				[]any{MailStatusPending, ts, ts, MailStatusFailed, MailStatusPending}},
			{`UPDATE mail_reminders SET status = ?, attempts = 0, next_try_at = ?, last_error = '', updated_at = ?
				WHERE status = ? OR (status = ? AND attempts > 0)`,
				[]any{ReminderPending, ts, ts, ReminderFailed, ReminderPending}},
			{`UPDATE calendar_events SET attempts = 0, next_attempt_at = '', last_error = ''
				WHERE state = ? AND (attempts > 0 OR last_error <> '')`,
				[]any{EventPending}},
			{retryWebhook + " AND webhook_id IN (SELECT id FROM webhooks WHERE enabled = 1)",
				[]any{now.Unix(), now.Add(time.Since(started) + maxWebhookLeaseAhead).Unix()}},
		}
		for _, st := range stmts {
			res, err := tx.q.ExecContext(ctx, st.q, st.args...)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			total += n
		}
		return nil
	})
	return total, err
}
