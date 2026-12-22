package booking

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Request is what a visitor (or the owner, from the CLI) asks to book.
type Request struct {
	Admin    bool      // set only by the authenticated owner form
	Type     string    // event-type slug
	Start    time.Time // must equal an offered slot start exactly
	Name     string
	Email    string
	TimeZone string // visitor's IANA zone; empty means the event type's zone
	Note     string

	// The meeting method the customer picked (a config.Method* key). It
	// may be empty when the service offers one method or none.
	Meeting string

	// The customer's phone and address, required for a visit
	// (needs_address) and ignored otherwise. "We call you" needs the phone.
	Phone      string
	Street     string
	City       string
	PostalCode string

	// Answers to the event type's intake questions, by question id. For a
	// checkbox, "yes" or "no" (also true/false, on/off, 1/0; empty is no).
	Answers map[string]string

	// Optional crew assignment in multi-crew mode. Empty auto-assigns an
	// available eligible crew.
	CrewSlug string

	// Override ("Book anyway") is for the owner only (Admin must be set):
	// Start is taken as given and notice, how far ahead, hours, window
	// capacity and the daily cap are not applied. End is the window's end
	// for a window type; an exact type ends Start plus its length. The
	// caller shows Conflicts to the owner first.
	Override bool
	End      time.Time

	// Optional public-web guards.
	IdempotencyKey      string // if already used, returns the original booking without re-notifying
	MaxUpcomingPerEmail int    // if > 0, enforces max upcoming confirmed bookings per email
}

const (
	maxName         = 200
	maxNote         = 2000
	MaxCancelReason = 500
)

// Book books req.Start if it is still offered at now. One write transaction
// decides, so concurrent requests for the last place get ErrSlotTaken. A
// visit outside the service area is an *OutsideAreaError and books nothing.
func (s *Service) Book(ctx context.Context, req Request, now time.Time) (Booking, error) {
	cfg, et, err := s.eventType(req.Type)
	if err != nil {
		return Booking{}, err
	}
	b, err := validate(req)
	if err != nil {
		return Booking{}, err
	}
	if b, err = withAddress(b, req, cfg, et); err != nil {
		return Booking{}, err
	}
	if b, err = withMeeting(b, req, cfg, et); err != nil {
		return Booking{}, err
	}
	answers, bad := CheckAnswers(et.Questions, req.Answers)
	if len(bad) > 0 {
		return Booking{}, &ValidationError{Field: bad[0].Field(), Msg: bad[0].Msg}
	}
	b.Answers = answers
	if b.TimeZone == "" {
		b.TimeZone = et.TimeZone
	}
	if b.CancelToken, err = newToken(); err != nil {
		return Booking{}, err
	}
	if b.RescheduleToken, err = newToken(); err != nil {
		return Booking{}, err
	}
	if b.InviteUID, err = newInviteUID(cfg.Server.BaseURL); err != nil {
		return Booking{}, err
	}
	if req.Override {
		return s.bookAnyway(ctx, req, b, cfg, et, now)
	}
	start := req.Start.UTC()
	// External busy time is fetched before the write lock is taken.
	lo, hi := lookRange(et, start, start.Add(time.Minute))
	var external []slots.Interval
	var candidates []config.Crew
	var crewExternal map[string][]slots.Interval
	var crewBusyErr map[string]error
	wantCrew := strings.TrimSpace(req.CrewSlug)
	if !cfg.HasCrews() {
		if wantCrew != "" {
			return Booking{}, &ValidationError{Field: "crew_slug", Msg: "no crews are configured"}
		}
		external, err = s.externalBusy(ctx, lo, hi)
		if err != nil {
			return Booking{}, err
		}
	} else {
		if wantCrew != "" {
			if !isEligibleCrew(cfg, et, wantCrew) {
				return Booking{}, &ValidationError{Field: "crew_slug", Msg: fmt.Sprintf("crew %q is not available for %s", wantCrew, et.Slug)}
			}
			candidates = []config.Crew{*cfg.CrewBySlug(wantCrew)}
		} else {
			candidates = cfg.EligibleCrews(et)
		}
		if len(candidates) == 0 {
			return Booking{}, ErrSlotTaken
		}
		crewExternal, crewBusyErr, err = s.fetchCrewBusy(ctx, candidates, lo, hi)
		if err != nil {
			return Booking{}, err
		}
	}
	var replayed bool
	err = s.Store.WithTx(ctx, func(tx *store.Tx) error {
		if req.IdempotencyKey != "" {
			if existing, ierr := tx.BookingByIdempotencyKey(ctx, req.IdempotencyKey); ierr == nil {
				b = existing
				replayed = true
				return nil
			} else if !errors.Is(ierr, store.ErrNoBooking) {
				return ierr
			}
		}
		if req.MaxUpcomingPerEmail > 0 {
			n, cerr := tx.CountUpcomingByEmail(ctx, b.Email, now)
			if cerr != nil {
				return cerr
			}
			if n >= req.MaxUpcomingPerEmail {
				return ErrTooManyBookings
			}
		}
		var sl slots.Slot
		var ok bool
		if !cfg.HasCrews() {
			sl, ok, err = s.offered(ctx, tx, cfg, et, b.Zone, start, now, external, 0)
			if err != nil {
				return err
			}
		} else {
			var chosenCrew string
			sl, chosenCrew, ok, err = s.pickCrewSlot(ctx, tx, cfg, et, candidates, b.Zone, start, now, crewExternal, crewBusyErr, 0, "")
			if err != nil {
				return err
			}
			b.CrewSlug = chosenCrew
		}
		if !ok {
			return ErrSlotTaken
		}
		b.EventType, b.Kind = et.Slug, et.Kind
		b.Start, b.End = sl.Start, sl.End
		b, err = s.insertBooked(ctx, tx, b, req, now)
		return err
	})
	if err != nil {
		return Booking{}, err
	}
	if !replayed {
		s.notify(ctx, "booked", b.ID, func(nctx context.Context, n Notifier) error { return n.Booked(nctx, b) })
	}
	return b, nil
}

// insertBooked stores b as confirmed and queues its mail, calendar
// write-back and webhook inside tx: the end of every way of booking.
func (s *Service) insertBooked(ctx context.Context, tx *store.Tx, b Booking, req Request, now time.Time) (Booking, error) {
	b.Status = StatusConfirmed
	if req.Admin {
		b.ChangedBy = store.ChangedByAdmin
	}
	b.CreatedAt, b.UpdatedAt = now.UTC(), now.UTC()
	b, err := tx.Insert(ctx, b)
	if err != nil {
		return b, err
	}
	if req.IdempotencyKey != "" {
		if err := tx.PutIdempotencyKey(ctx, req.IdempotencyKey, b.ID, now); err != nil {
			return b, err
		}
	}
	for _, n := range s.Notifiers {
		if tn, ok := n.(TxNotifier); ok {
			if err := tn.OnBookedTx(ctx, tx, b); err != nil {
				return b, err
			}
		}
	}
	return b, tx.EnqueueBooking(ctx, "booking.created", b)
}

// Cancel cancels a booking by id or by its cancel token. Cancelling a
// cancelled booking returns it with ErrAlreadyCancelled. Visitors cannot
// cancel a booking after it has ended.
func (s *Service) Cancel(ctx context.Context, ref Ref, now time.Time) (Booking, error) {
	return s.CancelWithReason(ctx, ref, "", now)
}

// CancelWithReason cancels a booking and stores an optional plain-text reason.
// The reason is trimmed and capped at MaxCancelReason characters.
func (s *Service) CancelWithReason(ctx context.Context, ref Ref, reason string, now time.Time) (Booking, error) {
	reason = cleanCancelReason(reason)
	if utf8.RuneCountInString(reason) > MaxCancelReason {
		return Booking{}, &ValidationError{Field: "reason", Msg: fmt.Sprintf("must be at most %d characters", MaxCancelReason)}
	}
	var b Booking
	var already bool
	err := s.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		b, err = lookup(ctx, tx, ref, func(b Booking) string { return b.CancelToken })
		if err != nil {
			return err
		}
		if already = b.Status == StatusCancelled; already {
			return nil
		}
		if ref.Token != "" && !b.End.After(now.UTC()) {
			return ErrBookingEnded
		}
		if ref.Token != "" && !b.CompletedAt.IsZero() {
			return ErrBookingDone
		}
		b.Status, b.UpdatedAt, b.ChangedBy, b.CancelReason = StatusCancelled, now.UTC(), ref.changedBy(), reason
		if err := tx.Update(ctx, b); err != nil {
			return err
		}
		for _, n := range s.Notifiers {
			if tn, ok := n.(TxNotifier); ok {
				if err := tn.OnCancelledTx(ctx, tx, b); err != nil {
					return err
				}
			}
		}
		return tx.EnqueueBooking(ctx, "booking.canceled", b)
	})
	if err != nil {
		return Booking{}, err
	}
	if already {
		return b, ErrAlreadyCancelled
	}
	s.notify(ctx, "cancelled", b.ID, func(nctx context.Context, n Notifier) error { return n.Cancelled(nctx, b) })
	return b, nil
}

func cleanCancelReason(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// Reschedule moves a confirmed booking (by id or reschedule token) to
// newStart, which must be offered at now with the booking's own place freed.
// The id, both tokens and the address stay the same; travel is checked again
// from the address's zone.
func (s *Service) Reschedule(ctx context.Context, ref Ref, newStart, now time.Time) (Booking, error) {
	return s.RescheduleWithLimit(ctx, ref, newStart, now, 0)
}

// RescheduleWithLimit is Reschedule with an optional per-booking reschedule
// cap (when maxReschedules > 0). Visitors cannot reschedule a booking after
// it has ended.
func (s *Service) RescheduleWithLimit(ctx context.Context, ref Ref, newStart, now time.Time, maxReschedules int) (Booking, error) {
	return s.RescheduleMeeting(ctx, ref, newStart, now, maxReschedules, nil)
}

// RescheduleMeeting is RescheduleWithLimit that also changes the meeting
// method when choice is not nil.
func (s *Service) RescheduleMeeting(ctx context.Context, ref Ref, newStart, now time.Time, maxReschedules int, choice *MeetingChoice) (Booking, error) {
	cur, err := s.Get(ctx, ref)
	if err != nil {
		return Booking{}, err
	}
	cfg, et, err := s.eventType(cur.EventType)
	if err != nil {
		return Booking{}, err
	}
	var meeting Meeting
	var phone string
	if choice != nil {
		if meeting, phone, err = chooseMeeting(cfg, et, choice.Method, choice.Phone); err != nil {
			return Booking{}, err
		}
	}
	start := newStart.UTC()
	lo, hi := lookRange(et, start, start.Add(time.Minute))
	var external []slots.Interval
	var candidates []config.Crew
	var crewExternal map[string][]slots.Interval
	var crewBusyErr map[string]error
	if !cfg.HasCrews() {
		external, err = s.externalBusy(ctx, lo, hi)
		if err != nil {
			return Booking{}, err
		}
	} else {
		candidates = cfg.EligibleCrews(et)
		if len(candidates) == 0 {
			return Booking{}, ErrSlotTaken
		}
		crewExternal, crewBusyErr, err = s.fetchCrewBusy(ctx, candidates, lo, hi)
		if err != nil {
			return Booking{}, err
		}
	}
	var old, moved Booking
	err = s.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		old, err = lookup(ctx, tx, ref, func(b Booking) string { return b.RescheduleToken })
		if err != nil {
			return err
		}
		if old.Status != StatusConfirmed {
			return &ValidationError{Field: "booking", Msg: "is cancelled"}
		}
		if ref.Token != "" && !old.End.After(now.UTC()) {
			return ErrBookingEnded
		}
		if ref.Token != "" && !old.CompletedAt.IsZero() {
			return ErrBookingDone
		}
		if maxReschedules > 0 && old.RescheduleCount >= maxReschedules {
			return ErrTooManyReschedules
		}
		var sl slots.Slot
		var ok bool
		moved = old
		if !cfg.HasCrews() {
			sl, ok, err = s.offered(ctx, tx, cfg, et, old.Zone, start, now, external, old.ID)
			if err != nil {
				return err
			}
		} else {
			var chosenCrew string
			sl, chosenCrew, ok, err = s.pickCrewSlot(ctx, tx, cfg, et, candidates, old.Zone, start, now, crewExternal, crewBusyErr, old.ID, old.CrewSlug)
			if err != nil {
				return err
			}
			moved.CrewSlug = chosenCrew
		}
		if !ok {
			return ErrSlotTaken
		}
		if !sl.Start.Equal(old.Start) {
			// A new start is a new visit: "On the way" and "Done" start over,
			// and any held status mail or webhook is skipped at send time.
			moved.OnTheWaySent, moved.OnTheWayNote, moved.CompletedAt = time.Time{}, "", time.Time{}
		}
		if choice != nil {
			moved = applyMeeting(moved, meeting, phone)
		}
		moved.Start, moved.End, moved.UpdatedAt = sl.Start, sl.End, now.UTC()
		moved.ChangedBy = ref.changedBy()
		moved.RescheduleCount = old.RescheduleCount + 1
		if err := tx.Update(ctx, moved); err != nil {
			return err
		}
		for _, n := range s.Notifiers {
			if tn, ok := n.(TxNotifier); ok {
				if err := tn.OnRescheduledTx(ctx, tx, old, moved); err != nil {
					return err
				}
			}
		}
		return tx.EnqueueBooking(ctx, "booking.rescheduled", moved)
	})
	if err != nil {
		return Booking{}, err
	}
	s.notify(ctx, "rescheduled", moved.ID, func(nctx context.Context, n Notifier) error { return n.Rescheduled(nctx, old, moved) })
	return moved, nil
}

// lookup loads the booking ref names inside tx. A token must match the
// field want picks (the cancel or the reschedule token).
func lookup(ctx context.Context, tx *store.Tx, ref Ref, want func(Booking) string) (Booking, error) {
	var b Booking
	var err error
	if ref.Token != "" {
		b, err = tx.ByToken(ctx, ref.Token)
		if err == nil && want(b) != ref.Token {
			err = store.ErrNoBooking
		}
	} else {
		b, err = tx.ByID(ctx, ref.ID)
	}
	if errors.Is(err, store.ErrNoBooking) {
		return Booking{}, ref.notFound()
	}
	return b, err
}

// validate checks the visitor fields and returns a partly filled Booking.
func validate(req Request) (Booking, error) {
	b := Booking{
		Name:     strings.TrimSpace(req.Name),
		Email:    strings.TrimSpace(req.Email),
		TimeZone: strings.TrimSpace(req.TimeZone),
		Note:     cleanNote(req.Note),
	}
	if b.Name == "" {
		return b, &ValidationError{Field: "name", Msg: "must not be empty"}
	}
	if len(b.Name) > maxName {
		return b, &ValidationError{Field: "name", Msg: "is too long"}
	}
	// A name ends up in mail headers and calendar events: one line only.
	if strings.IndexFunc(b.Name, unicode.IsControl) >= 0 {
		return b, &ValidationError{Field: "name", Msg: "must be a single line of text"}
	}
	if a, err := mail.ParseAddress(b.Email); err != nil || a.Address != b.Email {
		return b, &ValidationError{Field: "email", Msg: "must be a plain address like name@example.com"}
	}
	if b.TimeZone != "" {
		if _, err := time.LoadLocation(b.TimeZone); err != nil || b.TimeZone == "Local" {
			return b, &ValidationError{Field: "time_zone", Msg: "must be an IANA time zone"}
		}
	}
	if len(b.Note) > maxNote {
		return b, &ValidationError{Field: "note", Msg: "is too long"}
	}
	if req.Start.IsZero() {
		return b, &ValidationError{Field: "start", Msg: "must be set"}
	}
	return b, nil
}

// cleanNote makes a visitor's note safe to store and send on: line endings
// become "\n" (a browser submits a textarea with "\r\n", and a carriage
// return cannot go into a calendar invite), other control characters are
// dropped, and the ends are trimmed.
func cleanNote(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// newToken returns 32 random bytes as unpadded URL-safe base64.
func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// newInviteUID returns a stable random iCalendar UID for a booking's emailed
// .ics invites, using the host from baseURL (or "localhost").
func newInviteUID(baseURL string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	host := "localhost"
	if u, err := url.Parse(baseURL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	return fmt.Sprintf("penciled-%s@%s", hex.EncodeToString(buf), host), nil
}
