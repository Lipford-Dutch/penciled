package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakeics"
)

// lockedBuffer is a bytes.Buffer safe to write from serve's goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// startServe runs serve on a free port with the clock pinned to the fixture
// time and returns its base URL and log; it stops when the test ends.
func startServe(t *testing.T, dir string) (string, *lockedBuffer) {
	t.Helper()
	pinned := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(context.Background())
	addrCh := make(chan string, 1)
	errCh := make(chan error, 1)
	logs := &lockedBuffer{}
	go func() {
		errCh <- serve(ctx, "127.0.0.1:0", dir, func() time.Time { return pinned }, logs, func(a string) { addrCh <- a })
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-errCh:
		case <-time.After(10 * time.Second):
			t.Error("serve did not stop")
		}
	})
	select {
	case a := <-addrCh:
		return "http://" + a, logs
	case err := <-errCh:
		t.Fatalf("serve exited: %v\n%s", err, logs.String())
	case <-time.After(40 * time.Second):
		t.Fatal("serve did not start")
	}
	return "", nil
}

func httpGet(t *testing.T, u string) (int, string) {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// icsFixture is the fixture data folder reading one feed from url.
func icsFixture(t *testing.T, url string) string {
	t.Helper()
	dir := fixtureCopy(t)
	f, err := os.OpenFile(filepath.Join(dir, "config.toml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("\n[[calendar.ics]]\nname = \"work\"\nurl = \"" + url + "\"\n")
	f.Close()
	return dir
}

type health struct {
	Status string `json:"status"`
	Checks map[string]struct {
		OK     bool   `json:"ok"`
		Status string `json:"status"`
		Detail string `json:"detail"`
	} `json:"checks"`
}

func getHealth(t *testing.T, base string) (int, health) {
	t.Helper()
	code, body := httpGet(t, base+"/healthz")
	var h health
	if err := json.Unmarshal([]byte(body), &h); err != nil {
		t.Fatalf("healthz %q: %v", body, err)
	}
	return code, h
}

func TestServeSyncsCalendarsBeforeListening(t *testing.T) {
	feeds := t.TempDir()
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:dentist\r\nDTSTAMP:20270101T000000Z\r\n" +
		"DTSTART:20270312T140000Z\r\nDTEND:20270312T142000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	if err := os.WriteFile(filepath.Join(feeds, "work.ics"), []byte(ics), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(fakeics.Handler(feeds))
	defer srv.Close()
	dir := icsFixture(t, srv.URL+"/work.ics")
	base, logs := startServe(t, dir)

	// No `penciled sync` was run: serve synced before it listened.
	code, page := httpGet(t, base+"/intro-call?day=2027-03-12")
	if code != http.StatusOK || strings.Contains(page, "2027-03-12T14:00:00Z") || !strings.Contains(page, "2027-03-12T15:00:00Z") {
		t.Errorf("type page %d: busy 09:00 listed or 10:00 missing\n%s", code, logs.String())
	}
	code, h := getHealth(t, base)
	if c := h.Checks["calendar ics:work"]; code != http.StatusOK || h.Status != "ok" || !c.OK || !strings.HasPrefix(c.Detail, "ok, synced") {
		t.Errorf("healthz %d %+v", code, h)
	}

	// The feed starts failing: older busy time is in use, so the site keeps
	// working and /healthz says degraded with 200.
	if err := os.WriteFile(filepath.Join(feeds, "work.ics.fail"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	expect(t, exitError, "sync", "--data", dir, fixedNow)
	code, h = getHealth(t, base)
	c := h.Checks["calendar ics:work"]
	if code != http.StatusOK || h.Status != "degraded" || c.OK || c.Status != "degraded" || !strings.Contains(c.Detail, "failing: feed answered 503") {
		t.Errorf("healthz while failing %d %+v", code, h)
	}
	if code, page := httpGet(t, base+"/intro-call?day=2027-03-12"); code != http.StatusOK || strings.Contains(page, "2027-03-12T14:00:00Z") {
		t.Errorf("type page while failing: %d", code)
	}
}

func TestServeNeverSyncedPausesBooking(t *testing.T) {
	// Nothing listens on port 1, so the first sync fails at once.
	base, logs := startServe(t, icsFixture(t, "http://127.0.0.1:1/work.ics"))
	if !strings.Contains(logs.String(), "penciled: calendar sync: ics:work:") {
		t.Errorf("first sync failure not logged:\n%s", logs.String())
	}
	code, page := httpGet(t, base+"/intro-call")
	if code != http.StatusServiceUnavailable || !strings.Contains(page, "Online booking is paused") {
		t.Errorf("type page %d:\n%s", code, page)
	}
	if code, page := httpGet(t, base+"/"); code != http.StatusOK || !strings.Contains(page, "intro-call") {
		t.Errorf("index %d", code)
	}
	code, h := getHealth(t, base)
	c := h.Checks["calendar ics:work"]
	if code != http.StatusServiceUnavailable || h.Status != "unavailable" || c.Status != "unavailable" || !strings.HasPrefix(c.Detail, "never synced") {
		t.Errorf("healthz %d %+v", code, h)
	}
}
