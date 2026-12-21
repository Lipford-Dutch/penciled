package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

// startServeOnce runs serve on a free loopback port until it is ready, then
// stops it: what one start of the server does to instance_state.
func startServeOnce(t *testing.T, dir string) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr bytes.Buffer
	ready := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- serve(ctx, "127.0.0.1:0", dir, nil, &stderr, func(addr string) { ready <- addr })
	}()
	select {
	case <-ready:
	case err := <-errCh:
		t.Fatalf("serve exited early: %v\n%s", err, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatalf("serve did not become ready:\n%s", stderr.String())
	}
	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("serve shutdown: %v", err)
	}
	return stderr.String()
}

func outboundStatus(t *testing.T, dir string) jsonOutboundStatus {
	t.Helper()
	out := expect(t, exitOK, "outbound", "status", "--json", "--data", dir, fixedNow)
	var snap jsonOutboundStatus
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatalf("unmarshal status: %v\n%s", err, out)
	}
	return snap
}

// Bug 1 of #61: commands run from a shell without the server's environment
// read instance_state and never pause a live server.
func TestCLICommandsWithDifferentEnvDoNotPause(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "test-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	dir := fixtureWithMail(t, srv.Port())

	// The server runs with its own PENCILED_BASE_URL.
	t.Setenv("PENCILED_BASE_URL", "https://live.example.com")
	startServeOnce(t, dir)
	if snap := outboundStatus(t, dir); snap.PersistedOrigin != "https://live.example.com" || snap.OutboundPaused {
		t.Fatalf("after serve: %+v", snap)
	}

	// A shell without the variable sees config.toml's base_url instead.
	t.Setenv("PENCILED_BASE_URL", "")
	expect(t, exitOK, "check", "--data", dir, fixedNow)
	expect(t, exitOK, "outbound", "status", "--data", dir, fixedNow)
	expect(t, exitOK, "bookings", "--data", dir, fixedNow)
	expect(t, exitOK, "book", "intro-call", "2027-03-12T14:00:00Z",
		"--name", "Ann", "--email", "ann@example.com", "--data", dir, fixedNow)
	expect(t, exitOK, "mail", "test", "--data", dir)
	expect(t, exitOK, "sync", "--data", dir, fixedNow)

	snap := outboundStatus(t, dir)
	if snap.OutboundPaused {
		t.Fatalf("a CLI command paused outbound: %+v", snap)
	}
	if snap.PersistedOrigin != "https://live.example.com" {
		t.Fatalf("a CLI command changed last_origin to %q", snap.PersistedOrigin)
	}
}

