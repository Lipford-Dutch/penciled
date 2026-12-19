package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/ops"
)

func TestMCPMultiCrewBookingAndDaySheet(t *testing.T) {
	e := newTestEnv(t, "data")
	cfgPath := filepath.Join(e.svc.DataDir, "config.toml")
	old, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	crewsTOML := "\n[[crews]]\nslug = \"truck-1\"\nname = \"Truck 1\"\n\n[[crews]]\nslug = \"truck-2\"\nname = \"Truck 2\"\n"
	if err := os.WriteFile(cfgPath, append(old, []byte(crewsTOML)...), 0o600); err != nil {
		t.Fatal(err)
	}

	tok := e.token(ops.ScopeRead, ops.ScopeBook)
	res, _ := e.callTool(tok, "create_booking", map[string]any{
		"event_type": "intro-call",
		"start":      "2027-03-12T14:00:00Z",
		"name":       "Ann",
		"email":      "ann@example.com",
		"crew_slug":  "truck-2",
	})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"crew_slug": "truck-2"`) {
		t.Fatalf("create_booking failed or missing crew_slug: %+v", res)
	}

	dayRes, _ := e.callTool(tok, "get_day_sheet", map[string]any{
		"date": "2027-03-12",
		"crew": "truck-2",
	})
	if dayRes.IsError || !strings.Contains(dayRes.Content[0].Text, `"crew_slug": "truck-2"`) {
		t.Fatalf("get_day_sheet(truck-2) failed: %+v", dayRes)
	}

	emptyRes, _ := e.callTool(tok, "get_day_sheet", map[string]any{
		"date": "2027-03-12",
		"crew": "truck-1",
	})
	if emptyRes.IsError || !strings.Contains(emptyRes.Content[0].Text, `"jobs": []`) {
		t.Fatalf("get_day_sheet(truck-1) expected empty jobs: %+v", emptyRes)
	}
}
