package store

import (
	"context"
	"time"
)

// Webhook event types for job status, held for undo and checked at send time.
const (
	WebhookOnTheWay  = "booking.on_the_way"
	WebhookCompleted = "booking.completed"
)

// staleStatusWebhook matches a held status delivery (d) whose booking is no
// longer confirmed, no longer starts at the start it was queued for, or no
// longer carries the status.
const staleStatusWebhook = `d.booking_id > 0 AND NOT EXISTS (
 SELECT 1 FROM bookings b WHERE b.id = d.booking_id AND b.status = 'confirmed' AND b.start_utc = d.booking_start
 AND ((d.event_type = '` + WebhookOnTheWay + `' AND b.on_the_way_sent_at <> '')
   OR (d.event_type = '` + WebhookCompleted + `' AND b.completed_at <> '')))`

// skipStaleStatusWebhooks marks due status deliveries that no longer apply
// as skipped, so ClaimWebhook never hands them out.
func skipStaleStatusWebhooks(ctx context.Context, tx *Tx, now time.Time) error {
	_, err := tx.q.ExecContext(ctx, `UPDATE webhook_deliveries AS d SET status = 'skipped',
 last_error = 'the booking was cancelled, moved or its status undone'
 WHERE d.status = 'pending' AND d.next_attempt_at <= ? AND `+staleStatusWebhook, now.Unix())
	return err
}

// DropHeldStatus removes the status mail (mailKind) and webhook deliveries
// (webhookKind) for bookingID that have not been tried yet. Undo calls it
// inside the transaction that clears the status.
func (tx *Tx) DropHeldStatus(ctx context.Context, bookingID int64, mailKind, webhookKind string) error {
	if _, err := tx.q.ExecContext(ctx, `DELETE FROM mail_outbox
		WHERE booking_id = ? AND kind = ? AND status = ? AND attempts = 0`,
		bookingID, mailKind, MailStatusPending); err != nil {
		return err
	}
	_, err := tx.q.ExecContext(ctx, `DELETE FROM webhook_deliveries
		WHERE booking_id = ? AND event_type = ? AND status = 'pending' AND attempts = 0`,
		bookingID, webhookKind)
	return err
}

// MarkMailOutboxSkipped marks job id as skipped: it no longer applies (the
// booking was cancelled or moved, or its status was undone) and is never sent.
func (s *Store) MarkMailOutboxSkipped(ctx context.Context, id int64, reason string, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE mail_outbox SET status = ?, last_error = ?, updated_at = ? WHERE id = ?`,
			MailStatusSkipped, reason, formatTime(now), id)
		return err
	})
}
