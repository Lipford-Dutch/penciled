package admin_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/ops"
)

var createdTokenRe = regexp.MustCompile(`data-created-token="true">([^<]+)</code>`)

func TestAdminTokensCRUDAndImmediateRevocation(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Empty state renders cleanly.
	rec := env.get("/admin/tokens")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/tokens: %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	wantAll(t, "empty tokens", rec.Body.String(), "API tokens", "No API tokens yet", "/mcp", "/api/skill.md")

	// Missing CSRF on create is rejected.
	if rec := env.postForm("/admin/tokens", url.Values{
		"name":  {"bad-csrf"},
		"scope": {"read"},
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("POST /admin/tokens without CSRF: got %d, want 403", rec.Code)
	}

	// Validation: missing name and missing scope return 422.
	if rec := env.postForm("/admin/tokens", url.Values{
		"csrf_token": {csrf},
		"name":       {""},
		"scope":      {"read"},
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing name: got %d, want 422", rec.Code)
	}
	if rec := env.postForm("/admin/tokens", url.Values{
		"csrf_token": {csrf},
		"name":       {"no-scope"},
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing scope: got %d, want 422", rec.Code)
	}
	if rec := env.postForm("/admin/tokens", url.Values{
		"csrf_token": {csrf},
		"name":       {"bad-scope"},
		"scope":      {"superuser"},
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown scope: got %d, want 422", rec.Code)
	}

	// Create a read+book token.
	rec = env.postForm("/admin/tokens", url.Values{
		"csrf_token": {csrf},
		"name":       {"Claude Code laptop"},
		"scope":      {"read", "book"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /admin/tokens: %d\n%s", rec.Code, rec.Body.String())
	}
	m := createdTokenRe.FindStringSubmatch(rec.Body.String())
	if len(m) != 2 {
		t.Fatalf("created token not shown in response:\n%s", rec.Body.String())
	}
	rawToken := m[1]
	if !ops.WellFormed(rawToken) {
		t.Fatalf("created token %q is not well-formed", rawToken)
	}
	wantAll(t, "create response", rec.Body.String(), "Claude Code laptop", "read, book", "Copy your new token now")

	// Subsequent GET must NOT show the raw token again, only the hint and metadata.
	rec = env.get("/admin/tokens")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/tokens after create: %d", rec.Code)
	}
	wantNone(t, "list after create", rec.Body.String(), rawToken, "data-created-token")
	wantAll(t, "list after create", rec.Body.String(), "Claude Code laptop", rawToken[:len(ops.TokenPrefix)+6]+"…", "read, book", "Active", "Never used")

	// Token authenticates via ops.Service and updates last_used_at.
	opsSvc := ops.New(env.svc, ops.Options{Now: func() time.Time { return env.now.Add(5 * time.Minute) }, Logf: t.Logf})
	caller, err := opsSvc.Authenticate(context.Background(), rawToken)
	if err != nil {
		t.Fatalf("Authenticate newly created token: %v", err)
	}
	if !caller.Can(ops.OpListEventTypes) || !caller.Can(ops.OpCreateBooking) {
		t.Fatalf("caller missing expected read/book scopes")
	}

	// After use, GET /admin/tokens displays last-used timestamp instead of "Never used".
	rec = env.get("/admin/tokens")
	wantNone(t, "list after use", rec.Body.String(), "Never used")

	// Revoke via POST /admin/tokens/{id}/revoke.
	revokePath := fmt.Sprintf("/admin/tokens/%d/revoke", caller.TokenID())
	if rec := env.postForm(revokePath, url.Values{}); rec.Code != http.StatusForbidden {
		t.Fatalf("revoke without CSRF: got %d, want 403", rec.Code)
	}
	rec = env.postForm(revokePath, url.Values{"csrf_token": {csrf}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/tokens?revoked=1" {
		t.Fatalf("POST revoke: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// Revocation takes effect immediately on ops.Service.Authenticate.
	if _, err := opsSvc.Authenticate(context.Background(), rawToken); !errors.Is(err, ops.ErrUnauthorized) {
		t.Fatalf("Authenticate after revoke: got %v, want ErrUnauthorized", err)
	}

	// Revoked token is listed as Revoked without a Revoke button.
	rec = env.get("/admin/tokens?revoked=1")
	wantAll(t, "after revoke", rec.Body.String(), "Token revoked", "Revoked")
	wantNone(t, "after revoke", rec.Body.String(), revokePath)

	// Revoking a missing id returns 404.
	if rec := env.postForm("/admin/tokens/99999/revoke", url.Values{"csrf_token": {csrf}}); rec.Code != http.StatusNotFound {
		t.Fatalf("revoke missing id: got %d, want 404", rec.Code)
	}
}
