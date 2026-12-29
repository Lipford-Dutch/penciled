package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// Every write outlasts a short lock held elsewhere: without the retry in
// WithTx, a delivery's result is lost and the webhook is sent again.
func TestWebhookWritesRetryWhenBusy(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, other := openTemp(t, dir), openTemp(t, dir)
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	if _, err := s.CreateWebhook(ctx, "Orders", "https://example.com", []string{"booking.created"}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueWebhookTest(ctx, 1, now); err != nil {
		t.Fatal(err)
	}
	job, err := s.ClaimWebhook(ctx, now)
	if err != nil || job.ID == 0 {
		t.Fatal(job, err)
	}
	// Fail at once when the database is locked, not after busy_timeout.
	s.db.SetMaxOpenConns(1)
	if _, err := s.db.ExecContext(ctx, "PRAGMA busy_timeout(0)"); err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		name string
		run  func() error
	}{
		{"finish", func() error { return s.FinishWebhook(ctx, job, 200, "", now) }},
		{"create", func() error {
			_, err := s.CreateWebhook(ctx, "Second", "https://example.com", []string{"booking.created"}, now)
			return err
		}},
		{"disable", func() error { return s.SetWebhookEnabled(ctx, 1, false, now) }},
		{"delete", func() error { return s.DeleteWebhook(ctx, 2) }},
	} {
		lock, err := other.db.BeginTx(ctx, nil) // BEGIN IMMEDIATE: takes the write lock
		if err != nil {
			t.Fatal(err)
		}
		released := make(chan error, 1)
		time.AfterFunc(10*time.Millisecond, func() { released <- lock.Rollback() })
		if err := w.run(); err != nil {
			t.Errorf("%s while locked: %v", w.name, err)
		}
		if err := <-released; err != nil {
			t.Fatal(err)
		}
	}
	if h, err := s.RecentDeliveries(ctx, 1); err != nil || len(h) != 1 || h[0].Status != "delivered" {
		t.Errorf("delivery result = %+v, %v; want delivered", h, err)
	}
}

// A write outside WithTx has no busy retry.
func TestWritesGoThroughWithTx(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "s.db.Exec") {
			t.Errorf("%s writes with s.db.Exec; use s.exec or s.WithTx", f)
		}
	}
}
