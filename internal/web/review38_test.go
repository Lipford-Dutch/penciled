package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

func TestBookingFormIdempotencyKey(t *testing.T) {
	env := newTestEnv(t)
	form := url.Values{
		"start":           {"2027-03-17T13:00:00Z"},
		"tz":              {"America/New_York"},
		"name":            {"Ann"},
		"email":           {"ann@example.com"},
		"idempotency_key": {"idem-key-12345"},
	}
	r1 := env.postForm("/intro-call", form)
	if r1.Code != http.StatusSeeOther {
		t.Fatalf("first submit = %d, want 303", r1.Code)
	}
	loc1 := r1.Header().Get("Location")
	r2 := env.postForm("/intro-call", form)
	if r2.Code != http.StatusSeeOther {
		t.Fatalf("repeat submit with same idempotency_key = %d, want 303", r2.Code)
	}
	if loc2 := r2.Header().Get("Location"); loc2 != loc1 {
		t.Fatalf("repeat redirect = %q, want %q", loc2, loc1)
	}
	list, err := env.svc.List(context.Background(), booking.Filter{IncludeCancelled: true})
	if err != nil || len(list) != 1 {
		t.Fatalf("bookings count = %d (err=%v), want 1", len(list), err)
	}
}

func TestPublicBookingHoneypotAndLimits(t *testing.T) {
	env := newTestEnv(t)

	// 1. Honeypot filled -> 400 and no booking created.
	hp := env.postForm("/intro-call", url.Values{
		"start":   {"2027-03-17T13:00:00Z"},
		"tz":      {"America/New_York"},
		"name":    {"Bot"},
		"email":   {"bot@example.com"},
		"website": {"https://spam.example"},
	})
	if hp.Code != http.StatusBadRequest {
		t.Fatalf("honeypot status = %d, want 400", hp.Code)
	}

	// 2. Per-email upcoming bookings cap (default 3).
	slots := []string{
		"2027-03-17T13:00:00Z",
		"2027-03-17T14:00:00Z",
		"2027-03-17T15:00:00Z",
		"2027-03-17T17:00:00Z",
	}
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/intro-call", strings.NewReader(url.Values{
			"start": {slots[i]}, "tz": {"America/New_York"}, "name": {"Ann"}, "email": {"ann@example.com"},
		}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "198.51.100.1:1000"
		rec := httptest.NewRecorder()
		env.srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("email booking %d status = %d, want 303", i+1, rec.Code)
		}
	}
	// 4th booking for same email (even from a different IP) -> 429.
	req4 := httptest.NewRequest(http.MethodPost, "/intro-call", strings.NewReader(url.Values{
		"start": {slots[3]}, "tz": {"America/New_York"}, "name": {"Ann"}, "email": {"ANN@example.com"},
	}.Encode()))
	req4.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req4.RemoteAddr = "198.51.100.2:1000"
	rec4 := httptest.NewRecorder()
	env.srv.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusTooManyRequests {
		t.Fatalf("4th booking for same email = %d, want 429", rec4.Code)
	}

	// 3. Per-IP booking limit (default 5/hr) across distinct emails.
	ipSlots := []string{
		"2027-03-18T13:00:00Z",
		"2027-03-18T14:00:00Z",
		"2027-03-18T15:00:00Z",
		"2027-03-18T17:00:00Z",
		"2027-03-18T18:00:00Z",
		"2027-03-18T19:00:00Z",
	}
	for i := 0; i < 5; i++ {
		r := httptest.NewRequest(http.MethodPost, "/intro-call", strings.NewReader(url.Values{
			"start": {ipSlots[i]}, "tz": {"America/New_York"}, "name": {"User"}, "email": {string(rune('a'+i)) + "@example.com"},
		}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr = "198.51.100.50:1234"
		rec := httptest.NewRecorder()
		env.srv.ServeHTTP(rec, r)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("ip booking %d status = %d, want 303", i+1, rec.Code)
		}
	}
	r6 := httptest.NewRequest(http.MethodPost, "/intro-call", strings.NewReader(url.Values{
		"start": {ipSlots[5]}, "tz": {"America/New_York"}, "name": {"User"}, "email": {"f@example.com"},
	}.Encode()))
	r6.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r6.RemoteAddr = "198.51.100.50:5678"
	rec6 := httptest.NewRecorder()
	env.srv.ServeHTTP(rec6, r6)
	if rec6.Code != http.StatusTooManyRequests || rec6.Header().Get("Retry-After") == "" {
		t.Fatalf("6th booking from same IP = %d (Retry-After=%q), want 429", rec6.Code, rec6.Header().Get("Retry-After"))
	}
}

func TestPerBookingRescheduleCapAndEndedBooking(t *testing.T) {
	env := newTestEnv(t)
	curNow := fixedNow
	env.srv.nowFn = func() time.Time { return curNow }
	b, err := env.svc.Book(context.Background(), booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 17, 13, 0, 0, 0, time.UTC),
		Name:  "Ann",
		Email: "ann@example.com",
	}, curNow)
	if err != nil {
		t.Fatal(err)
	}

	// Reschedule 5 times (default cap).
	moves := []string{
		"2027-03-17T14:00:00Z",
		"2027-03-17T15:00:00Z",
		"2027-03-17T17:00:00Z",
		"2027-03-17T18:00:00Z",
		"2027-03-17T19:00:00Z",
	}
	for i, m := range moves {
		r := env.postForm("/b/"+b.RescheduleToken+"/reschedule", url.Values{"start": {m}})
		if r.Code != http.StatusSeeOther {
			t.Fatalf("reschedule %d status = %d, want 303", i+1, r.Code)
		}
	}
	// 6th reschedule -> 429.
	r := env.postForm("/b/"+b.RescheduleToken+"/reschedule", url.Values{"start": {"2027-03-17T13:00:00Z"}})
	if r.Code != http.StatusTooManyRequests {
		t.Fatalf("6th reschedule status = %d, want 429", r.Code)
	}

	// Advance clock past booking end: visitor cancel and reschedule must be refused.
	curNow = time.Date(2027, 3, 18, 0, 0, 0, 0, time.UTC)
	rc := env.postForm("/b/"+b.CancelToken+"/cancel", url.Values{})
	if rc.Code != http.StatusBadRequest {
		t.Fatalf("cancel after end status = %d, want 400", rc.Code)
	}
	rr := env.postForm("/b/"+b.RescheduleToken+"/reschedule", url.Values{"start": {"2027-03-19T13:00:00Z"}})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("reschedule after end status = %d, want 400", rr.Code)
	}
}

func TestZoneGroupsFullIANAList(t *testing.T) {
	var zones []string
	for _, group := range tz.Groups() {
		for _, option := range group.Options {
			zones = append(zones, option.Value)
		}
	}
	if len(zones) < 300 {
		t.Fatalf("ZoneGroups returned only %d zones, want full IANA list (>300)", len(zones))
	}
	wantPresent := map[string]bool{
		"UTC":                            false,
		"Africa/Nairobi":                 false,
		"America/Argentina/Buenos_Aires": false,
		"Asia/Kathmandu":                 false,
		"Pacific/Fiji":                   false,
	}
	for _, z := range zones {
		if _, err := time.LoadLocation(z); err != nil {
			t.Errorf("zone %q failed time.LoadLocation: %v", z, err)
		}
		if _, ok := wantPresent[z]; ok {
			wantPresent[z] = true
		}
	}
	for z, ok := range wantPresent {
		if !ok {
			t.Errorf("expected zone %q in ZoneGroups", z)
		}
	}
}

// TestBookingFormCannotReplayAPIKey: form keys are namespaced, so a visitor
// who submits an API booking's stored idempotency key gets no replay and
// never the API booking's secret /b/<token> page.
func TestBookingFormCannotReplayAPIKey(t *testing.T) {
	env := newTestEnv(t)
	const start = "2027-03-17T13:00:00Z"
	const apiKey = "api:0123456789abcdef"
	at, _ := time.Parse(time.RFC3339, start)
	b, err := env.svc.Book(context.Background(), booking.Request{
		Type: "intro-call", Start: at, Name: "Api Agent", Email: "agent@example.com", IdempotencyKey: apiKey,
	}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{
		"start": {start}, "tz": {"America/New_York"}, "name": {"Mallory"},
		"email": {"mallory@example.com"}, "idempotency_key": {apiKey},
	}
	rec := env.postForm("/intro-call", form)
	if rec.Code == http.StatusSeeOther {
		t.Fatalf("form replayed the API booking: Location %q", rec.Header().Get("Location"))
	}
	body := rec.Body.String() + rec.Header().Get("Location")
	if strings.Contains(body, b.RescheduleToken) || strings.Contains(body, b.CancelToken) {
		t.Fatal("response carries the API booking's token")
	}
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409 (the slot is taken)", rec.Code)
	}
	list, _ := env.svc.List(context.Background(), booking.Filter{IncludeCancelled: true})
	if len(list) != 1 {
		t.Fatalf("%d bookings, want 1", len(list))
	}
}
