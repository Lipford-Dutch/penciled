package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

func TestAdminSessions(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	exp := now.Add(30 * 24 * time.Hour)

	if err := st.CreateAdminSession(ctx, "hash-a", now, exp); err != nil {
		t.Fatalf("CreateAdminSession: %v", err)
	}
	if err := st.CreateAdminSession(ctx, "hash-b", now, now.Add(-time.Hour)); err != nil {
		t.Fatalf("CreateAdminSession b: %v", err)
	}

	got, err := st.AdminSession(ctx, "hash-a")
	if err != nil {
		t.Fatalf("AdminSession: %v", err)
	}
	if got.TokenHash != "hash-a" || !got.CreatedAt.Equal(now) || !got.ExpiresAt.Equal(exp) {
		t.Fatalf("unexpected session: %+v", got)
	}

	later := now.Add(24 * time.Hour)
	newExp := later.Add(30 * 24 * time.Hour)
	if err := st.TouchAdminSession(ctx, "hash-a", later, newExp); err != nil {
		t.Fatalf("TouchAdminSession: %v", err)
	}
	got, _ = st.AdminSession(ctx, "hash-a")
	if !got.LastSeen.Equal(later) || !got.ExpiresAt.Equal(newExp) {
		t.Fatalf("after touch: %+v", got)
	}

	if err := st.DeleteExpiredAdminSessions(ctx, now); err != nil {
		t.Fatalf("DeleteExpiredAdminSessions: %v", err)
	}
	if _, err := st.AdminSession(ctx, "hash-b"); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("expected hash-b expired, got %v", err)
	}
	if _, err := st.AdminSession(ctx, "hash-a"); err != nil {
		t.Fatalf("hash-a should still exist: %v", err)
	}

	if err := st.DeleteAllAdminSessions(ctx); err != nil {
		t.Fatalf("DeleteAllAdminSessions: %v", err)
	}
	if _, err := st.AdminSession(ctx, "hash-a"); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("expected ErrNoSession after DeleteAll, got %v", err)
	}
}
