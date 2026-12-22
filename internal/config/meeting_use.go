package config

import (
	"fmt"
	"strings"
)

// Resolved returns m with the business defaults filled in: the office
// address for "office" and the business phone for "you_call".
func (m Meeting) Resolved(biz Business) Meeting {
	switch m.Method {
	case MethodOffice:
		if m.Address == "" {
			m.Address = biz.Office
		}
	case MethodYouCall:
		if m.Phone == "" {
			m.Phone = biz.Phone
		}
	}
	return m
}

// Usable reports whether m, resolved, has what the customer needs: an
// office address, or a number to call.
func (m Meeting) Usable() bool {
	switch m.Method {
	case MethodOffice:
		return m.Address != ""
	case MethodYouCall:
		return m.Phone != ""
	}
	return true
}

// MeetingsFor returns the service's methods the customer can pick, with the
// business defaults filled in. A method whose address or phone is missing
// (an office with no address anywhere) is left out.
func (et *EventType) MeetingsFor(biz Business) []Meeting {
	ms := et.Meetings
	if len(ms) == 0 && et.NeedsAddress {
		ms = []Meeting{{Method: MethodAddress}}
	}
	var out []Meeting
	for _, m := range ms {
		if r := m.Resolved(biz); r.Usable() {
			out = append(out, r)
		}
	}
	return out
}

// MeetingProblem explains why a service's method cannot be offered, or
// returns "" when every method can.
func (et *EventType) MeetingProblem(biz Business) string {
	for _, m := range et.Meetings {
		if m.Resolved(biz).Usable() {
			continue
		}
		if m.Method == MethodOffice {
			return "“At our office” needs an office address: add one here or in Settings › Business."
		}
		return "“You call us” needs a phone number: add one here or in Settings › Business."
	}
	return ""
}

// writeMeetingsTOML writes the service's [[meeting]] tables. A visit keeps
// the older needs_address = true form, written with the other keys.
func writeMeetingsTOML(b *strings.Builder, et *EventType) {
	if et.NeedsAddress {
		return
	}
	for _, m := range et.Meetings {
		if m.Method == MethodAddress {
			continue
		}
		fmt.Fprintf(b, "\n[[meeting]]\nmethod = %s\n", tomlString(m.Method))
		for _, f := range []struct{ key, v string }{
			{"address", m.Address}, {"phone", m.Phone}, {"url", m.URL}, {"instructions", m.Instructions}, {"text", m.Text},
		} {
			if f.v != "" {
				fmt.Fprintf(b, "%s = %s\n", f.key, tomlString(f.v))
			}
		}
	}
}
