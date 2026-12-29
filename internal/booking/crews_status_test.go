package booking_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

type crewBusyStub struct {
	byCrew map[string][]slots.Interval
	errBy  map[string]error
}

func (c *crewBusyStub) Busy(_ context.Context, _, _ time.Time) ([]slots.Interval, error) {
	return nil, nil
}

func (c *crewBusyStub) BusyForCrew(_ context.Context, crewSlug string, _, _ time.Time) ([]slots.Interval, error) {
	if err := c.errBy[crewSlug]; err != nil {
		return nil, err
	}
	return c.byCrew[crewSlug], nil
}

func setupMultiCrew(t *testing.T, extraConfig, extraType string) (*booking.Service, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := `
[business]
name = "Two Truck HVAC"
time_zone = "UTC"

[[crews]]
slug = "truck-1"
name = "Truck 1"

[[crews]]
slug = "truck-2"
name = "Truck 2"
` + extraConfig
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "types"), 0o755); err != nil {
		t.Fatal(err)
	}
	et := `
name = "Tune-up"
kind = "exact"
length = "1h"
minimum_notice = "0m"
how_far_ahead = "30d"
` + extraType + `

[hours]
mon = ["09:00-12:00"]
tue = ["09:00-12:00"]
wed = ["09:00-12:00"]
thu = ["09:00-12:00"]
fri = ["09:00-12:00"]
`
	if err := os.WriteFile(filepath.Join(dir, "types", "tune-up.toml"), []byte(et), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &booking.Service{DataDir: dir, Store: st}, st, dir
}

func TestMultiCrewParallelBookingAndConflictPrevention(t *testing.T) {
	svc, _, _ := setupMultiCrew(t, "", "")
	ctx := t.Context()
	now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC) // Monday
	slot9 := time.Date(2027, 3, 8, 9, 0, 0, 0, time.UTC)

	// 1st booking at 09:00 -> truck-1
	b1, err := svc.Book(ctx, booking.Request{
		Type: "tune-up", Start: slot9, Name: "Ann", Email: "ann@example.com",
	}, now)
	if err != nil {
		t.Fatalf("first book: %v", err)
	}
	if b1.CrewSlug != "truck-1" {
		t.Fatalf("b1.CrewSlug = %q, want truck-1", b1.CrewSlug)
	}

	// Slot 09:00 is still open because truck-2 is free.
	open, err := svc.Open(ctx, "tune-up", slot9, slot9.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || !open[0].Start.Equal(slot9) {
		t.Fatalf("expected 09:00 still open for truck-2, got %+v", open)
	}

	// 2nd overlapping booking at 09:00 -> truck-2
	b2, err := svc.Book(ctx, booking.Request{
		Type: "tune-up", Start: slot9, Name: "Bob", Email: "bob@example.com",
	}, now)
	if err != nil {
		t.Fatalf("second overlapping book: %v", err)
	}
	if b2.CrewSlug != "truck-2" {
		t.Fatalf("b2.CrewSlug = %q, want truck-2", b2.CrewSlug)
	}

	// 3rd booking at 09:00 -> ErrSlotTaken (both crews busy)
	if _, err := svc.Book(ctx, booking.Request{
		Type: "tune-up", Start: slot9, Name: "Cara", Email: "cara@example.com",
	}, now); !errors.Is(err, booking.ErrSlotTaken) {
		t.Fatalf("3rd overlapping book = %v, want ErrSlotTaken", err)
	}

	// Day sheet filtering by crew.
	allSheet, err := svc.Day(ctx, "2027-03-08", now)
	if err != nil || len(allSheet.Jobs) != 2 {
		t.Fatalf("Day = %d jobs, %v; want 2", len(allSheet.Jobs), err)
	}
	t1Sheet, err := svc.DayForCrew(ctx, "2027-03-08", "truck-1", now)
	if err != nil || len(t1Sheet.Jobs) != 1 || t1Sheet.Jobs[0].ID != b1.ID {
		t.Fatalf("DayForCrew(truck-1) = %+v, %v", t1Sheet.Jobs, err)
	}
	t2Sheet, err := svc.DayForCrew(ctx, "2027-03-08", "truck-2", now)
	if err != nil || len(t2Sheet.Jobs) != 1 || t2Sheet.Jobs[0].ID != b2.ID {
		t.Fatalf("DayForCrew(truck-2) = %+v, %v", t2Sheet.Jobs, err)
	}

	// Reassign b1 to truck-2 while truck-2 is busy at 09:00 -> ErrSlotTaken.
	if _, err := svc.ReassignCrew(ctx, b1.ID, "truck-2", now); !errors.Is(err, booking.ErrSlotTaken) {
		t.Fatalf("ReassignCrew into busy crew = %v, want ErrSlotTaken", err)
	}
	// Cancel b2, then reassign b1 to truck-2 -> succeeds.
	if _, err := svc.Cancel(ctx, booking.ByID(b2.ID), now); err != nil {
		t.Fatal(err)
	}
	moved, err := svc.ReassignCrew(ctx, b1.ID, "truck-2", now)
	if err != nil || moved.CrewSlug != "truck-2" {
		t.Fatalf("ReassignCrew = %+v, %v", moved, err)
	}
}

func TestMultiCrewConcurrentBookingNoDoubleBook(t *testing.T) {
	svc, _, _ := setupMultiCrew(t, "", "")
	ctx := t.Context()
	now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
	slot9 := time.Date(2027, 3, 8, 9, 0, 0, 0, time.UTC)

	const workers = 5
	var wg sync.WaitGroup
	results := make([]booking.Booking, workers)
	errs := make([]error, workers)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = svc.Book(ctx, booking.Request{
				Type:  "tune-up",
				Start: slot9,
				Name:  "Customer",
				Email: "c" + string(rune('a'+idx)) + "@example.com",
			}, now)
		}(i)
	}
	wg.Wait()

	crews := map[string]int{}
	taken := 0
	for i := range workers {
		if errs[i] == nil {
			crews[results[i].CrewSlug]++
		} else if errors.Is(errs[i], booking.ErrSlotTaken) {
			taken++
		} else {
			t.Fatalf("unexpected error[%d]: %v", i, errs[i])
		}
	}
	if crews["truck-1"] != 1 || crews["truck-2"] != 1 || taken != workers-2 {
		t.Fatalf("crews=%v taken=%d; want 1 per crew and %d ErrSlotTaken", crews, taken, workers-2)
	}
}

func TestMultiCrewPerCrewCalendarIsolation(t *testing.T) {
	svc, _, _ := setupMultiCrew(t, "", "")
	ctx := t.Context()
	now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
	slot9 := time.Date(2027, 3, 8, 9, 0, 0, 0, time.UTC)

	// Truck 1 is externally busy at 09:00-10:00; Truck 2 is free.
	svc.Busy = []booking.BusySource{&crewBusyStub{
		byCrew: map[string][]slots.Interval{
			"truck-1": {{Start: slot9, End: slot9.Add(time.Hour)}},
		},
	}}

	b, err := svc.Book(ctx, booking.Request{
		Type: "tune-up", Start: slot9, Name: "Ann", Email: "ann@example.com",
	}, now)
	if err != nil {
		t.Fatalf("Book with truck-1 externally busy: %v", err)
	}
	if b.CrewSlug != "truck-2" {
		t.Fatalf("assigned crew = %q, want truck-2", b.CrewSlug)
	}
}

func TestMultiCrewCalendarFailure(t *testing.T) {
	svc, _, _ := setupMultiCrew(t, "", "")
	now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
	req := booking.Request{Type: "tune-up", Start: now.Add(time.Hour), Name: "Ann", Email: "ann@example.com"}
	unavailable := errors.New("calendar unavailable")
	busy := &crewBusyStub{errBy: map[string]error{"truck-1": unavailable}}
	svc.Busy = []booking.BusySource{busy}
	b, err := svc.Book(t.Context(), req, now)
	if err != nil || b.CrewSlug != "truck-2" {
		t.Fatalf("one calendar down: got %q, %v; want truck-2", b.CrewSlug, err)
	}

	// Truck 2 is booked at 09:00. Truck 1's failed calendar must not
	// make that time appear available, but 10:00 is still open.
	from, to := req.Start, req.Start.Add(2*time.Hour)
	open, err := svc.Open(t.Context(), req.Type, from, to, now)
	if err != nil || len(open) != 1 || !open[0].Start.Equal(from.Add(time.Hour)) {
		t.Errorf("one calendar down: got %v, %v; want only 10:00", open, err)
	}

	busy.errBy["truck-2"] = unavailable
	open, err = svc.Open(t.Context(), req.Type, from, to, now)
	if !errors.Is(err, unavailable) || len(open) != 0 {
		t.Errorf("both calendars down: got %v, %v; want no times and calendar error", open, err)
	}
	req.Start = req.Start.Add(time.Hour)
	if _, err := svc.Book(t.Context(), req, now); !errors.Is(err, unavailable) {
		t.Fatalf("both calendars down: got %v, want calendar error", err)
	}
}

func TestJobStatusAndWebhooksAndDuplicateProtection(t *testing.T) {
	svc, st, _ := setupMultiCrew(t, "", "needs_address = true")
	ctx := t.Context()
	now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
	slot9 := time.Date(2027, 3, 8, 9, 0, 0, 0, time.UTC)

	if _, err := st.CreateWebhook(ctx, "hook", "https://example.test/hook", []string{"booking.on_the_way", "booking.completed"}, now); err != nil {
		t.Fatal(err)
	}
	b, err := svc.Book(ctx, booking.Request{
		Type: "tune-up", Start: slot9, Name: "Ann", Email: "ann@example.com",
		Phone: "555 123 4567", Street: "1 Main St", City: "Town", PostalCode: "32101",
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	// Send "On the way" with note.
	t1 := now.Add(30 * time.Minute)
	otw, err := svc.SendOnTheWay(ctx, b.ID, "About 20 minutes out", t1)
	if err != nil {
		t.Fatalf("SendOnTheWay: %v", err)
	}
	if !otw.OnTheWaySent.Equal(t1) || otw.OnTheWayNote != "About 20 minutes out" {
		t.Fatalf("unexpected on-the-way state: %+v", otw)
	}

	// Duplicate call returns ErrAlreadySent and does not enqueue a 2nd webhook.
	if _, err := svc.SendOnTheWay(ctx, b.ID, "Again", t1.Add(time.Minute)); !errors.Is(err, booking.ErrAlreadySent) {
		t.Fatalf("second SendOnTheWay = %v, want ErrAlreadySent", err)
	}

	// Mark "Done".
	t2 := now.Add(2 * time.Hour)
	done, err := svc.MarkDone(ctx, b.ID, t2)
	if err != nil {
		t.Fatalf("MarkDone: %v", err)
	}
	if !done.CompletedAt.Equal(t2) {
		t.Fatalf("unexpected completed_at: %+v", done)
	}
	if _, err := svc.MarkDone(ctx, b.ID, t2.Add(time.Minute)); !errors.Is(err, booking.ErrAlreadySent) {
		t.Fatalf("second MarkDone = %v, want ErrAlreadySent", err)
	}

	// Verify exactly two webhook jobs were queued: booking.on_the_way and
	// booking.completed, each sent once its hold has passed.
	t3 := t2.Add(booking.StatusHold)
	j1, err := st.ClaimWebhook(ctx, t3)
	if err != nil || j1.ID == 0 {
		t.Fatalf("claim webhook 1: %+v, %v", j1, err)
	}
	var p1 struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(j1.Body), &p1); err != nil {
		t.Fatal(err)
	}
	if p1.Type != "booking.on_the_way" || p1.Data["crew_slug"] != "truck-1" || p1.Data["note"] != "About 20 minutes out" {
		t.Fatalf("webhook 1 payload = %+v", p1)
	}
	if err := st.FinishWebhook(ctx, j1, 200, "", t2); err != nil {
		t.Fatal(err)
	}

	j2, err := st.ClaimWebhook(ctx, t3)
	if err != nil || j2.ID == 0 {
		t.Fatalf("claim webhook 2: %+v, %v", j2, err)
	}
	var p2 struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(j2.Body), &p2); err != nil {
		t.Fatal(err)
	}
	if p2.Type != "booking.completed" || p2.Data["crew_slug"] != "truck-1" || p2.Data["completed_at"] == nil {
		t.Fatalf("webhook 2 payload = %+v", p2)
	}
	if err := st.FinishWebhook(ctx, j2, 200, "", t2); err != nil {
		t.Fatal(err)
	}

	// No duplicate 3rd webhook.
	if j3, err := st.ClaimWebhook(ctx, t3.Add(time.Hour)); err != nil || j3.ID != 0 {
		t.Fatalf("unexpected 3rd webhook: %+v, %v", j3, err)
	}
}
