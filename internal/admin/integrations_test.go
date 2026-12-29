package admin_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/admin"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakegoogle"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakeics"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

func TestCalendarsICSAndGoogleFlow(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_FEEDS", "1")
	const (
		gClientID     = "test-client-id-123"
		gClientSecret = "SUPER-SECRET-GOOGLE-8888"
	)
	fg := fakegoogle.New(gClientID, gClientSecret)
	fg.AddCalendar("crew@group.calendar.google.com")
	fgSrv := httptest.NewServer(fg.Handler())
	t.Cleanup(fgSrv.Close)

	icsSrv := httptest.NewServer(fakeics.Handler(filepath.Join("..", "..", "testdata", "feeds")))
	t.Cleanup(icsSrv.Close)

	ep := calendar.Endpoints{
		AuthURL:  fgSrv.URL + "/o/oauth2/auth",
		TokenURL: fgSrv.URL + "/token",
		APIBase:  fgSrv.URL + "/calendar/v3",
	}
	env := newTestEnvWithGoogle(t, true, ep)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Add an ICS feed.
	rec := env.get("/admin/calendars")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/calendars: %d", rec.Code)
	}
	fh := extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/calendars/ics", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"ics_name":   {"work"},
		"ics_url":    {icsSrv.URL + "/work.ics"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("add ICS: %d\n%s", rec.Code, rec.Body.String())
	}

	// Sync now.
	rec = env.postForm("/admin/calendars/sync", url.Values{"csrf_token": {csrf}})
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "flash=synced") {
		t.Fatalf("sync ICS: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// Save Google credentials.
	rec = env.get("/admin/calendars")
	fh = extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/calendars/google/credentials", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {fh},
		"client_id":     {gClientID},
		"client_secret": {gClientSecret},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save google creds: %d\n%s", rec.Code, rec.Body.String())
	}

	// Start web OAuth redirect flow.
	rec = env.postForm("/admin/calendars/google/start", url.Values{"csrf_token": {csrf}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("google start: %d", rec.Code)
	}
	authURL := rec.Header().Get("Location")
	if !strings.HasPrefix(authURL, ep.AuthURL) {
		t.Fatalf("unexpected auth redirect: %q", authURL)
	}

	// Hit fake Google auth endpoint without following redirects to get the callback URL.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noFollow.Get(authURL)
	if err != nil {
		t.Fatalf("GET fake google auth: %v", err)
	}
	resp.Body.Close()
	cbURL, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse callback URL: %v", err)
	}
	// Complete callback in the authenticated admin session.
	cbRec := env.get(cbURL.RequestURI())
	if cbRec.Code != http.StatusSeeOther || !strings.Contains(cbRec.Header().Get("Location"), "flash=google_connected") {
		t.Fatalf("google callback: %d %q", cbRec.Code, cbRec.Header().Get("Location"))
	}
	if !calendar.Connected(env.dir) {
		t.Fatal("expected Google to be connected after callback")
	}

	// Calendars page now lists Google calendars; update busy & write.
	rec = env.get("/admin/calendars")
	if !strings.Contains(rec.Body.String(), "crew@group.calendar.google.com") {
		t.Fatal("calendars page missing crew calendar from Google")
	}
	fh = extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/calendars/google/calendars", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"busy":       {"primary", "crew@group.calendar.google.com"},
		"write":      {"primary"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save google calendars: %d", rec.Code)
	}

	// Disconnect Google.
	rec = env.get("/admin/calendars?confirm=google-disconnect")
	_, panel, found := strings.Cut(rec.Body.String(), `method="post" action="/admin/calendars/google/disconnect"`)
	form, _, closed := strings.Cut(panel, "</form>")
	if rec.Code != http.StatusOK || !found || !closed || extractCSRF(t, form) != csrf {
		t.Fatal("Google disconnect confirmation missing POST form with session token")
	}
	rec = env.postForm("/admin/calendars/google/disconnect", url.Values{"csrf_token": {csrf}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("disconnect google: %d", rec.Code)
	}
	if calendar.Connected(env.dir) {
		t.Fatal("expected Google to be disconnected")
	}

	// Remove ICS feed.
	rec = env.get("/admin/calendars")
	fh = extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/calendars/ics/remove", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"ics_name":   {"work"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("remove ICS: %d", rec.Code)
	}
	cfg, _ := config.LoadConfig(env.dir)
	if len(cfg.Calendar.ICS) != 0 {
		t.Fatalf("expected 0 ICS feeds, got %d", len(cfg.Calendar.ICS))
	}
}

func TestMailSettingsTestMessageAndSecretScan(t *testing.T) {
	const (
		smtpSecret    = "SUPER-SECRET-SMTP-9999"
		googleSecret  = "SUPER-SECRET-GOOGLE-8888"
		ownerPassword = "owner-secret-pass-123"
	)
	smtpSrv, err := fakesmtp.Start(fakesmtp.Options{
		Username: "shop",
		Password: smtpSecret,
	})
	if err != nil {
		t.Fatalf("fakesmtp.Start: %v", err)
	}
	t.Cleanup(func() { _ = smtpSrv.Close() })

	fg := fakegoogle.New("cid-secret-test", googleSecret)
	fgSrv := httptest.NewServer(fg.Handler())
	t.Cleanup(fgSrv.Close)
	ep := calendar.Endpoints{
		AuthURL:  fgSrv.URL + "/o/oauth2/auth",
		TokenURL: fgSrv.URL + "/token",
		APIBase:  fgSrv.URL + "/calendar/v3",
	}

	env := newTestEnvWithGoogle(t, true, ep)
	csrf := env.signIn(t, ownerPassword)

	// Configure mail through admin.
	rec := env.get("/admin/mail")
	fh := extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/mail", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"host":       {"127.0.0.1"},
		"port":       {strconv.Itoa(smtpSrv.Port())},
		"security":   {"none"},
		"username":   {"shop"},
		"password":   {smtpSecret},
		"from":       {"Fixture Plumbing <bookings@example.com>"},
		"owner_to":   {"owner@example.com"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/mail: %d\n%s", rec.Code, rec.Body.String())
	}

	// Saving again with blank password keeps existing password_file.
	rec = env.get("/admin/mail")
	fh = extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/mail", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"host":       {"127.0.0.1"},
		"port":       {strconv.Itoa(smtpSrv.Port())},
		"security":   {"none"},
		"username":   {"shop"},
		"password":   {""},
		"from":       {"Fixture Plumbing <bookings@example.com>"},
		"owner_to":   {"owner@example.com"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/mail blank pw: %d\n%s", rec.Code, rec.Body.String())
	}

	// Send test message.
	rec = env.postForm("/admin/mail/test", url.Values{
		"csrf_token": {csrf},
		"test_to":    {"owner@example.com"},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Test message sent") {
		t.Fatalf("POST /admin/mail/test: %d\n%s", rec.Code, rec.Body.String())
	}
	if len(smtpSrv.Messages()) != 1 {
		t.Fatalf("expected 1 SMTP message, got %d", len(smtpSrv.Messages()))
	}

	// Configure Google and connect so token file exists too.
	rec = env.get("/admin/calendars")
	fh = extractFileHash(t, rec.Body.String())
	env.postForm("/admin/calendars/google/credentials", url.Values{
		"csrf_token":    {csrf},
		"file_hash":     {fh},
		"client_id":     {"cid-secret-test"},
		"client_secret": {googleSecret},
	})
	startRec := env.postForm("/admin/calendars/google/start", url.Values{"csrf_token": {csrf}})
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, _ := noFollow.Get(startRec.Header().Get("Location"))
	resp.Body.Close()
	cbURL, _ := url.Parse(resp.Header.Get("Location"))
	env.get(cbURL.RequestURI())

	// Collect every secret that must NEVER appear in any admin page HTML or log output.
	secrets := []string{smtpSecret, googleSecret, ownerPassword}
	if pwHash, err := os.ReadFile(admin.PasswordFilePath(env.dir)); err == nil {
		secrets = append(secrets, strings.TrimSpace(string(pwHash)))
	}
	if tokData, err := os.ReadFile(filepath.Join(env.dir, calendar.TokenFile)); err == nil {
		var tok struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		}
		if json.Unmarshal(tokData, &tok) == nil {
			if tok.AccessToken != "" {
				secrets = append(secrets, tok.AccessToken)
			}
			if tok.RefreshToken != "" {
				secrets = append(secrets, tok.RefreshToken)
			}
		}
	}
	for _, c := range env.cookies {
		if c.Name == "penciled_admin" && c.Value != "" {
			secrets = append(secrets, c.Value)
		}
	}

	pages := []string{
		"/admin",
		"/admin/event-types",
		"/admin/event-types/new",
		"/admin/event-types/intro-call",
		"/admin/business",
		"/admin/calendars",
		"/admin/mail",
		"/admin/password",
	}
	for _, p := range pages {
		r := env.get(p)
		body := r.Body.String()
		for _, sec := range secrets {
			if sec != "" && strings.Contains(body, sec) {
				t.Errorf("page %s leaked secret %q", p, sec)
			}
		}
	}
	logOut := env.logText()
	for _, sec := range secrets {
		if sec != "" && strings.Contains(logOut, sec) {
			t.Errorf("logs leaked secret %q: %s", sec, fmt.Sprintf("%.200s", logOut))
		}
	}
}
