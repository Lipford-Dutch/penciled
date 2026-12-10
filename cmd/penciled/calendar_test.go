package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakegoogle"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakeics"
)

// calendarFixture is a fixture data folder with an ICS feed and Google set
// up against local fakes, the browser step of sign-in done by an HTTP GET.
func calendarFixture(t *testing.T) (string, *fakegoogle.Fake) {
	t.Helper()
	t.Setenv("PENCILED_ALLOW_LOCAL_FEEDS", "1")
	dir := fixtureCopy(t)
	feeds := t.TempDir()
	if err := os.WriteFile(filepath.Join(feeds, "work.ics"), []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n"+
		"BEGIN:VEVENT\r\nUID:dentist\r\nDTSTAMP:20270101T000000Z\r\nDTSTART:20270312T140000Z\r\nDTEND:20270312T142000Z\r\nEND:VEVENT\r\n"+
		"END:VCALENDAR\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ics := httptest.NewServer(fakeics.Handler(feeds))
	t.Cleanup(ics.Close)
	fake := useFakeGoogle(t)

	cfg := `
[[calendar.ics]]
name = "work"
url = "` + ics.URL + `/work.ics"

[calendar.google]
client_id = "client-1"
client_secret_env = "PENCILED_TEST_GOOGLE_SECRET"
`
	appendConfig(t, dir, cfg)
	return dir, fake
}

// useFakeGoogle points the Google endpoints at a fake for this test, with
// the browser step of sign-in done by an HTTP GET, and sets the client
// secret variable the configs below name.
func useFakeGoogle(t *testing.T) *fakegoogle.Fake {
	t.Helper()
	fake := fakegoogle.New("client-1", "secret-1")
	gs := httptest.NewServer(fake.Handler())
	t.Cleanup(gs.Close)
	saved, savedOpen := googleEndpoints, openBrowser
	t.Cleanup(func() { googleEndpoints, openBrowser = saved, savedOpen })
	googleEndpoints = calendar.Endpoints{AuthURL: gs.URL + "/o/oauth2/auth", TokenURL: gs.URL + "/token", APIBase: gs.URL + "/calendar/v3"}
	openBrowser = func(u string) {
		if resp, err := http.Get(u); err == nil {
			resp.Body.Close()
		}
	}
	t.Setenv("PENCILED_TEST_GOOGLE_SECRET", "secret-1")
	return fake
}

func appendConfig(t *testing.T, dir, extra string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, "config.toml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(extra); err != nil {
		t.Fatal(err)
	}
}

func TestCLICalendarFlow(t *testing.T) {
	dir, fake := calendarFixture(t)
	t.Setenv("PENCILED_DATA", dir)
	const nine = "2027-03-12T14:00:00Z" // intro-call Friday 09:00, under the feed event

	if _, out, _ := call(t, "check", fixedNow); !strings.Contains(out, "Google is not connected") || !strings.Contains(out, "never synced") {
		t.Errorf("check before connect:\n%s", out)
	}
	expect(t, exitError, "check", fixedNow)

	out := expect(t, exitOK, "connect", "google")
	if !strings.Contains(out, "/o/oauth2/auth?") {
		t.Errorf("connect did not print the sign-in address:\n%s", out)
	}
	if !strings.Contains(out, "connected to Google") || !strings.Contains(out, "primary  Calendar primary (primary)") {
		t.Errorf("connect output:\n%s", out)
	}
	tok, err := os.ReadFile(filepath.Join(dir, calendar.TokenFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "refresh-") || !strings.Contains(string(tok), "refresh-") {
		t.Errorf("token printed or not stored")
	}

	// Nothing is offered until every source has synced.
	code, _, errs := call(t, "slots", "intro-call", "--from", "2027-03-12", "--to", "2027-03-12", fixedNow)
	if code != exitError || !strings.Contains(errs, "never synced") {
		t.Errorf("slots before sync: exit %d %s", code, errs)
	}

	out = expect(t, exitOK, "sync", fixedNow)
	if !strings.Contains(out, "calendar ics:work: ok") || !strings.Contains(out, "calendar google:primary: ok") {
		t.Errorf("sync output:\n%s", out)
	}
	expect(t, exitOK, "check", fixedNow)
	if out := expect(t, exitOK, "slots", "intro-call", "--from", "2027-03-12", "--to", "2027-03-12", "--json", fixedNow); strings.Contains(out, nine) {
		t.Errorf("slot under the feed event is open:\n%s", out)
	}

	expect(t, exitOK, "book", "intro-call", "2027-03-12T15:00:00Z", "--name", "A", "--email", "a@example.com", fixedNow)
	if n := len(fake.Events("primary")); n != 1 {
		t.Fatalf("events after book = %d", n)
	}
	expect(t, exitOK, "cancel", "1", fixedNow)
	if n := len(fake.Events("primary")); n != 0 {
		t.Errorf("events after cancel = %d", n)
	}

	if out := expect(t, exitOK, "connect", "google", "--disconnect"); !strings.Contains(out, "disconnected") {
		t.Errorf("disconnect: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, calendar.TokenFile)); !os.IsNotExist(err) {
		t.Errorf("token still there: %v", err)
	}
	code, out, errs = call(t, "sync", fixedNow)
	if code != exitError || !strings.Contains(errs, "Google is not connected") || !strings.Contains(out, "google:primary: failing") {
		t.Errorf("sync after disconnect: exit %d\n%s\n%s", code, out, errs)
	}
}

func TestCLIConnectNeedsGoogleConfig(t *testing.T) {
	t.Setenv("PENCILED_DATA", fixtureCopy(t))
	if code, _, errs := call(t, "connect", "google"); code != exitError || !strings.Contains(errs, "add [calendar.google]") {
		t.Errorf("connect without config: %d %s", code, errs)
	}
	if out := expect(t, exitOK, "sync"); !strings.Contains(out, "no calendars configured") {
		t.Errorf("sync without calendars: %s", out)
	}
}
