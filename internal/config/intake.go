package config

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Intake question kinds.
const (
	QuestionText     = "text"     // one line of free text
	QuestionChoice   = "choice"   // one of a fixed list of options
	QuestionCheckbox = "checkbox" // yes or no
)

// Bounds on reminders and intake questions on one event type.
const (
	MaxReminders      = 3
	MinReminderLead   = 15 * time.Minute
	MaxReminderLead   = 7 * 24 * time.Hour
	MaxQuestions      = 5
	MaxQuestionID     = 32
	MaxQuestionLabel  = 200
	MaxQuestionOption = 100
	MinChoiceOptions  = 2
	MaxChoiceOptions  = 10
)

// Question is one custom intake question asked on the booking form. There
// is no branching: every question is always asked.
type Question struct {
	ID       string   // stable key the answer is stored under: [a-z0-9][a-z0-9_-]*
	Label    string   // the question as visitors see it
	Kind     string   // QuestionText, QuestionChoice or QuestionCheckbox
	Required bool     // text and choice: must be answered; checkbox: must be ticked
	Options  []string // choice only, in the order shown
}

type rawQuestion struct {
	ID       string   `toml:"id"`
	Label    string   `toml:"label"`
	Kind     string   `toml:"kind"`
	Required bool     `toml:"required"`
	Options  []string `toml:"options"`
}

// ValidQuestionID reports whether s can be a question id.
func ValidQuestionID(s string) bool {
	if s == "" || len(s) > MaxQuestionID {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if i == 0 && !isAlnum {
			return false
		}
		if !isAlnum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// QuestionID derives a question id from a label, unique among taken.
func QuestionID(label string, taken map[string]bool) string {
	base := Slugify(label)
	if len(base) > MaxQuestionID-3 {
		base = strings.Trim(base[:MaxQuestionID-3], "-")
	}
	if base == "" {
		base = "question"
	}
	candidate := base
	for n := 2; taken[candidate]; n++ {
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
	return candidate
}

func parseQuestions(rel string, raw []rawQuestion) ([]Question, []FieldError) {
	var errs []FieldError
	if len(raw) > MaxQuestions {
		return nil, []FieldError{{File: rel, Key: "question", Msg: fmt.Sprintf("at most %d questions", MaxQuestions)}}
	}
	out := make([]Question, 0, len(raw))
	seen := map[string]bool{}
	for i, rq := range raw {
		key := fmt.Sprintf("question[%d]", i)
		q := Question{
			ID:       strings.TrimSpace(rq.ID),
			Label:    strings.TrimSpace(rq.Label),
			Kind:     strings.TrimSpace(rq.Kind),
			Required: rq.Required,
		}
		switch {
		case !ValidQuestionID(q.ID):
			errs = append(errs, FieldError{File: rel, Key: key + ".id", Msg: fmt.Sprintf("must match [a-z0-9][a-z0-9_-]* and be at most %d characters", MaxQuestionID)})
		case seen[q.ID]:
			errs = append(errs, FieldError{File: rel, Key: key + ".id", Msg: fmt.Sprintf("%q is used by another question", q.ID)})
		}
		seen[q.ID] = true
		switch {
		case q.Label == "":
			errs = append(errs, FieldError{File: rel, Key: key + ".label", Msg: "must not be empty"})
		case utf8.RuneCountInString(q.Label) > MaxQuestionLabel:
			errs = append(errs, FieldError{File: rel, Key: key + ".label", Msg: fmt.Sprintf("must be at most %d characters", MaxQuestionLabel)})
		case hasControl(q.Label):
			errs = append(errs, FieldError{File: rel, Key: key + ".label", Msg: "must be a single line of text"})
		}
		switch q.Kind {
		case QuestionText, QuestionCheckbox:
			if len(rq.Options) > 0 {
				errs = append(errs, FieldError{File: rel, Key: key + ".options", Msg: `only allowed with kind = "choice"`})
			}
		case QuestionChoice:
			opts, msg := parseOptions(rq.Options)
			if msg != "" {
				errs = append(errs, FieldError{File: rel, Key: key + ".options", Msg: msg})
			}
			q.Options = opts
		default:
			errs = append(errs, FieldError{File: rel, Key: key + ".kind", Msg: `must be "text", "choice" or "checkbox"`})
		}
		out = append(out, q)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

func parseOptions(raw []string) ([]string, string) {
	if len(raw) < MinChoiceOptions || len(raw) > MaxChoiceOptions {
		return nil, fmt.Sprintf("must list %d to %d options", MinChoiceOptions, MaxChoiceOptions)
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, o := range raw {
		o = strings.TrimSpace(o)
		switch {
		case o == "":
			return nil, "an option must not be empty"
		case utf8.RuneCountInString(o) > MaxQuestionOption:
			return nil, fmt.Sprintf("an option must be at most %d characters", MaxQuestionOption)
		case hasControl(o):
			return nil, "an option must be a single line of text"
		case seen[o]:
			return nil, fmt.Sprintf("option %q is listed twice", o)
		}
		seen[o] = true
		out = append(out, o)
	}
	return out, ""
}

// parseReminders reads reminder lead times such as "24h" or "2h", returned
// longest first.
func parseReminders(rel string, raw []string) ([]time.Duration, []FieldError) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > MaxReminders {
		return nil, []FieldError{{File: rel, Key: "reminders", Msg: fmt.Sprintf("at most %d reminders", MaxReminders)}}
	}
	out := make([]time.Duration, 0, len(raw))
	seen := map[time.Duration]bool{}
	for _, s := range raw {
		d, msg := parseDurationMinutes(strings.TrimSpace(s), true)
		if msg != "" {
			return nil, []FieldError{{File: rel, Key: "reminders", Msg: msg}}
		}
		if d < MinReminderLead || d > MaxReminderLead {
			return nil, []FieldError{{File: rel, Key: "reminders", Msg: fmt.Sprintf("%q must be between %s and %s before the booking", s, formatDuration(MinReminderLead), formatDuration(MaxReminderLead))}}
		}
		if seen[d] {
			return nil, []FieldError{{File: rel, Key: "reminders", Msg: fmt.Sprintf("%q is listed twice", s)}}
		}
		seen[d] = true
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] > out[j] })
	return out, nil
}

// ParseReminders reads a list of reminder lead times as the event-type file
// would, for the admin form.
func ParseReminders(raw []string) ([]time.Duration, string) {
	out, errs := parseReminders("", raw)
	if len(errs) > 0 {
		return nil, errs[0].Msg
	}
	return out, ""
}

// FormatReminders renders lead times as they are written in the file.
func FormatReminders(ds []time.Duration) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = formatDuration(d)
	}
	return out
}
