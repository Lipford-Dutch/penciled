package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"
)

// FileName is the database file inside the data folder.
const FileName = "penciled.db"

// busyTimeoutMS is how long a connection waits for another writer before
// SQLite reports SQLITE_BUSY.
const busyTimeoutMS = 10000

// Store is an open penciled database.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) <dataDir>/penciled.db and applies any
// migrations not yet recorded. The data folder itself must exist.
func Open(ctx context.Context, dataDir string) (*Store, error) {
	info, err := os.Stat(dataDir)
	if err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("data folder %s is not a directory", dataDir)
	}
	return openPath(ctx, filepath.Join(dataDir, FileName))
}

// fileURL is the address SQLite opens an absolute path by. Only one with a
// drive letter does not start with a slash; without one, "C:" would be read as
// the name of a host.
func fileURL(path string, q url.Values) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}
	return u.String()
}

func openPath(ctx context.Context, path string) (*Store, error) {
	// The database holds visitors' details and booking tokens: create it
	// readable by the owner only. SQLite gives the WAL files the same mode.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMS))
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "synchronous(FULL)")
	// Every transaction takes the write lock up front (BEGIN IMMEDIATE), so a
	// read-then-write never fails half way with a lock upgrade error.
	q.Set("_txlock", "immediate")
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", fileURL(filepath.ToSlash(absPath), q))
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	if err := s.ensureInstance(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("init instance state %s: %w", path, err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// WithTx runs fn inside one write transaction (BEGIN IMMEDIATE) and commits
// when fn returns nil. If SQLite reports the database busy, the whole
// transaction is retried, so fn must not have effects outside the database.
func (s *Store) WithTx(ctx context.Context, fn func(*Tx) error) error {
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		err = s.tryTx(ctx, fn)
		if !isBusy(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 20 * time.Millisecond):
		}
	}
	return err
}

// exec runs one write statement under WithTx, for its busy retry.
func (s *Store) exec(ctx context.Context, query string, args ...any) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, query, args...)
		return err
	})
}

func (s *Store) tryTx(ctx context.Context, fn func(*Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&Tx{q: tx}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// isBusy reports whether err is SQLITE_BUSY or SQLITE_LOCKED (any extended code).
func isBusy(err error) bool {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	primary := se.Code() & 0xff
	return primary == 5 || primary == 6
}
