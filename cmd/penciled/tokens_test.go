package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/web"
)

func TestCLITokens(t *testing.T) {
	dir := fixtureCopy(t)
	t.Setenv("PENCILED_DATA", dir)

	expect(t, exitUsage, "tokens")
	expect(t, exitUsage, "tokens", "frob")
	expect(t, exitUsage, "tokens", "create")                                  // no name
	expect(t, exitUsage, "tokens", "create", "--name", "x", "--scope", "own") // bad scope
	expect(t, exitUsage, "tokens", "revoke")
	expect(t, exitNotFound, "tokens", "revoke", "9")

	if out := expect(t, exitOK, "tokens", "list"); !strings.Contains(out, "(no tokens)") {
		t.Errorf("empty list = %q", out)
	}

	code, out, errs := call(t, "tokens", "create", "--name", "laptop agent", fixedNow)
	if code != exitOK || !strings.Contains(out, "pen_v1_") || !strings.Contains(out, "(read)") || !strings.Contains(errs, "only time") {
		t.Fatalf("create: %d %q %q", code, out, errs)
	}
	out = expect(t, exitOK, "tokens", "create", "--name", "booker", "--scope", "book,read", "--json", fixedNow)
	var made jsonToken
	if err := json.Unmarshal([]byte(out), &made); err != nil {
		t.Fatal(err)
	}
	if made.ID != 2 || !strings.HasPrefix(made.Token, "pen_v1_") || strings.Join(made.Scopes, ",") != "read,book" || made.CreatedAt != "2027-03-01T12:00:00Z" {
		t.Fatalf("create --json = %+v", made)
	}

	// list never shows a token, only its hint.
	out = expect(t, exitOK, "tokens", "list", "--json")
	if strings.Contains(out, made.Token) || strings.Contains(out, `"token"`) {
		t.Fatalf("list leaks a token:\n%s", out)
	}
	var list []jsonToken
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 2 || list[1].Hint == "" {
		t.Fatalf("list = %+v, %v", list, err)
	}

	// The token works against the API served by `serve`, until revoked.
	var stderr bytes.Buffer
	svc, closeSvc, err := openService(context.Background(), dir, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	defer closeSvc()
	handler, _, err := newWebServer(svc, web.Options{
		Now:  func() time.Time { return time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC) },
		Logf: func(string, ...any) {},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if rec := get("/api/v1/types", made.Token); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "intro-call") {
		t.Fatalf("GET /api/v1/types = %d %s", rec.Code, rec.Body.String())
	}
	if rec := get("/api/v1/nope", made.Token); rec.Code != http.StatusNotFound || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("unknown API path = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	out = expect(t, exitOK, "tokens", "revoke", "2", "--json", fixedNow)
	if !strings.Contains(out, `"revoked_at": "2027-03-01T12:00:00Z"`) {
		t.Errorf("revoke --json = %s", out)
	}
	if rec := get("/api/v1/types", made.Token); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d", rec.Code)
	}
	if out := expect(t, exitOK, "tokens", "list"); !strings.Contains(out, "revoked") || !strings.Contains(out, "used 2027-03-01T12:00:00Z") {
		t.Errorf("list after revoke = %q", out)
	}
}
