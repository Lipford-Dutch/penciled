package mail_test

import (
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/mail"
)

// The owner's mail names the customer as the one who cancelled or moved a
// booking only when the customer did.
func TestOwnerMailSaysWhoChangedIt(t *testing.T) {
	for _, tt := range []struct {
		by, want string
	}{
		{booking.ChangedByVisitor, "Cal Cole (cal@example.com) cancelled Service visit."},
		{booking.ChangedByOwner, "You cancelled Service visit for Cal Cole (cal@example.com)."},
		{"", "Service visit for Cal Cole (cal@example.com) was cancelled."},
	} {
		b := visitBooking()
		b.ChangedBy = tt.by
		for _, kind := range []mail.Kind{mail.KindCancellation, mail.KindReschedule} {
			want := tt.want
			if kind == mail.KindReschedule {
				want = strings.Replace(want, "cancelled", "rescheduled", 1)
			}
			r, err := mail.Render(mail.RenderInput{Kind: kind, Role: mail.RoleOwner, Booking: b, EventName: "Service visit"})
			if err != nil || !strings.Contains(r.Text, want) || !strings.Contains(r.HTML, want) {
				t.Errorf("%s by %q: %v\n%s\nwant %q", kind, tt.by, err, r.Text, want)
			}
		}
	}
}

func TestPhoneInMail(t *testing.T) {
	b := visitBooking()
	b.Phone = "(386) 555-0142"
	for _, role := range []mail.Role{mail.RoleVisitor, mail.RoleOwner} {
		r, err := mail.Render(mail.RenderInput{Kind: mail.KindConfirmation, Role: role, Booking: b, EventName: "Service visit"})
		if err != nil || !strings.Contains(r.Text, "Phone: (386) 555-0142\n") || !strings.Contains(r.HTML, "(386) 555-0142") {
			t.Errorf("%s: %v\n%s", role, err, r.Text)
		}
	}
	r, _ := mail.Render(mail.RenderInput{Kind: mail.KindConfirmation, Role: mail.RoleOwner, Booking: visitBooking(), EventName: "x"})
	if strings.Contains(r.Text, "Phone:") {
		t.Error("a phone line with no phone")
	}
}
