package web

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// questionView is one intake question as the booking form shows it.
type questionView struct {
	ID       string
	Name     string // the form field: q_<id>
	InputID  string // the control's id: visitor-q-<id>
	Label    string
	Kind     string
	Required bool
	Options  []string
	Value    string // what was typed or picked
	Checked  bool   // a ticked checkbox
	Error    string
}

func questionField(id string) string { return "q_" + id }
func questionInput(id string) string { return "visitor-q-" + id }

// readAnswers reads the answers to qs from a submitted form. A checkbox
// that was not ticked is not sent by the browser, so it reads as "no".
func readAnswers(r *http.Request, qs []config.Question) map[string]string {
	if len(qs) == 0 {
		return nil
	}
	out := make(map[string]string, len(qs))
	for _, q := range qs {
		v := strings.TrimSpace(r.FormValue(questionField(q.ID)))
		if q.Kind == config.QuestionCheckbox {
			if v != "" {
				v = booking.AnswerYes
			} else {
				v = booking.AnswerNo
			}
		}
		out[q.ID] = v
	}
	return out
}

// checkAnswers adds a visitor-facing message per bad answer to errs, under
// the field name booking uses ("answers.<id>").
func checkAnswers(qs []config.Question, answers map[string]string, errs map[string]string) map[string]string {
	_, bad := booking.CheckAnswers(qs, answers)
	if len(bad) == 0 {
		return errs
	}
	if errs == nil {
		errs = map[string]string{}
	}
	kinds := map[string]string{}
	for _, q := range qs {
		kinds[q.ID] = q.Kind
	}
	for _, e := range bad {
		errs[e.Field()] = answerMessage(e, kinds[e.QuestionID])
	}
	return errs
}

func answerMessage(e booking.AnswerError, kind string) string {
	switch e.Code {
	case booking.AnswerRequired:
		if kind == config.QuestionCheckbox {
			return "Tick this box to continue."
		}
		if kind == config.QuestionChoice {
			return "Pick one of the options."
		}
		return "Answer this question."
	case booking.AnswerTooLong:
		return fmt.Sprintf("This answer must be %d characters or fewer.", booking.MaxAnswer)
	case booking.AnswerOneLine:
		return "This answer must be a single line of text."
	case booking.AnswerNotOption:
		return "Pick one of the options."
	}
	return "Check this answer."
}

// questionViews pairs each question with what was sent and any error.
func questionViews(qs []config.Question, answers map[string]string, errs map[string]string) []questionView {
	out := make([]questionView, len(qs))
	for i, q := range qs {
		v := answers[q.ID]
		out[i] = questionView{
			ID:       q.ID,
			Name:     questionField(q.ID),
			InputID:  questionInput(q.ID),
			Label:    q.Label,
			Kind:     q.Kind,
			Required: q.Required,
			Options:  q.Options,
			Value:    v,
			Checked:  q.Kind == config.QuestionCheckbox && v == booking.AnswerYes,
			Error:    errs["answers."+q.ID],
		}
		if q.Kind == config.QuestionCheckbox {
			out[i].Value = ""
		}
	}
	return out
}
