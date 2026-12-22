package booking_test

import (
	"context"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func newTestService(t *testing.T) (*booking.Service, string) {
	t.Helper()
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatalf("config.Init: %v", err)
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return &booking.Service{DataDir: dir, Store: st}, dir
}

func insertConfirmed(t *testing.T, st *store.Store, name, crew string, start, end time.Time) {
	t.Helper()
	err := st.WithTx(context.Background(), func(tx *store.Tx) error {
		_, err := tx.Insert(context.Background(), store.Booking{
			EventType:       "intro-call",
			Kind:            "exact",
			Start:           start,
			End:             end,
			Name:            name,
			Email:           "test@example.com",
			TimeZone:        "America/New_York",
			Status:          store.StatusConfirmed,
			CancelToken:     "cancel-" + name,
			RescheduleToken: "resched-" + name,
			CrewSlug:        crew,
			CreatedAt:       start.Add(-24 * time.Hour),
			UpdatedAt:       start.Add(-24 * time.Hour),
		})
		return err
	})
	if err != nil {
		t.Fatalf("insert %s: %v", name, err)
	}
}

func TestWeekBucketingAcrossDST(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	// Spring-forward week: Mon 2027-03-08 .. Sun 2027-03-14 (America/New_York
	// springs forward on Sun 2027-03-14 at 02:00 EST -> 03:00 EDT).
	insertConfirmed(t, svc.Store, "Mon Early", "",
		time.Date(2027, 3, 8, 5, 15, 0, 0, time.UTC), // Mon 00:15 EST
		time.Date(2027, 3, 8, 5, 45, 0, 0, time.UTC))
	insertConfirmed(t, svc.Store, "Sat Late", "",
		time.Date(2027, 3, 14, 4, 30, 0, 0, time.UTC), // Sat 23:30 EST
		time.Date(2027, 3, 14, 5, 0, 0, 0, time.UTC))
	insertConfirmed(t, svc.Store, "Sun Early", "",
		time.Date(2027, 3, 14, 5, 30, 0, 0, time.UTC), // Sun 00:30 EST
		time.Date(2027, 3, 14, 6, 0, 0, 0, time.UTC))
	insertConfirmed(t, svc.Store, "Sun Late EDT", "",
		time.Date(2027, 3, 15, 3, 30, 0, 0, time.UTC), // Sun 23:30 EDT
		time.Date(2027, 3, 15, 4, 0, 0, 0, time.UTC))
	insertConfirmed(t, svc.Store, "Next Mon", "",
		time.Date(2027, 3, 15, 4, 15, 0, 0, time.UTC), // Mon 00:15 EDT (next week)
		time.Date(2027, 3, 15, 4, 45, 0, 0, time.UTC))

	spring, err := svc.WeekForCrew(ctx, "2027-03-11", "", time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("WeekForCrew spring: %v", err)
	}
	if spring.Monday.Format(time.DateOnly) != "2027-03-08" || spring.Sunday.Format(time.DateOnly) != "2027-03-14" {
		t.Fatalf("spring bounds = %s .. %s", spring.Monday.Format(time.DateOnly), spring.Sunday.Format(time.DateOnly))
	}
	if len(spring.Days[0].Jobs) != 1 || spring.Days[0].Jobs[0].Name != "Mon Early" {
		t.Errorf("Mon jobs = %+v", spring.Days[0].Jobs)
	}
	if len(spring.Days[5].Jobs) != 1 || spring.Days[5].Jobs[0].Name != "Sat Late" {
		t.Errorf("Sat jobs = %+v", spring.Days[5].Jobs)
	}
	if len(spring.Days[6].Jobs) != 2 || spring.Days[6].Jobs[0].Name != "Sun Early" || spring.Days[6].Jobs[1].Name != "Sun Late EDT" {
		t.Errorf("Sun jobs = %+v, want Sun Early + Sun Late EDT", spring.Days[6].Jobs)
	}

	// Fall-back week: Mon 2027-11-01 .. Sun 2027-11-07 (America/New_York falls
	// back on Sun 2027-11-07 at 02:00 EDT -> 01:00 EST, a 25-hour day).
	insertConfirmed(t, svc.Store, "Fall Sun Early", "",
		time.Date(2027, 11, 7, 4, 30, 0, 0, time.UTC), // Sun 00:30 EDT
		time.Date(2027, 11, 7, 5, 0, 0, 0, time.UTC))
	insertConfirmed(t, svc.Store, "Fall Sun Late", "",
		time.Date(2027, 11, 8, 4, 30, 0, 0, time.UTC), // Sun 23:30 EST
		time.Date(2027, 11, 8, 5, 0, 0, 0, time.UTC))
	insertConfirmed(t, svc.Store, "Fall Next Mon", "",
		time.Date(2027, 11, 8, 5, 15, 0, 0, time.UTC), // Mon 00:15 EST (next week)
		time.Date(2027, 11, 8, 5, 45, 0, 0, time.UTC))

	fall, err := svc.WeekForCrew(ctx, "2027-11-07", "", time.Date(2027, 11, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("WeekForCrew fall: %v", err)
	}
	if fall.Monday.Format(time.DateOnly) != "2027-11-01" || fall.Sunday.Format(time.DateOnly) != "2027-11-07" {
		t.Fatalf("fall bounds = %s .. %s", fall.Monday.Format(time.DateOnly), fall.Sunday.Format(time.DateOnly))
	}
	if len(fall.Days[6].Jobs) != 2 || fall.Days[6].Jobs[0].Name != "Fall Sun Early" || fall.Days[6].Jobs[1].Name != "Fall Sun Late" {
		t.Errorf("fall Sun jobs = %+v, want Fall Sun Early + Fall Sun Late", fall.Days[6].Jobs)
	}
}

func TestWeekClosedAndHolidayShading(t *testing.T) {
	svc, dir := newTestService(t)
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Business.Holidays = config.HolidaysUS
	cfg.Overrides = []config.DateOverride{
		{Date: "2027-07-07", Label: "Shop retreat", Closed: true},
		{Date: "2027-07-10", Label: "Saturday open", Hours: []string{"09:00-12:00"}},
	}
	if _, err := config.SaveConfig(dir, cfg, ""); err != nil {
		t.Fatal(err)
	}

	// Week of Mon 2027-07-05 (Independence Day observed) .. Sun 2027-07-11.
	week, err := svc.WeekForCrew(context.Background(), "2027-07-05", "", time.Date(2027, 7, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("WeekForCrew: %v", err)
	}
	mon := week.Days[0]
	if !mon.Closed || !mon.Holiday || mon.ClosedLabel != "Independence Day (observed)" {
		t.Errorf("Mon = %+v, want holiday Independence Day (observed)", mon)
	}
	tue := week.Days[1]
	if tue.Closed || tue.Holiday {
		t.Errorf("Tue = %+v, want open", tue)
	}
	wed := week.Days[2]
	if !wed.Closed || wed.Holiday || wed.ClosedLabel != "Shop retreat" {
		t.Errorf("Wed = %+v, want closed Shop retreat", wed)
	}
	sat := week.Days[5]
	if sat.Closed || sat.Holiday {
		t.Errorf("Sat = %+v, want open via custom hours override", sat)
	}
	sun := week.Days[6]
	if !sun.Closed || sun.Holiday || sun.ClosedLabel != "Closed" {
		t.Errorf("Sun = %+v, want weekly closed", sun)
	}
}

func TestWeekCrewFilter(t *testing.T) {
	svc, dir := newTestService(t)
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Crews = []config.Crew{
		{Slug: "truck-1", Name: "Truck 1", Active: true},
		{Slug: "truck-2", Name: "Truck 2", Active: true, HasHours: true, Hours: [7][]config.TimeRange{
			time.Monday: {{Start: 9 * 60, End: 17 * 60}},
		}},
	}
	if _, err := config.SaveConfig(dir, cfg, ""); err != nil {
		t.Fatal(err)
	}

	insertConfirmed(t, svc.Store, "Ann T1", "truck-1",
		time.Date(2027, 3, 8, 14, 0, 0, 0, time.UTC),
		time.Date(2027, 3, 8, 14, 30, 0, 0, time.UTC))
	insertConfirmed(t, svc.Store, "Bob T2", "truck-2",
		time.Date(2027, 3, 8, 15, 0, 0, 0, time.UTC),
		time.Date(2027, 3, 8, 15, 30, 0, 0, time.UTC))

	all, err := svc.WeekForCrew(context.Background(), "2027-03-08", "", time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Days[0].Jobs) != 2 {
		t.Fatalf("all crews Mon jobs = %d, want 2", len(all.Days[0].Jobs))
	}

	t2, err := svc.WeekForCrew(context.Background(), "2027-03-08", "truck-2", time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(t2.Days[0].Jobs) != 1 || t2.Days[0].Jobs[0].Name != "Bob T2" {
		t.Errorf("truck-2 Mon jobs = %+v", t2.Days[0].Jobs)
	}
	if !t2.Days[4].Closed {
		t.Errorf("truck-2 Friday should be closed under its weekly hours")
	}

	if _, err := svc.WeekForCrew(context.Background(), "2027-03-08", "missing", time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)); err == nil {
		t.Errorf("expected error for unknown crew")
	} else if _, ok := err.(*booking.ValidationError); !ok {
		t.Errorf("expected ValidationError, got %T", err)
	}
}
