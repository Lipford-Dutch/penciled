package admin

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// meetingCell is an appointment's meeting in the owner's lists: the method,
// one detail and, where there is one, a Call, Join or Map button.
type meetingCell struct {
	Label  string
	Detail string
	Href   template.URL // tel: digits, a checked https:// join link, or a maps link
	Action string       // "Call", "Join" or "Map"; "" without a button
}

// meetingCellFor describes b's meeting, or returns nil for a visit or a
// booking with no method.
func meetingCellFor(r *http.Request, b booking.Booking) *meetingCell {
	v := booking.ViewMeeting(b, "")
	if !v.Shown() {
		return nil
	}
	c := &meetingCell{Label: v.Label}
	switch v.Method {
	case config.MethodOffice:
		c.Detail, c.Href, c.Action = v.Address, mapsLink(r, v.Address), "Map"
	case config.MethodWeCall:
		c.Detail, c.Href, c.Action = v.Phone, telLink(v.Phone), "Call"
	case config.MethodYouCall:
		c.Detail = "The customer calls " + v.Phone
	case config.MethodVideo:
		if v.URL != "" {
			c.Href, c.Action = template.URL(v.URL), "Join" // checked https:// by ValidVideoURL
		}
	case config.MethodGoogleMeet:
		if v.URL != "" {
			c.Href, c.Action = template.URL(v.URL), "Join" // checked https:// by ValidVideoURL
		} else {
			c.Detail = "Link pending"
		}
	case config.MethodOther:
		c.Detail = v.Line
	}
	if c.Href == "" {
		c.Action = ""
	}
	return c
}

// meetingChange is the owner's "Change how you meet" form on an appointment.
type meetingChange struct {
	Options  []meetingChangeOption
	AskPhone bool // "We call you" is offered: the customer's number
}

type meetingChangeOption struct {
	Value    string
	Label    string
	Selected bool
}

// meetingChangeFor offers the service's methods when it has more than one.
func meetingChangeFor(cfg *config.Config, et *config.EventType, b booking.Booking) *meetingChange {
	if et == nil {
		return nil
	}
	offered := et.MeetingsFor(cfg.Business)
	if len(offered) < 2 {
		return nil
	}
	mc := &meetingChange{}
	for _, m := range offered {
		mc.Options = append(mc.Options, meetingChangeOption{Value: m.Method, Label: config.MethodLabel(m.Method), Selected: m.Method == b.Meeting.Method})
		if m.Method == config.MethodWeCall {
			mc.AskPhone = true
		}
	}
	return mc
}

// handleBookingMeetingPost changes how a confirmed appointment happens. The
// customer is emailed the change.
func (h *Handler) handleBookingMeetingPost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	choice := booking.MeetingChoice{
		Method: strings.TrimSpace(r.PostFormValue("meeting")),
		Phone:  strings.TrimSpace(r.PostFormValue("phone")),
	}
	_, err = h.svc.ChangeMeeting(r.Context(), booking.ByID(id), choice, h.now())
	if err != nil {
		var ve *booking.ValidationError
		switch {
		case errors.Is(err, booking.ErrNotFound), errors.Is(err, store.ErrNoBooking):
			h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		case errors.As(err, &ve) && ve.Field == "phone":
			h.renderBookingDetail(w, r, id, http.StatusBadRequest, "Enter the customer's phone number, like 555 123 4567, to call them.")
		case errors.As(err, &ve) && ve.Field == "meeting":
			h.renderBookingDetail(w, r, id, http.StatusBadRequest, "Choose one of the ways this service offers.")
		default:
			h.logf("admin: change meeting booking %d: %v", id, err)
			h.renderBookingDetail(w, r, id, http.StatusBadRequest, plainBookingError(nil, err))
		}
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=meeting", id), http.StatusSeeOther)
}

// handleBookingMeetingLinkPost saves a manual Google Meet link on a confirmed
// appointment. The link must pass config.ValidVideoURL.
func (h *Handler) handleBookingMeetingLinkPost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	rawURL := strings.TrimSpace(r.PostFormValue("meeting_url"))
	_, err = h.svc.SetMeetingURL(r.Context(), booking.ByID(id), rawURL, h.now())
	if err != nil {
		var ve *booking.ValidationError
		switch {
		case errors.Is(err, booking.ErrNotFound), errors.Is(err, store.ErrNoBooking):
			h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		case errors.As(err, &ve) && ve.Field == "meeting_url":
			h.renderBookingDetail(w, r, id, http.StatusBadRequest, "Enter a link starting with https://.")
		default:
			h.logf("admin: set meeting link booking %d: %v", id, err)
			h.renderBookingDetail(w, r, id, http.StatusBadRequest, plainBookingError(nil, err))
		}
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=meeting_link", id), http.StatusSeeOther)
}

// newBookingMeetings is the meeting choice on the owner's new appointment
// form: the options when the service offers several, and whether "We call
// you" needs the customer's phone.
func newBookingMeetings(cfg *config.Config, et *config.EventType, selected string) ([]meetingChangeOption, bool) {
	offered := et.MeetingsFor(cfg.Business)
	var opts []meetingChangeOption
	askPhone := false
	for _, m := range offered {
		if m.Method == config.MethodWeCall {
			askPhone = true
		}
		if len(offered) > 1 {
			opts = append(opts, meetingChangeOption{Value: m.Method, Label: config.MethodLabel(m.Method), Selected: m.Method == selected})
		}
	}
	return opts, askPhone
}

// meetingLabel names how b happens ("Video call"), or "" for a visit or a
// booking with no method.
func meetingLabel(b booking.Booking) string {
	if v := booking.ViewMeeting(b, ""); v.Shown() {
		return v.Label
	}
	return ""
}

// meetingDetails is the one detail of b's meeting for an export: the join
// link, the number to dial, the office address or the owner's text.
func meetingDetails(b booking.Booking) string {
	v := booking.ViewMeeting(b, "")
	switch v.Method {
	case config.MethodVideo, config.MethodGoogleMeet:
		return v.URL
	case config.MethodWeCall, config.MethodYouCall:
		return v.Phone
	case config.MethodOffice:
		return v.Address
	case config.MethodOther:
		return v.Line
	}
	return ""
}
