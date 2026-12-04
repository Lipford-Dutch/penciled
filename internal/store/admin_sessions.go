package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrNoSession is returned when no admin session matches a token hash.
var ErrNoSession = errors.New("no such admin session")

// AdminSession is one row of admin_sessions. Times are UTC.
type AdminSession struct {
	TokenHash string
	CreatedAt time.Time
	LastSeen  time.Time
	ExpiresAt time.Time
}

// CreateAdminSession stores a new session row identified by its token hash.
func (s *Store) CreateAdminSession(ctx context.Context, tokenHash string, now, expires time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `INSERT INTO admin_sessions (token_hash, created_at, last_seen_at, expires_at)
			VALUES (?, ?, ?, ?)`, tokenHash, formatTime(now), formatTime(now), formatTime(expires))
		return err
	})
}

// AdminSession looks up a session by token hash, or returns ErrNoSession.
func (s *Store) AdminSession(ctx context.Context, tokenHash string) (AdminSession, error) {
	var sess AdminSession
	var created, lastSeen, expires string
	err := s.db.QueryRowContext(ctx, `SELECT token_hash, created_at, last_seen_at, expires_at
		FROM admin_sessions WHERE token_hash = ?`, tokenHash).
		Scan(&sess.TokenHash, &created, &lastSeen, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return AdminSession{}, ErrNoSession
	}
	if err != nil {
		return AdminSession{}, err
	}
	if sess.CreatedAt, err = parseTime(created); err != nil {
		return AdminSession{}, err
	}
	if sess.LastSeen, err = parseTime(lastSeen); err != nil {
		return AdminSession{}, err
	}
	if sess.ExpiresAt, err = parseTime(expires); err != nil {
		return AdminSession{}, err
	}
	return sess, nil
}

// TouchAdminSession updates last_seen_at and expires_at for an active session.
func (s *Store) TouchAdminSession(ctx context.Context, tokenHash string, lastSeen, expires time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE admin_sessions SET last_seen_at = ?, expires_at = ?
			WHERE token_hash = ?`, formatTime(lastSeen), formatTime(expires), tokenHash)
		return err
	})
}

// DeleteAdminSession removes one session by token hash.
func (s *Store) DeleteAdminSession(ctx context.Context, tokenHash string) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, tokenHash)
		return err
	})
}

// DeleteAllAdminSessions removes every admin session (used on password change).
func (s *Store) DeleteAllAdminSessions(ctx context.Context) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `DELETE FROM admin_sessions`)
		return err
	})
}

// DeleteExpiredAdminSessions removes sessions whose expires_at is at or before now.
func (s *Store) DeleteExpiredAdminSessions(ctx context.Context, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expires_at <= ?`, formatTime(now))
		return err
	})
}
