package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestServeHealthz(t *testing.T) {
	dir := fixtureCopy(t)
	base, stderr, stop := runTestServer(t, dir, false, nil, 5*time.Second, 5*time.Second)
	resp, err := http.Get(base + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if strings.TrimSpace(string(body)) != `{"status":"ok"}` {
		t.Errorf("body = %q, want {\"status\":\"ok\"}", string(body))
	}
	if strings.Contains(stderr.String(), "calendar") {
		t.Errorf("serve without calendars logged calendar work:\n%s", stderr.String())
	}
	if err := stop(); err != nil {
		t.Fatalf("serve shutdown: %v", err)
	}
}
