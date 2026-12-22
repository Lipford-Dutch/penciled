package booking

import (
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Meeting is how a booking happens; see store.Meeting.
type Meeting = store.Meeting

// chooseMeeting picks the meeting method a booking asks for (method, by
// key) among those the service offers and copies what the customer is told
// onto it. With one method offered, method may be empty. "We call you"
// needs the customer's phone, which is returned cleaned. A service with no
// methods gives the zero Meeting.
func chooseMeeting(cfg *config.Config, et *config.EventType, method, phone string) (Meeting, string, error) {
	offered := et.MeetingsFor(cfg.Business)
	method = strings.TrimSpace(method)
	if len(offered) == 0 {
		if method != "" {
			return Meeting{}, phone, &ValidationError{Field: "meeting", Msg: "is not offered for this service"}
		}
		return Meeting{}, phone, nil
	}
	var m *config.Meeting
	switch {
	case method == "" && len(offered) == 1:
		m = &offered[0]
	case method == "":
		return Meeting{}, phone, &ValidationError{Field: "meeting", Msg: "choose how you would like to meet"}
	default:
		for i := range offered {
			if offered[i].Method == method {
				m = &offered[i]
			}
		}
		if m == nil {
			return Meeting{}, phone, &ValidationError{Field: "meeting", Msg: "is not offered for this service"}
		}
	}
	if m.Method == config.MethodWeCall {
		phone = strings.TrimSpace(phone)
		switch {
		case phone == "":
			return Meeting{}, phone, &ValidationError{Field: "phone", Msg: "must not be empty"}
		case !config.ValidPhone(phone):
			return Meeting{}, phone, &ValidationError{Field: "phone", Msg: "must be a phone number like 555 123 4567"}
		}
	}
	return snapshot(*m), phone, nil
}

// snapshot copies what the customer is told about m onto a booking.
func snapshot(m config.Meeting) Meeting {
	out := Meeting{Method: m.Method}
	switch m.Method {
	case config.MethodOffice:
		out.Address = m.Address
	case config.MethodYouCall:
		out.Phone = m.Phone
	case config.MethodVideo:
		out.URL, out.Note = m.URL, m.Instructions
	case config.MethodGoogleMeet:
		out.Note = m.Instructions
	case config.MethodWeCall:
		out.Note = m.Instructions
	case config.MethodOther:
		out.Note = m.Text
	}
	return out
}

// withMeeting sets b's meeting from req. A visit's phone is already set by
// withAddress; "we call you" sets it here. Other methods keep no phone.
func withMeeting(b Booking, req Request, cfg *config.Config, et *config.EventType) (Booking, error) {
	m, phone, err := chooseMeeting(cfg, et, req.Meeting, req.Phone)
	if err != nil {
		return b, err
	}
	b.Meeting = m
	if m.Method == config.MethodWeCall {
		b.Phone = phone
	}
	return b, nil
}

// MeetingChoice is a change of meeting method on a booking: the method key
// and, for "We call you", the customer's phone.
type MeetingChoice struct {
	Method string
	Phone  string
}
