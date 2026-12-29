package booking

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Friday 2027-03-12 windows of service-visit (EST, UTC-5).
var (
	sv8  = mustTime("2027-03-12T13:00:00Z") // 08:00 to 10:00
	sv10 = mustTime("2027-03-12T15:00:00Z") // 10:00 to 12:00
	sv13 = mustTime("2027-03-12T18:00:00Z") // 13:00 to 15:00
)

func serviceDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "service"))); err != nil {
		t.Fatal(err)
	}
	return dir
}

func visitReq(start time.Time, name, postal string) Request {
	r := req("service-visit", start, name)
	r.Phone = "555 123 4567"
	r.Street, r.City, r.PostalCode = "1 Main St", "Town", postal
	return r
}

func openFor(t *testing.T, s *Service, postal string) map[time.Time]int {
	t.Helper()
	from := mustTime("2027-03-12T05:00:00Z")
	open, err := s.OpenFor(context.Background(), "service-visit", postal, from, from.Add(24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	out := map[time.Time]int{}
	for _, sl := range open {
		out[sl.Start] = sl.CapacityLeft
	}
	return out
}

func TestOutsideAreaBooksNothing(t *testing.T) {
	s := newService(t, serviceDir(t))
	ctx := context.Background()
	_, err := s.Book(ctx, visitReq(sv8, "far", "90210"), now)
	var oa *OutsideAreaError
	if !errors.As(err, &oa) || !errors.Is(err, ErrOutsideArea) {
		t.Fatalf("err = %v, want OutsideAreaError", err)
	}
	if oa.Message != "We do not travel to that area yet. Call us on 555 0142." {
		t.Errorf("message = %q", oa.Message)
	}
	list, err := s.List(ctx, Filter{IncludeCancelled: true})
	if err != nil || len(list) != 0 {
		t.Errorf("bookings = %v, %v; want none", list, err)
	}
	if _, err := s.OpenFor(ctx, "service-visit", "90210", sv8, sv13, now); !errors.Is(err, ErrOutsideArea) {
		t.Errorf("OpenFor outside: %v", err)
	}
}

func TestAddressRequiredAndValidated(t *testing.T) {
	s := newService(t, serviceDir(t))
	ctx := context.Background()
	for _, tt := range []struct {
		mutate func(*Request)
		field  string
	}{
		{func(r *Request) { r.Street = "" }, "street"},
		{func(r *Request) { r.Phone = " " }, "phone"},
		{func(r *Request) { r.Phone = "call me" }, "phone"},
		{func(r *Request) { r.Phone = "555 123 4567\nBcc: x" }, "phone"},
		{func(r *Request) { r.City = " " }, "city"},
		{func(r *Request) { r.PostalCode = "" }, "postal_code"},
		{func(r *Request) { r.PostalCode = "321$01" }, "postal_code"},
		{func(r *Request) { r.Street = "1 Main St\nBcc: x" }, "street"},
		{func(r *Request) { r.City = string(make([]byte, 101)) }, "city"},
	} {
		r := visitReq(sv8, "v", "32101")
		tt.mutate(&r)
		var ve *ValidationError
		if _, err := s.Book(ctx, r, now); !errors.As(err, &ve) || ve.Field != tt.field {
			t.Errorf("%+v: err = %v, want a %s error", r, err, tt.field)
		}
	}
	b, err := s.Book(ctx, visitReq(sv8, "ok", "32101-1234"), now)
	if err != nil {
		t.Fatal(err)
	}
	if b.Address() != "1 Main St, Town 32101-1234" || b.Zone != "north" {
		t.Errorf("booked %+v", b)
	}
	// A meeting ignores an address.
	r := req("intro-call", mustTime("2027-03-12T21:00:00Z"), "m")
	r.Street, r.City, r.PostalCode = "x", "y", "90210"
	m, err := s.Book(ctx, r, now)
	if err != nil || m.HasAddress() {
		t.Errorf("meeting: %+v, %v", m, err)
	}
}

func TestTravelBetweenZones(t *testing.T) {
	s := newService(t, serviceDir(t))
	ctx := context.Background()
	if _, err := s.Book(ctx, visitReq(sv8, "north", "32101"), now); err != nil {
		t.Fatal(err)
	}
	// From north 08:00-10:00, south is 90 minutes away: clear at 11:00 +
	// 1h30 = 12:30, too late for 10:00-12:00 and fine for 13:00-15:00.
	south := openFor(t, s, "32110")
	if _, ok := south[sv10]; ok {
		t.Errorf("south 10:00 window offered after a north 08:00 job: %v", south)
	}
	if _, ok := south[sv13]; !ok {
		t.Errorf("south 13:00 window not offered: %v", south)
	}
	north := openFor(t, s, "32101")
	if _, ok := north[sv10]; !ok {
		t.Errorf("north 10:00 window not offered: %v", north)
	}
	// In the area but in no zone: the flat 30 minutes.
	if _, ok := openFor(t, s, "32199")[sv10]; !ok {
		t.Error("no-zone 10:00 window not offered with the flat buffer")
	}
	if _, err := s.Book(ctx, visitReq(sv10, "south", "32110"), now); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("booking the far window: %v, want ErrSlotTaken", err)
	}
}

func TestRescheduleKeepsAddressAndRechecksTravel(t *testing.T) {
	s := newService(t, serviceDir(t))
	ctx := context.Background()
	if _, err := s.Book(ctx, visitReq(sv8, "north", "32101"), now); err != nil {
		t.Fatal(err)
	}
	b, err := s.Book(ctx, visitReq(sv13, "south", "32110"), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RescheduleMeeting(ctx, ByID(b.ID), sv10, now, 0, nil); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("reschedule south next to north: %v, want ErrSlotTaken", err)
	}
	moved, err := s.RescheduleMeeting(ctx, ByID(b.ID), mustTime("2027-03-15T12:00:00Z"), now, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Address() != b.Address() || moved.Zone != "south" {
		t.Errorf("moved = %+v", moved)
	}
	got, _ := s.Get(ctx, ByID(b.ID))
	if got.Address() != b.Address() {
		t.Errorf("stored address after reschedule = %q", got.Address())
	}
}

func TestDaySheet(t *testing.T) {
	s := newService(t, serviceDir(t))
	ctx := context.Background()
	for _, r := range []Request{
		visitReq(sv13, "c-south", "32110"),
		visitReq(sv8, "a-north", "32101"),
		visitReq(sv10, "b-north", "32102"),
		visitReq(sv13, "d-nozone", "32199"),
		req("intro-call", mustTime("2027-03-12T21:00:00Z"), "e-call"),
		visitReq(mustTime("2027-03-15T12:00:00Z"), "other-day", "32101"),
	} {
		if _, err := s.Book(ctx, r, now); err != nil {
			t.Fatalf("book %s: %v", r.Name, err)
		}
	}
	sheet, err := s.Day(ctx, "2027-03-12", now)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		name   string
		travel time.Duration
		source string
	}{
		{"a-north", 0, TravelNone},
		{"b-north", 0, TravelTable},
		{"c-south", 90 * time.Minute, TravelTable},
		{"d-nozone", 30 * time.Minute, TravelBuffer},
		{"e-call", 0, TravelNone},
	}
	if len(sheet.Jobs) != len(want) {
		t.Fatalf("jobs = %+v", sheet.Jobs)
	}
	for i, w := range want {
		j := sheet.Jobs[i]
		if j.Name != w.name || j.Travel != w.travel || j.TravelSource != w.source {
			t.Errorf("job %d = %s %v %s, want %+v", i, j.Name, j.Travel, j.TravelSource, w)
		}
	}
	if sheet.Jobs[0].EventName != "Service visit" || sheet.Jobs[0].Length != time.Hour {
		t.Errorf("job 0 = %+v", sheet.Jobs[0])
	}
	if _, err := s.Day(ctx, "12/03/2027", now); err == nil {
		t.Error("bad date accepted")
	}
	empty, err := s.Day(ctx, "", now)
	if err != nil || empty.Date.Format("2006-01-02") != "2027-03-01" || len(empty.Jobs) != 0 {
		t.Errorf("today = %+v, %v", empty, err)
	}
}
