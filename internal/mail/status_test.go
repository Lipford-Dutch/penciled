package mail_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

func TestJobStatusEmailsAndOutboundPauseGating(t *testing.T) {
	ctx := t.Context()
	smtpSrv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer smtpSrv.Close()

	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "data"))); err != nil {
		t.Fatal(err)
	}
	makeVisit(t, dir, "estimate-visit")
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secrets", "smtp_password"), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`[business]
name = "Fixture Plumbing"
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
`, smtpSrv.Port())
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	now := time.Date(2027, 3, 10, 9, 0, 0, 0, time.UTC)
	notif := mail.NewNotifier(dir, st)
	notif.Clock = func() time.Time { return now }

	svc := &booking.Service{
		DataDir:     dir,
		Store:       st,
		Notifiers:   []booking.Notifier{notif},
		AsyncNotify: true,
	}

	slot := time.Date(2027, 3, 12, 13, 0, 0, 0, time.UTC) // 08:00 in New York
	b, err := svc.Book(ctx, booking.Request{
		Type:  "estimate-visit",
		Start: slot,
		Name:  "Ann Customer",
		Email: "ann@example.com",
		Phone: "555 123 4567", Street: "1 Main St", City: "Town", PostalCode: "32101",
	}, now)
	if err != nil {
		t.Fatalf("Book: %v", err)
	}
	// Drain confirmation email first.
	if _, err := notif.ProcessPending(ctx, 10); err != nil {
		t.Fatalf("ProcessPending confirmation: %v", err)
	}
	baseCount := len(smtpSrv.Messages())
	now = time.Date(2027, 3, 12, 12, 0, 0, 0, time.UTC) // the visit's day

	// Pause outbound delivery: "On the way" must enqueue but NOT send.
	if _, err := st.PauseOutbound(ctx, "restore test", now); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SendOnTheWay(ctx, b.ID, "About 15 minutes out", now.Add(time.Minute)); err != nil {
		t.Fatalf("SendOnTheWay while paused: %v", err)
	}
	if n, err := notif.ProcessPending(ctx, 10); err != nil || n != 0 {
		t.Fatalf("ProcessPending while paused = %d, %v; want 0", n, err)
	}
	if got := len(smtpSrv.Messages()) - baseCount; got != 0 {
		t.Fatalf("sent %d emails while outbound_paused, want 0", got)
	}

	// Duplicate send while paused returns ErrAlreadySent and queues nothing else.
	if _, err := svc.SendOnTheWay(ctx, b.ID, "Second try", now.Add(2*time.Minute)); !errors.Is(err, booking.ErrAlreadySent) {
		t.Fatalf("duplicate SendOnTheWay = %v, want ErrAlreadySent", err)
	}

	// Resume outbound delivery: held "On the way" email now sends to visitor only.
	if _, err := st.ResumeOutbound(ctx, "test", now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	now = now.Add(4 * time.Minute) // past the hold
	if n, err := notif.ProcessPending(ctx, 10); err != nil || n != 1 {
		t.Fatalf("ProcessPending after resume = %d, %v; want 1", n, err)
	}
	msgs := smtpSrv.Messages()[baseCount:]
	if len(msgs) != 1 {
		t.Fatalf("expected 1 visitor-only email for on_the_way, got %d", len(msgs))
	}
	if len(msgs[0].To) != 1 || msgs[0].To[0] != "ann@example.com" {
		t.Fatalf("unexpected recipient: %v", msgs[0].To)
	}
	raw := string(msgs[0].Raw)
	if !strings.Contains(raw, "On the way") || !strings.Contains(raw, "About 15 minutes out") {
		t.Fatalf("missing expected content in on_the_way email:\n%s", raw)
	}
	if strings.Contains(raw, "text/calendar") {
		t.Fatalf("status email should not attach an .ics invite")
	}

	// Mark "Done" and deliver.
	afterOTW := len(smtpSrv.Messages())
	now = now.Add(time.Hour)
	if _, err := svc.MarkDone(ctx, b.ID, now); err != nil {
		t.Fatalf("MarkDone: %v", err)
	}
	if n, err := notif.ProcessPending(ctx, 10); err != nil || n != 0 {
		t.Fatalf("ProcessPending inside the hold = %d, %v; want 0", n, err)
	}
	now = now.Add(booking.StatusHold)
	if n, err := notif.ProcessPending(ctx, 10); err != nil || n != 1 {
		t.Fatalf("ProcessPending done = %d, %v; want 1", n, err)
	}
	msgs = smtpSrv.Messages()[afterOTW:]
	if len(msgs) != 1 || msgs[0].To[0] != "ann@example.com" {
		t.Fatalf("expected 1 visitor-only done email, got %+v", msgs)
	}
	if !strings.Contains(string(msgs[0].Raw), "complete") {
		t.Fatalf("done email missing completion wording:\n%s", string(msgs[0].Raw))
	}

	// Verify mail_log recorded both status kinds.
	logs, err := st.MailLogs(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	seenOTW, seenDone := false, false
	for _, l := range logs {
		if l.Kind == store.MailKindOnTheWay && l.Status == store.MailStatusSent && l.RecipientRole == store.MailRoleVisitor {
			seenOTW = true
		}
		if l.Kind == store.MailKindCompleted && l.Status == store.MailStatusSent && l.RecipientRole == store.MailRoleVisitor {
			seenDone = true
		}
	}
	if !seenOTW || !seenDone {
		t.Fatalf("mail_log missing status records: %+v", logs)
	}
}

// makeVisit turns the event type slug in dir into a visit (needs_address).
func makeVisit(t *testing.T, dir, slug string) {
	t.Helper()
	p := filepath.Join(dir, "types", slug+".toml")
	old, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, append([]byte("needs_address = true\n"), old...), 0o644); err != nil {
		t.Fatal(err)
	}
}
