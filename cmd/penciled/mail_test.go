package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

func fixtureWithMail(t *testing.T, port int) string {
	t.Helper()
	dir := fixtureCopy(t)
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "secrets", "smtp_password")
	if err := os.WriteFile(p, []byte("test-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`[business]
name = "Fixture Plumbing & Heating"
time_zone = "America/New_York"

[server]
base_url = "https://book.example.com"

[mail]
host = "127.0.0.1"
port = %d
security = "none"
username = "shop"
password_file = "secrets/smtp_password"
from = "Fixture Plumbing <bookings@example.com>"
owner_to = "owner@example.com"
`, port)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCLICheckAndMailTest(t *testing.T) {
	// Without [mail]: check exits 0 and says mail: not configured.
	noMail := fixtureCopy(t)
	out := expect(t, exitOK, "check", "--data", noMail)
	if !strings.Contains(out, "mail: not configured") {
		t.Errorf("check without mail = %q", out)
	}
	expect(t, exitError, "mail", "test", "--data", noMail)
	expect(t, exitUsage, "mail")
	expect(t, exitUsage, "mail", "bogus")

	// With fake SMTP running: check and mail test succeed.
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "test-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	dir := fixtureWithMail(t, srv.Port())
	out = expect(t, exitOK, "check", "--data", dir)
	if !strings.Contains(out, "mail: ok") {
		t.Errorf("check with mail = %q", out)
	}

	out = expect(t, exitOK, "mail", "test", "--data", dir)
	if !strings.Contains(out, "owner@example.com") {
		t.Errorf("mail test default = %q", out)
	}
	out = expect(t, exitOK, "mail", "test", "other@example.com", "--data", dir)
	if !strings.Contains(out, "other@example.com") {
		t.Errorf("mail test explicit = %q", out)
	}
	if len(srv.Messages()) != 2 {
		t.Fatalf("expected 2 test messages, got %d", len(srv.Messages()))
	}

	// Book while SMTP is up -> bookings shows sent.
	expect(t, exitOK, "book", "intro-call", "2027-03-12T14:00:00Z",
		"--name", "Ann", "--email", "ann@example.com", "--data", dir, fixedNow)
	out = expect(t, exitOK, "bookings", "--data", dir, fixedNow)
	if !strings.Contains(out, "sent") {
		t.Errorf("bookings text should show sent:\n%s", out)
	}
	out = expect(t, exitOK, "bookings", "--json", "--data", dir, fixedNow)
	if !strings.Contains(out, `"mail": "sent"`) {
		t.Errorf("bookings json should show mail sent:\n%s", out)
	}

	// Stop SMTP -> check fails, booking still succeeds and bookings flags failed.
	srv.Close()
	expect(t, exitError, "check", "--data", dir)
	expect(t, exitOK, "book", "intro-call", "2027-03-12T15:00:00Z",
		"--name", "Ben", "--email", "ben@example.com", "--data", dir, fixedNow)
	out = expect(t, exitOK, "bookings", "--data", dir, fixedNow)
	if !strings.Contains(out, "failed (") {
		t.Errorf("bookings text should show failed with error:\n%s", out)
	}
	out = expect(t, exitOK, "bookings", "--json", "--data", dir, fixedNow)
	if !strings.Contains(out, `"mail": "failed"`) {
		t.Errorf("bookings json should show mail failed:\n%s", out)
	}
}
