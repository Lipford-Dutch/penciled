package calendar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakegoogle"
)

// connected is an env with Google connected and synced once.
func connected(t *testing.T, extra string) (*env, *booking.Service) {
	t.Helper()
	e := newEnv(t, extra)
	e.connect(t)
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	return e, e.service(t)
}

func row(t *testing.T, e *env, id int64) store.CalendarEvent {
	t.Helper()
	r, ok, err := e.st.CalendarEvent(ctx, id, "google")
	if !ok || err != nil {
		t.Fatalf("no calendar event row for booking %d: %v", id, err)
	}
	return r
}

func TestWriteBackLifecycle(t *testing.T) {
	e, svc := connected(t, googleTOML)
	b, err := svc.Book(ctx, booking.Request{Type: "intro-call", Start: call9, Name: "Ann Avery", Email: "ann@example.com", Note: "gate code 12"}, now)
	if err != nil {
		t.Fatal(err)
	}
	id := eventID(b)
	ev, ok := e.google.Events("primary")[id]
	if !ok {
		t.Fatalf("event %s not written: %v", id, e.google.Events("primary"))
	}
	if ev.Summary != "Intro call: Ann Avery" || ev.Start.DateTime != "2027-03-12T14:00:00Z" || ev.End.DateTime != "2027-03-12T14:30:00Z" ||
		ev.Start.TimeZone != "America/New_York" || ev.ExtendedProperties["private"]["penciled"] == "" ||
		!strings.Contains(ev.Description, "gate code 12") {
		t.Errorf("event = %+v", ev)
	}
	if r := row(t, e, b.ID); r.State != store.EventDone || r.CalendarID != "primary" || r.EventID != id {
		t.Errorf("row = %+v", r)
	}

	if _, err := svc.RescheduleMeeting(ctx, booking.ByID(b.ID), call10, now, 0, nil); err != nil {
		t.Fatal(err)
	}
	if ev := e.google.Events("primary")[id]; ev.Start.DateTime != "2027-03-12T15:00:00Z" {
		t.Errorf("after reschedule start = %s", ev.Start.DateTime)
	}
	if _, err := svc.Cancel(ctx, booking.ByID(b.ID), now); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.google.Events("primary")[id]; ok {
		t.Error("event still there after cancel")
	}
	if r := row(t, e, b.ID); r.State != store.EventDone {
		t.Errorf("row after cancel = %+v", r)
	}
}

func TestWriteBackWindowAfterServiceRemoval(t *testing.T) {
	e := newEnv(t, "")
	w := Writer{DataDir: e.dir}
	b := store.Booking{EventType: "service-visit", Name: "Pat", Kind: "window", Start: call9, End: call9.Add(2 * time.Hour)}
	cfg, err := config.LoadConfig(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	summary, desc, _ := w.eventText(b, cfg, func(s string) string { return s })
	if summary != "Appointment: Pat (arrival 9:00 AM to 11:00 AM)" ||
		!strings.Contains(desc, "Arrival window 9:00 AM to 11:00 AM America/New_York.") {
		t.Errorf("missing service: %q, %q", summary, desc)
	}
	ev := w.event(b, "test", cfg)
	if ev.Start.TimeZone != "America/New_York" || ev.End.TimeZone != "America/New_York" || ev.Start.DateTime != "2027-03-12T14:00:00Z" {
		t.Errorf("wrong event times: %+v to %+v", ev.Start, ev.End)
	}
}

func TestWriteBackWindowEvent(t *testing.T) {
	e, svc := connected(t, googleTOML)
	b, err := svc.Book(ctx, req("estimate-visit", visit8, "cal"), now)
	if err != nil {
		t.Fatal(err)
	}
	ev := e.google.Events("primary")[eventID(b)]
	if ev.Start.DateTime != "2027-03-12T13:00:00Z" || ev.End.DateTime != "2027-03-12T15:00:00Z" ||
		!strings.Contains(ev.Summary, "arrival 8:00 AM to 10:00 AM") ||
		!strings.Contains(ev.Description, "Arrival window 8:00 AM to 10:00 AM America/New_York. The job takes 1h.") {
		t.Errorf("window event = %+v", ev)
	}
}

func TestWriteBackFailureIsRetried(t *testing.T) {
	e, svc := connected(t, googleTOML)
	e.google.FailNext(1)
	b, err := svc.Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatalf("a calendar failure undid the booking: %v", err)
	}
	if len(e.google.Events("primary")) != 0 {
		t.Fatal("event written although the API failed")
	}
	if r := row(t, e, b.ID); r.State != store.EventPending || !strings.Contains(r.LastError, "500") {
		t.Errorf("row = %+v", r)
	}
	if p, _ := PendingWrites(ctx, e.st); len(p) != 1 {
		t.Errorf("pending = %v", p)
	}
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.google.Events("primary")[eventID(b)]; !ok || row(t, e, b.ID).State != store.EventDone {
		t.Errorf("retry did not write the event: %+v", row(t, e, b.ID))
	}

	// A cancel whose delete fails is retried the same way.
	e.google.FailNext(1)
	if _, err := svc.Cancel(ctx, booking.ByID(b.ID), now); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.google.Events("primary")[eventID(b)]; !ok {
		t.Fatal("event gone although the delete failed")
	}
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.google.Events("primary")[eventID(b)]; ok {
		t.Error("retry did not delete the event")
	}
}

func TestWriteBackLostAnswerMakesNoDuplicate(t *testing.T) {
	e, svc := connected(t, googleTOML)
	e.google.DropNext(1) // the insert lands but its answer is lost
	b, err := svc.Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatal(err)
	}
	if row(t, e, b.ID).State != store.EventPending {
		t.Fatal("lost answer not left pending")
	}
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if evs := e.google.Events("primary"); len(evs) != 1 || row(t, e, b.ID).State != store.EventDone {
		t.Errorf("after retry: %d events, row %+v", len(evs), row(t, e, b.ID))
	}
}

func TestWriteBackOff(t *testing.T) {
	e, svc := connected(t, googleTOML+"write = \"\"\n")
	b, err := svc.Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.st.CalendarEvent(ctx, b.ID, "google"); ok || len(e.google.Events("primary")) != 0 {
		t.Error("wrote an event with write-back off")
	}
}

// TestOwnEventsNotBusyGoogle: a window of capacity 2 must stay open after
// its first booking, although that booking's event is on the calendar that
// busy time is read from.
func TestOwnEventsNotBusyGoogle(t *testing.T) {
	e, svc := connected(t, googleTOML)
	b, err := svc.Book(ctx, req("estimate-visit", visit8, "v1"), now)
	if err != nil {
		t.Fatal(err)
	}
	// A marked event penciled does not know (say, from a deleted database)
	// still counts as busy.
	e.google.Put("primary", fakegoogle.Event{ID: "penciled99t1", Start: gTimeAt("2027-03-12T18:00:00Z"), End: gTimeAt("2027-03-12T19:00:00Z"),
		ExtendedProperties: map[string]map[string]string{"private": {"penciled": "booking"}}})
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	ivs, _ := NewBusy(e.dir, e.st).Busy(ctx, now, now.Add(30*24*time.Hour))
	if got := spans(ivs); got != "03-12T18:00/03-12T19:00" {
		t.Errorf("busy = %s (own event %s must not count)", got, eventID(b))
	}
	open, err := openAt(t, svc, "estimate-visit")
	if err != nil || open[visit8] != 1 {
		t.Errorf("window places left = %d (%v), want 1", open[visit8], err)
	}
	if _, err := svc.Book(ctx, req("estimate-visit", visit8, "v2"), now); err != nil {
		t.Errorf("second place: %v", err)
	}
}

func TestOwnEventsNotBusyICS(t *testing.T) {
	// The Google calendar is read through its ICS address instead of the API.
	e := newEnv(t, icsTOML+googleTOML+"busy = []\n")
	e.writeFeed(t, "work.ics", feed())
	e.connect(t)
	svc := e.service(t)
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	b, err := svc.Book(ctx, req("estimate-visit", visit8, "v1"), now)
	if err != nil {
		t.Fatal(err)
	}
	e.writeFeed(t, "work.ics", feed(
		"UID:"+eventID(b)+"@google.com\nDTSTART:20270312T130000Z\nDTEND:20270312T150000Z",
		"UID:other@google.com\nDTSTART:20270312T180000Z\nDTEND:20270312T200000Z"))
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	open, err := openAt(t, svc, "estimate-visit")
	if err != nil || open[visit8] != 1 {
		t.Errorf("window places left = %d (%v), want 1", open[visit8], err)
	}
	if _, ok := open[mustTime("2027-03-12T18:00:00Z")]; ok {
		t.Error("13:00 window open over a feed event")
	}
}

// Google shows a description as HTML. What the visitor typed must arrive
// escaped, or "<ann@example.com>" is read as a tag and disappears and a
// note can put markup on the owner's calendar.
func TestWriteBackEscapesVisitorText(t *testing.T) {
	e, svc := connected(t, googleTOML)
	b, err := svc.Book(ctx, booking.Request{Type: "intro-call", Start: call9, Name: "Ann <b>Avery</b>", Email: "ann@example.com",
		Note: `see <a href="https://evil.example">here</a> & call`}, now)
	if err != nil {
		t.Fatal(err)
	}
	ev := e.google.Events("primary")[eventID(b)]
	for _, want := range []string{
		"With: Ann &lt;b&gt;Avery&lt;/b&gt; &lt;ann@example.com&gt;",
		"Note: see &lt;a href=&#34;https://evil.example&#34;&gt;here&lt;/a&gt; &amp; call",
	} {
		if !strings.Contains(ev.Description, want) {
			t.Errorf("description missing %q:\n%s", want, ev.Description)
		}
	}
	if strings.ContainsAny(ev.Description, "<>") {
		t.Errorf("description has raw markup:\n%s", ev.Description)
	}
	// The title is plain text in Google and stays as typed.
	if ev.Summary != "Intro call: Ann <b>Avery</b>" {
		t.Errorf("summary = %q", ev.Summary)
	}
}

// The arrival window in the title and description follows [business] time_format.
func TestWriteBackWindowFollowsClockFormat(t *testing.T) {
	e, svc := connected(t, googleTOML)
	cfgPath := filepath.Join(e.dir, "config.toml")
	body, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	body = []byte(strings.Replace(string(body), "[business]\n", "[business]\ntime_format = \"24h\"\n", 1))
	if err := os.WriteFile(cfgPath, body, 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := svc.Book(ctx, req("estimate-visit", visit8, "cal"), now)
	if err != nil {
		t.Fatal(err)
	}
	ev := e.google.Events("primary")[eventID(b)]
	if !strings.Contains(ev.Summary, "arrival 8:00 to 10:00") || !strings.Contains(ev.Description, "Arrival window 8:00 to 10:00 America/New_York") {
		t.Errorf("24h window event = %q / %q", ev.Summary, ev.Description)
	}
}
