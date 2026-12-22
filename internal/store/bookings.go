package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Booking statuses.
const (
	StatusConfirmed = "confirmed"
	StatusCancelled = "cancelled"
)

// Who last moved or cancelled a booking.
const (
	ChangedByAdmin   = "admin"
	ChangedByVisitor = "visitor"
	ChangedByOwner   = "owner"
)

// ErrNoBooking is returned when no booking matches an id or token.
var ErrNoBooking = errors.New("no such booking")

// Booking is one row of the bookings table. Times are UTC.
type Booking struct {
	ID              int64
	EventType       string // event-type slug
	Kind            string // "exact" or "window"
	Start           time.Time
	End             time.Time // for a window booking, the window's end
	Name            string
	Email           string
	Phone           string // required for a visit, empty for a meeting
	TimeZone        string // the visitor's IANA zone
	Note            string
	Status          string
	CancelToken     string
	RescheduleToken string
	InviteUID       string // stable random iCalendar UID for emailed invites
	RescheduleCount int    // number of times rescheduled
	ChangedBy       string // admin on manual creation, then whoever last moved or cancelled it
	CreatedAt       time.Time
	UpdatedAt       time.Time

	// The customer's address on a visit; all empty for a meeting.
	Street     string
	City       string
	PostalCode string
	Zone       string // service-area zone at booking time; "" when in none

	// Multi-crew assignment ("" in single-crew mode) and job-status tracking.
	CrewSlug     string
	OnTheWaySent time.Time
	OnTheWayNote string
	CompletedAt  time.Time

	// Answers to the event type's intake questions, in form order. Only
	// the owner's edit of the customer's details changes them.
	Answers []Answer

	// How the appointment happens; the zero value for a booking made
	// before meeting methods, or for a service with none.
	Meeting Meeting

	// Optional reason written when the appointment was cancelled.
	CancelReason string
}

// Meeting is the meeting method chosen for a booking and what the customer
// is told, copied from the service when booked or last changed.
type Meeting struct {
	Method  string // a config.Method* key, or ""
	Address string // office: the address to come to
	Phone   string // you_call: the number to call (we_call uses the booking's phone)
	URL     string // video: the https:// join link
	Note    string // instructions (we_call, video) or the text of "other"
}

// Answer is a customer's answer to one intake question, with the question's
// label and kind as they were when the booking was made.
type Answer struct {
	QuestionID string
	Label      string
	Kind       string // "text", "choice" or "checkbox"
	Value      string // for a checkbox, "yes" or "no"
}

// HasAddress reports whether the booking is a visit to an address.
func (b Booking) HasAddress() bool { return b.PostalCode != "" }

// Address is the address on one line ("1 Main St, Town 32101"), or "".
func (b Booking) Address() string {
	if !b.HasAddress() {
		return ""
	}
	return b.Street + ", " + b.City + " " + b.PostalCode
}

// ListFilter selects bookings for List. The zero value lists everything.
type ListFilter struct {
	EndAfter         time.Time // when set, only bookings ending after this instant
	IncludeCancelled bool
	CrewSlug         string // when set, only bookings assigned to this crew
}

// Tx is a write transaction opened by Store.WithTx.
type Tx struct {
	q *sql.Tx
}

// querier is what *sql.DB and *sql.Tx share.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const bookingCols = `id, event_type, kind, start_utc, end_utc, name, email, phone, time_zone, note,
	status, cancel_token, reschedule_token, invite_uid, reschedule_count, changed_by, created_at, updated_at,
	crew_slug, on_the_way_sent_at, on_the_way_note, completed_at,
	coalesce(street, ''), coalesce(city, ''), coalesce(postal_code, ''), coalesce(zone, ''),
	meeting_method, meeting_address, meeting_phone, meeting_url, meeting_note, cancel_reason`

// bookingFrom joins each booking to its address, if it has one.
const bookingFrom = ` FROM bookings LEFT JOIN booking_addresses ON booking_addresses.booking_id = bookings.id`

// formatTime is the one time encoding used in the database: RFC 3339 in UTC,
// whole seconds, so text order equals time order.
func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func parseTime(s string) (time.Time, error) { return time.Parse(time.RFC3339, s) }

// ByID returns the booking with this id, or ErrNoBooking.
func (s *Store) ByID(ctx context.Context, id int64) (Booking, error) { return byID(ctx, s.db, id) }

// ByToken returns the booking whose cancel or reschedule token is token, or ErrNoBooking.
func (s *Store) ByToken(ctx context.Context, token string) (Booking, error) {
	return byToken(ctx, s.db, token)
}

// List returns bookings matching f, ordered by start then id.
func (s *Store) List(ctx context.Context, f ListFilter) ([]Booking, error) {
	var where []string
	var args []any
	if !f.EndAfter.IsZero() {
		where = append(where, "end_utc > ?")
		args = append(args, formatTime(f.EndAfter))
	}
	if !f.IncludeCancelled {
		where = append(where, "status = ?")
		args = append(args, StatusConfirmed)
	}
	if f.CrewSlug != "" {
		where = append(where, "crew_slug = ?")
		args = append(args, f.CrewSlug)
	}
	q := "SELECT " + bookingCols + bookingFrom
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	return queryBookings(ctx, s.db, q+" ORDER BY start_utc, id", args...)
}

// ByID returns the booking with this id, or ErrNoBooking.
func (tx *Tx) ByID(ctx context.Context, id int64) (Booking, error) { return byID(ctx, tx.q, id) }

// ByToken returns the booking whose cancel or reschedule token is token, or ErrNoBooking.
func (tx *Tx) ByToken(ctx context.Context, token string) (Booking, error) {
	return byToken(ctx, tx.q, token)
}

// ConfirmedOverlapping returns confirmed bookings of any event type whose
// [start, end) overlaps [from, to), ordered by start then id.
func (tx *Tx) ConfirmedOverlapping(ctx context.Context, from, to time.Time) ([]Booking, error) {
	return confirmedOverlapping(ctx, tx.q, from, to)
}

// ConfirmedOverlapping is Tx.ConfirmedOverlapping outside a transaction.
func (s *Store) ConfirmedOverlapping(ctx context.Context, from, to time.Time) ([]Booking, error) {
	return confirmedOverlapping(ctx, s.db, from, to)
}

func confirmedOverlapping(ctx context.Context, q querier, from, to time.Time) ([]Booking, error) {
	return queryBookings(ctx, q, "SELECT "+bookingCols+bookingFrom+`
		WHERE status = ? AND start_utc < ? AND end_utc > ? ORDER BY start_utc, id`,
		StatusConfirmed, formatTime(to), formatTime(from))
}

// Insert adds b and returns it with its new id.
func (tx *Tx) Insert(ctx context.Context, b Booking) (Booking, error) {
	otw, comp := "", ""
	if !b.OnTheWaySent.IsZero() {
		otw = formatTime(b.OnTheWaySent)
	}
	if !b.CompletedAt.IsZero() {
		comp = formatTime(b.CompletedAt)
	}
	res, err := tx.q.ExecContext(ctx, `INSERT INTO bookings (event_type, kind, start_utc, end_utc,
		name, email, phone, time_zone, note, status, cancel_token, reschedule_token, invite_uid, reschedule_count, changed_by,
		crew_slug, on_the_way_sent_at, on_the_way_note, completed_at, created_at, updated_at,
		meeting_method, meeting_address, meeting_phone, meeting_url, meeting_note, cancel_reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.EventType, b.Kind, formatTime(b.Start), formatTime(b.End), b.Name, b.Email, b.Phone, b.TimeZone,
		b.Note, b.Status, b.CancelToken, b.RescheduleToken, b.InviteUID, b.RescheduleCount, b.ChangedBy,
		b.CrewSlug, otw, b.OnTheWayNote, comp, formatTime(b.CreatedAt), formatTime(b.UpdatedAt),
		b.Meeting.Method, b.Meeting.Address, b.Meeting.Phone, b.Meeting.URL, b.Meeting.Note, b.CancelReason)
	if err != nil {
		return Booking{}, err
	}
	if b.ID, err = res.LastInsertId(); err != nil {
		return b, err
	}
	for i, a := range b.Answers {
		if _, err := tx.q.ExecContext(ctx, `INSERT INTO booking_answers (booking_id, position, question_id, label, kind, answer)
			VALUES (?, ?, ?, ?, ?, ?)`, b.ID, i, a.QuestionID, a.Label, a.Kind, a.Value); err != nil {
			return b, err
		}
	}
	if !b.HasAddress() {
		return b, nil
	}
	_, err = tx.q.ExecContext(ctx, `INSERT INTO booking_addresses (booking_id, street, city, postal_code, zone)
		VALUES (?, ?, ?, ?, ?)`, b.ID, b.Street, b.City, b.PostalCode, b.Zone)
	return b, err
}

// Update writes the mutable fields of b (start, end, status, reschedule_count,
// changed_by, crew_slug, job-status timestamps, updated_at, the meeting and
// the phone). The address never changes.
func (tx *Tx) Update(ctx context.Context, b Booking) error {
	otw, comp := "", ""
	if !b.OnTheWaySent.IsZero() {
		otw = formatTime(b.OnTheWaySent)
	}
	if !b.CompletedAt.IsZero() {
		comp = formatTime(b.CompletedAt)
	}
	res, err := tx.q.ExecContext(ctx, `UPDATE bookings SET start_utc = ?, end_utc = ?, status = ?,
		reschedule_count = ?, changed_by = ?, crew_slug = ?, on_the_way_sent_at = ?, on_the_way_note = ?, completed_at = ?,
		updated_at = ?, phone = ?, meeting_method = ?, meeting_address = ?, meeting_phone = ?, meeting_url = ?, meeting_note = ?,
		cancel_reason = ?
		WHERE id = ?`,
		formatTime(b.Start), formatTime(b.End), b.Status, b.RescheduleCount, b.ChangedBy,
		b.CrewSlug, otw, b.OnTheWayNote, comp, formatTime(b.UpdatedAt),
		b.Phone, b.Meeting.Method, b.Meeting.Address, b.Meeting.Phone, b.Meeting.URL, b.Meeting.Note, b.CancelReason, b.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoBooking
	}
	return nil
}

// CountUpcomingByEmail counts confirmed bookings for email (case-insensitive)
// ending after now.
func (tx *Tx) CountUpcomingByEmail(ctx context.Context, email string, now time.Time) (int, error) {
	var n int
	err := tx.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookings
		WHERE LOWER(email) = LOWER(?) AND status = ? AND end_utc > ?`,
		email, StatusConfirmed, formatTime(now)).Scan(&n)
	return n, err
}

// BookingByIdempotencyKey looks up the booking created for key, or ErrNoBooking.
func (tx *Tx) BookingByIdempotencyKey(ctx context.Context, key string) (Booking, error) {
	if key == "" {
		return Booking{}, ErrNoBooking
	}
	var id int64
	err := tx.q.QueryRowContext(ctx, `SELECT booking_id FROM booking_idempotency WHERE key = ?`, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Booking{}, ErrNoBooking
	}
	if err != nil {
		return Booking{}, err
	}
	return byID(ctx, tx.q, id)
}

// PutIdempotencyKey records key -> bookingID inside tx.
func (tx *Tx) PutIdempotencyKey(ctx context.Context, key string, bookingID int64, now time.Time) error {
	if key == "" {
		return nil
	}
	_, err := tx.q.ExecContext(ctx, `INSERT OR IGNORE INTO booking_idempotency (key, booking_id, created_at)
		VALUES (?, ?, ?)`, key, bookingID, formatTime(now))
	return err
}

// BookingInviteUIDs returns every non-empty invite_uid stored on bookings.
func (s *Store) BookingInviteUIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT invite_uid FROM bookings WHERE invite_uid != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		out = append(out, uid)
	}
	return out, rows.Err()
}

func byID(ctx context.Context, q querier, id int64) (Booking, error) {
	return oneBooking(ctx, q, "SELECT "+bookingCols+bookingFrom+" WHERE id = ?", id)
}

func byToken(ctx context.Context, q querier, token string) (Booking, error) {
	if token == "" {
		return Booking{}, ErrNoBooking
	}
	return oneBooking(ctx, q, "SELECT "+bookingCols+
		bookingFrom+" WHERE cancel_token = ? OR reschedule_token = ?", token, token)
}

func oneBooking(ctx context.Context, q querier, query string, args ...any) (Booking, error) {
	list, err := queryBookings(ctx, q, query, args...)
	if err != nil {
		return Booking{}, err
	}
	if len(list) == 0 {
		return Booking{}, ErrNoBooking
	}
	return list[0], nil
}

func queryBookings(ctx context.Context, q querier, query string, args ...any) ([]Booking, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Booking{}
	for rows.Next() {
		var b Booking
		var start, end, created, updated, otw, comp string
		if err := rows.Scan(&b.ID, &b.EventType, &b.Kind, &start, &end, &b.Name, &b.Email, &b.Phone,
			&b.TimeZone, &b.Note, &b.Status, &b.CancelToken, &b.RescheduleToken, &b.InviteUID, &b.RescheduleCount, &b.ChangedBy, &created, &updated,
			&b.CrewSlug, &otw, &b.OnTheWayNote, &comp,
			&b.Street, &b.City, &b.PostalCode, &b.Zone,
			&b.Meeting.Method, &b.Meeting.Address, &b.Meeting.Phone, &b.Meeting.URL, &b.Meeting.Note, &b.CancelReason); err != nil {
			return nil, err
		}
		for _, p := range []struct {
			dst *time.Time
			src string
		}{{&b.Start, start}, {&b.End, end}, {&b.CreatedAt, created}, {&b.UpdatedAt, updated}} {
			t, err := parseTime(p.src)
			if err != nil {
				return nil, fmt.Errorf("booking %d: %w", b.ID, err)
			}
			*p.dst = t
		}
		if otw != "" {
			if b.OnTheWaySent, err = parseTime(otw); err != nil {
				return nil, fmt.Errorf("booking %d: %w", b.ID, err)
			}
		}
		if comp != "" {
			if b.CompletedAt, err = parseTime(comp); err != nil {
				return nil, fmt.Errorf("booking %d: %w", b.ID, err)
			}
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, loadAnswers(ctx, q, out)
}

// answerChunk bounds the ids in one IN (...) list.
const answerChunk = 500

// loadAnswers fills in the answers of every booking in list.
func loadAnswers(ctx context.Context, q querier, list []Booking) error {
	index := make(map[int64]int, len(list))
	for i, b := range list {
		index[b.ID] = i
	}
	for lo := 0; lo < len(list); lo += answerChunk {
		hi := min(lo+answerChunk, len(list))
		marks := make([]string, 0, hi-lo)
		args := make([]any, 0, hi-lo)
		for _, b := range list[lo:hi] {
			marks = append(marks, "?")
			args = append(args, b.ID)
		}
		rows, err := q.QueryContext(ctx, `SELECT booking_id, question_id, label, kind, answer FROM booking_answers
			WHERE booking_id IN (`+strings.Join(marks, ",")+`) ORDER BY booking_id, position`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var a Answer
			if err := rows.Scan(&id, &a.QuestionID, &a.Label, &a.Kind, &a.Value); err != nil {
				rows.Close()
				return err
			}
			if i, ok := index[id]; ok {
				list[i].Answers = append(list[i].Answers, a)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// BookingCountForType returns the total number of bookings (confirmed, past
// and cancelled) recorded for eventType.
func (s *Store) BookingCountForType(ctx context.Context, eventType string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookings WHERE event_type = ?`, eventType).Scan(&n)
	return n, err
}
