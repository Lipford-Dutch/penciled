package store

import "context"

// UpdateDetails writes the customer's details of b: name, email, phone,
// address (with its zone) and intake answers, with updated_at and
// changed_by. A booking with no postal code has its address removed.
func (tx *Tx) UpdateDetails(ctx context.Context, b Booking) error {
	res, err := tx.q.ExecContext(ctx, `UPDATE bookings SET name = ?, email = ?, phone = ?,
		updated_at = ?, changed_by = ? WHERE id = ?`,
		b.Name, b.Email, b.Phone, formatTime(b.UpdatedAt), b.ChangedBy, b.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoBooking
	}
	if _, err := tx.q.ExecContext(ctx, `DELETE FROM booking_addresses WHERE booking_id = ?`, b.ID); err != nil {
		return err
	}
	if b.HasAddress() {
		if _, err := tx.q.ExecContext(ctx, `INSERT INTO booking_addresses (booking_id, street, city, postal_code, zone)
			VALUES (?, ?, ?, ?, ?)`, b.ID, b.Street, b.City, b.PostalCode, b.Zone); err != nil {
			return err
		}
	}
	if _, err := tx.q.ExecContext(ctx, `DELETE FROM booking_answers WHERE booking_id = ?`, b.ID); err != nil {
		return err
	}
	for i, a := range b.Answers {
		if _, err := tx.q.ExecContext(ctx, `INSERT INTO booking_answers (booking_id, position, question_id, label, kind, answer)
			VALUES (?, ?, ?, ?, ?, ?)`, b.ID, i, a.QuestionID, a.Label, a.Kind, a.Value); err != nil {
			return err
		}
	}
	return nil
}
