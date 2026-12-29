package admin_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// Bug 4 of #61: the owner resumes paused sending from the admin, through a
// confirm page and a CSRF-protected POST, and the configured origin is stored.
func TestAdminResumeOutboundWithConfirmAndCSRF(t *testing.T) {
	t.Setenv(config.EnvBaseURL, "")
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	ctx := context.Background()

	// The live server's real origin, then a restore onto another real origin.
	if _, _, err := env.svc.Store.ReconcileOrigin(ctx, "https://prod.example.com", env.now); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvBaseURL, "https://staging.example.com")
	if _, newly, err := env.svc.Store.ReconcileOrigin(ctx, "https://staging.example.com", env.now.Add(time.Minute)); err != nil || !newly {
		t.Fatalf("restore did not pause: newly=%v err=%v", newly, err)
	}

	// The banner names everything held, with counts, and links to the confirm page.
	dash := env.get("/admin").Body.String()
	for _, want := range []string{`data-outbound-paused="true"`, "0 emails", "0 Google Calendar writes", "0 CalDAV calendar writes", "0 webhook deliveries", `href="/admin/outbound/resume"`, "Resume sending"} {
		if !strings.Contains(dash, want) {
			t.Errorf("banner missing %q", want)
		}
	}

	// The confirm page says what will go out and which origin is recorded.
	confirm := env.get("/admin/outbound/resume")
	if confirm.Code != http.StatusOK {
		t.Fatalf("GET confirm: %d", confirm.Code)
	}
	body := confirm.Body.String()
	for _, want := range []string{
		"<li>0 webhook deliveries</li>", "<li>0 Google Calendar writes</li>",
		"<li>0 CalDAV calendar writes</li>", "<li>0 emails to customers and to you</li>",
		"https://staging.example.com", `action="/admin/outbound/resume"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("confirm page missing %q", want)
		}
	}

	// A POST without the CSRF token changes nothing.
	bad := env.postForm("/admin/outbound/resume", url.Values{})
	if bad.Code != http.StatusForbidden {
		t.Fatalf("POST without csrf: %d, want 403", bad.Code)
	}
	if paused, _ := env.svc.Store.IsOutboundPaused(ctx); !paused {
		t.Fatal("POST without csrf resumed sending")
	}

	ok := env.postForm("/admin/outbound/resume", url.Values{"csrf_token": {csrf}})
	if ok.Code != http.StatusSeeOther || ok.Header().Get("Location") != "/admin?outbound=resumed" {
		t.Fatalf("POST resume: %d %q", ok.Code, ok.Header().Get("Location"))
	}
	inst, err := env.svc.Store.InstanceState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if inst.OutboundPaused || inst.LastOrigin != "https://staging.example.com" {
		t.Fatalf("after admin resume: %+v", inst)
	}
	after := env.get("/admin?outbound=resumed").Body.String()
	if strings.Contains(after, "data-outbound-paused") || !strings.Contains(after, "Sending resumed") {
		t.Fatalf("dashboard after resume still paused or lacks the notice")
	}
	if !strings.Contains(env.get("/admin/outbound/resume").Body.String(), "Sending is not paused") {
		t.Fatal("confirm page when not paused should say so")
	}
}

// Bug 2 of #61: on a fresh install the first serve ran on the default
// address; setting the public address in Settings does not pause sending.
func TestAdminSettingPublicAddressOnFreshInstallDoesNotPause(t *testing.T) {
	t.Setenv(config.EnvBaseURL, "")
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	ctx := context.Background()
	if _, _, err := env.svc.Store.ReconcileOrigin(ctx, "http://127.0.0.1:3003", env.now); err != nil {
		t.Fatal(err)
	}

	fh := extractFileHash(t, env.get("/admin/business").Body.String())
	rec := env.postForm("/admin/business", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {fh},
		"business_name": {"Peak Plumbing"},
		"time_zone":     {"America/New_York"},
		"time_format":   {"12h"},
		"base_url":      {"https://book.example.com"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save settings: %d\n%s", rec.Code, rec.Body.String())
	}
	inst, err := env.svc.Store.InstanceState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if inst.OutboundPaused {
		t.Fatalf("setting the public address paused sending: %s", inst.OutboundPausedReason)
	}
	if inst.LastOrigin != "https://book.example.com" {
		t.Fatalf("LastOrigin = %q, want https://book.example.com", inst.LastOrigin)
	}
}
