package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakecaldav"
)

func TestCLICalDAV(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_FEEDS", "1")
	t.Setenv("PENCILED_TEST_CALDAV_PASS", "app-pass-1234")
	fake := fakecaldav.New("ann@icloud.com", "app-pass-1234")
	home := fake.AddCalendar("home", "Home")
	fake.Put("home", "dentist.ics", "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n"+
		"BEGIN:VEVENT\r\nUID:dentist\r\nDTSTAMP:20270101T000000Z\r\nDTSTART:20270312T140000Z\r\nDTEND:20270312T142000Z\r\nEND:VEVENT\r\n"+
		"END:VCALENDAR\r\n")
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)
	dir := fixtureCopy(t)
	t.Setenv("PENCILED_DATA", dir)
	appendConfig(t, dir, `
[[calendar.caldav]]
name = "icloud"
url = "`+srv.URL+home+`"
username = "ann@icloud.com"
password_env = "PENCILED_TEST_CALDAV_PASS"
write = true
`)

	if out := expect(t, exitOK, "caldav", "test", "icloud"); !strings.Contains(out, `caldav icloud: ok, calendar "Home"`) {
		t.Errorf("caldav test icloud:\n%s", out)
	}
	expect(t, exitUsage, "caldav", "list")

	if out := expect(t, exitOK, "sync", fixedNow); !strings.Contains(out, "calendar caldav:icloud: ok") {
		t.Errorf("sync:\n%s", out)
	}
	// 09:00 is under the dentist; 10:00 books and is written to the calendar.
	if code, _, errs := call(t, "book", "intro-call", "2027-03-12T14:00:00Z", "--name", "Ann", "--email", "ann@example.com", fixedNow); code == exitOK {
		t.Errorf("booked over a CalDAV event: %s", errs)
	}
	expect(t, exitOK, "book", "intro-call", "2027-03-12T15:00:00Z", "--name", "Ann", "--email", "ann@example.com", fixedNow)
	if evs := fake.Events("home"); len(evs) != 2 {
		t.Errorf("calendar after booking: %v", evs)
	}

	// A server address is not a calendar: its calendars are listed.
	appendConfig(t, dir, `
[[calendar.caldav]]
name = "account"
url = "`+srv.URL+`/"
username = "ann@icloud.com"
password_env = "PENCILED_TEST_CALDAV_PASS"
`)
	code, out, _ := call(t, "caldav", "test")
	if code != exitError || !strings.Contains(out, "caldav account: not a calendar") || !strings.Contains(out, srv.URL+home+"  Home") {
		t.Errorf("caldav test: exit %d\n%s", code, out)
	}
	if strings.Contains(out, "app-pass-1234") {
		t.Error("password printed")
	}
}
