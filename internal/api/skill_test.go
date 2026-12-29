package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/ops"
)

func TestSkillMDAuthAndContent(t *testing.T) {
	e := newEnv(t, "data")

	// Unauthenticated returns 401.
	wantProblem(t, e.do("GET", "/api/skill.md", "", ""), http.StatusUnauthorized, CodeUnauthorized)

	// Cookie without bearer token is rejected.
	r := httptest.NewRequest("GET", "/api/skill.md", nil)
	r.AddCookie(&http.Cookie{Name: "penciled_admin", Value: "fake-session"})
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	wantProblem(t, rec, http.StatusUnauthorized, CodeUnauthorized)

	// Valid bearer token returns markdown onboarding with Cache-Control: no-store.
	tok := e.token(ops.ScopeRead, ops.ScopeBook)
	rec = e.do("GET", "/api/skill.md", tok, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/skill.md: %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/markdown") {
		t.Errorf("Content-Type = %q, want text/markdown", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Claude Code",
		"Codex",
		"Antigravity",
		"Cursor",
		"/mcp",
		"/api/v1",
		"penciled mcp",
		"list_slots",
		"create_booking",
		"penciled://day/today",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/api/skill.md missing %q", want)
		}
	}
	// Never echo the raw bearer token back into the markdown.
	if strings.Contains(body, tok) {
		t.Fatal("/api/skill.md echoed the raw bearer token")
	}

	// Non-GET method returns 405.
	rec = e.do("POST", "/api/skill.md", tok, "{}")
	wantProblem(t, rec, http.StatusMethodNotAllowed, CodeMethodNotAllowed)

	// Revoked token is immediately rejected.
	stored, err := e.svc.Store.APITokenByHash(context.Background(), ops.HashToken(tok))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Store.RevokeAPIToken(context.Background(), stored.ID, e.now); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, e.do("GET", "/api/skill.md", tok, ""), http.StatusUnauthorized, CodeUnauthorized)
}
