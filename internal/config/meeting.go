package config

import (
	"fmt"
	"net/url"
	"strings"
)

// Meeting methods: how a service's appointments happen. A service allows
// one or more; with several, the customer picks one while booking.
const (
	MethodAddress    = "address"     // at the customer's address (a visit)
	MethodOffice     = "office"      // at the owner's office
	MethodWeCall     = "we_call"     // the owner calls the customer
	MethodYouCall    = "you_call"    // the customer calls the owner
	MethodVideo      = "video"       // a fixed video link
	MethodGoogleMeet = "google_meet" // a Google Meet link made per booking
	MethodOther      = "other"       // free text
)

// methodOrder is the order methods are listed in, everywhere.
var methodOrder = []string{MethodAddress, MethodOffice, MethodWeCall, MethodYouCall, MethodVideo, MethodGoogleMeet, MethodOther}

// Methods returns every meeting method key, in display order.
func Methods() []string { return append([]string(nil), methodOrder...) }

// MethodLabel is the customer-facing name of a method ("We call you").
func MethodLabel(method string) string {
	switch method {
	case MethodAddress:
		return "At your address"
	case MethodOffice:
		return "At our office"
	case MethodWeCall:
		return "We call you"
	case MethodYouCall:
		return "You call us"
	case MethodVideo:
		return "Video call"
	case MethodGoogleMeet:
		return "Google Meet"
	case MethodOther:
		return "Other"
	}
	return ""
}

// Limits on what an owner types for a method.
const (
	maxMeetingText = 500
	maxMeetingURL  = 2000
)

// Meeting is one meeting method a service allows, with its settings. Only
// the fields of its method are set.
type Meeting struct {
	Method       string
	Address      string // office: overrides [business] office_address
	Phone        string // you_call: overrides [business] phone
	URL          string // video: an https:// link
	Instructions string // we_call, video: optional words for the customer
	Text         string // other: what the customer is told (required)
}

type rawMeeting struct {
	Method       string `toml:"method"`
	Address      string `toml:"address"`
	Phone        string `toml:"phone"`
	URL          string `toml:"url"`
	Instructions string `toml:"instructions"`
	Text         string `toml:"text"`
}

// Method returns the service's settings for method, or nil when it is not allowed.
func (et *EventType) Method(method string) *Meeting {
	for i := range et.Meetings {
		if et.Meetings[i].Method == method {
			return &et.Meetings[i]
		}
	}
	return nil
}

// ValidVideoURL reports whether s is an absolute https:// link with a host.
func ValidVideoURL(s string) bool {
	if len(s) > maxMeetingURL || hasControl(s) || strings.ContainsAny(s, " \"'<>") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// parseMeetings validates the [[meeting]] tables of a service. needsAddress
// (the older needs_address = true) adds the address method when no table
// names it. The address method cannot be combined with others: a visit
// asks for the postal code before it shows any time.
func parseMeetings(rel string, raw []rawMeeting, needsAddress bool) ([]Meeting, []FieldError) {
	var out []Meeting
	var errs []FieldError
	seen := map[string]bool{}
	for i, rm := range raw {
		key := fmt.Sprintf("meeting[%d]", i)
		m := Meeting{
			Method:       strings.TrimSpace(rm.Method),
			Address:      strings.TrimSpace(rm.Address),
			Phone:        strings.TrimSpace(rm.Phone),
			URL:          strings.TrimSpace(rm.URL),
			Instructions: strings.TrimSpace(rm.Instructions),
			Text:         strings.TrimSpace(rm.Text),
		}
		if MethodLabel(m.Method) == "" {
			errs = append(errs, FieldError{File: rel, Key: key + ".method", Msg: `must be one of "` + strings.Join(methodOrder, `", "`) + `"`})
			continue
		}
		if seen[m.Method] {
			errs = append(errs, FieldError{File: rel, Key: key + ".method", Msg: fmt.Sprintf("%q is listed twice", m.Method)})
			continue
		}
		seen[m.Method] = true
		errs = append(errs, checkMeeting(rel, key, m)...)
		out = append(out, m)
	}
	if needsAddress && !seen[MethodAddress] {
		out = append([]Meeting{{Method: MethodAddress}}, out...)
	}
	if len(out) > 1 && (seen[MethodAddress] || needsAddress) {
		errs = append(errs, FieldError{File: rel, Key: "meeting", Msg: `"address" (a visit) cannot be combined with other methods; make a separate service for it`})
	}
	return sortMeetings(out), errs
}

// checkMeeting reports the settings m's method does not take or gets wrong.
func checkMeeting(rel, key string, m Meeting) []FieldError {
	var errs []FieldError
	allowed := map[string]bool{}
	switch m.Method {
	case MethodOffice:
		allowed["address"] = true
	case MethodWeCall:
		allowed["instructions"] = true
	case MethodYouCall:
		allowed["phone"] = true
	case MethodVideo:
		allowed["url"], allowed["instructions"] = true, true
		if !ValidVideoURL(m.URL) {
			errs = append(errs, FieldError{File: rel, Key: key + ".url", Msg: "must be a link starting with https://"})
		}
	case MethodGoogleMeet:
		allowed["instructions"] = true
	case MethodOther:
		allowed["text"] = true
		if m.Text == "" {
			errs = append(errs, FieldError{File: rel, Key: key + ".text", Msg: "must say how you meet"})
		}
	}
	for _, f := range []struct{ name, v string }{
		{"address", m.Address}, {"phone", m.Phone}, {"url", m.URL}, {"instructions", m.Instructions}, {"text", m.Text},
	} {
		name, v := f.name, f.v
		switch {
		case v == "":
		case !allowed[name]:
			errs = append(errs, FieldError{File: rel, Key: key + "." + name, Msg: fmt.Sprintf("does not apply to %q", m.Method)})
		case len(v) > maxMeetingText && name != "url":
			errs = append(errs, FieldError{File: rel, Key: key + "." + name, Msg: "is too long"})
		case hasControl(v):
			errs = append(errs, FieldError{File: rel, Key: key + "." + name, Msg: "must be a single line of text"})
		}
	}
	if m.Phone != "" && !ValidPhone(m.Phone) {
		errs = append(errs, FieldError{File: rel, Key: key + ".phone", Msg: `must be a phone number like "555 123 4567"`})
	}
	return errs
}

// sortMeetings puts methods in display order.
func sortMeetings(ms []Meeting) []Meeting {
	var out []Meeting
	for _, method := range methodOrder {
		for _, m := range ms {
			if m.Method == method {
				out = append(out, m)
			}
		}
	}
	return out
}
