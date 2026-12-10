package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakeics"
)

func TestServeCalendarAddedAfterStartupSyncsAndHealthzUpdates(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_FEEDS", "1")
	dir := fixtureCopy(t)
	// Start serve with NO calendars configured.
	base, _ := startServe(t, dir)

	code, h := getHealth(t, base)
	if code != http.StatusOK || h.Status != "ok" {
		t.Fatalf("initial /healthz = %d %+v, want 200 ok", code, h)
	}

	// Add an ICS feed to config.toml AFTER serve has started.
	feeds := t.TempDir()
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:late-feed\r\nDTSTAMP:20270101T000000Z\r\n" +
		"DTSTART:20270312T140000Z\r\nDTEND:20270312T143000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	if err := os.WriteFile(filepath.Join(feeds, "work.ics"), []byte(ics), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(fakeics.Handler(feeds))
	defer srv.Close()

	appendConfig(t, dir, fmt.Sprintf("\n[[calendar.ics]]\nname = \"work\"\nurl = \"%s/work.ics\"\n", srv.URL))

	// Immediately after adding the unsynced calendar, /healthz must reflect unavailable (503).
	code, h = getHealth(t, base)
	if code != http.StatusServiceUnavailable || h.Status != "unavailable" {
		t.Fatalf("/healthz after adding unsynced calendar = %d %+v, want 503 unavailable", code, h)
	}

	// After sync runs, /healthz dynamically becomes 200 ok again!
	expect(t, exitOK, "sync", "--data", dir, fixedNow)
	code, h = getHealth(t, base)
	if code != http.StatusOK || h.Status != "ok" {
		t.Fatalf("/healthz after sync = %d %+v, want 200 ok", code, h)
	}
}

func TestServeStalledSMTPDoesNotBlockBooking(t *testing.T) {
	// Start a TCP listener that accepts connections and stalls without replying.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stopStall := make(chan struct{})
	defer func() {
		close(stopStall)
		_ = ln.Close()
	}()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				<-stopStall
			}(conn)
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	dir := fixtureCopy(t)
	appendConfig(t, dir, fmt.Sprintf(`
[mail]
host = "127.0.0.1"
port = %s
security = "none"
from = "Shop <bookings@example.com>"
owner_to = "owner@example.com"
`, portStr))

	base, _ := startServe(t, dir)

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	form := url.Values{
		"start": {"2027-03-17T13:00:00Z"},
		"tz":    {"America/New_York"},
		"name":  {"Fast Visitor"},
		"email": {"fast@example.com"},
	}
	t0 := time.Now()
	resp, err := client.PostForm(base+"/intro-call", form)
	elapsed := time.Since(t0)
	if err != nil {
		t.Fatalf("POST /intro-call with stalled SMTP failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /intro-call status = %d, want 303", resp.StatusCode)
	}
	if !strings.HasPrefix(resp.Header.Get("Location"), "/b/") {
		t.Fatalf("unexpected Location %q", resp.Header.Get("Location"))
	}
	if elapsed > 2*time.Second {
		t.Fatalf("POST /intro-call blocked on stalled SMTP for %v", elapsed)
	}
}
