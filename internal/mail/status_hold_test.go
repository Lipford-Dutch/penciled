package mail_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

// holdEnv is a visit type with mail on, a notifier on a settable clock and
// an async service, so nothing is sent until process is called.
type holdEnv struct {
	smtp  *fakesmtp.Server
	st    *store.Store
	svc   *booking.Service
	notif *mail.Notifier
	now   time.Time
	onNow func() // called on every clock read, when set
}

// visitDay is Friday 2027-03-12; the 08:00 New York window is 13:00 UTC.
var visitStart = time.Date(2027, 3, 12, 13, 0, 0, 0, time.UTC)

func newHoldEnv(t *testing.T) *holdEnv {
	t.Helper()
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	dir, st, _ := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
	makeVisit(t, dir, "estimate-visit")
	e := &holdEnv{smtp: srv, st: st, now: time.Date(2027, 3, 10, 9, 0, 0, 0, time.UTC)}
	e.notif = mail.NewNotifier(dir, st)
	e.notif.Clock = func() time.Time {
		if e.onNow != nil {
			e.onNow()
		}
		return e.now
	}
	e.svc = &booking.Service{DataDir: dir, Store: st, Notifiers: []booking.Notifier{e.notif}, AsyncNotify: true,
		Logf: func(string, ...any) {}}
	return e
}

func (e *holdEnv) book(t *testing.T, name string, start time.Time) booking.Booking {
	t.Helper()
	b, err := e.svc.Book(context.Background(), booking.Request{
		Type: "estimate-visit", Start: start, Name: name, Email: name + "@example.com",
		Phone: "555 123 4567", Street: "1 Main St", City: "Town", PostalCode: "32101",
	}, e.now)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (e *holdEnv) process(t *testing.T) {
	t.Helper()
	if _, err := e.notif.ProcessPending(context.Background(), 20); err != nil {
		t.Fatal(err)
	}
}

// statusMails counts the messages sent so far whose subject has want.
func (e *holdEnv) statusMails(want string) int {
	n := 0
	for _, m := range e.smtp.Messages() {
		if strings.Contains(string(m.Raw), want) {
			n++
		}
	}
	return n
}

func TestStatusMailHeldThenSentOrUndone(t *testing.T) {
	e := newHoldEnv(t)
	ctx := context.Background()
	b := e.book(t, "ann", visitStart)
	e.process(t)

	e.now = visitStart.Add(-time.Hour)
	if _, err := e.svc.SendOnTheWay(ctx, b.ID, "Twenty minutes out", e.now); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(booking.StatusHold - time.Second)
	e.process(t)
	if n := e.statusMails("Twenty minutes out"); n != 0 {
		t.Fatalf("status mail sent inside the hold: %d", n)
	}
	if _, err := e.svc.UndoOnTheWay(ctx, b.ID, e.now); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Hour)
	e.process(t)
	if n := e.statusMails("Twenty minutes out"); n != 0 {
		t.Fatalf("status mail sent after undo: %d", n)
	}
	if n, _ := e.st.PendingMailCount(ctx); n != 0 {
		t.Fatalf("pending after undo = %d, want 0", n)
	}

	// Sent again and left alone, it goes out once the hold has passed.
	if _, err := e.svc.MarkDone(ctx, b.ID, e.now); err != nil {
		t.Fatal(err)
	}
	e.process(t)
	if n := e.statusMails("complete"); n != 0 {
		t.Fatalf("done mail sent inside the hold: %d", n)
	}
	e.now = e.now.Add(booking.StatusHold)
	e.process(t)
	if n := e.statusMails("complete"); n != 1 {
		t.Fatalf("done mail after the hold = %d, want 1", n)
	}
}

func TestStatusMailSkippedWhenCancelledOrMoved(t *testing.T) {
	e := newHoldEnv(t)
	ctx := context.Background()
	cancelled := e.book(t, "ann", visitStart)
	moved := e.book(t, "bo", visitStart)
	e.process(t)

	e.now = visitStart.Add(-time.Hour)
	for _, id := range []int64{cancelled.ID, moved.ID} {
		if _, err := e.svc.SendOnTheWay(ctx, id, "On my way to you", e.now); err != nil {
			t.Fatal(err)
		}
	}
	// Cancelled and moved inside the hold, both by the owner.
	if _, err := e.svc.Cancel(ctx, booking.ByID(cancelled.ID), e.now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RescheduleMeeting(ctx, booking.ByID(moved.ID), time.Date(2027, 3, 16, 12, 0, 0, 0, time.UTC), e.now.Add(time.Minute), 0, nil); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Hour)
	e.process(t)
	if n := e.statusMails("On my way to you"); n != 0 {
		t.Fatalf("status mail sent for a cancelled or moved appointment: %d", n)
	}
	if n, _ := e.st.PendingMailCount(ctx); n != 0 {
		t.Fatalf("pending = %d, want 0 (skipped)", n)
	}
	if n, _ := e.st.FailedMailCount(ctx); n != 0 {
		t.Fatalf("failed = %d, want 0: a skipped mail is not a failure", n)
	}
}

func TestPauseMidBatchLeavesRestPending(t *testing.T) {
	e := newHoldEnv(t)
	ctx := context.Background()
	e.book(t, "ann", visitStart)
	e.book(t, "bo", visitStart)
	e.book(t, "cy", visitStart.Add(2*time.Hour))

	// The clock is read once per batch and once per job: pause on the
	// second job's read, after the first job has been sent.
	var reads atomic.Int32
	e.onNow = func() {
		if reads.Add(1) == 3 {
			if _, err := e.st.PauseOutbound(ctx, "test", e.now); err != nil {
				t.Error(err)
			}
		}
	}
	e.process(t)
	e.onNow = nil
	if got := len(e.smtp.Messages()); got != 2 {
		t.Fatalf("sent %d messages before the pause, want 2 (one job)", got)
	}
	if n, _ := e.st.PendingMailCount(ctx); n != 2 {
		t.Fatalf("pending after a mid-batch pause = %d, want 2", n)
	}
	if n, _ := e.st.FailedMailCount(ctx); n != 0 {
		t.Fatalf("failed after a mid-batch pause = %d, want 0", n)
	}

	if _, err := e.st.ResumeOutbound(ctx, "test", e.now); err != nil {
		t.Fatal(err)
	}
	e.process(t)
	if got := len(e.smtp.Messages()); got != 6 {
		t.Fatalf("sent %d messages after resume, want 6", got)
	}
}
