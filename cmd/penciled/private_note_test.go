package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/admin"
	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

// privateSecret is the owner's private note in TestPrivateNoteNeverLeaks.
const privateSecret = "OWNER-ONLY-gate-code-7731"

// TestPrivateNoteNeverLeaks gives an appointment a private note, then
// changes it in every way that sends something out, and checks that the
// note reaches none of: customer emails and their .ics files, public
// pages, the Google Calendar event, webhooks, the read-scope API, MCP read
// tools and the CSV export. Only the owner's own pages and the admin-scope
// API show it.
func TestPrivateNoteNeverLeaks(t *testing.T) {
	smtp, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "test-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer smtp.Close()
	dir := fixtureWithMail(t, smtp.Port())
	google := useFakeGoogle(t)
	appendConfig(t, dir, "\n[calendar.google]\nclient_id = \"client-1\"\nclient_secret_env = \"PENCILED_TEST_GOOGLE_SECRET\"\nbusy = []\n")
	t.Setenv("PENCILED_DATA", dir)
	expect(t, exitOK, "connect", "google")
	token := func(scope string) string {
		var tok jsonToken
		out := expect(t, exitOK, "tokens", "create", "--name", scope, "--scope", scope, "--json", fixedNow)
		if err := json.Unmarshal([]byte(out), &tok); err != nil {
			t.Fatal(err)
		}
		return tok.Token
	}
	readTok, adminTok := token("read"), token("admin")

	ctx := context.Background()
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	svc, done, err := openService(ctx, dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if _, err := svc.Store.CreateWebhook(ctx, "hook", "https://hooks.example.com/x",
		[]string{"booking.created", "booking.updated", "booking.rescheduled", "booking.canceled"}, now); err != nil {
		t.Fatal(err)
	}
	srv, _, err := newWebServer(svc, web.Options{Now: func() time.Time { return now }, Logf: t.Logf}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	b, err := svc.Book(ctx, booking.Request{Type: "intro-call", Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name: "Ann Lee", Email: "ann@example.com", Note: "Customer note"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.SetPrivateNote(ctx, b.ID, privateSecret, now); err != nil {
		t.Fatal(err)
	}
	// Everything that sends: a details edit with the email, a move, a cancel.
	if _, err := svc.UpdateDetails(ctx, b.ID, booking.Details{Name: "Ann Lee-Park", Email: "ann@example.com", EmailCustomer: true}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reschedule(ctx, booking.ByID(b.ID), time.Date(2027, 3, 12, 16, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}

	clean := func(where, s string) {
		t.Helper()
		if strings.Contains(s, privateSecret) || strings.Contains(s, "private_note") {
			t.Errorf("%s carries the private note:\n%s", where, s)
		}
	}
	get := func(path, bearer string) string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, resp.StatusCode, body)
		}
		return string(body)
	}

	// Customer emails, owner copies and their .ics files.
	sawDetails := false
	for _, m := range smtp.Messages() {
		parts := mailParts(t, m.Raw)
		for ctype, body := range parts {
			clean("email "+ctype, body)
		}
		sawDetails = sawDetails || strings.Contains(parts["text/plain"], "Your details were updated")
	}
	if !sawDetails {
		t.Error("the ticked 'Email the customer the updated details' sent nothing")
	}

	// The Google Calendar event, rewritten with the new name.
	evs := google.Events("primary")
	if len(evs) == 0 {
		t.Fatal("no calendar event written")
	}
	for _, ev := range evs {
		clean("calendar event", ev.Summary+"\n"+ev.Description+"\n"+ev.Location)
		if !strings.Contains(ev.Summary+ev.Description, "Ann Lee-Park") {
			t.Errorf("calendar event not updated with the new name: %q", ev.Summary)
		}
	}

	// Webhooks, booking.updated included.
	sawUpdated := false
	for i := 0; i < 20; i++ {
		j, err := svc.Store.ClaimWebhook(ctx, now.Add(time.Hour))
		if err != nil || j.ID == 0 {
			break
		}
		clean("webhook", j.Body)
		sawUpdated = sawUpdated || strings.Contains(j.Body, "booking.updated")
		_ = svc.Store.FinishWebhook(ctx, j, 200, "", now)
	}
	if !sawUpdated {
		t.Error("no booking.updated webhook for the details edit")
	}

	// Public pages.
	clean("manage page", get("/b/"+b.CancelToken, ""))
	clean("booking page", get("/intro-call?day=2027-03-12", ""))

	// The read-scope API and MCP read tools.
	id := fmt.Sprint(b.ID)
	clean("read API booking", get("/api/v1/bookings/"+id, readTok))
	clean("read API list", get("/api/v1/bookings?status=all", readTok))
	clean("read API day", get("/api/v1/day?date=2027-03-12", readTok))
	for _, call := range []string{
		`{"name":"get_booking","arguments":{"id":` + id + `}}`,
		`{"name":"list_bookings","arguments":{"status":"all"}}`,
		`{"name":"get_day_sheet","arguments":{"date":"2027-03-12"}}`,
	} {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+call+`}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+readTok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(body), "Ann Lee-Park") {
			t.Errorf("MCP %s did not answer the booking: %s", call, body)
		}
		clean("MCP "+call, string(body))
	}

	// The admin-scope API is the one place outside the admin that has it.
	if body := get("/api/v1/bookings/"+id, adminTok); !strings.Contains(body, `"private_note": "`+privateSecret+`"`) {
		t.Errorf("admin API lacks the private note: %s", body)
	}

	// The owner's CSV export leaves it out; the appointment page and the
	// schedule show it.
	if err := admin.SetPassword(ctx, dir, svc.Store, "owner-secret-pass-123"); err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	owner := &http.Client{Jar: jar}
	page := func(path string) string {
		t.Helper()
		resp, err := owner.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	csrf := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(page("/admin/sign-in"))
	if csrf == nil {
		t.Fatal("no sign-in form")
	}
	resp, err := owner.PostForm(ts.URL+"/admin/sign-in", url.Values{"csrf_token": {csrf[1]}, "password": {"owner-secret-pass-123"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, path := range []string{"/admin/bookings/export?tab=upcoming", "/admin/bookings/export?q=Ann"} {
		csv := page(path)
		if !strings.Contains(csv, "Ann Lee-Park") {
			t.Fatalf("export %s has no appointment (signed in?): %s", path, csv)
		}
		clean("CSV export "+path, csv)
	}
	if !strings.Contains(page("/admin/bookings/"+id), privateSecret) {
		t.Error("the appointment page does not show the private note")
	}
	if !strings.Contains(page("/admin/day?date=2027-03-12"), privateSecret) {
		t.Error("the schedule does not show the private note")
	}
}
