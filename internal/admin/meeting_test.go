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

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// newMeetingType posts the service form for a call offered by video or as
// "We call you", with fields overriding the defaults.
func newMeetingType(env *testEnv, csrf string, fields url.Values) *http.Response {
	form := url.Values{
		"csrf_token": {csrf}, "name": {"Consult"}, "kind": {"exact"}, "length": {"30"}, "length_unit": {"m"},
		"minimum_notice": {"0"}, "how_far_ahead": {"30"}, "enabled": {"1"}, "hours_mon": {"09:00-17:00"},
		"meeting": {"video", "we_call"}, "meeting_video_url": {"https://meet.example.com/room"},
		"meeting_video_instructions": {"Use the waiting room"},
	}
	for k, v := range fields {
		form[k] = v
	}
	return env.postForm("/admin/event-types", form).Result()
}

func TestServiceFormHowYouMeet(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	page := env.get("/admin/event-types/new").Body.String()
	for _, want := range []string{"How you meet", `name="meeting" value="office"`, `name="meeting" value="video"`, `id="meeting_video_url"`} {
		if !strings.Contains(page, want) {
			t.Errorf("new service form lacks %q", want)
		}
	}
	if res := newMeetingType(env, csrf, nil); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("create: %d", res.StatusCode)
	}
	_, et, err := config.LoadType(env.dir, "consult")
	if err != nil {
		t.Fatal(err)
	}
	if len(et.Meetings) != 2 || et.Meetings[0].Method != config.MethodWeCall || et.Meetings[1].URL != "https://meet.example.com/room" || et.Meetings[1].Instructions != "Use the waiting room" {
		t.Fatalf("meetings = %+v", et.Meetings)
	}
	edit := env.get("/admin/event-types/consult").Body.String()
	if !strings.Contains(edit, `value="https://meet.example.com/room"`) || !strings.Contains(edit, `name="meeting" value="video" checked`) {
		t.Error("edit form does not show the saved methods")
	}

	bad := map[string]url.Values{
		"http link":       {"name": {"Bad one"}, "meeting_video_url": {"http://meet.example.com"}},
		"address + video": {"name": {"Bad two"}, "meeting": {"address", "video"}},
		"other no text":   {"name": {"Bad three"}, "meeting": {"other"}},
		"office no addr":  {"name": {"Bad four"}, "meeting": {"office"}},
	}
	for name, f := range bad {
		if res := newMeetingType(env, csrf, f); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, res.StatusCode)
		}
	}
}

// The office address is a Business setting the "At our office" method uses.
func TestBusinessOfficeAddress(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	page := env.get("/admin/business").Body.String()
	form := url.Values{
		"csrf_token": {csrf}, "file_hash": {extractFileHash(t, page)}, "business_name": {"Shop"},
		"time_zone": {"America/New_York"}, "office_address": {"12 Main St, Suite 4, Springfield"},
		"max_bookings_per_ip": {"5"}, "max_upcoming_per_email": {"3"}, "max_reschedules_per_booking": {"5"},
	}
	if rec := env.postForm("/admin/business", form); rec.Code != http.StatusSeeOther {
		t.Fatalf("save: %d\n%s", rec.Code, rec.Body.String())
	}
	cfg, _ := config.LoadConfig(env.dir)
	if cfg.Business.Office != "12 Main St, Suite 4, Springfield" {
		t.Fatalf("office = %q", cfg.Business.Office)
	}
	// An office-only service now needs no address of its own.
	if res := newMeetingType(env, csrf, url.Values{"meeting": {"office"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("office service: %d", res.StatusCode)
	}
}

// The appointment list, page and schedule show the meeting with a Join or
// Call button, and the owner can change the method.
func TestAppointmentMeetingViewsAndChange(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	if res := newMeetingType(env, csrf, nil); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("create: %d", res.StatusCode)
	}
	start := time.Date(2027, 3, 8, 15, 0, 0, 0, time.UTC) // Monday 10:00 New York
	b, err := env.svc.Book(t.Context(), booking.Request{Type: "consult", Start: start, Name: "Vi", Email: "vi@example.com", Meeting: config.MethodVideo}, env.now)
	if err != nil {
		t.Fatal(err)
	}
	detail := fmt.Sprintf("/admin/bookings/%d", b.ID)
	for path, wants := range map[string][]string{
		"/admin/bookings":                     {"Video call", `href="https://meet.example.com/room"`, "Join"},
		detail:                                {"How you meet", "Join", "Change how you meet", `<option value="we_call">We call you</option>`},
		"/admin/day?date=2027-03-08":          {"Video call", `href="https://meet.example.com/room"`},
		"/admin/week?date=2027-03-08":         {"Consult · Video call"},
		"/admin/bookings/export?tab=upcoming": {"meeting method,meeting details", "Video call,https://meet.example.com/room"},
	} {
		body := env.get(path).Body.String()
		for _, w := range wants {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %q", path, w)
			}
		}
	}

	post := func(vals url.Values) int {
		vals.Set("csrf_token", csrf)
		return env.postForm(detail+"/meeting", vals).Code
	}
	if code := post(url.Values{"meeting": {"we_call"}}); code != http.StatusBadRequest {
		t.Errorf("we_call without a phone: %d", code)
	}
	if code := post(url.Values{"meeting": {"we_call"}, "phone": {"555 123 4567"}}); code != http.StatusSeeOther {
		t.Fatalf("change: %d", code)
	}
	got, _ := env.svc.Get(t.Context(), booking.ByID(b.ID))
	if got.Meeting.Method != config.MethodWeCall || got.Phone != "555 123 4567" || !got.Start.Equal(start) {
		t.Fatalf("after change: %+v", got)
	}
	if body := env.get(detail).Body.String(); !strings.Contains(body, `href="tel:5551234567"`) || !strings.Contains(body, "Call") {
		t.Error("appointment page lacks the Call button")
	}
}

// A service file written before meeting methods loads in the admin as it
// did: the visit keeps its address method, a plain meeting shows none.
func TestOldServiceFilesInAdmin(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	raw, err := os.ReadFile(filepath.Join(env.dir, "types", "estimate-visit.toml"))
	if err != nil || !strings.Contains(string(raw), "needs_address = true") {
		t.Fatalf("starter visit: %v", err)
	}
	if body := env.get("/admin/event-types/estimate-visit").Body.String(); !strings.Contains(body, `name="meeting" value="address" checked`) {
		t.Error("visit does not show At your address")
	}
	b := bookMorningVisit(t, env)
	if body := env.get(fmt.Sprintf("/admin/bookings/%d", b.ID)).Body.String(); strings.Contains(body, "How you meet") {
		t.Error("a visit shows a meeting block")
	}
}
