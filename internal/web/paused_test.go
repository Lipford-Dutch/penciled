package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/slots"
)

// neverSynced is a busy source that cannot answer, like a calendar that has
// never synced.
type neverSynced struct{}

func (neverSynced) Busy(context.Context, time.Time, time.Time) ([]slots.Interval, error) {
	return nil, errors.New("calendar ics:work has never synced")
}

func checkPaused(t *testing.T, env *testEnv, what string, code int, body string) {
	t.Helper()
	if code != http.StatusServiceUnavailable {
		t.Errorf("%s: status = %d, want 503", what, code)
	}
	if !strings.Contains(body, pausedHeading) || !strings.Contains(body, pausedMessage) {
		t.Errorf("%s: paused page missing its words:\n%s", what, body)
	}
	if strings.Contains(body, "never synced") || strings.Contains(body, "ics:work") || strings.Contains(body, "Something went wrong") {
		t.Errorf("%s: page shows the technical cause or a generic error", what)
	}
}

func TestNeverSyncedCalendarPausesBooking(t *testing.T) {
	env := newTestEnv(t)
	// A booking made while the calendar was fine.
	b, err := env.svc.Book(context.Background(), booking.Request{
		Type: "intro-call", Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC), Name: "A", Email: "a@example.com",
	}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	env.svc.Busy = []booking.BusySource{neverSynced{}}

	if rec := env.get("/"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "intro-call") {
		t.Errorf("index while paused: %d", rec.Code)
	}

	before := strings.Count(env.logText(), "booking paused")
	rec := env.get("/intro-call?day=2027-03-12")
	checkPaused(t, env, "GET type page", rec.Code, rec.Body.String())
	if n := strings.Count(env.logText(), "booking paused: booking is unavailable: calendar ics:work has never synced") - before; n != 1 {
		t.Errorf("cause logged %d times for one request:\n%s", n, env.logText())
	}

	form := url.Values{"start": {"2027-03-12T15:00:00Z"}, "tz": {"America/New_York"}, "name": {"B"}, "email": {"b@example.com"}}
	before = strings.Count(env.logText(), "booking paused")
	rec = env.postForm("/intro-call", form)
	checkPaused(t, env, "POST type page", rec.Code, rec.Body.String())
	if n := strings.Count(env.logText(), "booking paused") - before; n != 1 {
		t.Errorf("POST logged the cause %d times", n)
	}
	if list, _ := env.svc.List(context.Background(), booking.Filter{}); len(list) != 1 {
		t.Errorf("bookings while paused = %d, want 1", len(list))
	}

	rec = env.get("/b/" + b.RescheduleToken + "?action=reschedule")
	checkPaused(t, env, "GET reschedule picker", rec.Code, rec.Body.String())
	rec = env.postForm("/b/"+b.RescheduleToken+"/reschedule", url.Values{"start": {"2027-03-12T15:00:00Z"}})
	checkPaused(t, env, "POST reschedule", rec.Code, rec.Body.String())

	// The booking page itself and cancelling still work.
	if rec := env.get("/b/" + b.RescheduleToken); rec.Code != http.StatusOK {
		t.Errorf("booking page while paused: %d", rec.Code)
	}
	if rec := env.postForm("/b/"+b.CancelToken+"/cancel", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Errorf("cancel while paused: %d", rec.Code)
	}
}
