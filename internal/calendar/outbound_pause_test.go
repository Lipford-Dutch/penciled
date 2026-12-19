package calendar

import (
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakegoogle"
)

func TestWriterAndSyncerRespectOutboundPause(t *testing.T) {
	e := newEnv(t, googleTOML+`busy = ["primary"]
write = "primary"
`+icsTOML)
	e.writeFeed(t, "work.ics", "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:ics-1\r\nDTSTART:20270312T150000Z\r\nDTEND:20270312T153000Z\r\nSUMMARY:ICS Busy\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	e.google.Put("primary", fakegoogle.Event{
		ID: "g-busy-1", Status: "confirmed", Summary: "Google Busy",
		Start: fakegoogle.Time{DateTime: "2027-03-12T16:00:00Z"},
		End:   fakegoogle.Time{DateTime: "2027-03-12T16:30:00Z"},
	})
	e.connect(t)

	// Pause outbound before any sync or booking.
	if _, err := e.st.PauseOutbound(ctx, "restored backup", now); err != nil {
		t.Fatal(err)
	}

	// SyncOnce while paused MUST still read busy time from both ICS and Google.
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatalf("SyncOnce while paused: %v", err)
	}
	icsBusy, err := e.st.BusyOverlapping(ctx, []string{"ics:work", "google:primary"}, call9.Add(-time.Hour), call10.Add(4*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(icsBusy) != 2 {
		t.Fatalf("expected 2 busy intervals read while paused (ICS + Google), got %d", len(icsBusy))
	}

	// Book while paused: pending write-back row must be persisted, but ZERO
	// Google write calls may happen.
	w := NewWriter(e.dir, e.st, e.ep)
	svc := &booking.Service{
		DataDir:   e.dir,
		Store:     e.st,
		Busy:      []booking.BusySource{NewBusy(e.dir, e.st)},
		Notifiers: []booking.Notifier{w},
		Logf:      func(string, ...any) {},
	}
	b, err := svc.Book(ctx, booking.Request{
		Type:  "intro-call",
		Start: call9,
		Name:  "Ann Avery",
		Email: "ann@example.com",
	}, now)
	if err != nil {
		t.Fatalf("Book while paused: %v", err)
	}

	if got := e.google.Events("primary"); len(got) != 1 {
		t.Fatalf("Google events while paused = %d (want only the 1 pre-existing event, zero writes)", len(got))
	}
	pending, err := PendingWrites(ctx, e.st)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].BookingID != b.ID || pending[0].State != store.EventPending {
		t.Fatalf("pending writes while paused = %+v, want 1 pending for booking %d", pending, b.ID)
	}

	// Explicit Retry and SyncOnce while paused must still perform zero writes.
	if n, err := w.Retry(ctx); err != nil || n != 0 {
		t.Fatalf("Retry while paused = (%d, %v), want (0, nil)", n, err)
	}
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatalf("second SyncOnce while paused: %v", err)
	}
	if got := e.google.Events("primary"); len(got) != 1 {
		t.Fatalf("Google events after paused Retry/Sync = %d, want 1", len(got))
	}

	// Resume outbound: next Retry writes the queued booking to Google.
	if _, err := e.st.ResumeOutbound(ctx, "http://127.0.0.1:3003", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n, err := w.Retry(ctx); err != nil || n != 0 {
		t.Fatalf("Retry after resume = (%d, %v), want (0, nil)", n, err)
	}
	if got := e.google.Events("primary"); len(got) != 2 {
		t.Fatalf("Google events after resume = %d, want 2", len(got))
	}
	pending, err = PendingWrites(ctx, e.st)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending writes after resume = %d, want 0", len(pending))
	}
}
