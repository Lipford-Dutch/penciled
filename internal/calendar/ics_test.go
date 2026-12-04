package calendar

import (
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/slots"
)

var newYork = mustZone("America/New_York")

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// feed wraps VEVENT bodies in a VCALENDAR with CRLF line ends.
func feed(events ...string) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//test//EN\n")
	for _, e := range events {
		b.WriteString("BEGIN:VEVENT\nDTSTAMP:20270101T000000Z\n" + strings.TrimSpace(e) + "\nEND:VEVENT\n")
	}
	b.WriteString("END:VCALENDAR\n")
	return strings.ReplaceAll(b.String(), "\n", "\r\n")
}

func noneOwn(string) bool { return false }

// spans formats intervals as "start/end" in UTC for comparison.
func spans(ivs []slots.Interval) string {
	out := make([]string, len(ivs))
	for i, iv := range ivs {
		out[i] = iv.Start.UTC().Format("01-02T15:04") + "/" + iv.End.UTC().Format("01-02T15:04")
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func parse(t *testing.T, body string, from, to string) string {
	t.Helper()
	ivs, err := parseICS(strings.NewReader(body), newYork, mustTime(from), mustTime(to), noneOwn)
	if err != nil {
		t.Fatal(err)
	}
	return spans(ivs)
}

func TestICSRecurringWithExdateAndOverride(t *testing.T) {
	// Daily 10:00-11:00 New York, 5 times from Mon 2027-03-01. The 3rd is
	// excluded, the 4th moved to 15:00, and an RDATE adds Sat 03-06.
	body := feed(`UID:series-1
DTSTART;TZID=America/New_York:20270301T100000
DTEND;TZID=America/New_York:20270301T110000
RRULE:FREQ=DAILY;COUNT=5
EXDATE;TZID=America/New_York:20270303T100000
RDATE;TZID=America/New_York:20270306T100000`, `UID:series-1
RECURRENCE-ID;TZID=America/New_York:20270304T100000
DTSTART;TZID=America/New_York:20270304T150000
DTEND;TZID=America/New_York:20270304T160000`)
	got := parse(t, body, "2027-02-28T00:00:00Z", "2027-03-10T00:00:00Z")
	want := "03-01T15:00/03-01T16:00 03-02T15:00/03-02T16:00 03-04T20:00/03-04T21:00 03-05T15:00/03-05T16:00 03-06T15:00/03-06T16:00"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// Only occurrences overlapping the window are returned.
	if got := parse(t, body, "2027-03-02T15:30:00Z", "2027-03-04T00:00:00Z"); got != "03-02T15:00/03-02T16:00" {
		t.Errorf("windowed = %s", got)
	}
}

func TestICSDSTCrossingRecurrence(t *testing.T) {
	// Weekly Wednesday 09:00 New York across the 2027-03-14 spring-forward:
	// 14:00Z before, 13:00Z after. An infinite rule stops at the window.
	body := feed(`UID:weekly
DTSTART;TZID=America/New_York:20270303T090000
DURATION:PT30M
RRULE:FREQ=WEEKLY`)
	got := parse(t, body, "2027-03-01T00:00:00Z", "2027-03-20T00:00:00Z")
	want := "03-03T14:00/03-03T14:30 03-10T14:00/03-10T14:30 03-17T13:00/03-17T13:30"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestICSAllDayAndZones(t *testing.T) {
	body := feed(
		// All-day on the DST day: the whole local day, 23 hours.
		"UID:allday\nDTSTART;VALUE=DATE:20270314\nDTEND;VALUE=DATE:20270315",
		// Two-day all-day event with no DTEND but a DURATION.
		"UID:twoday\nDTSTART;VALUE=DATE:20270320\nDURATION:P2D",
		// One-day default for a DATE start with nothing else.
		"UID:oneday\nDTSTART;VALUE=DATE:20270325",
		// Another zone: 09:00 London is 09:00Z in March before UK DST.
		"UID:london\nDTSTART;TZID=Europe/London:20270316T090000\nDTEND;TZID=Europe/London:20270316T100000",
		// Floating time is read in the business zone (New York, EDT here).
		"UID:floating\nDTSTART:20270317T090000\nDTEND:20270317T093000",
		// UTC.
		"UID:utc\nDTSTART:20270318T120000Z\nDTEND:20270318T130000Z",
	)
	got := parse(t, body, "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z")
	want := "03-14T05:00/03-15T04:00 03-16T09:00/03-16T10:00 03-17T13:00/03-17T13:30 03-18T12:00/03-18T13:00 03-20T04:00/03-22T04:00 03-25T04:00/03-26T04:00"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestICSRecurringAllDay(t *testing.T) {
	// Weekly all-day Saturday across DST: always local midnight to midnight.
	body := feed("UID:sat\nDTSTART;VALUE=DATE:20270306\nRRULE:FREQ=WEEKLY;COUNT=2\nEXDATE;VALUE=DATE:20270313,20270320")
	if got := parse(t, body, "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"); got != "03-06T05:00/03-07T05:00" {
		t.Errorf("got %s", got)
	}
	body = feed("UID:sat\nDTSTART;VALUE=DATE:20270313\nRRULE:FREQ=WEEKLY;COUNT=2")
	if got := parse(t, body, "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"); got != "03-13T05:00/03-14T05:00 03-20T04:00/03-21T04:00" {
		t.Errorf("got %s", got)
	}
}

func TestICSSkipsFreeAndOwn(t *testing.T) {
	body := feed(
		"UID:cancelled\nSTATUS:CANCELLED\nDTSTART:20270310T120000Z\nDTEND:20270310T130000Z",
		"UID:free\nTRANSP:TRANSPARENT\nDTSTART:20270310T140000Z\nDTEND:20270310T150000Z",
		"UID:penciled7t1772366400@google.com\nDTSTART:20270310T160000Z\nDTEND:20270310T170000Z",
		"UID:busy\nSTATUS:CONFIRMED\nTRANSP:OPAQUE\nDTSTART:20270310T180000Z\nDTEND:20270310T190000Z",
		// A cancelled override frees just that occurrence.
		"UID:s\nDTSTART:20270311T120000Z\nDTEND:20270311T130000Z\nRRULE:FREQ=DAILY;COUNT=2",
		"UID:s\nRECURRENCE-ID:20270312T120000Z\nSTATUS:CANCELLED\nDTSTART:20270312T120000Z\nDTEND:20270312T130000Z",
		// A zero-length event blocks nothing.
		"UID:point\nDTSTART:20270313T120000Z",
	)
	own := ownUID(map[string]bool{"penciled7t1772366400": true})
	ivs, err := parseICS(strings.NewReader(body), newYork, mustTime("2027-03-01T00:00:00Z"), mustTime("2027-04-01T00:00:00Z"), own)
	if err != nil {
		t.Fatal(err)
	}
	if got := spans(ivs); got != "03-10T18:00/03-10T19:00 03-11T12:00/03-11T13:00" {
		t.Errorf("got %s", got)
	}
}

func TestICSErrors(t *testing.T) {
	tests := []struct{ body, want string }{
		{"not a calendar", "not a valid iCalendar feed"},
		{feed("UID:x\nDTSTART;TZID=Eastern Standard Time:20270310T120000\nDURATION:PT1H"), `event x: DTSTART: unknown TZID "Eastern Standard Time"`},
		{feed("UID:x\nDTSTART:2027-03-10\nDURATION:PT1H"), "invalid date-time"},
		{feed("UID:x\nDTSTART:20270310T120000Z\nDURATION:PT1H\nRRULE:FREQ=SOMETIMES"), "RRULE"},
		{feed("UID:x\nDTSTART:20270310T120000Z\nDURATION:PT1H\nEXDATE;TZID=Mars/Base:20270311T120000"), "EXDATE: unknown TZID"},
		{feed("UID:x\nDTSTART:20000101T000000Z\nDURATION:PT1S\nRRULE:FREQ=SECONDLY"), "more than"},
	}
	for _, tt := range tests {
		_, err := parseICS(strings.NewReader(tt.body), newYork, mustTime("2027-03-01T00:00:00Z"), mustTime("2027-04-01T00:00:00Z"), noneOwn)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("err = %v, want %q", err, tt.want)
		}
	}
}
