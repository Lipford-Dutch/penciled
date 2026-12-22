package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
)

// MaxSlotDays caps the date range of one slots request.
const MaxSlotDays = 62

// MaxIdempotencyKey caps a create's idempotency key.
const MaxIdempotencyKey = 255

// FieldIdempotencyKey is the field a too-long idempotency key is reported
// against; a transport may rename it to what its clients send.
const FieldIdempotencyKey = "idempotency_key"

// Options configures a Service. Zero values pick sensible defaults.
type Options struct {
	Now  func() time.Time                 // defaults to time.Now
	Logf func(format string, args ...any) // defaults to log.Printf
}

// Service runs operations over a booking.Service.
type Service struct {
	svc   *booking.Service
	nowFn func() time.Time
	logf  func(format string, args ...any)
}

// New builds the operations over svc.
func New(svc *booking.Service, opts Options) *Service {
	s := &Service{svc: svc, nowFn: opts.Now, logf: opts.Logf}
	if s.nowFn == nil {
		s.nowFn = time.Now
	}
	if s.logf == nil {
		s.logf = log.Printf
	}
	return s
}

func (s *Service) now() time.Time { return s.nowFn().UTC() }

// require answers a *ScopeError unless c may run op.
func require(c Caller, op Op) error {
	if !c.Can(op) {
		return &ScopeError{Op: op.Name, Scope: op.Scope}
	}
	return nil
}

// ---- event types

// ListEventTypes lists every event type, enabled or not.
func (s *Service) ListEventTypes(ctx context.Context, c Caller) ([]*config.EventType, error) {
	if err := require(c, OpListEventTypes); err != nil {
		return nil, err
	}
	_, types, err := config.Load(s.svc.DataDir)
	return types, err
}

// GetEventType returns one event type, or a *NotFoundError.
func (s *Service) GetEventType(ctx context.Context, c Caller, slug string) (*config.EventType, error) {
	if err := require(c, OpGetEventType); err != nil {
		return nil, err
	}
	return s.loadType(slug)
}

func (s *Service) loadType(slug string) (*config.EventType, error) {
	_, et, err := config.LoadType(s.svc.DataDir, slug)
	if errors.Is(err, config.ErrNotFound) {
		return nil, &NotFoundError{Msg: fmt.Sprintf("no event type %q", slug)}
	}
	return et, err
}

// ---- slots

// SlotsQuery asks for the open slots of one type.
type SlotsQuery struct {
	EventType  string // slug
	From, To   string // YYYY-MM-DD in the type's zone, both included; "" means today, and a week after From
	PostalCode string // for a visit: checks the service area and picks the travel zone
}

// Slots is the answer to a SlotsQuery.
type Slots struct {
	EventType  *config.EventType
	From, To   time.Time // the local days asked for, as dates at UTC midnight
	PostalCode string    // the postal code used; "" unless the type is a visit
	Slots      []slots.Slot
}

// ListSlots answers the open slots of one type on the local days
// q.From..q.To. A visit's postal code outside the service area is a
// *booking.OutsideAreaError; a calendar that cannot be read is
// booking.ErrUnavailable.
func (s *Service) ListSlots(ctx context.Context, c Caller, q SlotsQuery) (Slots, error) {
	if err := require(c, OpListSlots); err != nil {
		return Slots{}, err
	}
	et, err := s.loadType(q.EventType)
	if err != nil {
		return Slots{}, err
	}
	now := s.now()
	nl := now.In(et.Location)
	from := time.Date(nl.Year(), nl.Month(), nl.Day(), 0, 0, 0, 0, time.UTC)
	if q.From != "" {
		d, err := time.Parse("2006-01-02", q.From)
		if err != nil {
			return Slots{}, invalid("from", "want a date as YYYY-MM-DD")
		}
		from = d
	}
	to := from.AddDate(0, 0, 7)
	if q.To != "" {
		d, err := time.Parse("2006-01-02", q.To)
		if err != nil {
			return Slots{}, invalid("to", "want a date as YYYY-MM-DD")
		}
		to = d
	}
	if to.Before(from) {
		return Slots{}, invalid("to", "is before from")
	}
	if to.Sub(from) > MaxSlotDays*24*time.Hour {
		return Slots{}, invalid("to", fmt.Sprintf("the range is longer than %d days", MaxSlotDays))
	}
	postal := strings.TrimSpace(q.PostalCode)
	fromUTC := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, et.Location).UTC()
	toUTC := time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, et.Location).UTC()
	open, err := s.svc.OpenFor(ctx, et.Slug, postal, fromUTC, toUTC, now)
	if err != nil {
		return Slots{}, err
	}
	out := Slots{EventType: et, From: from, To: to, Slots: open}
	if et.NeedsAddress {
		out.PostalCode = postal
	}
	return out, nil
}

// ---- bookings

// Booking is a booking as a token holder sees it. It has no field for the
// visitor's cancel or reschedule token, or the invite UID: those belong to
// the visitor's /b/<token> links and emails.
type Booking struct {
	ID           int64
	EventType    string
	Kind         string
	Status       string
	Start, End   time.Time
	Name         string
	Email        string
	Phone        string
	TimeZone     string
	Note         string
	Street       string
	City         string
	PostalCode   string
	Zone         string
	CrewSlug     string
	OnTheWaySent time.Time
	OnTheWayNote string
	CompletedAt  time.Time
	ChangedBy    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Answers      []booking.Answer // answers to the type's intake questions, in form order
	Meeting      booking.Meeting  // how they meet; zero when the booking has no method

	// PrivateNote is the owner's private note. It is filled in only for a
	// caller with the admin scope, and is "" for every other caller.
	PrivateNote string
}

func view(b booking.Booking) Booking {
	return Booking{
		ID: b.ID, EventType: b.EventType, Kind: b.Kind, Status: b.Status,
		Start: b.Start, End: b.End,
		Name: b.Name, Email: b.Email, Phone: b.Phone, TimeZone: b.TimeZone, Note: b.Note,
		Street: b.Street, City: b.City, PostalCode: b.PostalCode, Zone: b.Zone,
		CrewSlug: b.CrewSlug, OnTheWaySent: b.OnTheWaySent, OnTheWayNote: b.OnTheWayNote, CompletedAt: b.CompletedAt,
		ChangedBy: b.ChangedBy, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
		Answers: b.Answers, Meeting: b.Meeting,
	}
}

// ListBookings lists upcoming confirmed bookings (status "" or "upcoming"),
// or every booking, past and cancelled included (status "all").
func (s *Service) ListBookings(ctx context.Context, c Caller, status string) ([]Booking, error) {
	if err := require(c, OpListBookings); err != nil {
		return nil, err
	}
	f := booking.Filter{EndAfter: s.now()}
	switch status {
	case "", "upcoming":
	case "all":
		f = booking.Filter{IncludeCancelled: true}
	default:
		return nil, invalid("status", "want upcoming or all")
	}
	list, err := s.svc.List(ctx, f)
	if err != nil {
		return nil, err
	}
	out := make([]Booking, len(list))
	for i, b := range list {
		out[i] = view(b)
	}
	return out, s.addPrivate(ctx, c, out)
}

// noBooking is the not-found answer for an id that cannot be a booking.
var noBooking = &NotFoundError{Msg: "no such booking"}

// GetBooking returns one booking by id.
func (s *Service) GetBooking(ctx context.Context, c Caller, id int64) (Booking, error) {
	if err := require(c, OpGetBooking); err != nil {
		return Booking{}, err
	}
	if id <= 0 {
		return Booking{}, noBooking
	}
	b, err := s.svc.Get(ctx, booking.ByID(id))
	if err != nil {
		return Booking{}, err
	}
	return s.viewFor(ctx, c, b)
}

// NewBooking is what a caller asks to book. Start is an RFC 3339 time that
// must equal an offered slot start.
type NewBooking struct {
	EventType  string
	Start      string
	Name       string
	Email      string
	TimeZone   string
	Note       string
	Phone      string
	Street     string
	City       string
	PostalCode string
	CrewSlug   string
	Meeting    string // the meeting method, when the type offers several

	// Answers to the type's intake questions, by question id. Checked in
	// booking.Book: a required question must be answered, a choice must be
	// one of its options, a checkbox yes or no, and every id must be one of
	// the type's questions.
	Answers map[string]string

	// IdempotencyKey, when set, makes a retry with the same key from the
	// same token return the first booking instead of booking again.
	IdempotencyKey string
}

// idempotencyKey scopes a client's key to the token that sent it and hashes
// it, so it can never match another token's key or a key from a public
// booking form.
func idempotencyKey(tokenHash, key string) string {
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(tokenHash + "\x00" + key))
	return "api:" + hex.EncodeToString(sum[:])
}

// CreateBooking books in.Start as the owner, in the same single transaction
// as every other booking. A start that is no longer open is
// booking.ErrSlotTaken.
func (s *Service) CreateBooking(ctx context.Context, c Caller, in NewBooking) (Booking, error) {
	if err := require(c, OpCreateBooking); err != nil {
		return Booking{}, err
	}
	key := strings.TrimSpace(in.IdempotencyKey)
	if len(key) > MaxIdempotencyKey {
		return Booking{}, invalid(FieldIdempotencyKey, fmt.Sprintf("is longer than %d characters", MaxIdempotencyKey))
	}
	if strings.TrimSpace(in.EventType) == "" {
		return Booking{}, invalid("event_type", "is required")
	}
	start, err := time.Parse(time.RFC3339, in.Start)
	if err != nil {
		return Booking{}, invalid("start", "want an RFC 3339 time, like 2027-03-12T14:00:00Z")
	}
	b, err := s.svc.Book(ctx, booking.Request{
		Type: in.EventType, Start: start, Name: in.Name, Email: in.Email,
		TimeZone: in.TimeZone, Note: in.Note, Phone: in.Phone,
		Street: in.Street, City: in.City, PostalCode: in.PostalCode,
		CrewSlug:       in.CrewSlug,
		Meeting:        in.Meeting,
		Answers:        in.Answers,
		IdempotencyKey: idempotencyKey(c.token.Hash, key),
	}, s.now())
	if err != nil {
		return Booking{}, err
	}
	return view(b), nil
}

// CancelBooking cancels a booking as the owner. Cancelling a cancelled
// booking returns it again, so a retry is safe.
func (s *Service) CancelBooking(ctx context.Context, c Caller, id int64) (Booking, error) {
	if err := require(c, OpCancelBooking); err != nil {
		return Booking{}, err
	}
	if id <= 0 {
		return Booking{}, noBooking
	}
	b, err := s.svc.Cancel(ctx, booking.ByID(id), s.now())
	if err != nil && !errors.Is(err, booking.ErrAlreadyCancelled) {
		return Booking{}, err
	}
	return s.viewFor(ctx, c, b)
}

// RescheduleBooking moves a booking, as the owner, to start (RFC 3339),
// which must be an open slot.
func (s *Service) RescheduleBooking(ctx context.Context, c Caller, id int64, start string) (Booking, error) {
	return s.RescheduleBookingMeeting(ctx, c, id, start, nil)
}

// RescheduleBookingMeeting is RescheduleBooking that also changes the
// meeting method when choice is not nil.
func (s *Service) RescheduleBookingMeeting(ctx context.Context, c Caller, id int64, start string, choice *booking.MeetingChoice) (Booking, error) {
	if err := require(c, OpRescheduleBooking); err != nil {
		return Booking{}, err
	}
	if id <= 0 {
		return Booking{}, noBooking
	}
	t, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return Booking{}, invalid("start", "want an RFC 3339 time, like 2027-03-12T14:00:00Z")
	}
	b, err := s.svc.RescheduleMeeting(ctx, booking.ByID(id), t, s.now(), 0, choice)
	if err != nil {
		return Booking{}, err
	}
	return s.viewFor(ctx, c, b)
}

// ---- day sheet

// DaySheet is one day's confirmed jobs in the business's zone.
type DaySheet struct {
	Date     time.Time // local midnight
	Location *time.Location
	Jobs     []DayJob
}

// DayJob is one job on a day sheet with the travel allowed for from the job
// before it.
type DayJob struct {
	Booking
	EventName    string
	Length       time.Duration
	Travel       time.Duration
	TravelSource string // booking.TravelNone, TravelTable or TravelBuffer
}

// GetDaySheet answers the day sheet for date (YYYY-MM-DD in the business's
// zone; "" means today).
func (s *Service) GetDaySheet(ctx context.Context, c Caller, date string) (DaySheet, error) {
	return s.GetDaySheetForCrew(ctx, c, date, "")
}

// GetDaySheetForCrew answers the day sheet for date, filtered to crewSlug when
// crewSlug is non-empty.
func (s *Service) GetDaySheetForCrew(ctx context.Context, c Caller, date, crewSlug string) (DaySheet, error) {
	if err := require(c, OpGetDaySheet); err != nil {
		return DaySheet{}, err
	}
	if _, err := time.Parse("2006-01-02", date); date != "" && err != nil {
		return DaySheet{}, invalid("date", "want a date as YYYY-MM-DD")
	}
	sheet, err := s.svc.DayForCrew(ctx, date, strings.TrimSpace(crewSlug), s.now())
	if err != nil {
		return DaySheet{}, err
	}
	out := DaySheet{Date: sheet.Date, Location: sheet.Location, Jobs: make([]DayJob, len(sheet.Jobs))}
	views := make([]Booking, len(sheet.Jobs))
	for i, j := range sheet.Jobs {
		views[i] = view(j.Booking)
	}
	if err := s.addPrivate(ctx, c, views); err != nil {
		return DaySheet{}, err
	}
	for i, j := range sheet.Jobs {
		out.Jobs[i] = DayJob{Booking: views[i], EventName: j.EventName, Length: j.Length, Travel: j.Travel, TravelSource: j.TravelSource}
	}
	return out, nil
}
