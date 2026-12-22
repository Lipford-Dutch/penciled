package calendar

import (
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// An edit of the customer's details queues a rewrite of the event, which
// then carries the new name and email; a past appointment's event is left.
func TestDetailsEditUpdatesEvent(t *testing.T) {
	e, svc := connected(t, googleTOML)
	b, err := svc.Book(ctx, booking.Request{Type: "intro-call", Start: call9, Name: "Ann Avery", Email: "ann@example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}
	// With async delivery the edit only queues the write, inside its transaction.
	svc.AsyncNotify = true
	if _, err := svc.UpdateDetails(ctx, b.ID, booking.Details{Name: "Ann Brook", Email: "annb@example.com"}, now); err != nil {
		t.Fatal(err)
	}
	if r := row(t, e, b.ID); r.State != store.EventPending {
		t.Fatalf("row after edit = %+v, want pending", r)
	}
	if p, _ := PendingWrites(ctx, e.st); len(p) != 1 {
		t.Fatalf("pending = %v", p)
	}
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	ev := e.google.Events("primary")[eventID(b)]
	if ev.Summary != "Intro call: Ann Brook" || !strings.Contains(ev.Description, "annb@example.com") {
		t.Errorf("event after edit = %+v", ev)
	}

	// After the appointment the event is history: no rewrite is queued.
	if _, err := svc.UpdateDetails(ctx, b.ID, booking.Details{Name: "Ann C", Email: "annb@example.com"}, call9.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if r := row(t, e, b.ID); r.State != store.EventDone {
		t.Errorf("past appointment queued a rewrite: %+v", r)
	}
}
