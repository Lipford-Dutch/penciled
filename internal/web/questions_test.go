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

const intakeQuestions = `
[[question]]
id = "gate"
label = "Gate code"
kind = "text"

[[question]]
id = "pets"
label = "Any pets?"
kind = "choice"
required = true
options = ["None", "Dog & cat"]

[[question]]
id = "terms"
label = "I agree to the terms"
kind = "checkbox"
required = true

[hours]`

func addQuestions(t *testing.T, dir, slug string) {
	t.Helper()
	path := filepath.Join(dir, "types", slug+".toml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(body), "[hours]", intakeQuestions, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBookingFormAsksQuestions(t *testing.T) {
	env := newTestEnv(t)
	addQuestions(t, env.dataDir, "intro-call")

	page := env.get("/intro-call?day=2027-03-12").Body.String()
	for _, want := range []string{
		`<label for="visitor-q-gate">Gate code (optional)</label>`,
		`name="q_gate" type="text" maxlength="500"`,
		`<select class="input" id="visitor-q-pets" name="q_pets" required>`,
		`<option value="Dog &amp; cat">Dog &amp; cat</option>`,
		`<input id="visitor-q-terms" name="q_terms" type="checkbox" value="yes" required>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("form lacks %q", want)
		}
	}
	// The questions stand before the note.
	if strings.Index(page, "visitor-q-terms") > strings.Index(page, "visitor-note") {
		t.Error("questions are after the note")
	}

	form := url.Values{
		"start":  {"2027-03-12T14:00:00Z"},
		"name":   {"Hannah"},
		"email":  {"hannah@example.com"},
		"q_gate": {"<4321>"},
		"q_pets": {"Snake"},
	}
	rec := env.postForm("/intro-call", form)
	body := rec.Body.String()
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad answers: %d", rec.Code)
	}
	for _, want := range []string{
		`<a href="#visitor-q-pets">Any pets?: Pick one of the options.</a>`,
		`<a href="#visitor-q-terms">I agree to the terms: Tick this box to continue.</a>`,
		`aria-describedby="err-visitor-q-pets"`,
		`<p class="hint" id="err-visitor-q-terms">Tick this box to continue.</p>`,
		`value="&lt;4321&gt;"`, // what was typed is kept, escaped
	} {
		if !strings.Contains(body, want) {
			t.Errorf("error page lacks %q", want)
		}
	}
	if list, _ := env.svc.List(context.Background(), booking.Filter{IncludeCancelled: true}); len(list) != 0 {
		t.Fatal("booked with bad answers")
	}

	// A made-up question is ignored by the form: it only reads its own.
	form.Set("q_pets", "Dog & cat")
	form.Set("q_terms", "yes")
	form.Set("q_shoe", "9")
	rec = env.postForm("/intro-call", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("book: %d %s", rec.Code, rec.Body.String())
	}
	list, err := env.svc.List(context.Background(), booking.Filter{})
	if err != nil || len(list) != 1 {
		t.Fatalf("list %v %v", list, err)
	}
	got := list[0].Answers
	if len(got) != 3 || got[0].Value != "<4321>" || got[1].Value != "Dog & cat" || got[2].Value != "yes" {
		t.Fatalf("answers %+v", got)
	}
}

func TestBookingFormLongAnswer(t *testing.T) {
	env := newTestEnv(t)
	addQuestions(t, env.dataDir, "intro-call")
	rec := env.postForm("/intro-call", url.Values{
		"start": {"2027-03-12T14:00:00Z"}, "name": {"H"}, "email": {"h@example.com"},
		"q_gate": {strings.Repeat("x", booking.MaxAnswer+1)}, "q_pets": {"None"}, "q_terms": {"yes"},
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "This answer must be 500 characters or fewer.") {
		t.Fatalf("long answer: %d", rec.Code)
	}
}

// Checking a new postal code on a visit keeps the answers typed so far.
func TestPostalCheckKeepsAnswers(t *testing.T) {
	env := newEnvFrom(t, "service")
	addQuestions(t, env.dataDir, "service-visit")
	rec := env.postForm("/service-visit", url.Values{
		"action": {"check_postal"}, "postal_code": {"32101"}, "name": {"Sam"},
		"q_gate": {"77"}, "q_pets": {"None"}, "q_terms": {"yes"},
	})
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("check: %d", rec.Code)
	}
	for _, want := range []string{`name="q_gate" type="text" maxlength="500" value="77"`, `<option value="None" selected>`, `value="yes" checked`} {
		if !strings.Contains(body, want) {
			t.Errorf("after postal check, form lacks %q", want)
		}
	}
}
