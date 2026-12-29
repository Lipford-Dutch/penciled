package store

import (
	"context"
	"testing"
	"time"
)

func TestDeliveryItemsAndRetry(t *testing.T) {
	st := openTemp(t, t.TempDir())
	ctx := context.Background()
	now := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)

	var bid int64
	if err := st.WithTx(ctx, func(tx *Tx) error {
		b, err := tx.Insert(ctx, sample("tok-c-1", "tok-r-1"))
		if err != nil {
			return err
		}
		bid = b.ID
		// One failed mail, one skipped mail (must NOT be listed), one held status mail.
		mailID, err := tx.EnqueueMail(ctx, MailOutboxJob{BookingID: bid, Kind: MailKindConfirmation, CreatedAt: now, NextTryAt: now})
		if err != nil {
			return err
		}
		if _, err := tx.q.ExecContext(ctx, `UPDATE mail_outbox SET status = ?, attempts = 3, last_error = 'smtp 550' WHERE id = ?`, MailStatusFailed, mailID); err != nil {
			return err
		}
		skipID, err := tx.EnqueueMail(ctx, MailOutboxJob{BookingID: bid, Kind: MailKindOnTheWay, CreatedAt: now, NextTryAt: now})
		if err != nil {
			return err
		}
		if _, err := tx.q.ExecContext(ctx, `UPDATE mail_outbox SET status = ? WHERE id = ?`, MailStatusSkipped, skipID); err != nil {
			return err
		}
		if _, err := tx.EnqueueMail(ctx, MailOutboxJob{BookingID: bid, Kind: MailKindCompleted, CreatedAt: now, NextTryAt: now.Add(2 * time.Minute)}); err != nil {
			return err
		}
		return tx.PutCalendarEvent(ctx, CalendarEvent{
			BookingID: bid, Provider: "google", CalendarID: "primary",
			EventID: "ev1", State: EventPending, Attempts: 2, LastError: "503 backend",
		})
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	if n, err := st.BookingCountForType(ctx, "intro-call"); err != nil || n != 1 {
		t.Fatalf("BookingCountForType = %d, %v", n, err)
	}

	items, err := st.DeliveryItems(ctx, now)
	if err != nil {
		t.Fatalf("DeliveryItems: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("got %d items, want 3 (failed mail, held mail, failed calendar): %+v", len(items), items)
	}
	for _, it := range items {
		if it.SubKind == MailKindOnTheWay {
			t.Errorf("skipped mail must not appear in DeliveryItems: %+v", it)
		}
	}

	if n, err := st.FailedDeliveryCount(ctx, now); err != nil || n != 2 {
		t.Fatalf("FailedDeliveryCount = %d, %v; want 2", n, err)
	}

	// Retry all failed items resets them so FailedDeliveryCount becomes 0.
	if n, err := st.RetryAllFailedDeliveries(ctx, now); err != nil || n != 2 {
		t.Fatalf("RetryAllFailedDeliveries = %d, %v; want 2", n, err)
	}
	if n, err := st.FailedDeliveryCount(ctx, now); err != nil || n != 0 {
		t.Fatalf("FailedDeliveryCount after retry-all = %d, %v; want 0", n, err)
	}
}
