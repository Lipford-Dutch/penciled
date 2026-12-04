package web

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

// Service fixture, Friday 2027-03-12 (EST): the 08:00 and 10:00 windows.
const (
	sv8  = "2027-03-12T13:00:00Z"
	sv10 = "2027-03-12T15:00:00Z"
)

func visitForm(start, postal string) url.Values {
	return url.Values{
		"start": {start}, "tz": {"America/New_York"}, "name": {"Vic Visitor"}, "email": {"vic@example.com"},
		"street": {"1 Main St"}, "city": {"Town"}, "postal_code": {postal},
	}
}

func noScript(t *testing.T, body string) {
	t.Helper()
	if strings.Contains(strings.ToLower(body), "<script") {
		t.Error("page contains a <script> tag")
	}
}

func TestVisitAsksForPostalCodeFirst(t *testing.T) {
	env := newEnvFrom(t, "service")
	rec := env.get("/service-visit")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `name="postal"`) || strings.Contains(body, `name="start"`) {
		t.Fatalf("first step: status %d, want the postal form and no picker:\n%s", rec.Code, body)
	}
	noScript(t, body)

	rec = env.get("/service-visit?postal=90210")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "We do not travel to that area yet. Call us on 555 0142.") ||
		strings.Contains(body, `name="start"`) || strings.Contains(body, "month__grid") {
		t.Errorf("outside area: status %d, want the owner's message and no picker:\n%s", rec.Code, body)
	}

	rec = env.get("/service-visit?postal=32101&day=2027-03-12")
	body = rec.Body.String()
	for _, want := range []string{"We serve 32101", `value="` + sv8 + `"`, `name="postal_code"`, `value="32101"`, "postal=32101"} {
		if !strings.Contains(body, want) {
			t.Errorf("inside area missing %q", want)
		}
	}
	noScript(t, body)

	if rec := env.get("/service-visit?postal=%24%24"); !strings.Contains(rec.Body.String(), "Enter a postal code") {
		t.Errorf("bad postal code: %d", rec.Code)
	}
}

func TestVisitBooksWithAddress(t *testing.T) {
	env := newEnvFrom(t, "service")
	ctx := context.Background()
	rec := env.postForm("/service-visit", visitForm(sv8, "32101"))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST status %d:\n%s", rec.Code, rec.Body.String())
	}
	list, err := env.svc.List(ctx, booking.Filter{IncludeCancelled: true})
	if err != nil || len(list) != 1 || list[0].Address() != "1 Main St, Town 32101" || list[0].Zone != "north" {
		t.Fatalf("bookings = %+v, %v", list, err)
	}
	page := env.get(rec.Header().Get("Location")).Body.String()
	if !strings.Contains(page, "1 Main St, Town 32101") {
		t.Error("booking page does not show the address")
	}

	// Missing address fields are field errors.
	form := visitForm(sv8, "32101")
	form.Del("street")
	if rec := env.postForm("/service-visit", form); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Enter the street address.") {
		t.Errorf("missing street: %d", rec.Code)
	}

	// Outside the area on POST: the message, 200, nothing booked.
	rec = env.postForm("/service-visit", visitForm(sv8, "90210"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "We do not travel to that area yet.") {
		t.Errorf("outside POST: %d", rec.Code)
	}
	// A postal code in the far zone makes the next window "just taken".
	rec = env.postForm("/service-visit", visitForm(sv10, "32110"))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "That window was just taken.") {
		t.Errorf("far zone POST: %d", rec.Code)
	}
	if list, _ := env.svc.List(ctx, booking.Filter{IncludeCancelled: true}); len(list) != 1 {
		t.Errorf("bookings after refused posts = %d, want 1", len(list))
	}
}

const daySecret = "day-sheet-secret-0123456789"

func TestDaySheetNeedsTheSecret(t *testing.T) {
	env := newEnvFrom(t, "service")
	if rec := env.postForm("/service-visit", visitForm(sv8, "32101")); rec.Code != http.StatusSeeOther {
		t.Fatalf("book: %d", rec.Code)
	}
	notFound := env.get("/nope").Body.String()
	page := "/day/" + daySecret + "?date=2027-03-12"

	// Not configured: 404, the same page as any unknown path.
	if rec := env.get(page); rec.Code != http.StatusNotFound || rec.Body.String() != notFound {
		t.Errorf("unconfigured: %d", rec.Code)
	}
	cfg := filepath.Join(env.dataDir, "config.toml")
	body, _ := os.ReadFile(cfg)
	body = append([]byte("[server]\nday_sheet_secret_env = \"PENCILED_TEST_DAY_SECRET\"\n"), body...)
	if err := os.WriteFile(cfg, body, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PENCILED_TEST_DAY_SECRET", "too-short")
	if rec := env.get("/day/too-short"); rec.Code != http.StatusNotFound {
		t.Errorf("short secret: %d", rec.Code)
	}
	t.Setenv("PENCILED_TEST_DAY_SECRET", daySecret)
	for _, p := range []string{"/day/wrong-secret-0123456789abc", "/day/" + daySecret[:len(daySecret)-1], "/day/"} {
		if rec := env.get(p); rec.Code != http.StatusNotFound || rec.Body.String() != notFound {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}

	rec := env.get(page)
	if rec.Code != http.StatusOK {
		t.Fatalf("right secret: %d", rec.Code)
	}
	html := rec.Body.String()
	for _, want := range []string{"Friday, March 12, 2027", "8:00 to 10:00", "Vic Visitor", "1 Main St, Town 32101", `name="robots" content="noindex`, "?date=2027-03-11", "?date=2027-03-13"} {
		if !strings.Contains(html, want) {
			t.Errorf("day sheet missing %q", want)
		}
	}
	noScript(t, html)
	if rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Header().Get("X-Robots-Tag"), "noindex") {
		t.Errorf("headers = %v", rec.Header())
	}
	if strings.Contains(env.logText(), daySecret) {
		t.Errorf("request log shows the secret:\n%s", env.logText())
	}
	if rec := env.get("/day/" + daySecret + "?date=bad"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad date: %d", rec.Code)
	}
}
