package booking

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

var testQuestions = []config.Question{
	{ID: "gate", Label: "Gate code", Kind: config.QuestionText},
	{ID: "pets", Label: "Any pets?", Kind: config.QuestionChoice, Required: true, Options: []string{"None", "Dog"}},
	{ID: "consent", Label: "Text me", Kind: config.QuestionCheckbox},
	{ID: "terms", Label: "I agree", Kind: config.QuestionCheckbox, Required: true},
}

func TestCheckAnswers(t *testing.T) {
	got, errs := CheckAnswers(testQuestions, map[string]string{"gate": "  1234 ", "pets": "Dog", "terms": "on"})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	want := []Answer{
		{QuestionID: "gate", Label: "Gate code", Kind: "text", Value: "1234"},
		{QuestionID: "pets", Label: "Any pets?", Kind: "choice", Value: "Dog"},
		{QuestionID: "consent", Label: "Text me", Kind: "checkbox", Value: "no"},
		{QuestionID: "terms", Label: "I agree", Kind: "checkbox", Value: "yes"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("answers = %+v", got)
	}

	// An optional text left empty is not stored.
	got, _ = CheckAnswers(testQuestions, map[string]string{"pets": "None", "terms": "yes"})
	if len(got) != 3 || got[0].QuestionID != "pets" {
		t.Fatalf("answers = %+v", got)
	}

	for name, tc := range map[string]struct {
		in          map[string]string
		field, code string
	}{
		"required choice":  {map[string]string{"terms": "yes"}, "answers.pets", AnswerRequired},
		"not an option":    {map[string]string{"pets": "Cat", "terms": "yes"}, "answers.pets", AnswerNotOption},
		"option case":      {map[string]string{"pets": "dog", "terms": "yes"}, "answers.pets", AnswerNotOption},
		"box not ticked":   {map[string]string{"pets": "Dog", "terms": "no"}, "answers.terms", AnswerRequired},
		"box not yes/no":   {map[string]string{"pets": "Dog", "terms": "maybe"}, "answers.terms", AnswerNotYesNo},
		"too long":         {map[string]string{"gate": strings.Repeat("é", MaxAnswer+1), "pets": "Dog", "terms": "yes"}, "answers.gate", AnswerTooLong},
		"two lines":        {map[string]string{"gate": "a\nb", "pets": "Dog", "terms": "yes"}, "answers.gate", AnswerOneLine},
		"unknown question": {map[string]string{"pets": "Dog", "terms": "yes", "shoe_size": "9"}, "answers.shoe_size", AnswerUnknown},
		"garbage id":       {map[string]string{"pets": "Dog", "terms": "yes", "<b>": "x"}, "answers", AnswerUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			_, errs := CheckAnswers(testQuestions, tc.in)
			if len(errs) != 1 || errs[0].Field() != tc.field || errs[0].Code != tc.code {
				t.Fatalf("errs = %+v, want %s %s", errs, tc.field, tc.code)
			}
		})
	}

	// Exactly MaxAnswer characters is fine.
	if _, errs := CheckAnswers(testQuestions, map[string]string{"gate": strings.Repeat("é", MaxAnswer), "pets": "Dog", "terms": "yes"}); len(errs) > 0 {
		t.Fatal(errs)
	}
	// No questions, no answers: nothing to check.
	if got, errs := CheckAnswers(nil, nil); got != nil || errs != nil {
		t.Fatalf("%v %v", got, errs)
	}
}

func TestBookStoresAnswers(t *testing.T) {
	dir := fixtureDir(t)
	path := filepath.Join(dir, "types", "intro-call.toml")
	body, _ := os.ReadFile(path)
	extra := `
[[question]]
id = "gate"
label = "Gate code"
kind = "text"

[[question]]
id = "pets"
label = "Any pets?"
kind = "choice"
required = true
options = ["None", "Dog"]

[hours]`
	if err := os.WriteFile(path, []byte(strings.Replace(string(body), "[hours]", extra, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := newService(t, dir)
	ctx := context.Background()

	// A missing required answer books nothing.
	_, err := svc.Book(ctx, req("intro-call", call9, "ann"), now)
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "answers.pets" {
		t.Fatalf("Book without answer = %v", err)
	}
	r := req("intro-call", call9, "ann")
	r.Answers = map[string]string{"pets": "Dog", "gate": "#12"}
	b, err := svc.Book(ctx, r, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []Answer{{QuestionID: "gate", Label: "Gate code", Kind: "text", Value: "#12"}, {QuestionID: "pets", Label: "Any pets?", Kind: "choice", Value: "Dog"}}
	if !reflect.DeepEqual(b.Answers, want) {
		t.Fatalf("booked answers %+v", b.Answers)
	}
	got, err := svc.Get(ctx, ByID(b.ID))
	if err != nil || !reflect.DeepEqual(got.Answers, want) {
		t.Fatalf("stored answers %+v %v", got.Answers, err)
	}

	// The labels are kept as asked, even after the owner edits the question.
	if err := os.WriteFile(path, []byte(strings.Replace(string(body), "[hours]", strings.Replace(extra, "Gate code", "Door code", 1), 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := svc.List(ctx, Filter{})
	if err != nil || len(list) != 1 || list[0].Answers[0].Label != "Gate code" {
		t.Fatalf("listed %+v %v", list, err)
	}

	// Moving the booking keeps its answers.
	moved, err := svc.RescheduleMeeting(ctx, ByID(b.ID), call10, now, 0, nil)
	if err != nil || !reflect.DeepEqual(moved.Answers, want) {
		t.Fatalf("moved %+v %v", moved.Answers, err)
	}
	day, err := svc.Day(ctx, "2027-03-12", now)
	if err != nil || len(day.Jobs) != 1 || len(day.Jobs[0].Answers) != 2 {
		t.Fatalf("day %+v %v", day, err)
	}
}
