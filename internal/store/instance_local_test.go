package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

func openInstanceStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestIsLocalOrigin(t *testing.T) {
	for origin, want := range map[string]bool{
		"http://127.0.0.1:3003":     true,
		"http://127.0.0.1:51234":    true,
		"http://localhost:3003":     true,
		"http://app.localhost":      true,
		"http://[::1]:3003":         true,
		"http://0.0.0.0:3003":       true,
		"https://book.example.com":  false,
		"http://192.168.1.20:3003":  false,
		"https://localhost.example": false,
		"":                          false,
	} {
		if got := store.IsLocalOrigin(origin); got != want {
			t.Errorf("IsLocalOrigin(%q) = %v, want %v", origin, got, want)
		}
	}
}

// Bug 2 of #61: the first serve ran on the default address, then the owner set
// a real public address in Settings. That is first setup, not a restore.
func TestReconcileDefaultToRealOriginDoesNotPause(t *testing.T) {
	st := openInstanceStore(t)
	ctx := context.Background()
	t1 := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

	inst, _, err := st.ReconcileOrigin(ctx, "http://127.0.0.1:3003", t1)
	if err != nil {
		t.Fatal(err)
	}
	if inst.LastOrigin != "" || inst.OutboundPaused {
		t.Fatalf("default origin must not be recorded or pause: %+v", inst)
	}
	inst, newly, err := st.ReconcileOrigin(ctx, "https://book.example.com", t1.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if newly || inst.OutboundPaused {
		t.Fatalf("default to real origin paused: %+v", inst)
	}
	if inst.LastOrigin != "https://book.example.com" {
		t.Fatalf("LastOrigin = %q, want the real origin", inst.LastOrigin)
	}
	// A real-origin to real-origin change still pauses.
	inst, newly, err = st.ReconcileOrigin(ctx, "https://other.example.com", t1.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !newly || !inst.OutboundPaused {
		t.Fatalf("real to real origin change must pause: %+v", inst)
	}
}

// Bug 3 of #61: the desktop app's loopback port changes between launches.
func TestReconcileLoopbackPortChangesDoNotPause(t *testing.T) {
	st := openInstanceStore(t)
	ctx := context.Background()
	t1 := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	for i, origin := range []string{"http://127.0.0.1:51234", "http://127.0.0.1:60001", "http://localhost:3003", "http://[::1]:4000"} {
		inst, newly, err := st.ReconcileOrigin(ctx, origin, t1.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if newly || inst.OutboundPaused || inst.LastOrigin != "" {
			t.Fatalf("%s: loopback origin paused or was recorded: %+v", origin, inst)
		}
	}
}

// Resuming while the configured origin is local stores no home.
func TestResumeOnLocalOriginStoresNoHome(t *testing.T) {
	st := openInstanceStore(t)
	ctx := context.Background()
	t1 := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	if _, _, err := st.ReconcileOrigin(ctx, "https://book.example.com", t1); err != nil {
		t.Fatal(err)
	}
	inst, err := st.ResumeOutbound(ctx, "http://127.0.0.1:3003", t1.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if inst.LastOrigin != "" {
		t.Fatalf("resume on a local origin stored %q", inst.LastOrigin)
	}
}

func TestHeldOutboundEmpty(t *testing.T) {
	st := openInstanceStore(t)
	h, err := st.HeldOutbound(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h.Total() != 0 {
		t.Fatalf("HeldOutbound on a new database = %+v", h)
	}
}

// Review round 1 on #72: a production data folder copied onto a laptop and
// served on loopback is a restore, and must not send.
func TestReconcileRealToLoopbackPauses(t *testing.T) {
	for _, local := range []string{"http://127.0.0.1:3003", "http://localhost:3003", "http://127.0.0.1:51234"} {
		st := openInstanceStore(t)
		ctx := context.Background()
		t1 := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
		if _, _, err := st.ReconcileOrigin(ctx, "https://book.example.com", t1); err != nil {
			t.Fatal(err)
		}
		inst, newly, err := st.ReconcileOrigin(ctx, local, t1.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if !newly || !inst.OutboundPaused {
			t.Fatalf("%s after a real origin did not pause: %+v", local, inst)
		}
		if inst.LastOrigin != "https://book.example.com" {
			t.Fatalf("LastOrigin = %q, want the real origin kept until resume", inst.LastOrigin)
		}
		if !strings.Contains(inst.OutboundPausedReason, local) {
			t.Fatalf("pause reason %q does not name %s", inst.OutboundPausedReason, local)
		}
		// Coming back to the real origin keeps it paused until the owner resumes.
		if inst, _, _ = st.ReconcileOrigin(ctx, "https://book.example.com", t1.Add(2*time.Hour)); !inst.OutboundPaused {
			t.Fatal("returning to the real origin cleared the pause")
		}
	}
}
