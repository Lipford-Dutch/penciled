package web

import (
	"net/mail"
	"strings"
	"time"
	"unicode"
)

const (
	maxStreetLen = 200
	maxCityLen   = 100
	maxPostalLen = 20
)

// validateBookingForm checks the booking form; a visit also needs its
// address. It returns the chosen start and a message per bad field.
func validateBookingForm(fv formValues, needsAddress bool) (time.Time, map[string]string) {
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
		line(errs, "street", fv.Street, maxStreetLen, "Enter the street address.")
		line(errs, "city", fv.City, maxCityLen, "Enter the city or town.")
		line(errs, "postal_code", fv.PostalCode, maxPostalLen, "Enter the postal code.")
	}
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
