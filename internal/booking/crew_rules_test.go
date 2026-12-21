package booking_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func setupCustomShop(t *testing.T, configTOML, slug, typeTOML string) (*booking.Service, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(configTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "types"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "types", slug+".toml"), []byte(typeTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &booking.Service{DataDir: dir, Store: st}, st, dir
}

// Bug 1: ReassignCrew must enforce crew hours, date overrides, window capacity, and travel.
func TestReassignCrewEnforcesAllRules(t *testing.T) {
	t.Run("refuses closed date override on target crew", func(t *testing.T) {
		cfg := `
[business]
name = "Shop"
time_zone = "UTC"

[[crews]]
slug = "truck-1"
name = "Truck 1"

[[crews]]
slug = "truck-2"
name = "Truck 2"

[[crews.override]]
date = "2027-03-08"
label = "Truck 2 off"
closed = true
`
		et := `
name = "Tune-up"
kind = "exact"
length = "1h"
minimum_notice = "0m"
how_far_ahead = "30d"

[hours]
mon = ["09:00-12:00"]
`
		svc, _, _ := setupCustomShop(t, cfg, "tune-up", et)
		now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
		slot9 := time.Date(2027, 3, 8, 9, 0, 0, 0, time.UTC)
		b, err := svc.Book(t.Context(), booking.Request{
			Type: "tune-up", Start: slot9, Name: "Ann", Email: "ann@example.com",
		}, now)
		if err != nil {
			t.Fatalf("book: %v", err)
		}
		if b.CrewSlug != "truck-1" {
			t.Fatalf("crew = %q, want truck-1", b.CrewSlug)
		}
		if _, err := svc.ReassignCrew(t.Context(), b.ID, "truck-2", now); !errors.Is(err, booking.ErrSlotTaken) {
			t.Fatalf("ReassignCrew to closed crew = %v, want ErrSlotTaken", err)
		} else if !strings.Contains(err.Error(), "closed") {
			t.Fatalf("expected plain-language closed reason, got %q", err.Error())
		}
	})

	t.Run("refuses full arrival window on target crew", func(t *testing.T) {
		cfg := `
[business]
name = "Shop"
time_zone = "UTC"

[[crews]]
slug = "truck-1"
name = "Truck 1"

[[crews]]
slug = "truck-2"
name = "Truck 2"
`
		et := `
name = "Service Visit"
kind = "window"
length = "1h"
minimum_notice = "0m"
how_far_ahead = "30d"

[[windows]]
start = "08:00"
end = "10:00"
capacity = 1

[hours]
mon = ["08:00-12:00"]
`
		svc, _, _ := setupCustomShop(t, cfg, "visit", et)
		now := time.Date(2027, 3, 8, 7, 0, 0, 0, time.UTC)
		win8 := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
		b1, err := svc.Book(t.Context(), booking.Request{
			Type: "visit", Start: win8, Name: "Ann", Email: "ann@example.com",
		}, now)
		if err != nil {
			t.Fatalf("book 1: %v", err)
		}
		b2, err := svc.Book(t.Context(), booking.Request{
			Type: "visit", Start: win8, Name: "Bob", Email: "bob@example.com",
		}, now)
		if err != nil {
			t.Fatalf("book 2: %v", err)
		}
		if b1.CrewSlug != "truck-1" || b2.CrewSlug != "truck-2" {
			t.Fatalf("crews = %q, %q", b1.CrewSlug, b2.CrewSlug)
		}
		// Truck 2's 08:00-10:00 window is already at capacity 1.
		if _, err := svc.ReassignCrew(t.Context(), b1.ID, "truck-2", now); !errors.Is(err, booking.ErrSlotTaken) {
			t.Fatalf("ReassignCrew into full window = %v, want ErrSlotTaken", err)
		} else if !strings.Contains(err.Error(), "full") {
			t.Fatalf("expected plain-language full-window reason, got %q", err.Error())
		}
	})

	t.Run("refuses outside target crew hours", func(t *testing.T) {
		cfg := `
[business]
name = "Shop"
time_zone = "UTC"

[[crews]]
slug = "truck-1"
name = "Truck 1"

[[crews]]
slug = "truck-2"
name = "Truck 2"

[crews.hours]
mon = ["13:00-17:00"]
`
		et := `
name = "Tune-up"
kind = "exact"
length = "1h"
minimum_notice = "0m"
how_far_ahead = "30d"

[hours]
mon = ["09:00-17:00"]
`
		svc, _, _ := setupCustomShop(t, cfg, "tune-up", et)
		now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
		slot9 := time.Date(2027, 3, 8, 9, 0, 0, 0, time.UTC)
		b, err := svc.Book(t.Context(), booking.Request{
			Type: "tune-up", Start: slot9, Name: "Ann", Email: "ann@example.com",
		}, now)
		if err != nil {
			t.Fatalf("book: %v", err)
		}
		if _, err := svc.ReassignCrew(t.Context(), b.ID, "truck-2", now); !errors.Is(err, booking.ErrSlotTaken) {
			t.Fatalf("ReassignCrew outside crew hours = %v, want ErrSlotTaken", err)
		} else if !strings.Contains(err.Error(), "not working") {
			t.Fatalf("expected plain-language hours reason, got %q", err.Error())
		}
	})

	t.Run("refuses travel conflict on target crew", func(t *testing.T) {
		cfg := `
[business]
name = "Shop"
time_zone = "UTC"

[service_area]
postal_codes = ["321"]

[[service_area.zones]]
name = "north"
postal_codes = ["3210"]

[[service_area.zones]]
name = "south"
postal_codes = ["3211"]

[[service_area.travel]]
from = "north"
to = "south"
minutes = 45

[[crews]]
slug = "truck-1"
name = "Truck 1"

[[crews]]
slug = "truck-2"
name = "Truck 2"
`
		et := `
name = "Repair"
kind = "exact"
length = "1h"
minimum_notice = "0m"
how_far_ahead = "30d"
needs_address = true
travel_buffer = "30m"

[hours]
mon = ["09:00-15:00"]
`
		svc, _, _ := setupCustomShop(t, cfg, "repair", et)
		now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
		slot9 := time.Date(2027, 3, 8, 9, 0, 0, 0, time.UTC)
		slot10 := time.Date(2027, 3, 8, 10, 0, 0, 0, time.UTC)
		// Book 09:00 in north on truck-1.
		b1, err := svc.Book(t.Context(), booking.Request{
			Type: "repair", Start: slot9, Name: "Ann", Email: "ann@example.com",
			Phone: "555 111 2222", Street: "1 North St", City: "Town", PostalCode: "32101",
			CrewSlug: "truck-1",
		}, now)
		if err != nil {
			t.Fatalf("book b1: %v", err)
		}
		// Book 10:00 in south on truck-2.
		if _, err := svc.Book(t.Context(), booking.Request{
			Type: "repair", Start: slot10, Name: "Bob", Email: "bob@example.com",
			Phone: "555 333 4444", Street: "2 South St", City: "Town", PostalCode: "32110",
			CrewSlug: "truck-2",
		}, now); err != nil {
			t.Fatalf("book b2: %v", err)
		}
		// Reassigning b1 (09:00-10:00 north) onto truck-2 (10:00-11:00 south) violates 45m travel!
		if _, err := svc.ReassignCrew(t.Context(), b1.ID, "truck-2", now); !errors.Is(err, booking.ErrSlotTaken) {
			t.Fatalf("ReassignCrew violating travel = %v, want ErrSlotTaken", err)
		} else if !strings.Contains(err.Error(), "travel time") {
			t.Fatalf("expected plain-language travel reason, got %q", err.Error())
		}
	})
}

// Bug 2: Arrival windows must fit inside crew hours.
func TestArrivalWindowsRespectCrewHours(t *testing.T) {
	cfg := `
[business]
name = "Shop"
time_zone = "UTC"

[[crews]]
slug = "afternoon"
name = "Afternoon Crew"

[crews.hours]
mon = ["13:00-17:00"]
`
	et := `
name = "Visit"
kind = "window"
length = "1h"
minimum_notice = "0m"
how_far_ahead = "30d"

[[windows]]
start = "08:00"
end = "10:00"
capacity = 2

[[windows]]
start = "13:00"
end = "15:00"
capacity = 2

[hours]
mon = ["08:00-17:00"]
`
	svc, _, _ := setupCustomShop(t, cfg, "visit", et)
	now := time.Date(2027, 3, 8, 6, 0, 0, 0, time.UTC)
	from := time.Date(2027, 3, 8, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)

	open, err := svc.Open(t.Context(), "visit", from, to, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Start.Hour() != 13 {
		t.Fatalf("Open = %+v, want only 13:00-15:00 window", open)
	}
	// Booking the 08:00 window must fail.
	win8 := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
	if _, err := svc.Book(t.Context(), booking.Request{
		Type: "visit", Start: win8, Name: "Ann", Email: "ann@example.com",
	}, now); !errors.Is(err, booking.ErrSlotTaken) {
		t.Fatalf("Book 08:00 window on afternoon crew = %v, want ErrSlotTaken", err)
	}
}

// Bug 3: Crew hours intersect service hours, and date overrides intersect too.
func TestCrewHoursAndOverridesIntersectService(t *testing.T) {
	cfg := `
[business]
name = "Shop"
time_zone = "UTC"

[[override]]
date = "2027-03-09"
label = "Shop closed"
closed = true

[[override]]
date = "2027-03-10"
label = "Short day"
hours = ["09:00-13:00"]

[[crews]]
slug = "truck-1"
name = "Truck 1"

[crews.hours]
mon = ["08:00-17:00"]

[[crews.override]]
date = "2027-03-09"
hours = ["09:00-12:00"]

[[crews.override]]
date = "2027-03-10"
hours = ["11:00-16:00"]
`
	et := `
name = "Morning Service"
kind = "exact"
length = "1h"
minimum_notice = "0m"
how_far_ahead = "30d"

[hours]
mon = ["09:00-12:00"]
tue = ["09:00-12:00"]
wed = ["09:00-12:00"]
`
	svc, _, _ := setupCustomShop(t, cfg, "morning", et)
	now := time.Date(2027, 3, 8, 6, 0, 0, 0, time.UTC)

	// Monday 2027-03-08: service 09:00-12:00 ∩ crew 08:00-17:00 = 09:00-12:00 (3 slots: 9, 10, 11).
	monFrom := time.Date(2027, 3, 8, 0, 0, 0, 0, time.UTC)
	monSlots, err := svc.Open(t.Context(), "morning", monFrom, monFrom.Add(24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(monSlots) != 3 || monSlots[0].Start.Hour() != 9 || monSlots[2].Start.Hour() != 11 {
		t.Fatalf("Monday slots = %+v, want 09:00, 10:00, 11:00", monSlots)
	}

	// Tuesday 2027-03-09: shop closed ∩ crew 09:00-12:00 = closed (0 slots).
	tueFrom := time.Date(2027, 3, 9, 0, 0, 0, 0, time.UTC)
	tueSlots, err := svc.Open(t.Context(), "morning", tueFrom, tueFrom.Add(24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(tueSlots) != 0 {
		t.Fatalf("Tuesday slots = %+v, want 0 (shop closed)", tueSlots)
	}

	// Wednesday 2027-03-10: shop 09:00-13:00 ∩ crew 11:00-16:00 = 11:00-13:00 (2 slots: 11, 12).
	wedFrom := time.Date(2027, 3, 10, 0, 0, 0, 0, time.UTC)
	wedSlots, err := svc.Open(t.Context(), "morning", wedFrom, wedFrom.Add(24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(wedSlots) != 2 || wedSlots[0].Start.Hour() != 11 || wedSlots[1].Start.Hour() != 12 {
		t.Fatalf("Wednesday slots = %+v, want 11:00, 12:00", wedSlots)
	}
}

// Bug 4: daily_cap counts across every crew, not per crew.
func TestDailyCapCountsAcrossAllCrews(t *testing.T) {
	svc, _, _ := setupMultiCrew(t, "", "daily_cap = 1\n")
	ctx := t.Context()
	now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
	slot9 := time.Date(2027, 3, 8, 9, 0, 0, 0, time.UTC)
	slot10 := time.Date(2027, 3, 8, 10, 0, 0, 0, time.UTC)

	if _, err := svc.Book(ctx, booking.Request{
		Type: "tune-up", Start: slot9, Name: "Ann", Email: "ann@example.com",
	}, now); err != nil {
		t.Fatalf("first book: %v", err)
	}
	// Day is now at daily_cap=1 across all crews.
	open, err := svc.Open(ctx, "tune-up", slot9, slot9.Add(4*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 0 {
		t.Fatalf("Open after reaching daily_cap = %+v, want 0", open)
	}
	if _, err := svc.Book(ctx, booking.Request{
		Type: "tune-up", Start: slot10, Name: "Bob", Email: "bob@example.com",
	}, now); !errors.Is(err, booking.ErrSlotTaken) {
		t.Fatalf("2nd book on same day with daily_cap=1 = %v, want ErrSlotTaken", err)
	}
}

// Bug 5: ReassignCrew queues a calendar update and a booking.reassigned webhook.
func TestReassignCrewQueuesCalendarUpdateAndWebhook(t *testing.T) {
	extraCfg := `
[calendar.google]
client_id = "cid"
client_secret_env = "G_SECRET"
busy = []
write = "primary"
`
	t.Setenv("G_SECRET", "secret")
	svc, st, dir := setupMultiCrew(t, extraCfg, "")
	w := calendar.NewWriter(dir, st, calendar.Endpoints{})
	svc.Notifiers = []booking.Notifier{w}
	svc.AsyncNotify = true

	ctx := t.Context()
	now := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC)
	slot9 := time.Date(2027, 3, 8, 9, 0, 0, 0, time.UTC)

	if _, err := st.CreateWebhook(ctx, "hook", "https://example.test/hook", []string{"booking.reassigned"}, now); err != nil {
		t.Fatal(err)
	}
	b, err := svc.Book(ctx, booking.Request{
		Type: "tune-up", Start: slot9, Name: "Ann", Email: "ann@example.com",
	}, now)
	if err != nil {
		t.Fatalf("book: %v", err)
	}
	// Mark the calendar event done so we can verify reassign marks it pending again.
	if _, err := st.MarkCalendarEventDone(ctx, b.ID, "google", b.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	evBefore, ok, err := st.CalendarEvent(ctx, b.ID, "google")
	if err != nil || !ok || evBefore.State != store.EventDone {
		t.Fatalf("calendar event before reassign = %+v, %v, %v", evBefore, ok, err)
	}

	t1 := now.Add(5 * time.Minute)
	moved, err := svc.ReassignCrew(ctx, b.ID, "truck-2", t1)
	if err != nil || moved.CrewSlug != "truck-2" {
		t.Fatalf("ReassignCrew = %+v, %v", moved, err)
	}

	// Calendar event must be queued (pending) for update.
	evAfter, ok, err := st.CalendarEvent(ctx, b.ID, "google")
	if err != nil || !ok || evAfter.State != store.EventPending {
		t.Fatalf("calendar event after reassign = %+v, %v, %v; want pending", evAfter, ok, err)
	}

	// booking.reassigned webhook must be queued.
	job, err := st.ClaimWebhook(ctx, t1)
	if err != nil || job.ID == 0 {
		t.Fatalf("ClaimWebhook = %+v, %v; want booking.reassigned job", job, err)
	}
	var payload struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(job.Body), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Type != "booking.reassigned" || payload.Data["crew_slug"] != "truck-2" {
		t.Fatalf("webhook payload = %+v, want booking.reassigned for truck-2", payload)
	}
}

// National holidays: Thanksgiving, July 4 on Saturday (observed Friday),
// New Year's Day on Sunday (observed Monday), and explicit override wins.
func TestUSNationalHolidays(t *testing.T) {
	cfg := `
[business]
name = "US Shop"
time_zone = "America/New_York"
holidays = "us"

[[override]]
date = "2027-11-25"
label = "Open Thanksgiving morning"
hours = ["09:00-11:00"]

[[crews]]
slug = "truck-1"
name = "Truck 1"
`
	et := `
name = "Consult"
kind = "exact"
length = "1h"
minimum_notice = "0m"
how_far_ahead = "365d"

[hours]
mon = ["09:00-12:00"]
tue = ["09:00-12:00"]
wed = ["09:00-12:00"]
thu = ["09:00-12:00"]
fri = ["09:00-12:00"]
sat = ["09:00-12:00"]
sun = ["09:00-12:00"]
`
	svc, _, _ := setupCustomShop(t, cfg, "consult", et)
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	openOn := func(date string) int {
		t.Helper()
		d, err := time.ParseInLocation(time.DateOnly, date, ny)
		if err != nil {
			t.Fatal(err)
		}
		now := d.AddDate(0, 0, -10).UTC()
		slots, err := svc.Open(context.Background(), "consult", d.UTC(), d.AddDate(0, 0, 1).UTC(), now)
		if err != nil {
			t.Fatalf("Open(%s): %v", date, err)
		}
		return len(slots)
	}

	// 2026-11-26 is Thanksgiving (4th Thursday of Nov 2026) -> closed.
	if n := openOn("2026-11-26"); n != 0 {
		t.Errorf("Thanksgiving 2026-11-26: got %d slots, want 0", n)
	}
	// 2027-11-25 is Thanksgiving, but explicit override opens 09:00-11:00 -> 2 slots!
	if n := openOn("2027-11-25"); n != 2 {
		t.Errorf("Thanksgiving 2027-11-25 with explicit override: got %d slots, want 2", n)
	}
	// 2026-07-04 is Saturday -> observed Friday 2026-07-03 is closed.
	if n := openOn("2026-07-03"); n != 0 {
		t.Errorf("Observed July 4 (Fri 2026-07-03): got %d slots, want 0", n)
	}
	// 2034-01-01 is Sunday -> New Year's Day observed Monday 2034-01-02 is closed.
	if n := openOn("2034-01-02"); n != 0 {
		t.Errorf("Observed New Year's Day (Mon 2034-01-02): got %d slots, want 0", n)
	}
	// 2028-01-01 is Saturday -> New Year's Day observed Friday 2027-12-31 is closed.
	if n := openOn("2027-12-31"); n != 0 {
		t.Errorf("Observed New Year's Day (Fri 2027-12-31): got %d slots, want 0", n)
	}
	// Normal non-holiday weekday stays open.
	if n := openOn("2026-07-02"); n != 3 {
		t.Errorf("Non-holiday 2026-07-02: got %d slots, want 3", n)
	}
}
