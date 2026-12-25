package booking

import (
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// Only the side that dials gets a link; the number is there for both.
func TestViewMeetingLinksOnlyTheSideThatDials(t *testing.T) {
	const customer, business = "555 123 4567", "(386) 555-0142"
	cases := []struct {
		method string
		side   Side
		phone  string
		uri    string
	}{
		{config.MethodWeCall, SideCustomer, customer, ""},
		{config.MethodWeCall, SideOwner, customer, "tel:5551234567"},
		{config.MethodYouCall, SideCustomer, business, "tel:3865550142"},
		{config.MethodYouCall, SideOwner, business, ""},
	}
	for _, c := range cases {
		b := Booking{Phone: customer, Meeting: Meeting{Method: c.method}}
		if c.method == config.MethodYouCall {
			b.Meeting.Phone = business
		}
		v := ViewMeetingFor(b, "Acme", c.side)
		if v.PhoneURI != c.uri {
			t.Errorf("%s, side %d: PhoneURI = %q, want %q", c.method, c.side, v.PhoneURI, c.uri)
		}
		if v.Phone != c.phone || !strings.Contains(v.Line, c.phone) || !strings.Contains(strings.Join(v.OwnerLines(), "\n"), c.phone) {
			t.Errorf("%s, side %d: the number is missing: %+v", c.method, c.side, v)
		}
	}
}
