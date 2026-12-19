package config

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

const intakeBase = `name = "Visit"
kind = "exact"
length = "30m"
buffer_before = "0m"
buffer_after = "0m"
minimum_notice = "0m"
how_far_ahead = "14d"
`

const intakeHours = `
[hours]
mon = ["09:00-17:00"]
`

func parseIntake(t *testing.T, extra string) (*EventType, []FieldError) {
	t.Helper()
	loc, _ := time.LoadLocation("America/New_York")
	return parseEventTypeBytes([]byte(intakeBase+extra+intakeHours), "types/visit.toml", "visit", "America/New_York", loc)
}

func TestRemindersAndQuestionsParse(t *testing.T) {
	et, errs := parseIntake(t, `reminders = ["2h", "24h", "30m"]

[[question]]
id = "gate_code"
label = "Gate code"
kind = "text"

[[question]]
id = "pets"
label = "  Any pets?  "
kind = "choice"
required = true
options = ["None", "Dog", " Cat "]

[[question]]
id = "consent"
label = "OK to text me on the day"
kind = "checkbox"
`)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if want := []time.Duration{24 * time.Hour, 2 * time.Hour, 30 * time.Minute}; !reflect.DeepEqual(et.Reminders, want) {
		t.Errorf("reminders = %v, want longest first %v", et.Reminders, want)
	}
	want := []Question{
		{ID: "gate_code", Label: "Gate code", Kind: QuestionText},
		{ID: "pets", Label: "Any pets?", Kind: QuestionChoice, Required: true, Options: []string{"None", "Dog", "Cat"}},
		{ID: "consent", Label: "OK to text me on the day", Kind: QuestionCheckbox},
	}
	if !reflect.DeepEqual(et.Questions, want) {
		t.Errorf("questions = %+v", et.Questions)
	}

	// The canonical file round-trips, and keeps [[question]] before [hours].
	out := string(FormatEventType(et, "America/New_York"))
	if !strings.Contains(out, `reminders = ["24h", "2h", "30m"]`) || strings.Index(out, "[[question]]") > strings.Index(out, "[hours]") {
		t.Fatalf("formatted:\n%s", out)
	}
	loc, _ := time.LoadLocation("America/New_York")
	again, errs := parseEventTypeBytes([]byte(out), "types/visit.toml", "visit", "America/New_York", loc)
	if len(errs) > 0 {
		t.Fatalf("round trip: %v\n%s", errs, out)
	}
	if !reflect.DeepEqual(again.Questions, et.Questions) || !reflect.DeepEqual(again.Reminders, et.Reminders) {
		t.Fatalf("round trip changed: %+v %v", again.Questions, again.Reminders)
	}
}

func TestRemindersAndQuestionsAreOptional(t *testing.T) {
	et, errs := parseIntake(t, "")
	if len(errs) > 0 || len(et.Reminders) != 0 || len(et.Questions) != 0 {
		t.Fatalf("et=%+v errs=%v", et, errs)
	}
	if out := string(FormatEventType(et, "America/New_York")); strings.Contains(out, "reminders") || strings.Contains(out, "question") {
		t.Fatalf("empty fields written:\n%s", out)
	}
}

func TestBadRemindersAndQuestions(t *testing.T) {
	q := func(body string) string { return "\n[[question]]\n" + body + "\n" }
	text := func(id string) string { return q(`id = "` + id + `"` + "\nlabel = \"Q\"\nkind = \"text\"") }
	for name, tc := range map[string]struct{ extra, key string }{
		"four reminders":     {`reminders = ["1h", "2h", "3h", "4h"]`, "reminders"},
		"reminder too soon":  {`reminders = ["10m"]`, "reminders"},
		"reminder too early": {`reminders = ["200h"]`, "reminders"},
		"reminder twice":     {`reminders = ["1h", "60m"]`, "reminders"},
		"reminder not time":  {`reminders = ["soon"]`, "reminders"},
		"reminder seconds":   {`reminders = ["90s"]`, "reminders"},
		"six questions":      {text("a") + text("b") + text("c") + text("d") + text("e") + text("f"), "question"},
		"bad id":             {text("Gate Code"), "question[0].id"},
		"long id":            {text(strings.Repeat("a", 33)), "question[0].id"},
		"duplicate id":       {text("a") + text("a"), "question[1].id"},
		"empty label":        {q("id = \"a\"\nkind = \"text\""), "question[0].label"},
		"long label":         {q("id = \"a\"\nkind = \"text\"\nlabel = \"" + strings.Repeat("x", 201) + "\""), "question[0].label"},
		"two-line label":     {q("id = \"a\"\nkind = \"text\"\nlabel = \"a\\nb\""), "question[0].label"},
		"bad kind":           {q("id = \"a\"\nlabel = \"Q\"\nkind = \"radio\""), "question[0].kind"},
		"text with options":  {q("id = \"a\"\nlabel = \"Q\"\nkind = \"text\"\noptions = [\"x\", \"y\"]"), "question[0].options"},
		"one option":         {q("id = \"a\"\nlabel = \"Q\"\nkind = \"choice\"\noptions = [\"x\"]"), "question[0].options"},
		"eleven options":     {q("id = \"a\"\nlabel = \"Q\"\nkind = \"choice\"\noptions = [\"1\",\"2\",\"3\",\"4\",\"5\",\"6\",\"7\",\"8\",\"9\",\"10\",\"11\"]"), "question[0].options"},
		"duplicate option":   {q("id = \"a\"\nlabel = \"Q\"\nkind = \"choice\"\noptions = [\"x\", \" x\"]"), "question[0].options"},
		"empty option":       {q("id = \"a\"\nlabel = \"Q\"\nkind = \"choice\"\noptions = [\"x\", \"\"]"), "question[0].options"},
		"long option":        {q("id = \"a\"\nlabel = \"Q\"\nkind = \"choice\"\noptions = [\"x\", \"" + strings.Repeat("y", 101) + "\"]"), "question[0].options"},
		"unknown key":        {q("id = \"a\"\nlabel = \"Q\"\nkind = \"text\"\nshow_if = \"b\""), "question.show_if"},
	} {
		t.Run(name, func(t *testing.T) {
			_, errs := parseIntake(t, tc.extra)
			found := false
			for _, e := range errs {
				if e.Key == tc.key {
					found = true
				}
			}
			if !found {
				t.Fatalf("errs = %v, want one on %q", errs, tc.key)
			}
		})
	}
}

func TestQuestionID(t *testing.T) {
	taken := map[string]bool{"gate-code": true}
	if got := QuestionID("Gate code?", taken); got != "gate-code-2" {
		t.Errorf("QuestionID = %q", got)
	}
	if got := QuestionID("!!!", nil); got != "question" {
		t.Errorf("QuestionID = %q", got)
	}
	if got := QuestionID(strings.Repeat("long ", 20), nil); !ValidQuestionID(got) {
		t.Errorf("QuestionID = %q is not valid", got)
	}
}
