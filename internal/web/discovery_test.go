package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/ops"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func newDiscoveryTestServer(t *testing.T) (*Server, *booking.Service) {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "data"))); err != nil {
		t.Fatal(err)
	}
	// Populate owner PII in config.toml so we can verify zero PII leaks.
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Business.Name = "Secret Owner Plumbing LLC"
	cfg.Business.Email = "owner-private@example.com"
	cfg.Business.Phone = "+1 555-999-8888"
	if _, err := config.SaveConfig(dir, cfg, ""); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	svc := &booking.Service{DataDir: dir, Store: st, Logf: t.Logf}

	// Create a customer booking and an API token to verify neither leaks.
	if _, err := svc.Book(context.Background(), booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Customer Jane Doe",
		Email: "jane-customer@example.com",
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ops.CreateToken(context.Background(), st, "my-secret-agent", []string{ops.ScopeRead}, now); err != nil {
		t.Fatal(err)
	}

	srv, err := New(svc, Options{Now: func() time.Time { return now }, Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	return srv, svc
}

func TestAgentDiscoveryEnabledZeroPII(t *testing.T) {
	srv, _ := newDiscoveryTestServer(t)

	pii := []string{
		"Secret Owner Plumbing LLC",
		"owner-private@example.com",
		"555-999-8888",
		"Customer Jane Doe",
		"jane-customer@example.com",
		"my-secret-agent",
	}

	// GET /llms.txt
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/llms.txt", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /llms.txt: %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("/llms.txt Content-Type = %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{"/.well-known/penciled.json", "/api/skill.md", "/mcp", "/api/v1/openapi.json", "pen_v1_", "penciled mcp"} {
		if !strings.Contains(body, want) {
			t.Errorf("/llms.txt missing %q", want)
		}
	}
	for _, secret := range pii {
		if strings.Contains(body, secret) {
			t.Errorf("/llms.txt leaked PII/secret %q", secret)
		}
	}

	// GET /.well-known/penciled.json
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/penciled.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /.well-known/penciled.json: %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("/.well-known/penciled.json Content-Type = %q", ct)
	}
	jsonBody := rec.Body.String()
	for _, secret := range pii {
		if strings.Contains(jsonBody, secret) {
			t.Errorf("/.well-known/penciled.json leaked PII/secret %q", secret)
		}
	}
	var doc wellKnownDoc
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal well-known: %v", err)
	}
	if doc.Service != "penciled" || doc.Endpoints.MCP != "/mcp" || doc.Endpoints.SkillMD != "/api/skill.md" || doc.Auth.TokenPrefix != "pen_v1_" {
		t.Fatalf("unexpected well-known doc: %+v", doc)
	}
}

func TestAgentDiscoveryToggle(t *testing.T) {
	srv, svc := newDiscoveryTestServer(t)

	// Disabled via PENCILED_AGENT_DISCOVERY=false returns 404.
	t.Setenv(config.EnvAgentDiscovery, "false")
	for _, path := range []string{"/llms.txt", "/.well-known/penciled.json"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s with env=false: got %d, want 404", path, rec.Code)
		}
	}

	// Disabled via config.toml (agent_discovery = false) returns 404 when env unset.
	t.Setenv(config.EnvAgentDiscovery, "")
	cfg, err := config.LoadConfig(svc.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Server.SetAgentDiscovery(false)
	if _, err := config.SaveConfig(svc.DataDir, cfg, ""); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/llms.txt", "/.well-known/penciled.json"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s with config=false: got %d, want 404", path, rec.Code)
		}
	}

	// Env override PENCILED_AGENT_DISCOVERY=true re-enables even when config is false.
	t.Setenv(config.EnvAgentDiscovery, "true")
	for _, path := range []string{"/llms.txt", "/.well-known/penciled.json"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s with env=true: got %d, want 200", path, rec.Code)
		}
	}
}
