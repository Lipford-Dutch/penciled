package admin_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

func TestRefusedSaveLeavesSecretFileUnchanged(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Seed existing secrets on disk.
	smtpRel, err := config.WriteSecret(env.dir, "smtp_password", "original-smtp-secret")
	if err != nil {
		t.Fatalf("WriteSecret smtp: %v", err)
	}
	googleRel, err := config.WriteSecret(env.dir, "google_client_secret", "original-google-secret")
	if err != nil {
		t.Fatalf("WriteSecret google: %v", err)
	}
	smtpPath := filepath.Join(env.dir, smtpRel)
	googlePath := filepath.Join(env.dir, googleRel)
	smtpBefore, _ := os.ReadFile(smtpPath)
	googleBefore, _ := os.ReadFile(googlePath)

	// 1. Mail: invalid save (400, security=none on non-loopback host) with new password.
	rec := env.get("/admin/mail")
	fh := extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/mail", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"host":       {"smtp.example.com"},
		"port":       {"587"},
		"security":   {"none"},
		"username":   {"shop"},
		"password":   {"attacker-overwritten-smtp"},
		"from":       {"bookings@example.com"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("mail invalid save: got %d, want 400", rec.Code)
	}
	if after, _ := os.ReadFile(smtpPath); !bytes.Equal(smtpBefore, after) {
		t.Fatal("mail invalid save (400) overwrote secrets/smtp_password")
	}

	// 2. Mail: stale file_hash (409) with new password.
	rec = env.postForm("/admin/mail", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {"stale-hash-value"},
		"host":       {"127.0.0.1"},
		"port":       {"2525"},
		"security":   {"none"},
		"username":   {"shop"},
		"password":   {"attacker-overwritten-smtp-2"},
		"from":       {"bookings@example.com"},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("mail stale save: got %d, want 409", rec.Code)
	}
	if after, _ := os.ReadFile(smtpPath); !bytes.Equal(smtpBefore, after) {
		t.Fatal("mail stale save (409) overwrote secrets/smtp_password")
	}

	// 3. Calendars Google: invalid save (400, empty client_id) with new secret.
	rec = env.get("/admin/calendars")
	fh = extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/calendars/google/credentials", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {fh},
		"client_id":     {""},
		"client_secret": {"attacker-overwritten-google"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("google invalid save: got %d, want 400", rec.Code)
	}
	if after, _ := os.ReadFile(googlePath); !bytes.Equal(googleBefore, after) {
		t.Fatal("google invalid save (400) overwrote secrets/google_client_secret")
	}

	// 4. Calendars Google: stale file_hash (409) with new secret.
	rec = env.postForm("/admin/calendars/google/credentials", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {"stale-hash-value"},
		"client_id":     {"valid-client-id"},
		"client_secret": {"attacker-overwritten-google-2"},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("google stale save: got %d, want 409", rec.Code)
	}
	if after, _ := os.ReadFile(googlePath); !bytes.Equal(googleBefore, after) {
		t.Fatal("google stale save (409) overwrote secrets/google_client_secret")
	}
}

func TestSetupCodeRateLimit(t *testing.T) {
	env := newTestEnv(t, false)
	env.code = "secret-claim-code-999"

	rec := env.get("/admin/setup")
	tok := extractCSRF(t, rec.Body.String())

	for i := 0; i < 5; i++ {
		r := env.postForm("/admin/setup", url.Values{
			"csrf_token":       {tok},
			"setup_code":       {"wrong-guess"},
			"password":         {"my-new-shop-password"},
			"password_confirm": {"my-new-shop-password"},
			"business_name":    {"Shop"},
			"time_zone":        {"UTC"},
			"type_name":        {"Visit"},
			"type_kind":        {"window"},
			"type_length":      {"1h"},
		})
		if r.Code != http.StatusForbidden {
			t.Fatalf("wrong setup code attempt %d: got %d, want 403", i+1, r.Code)
		}
	}

	// 6th attempt from same address -> 429 with Retry-After.
	r := env.postForm("/admin/setup", url.Values{
		"csrf_token":       {tok},
		"setup_code":       {"secret-claim-code-999"},
		"password":         {"my-new-shop-password"},
		"password_confirm": {"my-new-shop-password"},
		"business_name":    {"Shop"},
		"time_zone":        {"UTC"},
		"type_name":        {"Visit"},
		"type_kind":        {"window"},
		"type_length":      {"1h"},
	})
	if r.Code != http.StatusTooManyRequests {
		t.Fatalf("6th setup attempt: got %d, want 429", r.Code)
	}
	if r.Header().Get("Retry-After") == "" {
		t.Fatal("429 on setup missing Retry-After")
	}
}

func TestConcurrentSetupOnlyOneSucceeds(t *testing.T) {
	env := newTestEnv(t, false)
	rec := env.get("/admin/setup")
	tok := extractCSRF(t, rec.Body.String())
	preCookies := append([]*http.Cookie(nil), env.cookies...)

	start := make(chan struct{})
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			form := url.Values{
				"csrf_token":       {tok},
				"setup_code":       {testSetupCode},
				"password":         {"concurrent-owner-pass-123"},
				"password_confirm": {"concurrent-owner-pass-123"},
				"business_name":    {"Concurrent Shop"},
				"time_zone":        {"UTC"},
				"type_name":        {"Estimate visit"},
				"type_kind":        {"window"},
				"type_length":      {"1h"},
			}
			req := httptest.NewRequest(http.MethodPost, "/admin/setup", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.RemoteAddr = "127.0.0.1:41000"
			for _, c := range preCookies {
				req.AddCookie(c)
			}
			<-start
			rr := httptest.NewRecorder()
			env.webSrv.ServeHTTP(rr, req)
			codes[idx] = rr.Code
		}(i)
	}
	close(start)
	wg.Wait()

	okCount, notFoundCount := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusSeeOther:
			okCount++
		case http.StatusNotFound:
			notFoundCount++
		}
	}
	if okCount != 1 || notFoundCount != 1 {
		t.Fatalf("concurrent setup codes = %v, want one 303 and one 404", codes)
	}
}

func TestToggleStaleShowsError(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	rec := env.postForm("/admin/event-types/intro-call/toggle", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {"stale-hash"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/event-types?err=stale" {
		t.Fatalf("stale toggle: %d %q, want 303 /admin/event-types?err=stale", rec.Code, rec.Header().Get("Location"))
	}
	list := env.get("/admin/event-types?err=stale")
	if !strings.Contains(list.Body.String(), "changed since you loaded") {
		t.Fatal("event types list did not display stale toggle error message")
	}
}

func TestCalendarsReflectedErrorIgnored(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")

	rec := env.get("/admin/calendars?err=INJECTED-SPOOFED-MESSAGE")
	if strings.Contains(rec.Body.String(), "INJECTED-SPOOFED-MESSAGE") {
		t.Fatal("/admin/calendars reflected untrusted ?err= query parameter")
	}
	rec = env.get("/admin/calendars?err=state_mismatch")
	if !strings.Contains(rec.Body.String(), "Google sign-in state did not match") {
		t.Fatal("/admin/calendars did not render fixed message for known error code")
	}
}

func TestAdminTemplatesUseDesignButtonsAndNeutralStates(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")

	// Item #10: Dashboard shows neutral (paused) state for unconfigured calendars/mail, not green (active).
	dash := env.get("/admin").Body.String()
	if strings.Contains(dash, `state-indicator--active">Not connected`) || strings.Contains(dash, `state-indicator--active">Not configured`) {
		t.Fatal("dashboard used green active indicator for unconfigured calendar or mail")
	}
	if !strings.Contains(dash, `state-indicator--paused">Not connected`) || !strings.Contains(dash, `state-indicator--paused">Not configured`) {
		t.Fatal("dashboard missing neutral indicator for unconfigured calendar or mail")
	}

	// Item #9: Zero legacy .btn classes across all admin pages; primary buttons present.
	pages := []string{
		"/admin", "/admin/event-types", "/admin/event-types/new", "/admin/event-types/intro-call",
		"/admin/business", "/admin/calendars", "/admin/mail", "/admin/bookings", "/admin/day", "/admin/password",
	}
	for _, p := range pages {
		body := env.get(p).Body.String()
		if strings.Contains(body, `class="btn`) {
			t.Errorf("page %s still contains unstyled .btn class", p)
		}
	}
	for _, p := range []string{"/admin/event-types/new", "/admin/business", "/admin/calendars", "/admin/mail"} {
		body := env.get(p).Body.String()
		if !strings.Contains(body, "button--primary") {
			t.Errorf("page %s missing button--primary", p)
		}
	}
}

func TestAdminFormsPlainHints(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	etForm := env.get("/admin/event-types/new").Body.String()
	for _, want := range []string{"How long the appointment takes", "Earliest someone can book", "Leave empty for every open day"} {
		if !strings.Contains(etForm, want) {
			t.Errorf("event type form missing plain hint %q", want)
		}
	}

	// Invalid duration returns plain guidance, not Go's time.ParseDuration error.
	bad := env.postForm("/admin/event-types", url.Values{
		"csrf_token":    {csrf},
		"name":          {"Test Job"},
		"kind":          {"exact"},
		"length":        {"abc"},
		"length_unit":   {"m"},
		"how_far_ahead": {"14"},
		"hours_mon":     {"09:00-17:00"},
	})
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), "Appointment length") || !strings.Contains(bad.Body.String(), "enter a whole number") {
		t.Fatalf("invalid length should explain what to type, got status %d", bad.Code)
	}

	cal := env.get("/admin/calendars").Body.String()
	for _, want := range []string{"Short name for this calendar", "only this computer", "Web application", "penciled connect google"} {
		if !strings.Contains(cal, want) {
			t.Errorf("calendars page missing %q", want)
		}
	}
}

func TestDashboardLoopbackBaseURLWarningAndBaseURLSetting(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Request with a non-loopback Host while base_url is still default loopback -> warning shown.
	req := httptest.NewRequest(http.MethodGet, "http://book.example.com/admin", nil)
	rec := env.do(req)
	if !strings.Contains(rec.Body.String(), "still set to http://127.0.0.1:3003") {
		t.Fatal("dashboard missing base_url loopback warning when accessed on non-loopback host")
	}

	// Update base_url via /admin/business.
	biz := env.get("/admin/business")
	fh := extractFileHash(t, biz.Body.String())
	save := env.postForm("/admin/business", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {fh},
		"business_name": {"My Business"},
		"time_zone":     {"America/New_York"},
		"time_format":   {"24h"},
		"base_url":      {"https://book.example.com"},
	})
	if save.Code != http.StatusSeeOther {
		t.Fatalf("save base_url: %d\n%s", save.Code, save.Body.String())
	}

	// Warning is gone and Calendars page shows the updated redirect URI.
	req2 := httptest.NewRequest(http.MethodGet, "https://book.example.com/admin", nil)
	rec2 := env.do(req2)
	if strings.Contains(rec2.Body.String(), "still set to") {
		t.Fatal("base_url warning should clear after setting public base_url")
	}
	cal := env.get("/admin/calendars")
	if !strings.Contains(cal.Body.String(), "https://book.example.com/admin/calendars/google/callback") {
		t.Fatal("calendars page missing updated redirect URI")
	}
}
