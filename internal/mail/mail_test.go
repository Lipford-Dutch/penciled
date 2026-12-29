package mail_test

import (
	"bytes"
	"context"
	"fmt"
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

	"github.com/emersion/go-ical"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

type parsedEmail struct {
	Header netmail.Header
	RawHdr string
	Text   string
	HTML   string
	ICS    []byte
	ICSHdr string
}

func parseMIME(t *testing.T, raw []byte) parsedEmail {
	t.Helper()
	hdrEnd := bytes.Index(raw, []byte("\r\n\r\n"))
	if hdrEnd < 0 {
		t.Fatalf("missing CRLF header separator in:\n%s", string(raw))
	}
	rawHdr := string(raw[:hdrEnd])

	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ReadMessage: %v\n%s", err, string(raw))
	}
	res := parsedEmail{Header: msg.Header, RawHdr: rawHdr}

	ct := msg.Header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(ct)
	if err != nil {
		t.Fatalf("ParseMediaType(%q): %v", ct, err)
	}
	if mediaType != "multipart/mixed" {
		t.Fatalf("top Content-Type = %q, want multipart/mixed", mediaType)
	}

	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("NextPart: %v", err)
		}
		pct := p.Header.Get("Content-Type")
		pmt, pparams, err := mime.ParseMediaType(pct)
		if err != nil {
			t.Fatalf("part ParseMediaType(%q): %v", pct, err)
		}
		switch pmt {
		case "multipart/alternative":
			ar := multipart.NewReader(p, pparams["boundary"])
			for {
				ap, err := ar.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("alt NextPart: %v", err)
				}
				body, err := io.ReadAll(quotedprintable.NewReader(ap))
				if err != nil {
					t.Fatalf("read qp alt part: %v", err)
				}
				amt, _, _ := mime.ParseMediaType(ap.Header.Get("Content-Type"))
				switch amt {
				case "text/plain":
					res.Text = string(body)
				case "text/html":
					res.HTML = string(body)
				}
			}
		case "text/calendar":
			body, err := io.ReadAll(quotedprintable.NewReader(p))
			if err != nil {
				t.Fatalf("read qp ics part: %v", err)
			}
			res.ICS = body
			res.ICSHdr = pct
		}
	}
	return res
}

func decodeICS(t *testing.T, data []byte) (*ical.Calendar, *ical.Event) {
	t.Helper()
	if !bytes.Contains(data, []byte("\r\n")) {
		t.Errorf("ICS does not use CRLF line endings")
	}
	cal, err := ical.NewDecoder(bytes.NewReader(data)).Decode()
	if err != nil {
		t.Fatalf("ical.Decode: %v\n%s", err, string(data))
	}
	events := cal.Events()
	if len(events) != 1 {
		t.Fatalf("expected 1 VEVENT, got %d", len(events))
	}
	return cal, &events[0]
}

func setupMailFixture(t *testing.T, port int, bizName string) (string, *store.Store, *booking.Service) {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "data"))); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	passFile := filepath.Join(dir, "secrets", "smtp_password")
	if err := os.WriteFile(passFile, []byte("secret-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(passFile, 0o600); err != nil {
		t.Fatal(err)
	}
	cfgText := fmt.Sprintf(`[business]
name = %q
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
`, bizName, port)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfgText), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := openMailService(t, dir)
	return dir, svc.Store, svc
}

func openMailService(t *testing.T, dir string) *booking.Service {
	t.Helper()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	return &booking.Service{
		DataDir:   dir,
		Store:     st,
		Notifiers: []booking.Notifier{mail.NewNotifier(dir, st)},
		Logf:      func(string, ...any) {},
	}
}

func TestMailAfterServiceRemoval(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	dir, st, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
	svc.AsyncNotify = true
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	b, err := svc.Book(t.Context(), booking.Request{
		Type: "intro-call", Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name: "Ann", Email: "ann@example.com",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "types", "intro-call.toml")); err != nil {
		t.Fatal(err)
	}
	if err := mail.NewNotifier(dir, st).Booked(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	b, err = svc.Cancel(t.Context(), booking.ByID(b.ID), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := mail.NewNotifier(dir, st).Cancelled(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	msgs := srv.Messages()
	if len(msgs) != 4 {
		t.Fatalf("got %d emails, want customer and owner confirmations and cancellations", len(msgs))
	}
	for _, msg := range msgs {
		m := parseMIME(t, msg.Raw)
		for _, part := range []string{m.Text, m.HTML, string(m.ICS)} {
			if strings.Contains(part, "intro-call") || strings.Contains(part, "Book again") || !strings.Contains(part, "Appointment") {
				t.Errorf("missing service name fallback or broken rebooking link in %s", m.Header.Get("Subject"))
			}
		}
		for _, part := range []string{m.Text, m.HTML} {
			if strings.Contains(part, "booked Appointment") || strings.Contains(part, "cancelled Appointment") {
				t.Error("missing service name used as a proper noun")
			}
		}
	}
}

func TestMissingServiceInEmailSentences(t *testing.T) {
	for _, tc := range []struct {
		kind mail.Kind
		role mail.Role
		want string
	}{
		{mail.KindConfirmation, mail.RoleOwner, "booked an appointment."},
		{mail.KindCancellation, mail.RoleOwner, "You cancelled the appointment for Ann"},
		{mail.KindReschedule, mail.RoleOwner, "You rescheduled the appointment for Ann"},
		{mail.KindOnTheWay, mail.RoleVisitor, "on the way for your appointment."},
		{mail.KindCompleted, mail.RoleVisitor, "Your appointment on"},
		{mail.KindMeetingLink, mail.RoleVisitor, "join your appointment with Fixture Plumbing."},
	} {
		rendered, err := mail.Render(mail.RenderInput{
			Kind: tc.kind, Role: tc.role, BusinessName: "Fixture Plumbing",
			Booking: booking.Booking{Name: "Ann", ChangedBy: booking.ChangedByOwner},
		})
		if err != nil || !strings.Contains(rendered.Text, tc.want) || !strings.Contains(rendered.HTML, tc.want) {
			t.Errorf("%s: want %q in text and HTML, err=%v", tc.kind, tc.want, err)
		}
	}
}

func TestFullLifecycleWindowAndExact(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{
		Username: "shop",
		Password: "secret-pass",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	_, st, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing & Heating")
	ctx := context.Background()
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

	// 1. Book an arrival window in Europe/London visitor zone with HTML-special note.
	// 2027-03-12T13:00:00Z is 08:00-10:00 EST (America/New_York) and 13:00-15:00 GMT (Europe/London).
	b, err := svc.Book(ctx, booking.Request{
		Type:     "estimate-visit",
		Start:    time.Date(2027, 3, 12, 13, 0, 0, 0, time.UTC),
		Name:     "Cal Cole",
		Email:    "cal@example.com",
		TimeZone: "Europe/London",
		Note:     "Side gate <script>alert(1)</script> & dog",
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	msgs := srv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("got %d messages after Book, want 2", len(msgs))
	}

	// Visitor confirmation.
	vis := parseMIME(t, msgs[0].Raw)
	if vis.Header.Get("Auto-Submitted") != "auto-generated" {
		t.Errorf("Auto-Submitted = %q", vis.Header.Get("Auto-Submitted"))
	}
	if !strings.HasSuffix(vis.Header.Get("Message-ID"), "@book.example.com>") {
		t.Errorf("Message-ID = %q", vis.Header.Get("Message-ID"))
	}
	if !strings.Contains(vis.Text, "We will arrive between 1:00 PM and 3:00 PM on Friday, March 12, 2027 (UK Time (London)).") {
		t.Errorf("visitor window text missing expected window:\n%s", vis.Text)
	}
	if !strings.Contains(vis.Text, "https://book.example.com/b/"+b.CancelToken) ||
		!strings.Contains(vis.Text, "https://book.example.com/b/"+b.RescheduleToken) {
		t.Errorf("visitor text missing cancel/reschedule links:\n%s", vis.Text)
	}
	if strings.Contains(vis.HTML, "<script>") {
		t.Errorf("HTML did not escape script tag:\n%s", vis.HTML)
	}
	if !strings.Contains(vis.HTML, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("HTML missing escaped note:\n%s", vis.HTML)
	}
	if !strings.Contains(vis.HTML, "prefers-color-scheme: dark") {
		t.Errorf("HTML missing dark-mode support")
	}

	cal, ev := decodeICS(t, vis.ICS)
	uid, _ := ev.Props.Text(ical.PropUID)
	wantUID := b.InviteUID
	if wantUID == "" || !strings.HasSuffix(wantUID, "@book.example.com") {
		t.Fatalf("unexpected booking InviteUID = %q", wantUID)
	}
	if uid != wantUID {
		t.Errorf("UID = %q, want %q", uid, wantUID)
	}
	if method, _ := cal.Props.Text(ical.PropMethod); method != "REQUEST" {
		t.Errorf("METHOD = %q, want REQUEST", method)
	}
	if seq := ev.Props.Get(ical.PropSequence).Value; seq != "0" {
		t.Errorf("SEQUENCE = %q, want 0", seq)
	}
	if status, _ := ev.Status(); status != ical.EventConfirmed {
		t.Errorf("STATUS = %q, want CONFIRMED", status)
	}
	if dtStart := ev.Props.Get(ical.PropDateTimeStart).Value; dtStart != "20270312T130000Z" {
		t.Errorf("DTSTART = %q", dtStart)
	}
	if dtEnd := ev.Props.Get(ical.PropDateTimeEnd).Value; dtEnd != "20270312T150000Z" {
		t.Errorf("DTEND = %q", dtEnd)
	}

	// Owner confirmation: business zone (America/New_York), leads with visitor, no cancel link.
	own := parseMIME(t, msgs[1].Raw)
	if !strings.Contains(own.Text, "Cal Cole (cal@example.com)") {
		t.Errorf("owner text should lead with visitor:\n%s", own.Text)
	}
	if !strings.Contains(own.Text, "between 8:00 AM and 10:00 AM on Friday, March 12, 2027 (Eastern Time (New York))") {
		t.Errorf("owner text should use business zone:\n%s", own.Text)
	}
	if strings.Contains(own.Text, "/b/") || strings.Contains(own.HTML, "/b/") {
		t.Errorf("owner mail must not contain cancel/reschedule links")
	}

	// 2. First reschedule -> SEQUENCE 1, same UID.
	b, err = svc.RescheduleMeeting(ctx, booking.ByID(b.ID), time.Date(2027, 3, 12, 15, 0, 0, 0, time.UTC), now.Add(time.Minute), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 3. Second reschedule -> SEQUENCE 2, same UID.
	b, err = svc.RescheduleMeeting(ctx, booking.ByID(b.ID), time.Date(2027, 3, 15, 12, 0, 0, 0, time.UTC), now.Add(2*time.Minute), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 4. Cancel -> SEQUENCE 3, same UID, METHOD:CANCEL, STATUS:CANCELLED.
	_, err = svc.Cancel(ctx, booking.ByID(b.ID), now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	msgs = srv.Messages()
	if len(msgs) != 8 {
		t.Fatalf("got %d total messages, want 8", len(msgs))
	}

	// Check sequence progression across confirmation (0), reschedule 1 (1), reschedule 2 (2), cancel (3).
	for i, wantSeq := range []string{"0", "1", "2", "3"} {
		for roleIdx := 0; roleIdx < 2; roleIdx++ {
			em := parseMIME(t, msgs[i*2+roleIdx].Raw)
			c, e := decodeICS(t, em.ICS)
			gotUID, _ := e.Props.Text(ical.PropUID)
			gotSeq := e.Props.Get(ical.PropSequence).Value
			gotMethod, _ := c.Props.Text(ical.PropMethod)
			if gotUID != wantUID {
				t.Errorf("event %d role %d UID = %q, want %q", i, roleIdx, gotUID, wantUID)
			}
			if gotSeq != wantSeq {
				t.Errorf("event %d role %d SEQUENCE = %q, want %q", i, roleIdx, gotSeq, wantSeq)
			}
			wantMethod := "REQUEST"
			if i == 3 {
				wantMethod = "CANCEL"
			}
			if gotMethod != wantMethod {
				t.Errorf("event %d role %d METHOD = %q, want %q", i, roleIdx, gotMethod, wantMethod)
			}
		}
	}

	// Check exact slot wording as well.
	_, err = svc.Book(ctx, booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Ann Avery",
		Email: "ann@example.com",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	exactVis := parseMIME(t, srv.Messages()[8].Raw)
	if !strings.Contains(exactVis.Text, "9:00 AM to 9:30 AM on Friday, March 12, 2027 (Eastern Time (New York))") {
		t.Errorf("exact slot text unexpected:\n%s", exactVis.Text)
	}

	// Mail log recorded all deliveries as sent.
	status, err := st.LatestMailStatus(ctx, []int64{b.ID})
	if err != nil || status[b.ID].Status != store.MailStatusSent {
		t.Errorf("LatestMailStatus = %+v, %v; want sent", status[b.ID], err)
	}
}

func TestHeaderInjection(t *testing.T) {
	// Visitor name attempting CRLF header injection must never add a Bcc header.
	raw, err := mail.BuildMIME(mail.Message{
		From:    netmail.Address{Name: "Shop", Address: "shop@example.com"},
		To:      netmail.Address{Name: "A\r\nBcc: x@example.com", Address: "a@example.com"},
		Subject: "Booking confirmed\r\nX-Injected: yes",
		Date:    time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC),
		BaseURL: "https://book.example.com",
		Text:    "hello",
		HTML:    "<p>hello</p>",
	})
	if err != nil {
		t.Fatalf("BuildMIME with injected display name: %v", err)
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	if bcc := msg.Header.Get("Bcc"); bcc != "" {
		t.Fatalf("Bcc header was injected: %q", bcc)
	}
	if x := msg.Header.Get("X-Injected"); x != "" {
		t.Fatalf("X-Injected header was injected: %q", x)
	}

	// Visitor email carrying a newline must be rejected outright.
	_, err = mail.BuildMIME(mail.Message{
		From:    netmail.Address{Address: "shop@example.com"},
		To:      netmail.Address{Name: "Ann", Address: "a@example.com\r\nBcc: x@example.com"},
		Subject: "Test",
		Date:    time.Now(),
		Text:    "hi",
	})
	if err == nil {
		t.Fatal("expected error for email containing CRLF, got nil")
	}

	// Also reject LF-only in email.
	if _, err := mail.FormatAddress(netmail.Address{Address: "a@example.com\nBcc: y@example.com"}); err == nil {
		t.Fatal("expected error for email containing LF, got nil")
	}
}

func TestNonASCIIHeadersAndBodies(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	_, _, svc := setupMailFixture(t, srv.Port(), "Boulangerie Étoile — Café")
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	_, err = svc.Book(context.Background(), booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Åsa Lindström",
		Email: "asa@example.com",
		Note:  "Crème brûlée & naïve café",
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	msgs := srv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2", len(msgs))
	}
	vis := parseMIME(t, msgs[0].Raw)
	dec := new(mime.WordDecoder)
	toDecoded, err := dec.DecodeHeader(vis.Header.Get("To"))
	if err != nil || !strings.Contains(toDecoded, "Åsa Lindström") {
		t.Errorf("decoded To = %q, %v", toDecoded, err)
	}
	if !strings.Contains(vis.Text, "Boulangerie Étoile — Café") || !strings.Contains(vis.Text, "Crème brûlée") {
		t.Errorf("plain body lost UTF-8:\n%s", vis.Text)
	}
	if !strings.Contains(vis.HTML, "Boulangerie Étoile — Café") || !strings.Contains(vis.HTML, "Crème brûlée") {
		t.Errorf("html body lost UTF-8:\n%s", vis.HTML)
	}
	_, ev := decodeICS(t, vis.ICS)
	summary, _ := ev.Props.Text(ical.PropSummary)
	if !strings.Contains(summary, "Boulangerie Étoile — Café") {
		t.Errorf("ICS SUMMARY = %q", summary)
	}
}

func TestServerDownRecordsFailureAndBookingStands(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{})
	if err != nil {
		t.Fatal(err)
	}
	port := srv.Port()
	srv.Close() // stopped before booking

	_, st, svc := setupMailFixture(t, port, "Fixture Plumbing")
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	b, err := svc.Book(context.Background(), booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Ann",
		Email: "ann@example.com",
	}, now)
	if err != nil {
		t.Fatalf("booking must succeed when SMTP is down, got %v", err)
	}
	status, err := st.LatestMailStatus(context.Background(), []int64{b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if status[b.ID].Status != store.MailStatusFailed || status[b.ID].Error == "" {
		t.Errorf("LatestMailStatus = %+v, want failed with error", status[b.ID])
	}
}

func TestSingleConnectionAndFailFast(t *testing.T) {
	// Success path: two messages (visitor + owner) go over one TCP connection.
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	_, _, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	if _, err := svc.Book(context.Background(), booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Ann",
		Email: "ann@example.com",
	}, now); err != nil {
		t.Fatal(err)
	}
	if len(srv.Messages()) != 2 {
		t.Fatalf("got %d messages, want 2", len(srv.Messages()))
	}
	if srv.DialCount() != 1 {
		t.Fatalf("DialCount = %d, want 1 (both messages should reuse one connection)", srv.DialCount())
	}

	// Failure path: server refuses auth -> Booked dials once and records both rows failed.
	badSrv, err := fakesmtp.Start(fakesmtp.Options{RefuseAuth: true})
	if err != nil {
		t.Fatal(err)
	}
	defer badSrv.Close()

	_, st2, svc2 := setupMailFixture(t, badSrv.Port(), "Fixture Plumbing")
	b2, err := svc2.Book(context.Background(), booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Ben",
		Email: "ben@example.com",
	}, now)
	if err != nil {
		t.Fatalf("Book should succeed on auth failure: %v", err)
	}
	if badSrv.DialCount() != 1 {
		t.Fatalf("DialCount on auth failure = %d, want 1 (must fail fast without a second dial)", badSrv.DialCount())
	}
	logs, err := st2.MailLogs(context.Background(), b2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 || logs[0].Status != store.MailStatusFailed || logs[1].Status != store.MailStatusFailed {
		t.Fatalf("mail_log = %+v, want 2 failed rows", logs)
	}
}

// A browser submits a textarea with "\r\n" line endings. A note of several
// lines must still give both mails, each with a valid invite.
func TestMultiLineNoteFromBrowserStillSendsMail(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	_, st, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
	ctx := context.Background()
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	b, err := svc.Book(ctx, booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Ann",
		Email: "ann@example.com",
		Note:  "Line 1\r\nLine 2\rLine 3\x00",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if b.Note != "Line 1\nLine 2\nLine 3" {
		t.Errorf("stored note = %q", b.Note)
	}
	msgs := srv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2 (visitor and owner)", len(msgs))
	}
	status, _ := st.LatestMailStatus(ctx, []int64{b.ID})
	if status[b.ID].Status != store.MailStatusSent {
		t.Errorf("mail status = %+v", status[b.ID])
	}
	_, ev := decodeICS(t, parseMIME(t, msgs[0].Raw).ICS)
	if desc, _ := ev.Props.Text(ical.PropDescription); !strings.Contains(desc, "Line 1\nLine 2\nLine 3") {
		t.Errorf("invite description = %q", desc)
	}

	// A note stored with "\r\n" by an earlier version still encodes.
	b.Note = "old\r\nnote"
	if _, err := mail.BuildICS(mail.ICSParams{Booking: b, EventName: "Intro call", BaseURL: "https://book.example.com",
		Organizer: netmail.Address{Address: "shop@example.com"}, Now: now, Description: "Note:\n" + b.Note}); err != nil {
		t.Errorf("BuildICS with a stored CRLF note: %v", err)
	}
}

// When the server refuses the visitor's address, the owner still gets their
// copy on the same session.
func TestRefusedVisitorStillNotifiesOwner(t *testing.T) {
	cases := map[string]fakesmtp.Options{
		"refused":                      {RefuseRcpt: "bad@example.com"},
		"refused, connection dropped":  {RefuseRcpt: "bad@example.com", DropAfterRcpt: true},
		"refused, RSET not understood": {RefuseRcpt: "bad@example.com", RefuseRset: true},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			opts.Username, opts.Password = "shop", "secret-pass"
			srv, err := fakesmtp.Start(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer srv.Close()
			_, _, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
			now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
			if _, err := svc.Book(context.Background(), booking.Request{
				Type:  "intro-call",
				Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
				Name:  "Bad",
				Email: "bad@example.com",
			}, now); err != nil {
				t.Fatal(err)
			}
			msgs := srv.Messages()
			if len(msgs) != 1 || len(msgs[0].To) != 1 || msgs[0].To[0] != "owner@example.com" {
				t.Fatalf("messages = %+v, want the owner's copy only", msgs)
			}
		})
	}
}

// A double quote cannot go into an invite's CN parameter. A visitor or a
// business with one in its name must still get both mails.
func TestQuoteInNameStillSendsMail(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	_, _, svc := setupMailFixture(t, srv.Port(), `Bob's "Best" Plumbing`)
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	if _, err := svc.Book(context.Background(), booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  `Ann "Annie" Smith; x=y, <z>`,
		Email: "ann@example.com",
	}, now); err != nil {
		t.Fatal(err)
	}
	msgs := srv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2", len(msgs))
	}
	_, ev := decodeICS(t, parseMIME(t, msgs[0].Raw).ICS)
	att := ev.Props.Get(ical.PropAttendee)
	if att == nil || att.Params.Get(ical.ParamCommonName) != `Ann 'Annie' Smith; x=y, <z>` || att.Value != "mailto:ann@example.com" {
		t.Errorf("attendee = %+v", att)
	}
}
