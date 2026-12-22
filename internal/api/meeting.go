package api

import (
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/ops"
)

// meetingJSON is how a booking happens. phone is the number to dial: the
// owner's for "you_call", the customer's for "we_call".
type meetingJSON struct {
	Method  string `json:"method"`
	Label   string `json:"label"`
	URL     string `json:"url,omitempty"`
	Phone   string `json:"phone,omitempty"`
	Address string `json:"address,omitempty"`
	Note    string `json:"note,omitempty"`
}

// meetingOut is a booking's meeting for the API, or nil when it has none.
// A visit's address is the customer's.
func meetingOut(b ops.Booking) *meetingJSON {
	m := b.Meeting
	if m.Method == "" {
		return nil
	}
	out := &meetingJSON{Method: m.Method, Label: config.MethodLabel(m.Method), URL: m.URL, Phone: m.Phone, Address: m.Address, Note: m.Note}
	switch m.Method {
	case config.MethodWeCall:
		out.Phone = b.Phone
	case config.MethodAddress:
		if b.PostalCode != "" {
			out.Address = b.Street + ", " + b.City + " " + b.PostalCode
		}
	}
	return out
}

// meetingKeys lists the methods a type allows, by key; never nil.
func meetingKeys(et *config.EventType) []string {
	out := []string{}
	for _, m := range et.Meetings {
		out = append(out, m.Method)
	}
	if len(out) == 0 && et.NeedsAddress {
		out = append(out, config.MethodAddress)
	}
	return out
}
