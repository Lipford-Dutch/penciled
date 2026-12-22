package mail_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	netmail "net/mail"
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

func samplePNGBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReplyToHeaderAndFallbacks(t *testing.T) {
	now := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)

	runCase := func(t *testing.T, bizEmail, ownerTo string) (customerReplyTo, ownerReplyTo string) {
		t.Helper()
		dir := t.TempDir()
		srv, err := fakesmtp.Start(fakesmtp.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { srv.Close() })
		if err := os.MkdirAll(filepath.Join(dir, "types"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o700); err != nil {
			t.Fatal(err)
		}
		emailLine := ""
		if bizEmail != "" {
			emailLine = `email = "` + bizEmail + `"` + "\n"
		}
		cfg := `[business]
name = "Acme Studio"
time_zone = "UTC"
` + emailLine + `
[server]
base_url = "https://book.acme.test"

[mail]
host = "127.0.0.1"
port = ` + itoa(srv.Port()) + `
security = "none"
from = "Bookings <bookings@acme.test>"
owner_to = "` + ownerTo + `"
`
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		et := `name = "Intro call"
kind = "exact"
length = "30m"
step = "30m"
how_far_ahead = "30d"
[hours]
mon = ["09:00-17:00"]
tue = ["09:00-17:00"]
wed = ["09:00-17:00"]
thu = ["09:00-17:00"]
fri = ["09:00-17:00"]
`
		if err := os.WriteFile(filepath.Join(dir, "types", "intro-call.toml"), []byte(et), 0o644); err != nil {
			t.Fatal(err)
		}
		st, err := store.Open(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		n := mail.NewNotifier(dir, st)
		n.Clock = func() time.Time { return now }
		svc := &booking.Service{DataDir: dir, Store: st, Notifiers: []booking.Notifier{n}}
		_, err = svc.Book(context.Background(), booking.Request{
			Type:  "intro-call",
			Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
			Name:  "Ann",
			Email: "ann@example.com",
		}, now)
		if err != nil {
			t.Fatal(err)
		}
		msgs := srv.Messages()
		if len(msgs) != 2 {
			t.Fatalf("got %d messages, want 2", len(msgs))
		}
		for _, m := range msgs {
			parsed, err := netmail.ReadMessage(bytes.NewReader(m.Raw))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(m.To[0], "ann@example.com") {
				customerReplyTo = parsed.Header.Get("Reply-To")
			} else {
				ownerReplyTo = parsed.Header.Get("Reply-To")
			}
		}
		return customerReplyTo, ownerReplyTo
	}

	// 1. business.email wins over mail.owner_to.
	cust, own := runCase(t, "hello@acme.test", "owner@acme.test")
	if !strings.Contains(cust, "hello@acme.test") {
		t.Errorf("customer Reply-To = %q, want business.email hello@acme.test", cust)
	}
	if own != "" {
		t.Errorf("owner Reply-To = %q, want empty", own)
	}

	// 2. Empty business.email falls back to mail.owner_to.
	cust, _ = runCase(t, "", "owner@acme.test")
	if !strings.Contains(cust, "owner@acme.test") {
		t.Errorf("fallback customer Reply-To = %q, want owner_to owner@acme.test", cust)
	}

	// 3. BuildMIME with empty ReplyTo omits the header altogether.
	raw, err := mail.BuildMIME(mail.Message{
		From:    netmail.Address{Address: "bookings@acme.test"},
		To:      netmail.Address{Address: "ann@example.com"},
		Subject: "Test",
		Date:    now,
		Text:    "hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.Header.Get("Reply-To"); got != "" {
		t.Errorf("empty ReplyTo produced header %q, want none", got)
	}
}

func TestCustomerEmailFooterAndBrandContrast(t *testing.T) {
	b := booking.Booking{
		ID:              1,
		EventType:       "intro-call",
		Kind:            "exact",
		Start:           time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		End:             time.Date(2027, 3, 12, 14, 30, 0, 0, time.UTC),
		Name:            "Ann",
		Email:           "ann@example.com",
		TimeZone:        "UTC",
		CancelToken:     "ctok",
		RescheduleToken: "rtok",
		Meeting:         store.Meeting{Method: config.MethodVideo, URL: "https://meet.example.com/room"},
	}

	// Mid orange (#d9730d) passes CheckAccent and picks dark ink (#14181c) for button text.
	p := config.AccentPalette("#d9730d")
	r, err := mail.Render(mail.RenderInput{
		Kind:          mail.KindConfirmation,
		Role:          mail.RoleVisitor,
		Booking:       b,
		EventName:     "Intro call",
		BusinessName:  "Acme Studio",
		BusinessPhone: "555-0199",
		BusinessEmail: "hello@acme.test",
		BusinessZone:  "UTC",
		BaseURL:       "https://book.acme.test",
		Accent:        "#d9730d",
		LogoCID:       "penciled-logo",
		FooterText:    "Questions? Call or reply any time.\nMon-Fri 9-5",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Footer contents in plain text.
	for _, want := range []string{"Acme Studio", "Phone: 555-0199", "Email: hello@acme.test", "Questions? Call or reply any time."} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("plain text missing %q:\n%s", want, r.Text)
		}
	}
	// Footer, accent, contrast button text, heading rule, and CID logo in HTML.
	for _, want := range []string{
		"Acme Studio",
		"555-0199",
		"mailto:hello@acme.test",
		"Questions? Call or reply any time.",
		"border-bottom: 2px solid " + p.Light.Brand,
		"background-color: " + p.Light.Brand + "; color: " + p.Light.OnBrand,
		"background-color: " + p.Dark.Brand + " !important; color: " + p.Dark.OnBrand,
		`src="cid:penciled-logo"`,
	} {
		if !strings.Contains(r.HTML, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
	if config.ContrastRatio(p.Light.Brand, p.Light.OnBrand) < 4.5 {
		t.Errorf("light button contrast below 4.5:1")
	}

	// MIME embeds the logo as multipart/related inline image with matching Content-ID.
	pngBytes := samplePNGBytes(t)
	raw, err := mail.BuildMIME(mail.Message{
		From:     netmail.Address{Address: "bookings@acme.test"},
		To:       netmail.Address{Address: "ann@example.com"},
		Subject:  r.Subject,
		Date:     time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC),
		BaseURL:  "https://book.acme.test",
		Text:     r.Text,
		HTML:     r.HTML,
		Logo:     pngBytes,
		LogoType: "image/png",
		LogoCID:  "penciled-logo",
	})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	ar := multipart.NewReader(msg.Body, params["boundary"])
	foundRelated := false
	foundLogo := false
	for {
		p, err := ar.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		mt, mp, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		if mt == "multipart/related" {
			foundRelated = true
			rr := multipart.NewReader(p, mp["boundary"])
			for {
				rp, err := rr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				rmt, _, _ := mime.ParseMediaType(rp.Header.Get("Content-Type"))
				if rmt == "image/png" && rp.Header.Get("Content-ID") == "<penciled-logo>" {
					foundLogo = true
				}
			}
		}
	}
	if !foundRelated || !foundLogo {
		t.Fatalf("expected multipart/related with inline image/png <penciled-logo>; foundRelated=%v foundLogo=%v", foundRelated, foundLogo)
	}
}

func TestCancelReasonRoutingAndBookAgain(t *testing.T) {
	baseBooking := booking.Booking{
		ID:           7,
		EventType:    "intro-call",
		Kind:         "exact",
		Start:        time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		End:          time.Date(2027, 3, 12, 14, 30, 0, 0, time.UTC),
		Name:         "Ann",
		Email:        "ann@example.com",
		TimeZone:     "UTC",
		Status:       booking.StatusCancelled,
		CancelReason: "Flight delayed",
	}

	// Visitor cancelled: owner sees the reason, customer does NOT, customer gets Book again link.
	bVisitor := baseBooking
	bVisitor.ChangedBy = booking.ChangedByVisitor

	ownerMail, err := mail.Render(mail.RenderInput{
		Kind:         mail.KindCancellation,
		Role:         mail.RoleOwner,
		Booking:      bVisitor,
		EventName:    "Intro call",
		BusinessName: "Acme Studio",
		BusinessZone: "UTC",
		BaseURL:      "https://book.acme.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ownerMail.Text, "Flight delayed") || !strings.Contains(ownerMail.HTML, "Flight delayed") {
		t.Errorf("owner email missing visitor cancel reason")
	}
	if strings.Contains(ownerMail.HTML, "Book again") {
		t.Errorf("owner email should not include Book again link")
	}

	custMail, err := mail.Render(mail.RenderInput{
		Kind:         mail.KindCancellation,
		Role:         mail.RoleVisitor,
		Booking:      bVisitor,
		EventName:    "Intro call",
		BusinessName: "Acme Studio",
		BusinessZone: "UTC",
		BaseURL:      "https://book.acme.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(custMail.Text, "Flight delayed") || strings.Contains(custMail.HTML, "Flight delayed") {
		t.Errorf("customer email leaked visitor cancel reason")
	}
	wantBookAgain := "https://book.acme.test/intro-call"
	if !strings.Contains(custMail.Text, "Book again: "+wantBookAgain) || !strings.Contains(custMail.HTML, `href="`+wantBookAgain+`"`) {
		t.Errorf("customer cancel email missing Book again link to %s", wantBookAgain)
	}

	// Owner cancelled: BOTH owner and customer see the reason.
	bOwner := baseBooking
	bOwner.ChangedBy = booking.ChangedByOwner
	bOwner.CancelReason = "Out sick today"

	custOwnerCancel, err := mail.Render(mail.RenderInput{
		Kind:         mail.KindCancellation,
		Role:         mail.RoleVisitor,
		Booking:      bOwner,
		EventName:    "Intro call",
		BusinessName: "Acme Studio",
		BusinessZone: "UTC",
		BaseURL:      "https://book.acme.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(custOwnerCancel.Text, "Out sick today") || !strings.Contains(custOwnerCancel.HTML, "Out sick today") {
		t.Errorf("customer email missing owner cancel reason")
	}
	if !strings.Contains(custOwnerCancel.HTML, `href="`+wantBookAgain+`"`) {
		t.Errorf("customer owner-cancel email missing Book again link")
	}
}

func itoa(n int) string {
	return strings.TrimSpace(time.Duration(n).String())[:0] + func() string {
		var buf [20]byte
		i := len(buf)
		if n == 0 {
			return "0"
		}
		for n > 0 {
			i--
			buf[i] = byte('0' + n%10)
			n /= 10
		}
		return string(buf[i:])
	}()
}
