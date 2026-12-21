package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestBusyReplaceAndErrors(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	t0 := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	at := t0.Add(-48 * time.Hour)
	a := Interval{t0, t0.Add(time.Hour)}
	b := Interval{t0.Add(3 * time.Hour), t0.Add(4 * time.Hour)}

	if states, _ := s.SourceStates(ctx); len(states) != 0 {
		t.Fatalf("fresh states = %v", states)
	}
	if err := s.RecordSyncError(ctx, "ics:a", at, "boom"); err != nil {
		t.Fatal(err)
	}
	states, _ := s.SourceStates(ctx)
	if st := states["ics:a"]; !st.LastOK.IsZero() || st.LastError != "boom" || !st.LastTry.Equal(at) {
		t.Errorf("never-ok state = %+v", st)
	}

	cov := t0.Add(7 * 24 * time.Hour)
	if err := s.ReplaceBusy(ctx, "ics:a", []Interval{a, b}, at, cov); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceBusy(ctx, "google:primary", []Interval{b}, at, cov); err != nil {
		t.Fatal(err)
	}
	got, err := s.BusyOverlapping(ctx, []string{"ics:a"}, t0.Add(30*time.Minute), t0.Add(5*time.Hour))
	if err != nil || !reflect.DeepEqual(got, []Interval{a, b}) {
		t.Errorf("BusyOverlapping = %v, %v", got, err)
	}
	// Touching is not overlapping; unknown and empty source lists give nothing.
	if got, _ := s.BusyOverlapping(ctx, []string{"ics:a"}, a.End, b.Start); len(got) != 0 {
		t.Errorf("gap query = %v", got)
	}
	if got, _ := s.BusyOverlapping(ctx, nil, a.Start, b.End); got == nil || len(got) != 0 {
		t.Errorf("no sources = %#v", got)
	}

	// A failure keeps the data and the last good time.
	later := at.Add(time.Hour)
	if err := s.RecordSyncError(ctx, "ics:a", later, "timeout"); err != nil {
		t.Fatal(err)
	}
	states, _ = s.SourceStates(ctx)
	if st := states["ics:a"]; !st.LastOK.Equal(at) || !st.LastTry.Equal(later) || st.LastError != "timeout" {
		t.Errorf("failing state = %+v", st)
	}
	if got, _ := s.BusyOverlapping(ctx, []string{"ics:a", "google:primary"}, a.Start, b.End); len(got) != 3 {
		t.Errorf("kept data = %v", got)
	}

	// A success replaces only that source and clears the error.
	if err := s.ReplaceBusy(ctx, "ics:a", nil, later, cov); err != nil {
		t.Fatal(err)
	}
	states, _ = s.SourceStates(ctx)
	if st := states["ics:a"]; st.LastError != "" || !st.LastOK.Equal(later) {
		t.Errorf("recovered state = %+v", st)
	}
	if got, _ := s.BusyOverlapping(ctx, []string{"ics:a", "google:primary"}, a.Start, b.End); !reflect.DeepEqual(got, []Interval{b}) {
		t.Errorf("after replace = %v", got)
	}
}

func TestCalendarEvents(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	var bk Booking
	if err := s.WithTx(ctx, func(tx *Tx) error {
		var err error
		bk, err = tx.Insert(ctx, sample("c", "r"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.CalendarEvent(ctx, bk.ID, "google"); ok || err != nil {
		t.Fatalf("missing row: ok=%v err=%v", ok, err)
	}
	e := CalendarEvent{BookingID: bk.ID, Provider: "google", CalendarID: "primary", EventID: "penciled1", State: EventPending, LastError: "500"}
	if err := s.PutCalendarEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.CalendarEvent(ctx, bk.ID, "google")
	if !ok || err != nil || got != e {
		t.Errorf("CalendarEvent = %+v %v %v", got, ok, err)
	}
	if list, _ := s.CalendarEvents(ctx, "google", EventPending); len(list) != 1 {
		t.Errorf("pending = %v", list)
	}
	e.State, e.LastError = EventDone, ""
	if err := s.PutCalendarEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.CalendarEvents(ctx, "google", EventPending); len(list) != 0 {
		t.Errorf("pending after done = %v", list)
	}
	if list, _ := s.CalendarEvents(ctx, "google", ""); len(list) != 1 || list[0].EventID != "penciled1" {
		t.Errorf("all = %v", list)
	}
	// The row must name a real booking.
	if err := s.PutCalendarEvent(ctx, CalendarEvent{BookingID: 99, Provider: "google", EventID: "x", State: EventDone}); err == nil {
		t.Error("event for a missing booking accepted")
	}
}

func TestAbandonCalendarEvents(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	var b1, b2 Booking
	if err := s.WithTx(ctx, func(tx *Tx) error {
		var err error
		b1, err = tx.Insert(ctx, sample("c1", "r1"))
		if err != nil {
			return err
		}
		b2, err = tx.Insert(ctx, sample("c2", "r2"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rows := []CalendarEvent{
		{BookingID: b1.ID, Provider: "caldav", CalendarID: "icloud", EventID: "e1", State: EventPending, LastError: "503"},
		{BookingID: b2.ID, Provider: "caldav", CalendarID: "icloud", EventID: "e2", State: EventDone},
		{BookingID: b1.ID, Provider: "google", CalendarID: "primary", EventID: "e3", State: EventPending},
	}
	for _, r := range rows {
		if err := s.PutCalendarEvent(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.AbandonCalendarEvents(ctx, "caldav", "icloud", "calendar removed")
	if err != nil || n != 1 {
		t.Fatalf("AbandonCalendarEvents = %d, %v; want 1", n, err)
	}
	got, ok, err := s.CalendarEvent(ctx, b1.ID, "caldav")
	if err != nil || !ok || got.State != EventAbandoned || got.LastError != "calendar removed" {
		t.Errorf("b1 caldav = %+v, %v, %v", got, ok, err)
	}
	// Done row and other provider's pending row are untouched.
	if r, _, _ := s.CalendarEvent(ctx, b2.ID, "caldav"); r.State != EventDone {
		t.Errorf("b2 caldav = %+v, want done", r)
	}
	if pending, _ := s.CalendarEvents(ctx, "", EventPending); len(pending) != 1 || pending[0].Provider != "google" {
		t.Errorf("pending = %+v, want only google", pending)
	}
}
