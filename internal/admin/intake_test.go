package admin_test

import (
	"bytes"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// typeEditForm is a valid intro-call form with intake rows.
func typeEditForm(csrf, hash string) url.Values {
	return url.Values{
		"csrf_token":     {csrf},
		"file_hash":      {hash},
		"name":           {"Intro call"},
		"kind":           {"exact"},
		"length":         {"30m"},
		"buffer_before":  {"0m"},
		"buffer_after":   {"0m"},
		"minimum_notice": {"2h"},
		"how_far_ahead":  {"30"},
		"daily_cap":      {"0"},
		"enabled":        {"1"},
		"hours_mon":      {"09:00-17:00"},
		"reminders":      {"2h, 24h"},
		"q_id":           {"", "", "", "", ""},
		"q_label":        {"Gate code", "Any pets?", "", "I agree to the terms", ""},
		"q_kind":         {"text", "choice", "text", "checkbox", "text"},
		"q_options":      {"", "None\r\nDog\r\n\r\n Cat ", "", "", ""},
		"q_required":     {"1", "3"},
	}
}

func TestEventTypeFormEditsRemindersAndQuestions(t *testing.T) {
	e := newTestEnv(t, true)
	csrf := e.signIn(t, "owner-secret-pass-123")
	path := filepath.Join(e.dir, "types", "intro-call.toml")

	rec := e.get("/admin/event-types/intro-call")
	if rec.Code != http.StatusOK || strings.Count(rec.Body.String(), `name="q_label"`) != config.MaxQuestions || !strings.Contains(rec.Body.String(), `name="reminders"`) {
		t.Fatalf("form: %d", rec.Code)
	}
	hash := extractFileHash(t, rec.Body.String())

	// Without the CSRF token nothing is written.
	before, _ := os.ReadFile(path)
	bad := typeEditForm("", hash)
	bad.Del("csrf_token")
	if rec := e.postForm("/admin/event-types/intro-call", bad); rec.Code != http.StatusForbidden {
		t.Fatalf("no CSRF: %d", rec.Code)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("file changed without CSRF")
	}

	rec = e.postForm("/admin/event-types/intro-call", typeEditForm(csrf, hash))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	_, et, err := config.LoadType(e.dir, "intro-call")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(et.Reminders, []time.Duration{24 * time.Hour, 2 * time.Hour}) {
		t.Fatalf("reminders %v", et.Reminders)
	}
	want := []config.Question{
		{ID: "gate-code", Label: "Gate code", Kind: "text"},
		{ID: "any-pets", Label: "Any pets?", Kind: "choice", Required: true, Options: []string{"None", "Dog", "Cat"}},
		{ID: "i-agree-to-the-terms", Label: "I agree to the terms", Kind: "checkbox", Required: true},
	}
	if !reflect.DeepEqual(et.Questions, want) {
		t.Fatalf("questions %+v", et.Questions)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "[[question]]\nid = \"gate-code\"\nlabel = \"Gate code\"\nkind = \"text\"\n") ||
		!strings.Contains(string(raw), `reminders = ["24h", "2h"]`) {
		t.Fatalf("file:\n%s", raw)
	}

	// The edit page shows them back; saving it unchanged keeps the ids, even
	// when a label is reworded.
	rec = e.get("/admin/event-types/intro-call")
	body := rec.Body.String()
	for _, s := range []string{`value="24h, 2h"`, `value="gate-code"`, `value="Any pets?"`, "None\nDog\nCat"} {
		if !strings.Contains(body, s) {
			t.Fatalf("edit page lacks %q", s)
		}
	}
	form := typeEditForm(csrf, extractFileHash(t, body))
	form["q_id"] = []string{"gate-code", "any-pets", "", "i-agree-to-the-terms", ""}
	form["q_label"] = []string{"Gate or door code", "Any pets?", "", "I agree to the terms", ""}
	if rec := e.postForm("/admin/event-types/intro-call", form); rec.Code != http.StatusSeeOther {
		t.Fatalf("resave: %d %s", rec.Code, rec.Body.String())
	}
	_, et, _ = config.LoadType(e.dir, "intro-call")
	if et.Questions[0].ID != "gate-code" || et.Questions[0].Label != "Gate or door code" {
		t.Fatalf("after reword %+v", et.Questions[0])
	}

	// Removing a question is clearing its label; clearing reminders turns them off.
	rec = e.get("/admin/event-types/intro-call")
	form = typeEditForm(csrf, extractFileHash(t, rec.Body.String()))
	form["q_label"] = []string{"", "", "", "", ""}
	form.Set("reminders", "")
	if rec := e.postForm("/admin/event-types/intro-call", form); rec.Code != http.StatusSeeOther {
		t.Fatalf("clear: %d", rec.Code)
	}
	_, et, _ = config.LoadType(e.dir, "intro-call")
	if len(et.Questions) != 0 || len(et.Reminders) != 0 {
		t.Fatalf("after clearing %+v %v", et.Questions, et.Reminders)
	}

	// Bad input names the problem and leaves the file as it was.
	for name, mutate := range map[string]func(url.Values){
		"one option":      func(v url.Values) { v["q_options"] = []string{"", "Only", "", "", ""} },
		"reminder 10m":    func(v url.Values) { v.Set("reminders", "10m") },
		"four reminders":  func(v url.Values) { v.Set("reminders", "1h, 2h, 3h, 4h") },
		"bad kind":        func(v url.Values) { v["q_kind"] = []string{"radio", "choice", "text", "checkbox", "text"} },
		"bad key":         func(v url.Values) { v["q_id"] = []string{"Gate Code", "", "", "", ""} },
		"duplicate key":   func(v url.Values) { v["q_id"] = []string{"same", "same", "", "", ""} },
		"long label":      func(v url.Values) { v["q_label"] = []string{strings.Repeat("x", 201), "", "", "", ""} },
		"two-line option": func(v url.Values) { v["q_options"] = []string{"", "a\u0007\nb", "", "", ""} },
	} {
		t.Run(name, func(t *testing.T) {
			rec := e.get("/admin/event-types/intro-call")
			before, _ := os.ReadFile(path)
			form := typeEditForm(csrf, extractFileHash(t, rec.Body.String()))
			mutate(form)
			if rec := e.postForm("/admin/event-types/intro-call", form); rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
				t.Fatal("bad save changed the file")
			}
		})
	}
}

func TestAdminBookingWithAnswers(t *testing.T) {
	e := newTestEnv(t, true)
	csrf := e.signIn(t, "owner-secret-pass-123")
	rec := e.get("/admin/event-types/intro-call")
	if rec := e.postForm("/admin/event-types/intro-call", typeEditForm(csrf, extractFileHash(t, rec.Body.String()))); rec.Code != http.StatusSeeOther {
		t.Fatalf("save type: %d %s", rec.Code, rec.Body.String())
	}

	form := url.Values{"csrf_token": {csrf}, "type": {"intro-call"}, "date": {"2027-03-08"}, "action": {"search"}}
	rec = e.postForm("/admin/bookings", form)
	body := rec.Body.String()
	key := regexp.MustCompile(`name="key" value="([^"]+)"`).FindStringSubmatch(body)
	if len(key) != 2 || !strings.Contains(body, `name="q_gate-code"`) || !strings.Contains(body, `<option value="Dog"`) ||
		!strings.Contains(body, `name="q_i-agree-to-the-terms" value="yes"`) {
		t.Fatalf("form lacks questions: %s", body)
	}
	form.Del("action")
	form.Set("key", key[1])
	form.Set("start", "2027-03-08T14:00:00Z")
	form.Set("name", "Ann")
	form.Set("email", "ann@example.com")
	form.Set("q_gate-code", "<1234>")

	// The required choice is missing: nothing is booked and the form says why.
	rec = e.postForm("/admin/bookings", form)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Any pets?: is required") || !strings.Contains(rec.Body.String(), `value="&lt;1234&gt;"`) {
		t.Fatalf("missing answer: %d %s", rec.Code, rec.Body.String())
	}
	if list, _ := e.svc.List(t.Context(), booking.Filter{IncludeCancelled: true}); len(list) != 0 {
		t.Fatal("booked without a required answer")
	}
	form.Set("q_any-pets", "Dog")
	form.Set("q_i-agree-to-the-terms", "yes")
	if rec = e.postForm("/admin/bookings", form); rec.Code != http.StatusSeeOther {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	b, err := e.svc.Get(t.Context(), booking.ByID(1))
	if err != nil || len(b.Answers) != 3 || b.Answers[0].Value != "<1234>" || b.Answers[2].Value != "yes" {
		t.Fatalf("answers %+v %v", b.Answers, err)
	}

	// Reminders show on the booking page whatever became of them.
	if err := e.st.WithTx(t.Context(), func(tx *store.Tx) error {
		return tx.ScheduleReminders(t.Context(), b.ID, b.Start, []time.Duration{24 * time.Hour}, e.now)
	}); err != nil {
		t.Fatal(err)
	}

	page := e.get("/admin/bookings/1").Body.String()
	for _, want := range []string{"<h2>Answers</h2>", "<dt>Gate code</dt>", "<dd>&lt;1234&gt;</dd>", "<dd>Dog</dd>", "<dd>Yes</dd>",
		"<h3>Reminders</h3>", "24h before", "Scheduled"} {
		if !strings.Contains(page, want) {
			t.Errorf("booking page lacks %q", want)
		}
	}
	rems, err := e.st.Reminders(t.Context(), b.ID)
	if err != nil || len(rems) != 1 {
		t.Fatalf("reminders = %v, %v", rems, err)
	}
	for _, tc := range []struct{ status, label string }{
		{store.ReminderSending, "Sending"},
		{store.ReminderPending, "Retrying"},
		{store.ReminderSent, "Sent"},
		{store.ReminderFailed, "Failed"},
		{store.ReminderCancelled, "Not sent (appointment cancelled or moved)"},
		{store.ReminderSkipped, "Skipped"},
	} {
		if err := e.st.FinishReminder(t.Context(), rems[0].ID, tc.status, 1, time.Time{}, "", e.now); err != nil {
			t.Fatal(err)
		}
		wantAll(t, "reminder", e.get("/admin/bookings/1").Body.String(), `data-label="Status">`+tc.label+`</td>`)
	}
	day := e.get("/admin/day?date=2027-03-08").Body.String()
	for _, want := range []string{`class="job__answers"`, "<dt>Gate code</dt><dd>&lt;1234&gt;</dd>", "<dt>I agree to the terms</dt><dd>Yes</dd>"} {
		if !strings.Contains(day, want) {
			t.Errorf("day sheet lacks %q", want)
		}
	}
	if strings.Contains(day, "<1234>") {
		t.Error("day sheet does not escape an answer")
	}
}
