package store

import (
	"database/sql"
	"testing"
)

// TestSQLiteDriver proves the pure-Go driver opens an in-memory database, so
// the binary builds and runs with CGO_ENABLED=0.
func TestSQLiteDriver(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got int
	if err := db.QueryRow("SELECT 1 + 1").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != 2 {
		t.Fatalf("SELECT 1 + 1 = %d, want 2", got)
	}
}
