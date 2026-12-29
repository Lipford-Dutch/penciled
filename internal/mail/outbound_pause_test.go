package mail_test

import (
	"context"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

func TestNotifierRespectsOutboundPause(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	_, st, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
	ctx := context.Background()
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	if _, err := st.PauseOutbound(ctx, "restored backup", now); err != nil {
		t.Fatal(err)
	}

	mn := svc.Notifiers[0].(*mail.Notifier)
	mn.Clock = func() time.Time { return now }

	// Book in sync mode while paused: outbox job must be enqueued and preserved,
	// with ZERO SMTP messages sent.
	b, err := svc.Book(ctx, booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Ann Avery",
		Email: "ann@example.com",
	}, now)
	if err != nil {
		t.Fatalf("Book while paused: %v", err)
	}
	if len(srv.Messages()) != 0 {
		t.Fatalf("expected 0 SMTP messages while paused, got %d", len(srv.Messages()))
	}

	// ProcessPending while paused must do nothing and keep attempts == 0.
	processed, err := mn.ProcessPending(ctx, 20)
	if err != nil || processed != 0 {
		t.Fatalf("ProcessPending while paused = (%d, %v), want (0, nil)", processed, err)
	}
	if len(srv.Messages()) != 0 {
		t.Fatalf("expected 0 SMTP messages after paused ProcessPending, got %d", len(srv.Messages()))
	}
	pendingCount, err := st.PendingMailCount(ctx)
	if err != nil || pendingCount != 1 {
		t.Fatalf("PendingMailCount while paused = (%d, %v), want (1, nil)", pendingCount, err)
	}
	jobs, err := st.DueMailOutbox(ctx, now.Add(time.Minute), 10)
	if err != nil || len(jobs) != 1 || jobs[0].BookingID != b.ID || jobs[0].Attempts != 0 {
		t.Fatalf("DueMailOutbox while paused = %+v, err=%v", jobs, err)
	}

	// Resume outbound -> ProcessPending delivers both visitor and owner messages.
	if _, err := st.ResumeOutbound(ctx, "https://book.example.com", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	processed, err = mn.ProcessPending(ctx, 20)
	if err != nil || processed != 1 {
		t.Fatalf("ProcessPending after resume = (%d, %v), want (1, nil)", processed, err)
	}
	if len(srv.Messages()) != 2 {
		t.Fatalf("expected 2 SMTP messages after resume (visitor + owner), got %d", len(srv.Messages()))
	}
	pendingCount, err = st.PendingMailCount(ctx)
	if err != nil || pendingCount != 0 {
		t.Fatalf("PendingMailCount after resume = (%d, %v), want (0, nil)", pendingCount, err)
	}
}
