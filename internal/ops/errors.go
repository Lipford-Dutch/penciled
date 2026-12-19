package ops

import (
	"errors"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

// ErrUnauthorized is a token that is malformed, unknown or revoked. It never
// says which, so it cannot be used to probe for tokens.
var ErrUnauthorized = errors.New("the API token is not valid")

// ScopeError is a caller whose token lacks the scope an operation needs.
type ScopeError struct {
	Op    string
	Scope string
}

func (e *ScopeError) Error() string { return "this token lacks the \"" + e.Scope + "\" scope" }

// NotFoundError is something the caller named that does not exist. Its
// message is safe to show; it is booking.ErrNotFound for errors.Is.
type NotFoundError struct{ Msg string }

func (e *NotFoundError) Error() string { return e.Msg }

// Is makes a NotFoundError match booking.ErrNotFound.
func (e *NotFoundError) Is(target error) bool { return target == booking.ErrNotFound }

// invalid is a *booking.ValidationError for field.
func invalid(field, msg string) error { return &booking.ValidationError{Field: field, Msg: msg} }
