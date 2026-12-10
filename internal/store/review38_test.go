package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenSpecialPathCharsAndSynchronousFull(t *testing.T) {
	ctx := context.Background()
	special := filepath.Join(t.TempDir(), "data#1 %20 dir")
	if err := os.MkdirAll(special, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, special)
	if err != nil {
		t.Fatalf("Open(%q): %v", special, err)
	}
	defer s.Close()

	// Verify the database file was actually created inside the special directory
	// (not truncated at '#' into a sibling file named "data").
	if _, err := os.Stat(filepath.Join(special, FileName)); err != nil {
		t.Fatalf("expected db file inside %q: %v", special, err)
	}

	// Verify PRAGMA synchronous is FULL (2).
	var syncMode int
	if err := s.db.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&syncMode); err != nil {
		t.Fatal(err)
	}
	if syncMode != 2 {
		t.Fatalf("PRAGMA synchronous = %d, want 2 (FULL)", syncMode)
	}

	// Verify basic insert/read works.
	if err := s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.Insert(ctx, sample("c-hash", "r-hash"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, ListFilter{})
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %v, %v; want 1 booking", list, err)
	}
}
