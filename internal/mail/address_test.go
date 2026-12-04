package mail_test

import (
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/mail"
)

func visitBooking() booking.Booking {
	start := time.Date(2027, 3, 12, 13, 0, 0, 0, time.UTC)
	return booking.Booking{
		ID: 7, EventType: "service-visit", Kind: "window", Start: start, End: start.Add(2 * time.Hour),
		Name: "Cal Cole", Email: "cal@example.com", TimeZone: "America/New_York", Status: booking.StatusConfirmed,
		Street: "1 Main St", City: "Town", PostalCode: "32101", Zone: "north",
	}
}

func TestAddressInMail(t *testing.T) {
	for _, role := range []mail.Role{mail.RoleVisitor, mail.RoleOwner} {
		r, err := mail.Render(mail.RenderInput{
			Kind: mail.KindConfirmation, Role: role, Booking: visitBooking(), EventName: "Service visit",
			BusinessName: "Shop", BusinessZone: "America/New_York", BaseURL: "https://book.example.com",
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.Text, "Address: 1 Main St, Town 32101\n") || !strings.Contains(r.HTML, "1 Main St, Town 32101") {
			t.Errorf("%s mail without the address:\n%s", role, r.Text)
		}
	}
	meeting := visitBooking()
	meeting.Street, meeting.City, meeting.PostalCode = "", "", ""
	r, err := mail.Render(mail.RenderInput{Kind: mail.KindConfirmation, Role: mail.RoleVisitor, Booking: meeting, EventName: "Call"})
	if err != nil || strings.Contains(r.Text, "Address:") {
		t.Errorf("meeting mail has an address line: %v\n%s", err, r.Text)
	}
}

func TestAddressIsICSLocation(t *testing.T) {
	raw, err := mail.BuildICS(mail.ICSParams{Booking: visitBooking(), EventName: "Service visit", Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	_, ev := decodeICS(t, raw)
	if loc, _ := ev.Props.Text(ical.PropLocation); loc != "1 Main St, Town 32101" {
		t.Errorf("LOCATION = %q", loc)
	}
}
