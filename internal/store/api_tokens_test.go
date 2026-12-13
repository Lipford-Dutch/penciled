package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestAPITokens(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

	tok, err := s.CreateAPIToken(ctx, APIToken{Name: "agent", Hash: "h1", Hint: "pen_v1_abcd", Scopes: []string{"read", "book"}, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if tok.ID == 0 {
		t.Fatal("no id")
	}
	if _, err := s.CreateAPIToken(ctx, APIToken{Name: "dup", Hash: "h1", Hint: "x", Scopes: []string{"read"}, CreatedAt: now}); err == nil {
		t.Fatal("duplicate hash accepted")
	}

	got, err := s.APITokenByHash(ctx, "h1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "agent" || !reflect.DeepEqual(got.Scopes, []string{"read", "book"}) || !got.Active() || !got.LastUsed.IsZero() {
		t.Fatalf("got %+v", got)
	}
	if _, err := s.APITokenByHash(ctx, "nope"); !errors.Is(err, ErrNoAPIToken) {
		t.Fatalf("missing hash: %v", err)
	}

	if err := s.TouchAPIToken(ctx, tok.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	r, err := s.RevokeAPIToken(ctx, tok.ID, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if r.Active() || !r.LastUsed.Equal(now.Add(time.Minute)) {
		t.Fatalf("after revoke: %+v", r)
	}
	// Revoking again keeps the first time.
	r2, err := s.RevokeAPIToken(ctx, tok.ID, now.Add(2*time.Hour))
	if err != nil || !r2.Revoked.Equal(now.Add(time.Hour)) {
		t.Fatalf("second revoke: %+v %v", r2, err)
	}
	if _, err := s.RevokeAPIToken(ctx, 999, now); !errors.Is(err, ErrNoAPIToken) {
		t.Fatalf("revoke missing: %v", err)
	}
	list, err := s.APITokens(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
}
