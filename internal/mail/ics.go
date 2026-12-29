package mail

import (
	"bytes"
	"cmp"
	"fmt"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

// ICSParams holds the inputs needed to build a booking's .ics attachment.
type ICSParams struct {
	Booking      booking.Booking
	EventName    string
	BusinessName string
	BaseURL      string
	Organizer    mail.Address
	Sequence     int
	Cancel       bool
	Now          time.Time
	Description  string
	// Download makes a plain event to save to a calendar: no method,
	// organizer or attendee, so no calendar takes it for an invitation.
	Download bool
}

// EventUID returns the stable iCalendar UID for a booking.
func EventUID(bookingID int64, baseURL string) string {
	return fmt.Sprintf("booking-%d@%s", bookingID, baseURLHost(baseURL))
}

// baseURLHost extracts the host (without port) from baseURL, falling back to "localhost".
func baseURLHost(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "localhost"
}

// BuildICS produces an RFC 5545 iCalendar document (CRLF line endings, 75-octet
// folding) for a booking confirmation, reschedule, or cancellation.
func BuildICS(p ICSParams) ([]byte, error) {
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropProductID, "-//penciled//EN")
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropCalendarScale, "GREGORIAN")
	if p.Download {
		// no method: the file is an event, not a scheduling message
	} else if p.Cancel {
		cal.Props.SetText(ical.PropMethod, "CANCEL")
	} else {
		cal.Props.SetText(ical.PropMethod, "REQUEST")
	}

	ev := ical.NewEvent()
	uid := p.Booking.InviteUID
	if uid == "" {
		uid = EventUID(p.Booking.ID, p.BaseURL)
	}
	ev.Props.SetText(ical.PropUID, uid)
	ev.Props.SetDateTime(ical.PropDateTimeStamp, p.Now.UTC())
	ev.Props.SetDateTime(ical.PropDateTimeStart, p.Booking.Start.UTC())
	ev.Props.SetDateTime(ical.PropDateTimeEnd, p.Booking.End.UTC())

	seqProp := ical.NewProp(ical.PropSequence)
	seqProp.Value = strconv.Itoa(p.Sequence)
	ev.Props.Set(seqProp)

	summary := cmp.Or(p.EventName, "Appointment")
	if p.BusinessName != "" {
		summary += " — " + p.BusinessName
	}
	ev.Props.SetText(ical.PropSummary, sanitizeLine(summary))
	if where := booking.EventLocation(p.Booking); where != "" {
		ev.Props.SetText(ical.PropLocation, sanitizeLine(where))
	}
	if join := booking.ViewMeeting(p.Booking, "").URL; join != "" {
		u := ical.NewProp(ical.PropURL)
		u.Value = sanitizeLine(join)
		ev.Props.Set(u)
	}
	if p.Description != "" {
		// A carriage return cannot be encoded; a note stored with "\r\n"
		// line endings must still give a valid invite.
		desc := strings.ReplaceAll(strings.ReplaceAll(p.Description, "\r\n", "\n"), "\r", "\n")
		ev.Props.SetText(ical.PropDescription, desc)
	}

	if !p.Download {
		addParties(ev, p)
	}

	if p.Cancel {
		ev.SetStatus(ical.EventCancelled)
	} else {
		ev.SetStatus(ical.EventConfirmed)
	}

	cal.Children = append(cal.Children, ev.Component)

	var buf bytes.Buffer
	if err := ical.NewEncoder(&buf).Encode(cal); err != nil {
		return nil, fmt.Errorf("encode ics: %w", err)
	}
	return buf.Bytes(), nil
}

// addParties puts the owner (organizer) and the visitor (attendee) on an invite.
func addParties(ev *ical.Event, p ICSParams) {
	org := ical.NewProp(ical.PropOrganizer)
	org.Value = "mailto:" + sanitizeLine(p.Organizer.Address)
	orgName := sanitizeLine(p.Organizer.Name)
	if orgName == "" {
		orgName = sanitizeLine(p.BusinessName)
	}
	if orgName != "" {
		org.Params.Set(ical.ParamCommonName, paramValue(orgName))
	}
	ev.Props.Set(org)

	att := ical.NewProp(ical.PropAttendee)
	att.Value = "mailto:" + sanitizeLine(p.Booking.Email)
	if name := sanitizeLine(p.Booking.Name); name != "" {
		att.Params.Set(ical.ParamCommonName, paramValue(name))
	}
	att.Params.Set(ical.ParamRole, "REQ-PARTICIPANT")
	att.Params.Set(ical.ParamParticipationStatus, "ACCEPTED")
	ev.Props.Set(att)
}

// paramValue makes s safe as an iCalendar parameter value (a CN): a
// double quote cannot appear in one at all (RFC 5545 3.2), so it becomes an
// apostrophe. Without this a visitor called Ann "Annie" Smith gets no mail.
func paramValue(s string) string { return strings.ReplaceAll(s, `"`, "'") }

// sanitizeLine strips CR, LF, and NUL so untrusted strings cannot break
// headers or single-line calendar fields.
func sanitizeLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 {
			return -1
		}
		return r
	}, s)
}
