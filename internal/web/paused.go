package web

import (
	"errors"
	"net/http"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

// Words a visitor sees while busy time is unknown (a calendar that has never
// synced). They never show the technical cause.
const (
	pausedHeading = "Online booking is paused"
	pausedMessage = "We cannot show our open times right now. Please try again later or contact us directly."
)

// paused answers 503 with the paused page when err is booking.ErrUnavailable,
// logging the cause once, and reports whether it did.
func (s *Server) paused(w http.ResponseWriter, r *http.Request, biz, what string, err error) bool {
	if !errors.Is(err, booking.ErrUnavailable) {
		return false
	}
	s.logf("web: %s: booking paused: %v", what, err)
	s.renderError(w, r, http.StatusServiceUnavailable, biz, pausedHeading, pausedMessage)
	return true
}
