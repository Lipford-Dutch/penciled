package calendar

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/netguard"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakecaldav"
)

const (
	davUser = "ann@icloud.com"
	davPass = "abcd-efgh-ijkl-mnop"
)

// davEnv is a data folder with one [[calendar.caldav]] calendar "icloud"
// on a fake CalDAV server, read for busy time and/or written to.
type davEnv struct {
	*env
	fake *fakecaldav.Fake
	srv  *httptest.Server
	url  string // the calendar collection

	clockMu sync.Mutex
	clock   time.Time
}

func newDAVEnv(t *testing.T, busy, write bool, extra string) *davEnv {
	t.Helper()
	t.Setenv(EnvAllowLocalFeeds, "1")
	fake := fakecaldav.New(davUser, davPass)
	path := fake.AddCalendar("home", "Home")
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)
	toml := "[[calendar.caldav]]\nname = \"icloud\"\nurl = \"" + srv.URL + path + "\"\nusername = \"" + davUser + "\"\n" +
		"password_file = \"secrets/caldav_password\"\nbusy = " + boolStr(busy) + "\nwrite = " + boolStr(write) + "\n"
	e := newEnv(t, toml+extra)
	if err := os.WriteFile(filepath.Join(e.dir, "secrets", "caldav_password"), []byte(davPass+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &davEnv{env: e, fake: fake, srv: srv, url: srv.URL + path, clock: now}
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func (d *davEnv) now() time.Time {
	d.clockMu.Lock()
	defer d.clockMu.Unlock()
	return d.clock
}

func (d *davEnv) advance(by time.Duration) {
	d.clockMu.Lock()
	defer d.clockMu.Unlock()
	d.clock = d.clock.Add(by)
}

func (d *davEnv) writer() *Writer {
	return &Writer{DataDir: d.dir, Store: d.st, Endpoints: d.ep, Now: d.now}
}

func (d *davEnv) svc(t *testing.T, w *Writer) *booking.Service {
	return &booking.Service{
		DataDir: d.dir, Store: d.st, Logf: t.Logf,
		Busy:      []booking.BusySource{NewBusy(d.dir, d.st)},
		Notifiers: []booking.Notifier{w},
	}
}

func (d *davEnv) davRow(t *testing.T, id int64) store.CalendarEvent {
	t.Helper()
	r, ok, err := d.st.CalendarEvent(ctx, id, providerCalDAV)
	if err != nil || !ok {
		t.Fatalf("caldav row of booking %d: ok=%v err=%v", id, ok, err)
	}
	return r
}

// methods lists "METHOD If-None-Match" of the requests since index from.
func (d *davEnv) methods(from int) []string {
	var out []string
	for _, r := range d.fake.Requests()[from:] {
		s := r.Method
		if r.IfNoneMatch != "" {
			s += " " + r.IfNoneMatch
		}
		out = append(out, s)
	}
	return out
}

func TestCalDAVBusySync(t *testing.T) {
	d := newDAVEnv(t, true, false, "")
	d.fake.Put("home", "busy.ics", feed("UID:busy-1\nDTSTART:20270312T150000Z\nDTEND:20270312T153000Z"))
	d.fake.Put("home", "free.ics", feed("UID:free-1\nTRANSP:TRANSPARENT\nDTSTART:20270312T160000Z\nDTEND:20270312T163000Z"))
	d.fake.Put("home", "gone.ics", feed("UID:gone-1\nSTATUS:CANCELLED\nDTSTART:20270312T170000Z\nDTEND:20270312T173000Z"))
	d.fake.Put("home", "weekly.ics", feed("UID:weekly-1\nDTSTART:20270305T180000Z\nDTEND:20270305T190000Z\nRRULE:FREQ=WEEKLY;COUNT=2"))
	d.fake.Put("home", "mine.ics", feed("UID:penciled77t1\nDTSTART:20270312T200000Z\nDTEND:20270312T210000Z"))
	// penciled77t1 is a CalDAV event penciled wrote for booking 77.
	if _, err := d.svc(t, d.writer()).Book(ctx, req("intro-call", call9, "x"), now); err == nil {
		t.Fatal("booked although caldav:icloud has never synced")
	}
	if err := d.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	ivs, err := NewBusy(d.dir, d.st).Busy(ctx, now, now.Add(30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := spans(ivs), "03-05T18:00/03-05T19:00 03-12T15:00/03-12T15:30 03-12T18:00/03-12T19:00 03-12T20:00/03-12T21:00"; got != want {
		t.Errorf("busy = %s\nwant   %s", got, want)
	}
	var report *fakecaldav.Request
	for _, r := range d.fake.Requests() {
		if r.Method == "REPORT" {
			report = &r
		}
	}
	if report == nil || report.Depth != "1" || !strings.Contains(report.Body, `<C:time-range start="20270228T120000Z"`) ||
		!strings.Contains(report.Body, `comp-filter name="VEVENT"`) {
		t.Errorf("REPORT = %+v", report)
	}
	states, _ := States(ctx, loadCfg(t, d.dir), d.st)
	if len(states) != 1 || states[0].Source != "caldav:icloud" || states[0].Status != StatusOK {
		t.Errorf("states = %+v", states)
	}
}

// TestCalDAVWriteBackLifecycle: PUT (create only) on book, PUT replacing the
// same UID with a higher SEQUENCE on reschedule, DELETE on cancel, and a
// repeated DELETE of an event already gone is done, not an error. The
// event is on the calendar busy time is read from and must not block.
func TestCalDAVWriteBackLifecycle(t *testing.T) {
	d := newDAVEnv(t, true, true, "")
	if err := d.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	w := d.writer()
	svc := d.svc(t, w)
	n := len(d.fake.Requests())
	b, err := svc.Book(ctx, req("estimate-visit", visit8, "v1"), now)
	if err != nil {
		t.Fatal(err)
	}
	res := eventID(b) + ".ics"
	ev, ok := d.fake.Events("home")[res]
	if !ok {
		t.Fatalf("no event %s; have %v", res, d.fake.Events("home"))
	}
	if got := d.methods(n); strings.Join(got, ",") != "PUT *" {
		t.Errorf("requests on book = %v, want one create-only PUT", got)
	}
	for _, want := range []string{"UID:" + eventID(b), "SEQUENCE:0", "DTSTART:20270312T130000Z", "DTEND:20270312T150000Z", "STATUS:CONFIRMED", "BEGIN:VEVENT", "DTSTAMP:"} {
		if !strings.Contains(ev, want) {
			t.Errorf("event lacks %q:\n%s", want, ev)
		}
	}
	if r := d.davRow(t, b.ID); r.State != store.EventDone || r.CalendarID != "icloud" {
		t.Errorf("row = %+v", r)
	}

	// Our own event does not read back as busy: the window keeps its place.
	if err := d.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	open, err := openAt(t, svc, "estimate-visit")
	if err != nil || open[visit8] != 1 {
		t.Errorf("window places left = %d (%v), want 1", open[visit8], err)
	}

	// Reschedule: same resource, new time, SEQUENCE 1, still one event.
	n = len(d.fake.Requests())
	moved := visit8.Add(2 * time.Hour)
	if _, err := svc.RescheduleMeeting(ctx, booking.ByID(b.ID), moved, now, 0, nil); err != nil {
		t.Fatal(err)
	}
	evs := d.fake.Events("home")
	if len(evs) != 1 || !strings.Contains(evs[res], "DTSTART:20270312T150000Z") || !strings.Contains(evs[res], "SEQUENCE:1") {
		t.Errorf("after reschedule: %v", evs)
	}
	if got := d.methods(n); strings.Join(got, ",") != "PUT *,PUT" {
		t.Errorf("requests on reschedule = %v, want create-only PUT then replacing PUT", got)
	}

	// Cancel deletes it.
	if _, err := svc.Cancel(ctx, booking.ByID(b.ID), now); err != nil {
		t.Fatal(err)
	}
	if len(d.fake.Events("home")) != 0 {
		t.Errorf("event left after cancel: %v", d.fake.Events("home"))
	}
	if r := d.davRow(t, b.ID); r.State != store.EventDone {
		t.Errorf("row after cancel = %+v", r)
	}

	// A repeated delete (the event already gone) answers 404 and is done.
	r := d.davRow(t, b.ID)
	r.State = store.EventPending
	if err := d.st.PutCalendarEvent(ctx, r); err != nil {
		t.Fatal(err)
	}
	n = len(d.fake.Requests())
	if left, err := w.Retry(ctx); err != nil || left != 0 {
		t.Fatalf("repeat cancel Retry = %d, %v", left, err)
	}
	if got := d.methods(n); strings.Join(got, ",") != "DELETE" || d.davRow(t, b.ID).State != store.EventDone {
		t.Errorf("repeat cancel: requests %v, row %+v", got, d.davRow(t, b.ID))
	}
}

// A retried create whose first answer was lost finds the resource there
// and replaces it: never a second event.
func TestCalDAVRetryMakesNoDuplicate(t *testing.T) {
	d := newDAVEnv(t, false, true, "")
	w := d.writer()
	b, err := d.svc(t, w).Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatal(err)
	}
	r := d.davRow(t, b.ID)
	r.State = store.EventPending
	if err := d.st.PutCalendarEvent(ctx, r); err != nil {
		t.Fatal(err)
	}
	if left, err := w.Retry(ctx); err != nil || left != 0 {
		t.Fatalf("Retry = %d, %v", left, err)
	}
	if evs := d.fake.Events("home"); len(evs) != 1 {
		t.Errorf("events after a repeated PUT = %d, want 1", len(evs))
	}
}

func TestCalDAVRetryAfter503WithBackoff(t *testing.T) {
	d := newDAVEnv(t, false, true, "")
	w := d.writer()
	svc := d.svc(t, w)
	d.fake.FailNext(1, http.StatusServiceUnavailable)
	b, err := svc.Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatalf("a calendar failure undid the booking: %v", err)
	}
	r := d.davRow(t, b.ID)
	if r.State != store.EventPending || !strings.Contains(r.LastError, "503") || r.Attempts != 1 || !r.NextTry.Equal(now.Add(retryBase)) {
		t.Fatalf("row after 503 = %+v", r)
	}
	if len(d.fake.Events("home")) != 0 {
		t.Fatal("event written although the server failed")
	}
	if p, _ := PendingWrites(ctx, d.st); len(p) != 1 {
		t.Errorf("pending = %v", p)
	}

	// Not due yet: Retry leaves it alone.
	n := len(d.fake.Requests())
	if left, err := w.Retry(ctx); err != nil || left != 0 || len(d.fake.Requests()) != n {
		t.Fatalf("Retry before backoff = %d, %v, %d requests", left, err, len(d.fake.Requests())-n)
	}

	// A second failure doubles the wait.
	d.advance(retryBase)
	d.fake.FailNext(1, http.StatusBadGateway)
	if left, _ := w.Retry(ctx); left != 1 {
		t.Fatalf("Retry with a failing server = %d left, want 1", left)
	}
	if r := d.davRow(t, b.ID); r.Attempts != 2 || !r.NextTry.Equal(d.now().Add(2*retryBase)) {
		t.Fatalf("row after second failure = %+v", r)
	}

	d.advance(2 * retryBase)
	if left, err := w.Retry(ctx); err != nil || left != 0 {
		t.Fatalf("Retry after backoff = %d, %v", left, err)
	}
	if r := d.davRow(t, b.ID); r.State != store.EventDone || r.Attempts != 0 || !r.NextTry.IsZero() || r.LastError != "" {
		t.Errorf("row after success = %+v", r)
	}
	if len(d.fake.Events("home")) != 1 {
		t.Error("retry did not write the event")
	}
}

func TestRetryDelayIsBounded(t *testing.T) {
	for attempts, want := range map[int]time.Duration{1: 30 * time.Second, 2: time.Minute, 3: 2 * time.Minute, 6: 15 * time.Minute, 50: 15 * time.Minute} {
		if got := retryDelay(attempts); got != want {
			t.Errorf("retryDelay(%d) = %v, want %v", attempts, got, want)
		}
	}
}

func TestCalDAVOutboundPauseHoldsWrites(t *testing.T) {
	d := newDAVEnv(t, true, true, "")
	d.fake.Put("home", "busy.ics", feed("UID:busy-1\nDTSTART:20270312T180000Z\nDTEND:20270312T183000Z"))
	if _, err := d.st.PauseOutbound(ctx, "restored backup", now); err != nil {
		t.Fatal(err)
	}
	// Reading busy time goes on while paused.
	if err := d.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if ivs, _ := d.st.BusyOverlapping(ctx, []string{"caldav:icloud"}, now, now.Add(30*24*time.Hour)); len(ivs) != 1 {
		t.Fatalf("busy while paused = %v", ivs)
	}
	w := d.writer()
	n := len(d.fake.Requests())
	b, err := d.svc(t, w).Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatal(err)
	}
	if left, err := w.Retry(ctx); err != nil || left != 0 {
		t.Fatalf("Retry while paused = %d, %v", left, err)
	}
	if err := d.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	for _, m := range d.methods(n) {
		if m != "REPORT" {
			t.Errorf("write request %q while paused", m)
		}
	}
	if r := d.davRow(t, b.ID); r.State != store.EventPending {
		t.Fatalf("row while paused = %+v", r)
	}
	if _, err := d.st.ResumeOutbound(ctx, "http://127.0.0.1:3003", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if left, err := w.Retry(ctx); err != nil || left != 0 {
		t.Fatalf("Retry after resume = %d, %v", left, err)
	}
	if _, ok := d.fake.Events("home")[eventID(b)+".ics"]; !ok || d.davRow(t, b.ID).State != store.EventDone {
		t.Errorf("not written after resume: %v", d.fake.Events("home"))
	}
}

// Sync errors are stored and shown; they must never carry the password or
// the calendar's address.
func TestCalDAVErrorsAreRedacted(t *testing.T) {
	d := newDAVEnv(t, true, true, "")
	if err := os.WriteFile(filepath.Join(d.dir, "secrets", "caldav_password"), []byte("wrong-secret-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := d.syncer().SyncOnce(ctx)
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "app-specific password") {
		t.Fatalf("sync error = %v", err)
	}
	states, _ := States(ctx, loadCfg(t, d.dir), d.st)
	_, berr := d.svc(t, d.writer()).Book(ctx, req("intro-call", call9, "a"), now)
	for _, msg := range []string{err.Error(), states[0].Error, errString(berr)} {
		for _, secret := range []string{"wrong-secret-pass", d.url, strings.TrimPrefix(d.url, d.srv.URL), "/calendars/user/"} {
			if strings.Contains(msg, secret) {
				t.Errorf("error %q leaks %q", msg, secret)
			}
		}
	}

	// The redaction itself, for a server that repeats what it was sent.
	c := &CalDAV{URL: d.url, Username: davUser, Password: "s3cret-pass"}
	got := c.redact(errors.New("bad s3cret-pass at " + d.url + "x.ics")).Error()
	if strings.Contains(got, "s3cret-pass") || strings.Contains(got, d.url) {
		t.Errorf("redact = %q", got)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestCalDAVCheckAndDiscover(t *testing.T) {
	d := newDAVEnv(t, true, false, "")
	d.fake.AddCalendar("work", "Work & Jobs")
	hc := NewCalDAVHTTPClient(caldavTimeout, true)
	c := &CalDAV{HTTP: hc, URL: d.url, Username: davUser, Password: davPass}
	name, err := c.Check(ctx)
	if err != nil || name != "Home" {
		t.Fatalf("Check = %q, %v", name, err)
	}
	if r := d.fake.Requests(); r[len(r)-1].Method != "PROPFIND" || r[len(r)-1].Depth != "0" {
		t.Errorf("Check sent %+v", r[len(r)-1])
	}
	root := &CalDAV{HTTP: hc, URL: d.srv.URL + "/", Username: davUser, Password: davPass}
	if _, err := root.Check(ctx); !errors.Is(err, ErrNotCalendar) {
		t.Fatalf("Check of the root = %v, want ErrNotCalendar", err)
	}
	cals, err := root.Discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cals) != 2 || cals[0].Name != "Home" || cals[0].URL != d.url || cals[1].Name != "Work & Jobs" {
		t.Errorf("Discover = %+v", cals)
	}
	// Discovery went through the 301 at /.well-known/caldav as a PROPFIND.
	var wellKnown, afterIt fakecaldav.Request
	for i, r := range d.fake.Requests() {
		if r.Path == "/.well-known/caldav" {
			wellKnown, afterIt = r, d.fake.Requests()[i+1]
			break
		}
	}
	if wellKnown.Method != "PROPFIND" || afterIt.Method != "PROPFIND" || afterIt.Path != "/" || afterIt.Depth != "0" {
		t.Errorf("redirect followed as %+v then %+v", wellKnown, afterIt)
	}
	bad := &CalDAV{HTTP: hc, URL: d.url, Username: davUser, Password: "nope-nope"}
	if _, err := bad.Check(ctx); err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "nope-nope") {
		t.Errorf("Check with a bad password = %v", err)
	}
}

func TestCalDAVClientRefusesMetadataAndPrivateAddresses(t *testing.T) {
	for _, tc := range []struct {
		addr       string
		allowLocal bool
		blocked    bool
	}{
		{"169.254.169.254:80", true, true},
		{"168.63.129.16:80", true, true},
		{"100.100.100.200:80", true, true},
		{"[fd00:ec2::254]:80", true, true},
		{"[fe80::1]:80", true, true},
		{"100.64.0.1:443", true, false},
		{"100.64.0.1:443", false, true},
		{"0.1.2.3:80", false, true},
		{"198.18.0.1:443", false, true},
		{"[64:ff9b::127.0.0.1]:443", false, true},
		{"127.0.0.1:80", true, false},
		{"10.0.0.5:443", true, false},
		{"127.0.0.1:80", false, true},
		{"10.0.0.5:443", false, true},
		{"169.254.169.254:80", false, true},
	} {
		check := netguard.Control(tc.allowLocal, ErrBlockedAddress)
		if err := check("tcp", tc.addr, nil); (err != nil) != tc.blocked {
			t.Errorf("%s allowLocal=%v: err = %v, want blocked=%v", tc.addr, tc.allowLocal, err, tc.blocked)
		}
	}
}

func TestFeedAndCalDAVClientGuardAndIgnoreProxy(t *testing.T) {
	var proxyHits int
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(proxy.Close)
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("HTTPS_PROXY", proxy.URL)

	// Local mode on ICS feeds must still block link-local and cloud metadata.
	feedLocal := NewFeedClientWithOptions(2*time.Second, true)
	for _, raw := range []string{"http://169.254.169.254/latest/meta-data/", "http://168.63.129.16/machine/", "http://100.100.100.200/latest/meta-data/"} {
		if _, err := feedLocal.Get(raw); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("feedLocal.Get(%s) = %v, want ErrBlockedAddress", raw, err)
		}
	}

	// Non-local feed and CalDAV clients ignore HTTP_PROXY and block loopback/CGNAT.
	for name, hc := range map[string]*http.Client{
		"feed":   NewFeedClientWithOptions(2*time.Second, false),
		"caldav": NewCalDAVHTTPClient(2*time.Second, false),
	} {
		for _, raw := range []string{"http://127.0.0.1:80/cal.ics", "http://100.64.0.1/cal.ics"} {
			if _, err := hc.Get(raw); !errors.Is(err, ErrBlockedAddress) {
				t.Errorf("%s.Get(%s) = %v, want ErrBlockedAddress", name, raw, err)
			}
		}
	}
	if proxyHits != 0 {
		t.Errorf("proxy received %d requests, want 0", proxyHits)
	}
}

func TestCalDAVDiscoverCrossHostAuthScope(t *testing.T) {
	var httpHits, httpsHits int
	var sawHTTPSAuth bool

	otherHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpHits++
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(otherHTTP.Close)
	otherHTTPURL := strings.Replace(otherHTTP.URL, "127.0.0.1", "localhost", 1)

	otherHTTPS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpsHits++
		if _, _, ok := r.BasicAuth(); ok {
			sawHTTPSAuth = true
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(otherHTTPS.Close)

	// 1. Cross-host plain HTTP current-user-principal is refused before dialing.
	frontHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:propstat><D:prop><D:current-user-principal><D:href>` + otherHTTPURL + `/principal/</D:href></D:current-user-principal></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
	}))
	t.Cleanup(frontHTTP.Close)

	c := &CalDAV{HTTP: NewCalDAVHTTPClient(caldavTimeout, true), URL: frontHTTP.URL + "/", Username: davUser, Password: davPass}
	if _, err := c.Discover(ctx); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("Discover cross-host HTTP = %v, want https error", err)
	}
	if httpHits != 0 {
		t.Errorf("cross-host HTTP server got %d requests, want 0", httpHits)
	}

	// 2. Cross-host HTTPS calendar-home-set is followed over HTTPS without credentials.
	// Use localhost for front and 127.0.0.1 for otherHTTPS (whose test cert is valid for 127.0.0.1).
	frontHTTPS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		if r.URL.Path == "/principal/" {
			_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:propstat><D:prop><C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav"><D:href>` + otherHTTPS.URL + `/home/</D:href></C:calendar-home-set></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
			return
		}
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:propstat><D:prop><D:current-user-principal><D:href>/principal/</D:href></D:current-user-principal></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
	}))
	t.Cleanup(frontHTTPS.Close)
	frontHTTPSURL := strings.Replace(frontHTTPS.URL, "127.0.0.1", "localhost", 1)

	tlsClient := otherHTTPS.Client()
	c2 := &CalDAV{HTTP: tlsClient, URL: frontHTTPSURL + "/", Username: davUser, Password: davPass}
	if _, err := c2.Discover(ctx); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("Discover cross-host HTTPS = %v, want 401", err)
	}
	if httpsHits != 1 {
		t.Errorf("cross-host HTTPS server got %d requests, want 1", httpsHits)
	}
	if sawHTTPSAuth {
		t.Error("credentials were sent to cross-host HTTPS calendar-home-set")
	}
}

func TestCalDAVRemovedCalendarAbandonsPendingWrites(t *testing.T) {
	d := newDAVEnv(t, false, true, "")
	w := d.writer()
	svc := d.svc(t, w)
	d.fake.FailNext(1, http.StatusServiceUnavailable)
	b, err := svc.Book(ctx, req("intro-call", call9, "a"), now)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := PendingWrites(ctx, d.st); len(p) != 1 {
		t.Fatalf("pending before removal = %v, want 1", p)
	}

	// Remove the CalDAV calendar from config.toml (simulating manual edit or rename).
	cfgPath := filepath.Join(d.dir, "config.toml")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	trimmed := strings.Split(string(raw), "[[calendar.caldav]]")[0]
	if err := os.WriteFile(cfgPath, []byte(trimmed), 0o644); err != nil {
		t.Fatal(err)
	}

	d.advance(retryBase)
	if left, err := w.Retry(ctx); err != nil || left != 0 {
		t.Fatalf("Retry after calendar removal = %d, %v; want 0, nil", left, err)
	}
	if r := d.davRow(t, b.ID); r.State != store.EventAbandoned {
		t.Errorf("row after removal = %+v, want abandoned", r)
	}
	if p, _ := PendingWrites(ctx, d.st); len(p) != 0 {
		t.Errorf("pending after removal = %v, want 0", p)
	}

	// Cancelling the booking later must not resurrect the abandoned row.
	if _, err := svc.Cancel(ctx, booking.ByID(b.ID), now); err != nil {
		t.Fatal(err)
	}
	if r := d.davRow(t, b.ID); r.State != store.EventAbandoned {
		t.Errorf("row after cancel = %+v, want still abandoned", r)
	}
	if p, _ := PendingWrites(ctx, d.st); len(p) != 0 {
		t.Errorf("pending after cancel = %v, want 0", p)
	}
}

func TestCalDAVRedirectKeepsAuthOnlyOnSameSite(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"caldav.icloud.com", "p12-caldav.icloud.com", true},
		{"caldav.icloud.com", "caldav.icloud.com", true},
		{"dav.example.com", "evil.com", false},
		{"example.com", "evil.example.com.attacker.net", false},
		{"example.com", "other.com", false},
		{"10.0.0.1", "20.0.0.1", false},
	} {
		if got := sameSite(tc.a, tc.b); got != tc.want {
			t.Errorf("sameSite(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}

// A redirect to another host does not carry the password along.
func TestCalDAVRedirectToOtherHostDropsAuth(t *testing.T) {
	d := newDAVEnv(t, true, false, "")
	var sawAuth bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _, sawAuth = r.BasicAuth()
		d.fake.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(other.Close)
	otherURL := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, otherURL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(front.Close)
	c := &CalDAV{HTTP: NewCalDAVHTTPClient(caldavTimeout, true), URL: front.URL + "/calendars/user/home/", Username: davUser, Password: davPass}
	if _, err := c.Check(ctx); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("Check through a cross-host redirect = %v, want 401", err)
	}
	if sawAuth {
		t.Error("credentials sent to another host")
	}
}

func TestCalDAVEventFormat(t *testing.T) {
	b := store.Booking{ID: 7, Start: call9, End: call9.Add(30 * time.Minute), RescheduleCount: 2,
		CreatedAt: now, UpdatedAt: now.Add(time.Hour)}
	long := strings.Repeat("é", 60)
	ics := string(caldavEvent(b, "penciled7t1", "Call: Ann, Bob; \\ ok", "line one\nline two "+long, "1 Main St, Town", now))
	for _, want := range []string{"UID:penciled7t1\r\n", "SEQUENCE:2\r\n", "DTSTART:20270312T140000Z\r\n", "DTEND:20270312T143000Z\r\n",
		`SUMMARY:Call: Ann\, Bob\; \\ ok` + "\r\n", `LOCATION:1 Main St\, Town` + "\r\n", "X-PENCILED-BOOKING-ID:7\r\n", "END:VCALENDAR\r\n"} {
		if !strings.Contains(ics, want) {
			t.Errorf("event lacks %q:\n%s", want, ics)
		}
	}
	for _, line := range strings.Split(strings.TrimSuffix(ics, "\r\n"), "\r\n") {
		if len(line) > 75 {
			t.Errorf("line longer than 75 octets: %q", line)
		}
	}
	// It reads back with the ICS parser as the booking's time.
	ivs, err := parseICS(strings.NewReader(ics), newYork, now, now.Add(30*24*time.Hour), noneOwn)
	if err != nil || spans(ivs) != "03-12T14:00/03-12T14:30" {
		t.Errorf("read back = %s, %v", spans(ivs), err)
	}
	if !strings.Contains(ics, `DESCRIPTION:line one\nline two `) {
		t.Errorf("description not escaped:\n%s", ics)
	}
}
