package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

// A real-origin to real-origin change at serve start still pauses, and the
// CLI resume keeps working.
func TestCLIOutboundOriginChangeAndResume(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "test-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	dir := fixtureWithMail(t, srv.Port())

	// Before any serve, status records nothing.
	snap := outboundStatus(t, dir)
	if snap.InstanceID == "" {
		t.Fatal("expected non-empty instance_id")
	}
	if snap.OutboundPaused || snap.PersistedOrigin != "" {
		t.Fatalf("status before serve changed state: %+v", snap)
	}

	// The first serve records https://book.example.com and stays active.
	startServeOnce(t, dir)
	snap = outboundStatus(t, dir)
	if snap.OutboundPaused {
		t.Fatalf("expected initial outbound_paused=false, got true")
	}
	if snap.PersistedOrigin != "https://book.example.com" || snap.ConfiguredOrigin != "https://book.example.com" {
		t.Fatalf("origins = (%q, %q), want https://book.example.com", snap.PersistedOrigin, snap.ConfiguredOrigin)
	}

	// Normal restart on same origin stays unpaused and mail test works.
	startServeOnce(t, dir)
	expect(t, exitOK, "mail", "test", "--data", dir)
	if len(srv.Messages()) != 1 {
		t.Fatalf("expected 1 test mail, got %d", len(srv.Messages()))
	}

	// Restore the DB onto a staging origin: serve starts with another real origin.
	t.Setenv("PENCILED_BASE_URL", "https://staging.example.com")
	logText := startServeOnce(t, dir)
	if !strings.Contains(logText, "outbound delivery is paused") {
		t.Fatalf("serve on a new real origin did not log a pause:\n%s", logText)
	}

	// Booking must succeed and preserve the pending mail job, with ZERO SMTP sends.
	expect(t, exitOK, "book", "intro-call", "2027-03-12T14:00:00Z",
		"--name", "Ann", "--email", "ann@example.com", "--data", dir, fixedNow)
	if len(srv.Messages()) != 1 {
		t.Fatalf("expected still 1 SMTP message (zero sent while paused), got %d", len(srv.Messages()))
	}

	// mail test must be blocked while paused.
	var errOut bytes.Buffer
	if code := run([]string{"mail", "test", "--data", dir}, &bytes.Buffer{}, &errOut); code != exitError {
		t.Fatalf("mail test while paused: exit %d, want %d", code, exitError)
	}
	if !strings.Contains(errOut.String(), "outbound delivery is paused") {
		t.Fatalf("mail test stderr = %q", errOut.String())
	}
	if len(srv.Messages()) != 1 {
		t.Fatalf("expected still 1 SMTP message after blocked mail test, got %d", len(srv.Messages()))
	}

	// outbound status reports paused, old persisted origin, new configured origin, and 1 pending mail.
	snap = outboundStatus(t, dir)
	if !snap.OutboundPaused {
		t.Fatal("expected outbound_paused=true after origin change")
	}
	if snap.PersistedOrigin != "https://book.example.com" || snap.ConfiguredOrigin != "https://staging.example.com" {
		t.Fatalf("origins while paused = (%q, %q)", snap.PersistedOrigin, snap.ConfiguredOrigin)
	}
	if snap.PendingMail != 1 {
		t.Fatalf("pending_mail = %d, want 1", snap.PendingMail)
	}

	// Explicit pause and resume via CLI.
	out := expect(t, exitOK, "outbound", "resume", "--json", "--data", dir, fixedNow)
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatalf("unmarshal resumed status: %v", err)
	}
	if snap.OutboundPaused {
		t.Fatal("expected outbound_paused=false after resume")
	}
	if snap.PersistedOrigin != "https://staging.example.com" {
		t.Fatalf("persisted_origin after resume = %q, want https://staging.example.com", snap.PersistedOrigin)
	}

	// mail test works again after resume.
	expect(t, exitOK, "mail", "test", "--data", dir)
	if len(srv.Messages()) != 2 {
		t.Fatalf("expected 2 SMTP messages after resume, got %d", len(srv.Messages()))
	}

	// Explicit pause at the same origin.
	out = expect(t, exitOK, "outbound", "pause", "--reason", "same-origin backup restore", "--json", "--data", dir, fixedNow)
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatalf("unmarshal explicit pause: %v", err)
	}
	if !snap.OutboundPaused || snap.PausedReason != "same-origin backup restore" {
		t.Fatalf("explicit pause = %+v", snap)
	}
}

func TestServeRestoreFlagPausesOutboundAndHoldsMailAndGoogle(t *testing.T) {
	smtpSrv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "test-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer smtpSrv.Close()

	fg := useFakeGoogle(t)
	dir := fixtureWithMail(t, smtpSrv.Port())
	if err := os.WriteFile(filepath.Join(dir, "secrets", "google_client_secret"), []byte("secret-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	appendConfig(t, dir, "\n[calendar.google]\nclient_id = \"client-1\"\nclient_secret_file = \"secrets/google_client_secret\"\nbusy = [\"primary\"]\nwrite = \"primary\"\n")
	expect(t, exitOK, "connect", "google", "--data", dir)

	// Start serve with restoreFlag=true at the same origin.
	_, stderr, stop := runTestServer(t, dir, true, fixtureTime, 10*time.Second, 0)

	// Book via CLI while paused: should queue both mail and Google write-back
	// without delivering either.
	expect(t, exitOK, "book", "intro-call", "2027-03-12T14:00:00Z",
		"--name", "Ann", "--email", "ann@example.com", "--data", dir, fixedNow)

	if err := stop(); err != nil {
		t.Fatalf("serve shutdown: %v", err)
	}
	if !strings.Contains(stderr.String(), "outbound delivery is paused") {
		t.Errorf("serve stderr missing paused notice:\n%s", stderr.String())
	}
	if len(smtpSrv.Messages()) != 0 {
		t.Fatalf("expected 0 SMTP messages while in restore mode, got %d", len(smtpSrv.Messages()))
	}
	if len(fg.Events("primary")) != 0 {
		t.Fatalf("expected 0 Google writes while in restore mode, got %d", len(fg.Events("primary")))
	}

	// Status should show both pending mail and pending calendar write.
	out := expect(t, exitOK, "outbound", "status", "--json", "--data", dir, fixedNow)
	var snap jsonOutboundStatus
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	if !snap.OutboundPaused || snap.PendingMail != 1 || snap.PendingCalendarWrites != 1 {
		t.Fatalf("unexpected restore status: %+v", snap)
	}

	// Resume and sync -> Google write-back executes.
	expect(t, exitOK, "outbound", "resume", "--data", dir, fixedNow)
	expect(t, exitOK, "sync", "--data", dir, fixedNow)
	if len(fg.Events("primary")) != 1 {
		t.Fatalf("expected 1 Google event after resume + sync, got %d", len(fg.Events("primary")))
	}
}
