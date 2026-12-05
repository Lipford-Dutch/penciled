package admin_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/admin"
	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

// testSetupCode stands for PENCILED_SETUP_CODE in tests that do not set their own.
const testSetupCode = "test-setup-code-1234"

type testEnv struct {
	dir     string
	st      *store.Store
	svc     *booking.Service
	webSrv  *web.Server
	adm     *admin.Handler
	now     time.Time
	code    string
	logsMu  sync.Mutex
	logs    strings.Builder
	cookies []*http.Cookie
}

func (e *testEnv) logText() string {
	e.logsMu.Lock()
	defer e.logsMu.Unlock()
	return e.logs.String()
}

func newTestEnv(t *testing.T, withPassword bool) *testEnv {
	return newTestEnvWithGoogle(t, withPassword, calendar.Endpoints{})
}

func newTestEnvWithGoogle(t *testing.T, withPassword bool, ep calendar.Endpoints) *testEnv {
	t.Helper()
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatalf("config.Init: %v", err)
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	env := &testEnv{
		dir:  dir,
		st:   st,
		now:  time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC),
		code: testSetupCode,
	}
	logf := func(format string, args ...any) {
		e := fmt.Sprintf(format, args...)
		env.logsMu.Lock()
		env.logs.WriteString(e)
		env.logs.WriteByte('\n')
		env.logsMu.Unlock()
	}
	env.svc = &booking.Service{
		DataDir: dir,
		Store:   st,
		Logf:    logf,
	}
	ws, err := web.New(env.svc, web.Options{
		Now:  func() time.Time { return env.now },
		Logf: logf,
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	adm, err := admin.New(env.svc, admin.Options{
		Now:             func() time.Time { return env.now },
		Logf:            logf,
		Assets:          ws,
		GoogleEndpoints: ep,
		SetupCode:       func() string { return env.code },
	})
	if err != nil {
		t.Fatalf("admin.New: %v", err)
	}
	ws.MountAdmin(adm)
	env.webSrv = ws
	env.adm = adm

	if withPassword {
		if err := admin.SetPassword(context.Background(), dir, st, "owner-secret-pass-123"); err != nil {
			t.Fatalf("SetPassword: %v", err)
		}
	}
	return env
}

func (e *testEnv) do(req *http.Request) *httptest.ResponseRecorder {
	if req.RemoteAddr == "" {
		req.RemoteAddr = "127.0.0.1:40000"
	}
	for _, c := range e.cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.webSrv.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		e.setCookie(c)
	}
	return rec
}

func (e *testEnv) setCookie(c *http.Cookie) {
	for i, existing := range e.cookies {
		if existing.Name == c.Name {
			if c.MaxAge < 0 {
				e.cookies = append(e.cookies[:i], e.cookies[i+1:]...)
			} else {
				e.cookies[i] = c
			}
			return
		}
	}
	if c.MaxAge >= 0 {
		e.cookies = append(e.cookies, c)
	}
}

func (e *testEnv) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	return e.do(req)
}

// postForm posts vals. A setup form that sets a password and names no setup
// code is given the env's, as an owner who read it would type it.
func (e *testEnv) postForm(path string, vals url.Values) *httptest.ResponseRecorder {
	if path == "/admin/setup" && vals.Has("password") && !vals.Has("setup_code") {
		vals.Set("setup_code", e.adm.SetupCode())
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(vals.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return e.do(req)
}

var csrfRe = regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`)

func extractCSRF(t *testing.T, body string) string {
	t.Helper()
	m := csrfRe.FindStringSubmatch(body)
	if len(m) < 2 {
		t.Fatalf("csrf_token not found in response body")
	}
	return m[1]
}

func (e *testEnv) signIn(t *testing.T, password string) string {
	t.Helper()
	rec := e.get("/admin/sign-in")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/sign-in: status %d", rec.Code)
	}
	tok := extractCSRF(t, rec.Body.String())
	rec = e.postForm("/admin/sign-in", url.Values{
		"csrf_token": {tok},
		"password":   {password},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/sign-in: status %d, body: %s", rec.Code, rec.Body.String())
	}
	dash := e.get("/admin")
	if dash.Code != http.StatusOK {
		t.Fatalf("GET /admin after sign-in: status %d", dash.Code)
	}
	return extractCSRF(t, dash.Body.String())
}
