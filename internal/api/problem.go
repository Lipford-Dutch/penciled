package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/ops"
)

// Problem is an RFC 9457 problem details object. Code is a stable,
// machine-readable extension member; Title and Detail are for people.
type Problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
	Code   string `json:"code"`
	Field  string `json:"field,omitempty"` // the request field at fault, for invalid_field
}

// Stable problem codes.
const (
	CodeUnauthorized      = "unauthorized"
	CodeInsufficientScope = "insufficient_scope"
	CodeNotFound          = "not_found"
	CodeMethodNotAllowed  = "method_not_allowed"
	CodeBadRequest        = "bad_request"
	CodeInvalidField      = "invalid_field"
	CodeOutsideArea       = "outside_area"
	CodeSlotTaken         = "slot_taken"
	CodeBookingEnded      = "booking_ended"
	CodeUnavailable       = "unavailable"
	CodeInternal          = "internal"
)

func writeProblem(w http.ResponseWriter, p Problem) {
	if p.Type == "" {
		p.Type = "about:blank"
	}
	if p.Title == "" {
		p.Title = http.StatusText(p.Status)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

func problem(status int, code, detail string) Problem {
	return Problem{Status: status, Code: code, Detail: detail}
}

// fromError maps an error from internal/ops (which passes on those of
// internal/booking and internal/config) to a problem. Anything unknown is a
// 500 whose cause is logged, never shown.
func (h *Handler) fromError(err error) Problem {
	var ve *booking.ValidationError
	var oa *booking.OutsideAreaError
	var se *ops.ScopeError
	switch {
	case errors.Is(err, ops.ErrUnauthorized):
		return problem(http.StatusUnauthorized, CodeUnauthorized, err.Error())
	case errors.As(err, &se):
		return problem(http.StatusForbidden, CodeInsufficientScope, se.Error())
	case errors.As(err, &oa):
		return problem(http.StatusUnprocessableEntity, CodeOutsideArea, oa.Message)
	case errors.As(err, &ve):
		p := problem(http.StatusUnprocessableEntity, CodeInvalidField, ve.Error())
		p.Field = ve.Field
		return p
	case errors.Is(err, booking.ErrNotFound):
		return problem(http.StatusNotFound, CodeNotFound, err.Error())
	case errors.Is(err, booking.ErrSlotTaken):
		return problem(http.StatusConflict, CodeSlotTaken, "that start is not an open slot (any more)")
	case errors.Is(err, booking.ErrBookingEnded):
		return problem(http.StatusConflict, CodeBookingEnded, "the booking has already ended")
	case errors.Is(err, booking.ErrUnavailable):
		return problem(http.StatusServiceUnavailable, CodeUnavailable,
			"online booking is paused: a calendar could not be read, so no slot can be offered")
	}
	h.logf("penciled: api: %v", err)
	return problem(http.StatusInternalServerError, CodeInternal, "")
}
