package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

func TestBookConfirmCancelRescheduleFlow(t *testing.T) {
	env := newTestEnv(t)

	// Book intro-call on 2027-03-12T14:00:00Z in Europe/London.
	form := url.Values{
		"start": {"2027-03-12T14:00:00Z"},
		"tz":    {"Europe/London"},
		"name":  {"Hannah Brooks"},
		"email": {"hannah@example.com"},
		"note":  {"Call my mobile"},
	}
	rec := env.postForm("/intro-call", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /intro-call status = %d, want 303\n%s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/b/") {
		t.Fatalf("redirect Location = %q, want /b/<token>", loc)
	}

	// Booking appears in Service.List.
	list, err := env.svc.List(context.Background(), booking.Filter{})
	if err != nil || len(list) != 1 {
		t.Fatalf("Service.List = %d, err = %v", len(list), err)
	}
	b := list[0]
	if b.Name != "Hannah Brooks" || b.Email != "hannah@example.com" || b.TimeZone != "Europe/London" {
		t.Errorf("stored booking = %+v", b)
	}

	// Both tokens find the booking and set Cache-Control: no-store.
	for _, tok := range []string{b.RescheduleToken, b.CancelToken} {
		conf := env.get("/b/" + tok)
		if conf.Code != http.StatusOK {
			t.Fatalf("GET /b/<tok> status = %d", conf.Code)
		}
		assertSecurityHeaders(t, conf)
		if cc := conf.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("GET /b/<tok> Cache-Control = %q, want no-store", cc)
		}
		body := conf.Body.String()
		for _, want := range []string{
			"You are booked",
			"Confirmed",
			"Friday, March 12, 2027",
			"14:00",
			"Times are shown in Europe/London.",
			"Hannah Brooks",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("confirmation missing %q", want)
			}
		}
	}

	// Logs must redact token and never contain email or token.
	logs := env.logText()
	if strings.Contains(logs, b.RescheduleToken) || strings.Contains(logs, b.CancelToken) {
		t.Errorf("logs leaked token:\n%s", logs)
	}
	if strings.Contains(logs, "hannah@example.com") {
		t.Errorf("logs leaked email:\n%s", logs)
	}
	if !strings.Contains(logs, "GET /b/… 200") {
		t.Errorf("logs missing redacted /b/… entry:\n%s", logs)
	}

	// Reschedule flow (GET ?action=reschedule then POST /b/<tok>/reschedule).
	reschedPage := env.get(loc + "?action=reschedule&day=2027-03-12")
	if reschedPage.Code != http.StatusOK || !strings.Contains(reschedPage.Body.String(), "Confirm new time") {
		t.Fatalf("reschedule page status = %d", reschedPage.Code)
	}
	reschedPost := env.postForm(loc+"/reschedule", url.Values{
		"start": {"2027-03-12T15:00:00Z"},
		"tz":    {"Europe/London"},
	})
	if reschedPost.Code != http.StatusSeeOther {
		t.Fatalf("POST reschedule status = %d, want 303", reschedPost.Code)
	}
	afterResched := env.get(loc)
	if !strings.Contains(afterResched.Body.String(), "15:00") {
		t.Errorf("confirmation after reschedule missing new time 15:00")
	}

	// Cancel safeguard page then POST cancel.
	cancelStep := env.get(loc + "?action=cancel")
	if cancelStep.Code != http.StatusOK || !strings.Contains(cancelStep.Body.String(), "Confirm cancellation") {
		t.Fatalf("cancel confirm page status = %d", cancelStep.Code)
	}
	cancelPost := env.postForm(loc+"/cancel", nil)
	if cancelPost.Code != http.StatusSeeOther {
		t.Fatalf("POST cancel status = %d, want 303", cancelPost.Code)
	}
	afterCancel := env.get(loc)
	if !strings.Contains(afterCancel.Body.String(), "Booking cancelled") || !strings.Contains(afterCancel.Body.String(), "Cancelled") {
		t.Errorf("booking page after cancel missing cancelled state")
	}

	// Unknown token returns 404.
	if rec := env.get("/b/does-not-exist"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown token status = %d, want 404", rec.Code)
	}
}

func TestValidationConflictAndBodyCap(t *testing.T) {
	env := newTestEnv(t)

	// Missing fields -> 400 with aria-describedby and preserved input.
	bad := env.postForm("/intro-call", url.Values{
		"name":  {"Ann"},
		"email": {"not-an-email"},
		"note":  {"Keep me"},
	})
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("bad form status = %d, want 400", bad.Code)
	}
	body := bad.Body.String()
	for _, want := range []string{`aria-describedby="err-email"`, `role="alert"`, `value="Ann"`, `Keep me`} {
		if !strings.Contains(body, want) {
			t.Errorf("validation error page missing %q", want)
		}
	}

	// Slot taken between load and submit (window type) -> 409 with DESIGN §3 wording.
	wStart := time.Date(2027, 3, 12, 18, 0, 0, 0, time.UTC) // 13:00-15:00, capacity 1
	if _, err := env.svc.Book(context.Background(), booking.Request{
		Type:  "estimate-visit",
		Start: wStart,
		Name:  "Taken",
		Email: "taken@example.com",
	}, fixedNow); err != nil {
		t.Fatal(err)
	}
	conflict := env.postForm("/estimate-visit", url.Values{
		"start": {wStart.Format(time.RFC3339)},
		"name":  {"Second Visitor"},
		"email": {"second@example.com"},
		"note":  {"Gate code 42"},
	})
	if conflict.Code != http.StatusConflict {
		t.Fatalf("conflict status = %d, want 409", conflict.Code)
	}
	cBody := conflict.Body.String()
	for _, want := range []string{
		"That window was just taken. Pick another one below.",
		`value="Second Visitor"`,
		`value="second@example.com"`,
		"Gate code 42",
	} {
		if !strings.Contains(cBody, want) {
			t.Errorf("conflict page missing %q", want)
		}
	}

	// Body over 64 KB cap is refused with 413.
	huge := url.Values{
		"start": {"2027-03-12T14:00:00Z"},
		"name":  {"Ann"},
		"email": {"ann@example.com"},
		"note":  {strings.Repeat("a", 70*1024)},
	}
	recHuge := env.postForm("/intro-call", huge)
	if recHuge.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body status = %d, want 413", recHuge.Code)
	}
}
