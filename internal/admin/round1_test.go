package admin_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// Fixes from the first skeptical review (docs/PLAN.md §10).

// A huge ?page= must give an empty page, not an overflowed index and a panic.
func TestBookingsHugePageIsNotAPanic(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	for _, page := range []string{"368934881474191034", "9223372036854775807", "-5", "0", "abc"} {
		rec := env.get("/admin/bookings?page=" + page)
		if rec.Code != http.StatusOK {
			t.Errorf("page=%s: status %d", page, rec.Code)
		}
	}
}

// A very long name must still give a slug and an answer, not a request that
// never returns.
func TestLongEventTypeNameDoesNotHang(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- env.postForm("/admin/event-types", url.Values{
			"csrf_token":     {csrf},
			"name":           {strings.Repeat("a", 300)},
			"kind":           {"exact"},
			"length":         {"30m"},
			"minimum_notice": {"4h"},
			"how_far_ahead":  {"21"},
			"hours_mon":      {"09:00-17:00"},
		})
	}()
	select {
	case rec := <-done:
		if rec.Code >= 500 {
			t.Fatalf("status %d\n%s", rec.Code, rec.Body.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("POST /admin/event-types with a 300-character name did not return")
	}
	if s := config.UniqueSlug(env.dir, strings.Repeat("a", 300)); len(s) > 80 {
		t.Errorf("slug is %d bytes", len(s))
	}
}

// Emptying the public address clears it; a form without the field leaves it.
func TestClearingBaseURL(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	save := func(vals url.Values) {
		t.Helper()
		vals.Set("csrf_token", csrf)
		vals.Set("file_hash", extractFileHash(t, env.get("/admin/business").Body.String()))
		vals.Set("business_name", "My Business")
		vals.Set("time_zone", "America/New_York")
		if rec := env.postForm("/admin/business", vals); rec.Code != http.StatusSeeOther {
			t.Fatalf("save: %d\n%s", rec.Code, rec.Body.String())
		}
	}
	baseURL := func() string {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(env.dir, "config.toml"))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(body), "\n") {
			if rest, ok := strings.CutPrefix(line, "base_url = "); ok {
				return strings.Trim(rest, `"`)
			}
		}
		return ""
	}
	save(url.Values{"base_url": {"https://book.example.com"}})
	if got := baseURL(); got != "https://book.example.com" {
		t.Fatalf("base_url after set = %q", got)
	}
	save(url.Values{}) // no base_url field at all
	if got := baseURL(); got != "https://book.example.com" {
		t.Fatalf("base_url after a form without the field = %q", got)
	}
	save(url.Values{"base_url": {""}})
	if got := baseURL(); got != "" {
		t.Fatalf("base_url after clearing = %q, want it gone", got)
	}
}

// Admin forms, the open sign-in and setup pages included, refuse a body
// over the cap instead of reading all of it.
func TestAdminBodyLimit(t *testing.T) {
	env := newTestEnv(t, true)
	tok := extractCSRF(t, env.get("/admin/sign-in").Body.String())
	big := url.Values{"csrf_token": {tok}, "password": {strings.Repeat("x", 2<<20)}}
	rec := env.postForm("/admin/sign-in", big)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("2 MB sign-in: status %d, want it refused as too large", rec.Code)
	}
	// A refused oversized body is not a failed password: the next real attempt is still allowed.
	if rec := env.postForm("/admin/sign-in", url.Values{"csrf_token": {tok}, "password": {"owner-secret-pass-123"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("sign-in after an oversized body: %d", rec.Code)
	}
}

// Behind a reverse proxy on this machine every request comes from 127.0.0.1.
// Wrong passwords from one visitor must not lock out the owner.
func TestRateLimitBehindLocalProxy(t *testing.T) {
	env := newTestEnv(t, true)
	tok := extractCSRF(t, env.get("/admin/sign-in").Body.String())
	attempt := func(peer, xff, password string) int {
		req := httptest.NewRequest(http.MethodPost, "/admin/sign-in", strings.NewReader(url.Values{
			"csrf_token": {tok}, "password": {password},
		}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = peer
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		return env.do(req).Code
	}
	// A stranger, as the proxy reports them; what they claim to be (the first hop) does not matter.
	for i := 0; i < 5; i++ {
		if code := attempt("127.0.0.1:5000", "10.9.9.9, 203.0.113.7", "wrong-password-12345"); code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i+1, code)
		}
	}
	if code := attempt("127.0.0.1:5001", "1.2.3.4, 203.0.113.7", "wrong-password-12345"); code != http.StatusTooManyRequests {
		t.Fatalf("sixth attempt by the same visitor: %d, want 429", code)
	}
	// The owner, from another address through the same proxy, still gets in.
	if code := attempt("127.0.0.1:5002", "198.51.100.20", "owner-secret-pass-123"); code != http.StatusSeeOther {
		t.Fatalf("owner through the proxy after a stranger's failures: %d, want 303", code)
	}
}

// First-run setup always asks for a code. With no PENCILED_SETUP_CODE it is
// one made at start, which only the server log shows: a stranger who finds a
// new install before its owner cannot claim it.
func TestSetupNeedsGeneratedCodeByDefault(t *testing.T) {
	env := newTestEnv(t, false)
	env.code = "" // no PENCILED_SETUP_CODE
	code := env.adm.SetupCode()
	if len(code) != 19 || strings.Count(code, "-") != 3 || code == testSetupCode {
		t.Fatalf("generated setup code = %q", code)
	}
	page := env.get("/admin/setup")
	if !strings.Contains(page.Body.String(), `name="setup_code"`) {
		t.Fatal("setup page does not ask for the code")
	}
	if strings.Contains(page.Body.String(), code) {
		t.Fatal("setup page shows the code")
	}
	tok := extractCSRF(t, page.Body.String())
	form := func(setupCode string) url.Values {
		return url.Values{
			"csrf_token": {tok}, "setup_code": {setupCode},
			"password": {"owner-secret-pass-123"}, "password_confirm": {"owner-secret-pass-123"},
			"business_name": {"Peak Plumbing"}, "time_zone": {"America/New_York"},
			"type_name": {"Estimate visit"}, "type_kind": {"window"}, "type_length": {"1h"},
		}
	}
	for _, wrong := range []string{"", " ", "aaaa-aaaa-aaaa-aaaa", testSetupCode} {
		if rec := env.postForm("/admin/setup", form(wrong)); rec.Code != http.StatusForbidden {
			t.Fatalf("setup with code %q: %d, want 403", wrong, rec.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(env.dir, "secrets", "admin-password")); err == nil {
		t.Fatal("a password was saved without the code")
	}
	if rec := env.postForm("/admin/setup", form(" "+code+"\n")); rec.Code != http.StatusSeeOther {
		t.Fatalf("setup with the generated code: %d\n%s", rec.Code, rec.Body.String())
	}
	// Another start makes another code.
	if other := newTestEnv(t, false); func() string { other.code = ""; return other.adm.SetupCode() }() == code {
		t.Error("two handlers made the same setup code")
	}
}

// Round 2 (macOS, PR #34).

// The first event type made at setup gets the same bounded slug as one made
// later; a very long name is not a raw "file name too long".
func TestSetupLongTypeNameGetsBoundedSlug(t *testing.T) {
	env := newTestEnv(t, false)
	tok := extractCSRF(t, env.get("/admin/setup").Body.String())
	rec := env.postForm("/admin/setup", url.Values{
		"csrf_token": {tok},
		"password":   {"owner-secret-pass-123"}, "password_confirm": {"owner-secret-pass-123"},
		"business_name": {"Peak Plumbing"}, "time_zone": {"America/New_York"},
		"type_name": {strings.Repeat("a", 300)}, "type_kind": {"window"}, "type_length": {"1h"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("setup with a 300-character type name: %d\n%s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(env.dir, "types", strings.Repeat("a", 64)+".toml")); err != nil {
		t.Errorf("first event type not saved under a 64-byte slug: %v", err)
	}
}

// Two saves made from the same copy of a file: one wins, the other is told
// the file changed.
func TestConcurrentSavesOneConflicts(t *testing.T) {
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 20; round++ {
		cfg, err := config.LoadConfig(dir)
		if err != nil {
			t.Fatal(err)
		}
		hash, _ := config.ConfigHash(dir)
		errs := make(chan error, 2)
		for i := 0; i < 2; i++ {
			next := *cfg
			next.Business.Name = []string{"First", "Second"}[i] + " " + strings.Repeat("x", round)
			go func() { _, err := config.SaveConfig(dir, &next, hash); errs <- err }()
		}
		a, b := <-errs, <-errs
		if (a == nil) == (b == nil) {
			t.Fatalf("round %d: save errors = %v and %v, want exactly one conflict", round, a, b)
		}
	}
}

// A form over the cap is answered 413 with a sentence, not "invalid form".
func TestOversizedFormIs413(t *testing.T) {
	env := newTestEnv(t, true)
	tok := extractCSRF(t, env.get("/admin/sign-in").Body.String())
	rec := env.postForm("/admin/sign-in", url.Values{"csrf_token": {tok}, "password": {strings.Repeat("x", 2<<20)}})
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "too large") {
		t.Fatalf("2 MB sign-in: %d\n%s", rec.Code, rec.Body.String())
	}
	csrf := env.signIn(t, "owner-secret-pass-123")
	rec = env.postForm("/admin/business", url.Values{"csrf_token": {csrf}, "business_name": {strings.Repeat("x", 2<<20)}})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("2 MB business form: %d", rec.Code)
	}
}
