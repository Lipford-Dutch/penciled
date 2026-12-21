package admin_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// bookMorningVisit books the starter estimate visit in the 08:00 New York window
// on Monday 2027-03-08 (13:00 UTC).
func bookMorningVisit(t *testing.T, env *testEnv) booking.Booking {
	t.Helper()
	b, err := env.svc.Book(t.Context(), booking.Request{
		Type: "estimate-visit", Start: time.Date(2027, 3, 8, 13, 0, 0, 0, time.UTC), Name: "Cy", Email: "cy@example.com",
		Phone: "555 123 4567", Street: "1 Main St", City: "Town", PostalCode: "32101",
	}, env.now)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestScheduleStatusGatingUndoAndReturn(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	b := bookMorningVisit(t, env)
	day := "/admin/day?date=2027-03-08"
	otw := fmt.Sprintf("/admin/bookings/%d/on-the-way", b.ID)

	// A week early: no buttons, and the server refuses.
	page := env.get(day)
	if body := page.Body.String(); strings.Contains(body, `action="`+otw+`"`) || strings.Contains(body, "Mark done") {
		t.Fatal("schedule offers status actions a week early")
	}
	csrf := extractCSRF(t, page.Body.String())
	rec := env.postForm(otw, url.Values{"csrf_token": {csrf}, "return_to": {day}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "only be sent on the day") {
		t.Fatalf("early on-the-way = %d", rec.Code)
	}

	// On the day, before the start: "On the way", but not yet "Done".
	env.now = time.Date(2027, 3, 8, 12, 0, 0, 0, time.UTC)
	body := env.get(day).Body.String()
	if !strings.Contains(body, `action="`+otw+`"`) || strings.Contains(body, "Mark done") {
		t.Fatal("schedule on the morning should offer On the way only")
	}
	rec = env.postForm(otw, url.Values{"csrf_token": {csrf}, "return_to": {day}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("on-the-way = %d: %s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); !strings.HasSuffix(loc, fmt.Sprintf("#job-%d", b.ID)) || !strings.HasPrefix(loc, "/admin/day?") {
		t.Fatalf("redirect = %q, want the schedule at #job-%d", loc, b.ID)
	}
	body = env.get(day).Body.String()
	if !strings.Contains(body, fmt.Sprintf(`id="job-%d"`, b.ID)) || !strings.Contains(body, "Sending in a moment") {
		t.Fatal("schedule does not show the held status with Undo")
	}

	// Undo inside the hold clears it.
	env.now = env.now.Add(time.Minute)
	rec = env.postForm(otw+"/undo", url.Values{"csrf_token": {csrf}, "return_to": {day}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("undo = %d: %s", rec.Code, rec.Body.String())
	}
	if got, _ := env.svc.Get(t.Context(), booking.ByID(b.ID)); !got.OnTheWaySent.IsZero() {
		t.Fatal("undo did not clear On the way")
	}

	// Sent again and left past the hold: no Undo, and undo is refused.
	if rec = env.postForm(otw, url.Values{"csrf_token": {csrf}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("on-the-way again = %d", rec.Code)
	}
	env.now = env.now.Add(booking.StatusHold)
	if strings.Contains(env.get(day).Body.String(), "Sending in a moment") {
		t.Fatal("Undo still shown after the hold")
	}
	rec = env.postForm(otw+"/undo", url.Values{"csrf_token": {csrf}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "cannot be undone") {
		t.Fatalf("late undo = %d", rec.Code)
	}

	// After the start, "Done" is offered.
	env.now = time.Date(2027, 3, 8, 13, 30, 0, 0, time.UTC)
	if !strings.Contains(env.get(day).Body.String(), "Mark done") {
		t.Fatal("schedule does not offer Done after the start")
	}
}

func TestNewBookingBookAnyway(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	ctx := t.Context()
	// 2027-03-01 07:30 New York: before hours and inside the 4h notice.
	first, err := env.svc.Book(ctx, booking.Request{Admin: true, Override: true, Type: "intro-call",
		Start: time.Date(2027, 3, 1, 12, 30, 0, 0, time.UTC), Name: "Ann", Email: "ann@example.com"}, env.now)
	if err != nil {
		t.Fatal(err)
	}

	page := env.get("/admin/bookings/new?type=intro-call&date=2027-03-01&anyway=1")
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, `name="start_time"`) || !strings.Contains(body, "Book anyway") {
		t.Fatalf("Book anyway form = %d", page.Code)
	}
	csrf := extractCSRF(t, body)
	key := strings.Repeat("k", 32)
	form := url.Values{"csrf_token": {csrf}, "key": {key}, "type": {"intro-call"}, "date": {"2027-03-01"},
		"anyway": {"1"}, "start_time": {"07:45"}, "name": {"Bo"}, "email": {"bo@example.com"}}

	// The overlap with Ann is listed on a confirm step and nothing is booked.
	rec := env.postForm("/admin/bookings", form)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "This time overlaps") || !strings.Contains(rec.Body.String(), "Ann") {
		t.Fatalf("confirm step = %d", rec.Code)
	}
	if list, _ := env.svc.List(ctx, booking.Filter{}); len(list) != 1 {
		t.Fatalf("booked %d before confirming, want 1", len(list))
	}
	form.Set("confirmed", "2027-03-01T12:45:00Z/0001-01-01T00:00:00Z")
	rec = env.postForm("/admin/bookings", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("Book anyway confirmed = %d: %s", rec.Code, rec.Body.String())
	}
	list, _ := env.svc.List(ctx, booking.Filter{})
	if len(list) != 2 {
		t.Fatalf("bookings = %d, want 2", len(list))
	}
	for _, b := range list {
		if b.ID != first.ID && (b.ChangedBy != store.ChangedByAdmin || !b.Start.Equal(time.Date(2027, 3, 1, 12, 45, 0, 0, time.UTC))) {
			t.Fatalf("booked %+v", b)
		}
	}
}
