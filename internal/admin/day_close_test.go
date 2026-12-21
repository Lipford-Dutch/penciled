package admin_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// Close this day: a confirm step that lists the confirmed appointments
// already on the date, then a closed override for that date.
func TestCloseThisDay(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	b := bookMorningVisit(t, env)
	day := "/admin/day?date=2027-03-08"

	page := env.get(day).Body.String()
	if !strings.Contains(page, `href="/admin/day?date=2027-03-08&amp;action=close#close-day">Close this day<`) {
		t.Fatal("schedule lacks the Close this day link")
	}
	if strings.Contains(page, `action="/admin/day/close"`) {
		t.Fatal("schedule closes the day without a confirm step")
	}

	confirm := env.get(day + "&action=close").Body.String()
	link := fmt.Sprintf(`<a href="/admin/bookings/%d">`, b.ID)
	for _, want := range []string{"Close Monday, March 8?", link, "Cy", `action="/admin/day/close"`, `name="date" value="2027-03-08"`, "Keep it open"} {
		if !strings.Contains(confirm, want) {
			t.Errorf("confirm step lacks %q", want)
		}
	}
	empty := env.get("/admin/day?date=2027-03-09&action=close").Body.String()
	if !strings.Contains(empty, "No confirmed appointments are on it.") {
		t.Error("confirm step for an empty day does not say it is empty")
	}

	csrf := extractCSRF(t, confirm)
	for _, bad := range []string{"", "tomorrow", "2027-02-30"} {
		if rec := env.postForm("/admin/day/close", url.Values{"csrf_token": {csrf}, "date": {bad}}); rec.Code != http.StatusBadRequest {
			t.Errorf("close date %q: %d, want 400", bad, rec.Code)
		}
	}
	if rec := env.postForm("/admin/day/close", url.Values{"date": {"2027-03-08"}}); rec.Code != http.StatusForbidden {
		t.Errorf("close without CSRF token: %d, want 403", rec.Code)
	}
	rec := env.postForm("/admin/day/close", url.Values{"csrf_token": {csrf}, "date": {"2027-03-08"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/day?date=2027-03-08&flash=day_closed" {
		t.Fatalf("close: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	var closed int
	for _, o := range cfg.Overrides {
		if o.Date == "2027-03-08" && o.Closed {
			closed++
		}
	}
	if closed != 1 {
		t.Fatalf("overrides = %+v, want one closed 2027-03-08", cfg.Overrides)
	}
	after := env.get(rec.Header().Get("Location")).Body.String()
	for _, want := range []string{"This day is closed to new appointments", "This day is closed</h2>", link} {
		if !strings.Contains(after, want) {
			t.Errorf("schedule after closing lacks %q", want)
		}
	}
	// The appointment already on the date is kept.
	if got, err := env.svc.Store.ByID(t.Context(), b.ID); err != nil || got.Status != booking.StatusConfirmed {
		t.Errorf("appointment after closing: %+v %v", got, err)
	}

	// Closing a day with custom hours turns them into closed, without a duplicate.
	cfg.Overrides = append(cfg.Overrides, config.DateOverride{Date: "2027-03-10", Label: "Short day", Hours: []string{"09:00-12:00"}})
	if _, err := config.SaveConfig(env.dir, cfg, ""); err != nil {
		t.Fatal(err)
	}
	if rec := env.postForm("/admin/day/close", url.Values{"csrf_token": {csrf}, "date": {"2027-03-10"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("close custom-hours day: %d", rec.Code)
	}
	cfg, _ = config.LoadConfig(env.dir)
	for _, o := range cfg.Overrides {
		if o.Date == "2027-03-10" && (!o.Closed || len(o.Hours) != 0 || o.Label != "Short day") {
			t.Errorf("override = %+v", o)
		}
	}
	if len(cfg.Overrides) != 2 {
		t.Errorf("overrides = %+v", cfg.Overrides)
	}
}
