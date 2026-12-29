package store

import "testing"

func TestSQLiteDriver(t *testing.T) {
	s := openTemp(t, t.TempDir())
	var journal string
	var foreignKeys int
	if err := s.db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if journal != "wal" || foreignKeys != 1 {
		t.Fatalf("journal_mode=%q foreign_keys=%d, want wal and 1", journal, foreignKeys)
	}
}
