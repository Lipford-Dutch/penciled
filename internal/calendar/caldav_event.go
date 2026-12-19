package calendar

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

// caldavEvent is the RFC 5545 VCALENDAR penciled PUTs for a confirmed
// booking. UID is penciled's event id, so the event is found again on
// reschedule and cancel; SEQUENCE is the booking's reschedule count, so each
// move is a newer version of the same event. Times are UTC.
func caldavEvent(b store.Booking, uid, summary, description, location string, stamp time.Time) []byte {
	const f = "20060102T150405Z"
	var sb strings.Builder
	line := func(name, value string) { sb.WriteString(foldLine(name + ":" + value)) }
	line("BEGIN", "VCALENDAR")
	line("VERSION", "2.0")
	line("PRODID", "-//penciled//penciled//EN")
	line("CALSCALE", "GREGORIAN")
	line("BEGIN", "VEVENT")
	line("UID", icsText(uid))
	line("DTSTAMP", stamp.UTC().Format(f))
	if !b.CreatedAt.IsZero() {
		line("CREATED", b.CreatedAt.UTC().Format(f))
	}
	if !b.UpdatedAt.IsZero() {
		line("LAST-MODIFIED", b.UpdatedAt.UTC().Format(f))
	}
	line("SEQUENCE", fmt.Sprint(b.RescheduleCount))
	line("DTSTART", b.Start.UTC().Format(f))
	line("DTEND", b.End.UTC().Format(f))
	line("SUMMARY", icsText(summary))
	if description != "" {
		line("DESCRIPTION", icsText(description))
	}
	if location != "" {
		line("LOCATION", icsText(location))
	}
	line("STATUS", "CONFIRMED")
	line("TRANSP", "OPAQUE")
	line("X-PENCILED-BOOKING-ID", fmt.Sprint(b.ID))
	line("END", "VEVENT")
	line("END", "VCALENDAR")
	return []byte(sb.String())
}

// icsText escapes a TEXT value (RFC 5545 3.3.11): backslash, semicolon,
// comma and line breaks; other control characters are dropped.
func icsText(s string) string {
	var b strings.Builder
	for _, r := range strings.ReplaceAll(s, "\r\n", "\n") {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == ';':
			b.WriteString(`\;`)
		case r == ',':
			b.WriteString(`\,`)
		case r == '\n':
			b.WriteString(`\n`)
		case r < 0x20 || r == 0x7f:
			// dropped
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// foldLine ends a content line with CRLF, folded so no line is longer than
// 75 octets, never inside a UTF-8 character.
func foldLine(s string) string {
	var b strings.Builder
	limit := 75
	for len(s) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		b.WriteString(s[:cut])
		b.WriteString("\r\n ")
		s = s[cut:]
		limit = 74 // the leading space counts
	}
	b.WriteString(s)
	b.WriteString("\r\n")
	return b.String()
}
