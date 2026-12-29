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

// startServe runs serve at the fixture time until the test ends.
func startServe(t *testing.T, dir string) (string, *lockedBuffer) {
	t.Helper()
	base, logs, _ := runTestServer(t, dir, false, fixtureTime, 40*time.Second, 10*time.Second)
	return base, logs
}

func fixtureTime() time.Time { return time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC) }

// runTestServer returns the base URL, logs and an optional early shutdown.
// A zero stopWait waits for serve to finish without a separate test deadline.
func runTestServer(t *testing.T, dir string, restore bool, now func() time.Time, startWait, stopWait time.Duration) (string, *lockedBuffer, func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	logs := &lockedBuffer{}
	go func() {
		done <- serveWithRestore(ctx, "127.0.0.1:0", dir, restore, now, logs, func(addr string) { ready <- addr })
	}()
	stop := sync.OnceValue(func() error {
		cancel()
		if stopWait == 0 {
			return <-done
		}
		select {
		case err := <-done:
			return err
		case <-time.After(stopWait):
			t.Fatal("serve did not stop")
			return nil
		}
	})
	select {
	case addr := <-ready:
		t.Cleanup(func() { _ = stop() })
		return "http://" + addr, logs, stop
	case err := <-done:
		cancel()
		t.Fatalf("serve exited: %v\n%s", err, logs.String())
	case <-time.After(startWait):
		cancel()
		t.Fatalf("serve did not start:\n%s", logs.String())
	}
	return "", nil, nil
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
	appendConfig(t, dir, "\n[[calendar.ics]]\nname = \"work\"\nurl = \""+url+"\"\n")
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
	t.Setenv("PENCILED_ALLOW_LOCAL_FEEDS", "1")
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
	if code != http.StatusOK || h.Status != "ok" || len(h.Checks) != 0 {
		t.Errorf("healthz %d %+v", code, h)
	}

	// The feed starts failing: older busy time is in use, so the site keeps
	// working and /healthz says degraded with 200 (without leaking raw errors).
	if err := os.WriteFile(filepath.Join(feeds, "work.ics.fail"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	expect(t, exitError, "sync", "--data", dir, fixedNow)
	code, h = getHealth(t, base)
	if code != http.StatusOK || h.Status != "degraded" || len(h.Checks) != 0 {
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
	if code != http.StatusServiceUnavailable || h.Status != "unavailable" || len(h.Checks) != 0 {
		t.Errorf("healthz %d %+v", code, h)
	}
}
