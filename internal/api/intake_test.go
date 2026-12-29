package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/ops"
)

// addIntake gives the fixture's intro-call two reminders and two questions.
func addIntake(t *testing.T, e *env) {
	t.Helper()
	path := filepath.Join(e.svc.DataDir, "types", "intro-call.toml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	extra := `reminders = ["24h", "2h"]

[[question]]
id = "topic"
label = "What should we cover?"
kind = "text"
required = true

[[question]]
id = "tier"
label = "Plan"
kind = "choice"
options = ["Basic", "Pro"]

[hours]`
	if err := os.WriteFile(path, []byte(strings.Replace(string(body), "[hours]", extra, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIntakeQuestionsOverAPI(t *testing.T) {
	e := newEnv(t, "data")
	addIntake(t, e)
	read, book := e.token(ops.ScopeRead), e.token(ops.ScopeBook)

	et := decodeAs[eventTypeJSON](t, e.do("GET", "/api/v1/types/intro-call", read, ""))
	if len(et.Questions) != 2 || et.Questions[0].ID != "topic" || !et.Questions[0].Required ||
		et.Questions[1].Kind != "choice" || len(et.Questions[1].Options) != 2 {
		t.Fatalf("questions %+v", et.Questions)
	}
	if len(et.ReminderMinutes) != 2 || et.ReminderMinutes[0] != 1440 || et.ReminderMinutes[1] != 120 {
		t.Fatalf("reminder_minutes %v", et.ReminderMinutes)
	}
	// A type without either still lists both, empty.
	other := e.do("GET", "/api/v1/types/estimate-visit", read, "").Body.String()
	if !strings.Contains(other, `"questions": []`) || !strings.Contains(other, `"reminder_minutes": []`) {
		t.Fatalf("empty lists missing: %s", other)
	}

	base := `{"event_type":"intro-call","start":"` + at9 + `","name":"A","email":"a@example.com"`
	for name, tc := range map[string]struct{ answers, field string }{
		"missing required": {`{}`, "answers.topic"},
		"not an option":    {`{"topic":"x","tier":"Gold"}`, "answers.tier"},
		"unknown question": {`{"topic":"x","shoe":"9"}`, "answers.shoe"},
	} {
		t.Run(name, func(t *testing.T) {
			p := wantProblem(t, e.do("POST", "/api/v1/bookings", book, base+`,"answers":`+tc.answers+`}`), http.StatusUnprocessableEntity, CodeInvalidField)
			if p.Field != tc.field {
				t.Fatalf("field %q, want %q", p.Field, tc.field)
			}
		})
	}
	// Answers must be strings.
	wantProblem(t, e.do("POST", "/api/v1/bookings", book, base+`,"answers":{"topic":true}}`), http.StatusBadRequest, CodeBadRequest)

	rec := e.do("POST", "/api/v1/bookings", book, base+`,"answers":{"topic":"Roof leak","tier":"Pro"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	b := decodeAs[bookingJSON](t, rec)
	if len(b.Answers) != 2 || b.Answers[0] != (answerJSON{ID: "topic", Label: "What should we cover?", Kind: "text", Value: "Roof leak"}) || b.Answers[1].Value != "Pro" {
		t.Fatalf("answers %+v", b.Answers)
	}
	got := decodeAs[bookingJSON](t, e.do("GET", "/api/v1/bookings/1", read, ""))
	if len(got.Answers) != 2 {
		t.Fatalf("get answers %+v", got.Answers)
	}
	if body := e.do("GET", "/api/v1/bookings", read, "").Body.String(); !strings.Contains(body, `"Roof leak"`) {
		t.Fatalf("list lacks answers: %s", body)
	}
}
