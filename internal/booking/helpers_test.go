package booking

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// now is the fixed clock used by every test (2027-03-01 07:00 EST).
var now = mustTime("2027-03-01T12:00:00Z")

// Fixture slots, Friday 2027-03-12 in America/New_York (EST, UTC-5).
var (
	call9   = mustTime("2027-03-12T14:00:00Z") // intro-call 09:00
	call930 = mustTime("2027-03-12T14:30:00Z") // intro-call 09:30
	call10  = mustTime("2027-03-12T15:00:00Z") // intro-call 10:00
	visit8  = mustTime("2027-03-12T13:00:00Z") // estimate-visit 08:00-10:00, capacity 2
	visit13 = mustTime("2027-03-12T18:00:00Z") // estimate-visit 13:00-15:00, capacity 1
)

// crewVisit is an extra window type with a large capacity for the
// concurrency test.
const crewVisit = `name = "Crew visit"
kind = "window"
length = "1h"
how_far_ahead = "60d"

[[windows]]
start = "08:00"
end = "12:00"
capacity = 5

[hours]
fri = ["08:00-12:00"]
`

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// fixtureDir copies testdata/data (plus crew-visit) into a temp folder.
func fixtureDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join("..", "..", "testdata", "data")
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "types", "crew-visit.toml"), []byte(crewVisit), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// newService opens a Service on dir with its own store handle.
func newService(t *testing.T, dir string) *Service {
	t.Helper()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &Service{DataDir: dir, Store: st, Logf: t.Logf}
}

func req(slug string, start time.Time, name string) Request {
	return Request{Type: slug, Start: start, Name: name, Email: name + "@example.com"}
}

// openStarts lists the open slot starts of slug on Friday 2027-03-12, and
// the capacity left in each.
func openStarts(t *testing.T, s *Service, slug string) map[time.Time]int {
	t.Helper()
	from := mustTime("2027-03-12T05:00:00Z")
	open, err := s.Open(context.Background(), slug, from, from.Add(24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	out := map[time.Time]int{}
	for _, sl := range open {
		out[sl.Start] = sl.CapacityLeft
	}
	return out
}

type fakeBusy []slots.Interval

func (f fakeBusy) Busy(context.Context, time.Time, time.Time) ([]slots.Interval, error) {
	return f, nil
}

type event struct {
	kind string
	id   int64
}

type fakeNotifier struct {
	events []event
	err    error
}

func (f *fakeNotifier) Booked(_ context.Context, b Booking) error {
	f.events = append(f.events, event{"booked", b.ID})
	return f.err
}

func (f *fakeNotifier) Cancelled(_ context.Context, b Booking) error {
	f.events = append(f.events, event{"cancelled", b.ID})
	return f.err
}

func (f *fakeNotifier) Rescheduled(_ context.Context, _, b Booking) error {
	f.events = append(f.events, event{"rescheduled", b.ID})
	return f.err
}

type failingBusy struct{}

func (failingBusy) Busy(context.Context, time.Time, time.Time) ([]slots.Interval, error) {
	return nil, errors.New("calendar ics:work has never synced")
}
