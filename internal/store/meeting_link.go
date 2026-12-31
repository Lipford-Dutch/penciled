package store

import (
	"context"
	"time"
)

// SetBookingMeetingURL records the generated Google Meet link on a confirmed
// google_meet booking without overwriting an existing link or changing
// updated_at (so MarkCalendarEventDone still matches). When mailOn is true,
// any waiting confirmation email is released immediately, or a follow-up
// "meeting_link" email is queued if confirmation already went out.
func (s *Store) SetBookingMeetingURL(ctx context.Context, bookingID int64, rawURL string, mailOn bool, now time.Time) (bool, error) {
	var changed bool
	err := s.WithTx(ctx, func(tx *Tx) error {
		res, err := tx.q.ExecContext(ctx, `UPDATE bookings
			SET meeting_url = ?
			WHERE id = ? AND status = ? AND meeting_method = 'google_meet' AND meeting_url = ''`,
			rawURL, bookingID, StatusConfirmed)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return nil
		}
		changed = true
		b, err := byID(ctx, tx.q, bookingID)
		if err != nil {
			return err
		}
		if err := tx.EnqueueBooking(ctx, "booking.updated", b); err != nil {
			return err
		}
		if mailOn {
			return tx.NotifyMeetingLinkMail(ctx, bookingID, false, now)
		}
		return nil
	})
	return changed, err
}

// NotifyMeetingLinkMail either releases a confirmation mail job that the
// customer has not had yet, so it
// goes out immediately with the new link, or enqueues a follow-up
// "meeting_link" mail job when confirmation has already been sent (or when
// forceFollowUp is true, e.g. the owner manually entered or replaced a link).
func (tx *Tx) NotifyMeetingLinkMail(ctx context.Context, bookingID int64, forceFollowUp bool, now time.Time) error {
	ts := formatTime(now)
	res, err := tx.q.ExecContext(ctx, `UPDATE mail_outbox
		SET next_try_at = ?, updated_at = ?
		WHERE booking_id = ? AND kind = ? AND status = ? AND visitor_sent = 0`,
		ts, ts, bookingID, MailKindConfirmation, MailStatusPending)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	if !forceFollowUp {
		var sent int
		err := tx.q.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM mail_outbox WHERE booking_id = ? AND kind = ? AND status = ?) +
			(SELECT COUNT(*) FROM mail_log WHERE booking_id = ? AND kind = ? AND status = ?)`,
			bookingID, MailKindConfirmation, MailStatusSent,
			bookingID, MailKindConfirmation, MailStatusSent).Scan(&sent)
		if err != nil || sent == 0 {
			return err
		}
		var pending int
		if err := tx.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_outbox
			WHERE booking_id = ? AND kind = ? AND status = ?`,
			bookingID, MailKindMeetingLink, MailStatusPending).Scan(&pending); err != nil || pending > 0 {
			return err
		}
	}
	_, err = tx.EnqueueMail(ctx, MailOutboxJob{
		BookingID: bookingID,
		Kind:      MailKindMeetingLink,
		CreatedAt: now,
		NextTryAt: now,
	})
	return err
}

// DeferMailOutbox moves a pending mail job's next_try_at forward without
// counting a failed attempt (used while waiting for a Google Meet link).
func (s *Store) DeferMailOutbox(ctx context.Context, id int64, nextTryAt, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE mail_outbox
			SET next_try_at = ?, updated_at = ?
			WHERE id = ? AND status = ?`,
			formatTime(nextTryAt), formatTime(now), id, MailStatusPending)
		return err
	})
}

// EnqueueMeetingLinkIfNeeded queues a follow-up meeting_link email when a
// booking's Google Meet link arrived while its confirmation email was already
// in flight.
func (s *Store) EnqueueMeetingLinkIfNeeded(ctx context.Context, bookingID int64, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		var url string
		if err := tx.q.QueryRowContext(ctx, `SELECT meeting_url FROM bookings
			WHERE id = ? AND status = ? AND meeting_method = 'google_meet'`,
			bookingID, StatusConfirmed).Scan(&url); err != nil || url == "" {
			return nil
		}
		var existing int
		if err := tx.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_outbox
			WHERE booking_id = ? AND kind = ?`,
			bookingID, MailKindMeetingLink).Scan(&existing); err != nil || existing > 0 {
			return err
		}
		_, err := tx.EnqueueMail(ctx, MailOutboxJob{
			BookingID: bookingID,
			Kind:      MailKindMeetingLink,
			CreatedAt: now,
			NextTryAt: now,
		})
		return err
	})
}
