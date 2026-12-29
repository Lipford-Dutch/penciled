package booking

import (
	"context"
	"errors"
	"testing"
	"time"
)

// statusFixture books a service visit in the 08:00 to 10:00 window on
// Friday 2027-03-12 (13:00 to 15:00 UTC) and adds a webhook for the status
// events.
func statusFixture(t *testing.T) (*Service, Booking) {
	t.Helper()
	s := newService(t, serviceDir(t))
	ctx := context.Background()
	if _, err := s.Store.CreateWebhook(ctx, "hook", "https://example.test/hook",
		[]string{"booking.on_the_way", "booking.completed"}, now); err != nil {
		t.Fatal(err)
	}
	b, err := s.Book(ctx, visitReq(sv8, "ann", "32101"), now)
	if err != nil {
		t.Fatal(err)
	}
	return s, b
}

// claimable says whether a webhook delivery can be claimed at at. One that
// is claimed is marked delivered.
func claimable(t *testing.T, s *Service, at time.Time) bool {
	t.Helper()
	j, err := s.Store.ClaimWebhook(context.Background(), at)
	if err != nil {
		t.Fatal(err)
	}
	if j.ID == 0 {
		return false
	}
	if err := s.Store.FinishWebhook(context.Background(), j, 200, "", at); err != nil {
		t.Fatal(err)
	}
	return true
}

func TestStatusOnlyForVisits(t *testing.T) {
	s := newService(t, serviceDir(t))
	ctx := context.Background()
	meeting, err := s.Book(ctx, req("intro-call", mustTime("2027-03-12T14:00:00Z"), "bo"), now)
	if err != nil {
		t.Fatal(err)
	}
	at := meeting.Start.Add(10 * time.Minute)
	if _, err := s.SendOnTheWay(ctx, meeting.ID, "", at); !errors.Is(err, ErrStatusNotVisit) {
		t.Fatalf("SendOnTheWay on a meeting = %v, want ErrStatusNotVisit", err)
	}
	if _, err := s.MarkDone(ctx, meeting.ID, at); !errors.Is(err, ErrStatusNotVisit) {
		t.Fatalf("MarkDone on a meeting = %v, want ErrStatusNotVisit", err)
	}
	if a := s.StatusAllowed(meeting, at); a.Visit || a.OnTheWay || a.Done {
		t.Fatalf("StatusAllowed(meeting) = %+v, want nothing", a)
	}
}

func TestStatusDayGating(t *testing.T) {
	s, b := statusFixture(t)
	ctx := context.Background()
	for _, c := range []struct {
		name     string
		at       time.Time
		otw, don bool
	}{
		{"a week before", now, false, false},
		{"the evening before, in the business zone", mustTime("2027-03-12T04:00:00Z"), false, false},
		{"early on the day", mustTime("2027-03-12T11:00:00Z"), true, false},
		{"at the start", sv8, true, true},
		{"at the end", sv8.Add(2 * time.Hour), false, true},
		{"next week", sv8.Add(7 * 24 * time.Hour), false, true},
	} {
		a := s.StatusAllowed(b, c.at)
		if a.OnTheWay != c.otw || a.Done != c.don {
			t.Errorf("%s: StatusAllowed = %+v, want on the way %v, done %v", c.name, a, c.otw, c.don)
		}
	}
	if _, err := s.SendOnTheWay(ctx, b.ID, "", now); !errors.Is(err, ErrOnTheWayNotToday) {
		t.Fatalf("SendOnTheWay a week early = %v, want ErrOnTheWayNotToday", err)
	}
	if _, err := s.SendOnTheWay(ctx, b.ID, "", sv8.Add(2*time.Hour)); !errors.Is(err, ErrOnTheWayNotToday) {
		t.Fatalf("SendOnTheWay after the end = %v, want ErrOnTheWayNotToday", err)
	}
	if _, err := s.MarkDone(ctx, b.ID, sv8.Add(-time.Minute)); !errors.Is(err, ErrDoneTooEarly) {
		t.Fatalf("MarkDone before the start = %v, want ErrDoneTooEarly", err)
	}
	got, _ := s.Get(ctx, ByID(b.ID))
	if !got.OnTheWaySent.IsZero() || !got.CompletedAt.IsZero() {
		t.Fatalf("a refused status was recorded: %+v", got)
	}
	if claimable(t, s, sv8.Add(24*time.Hour)) {
		t.Fatal("a refused status queued a webhook")
	}
	if _, err := s.SendOnTheWay(ctx, b.ID, "", mustTime("2027-03-12T11:00:00Z")); err != nil {
		t.Fatalf("SendOnTheWay on the day: %v", err)
	}
	if _, err := s.MarkDone(ctx, b.ID, sv8.Add(30*time.Minute)); err != nil {
		t.Fatalf("MarkDone after the start: %v", err)
	}
}

func TestStatusUndoWithinHold(t *testing.T) {
	s, b := statusFixture(t)
	ctx := context.Background()
	at := sv8.Add(-time.Hour)
	if _, err := s.SendOnTheWay(ctx, b.ID, "soon", at); err != nil {
		t.Fatal(err)
	}
	if claimable(t, s, at.Add(StatusHold-time.Second)) {
		t.Fatal("webhook claimable inside the hold")
	}
	undone, err := s.UndoOnTheWay(ctx, b.ID, at.Add(StatusHold-time.Second))
	if err != nil {
		t.Fatalf("UndoOnTheWay inside the hold: %v", err)
	}
	if !undone.OnTheWaySent.IsZero() || undone.OnTheWayNote != "" {
		t.Fatalf("undo left the status: %+v", undone)
	}
	if claimable(t, s, at.Add(time.Hour)) {
		t.Fatal("webhook still queued after undo")
	}

	// Sent again, the hold passes and the webhook goes out; undo is too late.
	again := at.Add(5 * time.Minute)
	if _, err := s.SendOnTheWay(ctx, b.ID, "", again); err != nil {
		t.Fatalf("SendOnTheWay after undo: %v", err)
	}
	if !claimable(t, s, again.Add(StatusHold)) {
		t.Fatal("webhook not claimable after the hold")
	}
	if _, err := s.UndoOnTheWay(ctx, b.ID, again.Add(StatusHold)); !errors.Is(err, ErrUndoTooLate) {
		t.Fatalf("UndoOnTheWay after the hold = %v, want ErrUndoTooLate", err)
	}

	// Done undoes the same way.
	done := sv8.Add(time.Hour)
	if _, err := s.MarkDone(ctx, b.ID, done); err != nil {
		t.Fatal(err)
	}
	if got, err := s.UndoDone(ctx, b.ID, done.Add(time.Minute)); err != nil || !got.CompletedAt.IsZero() {
		t.Fatalf("UndoDone = %+v, %v", got, err)
	}
	if claimable(t, s, done.Add(time.Hour)) {
		t.Fatal("completed webhook still queued after undo")
	}
}

func TestRescheduleResetsStatus(t *testing.T) {
	s, b := statusFixture(t)
	ctx := context.Background()
	at := sv8.Add(30 * time.Minute)
	if _, err := s.SendOnTheWay(ctx, b.ID, "10 min", sv8.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkDone(ctx, b.ID, at); err != nil {
		t.Fatal(err)
	}

	// The customer cannot change an appointment marked done.
	newStart := mustTime("2027-03-16T12:00:00Z") // Tuesday 08:00 EDT
	if _, err := s.RescheduleMeeting(ctx, ByToken(b.RescheduleToken), newStart, at, 0, nil); !errors.Is(err, ErrBookingDone) {
		t.Fatalf("customer reschedule of a done appointment = %v, want ErrBookingDone", err)
	}
	if _, err := s.Cancel(ctx, ByToken(b.CancelToken), at); !errors.Is(err, ErrBookingDone) || !errors.Is(err, ErrBookingEnded) {
		t.Fatalf("customer cancel of a done appointment = %v, want ErrBookingDone", err)
	}

	// The owner can, and a new start clears every status field.
	moved, err := s.RescheduleMeeting(ctx, ByID(b.ID), newStart, at, 0, nil)
	if err != nil {
		t.Fatalf("owner reschedule: %v", err)
	}
	if !moved.OnTheWaySent.IsZero() || moved.OnTheWayNote != "" || !moved.CompletedAt.IsZero() {
		t.Fatalf("reschedule kept the status: %+v", moved)
	}
	stored, _ := s.Get(ctx, ByID(b.ID))
	if !stored.OnTheWaySent.IsZero() || !stored.CompletedAt.IsZero() {
		t.Fatalf("stored status after reschedule: %+v", stored)
	}

	// The webhooks held for the old start are skipped at send time.
	if claimable(t, s, at.Add(time.Hour)) {
		t.Fatal("a status webhook for the old start was handed out")
	}

	// On the new day "On the way" sends again.
	if _, err := s.SendOnTheWay(ctx, b.ID, "", newStart.Add(-time.Hour)); err != nil {
		t.Fatalf("SendOnTheWay on the new day: %v", err)
	}
}

func TestStatusWebhookSkippedAfterCancel(t *testing.T) {
	s, b := statusFixture(t)
	ctx := context.Background()
	at := sv8.Add(-time.Hour)
	if _, err := s.SendOnTheWay(ctx, b.ID, "", at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cancel(ctx, ByID(b.ID), at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if claimable(t, s, at.Add(time.Hour)) {
		t.Fatal("status webhook handed out for a cancelled appointment")
	}
}
