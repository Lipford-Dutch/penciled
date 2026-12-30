package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWebhookRetryLeaseBoundaries(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, status string
		attempts     int
		due          time.Duration
		lease        string
		wantRetry    bool
	}{
		{"failed by v0.3.2", "failed", 8, time.Minute, "old", true},
		{"clock corrected", "pending", 1, 30 * 24 * time.Hour, "old", true},
		{"interrupted first send", "pending", 0, 30 * 24 * time.Hour, "old", true},
		{"first send within margin", "pending", 0, 4 * time.Minute, "old", false},
		{"clock back five minutes", "pending", 1, 6 * time.Minute, "old", false},
		{"beyond clock allowance", "pending", 1, 7 * time.Minute, "old", true},
		{"lease expired", "pending", 1, 0, "old", true},
		{"just claimed", "pending", 1, time.Minute, "old", false},
		{"still sending", "pending", 1, time.Second, "old", false},
		{"undo hold", "pending", 0, 2 * time.Minute, "", false},
		{"unclaimed after clock correction", "pending", 0, 30 * 24 * time.Hour, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTemp(t, t.TempDir())
			if _, err := s.CreateWebhook(ctx, "sink", "https://example.test", nil, now); err != nil {
				t.Fatal(err)
			}
			if err := s.QueueWebhookTest(ctx, 1, now); err != nil {
				t.Fatal(err)
			}
			for _, action := range []string{"retry", "retry all"} {
				if err := s.exec(ctx, `UPDATE webhook_deliveries SET status=?,attempts=?,next_attempt_at=?,lease_id=?`,
					tc.status, tc.attempts, now.Add(tc.due).Unix(), tc.lease); err != nil {
					t.Fatal(err)
				}
				if action == "retry" {
					changed, err := s.RetryDeliveryItem(ctx, DeliveryKindWebhook, 1, "", now)
					if err != nil || changed != tc.wantRetry {
						t.Errorf("retry changed=%v: %v", changed, err)
					}
				} else if count, err := s.RetryAllFailedDeliveries(ctx, now); err != nil || (count == 1) != tc.wantRetry {
					t.Errorf("retry all changed %d rows: %v", count, err)
				}
				var status, gotLease string
				var attempts int
				var next int64
				if err := s.db.QueryRowContext(ctx, "SELECT status,attempts,next_attempt_at,lease_id FROM webhook_deliveries").
					Scan(&status, &attempts, &next, &gotLease); err != nil {
					t.Fatal(err)
				}
				if tc.wantRetry {
					if status != "pending" || attempts != 0 || next != now.Unix() || gotLease != "" {
						t.Errorf("%s did not clear the stale lease and make the row due", action)
					}
				} else if status != tc.status || attempts != tc.attempts || next != now.Add(tc.due).Unix() || gotLease != tc.lease {
					t.Errorf("%s changed an active or held delivery", action)
				}
			}
		})
	}
}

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
