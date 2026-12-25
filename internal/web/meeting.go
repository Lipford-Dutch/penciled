package web

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// meetingOption is one "How would you like to meet?" choice. Only the
// method's name is shown before booking: links and numbers come after.
type meetingOption struct {
	Value   string
	Label   string
	Checked bool
}

// meetingForm is the meeting part of a booking or reschedule form.
type meetingForm struct {
	Options  []meetingOption // shown as a choice only when there are several
	AskPhone bool            // "We call you" is offered: ask for the phone
	PhoneFor bool            // the phone is only for "We call you" (one of several)
}

// newMeetingForm builds the form part for the service's offered methods,
// with selected checked.
func newMeetingForm(offered []config.Meeting, selected string) meetingForm {
	var f meetingForm
	for _, m := range offered {
		if m.Method == config.MethodWeCall {
			f.AskPhone = true
		}
		if len(offered) > 1 {
			f.Options = append(f.Options, meetingOption{Value: m.Method, Label: config.MethodLabel(m.Method), Checked: m.Method == selected})
		}
	}
	f.PhoneFor = f.AskPhone && len(offered) > 1
	return f
}

// offersWeCall reports whether the customer may pick "We call you".
func offersWeCall(offered []config.Meeting) bool {
	for _, m := range offered {
		if m.Method == config.MethodWeCall {
			return true
		}
	}
	return false
}

// checkMeetingForm adds the meeting faults of a booking form to errs: no
// choice among several, or no phone for "We call you".
func checkMeetingForm(offered []config.Meeting, fv formValues, errs map[string]string) {
	method := fv.Meeting
	if len(offered) == 1 {
		method = offered[0].Method
	}
	if len(offered) > 1 && method == "" {
		errs["meeting"] = "Choose how you would like to meet."
		return
	}
	if method != config.MethodWeCall {
		return
	}
	switch {
	case fv.Phone == "":
		errs["phone"] = "Enter the phone number we should call."
	case !config.ValidPhone(fv.Phone):
		errs["phone"] = "Enter a phone number, like 555 123 4567."
	}
}

// meetingBlock is the "How you meet" block on the confirmation page.
type meetingBlock struct {
	booking.MeetingView
	PhoneHref template.URL // tel: digits only, from config.PhoneURI
}

// newMeetingBlock describes b's meeting for its confirmation page, or nil.
func newMeetingBlock(b booking.Booking, businessName string) *meetingBlock {
	v := booking.ViewMeetingFor(b, businessName, booking.SideCustomer)
	if !v.Shown() {
		return nil
	}
	return &meetingBlock{MeetingView: v, PhoneHref: template.URL(v.PhoneURI)}
}

// rescheduleMeetingFields is the meeting choice on the reschedule form: the
// booking's own method and phone, or what the customer just sent.
func rescheduleMeetingFields(r *http.Request, b booking.Booking, offered []config.Meeting) meetingFieldsData {
	fv := formValues{Meeting: b.Meeting.Method, Phone: b.Phone}
	if r.Method == http.MethodPost {
		if v, ok := r.PostForm["meeting"]; ok {
			fv.Meeting, fv.Phone = strings.TrimSpace(v[0]), strings.TrimSpace(r.PostForm.Get("phone"))
		}
	}
	if len(offered) < 2 {
		return meetingFieldsData{Form: fv}
	}
	return meetingFieldsData{Meeting: newMeetingForm(offered, fv.Meeting), Form: fv, FieldErrors: map[string]string{}}
}

// rescheduleChoice reads a meeting change from the reschedule form, or
// returns nil when the form had no meeting choice.
func rescheduleChoice(r *http.Request) *booking.MeetingChoice {
	v, ok := r.PostForm["meeting"]
	if !ok {
		return nil
	}
	return &booking.MeetingChoice{Method: strings.TrimSpace(v[0]), Phone: strings.TrimSpace(r.PostForm.Get("phone"))}
}
