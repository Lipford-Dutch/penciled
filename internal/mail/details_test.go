package mail

import (
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

// The "updated details" email says the details changed, not the time or
// how they meet.
func TestRenderDetailsUpdate(t *testing.T) {
	start := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	b := booking.Booking{Name: "Ann Park", Email: "ann@example.com", EventType: "intro-call", Kind: "exact",
		Start: start, End: start.Add(30 * time.Minute), TimeZone: "America/New_York"}
	for _, role := range []Role{RoleVisitor, RoleOwner} {
		r, err := Render(RenderInput{Kind: KindReschedule, Role: role, Booking: b, OldBooking: &b, Details: true,
			EventName: "Intro call", BusinessName: "Shop", BusinessZone: "America/New_York"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.Subject, "updated") || strings.Contains(r.Text, "rescheduled") ||
			strings.Contains(r.Text, "how you will meet") || !strings.Contains(r.Text, "The time is the same.") {
			t.Errorf("%s: %q\n%s", role, r.Subject, r.Text)
		}
	}
}
