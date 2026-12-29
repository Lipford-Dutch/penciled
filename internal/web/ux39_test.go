package web

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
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

// onlyBooking returns the one stored booking.
func (e *testEnv) onlyBooking(t *testing.T) booking.Booking {
	t.Helper()
	list, err := e.svc.List(context.Background(), booking.Filter{IncludeCancelled: true})
	if err != nil || len(list) != 1 {
		t.Fatalf("bookings = %+v, %v; want one", list, err)
	}
	return list[0]
}

func TestPhoneRequiredForVisitsOffForMeetings(t *testing.T) {
	env := newEnvFrom(t, "service")
	if body := env.get("/service-visit?postal=32101").Body.String(); !strings.Contains(body, `type="tel"`) {
		t.Error("visit form has no phone field")
	}
	if body := env.get("/intro-call").Body.String(); strings.Contains(body, `type="tel"`) {
		t.Error("meeting form asks for a phone number")
	}

	for _, bad := range []string{"", "call me", "12"} {
		form := visitForm(sv8, "32101")
		form.Set("phone", bad)
		rec := env.postForm("/service-visit", form)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("phone %q: status %d, want 400", bad, rec.Code)
		}
		wantAll(t, "phone "+bad, rec.Body.String(), "<title>Error: ", `<a href="#visitor-phone">`, `id="err-phone"`)
	}

	form := visitForm(sv8, "32101")
	form.Set("phone", " +1 (386) 555-0142 ")
	rec := env.postForm("/service-visit", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("visit: status %d", rec.Code)
	}
	if b := env.onlyBooking(t); b.Phone != "+1 (386) 555-0142" {
		t.Errorf("stored phone = %q", b.Phone)
	}
	wantAll(t, "booking page", env.get(rec.Header().Get("Location")).Body.String(), "&#43;1 (386) 555-0142")

	// A number sent with a meeting is not kept.
	env2 := newEnvFrom(t, "service")
	rec = env2.postForm("/intro-call", url.Values{"start": {"2027-03-12T21:00:00Z"}, "name": {"A"},
		"email": {"a@example.com"}, "phone": {"555 123 4567"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("meeting: status %d", rec.Code)
	}
	if b := env2.onlyBooking(t); b.Phone != "" {
		t.Errorf("meeting kept phone %q", b.Phone)
	}
}

func TestErrorSummaryLinksEveryField(t *testing.T) {
	env := newEnvFrom(t, "service")
	rec := env.postForm("/service-visit", url.Values{"postal_code": {"32101"}})
	body := rec.Body.String()
	if rec.Code != http.StatusBadRequest || !strings.Contains(body, "<title>Error: ") {
		t.Fatalf("status %d, want 400 and an Error: title", rec.Code)
	}
	links := regexp.MustCompile(`<li><a href="#([a-z-]+)">`).FindAllStringSubmatch(body, -1)
	if len(links) != 6 {
		t.Errorf("summary links = %v, want start, name, email, phone, street, city", links)
	}
	for _, m := range links {
		if strings.Count(body, `id="`+m[1]+`"`) != 1 {
			t.Errorf("summary link #%s does not name one element", m[1])
		}
	}
	if ok := env.get("/service-visit?postal=32101").Body.String(); strings.Contains(ok, "Error:") || strings.Contains(ok, "error-summary") {
		t.Error("a fresh page reads as an error")
	}
}

func TestPostalChangeKeepsTypedFields(t *testing.T) {
	env := newEnvFrom(t, "service")
	typed := visitForm(sv8, "32102")
	typed.Set("checked_postal", "32101")
	typed.Set("note", "Gate code 12")
	kept := []string{`value="Vic Visitor"`, `value="vic@example.com"`, `value="555 123 4567"`, `value="1 Main St"`, "Gate code 12"}

	// The Check button.
	check := url.Values{}
	for k, v := range typed {
		check[k] = v
	}
	check.Set("action", "check_postal")
	rec := env.postForm("/service-visit", check)
	if rec.Code != http.StatusOK {
		t.Fatalf("check: status %d", rec.Code)
	}
	wantAll(t, "check", rec.Body.String(), append(kept, "We serve 32102", `value="`+sv8+`" checked`)...)
	wantNone(t, "check", rec.Body.String(), "<title>Error:")

	// Confirm with a changed code shows the times again rather than booking.
	rec = env.postForm("/service-visit", typed)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm with a new code: status %d", rec.Code)
	}
	wantAll(t, "confirm", rec.Body.String(), append(kept, "You changed your postal code")...)

	// Outside the area the form is gone, but what was typed comes along.
	check.Set("postal_code", "90210")
	rec = env.postForm("/service-visit", check)
	wantAll(t, "outside", rec.Body.String(), append(kept, "We do not travel to that area yet", `method="post"`)...)
	wantNone(t, "outside", rec.Body.String(), `type="radio"`, "<title>Error:")

	if list, _ := env.svc.List(context.Background(), booking.Filter{}); len(list) != 0 {
		t.Fatalf("checking a postal code booked %d", len(list))
	}
	// The same code written differently is no change.
	typed.Set("checked_postal", "32102")
	typed.Set("postal_code", " 321-02 ")
	if rec = env.postForm("/service-visit", typed); rec.Code != http.StatusSeeOther {
		t.Errorf("same code: status %d, want 303", rec.Code)
	}
}

func TestVisitTimesStayInTheBusinessZone(t *testing.T) {
	env := newEnvFrom(t, "service")
	body := env.get("/service-visit?postal=32101&tz=Asia/Tokyo").Body.String()
	wantAll(t, "visit", body, "Times are shown in Eastern Time (New York).", "8:00 AM to 10:00 AM")
	wantNone(t, "visit", body, "change-zone", "Asia/Tokyo")
	form := visitForm(sv8, "32101")
	form.Set("tz", "Asia/Tokyo")
	loc := env.postForm("/service-visit", form).Header().Get("Location")
	if b := env.onlyBooking(t); b.TimeZone != "America/New_York" {
		t.Errorf("visit stored in zone %q", b.TimeZone)
	}
	wantNone(t, "move", env.get(loc+"?action=reschedule&tz=Asia/Tokyo").Body.String(), "change-zone", "Asia/Tokyo")
	wantAll(t, "meeting", env.get("/intro-call?tz=Asia/Tokyo").Body.String(), `id="change-zone"`, "Times are shown in Japan Time (Tokyo).")
}

func TestCalendarMarkup(t *testing.T) {
	env := newEnvFrom(t, "service")
	for _, f := range []string{"service-visit", "intro-call"} { // far enough for a next-month link
		p := filepath.Join(env.dataDir, "types", f+".toml")
		raw, _ := os.ReadFile(p)
		raw = regexp.MustCompile(`how_far_ahead = "\d+d"`).ReplaceAll(raw, []byte(`how_far_ahead = "60d"`))
		if err := os.WriteFile(p, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rec := env.postForm("/service-visit", visitForm(sv8, "32101"))
	for _, p := range []string{"/service-visit?postal=32101", "/intro-call", rec.Header().Get("Location") + "?action=reschedule"} {
		body := env.get(p).Body.String()
		wantAll(t, p, body, `<section class="month" id="month"`, `#month" aria-label="Next month"`)
		wantNone(t, p, body, `role="grid"`, "<script>")
		if regexp.MustCompile(`<script[^>]*>[^<]`).MatchString(body) {
			t.Errorf("%s: contains inline script", p)
		}
		if regexp.MustCompile(`<span class="day[^>]*aria-label`).MatchString(body) {
			t.Errorf("%s: a plain span carries aria-label", p)
		}
		ids := map[string]bool{}
		for _, m := range regexp.MustCompile(`\sid="([^"]+)"`).FindAllStringSubmatch(body, -1) {
			if ids[m[1]] {
				t.Errorf("%s: id %q twice", p, m[1])
			}
			ids[m[1]] = true
		}
		for _, m := range regexp.MustCompile(`<label for="([^"]+)"`).FindAllStringSubmatch(body, -1) {
			if !ids[m[1]] {
				t.Errorf("%s: label for missing id %q", p, m[1])
			}
		}
	}
}

func TestConfirmationSaysEmailedOnlyWhenItIsSo(t *testing.T) {
	env := newEnvFrom(t, "service")
	ctx := context.Background()
	env.svc.Notifiers = []booking.Notifier{mail.NewNotifier(env.dataDir, env.svc.Store)}
	env.svc.AsyncNotify = true // queue the mail; nothing is sent in this test

	loc := env.postForm("/service-visit", visitForm(sv8, "32101")).Header().Get("Location")
	page := func() string { return html.UnescapeString(env.get(loc).Body.String()) }
	wantAll(t, "mail off", page(), "Save this page", "Bookmark it or copy the link: you need it to view, change or cancel your booking.")
	wantNone(t, "mail off", page(), "We've emailed")

	// Turning mail on later does not mean this booking was mailed.
	cfgPath := filepath.Join(env.dataDir, "config.toml")
	orig, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	withMail := append(append([]byte{}, orig...), "\n[mail]\nhost = \"127.0.0.1\"\nport = 25\nsecurity = \"none\"\nfrom = \"shop@example.com\"\n"...)
	write := func(b []byte) {
		if err := os.WriteFile(cfgPath, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(withMail)
	wantNone(t, "mail on after", page(), "We've emailed")

	// A queued email has not been sent yet.
	form := visitForm(sv8, "32101")
	form.Set("email", "two@example.com")
	loc = env.postForm("/service-visit", form).Header().Get("Location")
	wantAll(t, "queued", page(), "We will try to email two@example.com about this booking.")
	wantNone(t, "queued", page(), "We've emailed")
	write(orig)
	wantNone(t, "queued, then off", page(), "We've emailed", "We will try to email")
	write(withMail)

	// A delivery that failed is not said; one that went out is.
	b, err := env.svc.Get(ctx, booking.ByToken(strings.TrimPrefix(loc, "/b/")))
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := env.svc.Store.DueMailOutbox(ctx, fixedNow, 10)
	if err != nil || len(jobs) != 1 || jobs[0].BookingID != b.ID {
		t.Fatalf("jobs = %+v, %v", jobs, err)
	}
	record := func(status string) {
		if err := env.svc.Store.RecordMail(ctx, store.MailLog{BookingID: b.ID, Kind: jobs[0].Kind,
			RecipientRole: store.MailRoleVisitor, Status: status, At: fixedNow}); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.svc.Store.MarkMailOutboxRetry(ctx, jobs[0].ID, 1, fixedNow.Add(time.Minute), "refused", fixedNow); err != nil {
		t.Fatal(err)
	}
	record(store.MailStatusFailed)
	wantAll(t, "failed", page(), "Save this page", "you need it to view, change or cancel your booking.")
	record(store.MailStatusSent)
	wantAll(t, "sent", page(), "We've emailed you about this booking.")
	wantNone(t, "sent", page(), "with links to change or cancel")
}

func TestUnknownBookingFieldDoesNotExposeKey(t *testing.T) {
	env := newTestEnv(t)
	// The handler reads the clock after parsing the form and before Book
	// reloads the service. Add a required question between those reads.
	now := env.srv.nowFn
	env.srv.nowFn = func() time.Time {
		env.srv.nowFn = now
		addQuestions(t, env.dataDir, "intro-call")
		return fixedNow
	}
	rec := env.postForm("/intro-call", url.Values{
		"start": {"2027-03-12T14:00:00Z"}, "name": {"Ann"}, "email": {"ann@example.com"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("changed form returned %d", rec.Code)
	}
	wantAll(t, "changed form", rec.Body.String(), "The booking form may have changed. Reload the page and try again.")
	wantNone(t, "changed form", rec.Body.String(), "answers.pets", "Check these fields")
}

func TestMissingServiceHidesSlugOnBookingAndDownload(t *testing.T) {
	env := newEnvFrom(t, "service")
	loc := env.postForm("/service-visit", visitForm(sv8, "32101")).Header().Get("Location")
	if err := os.Remove(filepath.Join(env.dataDir, "types", "service-visit.toml")); err != nil {
		t.Fatal(err)
	}
	wantAll(t, "cancel only", env.get(loc).Body.String(), "you need it to view or cancel your booking.")
	wantAll(t, "cancel", env.get(loc+"?action=cancel").Body.String(), "You are cancelling your appointment on")
	for _, path := range []string{loc, loc + "/booking.ics"} {
		body := env.get(path).Body.String()
		wantAll(t, path, body, "Appointment")
		wantNone(t, path, body, "service-visit", "only way to change", "Change or cancel:")
	}
}

func TestBookingICSDownload(t *testing.T) {
	env := newEnvFrom(t, "service")
	loc := env.postForm("/service-visit", visitForm(sv8, "32101")).Header().Get("Location")
	wantAll(t, "page", env.get(loc).Body.String(), `href="`+loc+`/booking.ics"`, "Add to calendar")

	rec := env.get(loc + "/booking.ics")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/calendar; charset=utf-8" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "booking.ics") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, headers %v", rec.Code, rec.Header())
	}
	b := env.onlyBooking(t)
	ics := strings.ReplaceAll(rec.Body.String(), "\r\n ", "")
	wantAll(t, "ics", ics, "UID:"+b.InviteUID, "DTSTART:20270312T130000Z", "DTEND:20270312T150000Z", `LOCATION:1 Main St\, Town 32101`, "STATUS:CONFIRMED")
	wantNone(t, "ics", ics, "METHOD:", "ORGANIZER", "ATTENDEE", b.CancelToken)
	if strings.Contains(env.logText(), strings.TrimPrefix(loc, "/b/")) {
		t.Error("the log holds the booking's token")
	}

	if rec := env.get("/b/nope/booking.ics"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown token: %d", rec.Code)
	}
	env.postForm(loc+"/cancel", url.Values{})
	if rec := env.get(loc + "/booking.ics"); rec.Code != http.StatusNotFound {
		t.Errorf("cancelled booking: %d", rec.Code)
	}
}

func TestPastBookingIsReadOnly(t *testing.T) {
	env := newEnvFrom(t, "service")
	loc := env.postForm("/service-visit", visitForm(sv8, "32101")).Header().Get("Location")
	now := time.Date(2027, 3, 12, 15, 0, 0, 0, time.UTC) // the moment it ends
	env.srv.nowFn = func() time.Time { return now }
	for _, q := range []string{"", "?action=cancel", "?action=reschedule"} {
		body := env.get(loc + q).Body.String()
		wantAll(t, "past"+q, body, "This booking has passed", "This visit was booked for 8:00 AM to 10:00 AM", "1 Main St, Town 32101", "Book another time")
		wantNone(t, "past"+q, body, "You are booked", "We will arrive", "Save this page", "action=cancel", "Confirm cancellation", "Confirm new time", "Add to calendar")
	}
	now = now.Add(-time.Second)
	wantAll(t, "still on", env.get(loc).Body.String(), "You are booked", "action=cancel")
}

func TestContactOnErrorAndPausedPagesAndDescription(t *testing.T) {
	env := newEnvFrom(t, "service")
	if body := env.get("/nope").Body.String(); strings.Contains(body, "contact-lines") {
		t.Error("contact shown though none is set")
	}
	edit := func(file, from, to string) {
		p := filepath.Join(env.dataDir, file)
		raw, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(raw), from) {
			t.Fatalf("%s: %v", file, err)
		}
		if err := os.WriteFile(p, []byte(strings.Replace(string(raw), from, to, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	edit("config.toml", "[business]\n", "[business]\nphone = \"(386) 555-0142\"\nemail = \"shop@example.com\"\n")
	edit("types/service-visit.toml", "kind =", "description = \"We look & quote.\"\nkind =")
	wantAll(t, "error page", env.get("/nope").Body.String(), `href="tel:3865550142"`, "(386) 555-0142", `href="mailto:shop@example.com"`)
	for _, p := range []string{"/", "/service-visit"} {
		wantAll(t, p, env.get(p).Body.String(), "We look &amp; quote.")
	}
}

// Once the owner marks a visit done, its page offers no change that the
// service would then refuse, even before the booked end.
func TestDoneVisitOffersNoChanges(t *testing.T) {
	env := newEnvFrom(t, "service")
	start, err := time.Parse(time.RFC3339, sv8)
	if err != nil {
		t.Fatal(err)
	}
	if rec := env.postForm("/service-visit", visitForm(sv8, "32101")); rec.Code != http.StatusSeeOther {
		t.Fatalf("visit: status %d", rec.Code)
	}
	b := env.onlyBooking(t)
	during := start.Add(10 * time.Minute)
	env.srv.nowFn = func() time.Time { return during }
	wantAll(t, "before Done", env.get("/b/"+b.CancelToken).Body.String(), "?action=cancel")
	if _, err := env.svc.MarkDone(context.Background(), b.ID, during); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "?action=cancel", "?action=reschedule"} {
		body := env.get("/b/" + b.CancelToken + q).Body.String()
		wantAll(t, "done page"+q, body, "<title>Past booking", "Book another time")
		wantNone(t, "done page"+q, body, "?action=cancel", "?action=reschedule", "Confirm cancellation", "Confirm new time")
	}
	rec := env.postForm("/b/"+b.CancelToken+"/cancel", url.Values{})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "already ended") {
		t.Errorf("cancel after Done = %d", rec.Code)
	}
}
