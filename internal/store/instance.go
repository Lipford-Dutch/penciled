package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// InstanceState holds the database's stable identity, last-acknowledged
// base_url origin, and outbound delivery pause state.
type InstanceState struct {
	InstanceID           string
	LastOrigin           string
	OutboundPaused       bool
	OutboundPausedReason string
	OutboundPausedAt     time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// NormalizeOrigin canonicalizes an http(s) origin for comparison: lowercase
// scheme and host, strip default port (:80 for http, :443 for https), and drop
// any trailing slash. Returns "" for empty input.
func NormalizeOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return strings.TrimRight(strings.ToLower(raw), "/")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		// IPv6 literal.
		host = "[" + host + "]"
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}

// newUUIDv4 generates a random RFC 4122 version 4 UUID string using crypto/rand.
func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant RFC 4122
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// ensureInstance makes sure the singleton instance_state row exists with a
// stable UUID. Safe to call concurrently.
func (s *Store) ensureInstance(ctx context.Context) error {
	now := time.Now().UTC()
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := ensureInstanceTx(ctx, tx, now)
		return err
	})
}

func ensureInstanceTx(ctx context.Context, tx *Tx, now time.Time) (InstanceState, error) {
	st, err := scanInstanceState(ctx, tx.q)
	if err == nil {
		return st, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return InstanceState{}, err
	}
	id, err := newUUIDv4()
	if err != nil {
		return InstanceState{}, fmt.Errorf("generate instance_id: %w", err)
	}
	ts := formatTime(now)
	_, err = tx.q.ExecContext(ctx, `INSERT INTO instance_state
		(id, instance_id, last_origin, outbound_paused, outbound_paused_reason, outbound_paused_at, created_at, updated_at)
		VALUES (1, ?, '', 0, '', '', ?, ?)`,
		id, ts, ts)
	if err != nil {
		return InstanceState{}, err
	}
	return InstanceState{
		InstanceID: id,
		CreatedAt:  now.UTC(),
		UpdatedAt:  now.UTC(),
	}, nil
}

func scanInstanceState(ctx context.Context, q querier) (InstanceState, error) {
	var st InstanceState
	var paused int
	var pausedAt, createdAt, updatedAt string
	err := q.QueryRowContext(ctx, `SELECT instance_id, last_origin, outbound_paused, outbound_paused_reason, outbound_paused_at, created_at, updated_at
		FROM instance_state WHERE id = 1`).
		Scan(&st.InstanceID, &st.LastOrigin, &paused, &st.OutboundPausedReason, &pausedAt, &createdAt, &updatedAt)
	if err != nil {
		return InstanceState{}, err
	}
	st.OutboundPaused = paused != 0
	if pausedAt != "" {
		if st.OutboundPausedAt, err = parseTime(pausedAt); err != nil {
			return InstanceState{}, fmt.Errorf("instance_state.outbound_paused_at: %w", err)
		}
	}
	if st.CreatedAt, err = parseTime(createdAt); err != nil {
		return InstanceState{}, fmt.Errorf("instance_state.created_at: %w", err)
	}
	if st.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return InstanceState{}, fmt.Errorf("instance_state.updated_at: %w", err)
	}
	return st, nil
}

// InstanceState returns the persisted instance identity and outbound pause state.
func (s *Store) InstanceState(ctx context.Context) (InstanceState, error) {
	st, err := scanInstanceState(ctx, s.db)
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.ensureInstance(ctx); err != nil {
			return InstanceState{}, err
		}
		return scanInstanceState(ctx, s.db)
	}
	return st, err
}

// IsOutboundPaused reports whether outbound side effects (Google Calendar
// writes, SMTP mail, and future webhooks) are currently paused.
func (s *Store) IsOutboundPaused(ctx context.Context) (bool, error) {
	var paused int
	err := s.db.QueryRowContext(ctx, `SELECT outbound_paused FROM instance_state WHERE id = 1`).Scan(&paused)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return paused != 0, nil
}

// ReconcileOrigin compares currentOrigin against the persisted last_origin.
//   - If last_origin is empty and currentOrigin is non-empty, last_origin is
//     recorded and outbound remains unpaused (first run or migration).
//   - If last_origin is non-empty, currentOrigin is non-empty, and they differ,
//     outbound delivery is automatically paused (preserving last_origin until
//     ResumeOutbound is called). newlyPaused is true when this call transitioned
//     outbound from active to paused.
//   - If they match, state is unchanged.
func (s *Store) ReconcileOrigin(ctx context.Context, currentOrigin string, now time.Time) (state InstanceState, newlyPaused bool, err error) {
	norm := NormalizeOrigin(currentOrigin)
	if now.IsZero() {
		now = time.Now().UTC()
	}
	err = s.WithTx(ctx, func(tx *Tx) error {
		st, err := ensureInstanceTx(ctx, tx, now)
		if err != nil {
			return err
		}
		if norm == "" {
			state = st
			return nil
		}
		persisted := NormalizeOrigin(st.LastOrigin)
		if persisted == "" {
			_, err := tx.q.ExecContext(ctx, `UPDATE instance_state SET last_origin = ?, updated_at = ? WHERE id = 1`,
				norm, formatTime(now))
			if err != nil {
				return err
			}
			st.LastOrigin = norm
			st.UpdatedAt = now.UTC()
			state = st
			return nil
		}
		if persisted == norm {
			state = st
			return nil
		}
		// Origin changed: auto-pause outbound if not already paused.
		if !st.OutboundPaused {
			reason := fmt.Sprintf("base_url origin changed from %s to %s", persisted, norm)
			ts := formatTime(now)
			_, err := tx.q.ExecContext(ctx, `UPDATE instance_state
				SET outbound_paused = 1, outbound_paused_reason = ?, outbound_paused_at = ?, updated_at = ?
				WHERE id = 1`,
				reason, ts, ts)
			if err != nil {
				return err
			}
			st.OutboundPaused = true
			st.OutboundPausedReason = reason
			st.OutboundPausedAt = now.UTC()
			st.UpdatedAt = now.UTC()
			newlyPaused = true
		}
		state = st
		return nil
	})
	return state, newlyPaused, err
}

// PauseOutbound marks outbound delivery paused with reason at now.
func (s *Store) PauseOutbound(ctx context.Context, reason string, now time.Time) (InstanceState, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "paused by operator"
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var state InstanceState
	err := s.WithTx(ctx, func(tx *Tx) error {
		st, err := ensureInstanceTx(ctx, tx, now)
		if err != nil {
			return err
		}
		ts := formatTime(now)
		_, err = tx.q.ExecContext(ctx, `UPDATE instance_state
			SET outbound_paused = 1, outbound_paused_reason = ?, outbound_paused_at = ?, updated_at = ?
			WHERE id = 1`,
			reason, ts, ts)
		if err != nil {
			return err
		}
		st.OutboundPaused = true
		st.OutboundPausedReason = reason
		st.OutboundPausedAt = now.UTC()
		st.UpdatedAt = now.UTC()
		state = st
		return nil
	})
	return state, err
}

// ResumeOutbound clears the outbound pause flag and updates last_origin to
// currentOrigin (when non-empty) so subsequent restarts on this origin stay
// unpaused.
func (s *Store) ResumeOutbound(ctx context.Context, currentOrigin string, now time.Time) (InstanceState, error) {
	norm := NormalizeOrigin(currentOrigin)
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var state InstanceState
	err := s.WithTx(ctx, func(tx *Tx) error {
		st, err := ensureInstanceTx(ctx, tx, now)
		if err != nil {
			return err
		}
		lastOrigin := st.LastOrigin
		if norm != "" {
			lastOrigin = norm
		}
		ts := formatTime(now)
		_, err = tx.q.ExecContext(ctx, `UPDATE instance_state
			SET last_origin = ?, outbound_paused = 0, outbound_paused_reason = '', outbound_paused_at = '', updated_at = ?
			WHERE id = 1`,
			lastOrigin, ts)
		if err != nil {
			return err
		}
		st.LastOrigin = lastOrigin
		st.OutboundPaused = false
		st.OutboundPausedReason = ""
		st.OutboundPausedAt = time.Time{}
		st.UpdatedAt = now.UTC()
		state = st
		return nil
	})
	return state, err
}
