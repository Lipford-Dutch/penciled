package mail_test

import (
	"context"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

// slowMailEnv has one confirmation waiting, for a mail server that takes a
// message and only says so after delay.
func slowMailEnv(t *testing.T, delay time.Duration) (*fakesmtp.Server, *store.Store, *mail.Notifier, booking.Booking) {
	t.Helper()
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass", AcceptDelay: delay})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	booked, began := time.Date(2027, 3, 9, 12, 0, 0, 0, time.UTC), time.Now()
	dir, st, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
	n := mail.NewNotifier(dir, st)
	n.Clock = func() time.Time { return booked.Add(time.Since(began)) }
	svc.Notifiers = []booking.Notifier{n}
	svc.AsyncNotify = true
	b, err := svc.Book(context.Background(), booking.Request{
		Type: "intro-call", Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC), Name: "Ann Avery", Email: "ann@example.com",
	}, booked)
	if err != nil {
		t.Fatal(err)
	}
	return srv, st, n, b
}

// The end of a batch must not cut the mail it is on: the mail server may have
// it already, and the customer would get it again.
func TestEndOfBatchDoesNotCutAMail(t *testing.T) {
	srv, _, n, _ := slowMailEnv(t, 300*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := n.ProcessPending(ctx, 20); err != nil {
		t.Errorf("first batch: %v", err)
	}
	if _, err := n.ProcessPending(context.Background(), 20); err != nil {
		t.Errorf("second batch: %v", err)
	}
	if got := len(srv.Messages()); got != 2 { // the customer's and the owner's
		t.Errorf("%d messages, want 2", got)
	}
}

// Nobody can know whether a mail server that never answers kept the mail. The
// try is written down as failed, and the next one waits its turn.
func TestMailServerThatNeverAnswers(t *testing.T) {
	srv, st, n, b := slowMailEnv(t, time.Hour)
	n.TotalTimeout = 300 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), n.TotalTimeout)
	defer cancel()
	began := time.Now()
	if _, err := n.ProcessPending(ctx, 20); err == nil {
		t.Error("no error")
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("took %v, want one limit for the job", took)
	}
	if _, err := n.ProcessPending(context.Background(), 20); err != nil {
		t.Errorf("tried again at once: %v", err)
	}
	if got := len(srv.Messages()); got != 1 {
		t.Errorf("%d messages, want 1", got)
	}
	jobs, err := st.DueMailOutbox(context.Background(), n.Clock().Add(time.Hour), 20)
	if err != nil || len(jobs) != 1 || jobs[0].Attempts != 1 || jobs[0].LastError == "" {
		t.Errorf("jobs %+v, %v; want one with a failed try", jobs, err)
	}
	if got, err := st.VisitorMail(context.Background(), b.ID); err != nil || got != store.MailStatusFailed {
		t.Errorf("customer's mail is %q, %v; want failed", got, err)
	}
}
