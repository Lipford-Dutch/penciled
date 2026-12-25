package mail_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
)

// Confirmations, reminders and reschedules of a phone call have the number as text, and a Call button
// only for the side that dials. A cancellation has neither.
func TestCallButtonOnlyForTheSideThatDials(t *testing.T) {
	start := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	base := booking.Booking{
		Name: "Ann Avery", Email: "ann@example.com", Phone: "555 123 4567", Kind: "exact",
		Start: start, End: start.Add(30 * time.Minute), TimeZone: "America/New_York",
		CancelToken: "c", RescheduleToken: "r",
	}
	kinds := []mail.Kind{mail.KindConfirmation, mail.KindReminder, mail.KindReschedule, mail.KindCancellation}
	cases := []struct {
		meeting booking.Meeting
		role    mail.Role
		line    string // plain text, and a row of the HTML part
		button  string // "" when this side is called
	}{
		{booking.Meeting{Method: config.MethodWeCall}, mail.RoleVisitor, "Acme Studio will call you at 555 123 4567 at the appointment time.", ""},
		{booking.Meeting{Method: config.MethodWeCall}, mail.RoleOwner, "Call the customer: 555 123 4567", `<a class="button" href="tel:5551234567">Call 555 123 4567</a>`},
		{booking.Meeting{Method: config.MethodYouCall, Phone: "(386) 555-0142"}, mail.RoleVisitor, "Call (386) 555-0142 at the appointment time.", `<a class="button" href="tel:3865550142">Call (386) 555-0142</a>`},
		{booking.Meeting{Method: config.MethodYouCall, Phone: "(386) 555-0142"}, mail.RoleOwner, "The customer calls: (386) 555-0142", ""},
	}
	for _, c := range cases {
		for _, kind := range kinds {
			t.Run(c.meeting.Method+"/"+string(c.role)+"/"+string(kind), func(t *testing.T) {
				b := base
				b.Meeting = c.meeting
				in := mail.RenderInput{
					Kind: kind, Role: c.role, Booking: b, EventName: "Intro call",
					BusinessName: "Acme Studio", BusinessZone: "America/New_York", BaseURL: "https://book.example.com",
				}
				if kind == mail.KindReschedule {
					old := b
					old.Start, old.End = old.Start.Add(-time.Hour), old.End.Add(-time.Hour)
					in.OldBooking = &old
				}
				r, err := mail.Render(in)
				if err != nil {
					t.Fatal(err)
				}
				line, button := c.line, c.button
				if kind == mail.KindCancellation { // no call to make: no meeting block
					line, button = "", ""
				}
				if !strings.Contains(r.Text, line) || !strings.Contains(r.HTML, line) {
					t.Errorf("mail lacks %q:\n%s", line, r.Text)
				}
				links := 0
				if button != "" {
					links = 1
				}
				if got := strings.Count(r.HTML, "tel:"); got != links || !strings.Contains(r.HTML, button) {
					t.Errorf("HTML has %d tel: links, want %d %s", got, links, button)
				}
				if strings.Contains(r.Text, "tel:") {
					t.Errorf("plain text has a tel: link:\n%s", r.Text)
				}
			})
		}
	}
}
