package store

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ErrNoAPIToken is returned when no API token matches.
var ErrNoAPIToken = errors.New("no such API token")

// APIToken is one row of api_tokens. The token itself is never stored, only
// its SHA-256 hash; Hint is a short, non-secret part shown to tell tokens
// apart. Times are UTC; a zero LastUsed or Revoked means never.
type APIToken struct {
	ID        int64
	Name      string
	Hash      string
	Hint      string
	Scopes    []string
	CreatedAt time.Time
	LastUsed  time.Time
	Revoked   time.Time
}

// Active reports whether the token has not been revoked.
func (t APIToken) Active() bool { return t.Revoked.IsZero() }

// CreateAPIToken stores a new token and returns it with its id.
func (s *Store) CreateAPIToken(ctx context.Context, t APIToken) (APIToken, error) {
	err := s.WithTx(ctx, func(tx *Tx) error {
		res, err := tx.q.ExecContext(ctx, `INSERT INTO api_tokens (name, token_hash, hint, scopes, created_at)
			VALUES (?, ?, ?, ?, ?)`, t.Name, t.Hash, t.Hint, strings.Join(t.Scopes, " "), formatTime(t.CreatedAt))
		if err != nil {
			return err
		}
		t.ID, err = res.LastInsertId()
		return err
	})
	return t, err
}

// APITokenByHash looks up a token, revoked or not, by its hash.
func (s *Store) APITokenByHash(ctx context.Context, hash string) (APIToken, error) {
	list, err := s.queryAPITokens(ctx, `WHERE token_hash = ?`, hash)
	if err != nil {
		return APIToken{}, err
	}
	if len(list) == 0 {
		return APIToken{}, ErrNoAPIToken
	}
	return list[0], nil
}

// APITokens lists every token, revoked ones included, by id.
func (s *Store) APITokens(ctx context.Context) ([]APIToken, error) {
	return s.queryAPITokens(ctx, `ORDER BY id`)
}

// TouchAPIToken records that a token was used at now.
func (s *Store) TouchAPIToken(ctx context.Context, id int64, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, formatTime(now), id)
		return err
	})
}

// RevokeAPIToken revokes a token by id. Revoking a revoked token keeps its
// first revocation time. It returns ErrNoAPIToken when there is no such id.
func (s *Store) RevokeAPIToken(ctx context.Context, id int64, now time.Time) (APIToken, error) {
	err := s.WithTx(ctx, func(tx *Tx) error {
		res, err := tx.q.ExecContext(ctx, `UPDATE api_tokens SET revoked_at = ?
			WHERE id = ? AND revoked_at = ''`, formatTime(now), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
		var exists int
		err = tx.q.QueryRowContext(ctx, `SELECT count(*) FROM api_tokens WHERE id = ?`, id).Scan(&exists)
		if err == nil && exists == 0 {
			return ErrNoAPIToken
		}
		return err
	})
	if err != nil {
		return APIToken{}, err
	}
	list, err := s.queryAPITokens(ctx, `WHERE id = ?`, id)
	if err != nil {
		return APIToken{}, err
	}
	if len(list) == 0 {
		return APIToken{}, ErrNoAPIToken
	}
	return list[0], nil
}

func (s *Store) queryAPITokens(ctx context.Context, where string, args ...any) ([]APIToken, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, token_hash, hint, scopes, created_at, last_used_at, revoked_at
		FROM api_tokens `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		var t APIToken
		var scopes, created, lastUsed, revoked string
		if err := rows.Scan(&t.ID, &t.Name, &t.Hash, &t.Hint, &scopes, &created, &lastUsed, &revoked); err != nil {
			return nil, err
		}
		t.Scopes = strings.Fields(scopes)
		if t.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		if t.LastUsed, err = optionalTime(lastUsed); err != nil {
			return nil, err
		}
		if t.Revoked, err = optionalTime(revoked); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func optionalTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return parseTime(s)
}
