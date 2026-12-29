package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/store"

	"github.com/Lipford-Dutch/penciled/internal/ops"
)

func TestAPIMultiCrewAndStatusPayloads(t *testing.T) {
	e := newEnv(t, "data")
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

	// Create booking targeting truck-2 explicitly.
	body := `{"event_type":"intro-call","start":"2027-03-12T14:00:00Z","name":"Ann","email":"ann@example.com","crew_slug":"truck-2"}`
	rec := e.do(http.MethodPost, "/api/v1/bookings", tok, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/bookings = %d: %s", rec.Code, rec.Body.String())
	}
	created := decodeAs[map[string]any](t, rec)
	if created["crew_slug"] != "truck-2" {
		t.Fatalf("crew_slug = %v, want truck-2", created["crew_slug"])
	}
	id := int64(created["id"].(float64))

	// Record job-status updates and verify GET /api/v1/bookings/{id} exposes
	// them. A meeting cannot take them through the service, so they are
	// written to the store directly.
	if err := e.svc.Store.WithTx(t.Context(), func(tx *store.Tx) error {
		b, err := tx.ByID(t.Context(), id)
		if err != nil {
			return err
		}
		b.OnTheWaySent, b.OnTheWayNote, b.CompletedAt = e.now, "10 min out", e.now
		return tx.Update(t.Context(), b)
	}); err != nil {
		t.Fatal(err)
	}
	rec = e.do(http.MethodGet, fmt.Sprintf("/api/v1/bookings/%d", id), tok, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET booking = %d: %s", rec.Code, rec.Body.String())
	}
	got := decodeAs[map[string]any](t, rec)
	if got["crew_slug"] != "truck-2" || got["on_the_way_sent_at"] == nil || got["completed_at"] == nil {
		t.Fatalf("booking payload missing crew/status fields: %+v", got)
	}

	// Day sheet filtered by crew.
	rec1 := e.do(http.MethodGet, "/api/v1/day?date=2027-03-12&crew=truck-1", tok, "")
	if rec1.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/day?crew=truck-1 = %d: %s", rec1.Code, rec1.Body.String())
	}
	d1 := decodeAs[struct {
		Jobs []map[string]any `json:"jobs"`
	}](t, rec1)
	if len(d1.Jobs) != 0 {
		t.Fatalf("expected 0 jobs for truck-1, got %d", len(d1.Jobs))
	}

	rec2 := e.do(http.MethodGet, "/api/v1/day?date=2027-03-12&crew=truck-2", tok, "")
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/day?crew=truck-2 = %d: %s", rec2.Code, rec2.Body.String())
	}
	d2 := decodeAs[struct {
		Jobs []map[string]any `json:"jobs"`
	}](t, rec2)
	if len(d2.Jobs) != 1 || d2.Jobs[0]["crew_slug"] != "truck-2" {
		t.Fatalf("expected 1 job for truck-2, got %+v", d2.Jobs)
	}
}
