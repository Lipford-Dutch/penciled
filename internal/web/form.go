package web

import (
	"net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// errorLink is one line of the summary above a form that was sent back: what
// is wrong and the field to go to.
type errorLink struct {
	Href string // "" when the fault is not in one field
	Msg  string
}

// formFields are the booking form's fields in page order, with the id of
// each one's control.
var formFields = []struct{ name, id string }{
	{"postal_code", "visitor-postal"},
	{"start", "slots"},
	{"name", "visitor-name"},
	{"email", "visitor-email"},
	{"meeting", "meeting-choice"},
	{"phone", "visitor-phone"},
	{"street", "visitor-street"},
	{"city", "visitor-city"},
	{"note", "visitor-note"},
}

// errorLinks lists errs in the order the fields stand on the page. The
// intake questions stand just before the note.
func errorLinks(errs map[string]string, qs []config.Question) []errorLink {
	var out []errorLink
	known := map[string]bool{}
	for _, f := range formFields {
		if f.name == "note" {
			for _, q := range qs {
				name := "answers." + q.ID
				known[name] = true
				if msg := errs[name]; msg != "" {
					out = append(out, errorLink{Href: "#" + questionInput(q.ID), Msg: q.Label + ": " + msg})
				}
			}
		}
		known[f.name] = true
		if msg := errs[f.name]; msg != "" {
			out = append(out, errorLink{Href: "#" + f.id, Msg: msg})
		}
	}
	for name, msg := range errs {
		if !known[name] {
			out = append(out, errorLink{Msg: name + " " + msg})
		}
	}
	return out
}

const (
	maxStreetLen = 200
	maxCityLen   = 100
	maxPostalLen = 20
)

// validateBookingForm checks the booking form; a visit also needs its
// phone and address, and every intake question is checked. It returns the
// chosen start and a message per bad field.
func validateBookingForm(fv formValues, needsAddress bool, qs []config.Question) (time.Time, map[string]string) {
	errs := make(map[string]string)
	var startTime time.Time
	if fv.Start == "" {
		errs["start"] = "Pick a time before confirming."
	} else {
		t, err := time.Parse(time.RFC3339, fv.Start)
		if err != nil {
			errs["start"] = "Pick a valid time from the list."
		} else {
			startTime = t.UTC()
		}
	}
	if fv.Name == "" {
		errs["name"] = "Enter your name."
	} else if len(fv.Name) > maxNameLen {
		errs["name"] = "Name must be 200 characters or fewer."
	} else if hasControl(fv.Name) {
		errs["name"] = "Name must be a single line of text."
	}
	if fv.Email == "" {
		errs["email"] = "Enter your email address."
	} else if len(fv.Email) > maxEmailLen {
		errs["email"] = "Email address is too long."
	} else if a, err := mail.ParseAddress(fv.Email); err != nil || a.Address != fv.Email {
		errs["email"] = "Enter a plain email address like name@example.com."
	}
	if len(fv.Note) > maxNoteLen {
		errs["note"] = "Note must be 2000 characters or fewer."
	}
	if needsAddress {
		switch {
		case fv.Phone == "":
			errs["phone"] = "Enter a phone number we can reach you on."
		case !config.ValidPhone(fv.Phone):
			errs["phone"] = "Enter a phone number, like 555 123 4567."
		}
		line(errs, "street", fv.Street, maxStreetLen, "Enter the street address.")
		line(errs, "city", fv.City, maxCityLen, "Enter the city or town.")
		line(errs, "postal_code", fv.PostalCode, maxPostalLen, "Enter the postal code.")
	}
	errs = checkAnswers(qs, fv.Answers, errs)
	if len(errs) == 0 {
		return startTime, nil
	}
	return startTime, errs
}

// line checks a required one-line field.
func line(errs map[string]string, field, v string, max int, empty string) {
	switch {
	case v == "":
		errs[field] = empty
	case len(v) > max:
		errs[field] = "This is too long."
	case hasControl(v):
		errs[field] = "This must be a single line of text."
	}
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }
