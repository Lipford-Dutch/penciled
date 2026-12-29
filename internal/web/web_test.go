package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

var fixedNow = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

type testEnv struct {
	srv     *Server
	svc     *booking.Service
	dataDir string
	mu      sync.Mutex
	logs    bytes.Buffer
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newEnvFrom(t, "data")
}

// newEnvFrom serves a copy of testdata/<fixture>.
func newEnvFrom(t *testing.T, fixture string) *testEnv {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", fixture))); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	env := &testEnv{dataDir: dir}
	env.svc = &booking.Service{
		DataDir: dir,
		Store:   st,
		Logf:    env.logf,
	}
	srv, err := New(env.svc, Options{
		Now:  func() time.Time { return fixedNow },
		Logf: env.logf,
	})
	if err != nil {
		t.Fatal(err)
	}
	env.srv = srv
	return env
}

func (e *testEnv) logf(format string, args ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fmt.Fprintf(&e.logs, format+"\n", args...)
}

func (e *testEnv) logText() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.logs.String()
}

func (e *testEnv) get(target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) postForm(target string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func assertSecurityHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP = %q, want default-src 'self' and frame-ancestors 'none'", csp)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
}

func TestIndexAndDisabledType(t *testing.T) {
	env := newTestEnv(t)

	// Add a disabled event type to ensure it is hidden from / and 404s directly.
	disabledToml := `
name = "Paused service"
kind = "exact"
length = "30m"
how_far_ahead = "14d"
enabled = false
[hours]
mon = ["09:00-12:00"]
`
	if err := os.WriteFile(filepath.Join(env.dataDir, "types", "paused.toml"), []byte(disabledToml), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := env.get("/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	assertSecurityHeaders(t, rec)
	body := rec.Body.String()
	for _, want := range []string{"Fixture Plumbing &amp; Heating", "Estimate visit", "Intro call", `href="/estimate-visit"`, `href="/intro-call"`} {
		if !strings.Contains(body, want) {
			t.Errorf("GET / missing %q", want)
		}
	}
	if strings.Contains(body, "Paused service") {
		t.Errorf("GET / showed disabled event type")
	}
	if strings.Contains(strings.ToLower(body), "<script") {
		t.Errorf("GET / contains <script tag")
	}

	if rec := env.get("/paused"); rec.Code != http.StatusNotFound {
		t.Errorf("GET /paused status = %d, want 404", rec.Code)
	}
	if rec := env.get("/nope"); rec.Code != http.StatusNotFound {
		t.Errorf("GET /nope status = %d, want 404", rec.Code)
	}
	if rec := env.get("/admin"); rec.Code != http.StatusNotFound {
		t.Errorf("GET /admin status = %d, want 404", rec.Code)
	}
}

func TestPickerExactWindowAndZone(t *testing.T) {
	env := newTestEnv(t)

	// Exact type: intro-call on 2027-03-12 (Friday, EST = UTC-5).
	rec := env.get("/intro-call?day=2027-03-12")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /intro-call status = %d", rec.Code)
	}
	assertSecurityHeaders(t, rec)
	body := rec.Body.String()
	for _, want := range []string{
		"Intro call",
		"Friday, March 12, 2027",
		"Times are shown in Eastern Time (New York).",
		`value="2027-03-12T14:00:00Z"`,
		">9:00 AM<",
		`#slots"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("exact picker missing %q", want)
		}
	}

	// Changing tz to Europe/London alters displayed time (14:00) but keeps the UTC value.
	recLon := env.get("/intro-call?day=2027-03-12&tz=Europe/London")
	if recLon.Code != http.StatusOK {
		t.Fatalf("GET /intro-call?tz=Europe/London status = %d", recLon.Code)
	}
	bodyLon := recLon.Body.String()
	for _, want := range []string{
		"Times are shown in UK Time (London).",
		`value="2027-03-12T14:00:00Z"`,
		">2:00 PM<",
	} {
		if !strings.Contains(bodyLon, want) {
			t.Errorf("London picker missing %q", want)
		}
	}

	// Invalid tz falls back to event type default.
	recBadTZ := env.get("/intro-call?day=2027-03-12&tz=Mars/Phobos")
	if !strings.Contains(recBadTZ.Body.String(), "Times are shown in Eastern Time (New York).") {
		t.Errorf("invalid tz did not fall back to America/New_York")
	}

	// Window type: estimate-visit on 2027-03-12 (13:00-15:00 window has capacity 1).
	// Fill the 13:00-15:00 window (18:00Z) and verify it is hidden.
	wStart := time.Date(2027, 3, 12, 18, 0, 0, 0, time.UTC)
	if _, err := env.svc.Book(context.Background(), booking.Request{
		Type:  "estimate-visit",
		Start: wStart,
		Name:  "First",
		Email: "first@example.com",
	}, fixedNow); err != nil {
		t.Fatal(err)
	}

	recWin := env.get("/estimate-visit?day=2027-03-12")
	if recWin.Code != http.StatusOK {
		t.Fatalf("GET /estimate-visit status = %d", recWin.Code)
	}
	winBody := recWin.Body.String()
	if !strings.Contains(winBody, "8:00 AM to 10:00 AM") || !strings.Contains(winBody, "2 spots left") {
		t.Errorf("window picker missing open 8:00 AM to 10:00 AM window")
	}
	if strings.Contains(winBody, "13:00 to 15:00") {
		t.Errorf("window picker should hide full 13:00 to 15:00 window")
	}
}

func TestHealthzAndStatic(t *testing.T) {
	env := newTestEnv(t)

	rec := env.get("/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", rec.Code)
	}
	assertSecurityHeaders(t, rec)
	if strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Errorf("GET /healthz body = %q", rec.Body.String())
	}

	env.srv.RegisterStatusCheck(func() (string, string, string) {
		return "calendar", HealthDegraded, "sync failed"
	})
	rec2 := env.get("/healthz")
	if rec2.Code != http.StatusOK {
		t.Fatalf("degraded /healthz status = %d, want 200", rec2.Code)
	}
	var hr healthResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &hr); err != nil {
		t.Fatal(err)
	}
	if hr.Status != "degraded" {
		t.Errorf("degraded /healthz = %+v", hr)
	}
	if strings.Contains(rec2.Body.String(), "sync failed") || strings.Contains(rec2.Body.String(), "checks") {
		t.Errorf("public /healthz leaked internal detail: %s", rec2.Body.String())
	}

	// A check that says nothing can be booked makes the whole answer 503.
	env.srv.RegisterStatusCheck(func() (string, string, string) {
		return "calendar google:owner@example.com", HealthUnavailable, "never synced"
	})
	rec3 := env.get("/healthz")
	hr = healthResponse{}
	if err := json.Unmarshal(rec3.Body.Bytes(), &hr); err != nil {
		t.Fatal(err)
	}
	if rec3.Code != http.StatusServiceUnavailable || hr.Status != "unavailable" {
		t.Errorf("unavailable /healthz = %d %+v", rec3.Code, hr)
	}
	if strings.Contains(rec3.Body.String(), "owner@example.com") || strings.Contains(rec3.Body.String(), "never synced") {
		t.Errorf("public /healthz leaked owner email or error: %s", rec3.Body.String())
	}

	cssURL := env.srv.AssetPath("penciled.css")
	recCSS := env.get(cssURL)
	if recCSS.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d", cssURL, recCSS.Code)
	}
	if cc := recCSS.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("CSS Cache-Control = %q, want immutable", cc)
	}
	if rec := env.get("/static/wrong/penciled.css"); rec.Code != http.StatusNotFound {
		t.Errorf("wrong hash static status = %d, want 404", rec.Code)
	}
}
