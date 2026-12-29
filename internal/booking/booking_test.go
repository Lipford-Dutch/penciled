package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

func TestBookExact(t *testing.T) {
	s := newService(t, fixtureDir(t))
	b, err := s.Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatal(err)
	}
	if b.ID != 1 || b.Kind != "exact" || !b.Start.Equal(call9) || !b.End.Equal(call9.Add(30*time.Minute)) {
		t.Errorf("booking = %+v", b)
	}
	if b.TimeZone != "America/New_York" || b.Status != StatusConfirmed || !b.CreatedAt.Equal(now) {
		t.Errorf("defaults: zone=%q status=%q created=%v", b.TimeZone, b.Status, b.CreatedAt)
	}
	if len(b.CancelToken) != 43 || len(b.RescheduleToken) != 43 || b.CancelToken == b.RescheduleToken {
		t.Errorf("tokens %q %q", b.CancelToken, b.RescheduleToken)
	}
	if _, err := s.Book(ctx, req("intro-call", call9, "b"), now); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("second booking err = %v, want ErrSlotTaken", err)
	}
	open := openStarts(t, s, "intro-call")
	// 09:00 is taken; the 10-minute buffer after it also blocks 09:30.
	if _, ok := open[call9]; ok {
		t.Error("09:00 still open")
	}
	if _, ok := open[call930]; ok {
		t.Error("09:30 open inside the buffer")
	}
	if _, ok := open[call10]; !ok {
		t.Error("10:00 not open")
	}
}

func TestBookRefusesNearMatchAndBadInput(t *testing.T) {
	s := newService(t, fixtureDir(t))
	if _, err := s.Book(ctx, req("intro-call", call9.Add(time.Minute), "a"), now); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("off-grid start err = %v", err)
	}
	if _, err := s.Book(ctx, req("intro-call", mustTime("2027-03-01T13:00:00Z"), "a"), now); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("inside minimum notice err = %v", err)
	}
	if _, err := s.Book(ctx, req("nope", call9, "a"), now); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown type err = %v", err)
	}
	bad := []Request{
		{Type: "intro-call", Start: call9, Name: " ", Email: "a@example.com"},
		{Type: "intro-call", Start: call9, Name: "A\r\nBcc: x@example.com", Email: "a@example.com"},
		{Type: "intro-call", Start: call9, Name: strings.Repeat("a", 201), Email: "a@example.com"},
		{Type: "intro-call", Start: call9, Name: "A", Email: "not an address"},
		{Type: "intro-call", Start: call9, Name: "A", Email: "A <a@example.com>"},
		{Type: "intro-call", Start: call9, Name: "A", Email: "a@example.com", TimeZone: "Mars/Base"},
		{Type: "intro-call", Name: "A", Email: "a@example.com"},
	}
	for _, r := range bad {
		var ve *ValidationError
		if _, err := s.Book(ctx, r, now); !errors.As(err, &ve) {
			t.Errorf("Book(%+v) err = %v, want ValidationError", r, err)
		}
	}
}

func TestBookWindowTakesCapacity(t *testing.T) {
	s := newService(t, fixtureDir(t))
	for i := 0; i < 2; i++ {
		b, err := s.Book(ctx, req("estimate-visit", visit8, fmt.Sprint("v", i)), now)
		if err != nil {
			t.Fatalf("booking %d: %v", i, err)
		}
		if b.Kind != "window" || !b.End.Equal(visit8.Add(2*time.Hour)) {
			t.Errorf("window booking = %+v", b)
		}
		if left, ok := openStarts(t, s, "estimate-visit")[visit8]; i == 0 && left != 1 || i == 1 && ok {
			t.Errorf("after %d bookings capacity left = %d (open %v)", i+1, left, ok)
		}
	}
	if _, err := s.Book(ctx, req("estimate-visit", visit8, "v3"), now); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("third booking err = %v, want ErrSlotTaken", err)
	}
}

func TestCancelReopens(t *testing.T) {
	s := newService(t, fixtureDir(t))
	b, _ := s.Book(ctx, req("intro-call", call9, "a"), now)
	if _, err := s.Cancel(ctx, ByToken(b.RescheduleToken), now); !errors.Is(err, ErrNotFound) {
		t.Errorf("cancel by reschedule token err = %v, want ErrNotFound", err)
	}
	got, err := s.Cancel(ctx, ByToken(b.CancelToken), now.Add(time.Hour))
	if err != nil || got.Status != StatusCancelled || !got.UpdatedAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("Cancel = %+v, %v", got, err)
	}
	if _, err := s.Cancel(ctx, ByID(b.ID), now); !errors.Is(err, ErrAlreadyCancelled) {
		t.Errorf("second cancel err = %v", err)
	}
	if _, err := s.Cancel(ctx, ByID(99), now); !errors.Is(err, ErrNotFound) {
		t.Errorf("cancel 99 err = %v", err)
	}
	if _, ok := openStarts(t, s, "intro-call")[call9]; !ok {
		t.Error("cancelled slot did not reopen")
	}
	if _, err := s.Book(ctx, req("intro-call", call9, "c"), now); err != nil {
		t.Errorf("rebook after cancel: %v", err)
	}
	if _, err := s.RescheduleMeeting(ctx, ByID(b.ID), call10, now, 0, nil); err == nil {
		t.Error("rescheduled a cancelled booking")
	}
}

func TestRescheduleMovesAndFrees(t *testing.T) {
	s := newService(t, fixtureDir(t))
	b, _ := s.Book(ctx, req("intro-call", call9, "a"), now)
	other, err := s.Book(ctx, req("intro-call", call10.Add(30*time.Minute), "b"), now)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.RescheduleMeeting(ctx, ByToken(b.CancelToken), call10, now, 0, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("reschedule by cancel token err = %v", err)
	}
	if _, err := s.RescheduleMeeting(ctx, ByToken(b.RescheduleToken), other.Start, now, 0, nil); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("reschedule onto a taken slot err = %v", err)
	}
	// Moving to 09:30 is only possible because its own 09:00 place is freed.
	moved, err := s.RescheduleMeeting(ctx, ByToken(b.RescheduleToken), call930, now, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if moved.ID != b.ID || moved.CancelToken != b.CancelToken || moved.RescheduleToken != b.RescheduleToken {
		t.Errorf("reschedule changed identity: %+v", moved)
	}
	if !moved.Start.Equal(call930) || !moved.End.Equal(call930.Add(30*time.Minute)) {
		t.Errorf("moved to %v-%v", moved.Start, moved.End)
	}
	stored, _ := s.Get(ctx, ByToken(b.CancelToken))
	if !stored.Start.Equal(call930) {
		t.Errorf("stored start = %v", stored.Start)
	}
	// 09:00 plus its 10-minute buffer would run into the moved booking.
	if _, err := s.Book(ctx, req("intro-call", call9, "c"), now); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("09:00 after move err = %v", err)
	}
	if _, err := s.Book(ctx, req("intro-call", call10, "d"), now); err == nil {
		t.Error("10:00 open although 09:30 + buffer reaches it")
	}
	later := call9.Add(-30 * time.Minute) // Friday 08:30 is outside hours
	if _, err := s.RescheduleMeeting(ctx, ByID(b.ID), later, now, 0, nil); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("reschedule outside hours err = %v", err)
	}
}

func TestOtherTypeBookingsBlock(t *testing.T) {
	s := newService(t, fixtureDir(t))
	if _, err := s.Book(ctx, req("estimate-visit", visit8, "v"), now); err != nil {
		t.Fatal(err)
	}
	open := openStarts(t, s, "intro-call")
	for _, start := range []time.Time{call9, call930} {
		if _, ok := open[start]; ok {
			t.Errorf("intro-call %v open during an estimate window", start)
		}
	}
	if _, ok := open[call10]; !ok {
		t.Error("intro-call 10:00 closed after the window ends")
	}
	if _, err := s.Book(ctx, req("intro-call", call9, "a"), now); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("book over another type err = %v", err)
	}
}

func TestBusySourceBlocks(t *testing.T) {
	s := newService(t, fixtureDir(t))
	s.Busy = []BusySource{fakeBusy{{Start: call9, End: call9.Add(20 * time.Minute)}}}
	if _, ok := openStarts(t, s, "intro-call")[call9]; ok {
		t.Error("busy slot listed as open")
	}
	if _, err := s.Book(ctx, req("intro-call", call9, "a"), now); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("book over busy time err = %v", err)
	}
	// A busy hour leaves the 13:00-15:00 window room for a one-hour job.
	s.Busy = []BusySource{fakeBusy{{Start: visit13, End: visit13.Add(time.Hour)}}}
	if _, err := s.Book(ctx, req("estimate-visit", visit13, "v"), now); err != nil {
		t.Errorf("window with a free hour: %v", err)
	}
	s.Busy = []BusySource{fakeBusy{{Start: visit8, End: visit8.Add(2 * time.Hour)}}}
	if _, err := s.Book(ctx, req("estimate-visit", visit8, "w"), now); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("window without a free hour err = %v", err)
	}
}

func TestNotifierErrorDoesNotFail(t *testing.T) {
	s := newService(t, fixtureDir(t))
	var logged []string
	s.Logf = func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }
	ok := &fakeNotifier{}
	s.Notifiers = []Notifier{&fakeNotifier{err: errors.New("smtp down")}, ok}
	b, err := s.Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatalf("Book with failing notifier: %v", err)
	}
	if _, err := s.Get(ctx, ByID(b.ID)); err != nil {
		t.Errorf("booking not stored: %v", err)
	}
	if _, err := s.RescheduleMeeting(ctx, ByID(b.ID), call10, now, 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cancel(ctx, ByID(b.ID), now); err != nil {
		t.Fatal(err)
	}
	want := []event{{"booked", 1}, {"rescheduled", 1}, {"cancelled", 1}}
	if fmt.Sprint(ok.events) != fmt.Sprint(want) {
		t.Errorf("events = %v, want %v", ok.events, want)
	}
	if len(logged) != 3 {
		t.Errorf("logged %d errors, want 3: %v", len(logged), logged)
	}
}

func TestListAndGet(t *testing.T) {
	s := newService(t, fixtureDir(t))
	a, _ := s.Book(ctx, req("intro-call", call10, "a"), now)
	b, _ := s.Book(ctx, req("estimate-visit", visit8, "b"), now)
	_, _ = s.Cancel(ctx, ByID(a.ID), now)
	confirmed, _ := s.List(ctx, Filter{EndAfter: now})
	all, _ := s.List(ctx, Filter{IncludeCancelled: true})
	if len(confirmed) != 1 || confirmed[0].ID != b.ID || len(all) != 2 || all[0].ID != b.ID {
		t.Errorf("confirmed=%v all=%v", confirmed, all)
	}
	if _, err := s.Get(ctx, ByToken("nope")); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(nope) err = %v", err)
	}
}

// TestBusySourceErrorBlocks: when busy time cannot be known (a calendar
// that has never synced), no slot is offered and nothing can be booked or
// moved, rather than offering times that may be taken.
func TestBusySourceErrorBlocks(t *testing.T) {
	s := newService(t, fixtureDir(t))
	b, err := s.Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatal(err)
	}
	s.Busy = []BusySource{fakeBusy{}, failingBusy{}}
	from := mustTime("2027-03-12T05:00:00Z")
	if open, err := s.Open(ctx, "intro-call", from, from.Add(24*time.Hour), now); !errors.Is(err, ErrUnavailable) || len(open) != 0 ||
		!strings.Contains(err.Error(), "never synced") {
		t.Errorf("Open = %v, %v; want no slots and ErrUnavailable with the cause", open, err)
	}
	if _, err := s.Book(ctx, req("intro-call", call10, "b"), now); !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrSlotTaken) {
		t.Errorf("Book err = %v, want ErrUnavailable", err)
	}
	if _, err := s.RescheduleMeeting(ctx, ByID(b.ID), call10, now, 0, nil); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Reschedule err = %v, want ErrUnavailable", err)
	}
	if list, _ := s.List(ctx, Filter{}); len(list) != 1 || !list[0].Start.Equal(call9) {
		t.Errorf("bookings = %v", list)
	}
	// Cancelling needs no busy time and still works.
	if _, err := s.Cancel(ctx, ByID(b.ID), now); err != nil {
		t.Errorf("Cancel: %v", err)
	}
}

type cancelCheckingNotifier struct {
	cancelParent func()
	sawErr       error
	called       int
}

func (c *cancelCheckingNotifier) check(ctx context.Context) error {
	c.called++
	c.cancelParent()
	c.sawErr = ctx.Err()
	return nil
}

func (c *cancelCheckingNotifier) Booked(ctx context.Context, _ Booking) error { return c.check(ctx) }
func (c *cancelCheckingNotifier) Cancelled(ctx context.Context, _ Booking) error {
	return c.check(ctx)
}
func (c *cancelCheckingNotifier) Rescheduled(ctx context.Context, _, _ Booking) error {
	return c.check(ctx)
}

func TestNotifierIgnoresCallerCancel(t *testing.T) {
	s := newService(t, fixtureDir(t))
	reqCtx, cancel := context.WithCancel(context.Background())
	n := &cancelCheckingNotifier{cancelParent: cancel}
	s.Notifiers = []Notifier{n}

	if _, err := s.Book(reqCtx, req("intro-call", call9, "a"), now); err != nil {
		t.Fatalf("Book: %v", err)
	}
	if n.called != 1 {
		t.Fatalf("notifier called %d times, want 1", n.called)
	}
	if n.sawErr != nil {
		t.Fatalf("notifier context was cancelled: %v", n.sawErr)
	}
	if reqCtx.Err() == nil {
		t.Fatal("expected parent context to be cancelled")
	}
}

func TestBookingWebhookLifecycle(t *testing.T) {
	s := newService(t, fixtureDir(t))
	events := []string{"booking.created", "booking.rescheduled", "booking.canceled"}
	if _, err := s.Store.CreateWebhook(ctx, "sink", "https://example.test", events, now); err != nil {
		t.Fatal(err)
	}
	r := req("intro-call", call9, "a")
	r.IdempotencyKey = "same"
	b, err := s.Book(ctx, r, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Book(ctx, r, now); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RescheduleMeeting(ctx, ByID(b.ID), call10, now, 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Cancel(ctx, ByID(b.ID), now); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Cancel(ctx, ByID(b.ID), now); !errors.Is(err, ErrAlreadyCancelled) {
		t.Fatal(err)
	}
	for _, kind := range events {
		j, err := s.Store.ClaimWebhook(ctx, now)
		if err != nil || !strings.Contains(j.Body, kind) {
			t.Fatalf("missing %s: %v", kind, err)
		}
		for _, private := range []string{b.Email, b.CancelToken, b.RescheduleToken, b.InviteUID} {
			if strings.Contains(j.Body, private) {
				t.Fatal("private booking field leaked")
			}
		}
	}
	if j, err := s.Store.ClaimWebhook(ctx, now); err != nil || j.ID != 0 {
		t.Fatal("unexpected duplicate", err)
	}
}
