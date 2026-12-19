package admin_test

import (
	"net/url"
	"strings"
	"testing"
)

func TestWebhookAdmin(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_WEBHOOKS", "")
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	const path = "/admin/webhooks"
	form := url.Values{"name": {"Orders"}, "url": {"https://127.0.0.1"}, "event": {"booking.created"}}
	if rec := env.postForm(path, form); rec.Code != 403 {
		t.Fatal(rec.Code)
	}
	form.Set("csrf_token", csrf)
	if rec := env.postForm(path, form); rec.Code != 422 {
		t.Fatal(rec.Code)
	}
	form.Set("url", "https://example.com/private-path")
	rec := env.postForm(path, form)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(rec.Code)
	}
	wantAll(t, "created", rec.Body.String(), "whsec_", "Orders", "example.com")
	for _, action := range []string{"disable", "enable", "test", "delete"} {
		if rec := env.postForm(path+"/1", url.Values{"action": {action}, "csrf_token": {csrf}}); rec.Code != 303 {
			t.Fatal(action, rec.Code)
		}
		page := env.get(path).Body.String()
		if strings.Contains(page, "whsec_") || strings.Contains(page, "private-path") {
			t.Fatal("credential exposed")
		}
		wantAll(t, action, page, map[string]string{"disable": "Disabled", "enable": "Enabled", "test": "webhook.test", "delete": "No webhooks yet"}[action])
	}
}
