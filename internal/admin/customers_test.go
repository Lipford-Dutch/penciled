package admin_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

// seedCustomers books Cy's visit (2027-03-08), then cancels a meeting for
// Cy, and books one for Dee.
func seedCustomers(t *testing.T, env *testEnv) (visit, cancelled, other booking.Booking) {
	t.Helper()
	visit = bookMorningVisit(t, env)
	var err error
	cancelled, err = env.svc.Book(t.Context(), booking.Request{Type: "intro-call", Start: time.Date(2027, 3, 9, 14, 0, 0, 0, time.UTC),
		Name: "Cy", Email: "CY@example.com", Note: "Wants a quote for the porch"}, env.now)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled, err = env.svc.Cancel(t.Context(), booking.ByID(cancelled.ID), env.now); err != nil {
		t.Fatal(err)
	}
	other, err = env.svc.Book(t.Context(), booking.Request{Type: "intro-call", Start: time.Date(2027, 3, 10, 14, 0, 0, 0, time.UTC),
		Name: "Dee Ray", Email: "dee@example.com"}, env.now)
	if err != nil {
		t.Fatal(err)
	}
	return visit, cancelled, other
}

func TestAppointmentSearchPage(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	visit, cancelled, other := seedCustomers(t, env)
	if err := env.st.SetPrivateNote(t.Context(), other.ID, "Side door sticks", env.now); err != nil {
		t.Fatal(err)
	}
	row := func(b booking.Booking) string { return fmt.Sprintf(`href="/admin/bookings/%d"`, b.ID) }
	cases := []struct {
		q          string
		want, miss []booking.Booking
	}{
		{"cy@example", []booking.Booking{visit, cancelled}, []booking.Booking{other}}, // cancelled included
		{"555.123.4567", []booking.Booking{visit}, []booking.Booking{other}},          // phone, any format
		{"main st", []booking.Booking{visit}, []booking.Booking{other}},               // street
		{"town", []booking.Booking{visit}, []booking.Booking{other}},                  // city
		{"porch", []booking.Booking{cancelled}, []booking.Booking{visit}},             // customer note
		{"side door", []booking.Booking{other}, []booking.Booking{visit}},             // private note
		{"dee ray", []booking.Booking{other}, []booking.Booking{visit}},               // name
	}
	for _, c := range cases {
		rec := env.get("/admin/bookings?" + url.Values{"q": {c.q}}.Encode())
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: %d", c.q, rec.Code)
		}
		for _, b := range c.want {
			if !strings.Contains(body, row(b)) {
				t.Errorf("%q: appointment %d missing", c.q, b.ID)
			}
		}
		for _, b := range c.miss {
			if strings.Contains(body, row(b)) {
				t.Errorf("%q: appointment %d should not match", c.q, b.ID)
			}
		}
		if !strings.Contains(body, `value="`+c.q+`"`) || !strings.Contains(body, "Clear search") {
			t.Errorf("%q: the search box does not keep the search", c.q)
		}
		if !strings.Contains(body, `href="/admin/bookings/export?q=`) {
			t.Errorf("%q: no export of the results", c.q)
		}
	}
	// Newest first: the cancelled meeting (03-09) before the visit (03-08).
	body := env.get("/admin/bookings?q=cy%40example").Body.String()
	if strings.Index(body, row(cancelled)) > strings.Index(body, row(visit)) {
		t.Error("search results are not newest first")
	}
	if strings.Contains(body, "<script") {
		t.Error("the search page uses a script")
	}

	// The export of the results has exactly the matches, past tabs ignored.
	csv := env.get("/admin/bookings/export?q=cy%40example").Body.String()
	if !strings.Contains(csv, "porch") || !strings.Contains(csv, "1 Main St") || strings.Contains(csv, "Dee Ray") {
		t.Errorf("search export:\n%s", csv)
	}
	if strings.Contains(csv, "Side door") {
		t.Error("export carries a private note")
	}
}

func TestCustomerHistoryAndBookAgain(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	visit, cancelled, other := seedCustomers(t, env)

	detail := env.get(fmt.Sprintf("/admin/bookings/%d", visit.ID)).Body.String()
	if !strings.Contains(detail, `href="/admin/customers?email=cy%40example.com"`) {
		t.Fatal("the appointment page does not link the customer's history")
	}
	rec := env.get("/admin/customers?email=cy%40example.com")
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("history: %d", rec.Code)
	}
	for _, b := range []booking.Booking{visit, cancelled} {
		if !strings.Contains(body, fmt.Sprintf(`href="/admin/bookings/%d"`, b.ID)) {
			t.Errorf("history lacks appointment %d", b.ID)
		}
	}
	if strings.Contains(body, fmt.Sprintf(`href="/admin/bookings/%d"`, other.ID)) {
		t.Error("history shows another customer")
	}
	if !strings.Contains(body, "Cancelled") || !strings.Contains(body, "Confirmed") {
		t.Error("history lacks statuses")
	}
	// The latest contact details: the cancel touched the meeting last.
	if !strings.Contains(body, "CY@example.com") {
		t.Error("history lacks the latest email")
	}
	if rec := env.get("/admin/customers?email=nobody%40example.com"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown customer: %d", rec.Code)
	}

	// Book again: the newest appointment's service and the customer's details.
	start := strings.Index(body, `href="/admin/bookings/new?`)
	if start < 0 {
		t.Fatal("no Book again link")
	}
	href := body[start+len(`href="`):]
	href = strings.ReplaceAll(href[:strings.Index(href, `"`)], "&amp;", "&")
	u, _ := url.Parse(href)
	if q := u.Query(); q.Get("type") != "intro-call" || q.Get("email") != "CY@example.com" || q.Get("name") != "Cy" {
		t.Fatalf("Book again = %s", href)
	}
	form := env.get(href).Body.String()
	for _, want := range []string{`<option value="intro-call" selected`, `name="name" value="Cy"`, `name="email" value="CY@example.com"`} {
		if !strings.Contains(form, want) {
			t.Errorf("new appointment form lacks %s", want)
		}
	}
	// "Find times" keeps the details for the slot form.
	if !strings.Contains(form, `type="hidden" name="email" value="CY@example.com"`) {
		t.Error("the search form does not carry the details")
	}
}

func TestEditDetailsAndPrivateNote(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	visit := bookMorningVisit(t, env)
	path := fmt.Sprintf("/admin/bookings/%d", visit.ID)
	page := env.get(path).Body.String()
	for _, want := range []string{`action="` + path + `/details"`, "Edit customer details", `name="street" maxlength="200" value="1 Main St"`, "Private note"} {
		if !strings.Contains(page, want) {
			t.Errorf("appointment page lacks %q", want)
		}
	}
	// Mail is off: there is no email box to tick.
	if strings.Contains(page, "email_customer") {
		t.Error("email option shown although mail is off")
	}
	vals := url.Values{"csrf_token": {csrf}, "name": {"Cy Park"}, "email": {"cyp@example.com"}, "phone": {"555 222 3333"},
		"street": {"2 High St"}, "city": {"Town"}, "postal_code": {"32110"}}

	// A refused edit keeps what was typed and saves nothing.
	bad := url.Values{}
	for k, v := range vals {
		bad[k] = v
	}
	bad.Set("email", "not an email")
	rec := env.postForm(path+"/details", bad)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Customer email") ||
		!strings.Contains(rec.Body.String(), `value="2 High St"`) {
		t.Fatalf("bad email: %d", rec.Code)
	}
	if got, _ := env.svc.Get(t.Context(), booking.ByID(visit.ID)); got.Name != "Cy" {
		t.Fatal("a refused edit was saved")
	}

	rec = env.postForm(path+"/details", vals)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != path+"?flash=details" {
		t.Fatalf("edit: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	got, _ := env.svc.Get(t.Context(), booking.ByID(visit.ID))
	if got.Name != "Cy Park" || got.Email != "cyp@example.com" || got.Address() != "2 High St, Town 32110" || got.Zone != "south" {
		t.Fatalf("saved %+v", got)
	}
	if body := env.get(path + "?flash=details").Body.String(); !strings.Contains(body, "Customer details saved.") {
		t.Error("no confirmation")
	}

	// Outside the service area: saved, with a warning.
	vals.Set("postal_code", "90210")
	rec = env.postForm(path+"/details", vals)
	if loc := rec.Header().Get("Location"); loc != path+"?flash=details_outside" {
		t.Fatalf("outside: %d %s", rec.Code, loc)
	}
	if body := env.get(path + "?flash=details_outside").Body.String(); !strings.Contains(body, "outside your service area") {
		t.Error("no outside-area warning")
	}

	// The private note: saved, shown on the page and the schedule.
	rec = env.postForm(path+"/private-note", url.Values{"csrf_token": {csrf}, "private_note": {"Dog in yard\r\nUse side gate"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("note: %d", rec.Code)
	}
	if note, _ := env.st.PrivateNote(t.Context(), visit.ID); note != "Dog in yard\nUse side gate" {
		t.Fatalf("note = %q", note)
	}
	if !strings.Contains(env.get(path).Body.String(), "Dog in yard") {
		t.Error("appointment page lacks the note")
	}
	if !strings.Contains(env.get("/admin/day?date=2027-03-08").Body.String(), "Dog in yard") {
		t.Error("schedule lacks the note")
	}
	// Without the CSRF token nothing is saved.
	if rec := env.postForm(path+"/private-note", url.Values{"private_note": {"x"}}); rec.Code == http.StatusSeeOther {
		t.Error("note saved without a CSRF token")
	}
	rec = env.postForm(path+"/private-note", url.Values{"csrf_token": {csrf}, "private_note": {strings.Repeat("x", 4001)}})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("long note: %d", rec.Code)
	}
}
