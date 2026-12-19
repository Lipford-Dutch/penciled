package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/ops"
)

func TestListEventTypesCancelCutoff(t *testing.T) {
	e := newTestEnv(t, "data")
	path := filepath.Join(e.svc.DataDir, "types", "intro-call.toml")
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte("cancel_cutoff = \"2h\"\n"), old...), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ := e.callTool(e.token(ops.ScopeRead), "list_event_types", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, `"cancel_cutoff_minutes": 120`) {
		t.Fatalf("list_event_types lacks cancel_cutoff_minutes 120: %+v", res)
	}
}
