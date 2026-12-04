package main

import (
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

// TestCalendarAndMailNotifiers: with both notifiers wired, a booking makes
// a Google event and mail, and a failure in one does not stop the other.
func TestCalendarAndMailNotifiers(t *testing.T) {
	smtp, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "test-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer smtp.Close()
	dir := fixtureWithMail(t, smtp.Port())
	google := useFakeGoogle(t)
	// Write-back only, so no busy source needs a sync first.
	appendConfig(t, dir, "\n[calendar.google]\nclient_id = \"client-1\"\nclient_secret_env = \"PENCILED_TEST_GOOGLE_SECRET\"\nbusy = []\n")
	t.Setenv("PENCILED_DATA", dir)
	expect(t, exitOK, "connect", "google")

	book := func(start, name string) {
		t.Helper()
		expect(t, exitOK, "book", "intro-call", start, "--name", name, "--email", name+"@example.com", fixedNow)
	}

	book("2027-03-12T14:00:00Z", "both")
	events, mails := len(google.Events("primary")), len(smtp.Messages())
	if events != 1 || mails == 0 {
		t.Fatalf("after a booking: %d Google events, %d mails; want 1 and some", events, mails)
	}

	// Google fails: the booking stands and the mail still goes out.
	google.FailNext(1)
	book("2027-03-12T15:00:00Z", "nocal")
	if n := len(google.Events("primary")); n != 1 {
		t.Errorf("Google events after a failed write = %d, want 1", n)
	}
	if n := len(smtp.Messages()); n <= mails {
		t.Errorf("no mail sent while Google failed (%d before, %d after)", mails, n)
	}

	// Mail fails: the Google event is still written.
	smtp.Close()
	book("2027-03-12T16:00:00Z", "nomail")
	if n := len(google.Events("primary")); n != 2 {
		t.Errorf("Google events after a mail failure = %d, want 2", n)
	}
}
