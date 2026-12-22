package admin_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func connectGoogleForMeet(t *testing.T, dir, writeCal string) {
	t.Helper()
	secDir := filepath.Join(dir, "secrets")
	if err := os.MkdirAll(secDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(secDir, "google_secret"), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.toml")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	googleBlock := fmt.Sprintf("\n[calendar.google]\nclient_id = \"cid\"\nclient_secret_file = \"secrets/google_secret\"\nbusy = [\"primary\"]\nwrite = %q\n", writeCal)
	if err := os.WriteFile(cfgPath, append(raw, []byte(googleBlock)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := calendar.SaveToken(dir, &oauth2.Token{
		AccessToken:  "at",
		RefreshToken: "rt",
		Expiry:       time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestServiceFormGoogleMeetDisabledWithoutGoogle(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Without Google connected: option is disabled and explained.
	page := env.get("/admin/event-types/new").Body.String()
	if !strings.Contains(page, `name="meeting" value="google_meet" disabled`) {
		t.Errorf("expected google_meet checkbox to be disabled without Google:\n%s", page)
	}
	if !strings.Contains(page, "Connect Google Calendar and turn on calendar write-back") {
		t.Error("missing explanation for disabled google_meet option")
	}

	// Direct POST attempting to save google_meet while Google is disconnected is refused with a plain message.
	res := env.postForm("/admin/event-types", url.Values{
		"csrf_token": {csrf}, "name": {"Meet call"}, "kind": {"exact"}, "length": {"30"}, "length_unit": {"m"},
		"minimum_notice": {"0"}, "how_far_ahead": {"30"}, "enabled": {"1"}, "hours_mon": {"09:00-17:00"},
		"meeting": {"google_meet"},
	})
	if res.Code != http.StatusBadRequest {
		t.Fatalf("save without Google: status %d, want 400", res.Code)
	}
	if !strings.Contains(res.Body.String(), "Connect Google Calendar") {
		t.Errorf("refusal missing plain message:\n%s", res.Body.String())
	}

	// Google connected, but write-back is off: still disabled and refused.
	connectGoogleForMeet(t, env.dir, "")
	page = env.get("/admin/event-types/new").Body.String()
	if !strings.Contains(page, `name="meeting" value="google_meet" disabled`) {
		t.Error("expected google_meet checkbox to be disabled when write-back is off")
	}
	res = env.postForm("/admin/event-types", url.Values{
		"csrf_token": {csrf}, "name": {"Meet call"}, "kind": {"exact"}, "length": {"30"}, "length_unit": {"m"},
		"minimum_notice": {"0"}, "how_far_ahead": {"30"}, "enabled": {"1"}, "hours_mon": {"09:00-17:00"},
		"meeting": {"google_meet"},
	})
	if res.Code != http.StatusBadRequest {
		t.Fatalf("save with write-back off: status %d, want 400", res.Code)
	}

	// Google connected and write-back on: enabled and saves cleanly.
	cfgPath := filepath.Join(env.dir, "config.toml")
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	updatedCfg := strings.Replace(string(rawCfg), `write = ""`, `write = "primary"`, 1)
	if err := os.WriteFile(cfgPath, []byte(updatedCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	page = env.get("/admin/event-types/new").Body.String()
	if strings.Contains(page, `name="meeting" value="google_meet" disabled`) {
		t.Error("google_meet checkbox should be enabled when Google is connected with write-back on")
	}
	res = env.postForm("/admin/event-types", url.Values{
		"csrf_token": {csrf}, "name": {"Meet call"}, "kind": {"exact"}, "length": {"30"}, "length_unit": {"m"},
		"minimum_notice": {"0"}, "how_far_ahead": {"30"}, "enabled": {"1"}, "hours_mon": {"09:00-17:00"},
		"meeting": {"google_meet"}, "meeting_google_meet_instructions": {"Join on time"},
	})
	if res.Code != http.StatusSeeOther {
		t.Fatalf("save with Google ready: status %d\n%s", res.Code, res.Body.String())
	}
	_, et, err := config.LoadType(env.dir, "meet-call")
	if err != nil {
		t.Fatal(err)
	}
	if len(et.Meetings) != 1 || et.Meetings[0].Method != config.MethodGoogleMeet || et.Meetings[0].Instructions != "Join on time" {
		t.Fatalf("saved meetings = %+v", et.Meetings)
	}
}

func TestAppointmentGoogleMeetErrorAndManualLink(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	connectGoogleForMeet(t, env.dir, "primary")

	res := env.postForm("/admin/event-types", url.Values{
		"csrf_token": {csrf}, "name": {"Meet call"}, "kind": {"exact"}, "length": {"30"}, "length_unit": {"m"},
		"minimum_notice": {"0"}, "how_far_ahead": {"30"}, "enabled": {"1"}, "hours_mon": {"09:00-17:00"},
		"meeting": {"google_meet"},
	})
	if res.Code != http.StatusSeeOther {
		t.Fatalf("create service: %d", res.Code)
	}
	start := time.Date(2027, 3, 8, 15, 0, 0, 0, time.UTC)
	b, err := env.svc.Book(t.Context(), booking.Request{
		Type: "meet-call", Start: start, Name: "Ann", Email: "ann@example.com", Meeting: config.MethodGoogleMeet,
	}, env.now)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate Google Calendar Meet creation failure.
	if err := env.svc.Store.PutCalendarEvent(t.Context(), store.CalendarEvent{
		BookingID:  b.ID,
		Provider:   "google",
		CalendarID: "primary",
		EventID:    "penciled1t1",
		State:      store.EventPending,
		LastError:  "google calendar: Google Meet link creation failed",
	}); err != nil {
		t.Fatal(err)
	}

	// Error appears on the appointment page and delivery page.
	detailPath := fmt.Sprintf("/admin/bookings/%d", b.ID)
	detail := env.get(detailPath).Body.String()
	for _, want := range []string{"Could not create a Google Meet link", "Google Meet link creation failed", "Save meeting link", "Link pending"} {
		if !strings.Contains(detail, want) {
			t.Errorf("appointment page missing %q", want)
		}
	}
	delivery := env.get("/admin/delivery").Body.String()
	if !strings.Contains(delivery, "Google Meet link") || !strings.Contains(delivery, "Google Meet link creation failed") {
		t.Errorf("delivery page missing Google Meet failure:\n%s", delivery)
	}

	// Non-https manual links are rejected.
	for _, bad := range []string{"http://meet.google.com/abc-defg-hij", "javascript:alert(1)", "not a url"} {
		rec := env.postForm(detailPath+"/meeting-link", url.Values{"csrf_token": {csrf}, "meeting_url": {bad}})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("manual link %q: status %d, want 400", bad, rec.Code)
		}
	}

	// Valid https link is saved and shown with a Join button.
	manualURL := "https://meet.google.com/man-ualx-lnk"
	rec := env.postForm(detailPath+"/meeting-link", url.Values{"csrf_token": {csrf}, "meeting_url": {manualURL}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save manual link: status %d\n%s", rec.Code, rec.Body.String())
	}
	after := env.get(detailPath).Body.String()
	if !strings.Contains(after, `href="`+manualURL+`"`) || !strings.Contains(after, "Join") {
		t.Errorf("appointment page missing Join link after manual save:\n%s", after)
	}
}
