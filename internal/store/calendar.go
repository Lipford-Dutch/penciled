package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// Interval is a half-open busy span [Start, End) in UTC.
type Interval struct {
	Start, End time.Time
}

// SourceState is the last sync of one calendar source. LastOK is zero until
// a sync has worked; LastError is "" while the source is healthy. Origin is
// what the source was read from when that state was recorded (see
// ResetSource). CoveredUntil is the end of the window last read from the source.
type SourceState struct {
	Source       string
	Origin       string
	LastOK       time.Time
	LastTry      time.Time
	LastError    string
	CoveredUntil time.Time
}

// ReplaceBusy swaps the cached busy time of source for ivs and records a
// successful sync at at covering up to coveredUntil, in one transaction.
// If origin is non-empty it is stored as the source's origin.
func (s *Store) ReplaceBusy(ctx context.Context, source string, ivs []Interval, at, coveredUntil time.Time, origin ...string) error {
	orig := ""
	if len(origin) > 0 {
		orig = origin[0]
	}
	cov := ""
	if !coveredUntil.IsZero() {
		cov = formatTime(coveredUntil)
	}
	return s.WithTx(ctx, func(tx *Tx) error {
		if _, err := tx.q.ExecContext(ctx, `DELETE FROM busy_intervals WHERE source = ?`, source); err != nil {
			return err
		}
		for _, iv := range ivs {
			if _, err := tx.q.ExecContext(ctx, `INSERT INTO busy_intervals (source, start_utc, end_utc)
				VALUES (?, ?, ?)`, source, formatTime(iv.Start), formatTime(iv.End)); err != nil {
				return err
			}
		}
		if orig != "" {
			_, err := tx.q.ExecContext(ctx, `INSERT INTO calendar_sources (source, origin, last_ok_at, last_try_at, last_error, covered_until)
				VALUES (?, ?, ?, ?, '', ?) ON CONFLICT (source) DO UPDATE SET
				origin = excluded.origin, last_ok_at = excluded.last_ok_at, last_try_at = excluded.last_try_at,
				last_error = '', covered_until = excluded.covered_until`,
				source, orig, formatTime(at), formatTime(at), cov)
			return err
		}
		_, err := tx.q.ExecContext(ctx, `INSERT INTO calendar_sources (source, last_ok_at, last_try_at, last_error, covered_until)
			VALUES (?, ?, ?, '', ?) ON CONFLICT (source) DO UPDATE SET
			last_ok_at = excluded.last_ok_at, last_try_at = excluded.last_try_at,
			last_error = '', covered_until = excluded.covered_until`,
			source, formatTime(at), formatTime(at), cov)
		return err
	})
}

// ResetSource forgets everything read from source and records origin as
// what it is read from now: its cached busy time is deleted and it has
// never synced. The Syncer calls it when a source's origin has changed (a
// feed removed and re-added under the same name, or its URL edited), so
// busy time read from somewhere else is never taken for the new source's.
func (s *Store) ResetSource(ctx context.Context, source, origin string, at time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		if _, err := tx.q.ExecContext(ctx, `DELETE FROM busy_intervals WHERE source = ?`, source); err != nil {
			return err
		}
		_, err := tx.q.ExecContext(ctx, `INSERT INTO calendar_sources (source, origin, last_ok_at, last_try_at, last_error, covered_until)
			VALUES (?, ?, NULL, ?, '', '') ON CONFLICT (source) DO UPDATE SET
			origin = excluded.origin, last_ok_at = NULL, last_try_at = excluded.last_try_at, last_error = '', covered_until = ''`,
			source, origin, formatTime(at))
		return err
	})
}

// RecordSyncError notes a failed sync of source. Its cached busy time is kept.
func (s *Store) RecordSyncError(ctx context.Context, source string, at time.Time, msg string) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.q.ExecContext(ctx, `INSERT INTO calendar_sources (source, last_try_at, last_error)
			VALUES (?, ?, ?) ON CONFLICT (source) DO UPDATE SET
			last_try_at = excluded.last_try_at, last_error = excluded.last_error`,
			source, formatTime(at), msg)
		return err
	})
}

// SourceStates returns the recorded state of every source that has been tried.
func (s *Store) SourceStates(ctx context.Context) (map[string]SourceState, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source, origin, last_ok_at, last_try_at, last_error, covered_until FROM calendar_sources`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]SourceState{}
	for rows.Next() {
		var st SourceState
		var ok sql.NullString
		var try, cov string
		if err := rows.Scan(&st.Source, &st.Origin, &ok, &try, &st.LastError, &cov); err != nil {
			return nil, err
		}
		if st.LastTry, err = parseTime(try); err != nil {
			return nil, err
		}
		if ok.Valid {
			if st.LastOK, err = parseTime(ok.String); err != nil {
				return nil, err
			}
		}
		if cov != "" {
			if st.CoveredUntil, err = parseTime(cov); err != nil {
				return nil, err
			}
		}
		out[st.Source] = st
	}
	return out, rows.Err()
}

// BusyOverlapping returns the cached busy time of the named sources that
// overlaps [from, to), ordered by start.
func (s *Store) BusyOverlapping(ctx context.Context, sources []string, from, to time.Time) ([]Interval, error) {
	out := []Interval{}
	if len(sources) == 0 {
		return out, nil
	}
	args := []any{formatTime(to), formatTime(from)}
	for _, src := range sources {
		args = append(args, src)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT start_utc, end_utc FROM busy_intervals
		WHERE start_utc < ? AND end_utc > ? AND source IN (?`+strings.Repeat(", ?", len(sources)-1)+`)
		ORDER BY start_utc`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		var iv Interval
		if iv.Start, err = parseTime(a); err != nil {
			return nil, err
		}
		if iv.End, err = parseTime(b); err != nil {
			return nil, err
		}
		out = append(out, iv)
	}
	return out, rows.Err()
}
