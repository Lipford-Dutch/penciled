package admin_test

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

func TestManualBooking(t *testing.T) {
	e := newTestEnv(t, true)
	if _, err := e.st.CreateWebhook(t.Context(), "test", "https://example.com/hook", []string{"booking.created"}, e.now); err != nil {
		t.Fatal(err)
	}
	spy := &spyNotifier{}
	e.svc.Notifiers = append(e.svc.Notifiers, spy)
	for _, path := range []string{"/admin/bookings/new", "/admin/availability"} {
		if rec := e.get(path); rec.Code != 303 {
			t.Fatalf("%s anonymous: %d", path, rec.Code)
		}
	}
	csrf := e.signIn(t, "owner-secret-pass-123")
	for _, path := range []string{"/admin/bookings", "/admin/availability"} {
		if rec := e.postForm(path, url.Values{}); rec.Code != 403 {
			t.Fatalf("%s CSRF: %d", path, rec.Code)
		}
	}
	for _, path := range []string{"/admin/bookings", "/admin/day"} {
		if rec := e.get(path); !strings.Contains(rec.Body.String(), "/admin/bookings/new") {
			t.Fatalf("no new booking on %s", path)
		}
	}
	const path = "/admin/bookings"
	rec := e.get(path + "/new?type=intro-call&date=2027-03-01")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "2027-03-01T14:00:00Z") {
		t.Fatalf("notice: %d %s", rec.Code, rec.Body.String())
	}
	form := url.Values{"csrf_token": {csrf}, "type": {"intro-call"}, "date": {"2027-03-08"}, "action": {"search"}}
	rec = e.postForm(path, form)
	key := regexp.MustCompile(`name="key" value="([^"]+)"`).FindStringSubmatch(rec.Body.String())
	if len(key) != 2 || !strings.Contains(rec.Body.String(), "2027-03-08T14:00:00Z") {
		t.Fatalf("search: %s", rec.Body.String())
	}
	form.Del("action")
	form.Set("key", key[1])
	form.Set("start", "2027-03-08T14:00:00Z")
	form.Set("email", "ann@example.com")
	form.Set("name", "Ann")
	for range 2 {
		if rec = e.postForm(path, form); rec.Code != 303 || rec.Header().Get("Location") != "/admin/bookings/1?flash=created" {
			t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
		}
	}
	b, err := e.svc.Get(t.Context(), booking.ByID(1))
	if err != nil || b.ChangedBy != "admin" || spy.booked != 1 {
		t.Fatalf("actor %q, notified %d, err %v", b.ChangedBy, spy.booked, err)
	}
	deliveries, err := e.st.RecentDeliveries(t.Context(), 1)
	if err != nil || len(deliveries) != 1 || deliveries[0].Type != "booking.created" {
		t.Fatalf("webhooks: %v %v", deliveries, err)
	}
	form.Set("key", strings.Repeat("b", 32))
	if rec = e.postForm(path, form); rec.Code != 409 {
		t.Fatalf("conflict: %d", rec.Code)
	}
	form.Set("type", "estimate-visit")
	form.Set("start", "2027-03-08T18:00:00Z")
	form.Set("postal_code", "99999")
	form.Set("phone", "555 123 4567")
	form.Set("street", "1 Main")
	form.Set("city", "Town")
	if rec = e.postForm(path, form); rec.Code != 400 {
		t.Fatalf("outside: %d", rec.Code)
	}
	form.Set("postal_code", "32101")
	if rec = e.postForm(path, form); rec.Code != 303 {
		t.Fatalf("visit: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAvailabilityEdits(t *testing.T) {
	e := newTestEnv(t, true)
	csrf := e.signIn(t, "owner-secret-pass-123")
	const path = "/admin/availability"
	hash := func() string {
		v, err := config.ConfigHash(e.dir)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	form := url.Values{"csrf_token": {csrf}, "file_hash": {hash()}, "date": {"2027-03-08"}, "mode": {"closed"}, "label": {"Holiday"}}
	post := func(want int) {
		t.Helper()
		rec := e.postForm(path, form)
		if rec.Code != want {
			t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
		}
	}
	post(303)
	post(409)
	if rec := e.get(path); !strings.Contains(rec.Body.String(), "Holiday") {
		t.Fatalf("missing date: %s", rec.Body.String())
	}
	form.Set("original", form.Get("date"))
	form.Set("file_hash", hash())
	form.Set("mode", "custom")
	form.Set("hours", "12:00-09:00")
	post(400)
	form.Set("hours", "10:00-12:00, 13:00-15:00")
	post(303)
	cfg, err := config.LoadConfig(e.dir)
	if err != nil || len(cfg.Overrides) != 1 || len(cfg.Overrides[0].Hours) != 2 {
		t.Fatalf("edit: %v %v", cfg, err)
	}
	form.Set("file_hash", hash())
	form.Set("action", "remove")
	post(303)
	cfg, err = config.LoadConfig(e.dir)
	if err != nil || len(cfg.Overrides) != 0 {
		t.Fatalf("remove: %v %v", cfg, err)
	}
}
