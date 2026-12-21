package admin_test

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// signInCookies loads the sign-in page and signs in, with every request
// arriving from remote with hdr (and over TLS when overTLS), and returns
// the pre-session CSRF cookie and the session cookie.
func signInCookies(t *testing.T, env *testEnv, remote string, hdr map[string]string, overTLS bool) (pre, sess *http.Cookie) {
	t.Helper()
	send := func(req *http.Request) *httptest.ResponseRecorder {
		req.RemoteAddr = remote
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		if overTLS {
			req.TLS = &tls.ConnectionState{}
		}
		return env.do(req)
	}
	page := send(httptest.NewRequest(http.MethodGet, "/admin/sign-in", nil))
	for _, c := range page.Result().Cookies() {
		if c.Name != "penciled_admin" {
			pre = c
		}
	}
	form := url.Values{"csrf_token": {extractCSRF(t, page.Body.String())}, "password": {"owner-secret-pass-123"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/sign-in", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := send(req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("sign-in from %s: %d\n%s", remote, rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "penciled_admin" {
			sess = c
		}
	}
	if pre == nil || sess == nil {
		t.Fatalf("sign-in from %s did not set both cookies (pre=%v sess=%v)", remote, pre, sess)
	}
	return pre, sess
}

func setBaseAndProxies(t *testing.T, env *testEnv, base string, proxies []string) {
	t.Helper()
	t.Setenv(config.EnvBaseURL, "")
	t.Setenv(config.EnvTrustedProxies, "")
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Server.BaseURL = base
	cfg.Server.TrustedProxies = proxies
	if _, err := config.SaveConfig(env.dir, cfg, ""); err != nil {
		t.Fatal(err)
	}
}

// Secure follows the request, not base_url. One environment serves every
// case: each one only changes config.toml, and a password hash under -race
// is the slow part of these tests.
func TestCookieSecureFollowsTheRequest(t *testing.T) {
	env := newTestEnv(t, true)
	cases := []struct {
		name    string
		base    string
		proxies []string
		remote  string
		hdr     map[string]string
		overTLS bool
		want    bool
	}{
		// The desktop app reaches penciled over plain http on 127.0.0.1 even
		// when the public address is https: Secure cookies would be dropped.
		{"plain-http loopback, https base_url", "https://book.example.com", nil, "127.0.0.1:50000", nil, false, false},
		{"untrusted peer sending X-Forwarded-Proto", "https://book.example.com", nil, "203.0.113.9:50000", map[string]string{"X-Forwarded-Proto": "https"}, false, false},
		{"Caddy or cloudflared on loopback", "http://127.0.0.1:3003", nil, "127.0.0.1:50000", map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "198.51.100.7"}, false, true},
		{"Docker proxy in trusted_proxies", "http://127.0.0.1:3003", []string{"172.17.0.0/16"}, "172.17.0.2:50000", map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "198.51.100.7"}, false, true},
		{"TLS on the connection", "http://127.0.0.1:3003", nil, "198.51.100.7:50000", nil, true, true},
	}
	for _, tc := range cases {
		env.cookies = nil // each case starts signed out
		setBaseAndProxies(t, env, tc.base, tc.proxies)
		pre, sess := signInCookies(t, env, tc.remote, tc.hdr, tc.overTLS)
		if pre.Secure != tc.want || sess.Secure != tc.want {
			t.Errorf("%s: Secure pre=%v sess=%v, want %v", tc.name, pre.Secure, sess.Secure, tc.want)
		}
	}
}
