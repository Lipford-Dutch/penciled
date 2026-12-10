package calendar

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func TestSyncContinuesWithOneBrokenEventType(t *testing.T) {
	e := newEnv(t, icsTOML)
	e.writeFeed(t, "work.ics", feed("UID:ev1\nDTSTART:20270312T140000Z\nDTEND:20270312T150000Z"))
	// Break one event type file.
	if err := os.WriteFile(filepath.Join(e.dir, "types", "broken.toml"), []byte("name = \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatalf("SyncOnce with one broken event type failed: %v", err)
	}
	states, err := States(ctx, loadCfg(t, e.dir), e.st)
	if err != nil || len(states) != 1 || states[0].Status != StatusOK {
		t.Fatalf("states = %+v, err = %v; want ok", states, err)
	}
}

func TestBusyFailsClosedAfterCoveredUntil(t *testing.T) {
	e := newEnv(t, icsTOML)
	e.writeFeed(t, "work.ics", feed())
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	states, err := States(ctx, loadCfg(t, e.dir), e.st)
	if err != nil || len(states) != 1 || states[0].CoveredUntil.IsZero() {
		t.Fatalf("expected non-zero CoveredUntil, got %+v, err=%v", states, err)
	}
	cov := states[0].CoveredUntil
	far := cov.Add(5 * 24 * time.Hour)
	ivs, err := NewBusy(e.dir, e.st).Busy(ctx, now, far)
	if err != nil {
		t.Fatal(err)
	}
	foundUncovered := false
	for _, iv := range ivs {
		if iv.Start.Equal(cov) && iv.End.Equal(far) {
			foundUncovered = true
		}
	}
	if !foundUncovered {
		t.Fatalf("expected uncovered interval [%s, %s) to be busy, got %+v", cov, far, ivs)
	}
}

func TestICSAllDayRRuleUntilWestOfUTC(t *testing.T) {
	// West of UTC (America/New_York): daily all-day event 2027-03-17 through 2027-03-19.
	body := feed(strings.Join([]string{
		"UID:allday-west",
		"DTSTART;VALUE=DATE:20270317",
		"DTEND;VALUE=DATE:20270318",
		"RRULE:FREQ=DAILY;UNTIL=20270319",
	}, "\n"))
	ivs, err := parseICS(strings.NewReader(body), newYork, mustTime("2027-03-15T00:00:00Z"), mustTime("2027-03-25T00:00:00Z"), noneOwn)
	if err != nil {
		t.Fatal(err)
	}
	if len(ivs) != 3 {
		t.Fatalf("got %d occurrences (%s), want 3 (including final day 2027-03-19)", len(ivs), spans(ivs))
	}
}

func TestICSWindowsTZIDs(t *testing.T) {
	body := feed(strings.Join([]string{
		"UID:outlook-est",
		`DTSTART;TZID="Eastern Standard Time":20270312T090000`,
		`DTEND;TZID="Eastern Standard Time":20270312T100000`,
	}, "\n"))
	ivs, err := parseICS(strings.NewReader(body), time.UTC, mustTime("2027-03-01T00:00:00Z"), mustTime("2027-04-01T00:00:00Z"), noneOwn)
	if err != nil {
		t.Fatalf("Windows TZID failed: %v", err)
	}
	if got := spans(ivs); got != "03-12T14:00/03-12T15:00" {
		t.Fatalf("Windows TZID spans = %s, want 03-12T14:00/03-12T15:00", got)
	}
}

func TestAcceptedInviteUIDNotBusyInICS(t *testing.T) {
	e := newEnv(t, icsTOML)
	e.writeFeed(t, "work.ics", feed())
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	svc := e.service(t)
	// Book 1 of 2 places in the 08:00-10:00 arrival window.
	b, err := svc.Book(ctx, req("estimate-visit", visit8, "Ann"), now)
	if err != nil {
		t.Fatal(err)
	}
	if b.InviteUID == "" {
		t.Fatal("expected non-empty InviteUID on booking")
	}
	// Owner accepts the emailed .ics invite; it appears in their ICS feed with b.InviteUID.
	e.writeFeed(t, "work.ics", feed(strings.Join([]string{
		"UID:" + b.InviteUID,
		"DTSTART:20270312T130000Z",
		"DTEND:20270312T150000Z",
	}, "\n")))
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	// The second place in the arrival window must STILL be open!
	slots, err := openAt(t, svc, "estimate-visit")
	if err != nil {
		t.Fatal(err)
	}
	if slots[visit8] != 1 {
		t.Fatalf("arrival window capacity left = %d, want 1 (own invite UID should not block window)", slots[visit8])
	}
}

func TestFetchSSRFBlocked(t *testing.T) {
	// Default client (allowLocal=false) must reject loopback and redirects to loopback/non-http.
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redir-file":
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
		default:
			_, _ = w.Write([]byte(feed()))
		}
	}))
	defer localSrv.Close()

	strictClient := NewFeedClientWithOptions(2*time.Second, false)
	if _, err := fetchFeed(ctx, strictClient, localSrv.URL+"/work.ics"); err == nil {
		t.Fatal("expected strict feed client to block loopback 127.0.0.1")
	}
	// Even with allowLocal=true, redirect to non-http/https scheme must be blocked.
	localClient := NewFeedClientWithOptions(2*time.Second, true)
	if _, err := fetchFeed(ctx, localClient, localSrv.URL+"/redir-file"); err == nil || !strings.Contains(err.Error(), "disallowed scheme") {
		t.Fatalf("expected disallowed scheme error on file:// redirect, got %v", err)
	}
}

func TestGooglePrimaryOriginStoredAsRealID(t *testing.T) {
	e := newEnv(t, googleTOML)
	e.connect(t)
	e.google.SetPrimaryID("owner-a@example.com")
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	recs, err := e.st.SourceStates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := recs["google:primary"].Origin; got != "owner-a@example.com" {
		t.Fatalf("google:primary origin = %q, want owner-a@example.com", got)
	}

	// Switching Google accounts changes the resolved primary calendar ID; origin updates cleanly.
	e.google.SetPrimaryID("owner-b@example.com")
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	recs, err = e.st.SourceStates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := recs["google:primary"].Origin; got != "owner-b@example.com" {
		t.Fatalf("google:primary origin after account switch = %q, want owner-b@example.com", got)
	}
}

func TestWriterSerializesAndChecksUpdatedAt(t *testing.T) {
	e := newEnv(t, googleTOML)
	e.connect(t)
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	svc := e.service(t)
	b, err := svc.Book(ctx, req("intro-call", call9, "Ann"), now)
	if err != nil {
		t.Fatal(err)
	}
	// Mark pending, then test MarkCalendarEventDone with a stale UpdatedAt leaves it pending.
	ev, ok, err := e.st.CalendarEvent(ctx, b.ID, providerGoogle)
	if err != nil || !ok {
		t.Fatalf("CalendarEvent = %+v, ok=%v, err=%v", ev, ok, err)
	}
	ev.State = store.EventPending
	if err := e.st.PutCalendarEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	updated, err := e.st.MarkCalendarEventDone(ctx, b.ID, providerGoogle, b.UpdatedAt.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if updated {
		t.Fatal("MarkCalendarEventDone succeeded with stale UpdatedAt; want false")
	}
	gotEv, _, _ := e.st.CalendarEvent(ctx, b.ID, providerGoogle)
	if gotEv.State != store.EventPending {
		t.Fatalf("state = %q, want pending", gotEv.State)
	}

	// Concurrent Writer calls for the same booking serialize cleanly under -race.
	w := NewWriter(e.dir, e.st, e.ep)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = w.Booked(ctx, booking.Booking(b))
		}()
	}
	wg.Wait()
	gotEv, _, _ = e.st.CalendarEvent(ctx, b.ID, providerGoogle)
	if gotEv.State != store.EventDone {
		t.Fatalf("state after concurrent writes = %q, want done", gotEv.State)
	}
}
