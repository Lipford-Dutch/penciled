package admin

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// maxPrivateNote caps the owner's private note, in bytes.
const maxPrivateNote = 4000

// detailsForm is the "Edit customer details" form on an appointment.
type detailsForm struct {
	Form        url.Values
	ShowAddress bool // a visit: street, city and postal code
	NeedsPhone  bool // a visit or "We call you": the phone is required
	Questions   []newBookingQuestion
	CanEmail    bool // confirmed, still to come and mail is on
	Upcoming    bool // confirmed and still to come: the calendar event is updated
}

// detailsValues is b's customer details as form values.
func detailsValues(b booking.Booking) url.Values {
	v := url.Values{
		"name": {b.Name}, "email": {b.Email}, "phone": {b.Phone},
		"street": {b.Street}, "city": {b.City}, "postal_code": {b.PostalCode},
	}
	for _, a := range b.Answers {
		if a.Kind == config.QuestionCheckbox && a.Value != booking.AnswerYes {
			continue
		}
		v.Set("q_"+a.QuestionID, a.Value)
	}
	return v
}

// newDetailsForm builds the form for b, filled from posted values when the
// owner's last edit was refused, otherwise from b.
func newDetailsForm(r *http.Request, cfg *config.Config, et *config.EventType, b booking.Booking, upcoming bool) *detailsForm {
	if et == nil {
		return nil
	}
	form := detailsValues(b)
	if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/details") {
		form = r.PostForm
	}
	return &detailsForm{
		Form:        form,
		ShowAddress: et.NeedsAddress,
		NeedsPhone:  et.NeedsAddress || b.Meeting.Method == config.MethodWeCall,
		Questions:   newBookingQuestions(et, form),
		CanEmail:    upcoming && cfg.Mail != nil,
		Upcoming:    upcoming,
	}
}

// customerHref links to the customer's history: by email, or by phone
// when there is no email.
func customerHref(b booking.Booking) string {
	if b.Email != "" {
		return "/admin/customers?" + url.Values{"email": {b.Email}}.Encode()
	}
	if b.Phone != "" {
		return "/admin/customers?" + url.Values{"phone": {b.Phone}}.Encode()
	}
	return ""
}

func (h *Handler) handleBookingDetailsPost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	cur, err := h.svc.Get(r.Context(), booking.ByID(id))
	if err != nil {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	_, et, err := config.LoadType(h.svc.DataDir, cur.EventType)
	if err != nil {
		h.renderBookingDetail(w, r, id, http.StatusBadRequest, "This appointment's service no longer exists, so its details cannot be edited.")
		return
	}
	f := r.PostForm.Get
	res, err := h.svc.UpdateDetails(r.Context(), id, booking.Details{
		Name: f("name"), Email: f("email"), Phone: f("phone"),
		Street: f("street"), City: f("city"), PostalCode: f("postal_code"),
		Answers:       formAnswers(et, r.PostForm),
		EmailCustomer: f("email_customer") != "",
	}, h.now())
	if err != nil {
		if errors.Is(err, booking.ErrNotFound) || errors.Is(err, store.ErrNoBooking) {
			h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
			return
		}
		h.renderBookingDetail(w, r, id, http.StatusBadRequest, plainBookingError(et, err))
		return
	}
	flash := "details"
	switch {
	case !res.Changed:
		flash = "details_same"
	case res.OutsideArea != "":
		flash = "details_outside"
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=%s", id, flash), http.StatusSeeOther)
}

func (h *Handler) handleBookingPrivateNotePost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	note := cleanPrivateNote(r.PostFormValue("private_note"))
	if len(note) > maxPrivateNote {
		h.renderBookingDetail(w, r, id, http.StatusBadRequest, fmt.Sprintf("Private note: must be at most %d characters.", maxPrivateNote))
		return
	}
	if err := h.svc.Store.SetPrivateNote(r.Context(), id, note, h.now()); err != nil {
		if errors.Is(err, store.ErrNoBooking) {
			h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
			return
		}
		h.logf("admin: private note booking %d: %v", id, err)
		h.renderBookingDetail(w, r, id, http.StatusInternalServerError, "Could not save the note. Please try again.")
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=private_note#private-note", id), http.StatusSeeOther)
}

// cleanPrivateNote normalises line endings and trims the ends.
func cleanPrivateNote(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(strings.ReplaceAll(s, "\r", "\n"))
}

// detailsFlash is the message after an edit of details or the private
// note, and a warning when the new address is outside the service area.
func detailsFlash(flash string) (msg, warn string) {
	switch flash {
	case "details":
		return "Customer details saved.", ""
	case "details_same":
		return "Nothing changed.", ""
	case "details_outside":
		return "Customer details saved.", "The new address is outside your service area. The appointment is kept: check that you can still get there."
	case "private_note":
		return "Private note saved.", ""
	}
	return "", ""
}
