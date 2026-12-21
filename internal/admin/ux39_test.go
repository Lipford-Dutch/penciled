package admin_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

func wantAll(t *testing.T, what, body string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(body, w) {
			t.Errorf("%s: missing %q", what, w)
		}
	}
}

func wantNone(t *testing.T, what, body string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(body, w) {
			t.Errorf("%s: has %q", what, w)
		}
	}
}

// bookVisit books the 8:00 window on Monday 2027-03-08.
func bookVisit(t *testing.T, env *testEnv) booking.Booking {
	t.Helper()
	b, err := env.svc.Book(context.Background(), booking.Request{
		Type: "estimate-visit", Start: time.Date(2027, 3, 8, 13, 0, 0, 0, time.UTC),
		Name: "Ann North", Email: "ann@example.com", Phone: "+1 (386) 555-0142",
		Street: "1 Main St & Co", City: "Northtown", PostalCode: "32101",
	}, env.now)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAdminCancelTakesTwoSteps(t *testing.T) {
	env := newTestEnv(t, true)
	b := bookVisit(t, env)
	csrf := env.signIn(t, "owner-secret-pass-123")
	path := fmt.Sprintf("/admin/bookings/%d", b.ID)
	status := func() booking.Booking {
		got, err := env.svc.Get(context.Background(), booking.ByID(b.ID))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	first := env.get(path).Body.String()
	wantAll(t, "detail", first, path+"?action=cancel#cancel")
	wantNone(t, "detail", first, path+`/cancel"`, "Confirm cancellation")

	step := env.get(path + "?action=cancel").Body.String()
	wantAll(t, "confirm step", step, `action="`+path+`/cancel"`, "Confirm cancellation", "Keep appointment", "Ann North", "2027-03-08", "Email is off")
	if got := status(); got.Status != booking.StatusConfirmed {
		t.Fatalf("opening the confirmation cancelled the booking")
	}

	if rec := env.postForm(path+"/cancel", url.Values{"csrf_token": {csrf}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("POST cancel: %d", rec.Code)
	}
	if got := status(); got.Status != booking.StatusCancelled || got.ChangedBy != booking.ChangedByOwner {
		t.Errorf("after cancel: %s by %q", got.Status, got.ChangedBy)
	}
	wantNone(t, "cancelled", env.get(path+"?action=cancel").Body.String(), "Confirm cancellation")
}

func TestAdminPastBookingIsReadOnly(t *testing.T) {
	env := newTestEnv(t, true)
	b := bookVisit(t, env)
	env.signIn(t, "owner-secret-pass-123")
	env.now = b.End
	for _, q := range []string{"", "?action=cancel"} {
		body := env.get(fmt.Sprintf("/admin/bookings/%d%s", b.ID, q)).Body.String()
		wantAll(t, "past"+q, body, "This appointment has passed")
		wantNone(t, "past"+q, body, "Confirm cancellation", "Reschedule on customer", "action=cancel")
	}
}

func TestAdminContactLinksAndReschedulesByDate(t *testing.T) {
	env := newTestEnv(t, true)
	b := bookVisit(t, env)
	env.signIn(t, "owner-secret-pass-123")
	links := []string{`href="tel:&#43;13865550142"`, `href="mailto:ann@example.com"`,
		`href="https://maps.apple.com/?q=1&#43;Main&#43;St&#43;%26&#43;Co%2C&#43;Northtown&#43;32101"`}
	day := env.get("/admin/day?date=2027-03-08").Body.String()
	wantAll(t, "day", strings.ReplaceAll(day, "+", "&#43;"), links...)
	wantAll(t, "day", day, "data-print hidden", "print.js")

	det := env.get(fmt.Sprintf("/admin/bookings/%d", b.ID)).Body.String()
	wantAll(t, "detail", strings.ReplaceAll(det, "+", "&#43;"), links...)
	groups := regexp.MustCompile(`<optgroup label="([^"]+)">`).FindAllStringSubmatch(det, -1)
	seen := map[string]bool{}
	for _, g := range groups {
		if seen[g[1]] {
			t.Errorf("date %q is grouped twice", g[1])
		}
		seen[g[1]] = true
	}
	if len(groups) < 2 || !seen["Tuesday 2027-03-09"] {
		t.Errorf("reschedule groups = %v", groups)
	}

	req := httptest.NewRequest(http.MethodGet, "/admin/day?date=2027-03-08", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 16; Pixel 9)")
	wantAll(t, "android", env.do(req).Body.String(), `href="geo:0,0?q=1`)

	js := regexp.MustCompile(`src="(/static/[^"]+print\.js)"`).FindStringSubmatch(day)
	if js == nil {
		t.Fatal("no print script")
	}
	if rec := env.get(js[1]); rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Errorf("print.js: %d %v", rec.Code, rec.Header())
	}
}

func TestDashboardChecklist(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	body := env.get("/admin?setup=done").Body.String()
	wantAll(t, "after setup", body, "Before you share your booking link", "Turn on email", "Connect a calendar", "Set your public address", "Make a test appointment", "Email is off")
	wantNone(t, "after setup", body, "is live", "checklist__item--done")

	// Everything needed done: mail, address, a booking. The list goes, and
	// so does the warning. A calendar is optional.
	bookVisit(t, env)
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Server.BaseURL = "http://book.example.com"
	if _, err := config.SaveConfig(env.dir, cfg, ""); err != nil {
		t.Fatal(err)
	}
	body = env.get("/admin").Body.String()
	wantAll(t, "mail still off", body, "Email is off", "Turn on email")
	if n := strings.Count(body, "checklist__item--done"); n != 2 {
		t.Errorf("%d items done, want the address and the booking", n)
	}
	p := filepath.Join(env.dir, "config.toml")
	raw, _ := os.ReadFile(p)
	raw = append(raw, "\n[mail]\nhost = \"127.0.0.1\"\nport = 25\nsecurity = \"none\"\nfrom = \"shop@example.com\"\n"...)
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	wantNone(t, "done", env.get("/admin").Body.String(), "Before you share", "Email is off")
}

func TestAdminFormLabelsAndErrorLinks(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	for _, p := range []string{"/admin/business", "/admin/event-types/new", "/admin/event-types/estimate-visit", "/admin/mail", "/admin/calendars"} {
		body := env.get(p).Body.String()
		ids := map[string]int{}
		for _, m := range regexp.MustCompile(`\sid="([^"]+)"`).FindAllStringSubmatch(body, -1) {
			ids[m[1]]++
		}
		for id, n := range ids {
			if n > 1 {
				t.Errorf("%s: id %q used %d times", p, id, n)
			}
		}
		for _, m := range regexp.MustCompile(`<label for="([^"]*)"`).FindAllStringSubmatch(body, -1) {
			if ids[m[1]] != 1 {
				t.Errorf("%s: label for %q names no control", p, m[1])
			}
		}
		if strings.Contains(body, "<label>") {
			t.Errorf("%s: a label is tied to nothing", p)
		}
	}

	rec := env.postForm("/admin/event-types/estimate-visit", url.Values{"csrf_token": {csrf}, "name": {"Estimate visit"},
		"kind": {"window"}, "length": {"soon"}, "how_far_ahead": {"21"}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad length: %d", rec.Code)
	}
	wantAll(t, "bad length", rec.Body.String(), "<title>Error: ", `<a href="#length">`)

	rec = env.postForm("/admin/event-types/estimate-visit", url.Values{"csrf_token": {csrf}, "name": {"Estimate visit"},
		"kind": {"window"}, "length": {"1h"}, "how_far_ahead": {"21"},
		"win_start": {"08:00", "9"}, "win_end": {"10:00", "11:00"}, "win_capacity": {"1", "1"}, "win_days": {"", ""}})
	wantAll(t, "bad window", rec.Body.String(), `<a href="#win_start_1">`, `id="win_start_1"`)
}

func TestBusinessContactAndLimits(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	post := func(ip string) *httptest.ResponseRecorder {
		return env.postForm("/admin/business", url.Values{"csrf_token": {csrf}, "business_name": {"Shop"},
			"time_zone": {"America/New_York"}, "business_phone": {"555 123 4567"}, "business_email": {"shop@example.com"},
			"max_bookings_per_ip": {ip}, "max_upcoming_per_email": {"3"}, "max_reschedules_per_booking": {"5"}})
	}
	if rec := post("-1"); rec.Code != http.StatusBadRequest {
		t.Errorf("negative limit: %d", rec.Code)
	} else {
		wantAll(t, "negative limit", rec.Body.String(), `<a href="#max_bookings_per_ip">`)
	}
	if rec := post("0"); rec.Code != http.StatusSeeOther {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadConfig(env.dir)
	if err != nil || cfg.Server.MaxBookingsPerIP != 0 || cfg.Server.MaxUpcomingPerEmail != 3 || cfg.Business.Phone != "555 123 4567" {
		t.Errorf("saved %+v %+v, %v", cfg.Business, cfg.Server, err)
	}
	// A form without the fields leaves them alone.
	if rec := env.postForm("/admin/business", url.Values{"csrf_token": {csrf}, "business_name": {"Shop"}, "time_zone": {"America/New_York"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("short form: %d", rec.Code)
	}
	if cfg, _ := config.LoadConfig(env.dir); cfg.Server.MaxBookingsPerIP != 0 || cfg.Business.Email != "shop@example.com" {
		t.Errorf("short form changed %+v %+v", cfg.Business, cfg.Server)
	}
}
