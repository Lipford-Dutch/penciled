package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/admin"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func TestSignInConcurrentPBKDF2BurstRespectsRateLimit(t *testing.T) {
	env := newTestEnv(t, true)
	tok := extractCSRF(t, env.get("/admin/sign-in").Body.String())

	const total = 10
	const wantAllowed = 5
	codes := make(chan int, total)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req := httptest.NewRequest(http.MethodPost, "/admin/sign-in", strings.NewReader(url.Values{
				"csrf_token": {tok},
				"password":   {"wrong-password-12345"},
			}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.RemoteAddr = "198.51.100.77:5555"
			codes <- env.do(req).Code
		}()
	}
	close(start)
	wg.Wait()
	close(codes)

	unauth, limited := 0, 0
	for c := range codes {
		switch c {
		case http.StatusUnauthorized:
			unauth++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Errorf("unexpected status %d", c)
		}
	}
	if unauth != wantAllowed || limited != total-wantAllowed {
		t.Fatalf("concurrent burst: 401=%d, 429=%d; want 401=%d, 429=%d", unauth, limited, wantAllowed, total-wantAllowed)
	}
}

func TestGoogleCredsSavesEmptyBusyAndRemoveWorks(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")

	rec := env.get("/admin/calendars")
	csrf := extractCSRF(t, rec.Body.String())
	fh := extractFileHash(t, rec.Body.String())

	// Save Google credentials before OAuth.
	r := env.postForm("/admin/calendars/google/credentials", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {fh},
		"client_id":     {"1234-abc.apps.googleusercontent.com"},
		"client_secret": {"super-secret"},
	})
	if r.Code != http.StatusSeeOther || r.Header().Get("Location") != "/admin/calendars?flash=google_saved" {
		t.Fatalf("save google creds: %d %q", r.Code, r.Header().Get("Location"))
	}
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Calendar.Google == nil || len(cfg.Calendar.Google.Busy) != 0 || cfg.Calendar.Google.Write != "" {
		t.Fatalf("Google config after saving creds = %+v; want empty Busy and Write", cfg.Calendar.Google)
	}
	// Public booking page must NOT be 503-locked!
	pub := env.get("/intro-call")
	if pub.Code != http.StatusOK {
		t.Fatalf("public /intro-call after saving Google creds = %d, want 200", pub.Code)
	}

	// Remove Google credentials cleanly.
	rec = env.get("/admin/calendars")
	csrf = extractCSRF(t, rec.Body.String())
	fh = extractFileHash(t, rec.Body.String())
	r = env.postForm("/admin/calendars/google/remove", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
	})
	if r.Code != http.StatusSeeOther || r.Header().Get("Location") != "/admin/calendars?flash=google_removed" {
		t.Fatalf("remove google creds: %d %q", r.Code, r.Header().Get("Location"))
	}
	cfg, err = config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Calendar.Google != nil {
		t.Fatalf("expected Google config removed, got %+v", cfg.Calendar.Google)
	}
}

func TestSetupRefusesOverwriteCorruptConfig(t *testing.T) {
	env := newTestEnv(t, false)
	corrupt := "not valid toml = = =\n"
	cfgPath := filepath.Join(env.dir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(corrupt), 0o600); err != nil {
		t.Fatal(err)
	}
	tok := extractCSRF(t, env.get("/admin/setup").Body.String())
	rec := env.postForm("/admin/setup", url.Values{
		"csrf_token":       {tok},
		"setup_code":       {testSetupCode},
		"password":         {"new-owner-pass-123"},
		"password_confirm": {"new-owner-pass-123"},
		"business_name":    {"New Biz"},
		"time_zone":        {"America/New_York"},
	})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("setup on corrupt config.toml status = %d, want 500", rec.Code)
	}
	got, _ := os.ReadFile(cfgPath)
	if string(got) != corrupt {
		t.Fatalf("corrupt config.toml was overwritten: %q", string(got))
	}
	if admin.HasPassword(env.dir) {
		t.Fatal("password file must not be created when setup refuses corrupt config.toml")
	}
}

func TestXForwardedForTightenedTrust(t *testing.T) {
	// Private IP NOT in trusted_proxies must NOT be trusted for X-Forwarded-For.
	if config.IsTrustedProxy("10.0.0.5", nil) {
		t.Fatal("untrusted private IP 10.0.0.5 must not be trusted by default")
	}
	// Loopback IS trusted by default.
	if !config.IsTrustedProxy("127.0.0.1", nil) {
		t.Fatal("loopback 127.0.0.1 must be trusted")
	}
	// Explicitly configured CIDR IS trusted.
	if !config.IsTrustedProxy("10.0.0.5", []string{"10.0.0.0/24"}) {
		t.Fatal("configured trusted_proxies CIDR 10.0.0.0/24 must be trusted")
	}
}

func TestDashboardShowsFailedMailWarning(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")

	// Configure mail so dashboard checks mail outbox.
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Mail = &config.Mail{
		Host: "smtp.example.com", Port: 587, Security: "starttls",
	}
	cfg.Mail.From.Address = "bookings@example.com"
	cfg.Mail.OwnerTo.Address = "owner@example.com"
	if _, err := config.SaveConfig(env.dir, cfg, ""); err != nil {
		t.Fatal(err)
	}

	// Insert a booking and a failed mail_outbox job.
	ctx := context.Background()
	now := env.now
	if err := env.svc.Store.WithTx(ctx, func(tx *store.Tx) error {
		b, err := tx.Insert(ctx, store.Booking{
			EventType: "intro-call", Kind: "exact",
			Start: now.Add(24 * time.Hour), End: now.Add(25 * time.Hour),
			Name: "Ann", Email: "ann@example.com", TimeZone: "UTC",
			Status: store.StatusConfirmed, CancelToken: "c-mail-warn", RescheduleToken: "r-mail-warn",
			CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		_, err = tx.EnqueueMail(ctx, store.MailOutboxJob{
			BookingID: b.ID, Kind: store.MailKindConfirmation, CreatedAt: now, NextTryAt: now,
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	jobs, err := env.svc.Store.DueMailOutbox(ctx, now.Add(time.Minute), 10)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("DueMailOutbox = %+v, %v", jobs, err)
	}
	if err := env.svc.Store.MarkMailOutboxFailed(ctx, jobs[0].ID, 5, "smtp timeout", now); err != nil {
		t.Fatal(err)
	}

	dash := env.get("/admin")
	if dash.Code != http.StatusOK || !strings.Contains(dash.Body.String(), "failed to deliver") {
		t.Fatalf("dashboard missing failed mail warning (status=%d):\n%s", dash.Code, dash.Body.String())
	}
}
