package admin_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

type spyNotifier struct {
	booked      int
	cancelled   int
	rescheduled int
}

func (s *spyNotifier) Booked(context.Context, booking.Booking) error    { s.booked++; return nil }
func (s *spyNotifier) Cancelled(context.Context, booking.Booking) error { s.cancelled++; return nil }
func (s *spyNotifier) Rescheduled(context.Context, booking.Booking, booking.Booking) error {
	s.rescheduled++
	return nil
}

func TestBookingsListDetailRescheduleCancelAndDaySheet(t *testing.T) {
	env := newTestEnv(t, true)
	spy := &spyNotifier{}
	env.svc.Notifiers = append(env.svc.Notifiers, spy)

	// Book a visit on Monday 2027-03-08 (8:00-10:00 EST -> 13:00Z).
	start1 := time.Date(2027, 3, 8, 13, 0, 0, 0, time.UTC)
	b1, err := env.svc.Book(context.Background(), booking.Request{
		Type:       "estimate-visit",
		Start:      start1,
		Name:       "Ann North",
		Email:      "ann@example.com",
		TimeZone:   "America/New_York",
		Note:       "Gate code 12",
		Phone:      "+1 (386) 555-0142",
		Street:     "1 Main St",
		City:       "Northtown",
		PostalCode: "32101",
	}, env.now)
	if err != nil {
		t.Fatalf("Book 1: %v", err)
	}
	// Book a second visit on the same day (13:00-15:00 EST -> 18:00Z) in south zone.
	start2 := time.Date(2027, 3, 8, 18, 0, 0, 0, time.UTC)
	if _, err := env.svc.Book(context.Background(), booking.Request{
		Type:       "estimate-visit",
		Start:      start2,
		Name:       "Cy South",
		Email:      "cy@example.com",
		TimeZone:   "America/New_York",
		Phone:      "555 123 4567",
		Street:     "9 Pine Rd",
		City:       "Southtown",
		PostalCode: "32110",
	}, env.now); err != nil {
		t.Fatalf("Book 2: %v", err)
	}

	csrf := env.signIn(t, "owner-secret-pass-123")

	// Upcoming bookings list shows both.
	rec := env.get("/admin/bookings")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Ann North") || !strings.Contains(rec.Body.String(), "Cy South") {
		t.Fatalf("GET /admin/bookings: %d", rec.Code)
	}

	// Day sheet at /admin/day shows both jobs, address, note, and travel line.
	dayRec := env.get("/admin/day?date=2027-03-08")
	if dayRec.Code != http.StatusOK {
		t.Fatalf("GET /admin/day: %d", dayRec.Code)
	}
	dayHTML := dayRec.Body.String()
	for _, want := range []string{"Ann North", "1 Main St, Northtown 32101", "Gate code 12", "Cy South", "45 min · Travel table"} {
		if !strings.Contains(dayHTML, want) {
			t.Errorf("/admin/day missing %q", want)
		}
	}

	// Old /day/<secret> route is gone (404).
	if oldRec := env.get("/day/some-old-secret-0123456789"); oldRec.Code != http.StatusNotFound {
		t.Fatalf("GET /day/<secret>: got %d, want 404", oldRec.Code)
	}

	// Booking detail page shows address and note.
	det := env.get(fmt.Sprintf("/admin/bookings/%d", b1.ID))
	if det.Code != http.StatusOK || !strings.Contains(det.Body.String(), "Gate code 12") || !strings.Contains(det.Body.String(), "1 Main St, Northtown 32101") {
		t.Fatalf("GET /admin/bookings/%d: %d", b1.ID, det.Code)
	}

	// Reschedule b1 to Tuesday 2027-03-09 08:00-10:00 EST (13:00Z).
	newStart := time.Date(2027, 3, 9, 13, 0, 0, 0, time.UTC)
	resRec := env.postForm(fmt.Sprintf("/admin/bookings/%d/reschedule", b1.ID), url.Values{
		"csrf_token": {csrf},
		"start":      {newStart.Format(time.RFC3339)},
	})
	if resRec.Code != http.StatusSeeOther {
		t.Fatalf("POST reschedule: %d\n%s", resRec.Code, resRec.Body.String())
	}
	if spy.rescheduled != 1 {
		t.Fatalf("expected 1 reschedule notification, got %d", spy.rescheduled)
	}

	// Cancel b1 through admin -> reaches notifier.
	canRec := env.postForm(fmt.Sprintf("/admin/bookings/%d/cancel", b1.ID), url.Values{
		"csrf_token": {csrf},
	})
	if canRec.Code != http.StatusSeeOther {
		t.Fatalf("POST cancel: %d\n%s", canRec.Code, canRec.Body.String())
	}
	if spy.cancelled != 1 {
		t.Fatalf("expected 1 cancel notification, got %d", spy.cancelled)
	}
	gotB1, _ := env.svc.Get(context.Background(), booking.ByID(b1.ID))
	if gotB1.Status != booking.StatusCancelled {
		t.Fatalf("status after admin cancel = %q, want cancelled", gotB1.Status)
	}
}
