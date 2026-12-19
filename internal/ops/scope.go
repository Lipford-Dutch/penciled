package ops

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The scopes a token can hold. admin implies the other two.
const (
	ScopeRead  = "read"  // read event types, open slots, bookings and the day sheet
	ScopeBook  = "book"  // create, reschedule and cancel bookings
	ScopeAdmin = "admin" // everything, including what later versions add for settings
)

// Scopes lists every scope in a fixed order.
var Scopes = []string{ScopeRead, ScopeBook, ScopeAdmin}

// ParseScopes reads a comma- or space-separated list of scopes, returning
// them de-duplicated in the order of Scopes. An empty list is an error.
func ParseScopes(s string) ([]string, error) {
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		f = strings.ToLower(strings.TrimSpace(f))
		if !slices.Contains(Scopes, f) {
			return nil, fmt.Errorf("unknown scope %q (want %s)", f, strings.Join(Scopes, ", "))
		}
		seen[f] = true
	}
	var out []string
	for _, sc := range Scopes {
		if seen[sc] {
			out = append(out, sc)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no scope given (want one or more of read, book, admin)")
	}
	return out, nil
}

// HasScope reports whether scopes grant want. admin grants everything.
func HasScope(scopes []string, want string) bool {
	return slices.Contains(scopes, want) || slices.Contains(scopes, ScopeAdmin)
}

// Op is one operation of the contract: a stable name (the OpenAPI
// operationId) and the scope a token needs for it ("" means any valid
// token).
type Op struct {
	Name  string
	Scope string
}

// The operations. A transport serves each with exactly this scope.
var (
	OpGetToken          = Op{"getToken", ""}
	OpListEventTypes    = Op{"listEventTypes", ScopeRead}
	OpGetEventType      = Op{"getEventType", ScopeRead}
	OpListSlots         = Op{"listSlots", ScopeRead}
	OpListBookings      = Op{"listBookings", ScopeRead}
	OpCreateBooking     = Op{"createBooking", ScopeBook}
	OpGetBooking        = Op{"getBooking", ScopeRead}
	OpCancelBooking     = Op{"cancelBooking", ScopeBook}
	OpRescheduleBooking = Op{"rescheduleBooking", ScopeBook}
	OpGetDaySheet       = Op{"getDaySheet", ScopeRead}
)

// All lists every operation.
func All() []Op {
	return []Op{
		OpGetToken, OpListEventTypes, OpGetEventType, OpListSlots,
		OpListBookings, OpCreateBooking, OpGetBooking, OpCancelBooking,
		OpRescheduleBooking, OpGetDaySheet,
	}
}
