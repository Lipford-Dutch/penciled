package mail_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

func setupMeetMailEnv(t *testing.T) (string, *store.Store, *fakesmtp.Server, *mail.Notifier, *time.Time) {
	t.Helper()
	return setupMeetMailEnvWith(t, fakesmtp.Options{})
}

func setupMeetMailEnvWith(t *testing.T, opts fakesmtp.Options) (string, *store.Store, *fakesmtp.Server, *mail.Notifier, *time.Time) {
	t.Helper()
	opts.Username, opts.Password = "shop", "secret-pass"
	smtpSrv, err := fakesmtp.Start(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { smtpSrv.Close() })
	dir, st, _ := setupMailFixture(t, smtpSrv.Port(), "Acme Studio")
	if err := os.WriteFile(filepath.Join(dir, "types", "meet-call.toml"), []byte(`
name = "Meet call"
kind = "exact"
length = "30m"
minimum_notice = "0m"
how_far_ahead = "30d"
enabled = true

[[meeting]]
method = "google_meet"

[hours]
fri = ["09:00-17:00"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 3, 12, 12, 0, 0, 0, time.UTC)
	n := mail.NewNotifier(dir, st)
	n.Clock = func() time.Time { return now }
	return dir, st, smtpSrv, n, &now
}

func TestGoogleMeetConfirmationWaitsThenSendsFollowUpLink(t *testing.T) {
	ctx := context.Background()
	dir, st, smtpSrv, n, now := setupMeetMailEnv(t)

	svc := &booking.Service{DataDir: dir, Store: st, AsyncNotify: true}
	svc.Notifiers = append(svc.Notifiers, n)

	start := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	b, err := svc.Book(ctx, booking.Request{
		Type:    "meet-call",
		Start:   start,
		Name:    "Ann Avery",
		Email:   "ann@example.com",
		Meeting: config.MethodGoogleMeet,
	}, *now)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate pending Google Calendar write-back waiting to create the Meet link.
	if err := st.PutCalendarEvent(ctx, store.CalendarEvent{
		BookingID:  b.ID,
		Provider:   "google",
		CalendarID: "primary",
		EventID:    "penciled1t1",
		State:      store.EventPending,
	}); err != nil {
		t.Fatal(err)
	}

	// Within the 60s wait window, confirmation is deferred (not sent, not failed).
	if _, err := n.ProcessPending(ctx, 20); err != nil {
		t.Fatal(err)
	}
	if got := len(smtpSrv.Messages()); got != 0 {
		t.Fatalf("sent %d messages during wait window, want 0", got)
	}

	// Still within 60s (at +30s): still waiting.
	*now = now.Add(30 * time.Second)
	if _, err := n.ProcessPending(ctx, 20); err != nil {
		t.Fatal(err)
	}
	if got := len(smtpSrv.Messages()); got != 0 {
		t.Fatalf("sent %d messages at +30s, want 0", got)
	}

	// After 60s: confirmation sends without the link ("on its way by email").
	*now = now.Add(31 * time.Second)
	if _, err := n.ProcessPending(ctx, 20); err != nil {
		t.Fatal(err)
	}
	msgs := smtpSrv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("sent %d messages after 60s, want 2 (visitor + owner)", len(msgs))
	}
	visitorConf := parseMIME(t, msgs[0].Raw)
	if !strings.Contains(visitorConf.Text, "Your Google Meet link is on its way by email") {
		t.Errorf("confirmation missing waiting message:\n%s", visitorConf.Text)
	}

	// Later, Google returns the Meet link and it is stored on the booking.
	*now = now.Add(2 * time.Minute)
	meetURL := "https://meet.google.com/abc-defg-hij"
	changed, err := st.SetBookingMeetingURL(ctx, b.ID, meetURL, true, *now)
	if err != nil || !changed {
		t.Fatalf("SetBookingMeetingURL = %v, %v", changed, err)
	}
	if _, err := n.ProcessPending(ctx, 20); err != nil {
		t.Fatal(err)
	}
	msgs = smtpSrv.Messages()
	if len(msgs) != 3 {
		t.Fatalf("total messages = %d, want 3 (2 confirmation + 1 follow-up)", len(msgs))
	}
	followUp := parseMIME(t, msgs[2].Raw)
	if !strings.Contains(string(msgs[2].Raw), "Subject: Your meeting link:") {
		t.Errorf("follow-up raw email missing 'Subject: Your meeting link:'")
	}
	if !strings.Contains(followUp.Text, meetURL) || !strings.Contains(followUp.HTML, meetURL) {
		t.Errorf("follow-up email missing %q:\ntext: %s\nhtml: %s", meetURL, followUp.Text, followUp.HTML)
	}
	if !strings.Contains(string(followUp.ICS), "URL:"+meetURL) || !strings.Contains(string(followUp.ICS), "LOCATION:"+meetURL) {
		t.Errorf("follow-up .ics missing Meet URL/LOCATION:\n%s", string(followUp.ICS))
	}
}

// The customer has the confirmation without the link, and only the owner's copy
// is tried again: the link must still reach the customer.
func TestMeetLinkFollowsWhileTheOwnersCopyFails(t *testing.T) {
	ctx := context.Background()
	dir, st, smtpSrv, n, now := setupMeetMailEnvWith(t, fakesmtp.Options{SlowRcpt: "owner@example.com", AcceptDelay: time.Hour})
	n.TotalTimeout = 200 * time.Millisecond
	svc := &booking.Service{DataDir: dir, Store: st, AsyncNotify: true, Notifiers: []booking.Notifier{n}}
	b, err := svc.Book(ctx, booking.Request{Type: "meet-call", Start: now.Add(2 * time.Hour), Name: "Ann Avery",
		Email: "ann@example.com", Meeting: config.MethodGoogleMeet}, *now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.ProcessPending(ctx, 20); err == nil {
		t.Fatal("the owner's copy did not fail")
	}
	if _, err := st.SetBookingMeetingURL(ctx, b.ID, "https://meet.google.com/abc-defg-hij", true, *now); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	_, _ = n.ProcessPending(ctx, 20)
	var subjects []string
	for _, m := range smtpSrv.Messages() {
		if m.To[0] == "ann@example.com" {
			subjects = append(subjects, string(m.Raw))
		}
	}
	if len(subjects) != 2 || !strings.Contains(subjects[1], "Subject: Your meeting link:") {
		t.Errorf("%d emails to the customer, want the confirmation and the link", len(subjects))
	}
}

func TestGoogleMeetLinkArrivesBeforeTimeoutSendsSingleConfirmation(t *testing.T) {
	ctx := context.Background()
	dir, st, smtpSrv, n, now := setupMeetMailEnv(t)

	svc := &booking.Service{DataDir: dir, Store: st, AsyncNotify: true}
	svc.Notifiers = append(svc.Notifiers, n)

	start := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	b, err := svc.Book(ctx, booking.Request{
		Type:    "meet-call",
		Start:   start,
		Name:    "Ann Avery",
		Email:   "ann@example.com",
		Meeting: config.MethodGoogleMeet,
	}, *now)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutCalendarEvent(ctx, store.CalendarEvent{
		BookingID:  b.ID,
		Provider:   "google",
		CalendarID: "primary",
		EventID:    "penciled1t1",
		State:      store.EventPending,
	}); err != nil {
		t.Fatal(err)
	}

	// First tick defers confirmation.
	if _, err := n.ProcessPending(ctx, 20); err != nil {
		t.Fatal(err)
	}
	if len(smtpSrv.Messages()) != 0 {
		t.Fatalf("expected confirmation to wait")
	}

	// Link arrives 2 seconds later: confirmation is released immediately with the link, no second email.
	*now = now.Add(2 * time.Second)
	meetURL := "https://meet.google.com/xyz-uvwx-rst"
	if _, err := st.SetBookingMeetingURL(ctx, b.ID, meetURL, true, *now); err != nil {
		t.Fatal(err)
	}
	if _, err := n.ProcessPending(ctx, 20); err != nil {
		t.Fatal(err)
	}
	msgs := smtpSrv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("sent %d messages, want 2 (confirmation only, no follow-up)", len(msgs))
	}
	visitorConf := parseMIME(t, msgs[0].Raw)
	if !strings.Contains(visitorConf.Text, meetURL) || !strings.Contains(string(visitorConf.ICS), "URL:"+meetURL) {
		t.Errorf("confirmation missing Meet link:\ntext: %s\nics: %s", visitorConf.Text, string(visitorConf.ICS))
	}
}
