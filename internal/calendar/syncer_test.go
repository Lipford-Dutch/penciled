package calendar

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// busyAt9 is a feed event over the Friday 09:00 intro-call slot.
var busyAt9 = feed("UID:dentist\nDTSTART:20270312T140000Z\nDTEND:20270312T142000Z")

func TestNeverSyncedBlocksEverything(t *testing.T) {
	e := newEnv(t, icsTOML)
	svc := e.service(t)
	if _, err := openAt(t, svc, "intro-call"); err == nil || !strings.Contains(err.Error(), "ics:work has never synced") {
		t.Fatalf("Open before any sync err = %v", err)
	}
	if _, err := svc.Book(ctx, req("intro-call", call10, "a"), now); err == nil {
		t.Fatal("booked while a source has never synced")
	}
	if list, _ := svc.List(ctx, booking.Filter{}); len(list) != 0 {
		t.Errorf("stored %v", list)
	}
	// A failed first sync still blocks: there is nothing to go on.
	if err := e.syncer().SyncOnce(ctx); err == nil {
		t.Fatal("sync of a missing feed succeeded")
	}
	if _, err := openAt(t, svc, "intro-call"); err == nil {
		t.Fatal("Open after a failed first sync succeeded")
	}
	states, _ := States(ctx, loadCfg(t, e.dir), e.st)
	if len(states) != 1 || states[0].Status != StatusNeverSynced || !strings.Contains(states[0].Describe(now), "404") {
		t.Errorf("states = %+v", states)
	}
}

func TestSyncFeedAndKeepDataOnFailure(t *testing.T) {
	e := newEnv(t, icsTOML)
	e.writeFeed(t, "work.ics", busyAt9)
	s := e.syncer()
	if err := s.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	svc := e.service(t)
	open, err := openAt(t, svc, "intro-call")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := open[call9]; ok {
		t.Error("09:00 open over a feed event")
	}
	if _, ok := open[call10]; !ok {
		t.Error("10:00 closed")
	}
	if _, err := svc.Book(ctx, req("intro-call", call9, "a"), now); !errors.Is(err, booking.ErrSlotTaken) {
		t.Errorf("book over feed event err = %v", err)
	}

	// Switch the feed to failing an hour later: the error is recorded and
	// the old busy time still blocks.
	if err := os.WriteFile(filepath.Join(e.feeds, "work.ics.fail"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s.Now = func() time.Time { return now.Add(time.Hour) }
	if err := s.SyncOnce(ctx); err == nil || !strings.Contains(err.Error(), "ics:work: feed answered 503") {
		t.Fatalf("failing sync err = %v", err)
	}
	open, err = openAt(t, svc, "intro-call")
	if _, ok := open[call9]; err != nil || ok {
		t.Errorf("after a failed sync: 09:00 open=%v err=%v", ok, err)
	}
	states, _ := States(ctx, loadCfg(t, e.dir), e.st)
	want := "failing: feed answered 503 Service Unavailable; using busy time from 1h ago"
	if states[0].Status != StatusFailing || states[0].Describe(now.Add(2*time.Hour)) != strings.Replace(want, "1h", "2h", 1) {
		t.Errorf("state = %+v: %s", states[0], states[0].Describe(now.Add(2*time.Hour)))
	}

	// Recovery with the event gone reopens the slot.
	os.Remove(filepath.Join(e.feeds, "work.ics.fail"))
	e.writeFeed(t, "work.ics", feed())
	if err := s.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	open, _ = openAt(t, svc, "intro-call")
	if _, ok := open[call9]; !ok {
		t.Error("09:00 still closed after the event left the feed")
	}
	if states, _ := States(ctx, loadCfg(t, e.dir), e.st); states[0].Describe(now.Add(time.Hour)) != "ok, synced under a minute ago" {
		t.Errorf("recovered: %s", states[0].Describe(now.Add(time.Hour)))
	}
}

func TestSyncWindow(t *testing.T) {
	e := newEnv(t, "")
	_, types, err := config.Load(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	from, to := syncWindow(now, types)
	// intro-call books 30 days ahead, the longest of the fixture types.
	if !from.Equal(now.Add(-24*time.Hour)) || !to.Equal(now.Add(31*24*time.Hour)) {
		t.Errorf("window = %v .. %v", from, to)
	}
}

func TestLoopSyncsOnEachTick(t *testing.T) {
	e := newEnv(t, icsTOML+"[calendar]\nrefresh = \"2m\"\n")
	e.writeFeed(t, "work.ics", busyAt9)
	ticks := make(chan time.Time)
	asked := make(chan time.Duration, 4)
	s := e.syncer()
	s.After = func(d time.Duration) <-chan time.Time { asked <- d; return ticks }
	c, cancel := context.WithCancel(ctx)
	done := make(chan error)
	defer cancel()
	if err := s.SyncOnce(c); err != nil {
		t.Fatal(err)
	}
	go func() { done <- s.Loop(c) }()

	if d := <-asked; d != 2*time.Minute {
		t.Errorf("waited %v, want the 2m refresh", d)
	}
	states, _ := States(ctx, loadCfg(t, e.dir), e.st)
	if states[0].Status != StatusOK {
		t.Fatalf("after first sync: %+v", states[0])
	}
	e.writeFeed(t, "work.ics", "garbage")
	ticks <- now
	<-asked
	states, _ = States(ctx, loadCfg(t, e.dir), e.st)
	if states[0].Status != StatusFailing || !strings.Contains(states[0].Error, "not a valid iCalendar feed") {
		t.Errorf("after bad tick: %+v", states[0])
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Loop = %v", err)
	}
}

func TestFetchLimits(t *testing.T) {
	big := strings.Repeat("x", maxFeedBytes+1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			_, _ = w.Write([]byte(big))
		case "/slow":
			time.Sleep(300 * time.Millisecond)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/hop":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/hop5", "/hop4", "/hop3", "/hop2": // /hopN redirects N times before /ok
			http.Redirect(w, r, "/hop"+string(r.URL.Path[4]-1), http.StatusFound)
		case "/hop1":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/hop6":
			http.Redirect(w, r, "/hop5", http.StatusFound)
		case "/ok":
			_, _ = w.Write([]byte(feed()))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := NewFeedClientWithOptions(100*time.Millisecond, true)
	tests := []struct{ path, want string }{
		{"/big", "larger than 10 MB"},
		{"/slow", "no answer before the timeout"},
		{"/loop", "more than 5 redirects"},
		{"/missing", "feed answered 404"},
		{"/hop", ""},
		{"/hop5", ""}, // five redirects are followed, as docs/config.md says
		{"/hop6", "more than 5 redirects"},
	}
	for _, tt := range tests {
		c := client
		if tt.path == "/big" {
			c = NewFeedClientWithOptions(time.Minute, true)
		}
		_, err := fetchFeed(ctx, c, srv.URL+tt.path+"?secret=s3cr3t")
		switch {
		case tt.want == "" && err != nil:
			t.Errorf("%s: %v", tt.path, err)
		case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
			t.Errorf("%s: err = %v, want %q", tt.path, err, tt.want)
		case err != nil && strings.Contains(err.Error(), "s3cr3t"):
			t.Errorf("%s: error leaks the feed URL: %v", tt.path, err)
		}
	}
}

// A feed that synced, was removed and came back under the same name with
// another address has never synced: the old feed's "ok" and its busy time
// say nothing about the new one, so no times are offered until it is read.
func TestReplacedFeedIsNeverSynced(t *testing.T) {
	e := newEnv(t, icsTOML)
	e.writeFeed(t, "work.ics", busyAt9)
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	svc := e.service(t)
	if _, err := openAt(t, svc, "intro-call"); err != nil {
		t.Fatalf("Open after a good sync: %v", err)
	}

	// Same name, different URL (as remove then add in the admin leaves it).
	cfgPath := filepath.Join(e.dir, "config.toml")
	body, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(strings.Replace(string(body), "/work.ics", "/other.ics", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Before any sync of the new feed: blocked, and reported as never synced.
	if _, err := openAt(t, svc, "intro-call"); err == nil || !strings.Contains(err.Error(), "ics:work has never synced") {
		t.Fatalf("Open after the feed was replaced err = %v", err)
	}
	if _, err := svc.Book(ctx, req("intro-call", call10, "a"), now); err == nil {
		t.Fatal("booked against a replaced feed that has never synced")
	}
	states, _ := States(ctx, loadCfg(t, e.dir), e.st)
	if len(states) != 1 || states[0].Status != StatusNeverSynced {
		t.Fatalf("states = %+v", states)
	}
	// A failed first sync of the new feed still blocks, and drops the old feed's busy time.
	if err := e.syncer().SyncOnce(ctx); err == nil {
		t.Fatal("sync of the missing new feed succeeded")
	}
	if _, err := openAt(t, svc, "intro-call"); err == nil {
		t.Fatal("Open after a failed first sync of the replaced feed succeeded")
	}
	if rows, _ := e.st.BusyOverlapping(ctx, []string{"ics:work"}, now, now.AddDate(0, 1, 0)); len(rows) != 0 {
		t.Errorf("old feed's busy time kept: %v", rows)
	}
	// Once the new feed is read, its own busy time applies.
	e.writeFeed(t, "other.ics", feed())
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	open, err := openAt(t, svc, "intro-call")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := open[call9]; !ok {
		t.Error("09:00 still closed by the old feed's event")
	}
	// The same URL again keeps its state across syncs.
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if states, _ := States(ctx, loadCfg(t, e.dir), e.st); states[0].Status != StatusOK {
		t.Errorf("state after resync = %+v", states[0])
	}
}

func TestSyncFailureWebhook(t *testing.T) {
	e := newEnv(t, icsTOML)
	if _, err := e.st.CreateWebhook(ctx, "sink", "https://example.test", []string{"calendar.sync_failed"}, now); err != nil {
		t.Fatal(err)
	}
	if err := e.syncer().SyncOnce(ctx); err == nil {
		t.Fatal("expected missing feed")
	}
	j, err := e.st.ClaimWebhook(ctx, now)
	if err != nil || !strings.Contains(j.Body, `"data":{"status":"failed"}`) || strings.Contains(j.Body, "work") || strings.Contains(j.Body, "http") {
		t.Fatal("missing or unsafe sync event", err)
	}
	e.writeFeed(t, "work.ics", busyAt9)
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if j, err := e.st.ClaimWebhook(ctx, now); err != nil || j.ID != 0 {
		t.Fatal("unexpected event", err)
	}
}
