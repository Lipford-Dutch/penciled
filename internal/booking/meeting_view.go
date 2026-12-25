package booking

import (
	"net/url"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// MeetingView is what pages and emails show about a booking's meeting.
// Every field is plain text or a checked link: URL is https:// only and
// PhoneURI is a tel: link of digits, set only for the side that dials.
type MeetingView struct {
	Method   string
	Label    string // "Video call"
	Line     string // one sentence for the customer
	Address  string // office address
	MapURL   string // a map search for Address
	Phone    string // the number to dial, as typed
	PhoneURI string // tel: link for Phone; "" for the side that is called
	URL      string // video join link
	Note     string // the owner's instructions
}

// Shown reports whether the meeting gets its own block. A visit has the
// address and arrival window already, and an older booking has nothing.
func (v MeetingView) Shown() bool { return v.Method != "" && v.Method != config.MethodAddress }

// Side is who a meeting is shown to.
type Side int

const (
	SideCustomer Side = iota
	SideOwner
)

// ViewMeeting is ViewMeetingFor the customer.
func ViewMeeting(b Booking, businessName string) MeetingView {
	return ViewMeetingFor(b, businessName, SideCustomer)
}

// ViewMeetingFor describes b's meeting for side; businessName names who
// calls for "We call you". Line is always worded for the customer; the
// owner's wording is OwnerLines.
func ViewMeetingFor(b Booking, businessName string, side Side) MeetingView {
	m := b.Meeting
	v := MeetingView{Method: m.Method, Label: config.MethodLabel(m.Method), Note: m.Note}
	if businessName == "" {
		businessName = "We"
	}
	switch m.Method {
	case config.MethodOffice:
		v.Address = m.Address
		v.Line = "Meet us at " + m.Address + "."
		v.MapURL = "https://www.openstreetmap.org/search?query=" + url.QueryEscape(m.Address)
	case config.MethodWeCall:
		v.Phone = b.Phone
		if side == SideOwner {
			v.PhoneURI = config.PhoneURI(b.Phone)
		}
		v.Line = businessName + " will call you at " + b.Phone + " at the appointment time."
	case config.MethodYouCall:
		v.Phone = m.Phone
		if side == SideCustomer {
			v.PhoneURI = config.PhoneURI(m.Phone)
		}
		v.Line = "Call " + m.Phone + " at the appointment time."
	case config.MethodVideo:
		if config.ValidVideoURL(m.URL) {
			v.URL = m.URL
		}
		v.Line = "Join the video call with the link below."
	case config.MethodGoogleMeet:
		if config.ValidVideoURL(m.URL) {
			v.URL = m.URL
			v.Line = "Join the Google Meet call with the link below."
		} else {
			v.Line = "Your Google Meet link is on its way by email."
		}
	case config.MethodOther:
		v.Line, v.Note = m.Note, ""
	}
	return v
}

// Location is the one-line place for a calendar event: the office or
// customer's address, the join link, or a phone number to dial.
func (v MeetingView) Location() string {
	switch v.Method {
	case config.MethodOffice:
		return v.Address
	case config.MethodVideo, config.MethodGoogleMeet:
		return v.URL
	case config.MethodWeCall, config.MethodYouCall:
		return v.Label + ": " + v.Phone
	case config.MethodOther:
		return v.Line
	}
	return ""
}

// Text is the meeting as plain-text lines for an email or a calendar
// event's description, or "" when it gets no block.
func (v MeetingView) Text() string {
	if !v.Shown() {
		return ""
	}
	s := "How you meet: " + v.Label + "\n" + v.Line + "\n"
	if v.MapURL != "" {
		s += "Map: " + v.MapURL + "\n"
	}
	if v.URL != "" {
		s += "Join: " + v.URL + "\n"
	}
	if v.Note != "" {
		s += v.Note + "\n"
	}
	return s
}

// OwnerLines is the meeting for the owner: the method and what to do, one
// line each ("Call the customer: 555 123 4567"), or nil when there is none.
func (v MeetingView) OwnerLines() []string {
	if !v.Shown() {
		return nil
	}
	lines := []string{"How you meet: " + v.Label}
	switch v.Method {
	case config.MethodOffice:
		lines = append(lines, "Office: "+v.Address)
	case config.MethodWeCall:
		lines = append(lines, "Call the customer: "+v.Phone)
	case config.MethodYouCall:
		lines = append(lines, "The customer calls: "+v.Phone)
	case config.MethodVideo:
		lines = append(lines, "Join: "+v.URL)
	case config.MethodGoogleMeet:
		if v.URL != "" {
			lines = append(lines, "Join: "+v.URL)
		} else {
			lines = append(lines, "Google Meet link pending")
		}
	case config.MethodOther:
		lines = append(lines, v.Line)
	}
	if v.Note != "" {
		lines = append(lines, v.Note)
	}
	return lines
}

// EventLocation is the place for b's calendar event: the visit address, or
// the meeting's location.
func EventLocation(b Booking) string {
	if addr := b.Address(); addr != "" {
		return addr
	}
	return ViewMeeting(b, "").Location()
}
