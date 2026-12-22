package admin_test

import (
	"bytes"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

var fileHashRe = regexp.MustCompile(`name="file_hash"\s+value="([^"]*)"`)

func extractFileHash(t *testing.T, body string) string {
	t.Helper()
	m := fileHashRe.FindStringSubmatch(body)
	if len(m) < 2 {
		t.Fatalf("file_hash not found in response body")
	}
	return m[1]
}

func TestEventTypesCreateEditHandEditAndInvalid(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// List event types shows the init samples.
	rec := env.get("/admin/event-types")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Estimate visit") {
		t.Fatalf("GET /admin/event-types: %d", rec.Code)
	}

	// Edit intro-call through the admin.
	rec = env.get("/admin/event-types/intro-call")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/event-types/intro-call: %d", rec.Code)
	}
	fh := extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/event-types/intro-call", url.Values{
		"csrf_token":     {csrf},
		"file_hash":      {fh},
		"name":           {"Quick discovery call"},
		"kind":           {"exact"},
		"length":         {"45m"},
		"buffer_before":  {"5m"},
		"buffer_after":   {"10m"},
		"minimum_notice": {"2h"},
		"how_far_ahead":  {"14"},
		"daily_cap":      {"4"},
		"enabled":        {"1"},
		"hours_mon":      {"09:00-17:00"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST edit intro-call: %d\n%s", rec.Code, rec.Body.String())
	}

	// Verify file on disk changed and config.Load agrees.
	_, et, err := config.LoadType(env.dir, "intro-call")
	if err != nil {
		t.Fatalf("LoadType after admin edit: %v", err)
	}
	if et.Name != "Quick discovery call" || et.Length.Minutes() != 45 || et.HowFarAhead != 14 {
		t.Fatalf("unexpected event type after edit: %+v", et)
	}

	// Hand edit on disk is shown by the admin on next GET.
	etPath := filepath.Join(env.dir, "types", "intro-call.toml")
	raw, _ := os.ReadFile(etPath)
	handEdited := strings.Replace(string(raw), "Quick discovery call", "Hand Edited Call", 1)
	if err := os.WriteFile(etPath, []byte(handEdited), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	rec = env.get("/admin/event-types/intro-call")
	if !strings.Contains(rec.Body.String(), "Hand Edited Call") {
		t.Fatal("admin did not show hand-edited event type name")
	}

	// Invalid save names the field and leaves file byte-identical.
	beforeBytes, _ := os.ReadFile(etPath)
	freshHash := extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/event-types/intro-call", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {freshHash},
		"name":          {"Bad Length"},
		"kind":          {"exact"},
		"length":        {"0m"},
		"how_far_ahead": {"14"},
		"enabled":       {"1"},
		"hours_mon":     {"09:00-17:00"},
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "length") {
		t.Fatalf("invalid save: status %d, want 400 naming length", rec.Code)
	}
	afterBytes, _ := os.ReadFile(etPath)
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatal("invalid save modified types/intro-call.toml")
	}

	// Create a new arrival-window event type.
	rec = env.postForm("/admin/event-types", url.Values{
		"csrf_token":     {csrf},
		"name":           {"Drain inspection"},
		"kind":           {"window"},
		"length":         {"1h"},
		"minimum_notice": {"24h"},
		"how_far_ahead":  {"21"},
		"enabled":        {"1"},
		"meeting":        {"address"},
		"travel_buffer":  {"30m"},
		"hours_mon":      {"08:00-16:00"},
		"win_start":      {"08:00", "13:00"},
		"win_end":        {"10:00", "15:00"},
		"win_capacity":   {"2", "2"},
	})
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "/admin/event-types/drain-inspection") {
		t.Fatalf("create event type: %d %q\n%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	// Public page lists it.
	pub := env.get("/")
	if pub.Code != http.StatusOK || !strings.Contains(pub.Body.String(), "Drain inspection") {
		t.Fatalf("public / missing newly created event type")
	}
}

func TestStaleHashConflictOnEventTypeAndBusiness(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Event type stale conflict.
	rec := env.get("/admin/event-types/intro-call")
	staleHash := extractFileHash(t, rec.Body.String())

	etPath := filepath.Join(env.dir, "types", "intro-call.toml")
	raw, _ := os.ReadFile(etPath)
	external := string(raw) + "\n# external change\n"
	_ = os.WriteFile(etPath, []byte(external), 0o644)

	rec = env.postForm("/admin/event-types/intro-call", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {staleHash},
		"name":          {"My Unsaved Name"},
		"kind":          {"exact"},
		"length":        {"30m"},
		"how_far_ahead": {"30"},
		"enabled":       {"1"},
		"hours_mon":     {"09:00-17:00"},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale event type save: got %d, want 409", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "My Unsaved Name") || !strings.Contains(rec.Body.String(), "Current settings for this service") {
		t.Fatal("stale conflict page must keep user input and show current disk file")
	}
	diskNow, _ := os.ReadFile(etPath)
	if string(diskNow) != external {
		t.Fatal("stale save overwrote disk file")
	}

	// Business stale conflict.
	rec = env.get("/admin/business")
	staleCfgHash := extractFileHash(t, rec.Body.String())
	cfgPath := filepath.Join(env.dir, "config.toml")
	cfgRaw, _ := os.ReadFile(cfgPath)
	_ = os.WriteFile(cfgPath, append(cfgRaw, []byte("\n# external\n")...), 0o644)

	rec = env.postForm("/admin/business", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {staleCfgHash},
		"business_name": {"New Biz Name"},
		"time_zone":     {"America/New_York"},
		"time_format":   {"12h"},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale business save: got %d, want 409", rec.Code)
	}
}

func TestBusinessSettingsAnd12hClockFormat(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	rec := env.get("/admin/business")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/business: %d", rec.Code)
	}
	fh := extractFileHash(t, rec.Body.String())

	rec = env.postForm("/admin/business", url.Values{
		"csrf_token":      {csrf},
		"file_hash":       {fh},
		"business_name":   {"Peak Plumbing"},
		"time_zone":       {"America/New_York"},
		"time_format":     {"12h"},
		"postal_codes":    {"321, 32204"},
		"outside_message": {"Call us on 555-0199."},
		"zone_name":       {"north", "south"},
		"zone_codes":      {"3210", "3211, 32204"},
		"travel_from":     {"north"},
		"travel_to":       {"south"},
		"travel_minutes":  {"50"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/business: %d\n%s", rec.Code, rec.Body.String())
	}

	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Business.Name != "Peak Plumbing" || cfg.Business.TimeFormat != config.TimeFormat12h {
		t.Fatalf("unexpected business config: %+v", cfg.Business)
	}

	// Public slot picker should now format times in 12-hour clock (e.g. "9:00 AM", "1:00 PM").
	pub := env.get("/intro-call?day=2027-03-08")
	if pub.Code != http.StatusOK {
		t.Fatalf("GET /intro-call: %d", pub.Code)
	}
	if !strings.Contains(pub.Body.String(), "9:00 AM") || !strings.Contains(pub.Body.String(), "1:00 PM") {
		t.Fatalf("expected 12h clock labels on public page, got:\n%s", pub.Body.String())
	}
}

func TestBusinessBaseURLOriginOnly(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	cfgPath := filepath.Join(env.dir, "config.toml")

	rejectCases := []struct {
		name, baseURL, wantErr string
		envBase                string
	}{
		{"path", "https://example.com/book", "origin without a path", ""},
		{"path with port", "https://example.com:8443/book", "origin without a path", ""},
		{"escaped slash", "https://example.com/%2f", "origin without a path", ""},
		{"escaped nested path", "https://example.com/a%2Fb", "origin without a path", ""},
		{"trailing slash", "https://example.com/", "must not end with a slash", ""},
		{"query", "https://example.com?x=1", "must not have a query or fragment", ""},
		{"path while env set", "https://example.com/book", "origin without a path", "https://env.example.com"},
	}
	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.envBase != "" {
				t.Setenv(config.EnvBaseURL, tc.envBase)
			}
			before, err := os.ReadFile(cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			rec := env.get("/admin/business")
			if rec.Code != http.StatusOK {
				t.Fatalf("GET /admin/business: %d", rec.Code)
			}
			fh := extractFileHash(t, rec.Body.String())
			post := env.postForm("/admin/business", url.Values{
				"csrf_token":    {csrf},
				"file_hash":     {fh},
				"business_name": {"Peak Plumbing"},
				"time_zone":     {"America/New_York"},
				"time_format":   {"12h"},
				"base_url":      {tc.baseURL},
			})
			if post.Code != http.StatusBadRequest {
				t.Fatalf("POST base_url=%q: status = %d, want 400", tc.baseURL, post.Code)
			}
			if !strings.Contains(post.Body.String(), tc.wantErr) {
				t.Fatalf("POST base_url=%q: body missing %q", tc.baseURL, tc.wantErr)
			}
			after, err := os.ReadFile(cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatalf("POST base_url=%q modified config.toml", tc.baseURL)
			}
		})
	}

	// Valid origin with explicit port succeeds and persists.
	rec := env.get("/admin/business")
	fh := extractFileHash(t, rec.Body.String())
	post := env.postForm("/admin/business", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {fh},
		"business_name": {"Peak Plumbing"},
		"time_zone":     {"America/New_York"},
		"time_format":   {"12h"},
		"base_url":      {"https://book.example.com:8443"},
	})
	if post.Code != http.StatusSeeOther {
		t.Fatalf("POST valid origin base_url: %d\n%s", post.Code, post.Body.String())
	}
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.BaseURL != "https://book.example.com:8443" {
		t.Fatalf("BaseURL = %q, want https://book.example.com:8443", cfg.Server.BaseURL)
	}
}
