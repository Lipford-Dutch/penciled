package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

const fixedNow = "--now=2027-03-01T12:00:00Z"

// call runs one CLI invocation and returns exit code, stdout and stderr.
func call(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func expect(t *testing.T, want int, args ...string) string {
	t.Helper()
	code, out, errs := call(t, args...)
	if code != want {
		t.Fatalf("%v: exit %d, want %d\nstdout: %s\nstderr: %s", args, code, want, out, errs)
	}
	return out
}

func TestCLIBookingLifecycle(t *testing.T) {
	t.Setenv("PENCILED_DATA", fixtureCopy(t))
	const s = "2027-03-12T14:00:00Z" // intro-call, Friday 09:00 EST

	// book --json prints the tokens once.
	out := expect(t, exitOK, "book", "intro-call", s, "--name", "A", "--email", "a@example.com", "--json", fixedNow)
	var b jsonBooking
	if err := json.Unmarshal([]byte(out), &b); err != nil {
		t.Fatal(err)
	}
	if b.ID != 1 || b.Start != s || b.TimeZone != "America/New_York" || len(b.CancelToken) != 43 || len(b.RescheduleToken) != 43 {
		t.Errorf("book --json = %+v", b)
	}

	expect(t, exitTaken, "book", "intro-call", s, "--name", "B", "--email", "b@example.com", fixedNow)
	expect(t, exitNotFound, "book", "nope", s, "--name", "B", "--email", "b@example.com", fixedNow)
	expect(t, exitError, "book", "intro-call", "2027-03-12T15:00:00Z", "--name", "B", "--email", "nope", fixedNow)
	expect(t, exitUsage, "book", "intro-call", "tomorrow", "--name", "B", "--email", "b@example.com")
	expect(t, exitUsage, "book", "intro-call")

	// The booked slot is gone from slots.
	if out := expect(t, exitOK, "slots", "intro-call", "--from", "2027-03-12", "--to", "2027-03-12", "--json", fixedNow); strings.Contains(out, s) {
		t.Errorf("booked slot still listed:\n%s", out)
	}

	// bookings --json never prints tokens; arrays are never null.
	out = expect(t, exitOK, "--now", "2027-03-01T12:00:00Z", "bookings", "--json")
	if strings.Contains(out, "token") || strings.Contains(out, b.CancelToken) {
		t.Errorf("bookings --json leaks tokens:\n%s", out)
	}
	var list []jsonBooking
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 1 {
		t.Fatalf("bookings --json = %s (%v)", out, err)
	}
	// After the booking ends it is no longer upcoming, but --all shows it.
	if out := expect(t, exitOK, "bookings", "--json", "--now=2027-03-13T00:00:00Z"); strings.TrimSpace(out) != "[]" {
		t.Errorf("past booking listed as upcoming: %s", out)
	}

	out = expect(t, exitOK, "reschedule", "1", "2027-03-12T16:00:00Z", "--json", fixedNow)
	if !strings.Contains(out, `"start": "2027-03-12T16:00:00Z"`) || strings.Contains(out, "token") {
		t.Errorf("reschedule --json = %s", out)
	}
	expect(t, exitNotFound, "reschedule", "9", "2027-03-12T16:00:00Z", fixedNow)
	expect(t, exitUsage, "reschedule", "1")

	if out := expect(t, exitOK, "cancel", "1", fixedNow); !strings.Contains(out, "cancelled booking 1") {
		t.Errorf("cancel: %s", out)
	}
	if out := expect(t, exitOK, "cancel", "1", fixedNow); !strings.Contains(out, "already cancelled") {
		t.Errorf("second cancel: %s", out)
	}
	expect(t, exitNotFound, "cancel", "99")
	expect(t, exitUsage, "cancel", "x")
	expect(t, exitError, "reschedule", "1", "2027-03-12T15:00:00Z", fixedNow) // a cancelled booking cannot move
	expect(t, exitOK, "book", "intro-call", s, "--name", "C", "--email", "c@example.com", fixedNow)

	out = expect(t, exitOK, "bookings", "--all")
	if !strings.Contains(out, "cancelled") || !strings.Contains(out, "C <c@example.com>") {
		t.Errorf("bookings --all:\n%s", out)
	}
}

func TestCLIBookingsEmpty(t *testing.T) {
	t.Setenv("PENCILED_DATA", fixtureCopy(t))
	if out := expect(t, exitOK, "bookings", "--json"); strings.TrimSpace(out) != "[]" {
		t.Errorf("empty bookings --json = %q", out)
	}
	if out := expect(t, exitOK, "bookings"); !strings.Contains(out, "no bookings") {
		t.Errorf("empty bookings = %q", out)
	}
	expect(t, exitError, "bookings", "--data", t.TempDir()+"/missing")
	expect(t, exitUsage, "bookings", "--now", "yesterday")
}
