package mail_test

import (
	"bytes"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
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

// withReminders adds reminders and questions to the fixture's intro-call.
func withReminders(t *testing.T, dir, extra string) {
	t.Helper()
	path := filepath.Join(dir, "types", "intro-call.toml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(body), "[hours]", extra+"\n[hours]", 1)
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

type reminderEnv struct {
	srv   *fakesmtp.Server
	st    *store.Store
	svc   *booking.Service
	mn    *mail.Notifier
	now   time.Time
	start time.Time
}

func (e *reminderEnv) at(t time.Time) { e.now = t }

// newReminderEnv books nothing yet. Intro-call has 24h and 2h reminders;
// the clock starts 3 days before a 14:00 UTC booking slot.
func newReminderEnv(t *testing.T) *reminderEnv {
	t.Helper()
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	dir, st, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
	withReminders(t, dir, `reminders = ["2h", "24h"]

[[question]]
id = "gate"
label = "Gate code"
kind = "text"
`)
	e := &reminderEnv{srv: srv, st: st, svc: svc,
		now:   time.Date(2027, 3, 9, 12, 0, 0, 0, time.UTC),
		start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)}
	e.mn = &mail.Notifier{DataDir: dir, Store: st, Clock: func() time.Time { return e.now }}
	svc.Notifiers = []booking.Notifier{e.mn}
	svc.AsyncNotify = true // as serve runs it: the worker sends
	return e
}

func (e *reminderEnv) book(t *testing.T) booking.Booking {
	t.Helper()
	b, err := e.svc.Book(context.Background(), booking.Request{
		Type: "intro-call", Start: e.start, Name: "Ann Avery", Email: "ann@example.com",
		Answers: map[string]string{"gate": "4321"},
	}, e.now)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (e *reminderEnv) reminders(t *testing.T, id int64) []store.Reminder {
	t.Helper()
	rs, err := e.st.Reminders(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// sentReminders lists the subjects of reminder mails the server got.
func (e *reminderEnv) sentReminders() []string {
	var out []string
	for _, m := range e.srv.Messages() {
		msg, err := netmail.ReadMessage(bytes.NewReader(m.Raw))
		if err != nil {
			continue
		}
		subj, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
		if strings.HasPrefix(subj, "Reminder:") {
			out = append(out, subj)
		}
	}
	return out
}

func (e *reminderEnv) process(t *testing.T) {
	t.Helper()
	if _, err := e.mn.ProcessReminders(context.Background(), 20); err != nil {
		t.Fatal(err)
	}
}

func statuses(rs []store.Reminder) map[time.Duration]string {
	out := map[time.Duration]string{}
	for _, r := range rs {
		out[r.Lead] = r.Status
	}
	return out
}

func TestRemindersScheduledAndSentOnce(t *testing.T) {
	e := newReminderEnv(t)
	b := e.book(t)
	rs := e.reminders(t, b.ID)
	if len(rs) != 2 {
		t.Fatalf("reminders = %+v, want 24h and 2h", rs)
	}
	for _, r := range rs {
		if r.Status != store.ReminderPending || !r.BookingStart.Equal(e.start) || !r.DueAt.Equal(e.start.Add(-r.Lead)) {
			t.Fatalf("reminder %+v", r)
		}
	}

	// Nothing is due yet.
	e.process(t)
	if got := e.sentReminders(); len(got) != 0 {
		t.Fatalf("sent early: %v", got)
	}

	// 24h before: one reminder, and only once however often the worker runs
	// (a restart is just another run).
	e.at(e.start.Add(-24 * time.Hour))
	e.process(t)
	e.process(t)
	if got := e.sentReminders(); len(got) != 1 || got[0] != "Reminder: Intro call on Friday, March 12, 2027" {
		t.Fatalf("after 24h mark: %v", got)
	}
	if st := statuses(e.reminders(t, b.ID)); st[24*time.Hour] != store.ReminderSent || st[2*time.Hour] != store.ReminderPending {
		t.Fatalf("statuses %v", st)
	}

	// Scheduling again (as a retried transaction might) makes no new row and
	// never resends.
	if err := e.st.WithTx(context.Background(), func(tx *store.Tx) error {
		return tx.ScheduleReminders(context.Background(), b.ID, e.start, []time.Duration{24 * time.Hour}, e.now.Add(-48*time.Hour))
	}); err != nil {
		t.Fatal(err)
	}
	if rs := e.reminders(t, b.ID); len(rs) != 2 {
		t.Fatalf("rescheduling made rows: %+v", rs)
	}

	e.at(e.start.Add(-2 * time.Hour))
	e.process(t)
	e.at(e.start.Add(-time.Hour))
	e.process(t)
	if got := e.sentReminders(); len(got) != 2 {
		t.Fatalf("after 2h mark: %v", got)
	}

	// The reminder is to the visitor only, with change links and no invite.
	var last fakesmtp.Message
	for _, m := range e.srv.Messages() {
		if bytes.Contains(m.Raw, []byte("Subject: Reminder")) {
			last = m
		}
	}
	if len(last.To) != 1 || last.To[0] != "ann@example.com" {
		t.Fatalf("reminder to %v", last.To)
	}
	text := plainText(t, last.Raw)
	for _, want := range []string{"Your booking is coming up", "9:00 AM to 9:30 AM on Friday, March 12, 2027 (Eastern Time (New York))",
		"https://book.example.com/b/" + b.RescheduleToken, "https://book.example.com/b/" + b.CancelToken} {
		if !strings.Contains(text, want) {
			t.Errorf("reminder text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "4321") {
		t.Errorf("visitor reminder repeats the intake answers:\n%s", text)
	}
	if bytes.Contains(last.Raw, []byte("text/calendar")) {
		t.Error("reminder carries a calendar invite")
	}
}

func plainText(t *testing.T, raw []byte) string {
	t.Helper()
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		p, err := mr.NextPart()
		if err != nil {
			t.Fatalf("no text/plain part: %v", err)
		}
		if strings.HasPrefix(p.Header.Get("Content-Type"), "text/plain") {
			var r io.Reader = p
			if p.Header.Get("Content-Transfer-Encoding") == "quoted-printable" {
				r = quotedprintable.NewReader(p)
			}
			b, _ := io.ReadAll(r)
			return string(b)
		}
	}
}

func TestRemindersCancelledWithBooking(t *testing.T) {
	e := newReminderEnv(t)
	b := e.book(t)
	if _, err := e.svc.Cancel(context.Background(), booking.ByID(b.ID), e.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if st := statuses(e.reminders(t, b.ID)); st[24*time.Hour] != store.ReminderCancelled || st[2*time.Hour] != store.ReminderCancelled {
		t.Fatalf("after cancel: %v", st)
	}
	e.at(e.start.Add(-time.Hour))
	e.process(t)
	if got := e.sentReminders(); len(got) != 0 {
		t.Fatalf("reminder for a cancelled booking: %v", got)
	}
}

func TestRemindersFollowReschedule(t *testing.T) {
	e := newReminderEnv(t)
	b := e.book(t)
	moved := e.start.Add(-24 * time.Hour) // Thursday, same hour
	if _, err := e.svc.RescheduleMeeting(context.Background(), booking.ByID(b.ID), moved, e.now.Add(time.Hour), 0, nil); err != nil {
		t.Fatal(err)
	}
	var oldN, newN int
	for _, r := range e.reminders(t, b.ID) {
		switch {
		case r.BookingStart.Equal(e.start):
			oldN++
			if r.Status != store.ReminderCancelled {
				t.Errorf("old-time reminder %+v not cancelled", r)
			}
		case r.BookingStart.Equal(moved):
			newN++
			if r.Status != store.ReminderPending || !r.DueAt.Equal(moved.Add(-r.Lead)) {
				t.Errorf("new-time reminder %+v", r)
			}
		}
	}
	if oldN != 2 || newN != 2 {
		t.Fatalf("old %d new %d", oldN, newN)
	}

	// At the old 2h mark the booking has already happened: nothing goes out
	// for the old time. Only the new time's reminders were sent, once each.
	e.at(moved.Add(-24 * time.Hour))
	e.process(t)
	e.at(moved.Add(-2 * time.Hour))
	e.process(t)
	e.at(e.start.Add(-2 * time.Hour))
	e.process(t)
	got := e.sentReminders()
	if len(got) != 2 || got[0] != "Reminder: Intro call on Thursday, March 11, 2027" {
		t.Fatalf("sent %v", got)
	}

	// Moving back to the first time brings its cancelled reminders back,
	// without new rows.
	e.at(moved.Add(-90 * time.Minute))
	if _, err := e.svc.RescheduleMeeting(context.Background(), booking.ByID(b.ID), e.start, e.now, 0, nil); err != nil {
		t.Fatal(err)
	}
	if rs := e.reminders(t, b.ID); len(rs) != 4 {
		t.Fatalf("rows after moving back: %+v", rs)
	}
}

func TestRemindersStayQueuedWhilePausedAndSkipStale(t *testing.T) {
	e := newReminderEnv(t)
	ctx := context.Background()
	b := e.book(t)
	if _, err := e.st.PauseOutbound(ctx, "restored backup", e.now); err != nil {
		t.Fatal(err)
	}

	// Both reminders come due while paused: nothing is sent or used up.
	e.at(e.start.Add(-90 * time.Minute))
	if n, err := e.mn.ProcessReminders(ctx, 20); err != nil || n != 0 {
		t.Fatalf("paused ProcessReminders = %d, %v", n, err)
	}
	if got := e.sentReminders(); len(got) != 0 {
		t.Fatalf("sent while paused: %v", got)
	}
	if st := statuses(e.reminders(t, b.ID)); st[24*time.Hour] != store.ReminderPending || st[2*time.Hour] != store.ReminderPending {
		t.Fatalf("paused statuses %v", st)
	}

	// Resumed before the start: only the nearest reminder goes out.
	if _, err := e.st.ResumeOutbound(ctx, "https://book.example.com", e.now); err != nil {
		t.Fatal(err)
	}
	e.process(t)
	if got := e.sentReminders(); len(got) != 1 {
		t.Fatalf("after resume: %v", got)
	}
	if st := statuses(e.reminders(t, b.ID)); st[24*time.Hour] != store.ReminderSkipped || st[2*time.Hour] != store.ReminderSent {
		t.Fatalf("after resume statuses %v", st)
	}
}

func TestRemindersSkippedWhenResumedAfterStart(t *testing.T) {
	e := newReminderEnv(t)
	ctx := context.Background()
	b := e.book(t)
	if _, err := e.st.PauseOutbound(ctx, "restored backup", e.now); err != nil {
		t.Fatal(err)
	}
	e.at(e.start.Add(10 * time.Minute))
	if _, err := e.st.ResumeOutbound(ctx, "https://book.example.com", e.now); err != nil {
		t.Fatal(err)
	}
	e.process(t)
	if got := e.sentReminders(); len(got) != 0 {
		t.Fatalf("stale reminder sent after resume: %v", got)
	}
	for _, r := range e.reminders(t, b.ID) {
		if r.Status != store.ReminderSkipped {
			t.Fatalf("reminder %+v, want skipped", r)
		}
	}
}

func TestRemindersNotQueuedWhenAlreadyDue(t *testing.T) {
	e := newReminderEnv(t)
	e.now = e.start.Add(-5 * time.Hour) // the 24h mark has passed; the 2h one has not
	b := e.book(t)
	rs := e.reminders(t, b.ID)
	if len(rs) != 1 || rs[0].Lead != 2*time.Hour {
		t.Fatalf("reminders = %+v, want only 2h", rs)
	}
}

func TestStuckReminderIsNeverResent(t *testing.T) {
	e := newReminderEnv(t)
	ctx := context.Background()
	b := e.book(t)
	e.at(e.start.Add(-24 * time.Hour))
	rs := e.reminders(t, b.ID)
	// A worker claimed it and stopped mid-send.
	if ok, err := e.st.ClaimReminder(ctx, rs[0].ID, e.now); err != nil || !ok {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	if ok, _ := e.st.ClaimReminder(ctx, rs[0].ID, e.now); ok {
		t.Fatal("claimed twice")
	}
	e.at(e.now.Add(15 * time.Minute))
	e.process(t)
	if got := e.sentReminders(); len(got) != 0 {
		t.Fatalf("stuck reminder resent: %v", got)
	}
	if st := statuses(e.reminders(t, b.ID)); st[24*time.Hour] != store.ReminderFailed {
		t.Fatalf("stuck status %v", st)
	}
}

func TestRemindersNeedMail(t *testing.T) {
	e := newReminderEnv(t)
	// With mail off, booking queues no reminders.
	dir := e.mn.DataDir
	cfg, _ := os.ReadFile(filepath.Join(dir, "config.toml"))
	off := strings.Split(string(cfg), "[mail]")[0]
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(off), 0o644); err != nil {
		t.Fatal(err)
	}
	b := e.book(t)
	if rs := e.reminders(t, b.ID); len(rs) != 0 {
		t.Fatalf("reminders with mail off: %+v", rs)
	}
}

func TestOwnerMailListsAnswers(t *testing.T) {
	b := booking.Booking{
		ID: 1, EventType: "intro-call", Kind: "exact", Name: "Ann", Email: "ann@example.com",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC), End: time.Date(2027, 3, 12, 14, 30, 0, 0, time.UTC),
		TimeZone: "America/New_York",
		Answers:  []booking.Answer{{QuestionID: "gate", Label: "Gate code", Kind: "text", Value: "<4321>"}},
	}
	in := mail.RenderInput{Kind: mail.KindConfirmation, Role: mail.RoleOwner, Booking: b, EventName: "Intro call",
		BusinessName: "Fixture", BusinessZone: "America/New_York"}
	r, err := mail.Render(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "Gate code: <4321>") || !strings.Contains(r.HTML, "Gate code:</span> &lt;4321&gt;") {
		t.Fatalf("owner mail lacks the answer:\n%s\n%s", r.Text, r.HTML)
	}
	in.Role = mail.RoleVisitor
	if r, _ = mail.Render(in); strings.Contains(r.Text, "4321") {
		t.Fatalf("visitor mail repeats the answer:\n%s", r.Text)
	}
}

func TestDarkModeStatusColor(t *testing.T) {
	b := booking.Booking{
		ID: 1, EventType: "intro-call", Kind: "exact", Name: "Ann", Email: "ann@example.com",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC), End: time.Date(2027, 3, 12, 14, 30, 0, 0, time.UTC),
		TimeZone: "America/New_York",
	}
	for _, tc := range []struct {
		kind        mail.Kind
		light, dark string
	}{
		{mail.KindConfirmation, "#2a6936", "#6fcf87"},
		{mail.KindCancellation, "#525b66", "#9ba4ae"},
		{mail.KindOnTheWay, "#0c6b7d", "#5cc8dc"},
		{mail.KindCompleted, "#2a6936", "#6fcf87"},
	} {
		r, err := mail.Render(mail.RenderInput{
			Kind: tc.kind, Role: mail.RoleVisitor, Booking: b, EventName: "Intro call",
			BusinessName: "Fixture", BusinessZone: "America/New_York",
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.kind, err)
		}
		if strings.Contains(r.HTML, "ZgotmplZ") {
			t.Errorf("%s: template escaping error in HTML", tc.kind)
		}
		if !strings.Contains(r.HTML, `<strong class="status">`) {
			t.Errorf("%s: status word does not use .status class", tc.kind)
		}
		if strings.Contains(r.HTML, `<strong style=`) {
			t.Errorf("%s: status word still has inline style", tc.kind)
		}
		if !strings.Contains(r.HTML, ".status { color: "+tc.light+"; }") {
			t.Errorf("%s: missing light status color %s", tc.kind, tc.light)
		}
		if !strings.Contains(r.HTML, ".status { color: "+tc.dark+" !important; }") {
			t.Errorf("%s: missing dark status color %s", tc.kind, tc.dark)
		}
	}
}

func TestLockedReminderOmitsLinksAndShowsContact(t *testing.T) {
	e := newReminderEnv(t)
	// Add cancel_cutoff = "12h" to intro-call and business phone/email to config.toml.
	typePath := filepath.Join(e.mn.DataDir, "types", "intro-call.toml")
	rawType, err := os.ReadFile(typePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(typePath, append([]byte("cancel_cutoff = \"12h\"\n"), rawType...), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(e.mn.DataDir, "config.toml")
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	updatedCfg := strings.Replace(string(rawCfg),
		`name = "Fixture Plumbing"`,
		"name = \"Fixture Plumbing\"\nphone = \"555 123 4567\"\nemail = \"shop@example.com\"", 1)
	if updatedCfg == string(rawCfg) {
		t.Fatalf("did not find business name in config.toml:\n%s", rawCfg)
	}
	if err := os.WriteFile(cfgPath, []byte(updatedCfg), 0o644); err != nil {
		t.Fatal(err)
	}

	reminderBodies := func() []string {
		var out []string
		for _, m := range e.srv.Messages() {
			msg, err := netmail.ReadMessage(bytes.NewReader(m.Raw))
			if err != nil {
				continue
			}
			subj, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
			if strings.HasPrefix(subj, "Reminder:") {
				// Unwrap quoted-printable soft line breaks so token checks work.
				body := strings.ReplaceAll(string(m.Raw), "=\r\n", "")
				out = append(out, body)
			}
		}
		return out
	}

	b := e.book(t)

	// 24h reminder is outside the 12h cutoff: keeps cancel/reschedule links.
	e.at(e.start.Add(-24 * time.Hour))
	e.process(t)
	sent := reminderBodies()
	if len(sent) != 1 {
		t.Fatalf("24h sent = %d, want 1", len(sent))
	}
	if !strings.Contains(sent[0], b.RescheduleToken) || !strings.Contains(sent[0], b.CancelToken) {
		t.Errorf("24h reminder outside cutoff lacks change links:\n%s", sent[0])
	}

	// 2h reminder is inside the 12h cutoff: drops links and shows business contact.
	e.at(e.start.Add(-2 * time.Hour))
	e.process(t)
	sent = reminderBodies()
	if len(sent) != 2 {
		t.Fatalf("2h sent = %d, want 2", len(sent))
	}
	locked := sent[1]
	if strings.Contains(locked, b.RescheduleToken) || strings.Contains(locked, b.CancelToken) || strings.Contains(locked, "/b/") {
		t.Errorf("locked reminder still contains change links:\n%s", locked)
	}
	if !strings.Contains(locked, "555 123 4567") || !strings.Contains(locked, "shop@example.com") {
		t.Errorf("locked reminder missing business contact:\n%s", locked)
	}
}
