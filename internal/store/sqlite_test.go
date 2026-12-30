package store

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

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

func TestFileURL(t *testing.T) {
	q := url.Values{"_txlock": {"immediate"}}
	for path, want := range map[string]string{
		"/home/ana/penciled/penciled.db": "file:///home/ana/penciled/penciled.db",
		"/Users/ana/a b#c?d%20/x.db":     "file:///Users/ana/a%20b%23c%3Fd%2520/x.db",
		"C:/Users/ana/x.db":              "file:///C:/Users/ana/x.db",
		"//server/share/x.db":            "file:////server/share/x.db",
	} {
		if got := fileURL(path, q); got != want+"?_txlock=immediate" {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}

// Opens a real database, migrations included, wherever the data folder is. On
// Windows its path starts with a drive letter.
func TestOpenWhereverTheFolderIs(t *testing.T) {
	folders := map[string]string{
		"plain":   t.TempDir(),
		"awkward": filepath.Join(t.TempDir(), "a b#c%20d%"),
	}
	if runtime.GOOS == "windows" {
		if filepath.VolumeName(folders["plain"]) == "" {
			t.Fatalf("%s has no drive letter", folders["plain"])
		}
		// The same disk as another computer would name it.
		share := t.TempDir()
		folders["share"] = `\\localhost\` + strings.Replace(share, ":", "$", 1)
	} else {
		folders["question mark"] = filepath.Join(t.TempDir(), "a?b=c")
	}
	for name, folder := range folders {
		t.Run(name, func(t *testing.T) {
			if err := os.MkdirAll(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			opensIn(t, folder, folder)
		})
	}
	t.Run("relative", func(t *testing.T) {
		folder := t.TempDir()
		t.Chdir(folder)
		opensIn(t, ".", folder)
	})
}

// opensIn opens the database in folder twice, and checks that what the first
// wrote is there for the second and in the file it should be in.
func opensIn(t *testing.T, folder, want string) {
	t.Helper()
	for i := range 2 {
		s, err := Open(context.Background(), folder)
		if err != nil {
			t.Fatal(err)
		}
		var applied int
		err = s.db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&applied)
		if i == 0 && err == nil {
			_, err = s.db.Exec("CREATE TABLE kept (n)")
		} else if err == nil {
			_, err = s.db.Exec("INSERT INTO kept VALUES (1)")
		}
		if closed := s.db.Close(); err == nil {
			err = closed
		}
		if err != nil || applied == 0 {
			t.Fatalf("open %d: %d migrations, %v", i+1, applied, err)
		}
	}
	info, err := os.Stat(filepath.Join(want, FileName))
	if err != nil || info.Size() == 0 {
		t.Fatalf("the database is not in %s: %v", want, err)
	}
}
