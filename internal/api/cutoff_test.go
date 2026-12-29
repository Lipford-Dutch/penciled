package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/ops"
)

// The event type shape carries cancel_cutoff_minutes (always present).
func TestEventTypeCancelCutoffMinutes(t *testing.T) {
	e := newEnv(t, "data")
	path := filepath.Join(e.svc.DataDir, "types", "intro-call.toml")
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte("cancel_cutoff = \"24h\"\n"), old...), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := e.do(http.MethodGet, "/api/v1/types", e.token(ops.ScopeRead), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	types := decodeAs[struct {
		Data []map[string]any `json:"types"`
	}](t, rec)
	got := map[string]any{}
	for _, et := range types.Data {
		got[et["slug"].(string)] = et["cancel_cutoff_minutes"]
	}
	if got["intro-call"] != float64(1440) || got["estimate-visit"] != float64(0) {
		t.Errorf("cancel_cutoff_minutes = %v (body %s)", got, strings.TrimSpace(rec.Body.String()))
	}
}
