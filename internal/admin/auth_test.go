package admin_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/admin"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

func TestUnauthenticatedRoutes(t *testing.T) {
	// Case 1: with password set, no protected route is reachable without a session.
	env := newTestEnv(t, true)
	for _, rt := range env.adm.RegisteredRoutes() {
		if rt.Public {
			continue
		}
		path := strings.ReplaceAll(rt.Path, "{$}", "")
		path = strings.ReplaceAll(path, "{slug}", "intro-call")
		path = strings.ReplaceAll(path, "{id}", "1")
		req := httptest.NewRequest(rt.Method, path, nil)
		rec := httptest.NewRecorder()
		env.webSrv.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther && rec.Code != http.StatusNotFound {
			t.Errorf("%s %s without session: got %d, want 303 or 404", rt.Method, path, rec.Code)
		}
		if rec.Code == http.StatusSeeOther && !strings.HasPrefix(rec.Header().Get("Location"), "/admin/sign-in") {
			t.Errorf("%s %s redirect = %q, want /admin/sign-in", rt.Method, path, rec.Header().Get("Location"))
		}
	}

	// Case 2: without password, every non-setup route redirects to /admin/setup.
	env2 := newTestEnv(t, false)
	for _, rt := range env2.adm.RegisteredRoutes() {
		if rt.Path == "/admin/setup" {
			continue
		}
		path := strings.ReplaceAll(rt.Path, "{$}", "")
		path = strings.ReplaceAll(path, "{slug}", "intro-call")
		path = strings.ReplaceAll(path, "{id}", "1")
		req := httptest.NewRequest(rt.Method, path, nil)
		rec := httptest.NewRecorder()
		env2.webSrv.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/setup" {
			t.Errorf("%s %s before setup: got %d (%q), want 303 to /admin/setup", rt.Method, path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestSetupFlowAndClosedAfterPassword(t *testing.T) {
	env := newTestEnv(t, false)

	// /admin redirects to /admin/setup.
	rec := env.get("/admin")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/setup" {
		t.Fatalf("GET /admin before setup: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// Load setup page and submit.
	rec = env.get("/admin/setup")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/setup: %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	if rob := rec.Header().Get("X-Robots-Tag"); !strings.Contains(rob, "noindex") {
		t.Fatalf("X-Robots-Tag = %q, want noindex", rob)
	}
	tok := extractCSRF(t, rec.Body.String())

	rec = env.postForm("/admin/setup", url.Values{
		"csrf_token":       {tok},
		"password":         {"my-new-shop-password"},
		"password_confirm": {"my-new-shop-password"},
		"business_name":    {"Bright Spark Electric"},
		"time_zone":        {"America/Chicago"},
		"type_name":        {"Panel inspection"},
		"type_kind":        {"window"},
		"type_length":      {"1h"},
		"needs_address":    {"1"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin?setup=done" {
		t.Fatalf("POST /admin/setup: %d %q\n%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}

	// Verify password file mode 0600.
	info, err := os.Stat(admin.PasswordFilePath(env.dir))
	if err != nil {
		t.Fatalf("password file missing: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("password file mode = %o, want 0600", info.Mode().Perm())
	}

	// Verify config and event type written.
	cfg, et, err := config.LoadType(env.dir, "panel-inspection")
	if err != nil {
		t.Fatalf("LoadType(panel-inspection): %v", err)
	}
	if cfg.Business.Name != "Bright Spark Electric" || cfg.Business.TimeZone != "America/Chicago" {
		t.Fatalf("unexpected business config: %+v", cfg.Business)
	}
	if et.Kind != "window" || !et.NeedsAddress {
		t.Fatalf("unexpected event type: %+v", et)
	}

	// Setup is now permanently gone (404).
	rec = env.get("/admin/setup")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /admin/setup after password exists: got %d, want 404", rec.Code)
	}
	rec = env.postForm("/admin/setup", url.Values{"csrf_token": {tok}})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("POST /admin/setup after password exists: got %d, want 404", rec.Code)
	}
}

func TestSetupCodeRequired(t *testing.T) {
	env := newTestEnv(t, false)
	env.code = "one-time-claim-code"

	rec := env.get("/admin/setup")
	tok := extractCSRF(t, rec.Body.String())

	// Wrong code refused.
	rec = env.postForm("/admin/setup", url.Values{
		"csrf_token":       {tok},
		"setup_code":       {"wrong-code"},
		"password":         {"my-new-shop-password"},
		"password_confirm": {"my-new-shop-password"},
		"business_name":    {"Shop"},
		"time_zone":        {"UTC"},
		"type_name":        {"Visit"},
		"type_kind":        {"window"},
		"type_length":      {"1h"},
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong setup code: got %d, want 403", rec.Code)
	}
	if admin.HasPassword(env.dir) {
		t.Fatal("password file must not be created on wrong setup code")
	}

	// Right code succeeds.
	rec = env.postForm("/admin/setup", url.Values{
		"csrf_token":       {tok},
		"setup_code":       {"one-time-claim-code"},
		"password":         {"my-new-shop-password"},
		"password_confirm": {"my-new-shop-password"},
		"business_name":    {"Shop"},
		"time_zone":        {"UTC"},
		"type_name":        {"Visit"},
		"type_kind":        {"window"},
		"type_length":      {"1h"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("right setup code: got %d, want 303", rec.Code)
	}
}

func TestCookieFlagsSessionExpiryAndSignOut(t *testing.T) {
	env := newTestEnv(t, true)
	// An https base_url; the Secure flag follows the request instead (see
	// secure_cookies_test.go).
	cfg, _ := config.LoadConfig(env.dir)
	cfg.Server.BaseURL = "https://book.example.com"
	if _, err := config.SaveConfig(env.dir, cfg, ""); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	rec := env.get("/admin/sign-in")
	tok := extractCSRF(t, rec.Body.String())
	rec = env.postForm("/admin/sign-in", url.Values{
		"csrf_token": {tok},
		"password":   {"owner-secret-pass-123"},
		"next":       {"https://evil.example/steal"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin" {
		t.Fatalf("sign-in with absolute next must redirect to /admin, got %d %q", rec.Code, rec.Header().Get("Location"))
	}

	var sessCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "penciled_admin" {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatal("penciled_admin cookie not set")
	}
	if !sessCookie.HttpOnly || sessCookie.SameSite != http.SameSiteLaxMode || sessCookie.Path != "/admin" {
		t.Fatalf("unexpected cookie flags: %+v", sessCookie)
	}

	// Extended on use at day 20, still valid at day 45 (extended to day 50).
	env.now = env.now.Add(20 * 24 * time.Hour)
	if r := env.get("/admin"); r.Code != http.StatusOK {
		t.Fatalf("day 20: got %d, want 200", r.Code)
	}
	env.now = env.now.Add(25 * 24 * time.Hour) // day 45
	if r := env.get("/admin"); r.Code != http.StatusOK {
		t.Fatalf("day 45 (extended): got %d, want 200", r.Code)
	}

	// Past 90-day hard cap -> expired!
	env.now = env.now.Add(46 * 24 * time.Hour) // day 91
	if r := env.get("/admin"); r.Code != http.StatusSeeOther {
		t.Fatalf("day 91 (past 90d cap): got %d, want 303", r.Code)
	}

	// Sign in again and test sign-out invalidates the session.
	csrf := env.signIn(t, "owner-secret-pass-123")
	savedCookies := append([]*http.Cookie(nil), env.cookies...)
	outRec := env.postForm("/admin/sign-out", url.Values{"csrf_token": {csrf}})
	if outRec.Code != http.StatusSeeOther {
		t.Fatalf("sign-out: got %d, want 303", outRec.Code)
	}
	// Replaying the old cookie must be rejected.
	env.cookies = savedCookies
	if r := env.get("/admin"); r.Code != http.StatusSeeOther {
		t.Fatalf("replaying signed-out cookie: got %d, want 303", r.Code)
	}
}

func TestPasswordChangeKillsSessions(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	savedCookies := append([]*http.Cookie(nil), env.cookies...)

	rec := env.postForm("/admin/password", url.Values{
		"csrf_token":       {csrf},
		"current_password": {"owner-secret-pass-123"},
		"new_password":     {"brand-new-owner-pass-456"},
		"confirm_password": {"brand-new-owner-pass-456"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/sign-in" {
		t.Fatalf("POST /admin/password: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// Old session cookie is dead.
	env.cookies = savedCookies
	if r := env.get("/admin"); r.Code != http.StatusSeeOther {
		t.Fatalf("old session after password change: got %d, want 303", r.Code)
	}

	// New password works.
	env.cookies = nil
	env.signIn(t, "brand-new-owner-pass-456")
}

func TestCSRFProtection(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Missing CSRF token refused.
	rec := env.postForm("/admin/sign-out", url.Values{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF token: got %d, want 403", rec.Code)
	}

	// Wrong CSRF token refused.
	rec = env.postForm("/admin/sign-out", url.Values{"csrf_token": {"wrong-token"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong CSRF token: got %d, want 403", rec.Code)
	}

	// Cross-origin POST refused by http.CrossOriginProtection even with valid CSRF token.
	req := httptest.NewRequest(http.MethodPost, "/admin/sign-out", strings.NewReader(url.Values{"csrf_token": {csrf}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec = env.do(req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST: got %d, want 403", rec.Code)
	}
}

func TestRateLimitPerIPAndGlobal(t *testing.T) {
	env := newTestEnv(t, true)
	rec := env.get("/admin/sign-in")
	tok := extractCSRF(t, rec.Body.String())

	attempt := func(remoteAddr, xff string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/admin/sign-in", strings.NewReader(url.Values{
			"csrf_token": {tok},
			"password":   {"wrong-password-12345"},
		}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = remoteAddr
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		return env.do(req)
	}

	// 5 failures from one IP (even with varying X-Forwarded-For).
	for i := 0; i < 5; i++ {
		r := attempt("198.51.100.10:12345", fmt.Sprintf("203.0.113.%d", i))
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d, want 401", i+1, r.Code)
		}
	}
	// 6th attempt from same IP -> 429 with Retry-After.
	r := attempt("198.51.100.10:54321", "203.0.113.99")
	if r.Code != http.StatusTooManyRequests {
		t.Fatalf("6th attempt from same IP: got %d, want 429", r.Code)
	}
	if r.Header().Get("Retry-After") == "" {
		t.Fatal("429 missing Retry-After header")
	}

	// Failures from other IPs must NOT globally lock out a fresh IP (e.g. the owner).
	for i := 0; i < 6; i++ {
		ip := fmt.Sprintf("198.51.100.%d:1000", 20+i)
		res := attempt(ip, "")
		if res.Code != http.StatusUnauthorized {
			t.Fatalf("other IP failure %d (%s): got %d, want 401", i+1, ip, res.Code)
		}
	}
	// Fresh IP with the right password still signs in cleanly.
	req := httptest.NewRequest(http.MethodPost, "/admin/sign-in", strings.NewReader(url.Values{
		"csrf_token": {tok},
		"password":   {"owner-secret-pass-123"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "192.0.2.1:9999"
	if res := env.do(req); res.Code != http.StatusSeeOther {
		t.Fatalf("fresh IP sign-in after other IPs failed: got %d, want 303", res.Code)
	}
}
