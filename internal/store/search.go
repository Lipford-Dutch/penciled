package store

import (
	"context"
	"strings"
	"unicode"
)

// phoneDigitsSQL is a column's phone number with the usual punctuation
// removed, so "(555) 123-4567" and "555.123.4567" compare as digits.
func phoneDigitsSQL(col string) string {
	expr := col
	for _, c := range []string{" ", "-", "(", ")", ".", "+", "/"} {
		expr = "REPLACE(" + expr + ", '" + c + "', '')"
	}
	return expr
}

// Digits returns only the digits of s.
func Digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// likePattern is s as a LIKE pattern that matches it anywhere, with the
// wildcards in s escaped (ESCAPE '\').
func likePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// phoneQuery reports the digits to match phone numbers against when q looks
// like (part of) a phone number: no letters and at least three digits.
func phoneQuery(q string) (string, bool) {
	if strings.IndexFunc(q, unicode.IsLetter) >= 0 {
		return "", false
	}
	d := Digits(q)
	return d, len(d) >= 3
}

// Search returns every booking, past, upcoming and cancelled, whose
// customer name, email, street, city, postal code, customer note or
// private note contains q (ASCII case ignored), or whose phone digits
// contain the digits of q. Newest first. An empty q matches nothing.
func (s *Store) Search(ctx context.Context, q string) ([]Booking, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []Booking{}, nil
	}
	pat := likePattern(q)
	var conds []string
	var args []any
	for _, col := range []string{"name", "email", "street", "city", "postal_code", "bookings.note"} {
		conds = append(conds, "coalesce("+col+", '') LIKE ? ESCAPE '\\'")
		args = append(args, pat)
	}
	conds = append(conds, `EXISTS (SELECT 1 FROM booking_private_notes p
		WHERE p.booking_id = bookings.id AND p.note LIKE ? ESCAPE '\')`)
	args = append(args, pat)
	if d, ok := phoneQuery(q); ok {
		conds = append(conds, phoneDigitsSQL("phone")+" LIKE ?")
		args = append(args, "%"+d+"%")
	}
	query := "SELECT " + bookingCols + bookingFrom +
		" WHERE " + strings.Join(conds, " OR ") + " ORDER BY start_utc DESC, id DESC"
	return queryBookings(ctx, s.db, query, args...)
}

// ByCustomer returns every booking with this email (case ignored), or,
// when email is empty, with a phone number of the same digits. Newest
// first. Both empty matches nothing.
func (s *Store) ByCustomer(ctx context.Context, email, phone string) ([]Booking, error) {
	email = strings.TrimSpace(email)
	if email != "" {
		return queryBookings(ctx, s.db, "SELECT "+bookingCols+bookingFrom+
			` WHERE LOWER(email) = LOWER(?) ORDER BY start_utc DESC, id DESC`, email)
	}
	d := Digits(phone)
	if d == "" {
		return []Booking{}, nil
	}
	return queryBookings(ctx, s.db, "SELECT "+bookingCols+bookingFrom+
		` WHERE `+phoneDigitsSQL("phone")+` = ? ORDER BY start_utc DESC, id DESC`, d)
}
