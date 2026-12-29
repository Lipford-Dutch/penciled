package admin

import (
	"errors"
	"regexp"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// errorItem is one entry in the top error summary banner, optionally linked to
// the invalid form field.
type errorItem struct {
	Href string
	Text string
}

var (
	calIndexedRe = regexp.MustCompile(`^calendar\.(ics|caldav)\[\d+\]\.([a-z_]+)$`)
	qIndexedRe   = regexp.MustCompile(`^question\[(\d+)\]\.([a-z_]+)$`)
)

// fieldIDForKey maps a config.FieldError.Key to the HTML id of its form input,
// or "" if there is no single input for that key.
func fieldIDForKey(key string) string {
	key = strings.TrimPrefix(key, "service_area.")
	if m := qIndexedRe.FindStringSubmatch(key); m != nil {
		return "q_" + m[2] + "_" + m[1]
	}
	if m := calIndexedRe.FindStringSubmatch(key); m != nil {
		field := m[2]
		if strings.HasPrefix(field, "password") {
			field = "password"
		}
		return m[1] + "_" + field
	}
	if strings.HasPrefix(key, "calendar.google.") {
		field := strings.TrimPrefix(key, "calendar.google.")
		if strings.HasPrefix(field, "client_secret") {
			return "client_secret"
		}
		if field == "write" {
			return "google_write"
		}
		return field
	}
	if table, _, dotted := strings.Cut(key, "."); dotted && (table == "override" || strings.HasPrefix(table, "override[") || strings.HasPrefix(table, "crews[")) {
		return ""
	}
	return formFieldID(key)
}

// Plain messages use the original field names. Structured errors above also
// know the IDs for indexed questions and calendar settings.
func formFieldID(key string) string {
	if row := rowKeyRe.FindStringSubmatch(key); row != nil {
		prefix := map[string]string{"windows": "win_", "zones": "zone_", "travel": "travel_"}[row[1]]
		field := strings.TrimPrefix(row[3], "postal_")
		return prefix + field + "_" + row[2]
	}
	table, field, dotted := strings.Cut(key, ".")
	switch {
	case !dotted:
		return key
	case table == "hours":
		return "hours_" + field
	case table == "business" && (field == "name" || field == "phone" || field == "email"):
		return "business_" + field
	case table == "mail" && strings.HasPrefix(field, "password"):
		return "password"
	case table == "embed":
		return "allowed_origins"
	}
	return field
}

// addFieldError attaches a plain-language error to sh and to a specific field
// id so it renders both in the top summary and next to the input.
func addFieldError(sh *shellData, fieldID, label, msg string) {
	if sh.FieldErrors == nil {
		sh.FieldErrors = map[string]string{}
	}
	text := msg
	if label != "" {
		text = label + ": " + msg
	}
	var href string
	if fieldID != "" {
		if _, exists := sh.FieldErrors[fieldID]; !exists {
			sh.FieldErrors[fieldID] = msg
		}
		href = "#" + fieldID
	}
	sh.ErrorItems = append(sh.ErrorItems, errorItem{Href: href, Text: text})
	if sh.Error == "" {
		sh.Error = text
	}
}

// setConfigError logs the raw validation error and maps any config.FieldError
// values into plain-language summary items and inline field errors.
func (h *Handler) setConfigError(sh *shellData, err error) {
	if err == nil {
		return
	}
	h.logf("admin: config validation error: %v", err)
	var errs config.Errors
	if errors.As(err, &errs) && len(errs) > 0 {
		for _, fe := range errs {
			id := fieldIDForKey(fe.Key)
			lbl := config.FieldLabel(fe.Key)
			addFieldError(sh, id, lbl, fe.Msg)
		}
		return
	}
	var fe config.FieldError
	if errors.As(err, &fe) {
		addFieldError(sh, fieldIDForKey(fe.Key), config.FieldLabel(fe.Key), fe.Msg)
		return
	}
	sh.Error = "Could not save settings. Check the server log for details and try again."
}

// fieldErr returns the inline error message for fieldID, or "".
func fieldErr(errs map[string]string, fieldID string) string {
	return errs[fieldID]
}

// plainBookingError turns a booking service error into a plain sentence for
// the owner UI, never exposing raw Go or field-key prefixes.
func plainBookingError(et *config.EventType, err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, booking.ErrSlotTaken):
		return "That time is no longer available. Choose another time."
	case errors.Is(err, booking.ErrNotFound):
		return "That appointment could not be found."
	case errors.Is(err, booking.ErrAlreadyCancelled):
		return "This appointment has already been cancelled."
	case errors.Is(err, booking.ErrUnavailable):
		return "Booking is paused while a calendar has not synced yet."
	case errors.Is(err, booking.ErrBookingEnded):
		return "This appointment has already ended and can no longer be changed."
	case errors.Is(err, booking.ErrTooManyBookings):
		return "This customer already has the maximum number of upcoming appointments."
	case errors.Is(err, booking.ErrTooManyReschedules):
		return "This appointment has reached the maximum number of reschedules."
	case errors.Is(err, booking.ErrOutsideArea):
		return "That postal code is outside your service area."
	case errors.Is(err, booking.ErrCutoffPassed):
		return "It is too close to the start time to change this appointment online."
	case errors.Is(err, booking.ErrStatusNotVisit),
		errors.Is(err, booking.ErrOnTheWayNotToday),
		errors.Is(err, booking.ErrDoneTooEarly),
		errors.Is(err, booking.ErrUndoTooLate):
		return capitalizeSentence(err.Error())
	}
	var ve *booking.ValidationError
	if errors.As(err, &ve) {
		if ve.Field == "booking" && ve.Msg == "is cancelled" {
			return "This appointment has already been cancelled."
		}
		if strings.HasPrefix(ve.Field, "answers.") {
			return questionLabel(et, strings.TrimPrefix(ve.Field, "answers.")) + ": " + ve.Msg
		}
		if lbl := bookingFieldLabel(ve.Field); lbl != "" {
			return lbl + ": " + ve.Msg
		}
		return capitalizeSentence(ve.Msg)
	}
	return "Could not complete that action. Please try again."
}

func bookingFieldLabel(field string) string {
	switch field {
	case "name":
		return "Customer name"
	case "email":
		return "Customer email"
	case "phone":
		return "Phone number"
	case "street":
		return "Street address"
	case "city":
		return "City or town"
	case "postal_code":
		return "Postal code"
	case "meeting":
		return "How you meet"
	case "note":
		return "Note"
	case "start":
		return "Start time"
	case "end":
		return "End time"
	case "crew_slug", "crew":
		return "Crew"
	case "date":
		return "Date"
	case "time_zone":
		return "Time zone"
	}
	return ""
}

func capitalizeSentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}
