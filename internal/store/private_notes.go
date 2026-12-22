package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// PrivateNote returns the owner's private note on a booking, or "".
// It is never part of Booking, so it only goes where a caller puts it.
func (s *Store) PrivateNote(ctx context.Context, bookingID int64) (string, error) {
	var note string
	err := s.db.QueryRowContext(ctx, `SELECT note FROM booking_private_notes WHERE booking_id = ?`, bookingID).Scan(&note)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return note, err
}

// PrivateNotes returns the private notes of the given bookings, by id.
// Bookings without a note are absent from the map.
func (s *Store) PrivateNotes(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string)
	for lo := 0; lo < len(ids); lo += answerChunk {
		hi := min(lo+answerChunk, len(ids))
		marks, args := inList(ids[lo:hi])
		rows, err := s.db.QueryContext(ctx, `SELECT booking_id, note FROM booking_private_notes
			WHERE booking_id IN (`+marks+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var note string
			if err := rows.Scan(&id, &note); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = note
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SetPrivateNote stores the owner's private note on a booking; an empty
// note removes it. ErrNoBooking when no booking has that id.
func (s *Store) SetPrivateNote(ctx context.Context, bookingID int64, note string, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		if _, err := byID(ctx, tx.q, bookingID); err != nil {
			return err
		}
		if note == "" {
			_, err := tx.q.ExecContext(ctx, `DELETE FROM booking_private_notes WHERE booking_id = ?`, bookingID)
			return err
		}
		_, err := tx.q.ExecContext(ctx, `INSERT INTO booking_private_notes (booking_id, note, updated_at)
			VALUES (?, ?, ?) ON CONFLICT (booking_id) DO UPDATE SET note = excluded.note, updated_at = excluded.updated_at`,
			bookingID, note, formatTime(now))
		return err
	})
}

// inList is "?,?,..." for ids and the ids as query arguments.
func inList(ids []int64) (string, []any) {
	marks := make([]byte, 0, 2*len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		if i > 0 {
			marks = append(marks, ',')
		}
		marks = append(marks, '?')
		args[i] = id
	}
	return string(marks), args
}
