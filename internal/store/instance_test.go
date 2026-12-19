package store_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

var uuidV4Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestNormalizeOrigin(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"  ", ""},
		{"https://Book.Example.COM", "https://book.example.com"},
		{"https://book.example.com:443", "https://book.example.com"},
		{"http://book.example.com:80", "http://book.example.com"},
		{"https://book.example.com:8443", "https://book.example.com:8443"},
		{"http://127.0.0.1:3003", "http://127.0.0.1:3003"},
		{"http://[::1]:3003", "http://[::1]:3003"},
	}
	for _, tc := range cases {
		if got := store.NormalizeOrigin(tc.in); got != tc.want {
			t.Errorf("NormalizeOrigin(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestInstanceIDStableAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	st1, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	inst1, err := st1.InstanceState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !uuidV4Pattern.MatchString(inst1.InstanceID) {
		t.Fatalf("instance_id %q is not a UUIDv4", inst1.InstanceID)
	}
	if inst1.OutboundPaused {
		t.Fatal("fresh instance should not be paused")
	}
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	inst2, err := st2.InstanceState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if inst2.InstanceID != inst1.InstanceID {
		t.Fatalf("instance_id changed across reopen: %q -> %q", inst1.InstanceID, inst2.InstanceID)
	}
}

func TestReconcileOriginNormalRestartAndChangedOrigin(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	t1 := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	// First start records origin and stays unpaused.
	inst, newlyPaused, err := st.ReconcileOrigin(ctx, "https://prod.example.com", t1)
	if err != nil {
		t.Fatal(err)
	}
	if newlyPaused || inst.OutboundPaused {
		t.Fatalf("first reconcile should stay unpaused: newly=%v paused=%v", newlyPaused, inst.OutboundPaused)
	}
	if inst.LastOrigin != "https://prod.example.com" {
		t.Fatalf("LastOrigin = %q, want https://prod.example.com", inst.LastOrigin)
	}

	// Normal restart on same origin (even with default port / uppercase) stays unpaused.
	inst, newlyPaused, err = st.ReconcileOrigin(ctx, "HTTPS://PROD.EXAMPLE.COM:443", t1.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if newlyPaused || inst.OutboundPaused {
		t.Fatalf("same-origin restart should stay unpaused: newly=%v paused=%v", newlyPaused, inst.OutboundPaused)
	}

	// Restored DB started on a different origin auto-pauses and preserves old last_origin.
	t2 := t1.Add(2 * time.Minute)
	inst, newlyPaused, err = st.ReconcileOrigin(ctx, "https://staging.example.com", t2)
	if err != nil {
		t.Fatal(err)
	}
	if !newlyPaused || !inst.OutboundPaused {
		t.Fatalf("changed origin should auto-pause: newly=%v paused=%v", newlyPaused, inst.OutboundPaused)
	}
	if inst.LastOrigin != "https://prod.example.com" {
		t.Fatalf("LastOrigin should remain old origin until resume, got %q", inst.LastOrigin)
	}
	if !strings.Contains(inst.OutboundPausedReason, "https://prod.example.com") ||
		!strings.Contains(inst.OutboundPausedReason, "https://staging.example.com") {
		t.Fatalf("unexpected pause reason: %q", inst.OutboundPausedReason)
	}
	if !inst.OutboundPausedAt.Equal(t2) {
		t.Fatalf("OutboundPausedAt = %v, want %v", inst.OutboundPausedAt, t2)
	}

	// Repeated reconcile while already paused keeps it paused with newlyPaused=false.
	inst, newlyPaused, err = st.ReconcileOrigin(ctx, "https://staging.example.com", t2.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if newlyPaused || !inst.OutboundPaused {
		t.Fatalf("second reconcile while paused: newly=%v paused=%v", newlyPaused, inst.OutboundPaused)
	}

	// Resume clears pause and updates last_origin to the new origin.
	t3 := t2.Add(5 * time.Minute)
	inst, err = st.ResumeOutbound(ctx, "https://staging.example.com", t3)
	if err != nil {
		t.Fatal(err)
	}
	if inst.OutboundPaused || inst.OutboundPausedReason != "" || !inst.OutboundPausedAt.IsZero() {
		t.Fatalf("resume did not clear pause fields: %+v", inst)
	}
	if inst.LastOrigin != "https://staging.example.com" {
		t.Fatalf("LastOrigin after resume = %q, want https://staging.example.com", inst.LastOrigin)
	}

	// Subsequent restart on the resumed origin stays unpaused.
	inst, newlyPaused, err = st.ReconcileOrigin(ctx, "https://staging.example.com", t3.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if newlyPaused || inst.OutboundPaused {
		t.Fatalf("restart after resume should stay unpaused: newly=%v paused=%v", newlyPaused, inst.OutboundPaused)
	}
}

func TestExplicitPauseAndPendingMailCount(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	inst, err := st.PauseOutbound(ctx, "restored from backup", now)
	if err != nil {
		t.Fatal(err)
	}
	if !inst.OutboundPaused || inst.OutboundPausedReason != "restored from backup" {
		t.Fatalf("unexpected paused state: %+v", inst)
	}
	paused, err := st.IsOutboundPaused(ctx)
	if err != nil || !paused {
		t.Fatalf("IsOutboundPaused = %v, %v; want true, nil", paused, err)
	}

	// Default reason when empty.
	inst, err = st.PauseOutbound(ctx, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if inst.OutboundPausedReason != "paused by operator" {
		t.Fatalf("default pause reason = %q", inst.OutboundPausedReason)
	}

	// PendingMailCount starts at 0 and tracks pending mail_outbox rows.
	n, err := st.PendingMailCount(ctx)
	if err != nil || n != 0 {
		t.Fatalf("PendingMailCount = %d, %v; want 0, nil", n, err)
	}
}
