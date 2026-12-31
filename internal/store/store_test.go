package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func openTemp(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMigrateFromEmpty(t *testing.T) {
	dir := t.TempDir()
	s := openTemp(t, dir)
	got, err := s.Migrations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"0002_bookings.sql", "0004_calendar.sql", "0005_mail.sql", "0006_service.sql", "0007_admin.sql", "0008_source_origin.sql", "0009_review_fixes.sql", "0010_booking_phone.sql", "0011_booking_changed_by.sql", "0012_api_tokens.sql", "0013_instance_state.sql", "0014_webhooks.sql", "0015_reminders_answers.sql", "0016_calendar_event_retry.sql", "0017_crews_and_job_status.sql", "0018_status_hold.sql", "0019_calendar_event_abandoned.sql", "0020_booking_meeting.sql", "0021_customer_notes.sql", "0022_meeting_link_mail.sql", "0023_cancel_reason.sql", "0024_webhook_lease.sql", "0025_mail_recipient_sent.sql"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("migrations = %v, want %v", got, want)
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatalf("database file: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("database mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestMigrateTwiceIsNoOp(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := openTemp(t, dir)
	var inserted Booking
	if err := s.WithTx(ctx, func(tx *Tx) error {
		var err error
		inserted, err = tx.Insert(ctx, sample("c1", "r1"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	before, err := s.Migrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2 := openTemp(t, dir)
	if err := s2.migrate(ctx); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	names, err := s2.Migrations(ctx)
	if err != nil || !reflect.DeepEqual(names, before) {
		t.Fatalf("migrations after reopening = %v, %v; want %v", names, err, before)
	}
	list, err := s2.List(ctx, ListFilter{})
	if err != nil || !reflect.DeepEqual(list, []Booking{inserted}) {
		t.Fatalf("List = %v, %v; want the original booking unchanged", list, err)
	}
}

func TestDeleteAndRecreate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := openTemp(t, dir)
	_ = s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.Insert(ctx, sample("c1", "r1"))
		return err
	})
	s.Close()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(filepath.Join(dir, FileName+suffix))
	}
	s2 := openTemp(t, dir)
	list, err := s2.List(ctx, ListFilter{IncludeCancelled: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("recreated database has %d bookings", len(list))
	}
}

func TestOpenMissingFolder(t *testing.T) {
	if _, err := Open(context.Background(), filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("Open on a missing folder succeeded")
	}
}

func TestBookingRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	var a, b Booking
	err := s.WithTx(ctx, func(tx *Tx) error {
		var err error
		if a, err = tx.Insert(ctx, sample("ca", "ra")); err != nil {
			return err
		}
		later := sample("cb", "rb")
		later.Start = later.Start.Add(2 * time.Hour)
		later.End = later.End.Add(2 * time.Hour)
		b, err = tx.Insert(ctx, later)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.ByID(ctx, a.ID)
	if err != nil || !reflect.DeepEqual(got, a) {
		t.Fatalf("ByID = %+v, %v; want %+v", got, err, a)
	}
	for _, tok := range []string{"cb", "rb"} {
		if got, err := s.ByToken(ctx, tok); err != nil || got.ID != b.ID {
			t.Errorf("ByToken(%s) = %d, %v", tok, got.ID, err)
		}
	}
	if _, err := s.ByToken(ctx, ""); !errors.Is(err, ErrNoBooking) {
		t.Errorf("ByToken(\"\") err = %v", err)
	}
	if _, err := s.ByID(ctx, 99); !errors.Is(err, ErrNoBooking) {
		t.Errorf("ByID(99) err = %v", err)
	}

	// Duplicate tokens are refused by the unique index.
	err = s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.Insert(ctx, sample("ca", "rz"))
		return err
	})
	if err == nil {
		t.Error("duplicate cancel token accepted")
	}

	// Cancel a, then filters and overlap queries.
	a.Status = StatusCancelled
	if err := s.WithTx(ctx, func(tx *Tx) error { return tx.Update(ctx, a) }); err != nil {
		t.Fatal(err)
	}
	confirmed, _ := s.List(ctx, ListFilter{})
	all, _ := s.List(ctx, ListFilter{IncludeCancelled: true})
	upcoming, _ := s.List(ctx, ListFilter{EndAfter: b.Start, IncludeCancelled: true})
	if len(confirmed) != 1 || len(all) != 2 || len(upcoming) != 1 || all[0].ID != a.ID {
		t.Errorf("List: confirmed=%d all=%d upcoming=%d", len(confirmed), len(all), len(upcoming))
	}
	_ = s.WithTx(ctx, func(tx *Tx) error {
		got, err := tx.ConfirmedOverlapping(ctx, b.Start.Add(-time.Minute), b.Start)
		if err != nil || len(got) != 0 {
			t.Errorf("touching interval overlaps: %v %v", got, err)
		}
		got, err = tx.ConfirmedOverlapping(ctx, a.Start, b.End)
		if err != nil || len(got) != 1 || got[0].ID != b.ID {
			t.Errorf("ConfirmedOverlapping = %v, %v", got, err)
		}
		return nil
	})
}

func sample(cancel, resched string) Booking {
	start := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	return Booking{
		EventType: "intro-call", Kind: "exact",
		Start: start, End: start.Add(30 * time.Minute),
		Name: "A", Email: "a@example.com", TimeZone: "America/New_York",
		Status: StatusConfirmed, CancelToken: cancel, RescheduleToken: resched,
		CreatedAt: start.Add(-24 * time.Hour), UpdatedAt: start.Add(-24 * time.Hour),
	}
}

// A booking's meeting is stored, read back and changed by Update.
func TestBookingMeetingRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	start := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	b := Booking{EventType: "talk", Kind: "exact", Start: start, End: start.Add(time.Hour), Name: "Ann",
		Email: "ann@example.com", Status: StatusConfirmed, CancelToken: "c", RescheduleToken: "r",
		Meeting: Meeting{Method: "video", URL: "https://meet.example.com/a", Note: "Join early"}}
	var err error
	if err = s.WithTx(ctx, func(tx *Tx) error { b, err = tx.Insert(ctx, b); return err }); err != nil {
		t.Fatal(err)
	}
	got, err := s.ByID(ctx, b.ID)
	if err != nil || got.Meeting != b.Meeting {
		t.Fatalf("got %+v, %v", got.Meeting, err)
	}
	got.Meeting, got.Phone = Meeting{Method: "we_call"}, "555 123 4567"
	if err := s.WithTx(ctx, func(tx *Tx) error { return tx.Update(ctx, got) }); err != nil {
		t.Fatal(err)
	}
	again, err := s.ByID(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Meeting != got.Meeting || again.Phone != "555 123 4567" {
		t.Fatalf("after update %+v %q", again.Meeting, again.Phone)
	}
}
