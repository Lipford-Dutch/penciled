package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/ops"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

func TestMCPStdioCLI(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "data"))); err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_event_types","arguments":{}}}`,
		"",
	}, "\n")

	var stdout, stderr bytes.Buffer
	code := runMCP(context.Background(), globalFlags{
		dataDir: dir,
		now:     "2027-03-01T12:00:00Z",
	}, []string{"--scope", "read"}, strings.NewReader(input), &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("runMCP exit %d: stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "intro-call") {
		t.Fatalf("expected intro-call in stdio output: %s", stdout.String())
	}

	// `penciled mcp serve` alias also works.
	stdout.Reset()
	stderr.Reset()
	code = runMCP(context.Background(), globalFlags{dataDir: dir}, []string{"serve"}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &stdout, &stderr)
	if code != exitOK || !strings.Contains(stdout.String(), `"result":{}`) {
		t.Fatalf("runMCP serve exit %d: out=%s err=%s", code, stdout.String(), stderr.String())
	}
}

func TestWebServerMountsMCPDiscoveryAndSkill(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "data"))); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	svc, closeSvc, err := openService(context.Background(), dir, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	defer closeSvc()

	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	srv, _, err := newWebServer(svc, web.Options{
		Now:  func() time.Time { return now },
		Logf: t.Logf,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	tok, _, err := ops.CreateToken(context.Background(), svc.Store, "e2e", []string{ops.ScopeRead}, now)
	if err != nil {
		t.Fatal(err)
	}

	// Public discovery works without auth.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/llms.txt", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /llms.txt: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/penciled.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /.well-known/penciled.json: %d", rec.Code)
	}

	// /api/skill.md requires bearer token.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/skill.md", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth GET /api/skill.md: %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/skill.md", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Claude Code") {
		t.Fatalf("auth GET /api/skill.md: %d %s", rec.Code, rec.Body.String())
	}

	// POST /mcp requires bearer token and serves tools.
	req = httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_event_types","arguments":{}}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "intro-call") {
		t.Fatalf("POST /mcp: %d %s", rec.Code, rec.Body.String())
	}
}
