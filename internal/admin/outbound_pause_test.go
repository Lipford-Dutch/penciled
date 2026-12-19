package admin_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

func TestAdminOutboundPausedBannerAndMailTestGuard(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Configure mail via /admin/mail while unpaused.
	mailPage := env.get("/admin/mail")
	fh := extractFileHash(t, mailPage.Body.String())
	save := env.postForm("/admin/mail", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"host":       {"127.0.0.1"},
		"port":       {strconv.Itoa(srv.Port())},
		"security":   {"none"},
		"username":   {"shop"},
		"password":   {"secret"},
		"from":       {"Fixture Plumbing <bookings@example.com>"},
		"owner_to":   {"owner@example.com"},
	})
	if save.Code != http.StatusSeeOther {
		t.Fatalf("save mail: %d\n%s", save.Code, save.Body.String())
	}

	// Unpaused: banner must NOT appear.
	dash := env.get("/admin")
	if dash.Code != http.StatusOK {
		t.Fatalf("GET /admin: %d", dash.Code)
	}
	if strings.Contains(dash.Body.String(), "data-outbound-paused") {
		t.Fatal("outbound paused banner should not appear when unpaused")
	}

	// Pause outbound (e.g. origin change).
	ctx := context.Background()
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	if _, _, err := env.svc.Store.ReconcileOrigin(ctx, "https://prod.example.com", now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.svc.Store.ReconcileOrigin(ctx, "https://staging.example.com", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	// Banner MUST appear across admin pages with clear operator instructions.
	for _, path := range []string{"/admin", "/admin/bookings", "/admin/bookings/new", "/admin/availability", "/admin/mail", "/admin/calendars", "/admin/business"} {
		rec := env.get(path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s while paused: %d", path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `data-outbound-paused="true"`) {
			t.Errorf("GET %s missing outbound paused banner", path)
		}
		if !strings.Contains(body, "Outbound delivery is paused") {
			t.Errorf("GET %s missing 'Outbound delivery is paused' text", path)
		}
		if !strings.Contains(body, "penciled outbound resume") {
			t.Errorf("GET %s missing 'penciled outbound resume' instruction", path)
		}
		if !strings.Contains(body, "https://prod.example.com") {
			t.Errorf("GET %s missing pause reason", path)
		}
	}

	// /admin/mail/test while paused must NOT send any SMTP message.
	testMail := env.postForm("/admin/mail/test", url.Values{
		"csrf_token": {csrf},
		"test_to":    {"owner@example.com"},
	})
	if testMail.Code != http.StatusOK {
		t.Fatalf("POST /admin/mail/test while paused: %d", testMail.Code)
	}
	if !strings.Contains(testMail.Body.String(), "Outbound delivery is paused") {
		t.Errorf("mail test response while paused should explain pause:\n%s", testMail.Body.String())
	}
	if len(srv.Messages()) != 0 {
		t.Fatalf("expected 0 SMTP messages while paused, got %d", len(srv.Messages()))
	}

	// Resume outbound -> banner disappears and test mail sends normally.
	if _, err := env.svc.Store.ResumeOutbound(ctx, "https://staging.example.com", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	dash2 := env.get("/admin")
	if strings.Contains(dash2.Body.String(), "data-outbound-paused") {
		t.Fatal("outbound paused banner should disappear after resume")
	}
	testMail2 := env.postForm("/admin/mail/test", url.Values{
		"csrf_token": {csrf},
		"test_to":    {"owner@example.com"},
	})
	if testMail2.Code != http.StatusOK || !strings.Contains(testMail2.Body.String(), "Test message sent") {
		t.Fatalf("POST /admin/mail/test after resume: %d\n%s", testMail2.Code, testMail2.Body.String())
	}
	if len(srv.Messages()) != 1 {
		t.Fatalf("expected 1 SMTP message after resume, got %d", len(srv.Messages()))
	}
}
