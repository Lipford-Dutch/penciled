package store

import (
	"errors"
	"testing"
	"time"
)

func TestWebhookRollbackAndRetryLimit(t *testing.T) {
	ctx := t.Context()
	s := openTemp(t, t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := s.CreateWebhook(ctx, "sink", "https://example.test", []string{"booking.created"}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueSyncFailure(ctx, now); err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("rollback")
	err := s.WithTx(ctx, func(tx *Tx) error {
		if err := tx.EnqueueBooking(ctx, "booking.created", Booking{ID: 1, UpdatedAt: now}); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if j, err := s.ClaimWebhook(ctx, now); err != nil || j.ID != 0 {
		t.Fatal("unsubscribed or rolled back job", err)
	}
	if err := s.QueueWebhookTest(ctx, 1, now); err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		j, err := s.ClaimWebhook(ctx, now)
		if err != nil || j.ID == 0 || j.Attempts != i {
			t.Fatal("missing job", i, err)
		}
		if err := s.FinishWebhook(ctx, j, 503, "", now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Minute << i)
		if j, err := s.ClaimWebhook(ctx, now.Add(-time.Second)); err != nil || j.ID != 0 {
			t.Fatal("premature retry", err)
		}
	}
	if j, err := s.ClaimWebhook(ctx, now); err != nil || j.ID != 0 {
		t.Fatal("retry limit ignored", err)
	}
	history, err := s.RecentDeliveries(ctx, 1)
	if err != nil || len(history) != 1 || history[0].Status != "failed" || history[0].Attempts != 8 {
		t.Fatal(history, err)
	}
	if err := s.DeleteWebhook(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if history, err := s.RecentDeliveries(ctx, 1); err != nil || len(history) != 0 {
		t.Fatal("orphan delivery", err)
	}
}
