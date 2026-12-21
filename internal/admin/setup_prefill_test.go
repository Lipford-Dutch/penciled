package admin_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/admin"
)

func setupPage(env *testEnv, path, remote string, hdr map[string]string) string {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = remote
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	return env.do(req).Body.String()
}

// Bug 5 of #61: the desktop app's first-run page arrives with its setup code
// filled in. Every other case behaves as before: nothing is filled in.
func TestSetupCodePrefillOnlyForDesktopLoopback(t *testing.T) {
	env := newTestEnv(t, false)
	filled := `value="` + testSetupCode + `"`
	withCode := "/admin/setup?code=" + testSetupCode

	t.Setenv(admin.EnvSetupPrefill, "")
	if body := setupPage(env, withCode, "127.0.0.1:5000", nil); strings.Contains(body, filled) {
		t.Fatal("prefilled without PENCILED_SETUP_PREFILL (a server install)")
	}

	t.Setenv(admin.EnvSetupPrefill, "1")
	body := setupPage(env, withCode, "127.0.0.1:5000", nil)
	if !strings.Contains(body, filled) || !strings.Contains(body, "desktop app filled this in") {
		t.Fatalf("desktop loopback request was not prefilled:\n%s", body)
	}
	if body := setupPage(env, "/admin/setup?code="+testSetupCode, "[::1]:5000", nil); !strings.Contains(body, filled) {
		t.Fatal("IPv6 loopback request was not prefilled")
	}

	for name, tc := range map[string]struct {
		path, remote string
		hdr          map[string]string
	}{
		"no code in URL":     {"/admin/setup", "127.0.0.1:5000", nil},
		"wrong code":         {"/admin/setup?code=guess-1234", "127.0.0.1:5000", nil},
		"remote peer":        {withCode, "203.0.113.9:5000", nil},
		"LAN peer":           {withCode, "192.168.1.30:5000", nil},
		"via proxy (XFF)":    {withCode, "127.0.0.1:5000", map[string]string{"X-Forwarded-For": "203.0.113.9"}},
		"via proxy (Fwd)":    {withCode, "127.0.0.1:5000", map[string]string{"Forwarded": "for=203.0.113.9"}},
		"via proxy (RealIP)": {withCode, "127.0.0.1:5000", map[string]string{"X-Real-IP": "203.0.113.9"}},
	} {
		if body := setupPage(env, tc.path, tc.remote, tc.hdr); strings.Contains(body, filled) || strings.Contains(body, "desktop app filled") {
			t.Errorf("%s: setup code was prefilled", name)
		}
	}

	// A code penciled generated (no PENCILED_SETUP_CODE) is never prefilled,
	// even when the caller names it.
	env.code = ""
	generated := env.adm.SetupCode()
	if body := setupPage(env, "/admin/setup?code="+generated, "127.0.0.1:5000", nil); strings.Contains(body, `value="`+generated+`"`) {
		t.Fatal("generated setup code was prefilled")
	}
}
