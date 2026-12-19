package booking

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Answer is a customer's answer to one intake question.
type Answer = store.Answer

// MaxAnswer is the longest answer to a text question, in characters.
const MaxAnswer = 500

// Checkbox answers as stored.
const (
	AnswerYes = "yes"
	AnswerNo  = "no"
)

// What is wrong with one answer (AnswerError.Code).
const (
	AnswerRequired  = "required"   // a required question was not answered (or its box not ticked)
	AnswerTooLong   = "too_long"   // a text answer is longer than MaxAnswer
	AnswerOneLine   = "one_line"   // a text answer has a line break or control character
	AnswerNotOption = "not_option" // a choice answer is not one of the options
	AnswerNotYesNo  = "not_yes_no" // a checkbox answer is not yes or no
	AnswerUnknown   = "unknown"    // no question has this id
)

// AnswerError is one bad answer. QuestionID is the question's id.
type AnswerError struct {
	QuestionID string
	Code       string
	Msg        string
}

// Field is the name a bad answer is reported under: "answers.<id>", or
// "answers" for an id no question could have.
func (e AnswerError) Field() string {
	if e.QuestionID == "" {
		return "answers"
	}
	return "answers." + e.QuestionID
}

// CheckAnswers checks in (question id to raw answer) against qs and returns
// the answers to store, in question order, and every fault found, in
// question order with unknown ids last. An optional question left empty is
// not stored; a checkbox is always stored as "yes" or "no".
func CheckAnswers(qs []config.Question, in map[string]string) ([]Answer, []AnswerError) {
	var out []Answer
	var errs []AnswerError
	known := make(map[string]bool, len(qs))
	for _, q := range qs {
		known[q.ID] = true
		raw := strings.TrimSpace(in[q.ID])
		fail := func(code, msg string) { errs = append(errs, AnswerError{QuestionID: q.ID, Code: code, Msg: msg}) }
		switch q.Kind {
		case config.QuestionCheckbox:
			v, ok := yesNo(raw)
			switch {
			case !ok:
				fail(AnswerNotYesNo, "must be yes or no")
				continue
			case q.Required && v != AnswerYes:
				fail(AnswerRequired, "must be ticked")
				continue
			}
			out = append(out, Answer{QuestionID: q.ID, Label: q.Label, Kind: q.Kind, Value: v})
			continue
		case config.QuestionChoice:
			if raw != "" && !contains(q.Options, raw) {
				fail(AnswerNotOption, "must be one of the options")
				continue
			}
		default:
			switch {
			case utf8.RuneCountInString(raw) > MaxAnswer:
				fail(AnswerTooLong, fmt.Sprintf("must be at most %d characters", MaxAnswer))
				continue
			case strings.IndexFunc(raw, unicode.IsControl) >= 0:
				fail(AnswerOneLine, "must be a single line of text")
				continue
			}
		}
		if raw == "" {
			if q.Required {
				fail(AnswerRequired, "is required")
			}
			continue
		}
		out = append(out, Answer{QuestionID: q.ID, Label: q.Label, Kind: q.Kind, Value: raw})
	}
	var unknown []string
	for id := range in {
		if !known[id] {
			unknown = append(unknown, id)
		}
	}
	sort.Strings(unknown)
	for _, id := range unknown {
		e := AnswerError{QuestionID: id, Code: AnswerUnknown, Msg: "is not a question on this event type"}
		if !config.ValidQuestionID(id) {
			e.QuestionID, e.Msg = "", "names a question this event type does not have"
		}
		errs = append(errs, e)
	}
	return out, errs
}

// yesNo reads a checkbox answer; an empty one is "no".
func yesNo(s string) (string, bool) {
	switch strings.ToLower(s) {
	case "", "no", "false", "off", "0":
		return AnswerNo, true
	case "yes", "true", "on", "1":
		return AnswerYes, true
	}
	return "", false
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
