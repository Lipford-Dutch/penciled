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

// The desktop app reaches penciled over plain http on 127.0.0.1 even when the
// owner's public address is https: its cookies must not be Secure, or the
// webview drops them and sign-in never sticks.
func TestCookiesNotSecureOnPlainHTTPLoopback(t *testing.T) {
	env := newTestEnv(t, true)
	setBaseAndProxies(t, env, "https://book.example.com", nil)
	pre, sess := signInCookies(t, env, "127.0.0.1:50000", nil, false)
	if pre.Secure || sess.Secure {
		t.Fatalf("plain-http loopback got Secure cookies: pre=%v sess=%v", pre.Secure, sess.Secure)
	}
}

// An https deployment behind the documented proxies keeps Secure cookies.
func TestCookiesSecureBehindHTTPSProxyOrTLS(t *testing.T) {
	cases := map[string]struct {
		remote  string
		hdr     map[string]string
		proxies []string
		overTLS bool
	}{
		"Caddy or cloudflared on loopback": {"127.0.0.1:50000", map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "198.51.100.7"}, nil, false},
		"Docker proxy in trusted_proxies":  {"172.17.0.2:50000", map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "198.51.100.7"}, []string{"172.17.0.0/16"}, false},
		"TLS on the connection":            {"198.51.100.7:50000", nil, nil, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t, true)
			setBaseAndProxies(t, env, "http://127.0.0.1:3003", tc.proxies)
			pre, sess := signInCookies(t, env, tc.remote, tc.hdr, tc.overTLS)
			if !pre.Secure || !sess.Secure {
				t.Fatalf("https request got non-Secure cookies: pre=%v sess=%v", pre.Secure, sess.Secure)
			}
		})
	}
}

// X-Forwarded-Proto from a peer that is not a trusted proxy is ignored.
func TestCookiesIgnoreForwardedProtoFromUntrustedPeer(t *testing.T) {
	env := newTestEnv(t, true)
	setBaseAndProxies(t, env, "https://book.example.com", nil)
	pre, sess := signInCookies(t, env, "203.0.113.9:50000", map[string]string{"X-Forwarded-Proto": "https"}, false)
	if pre.Secure || sess.Secure {
		t.Fatalf("untrusted X-Forwarded-Proto made cookies Secure: pre=%v sess=%v", pre.Secure, sess.Secure)
	}
}
