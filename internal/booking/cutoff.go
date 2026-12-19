package booking

import (
	"errors"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// ErrCutoffPassed is returned when a visitor tries to cancel or reschedule
// a booking inside its event type's cancel_cutoff. The owner can still
// change it from the admin, the CLI or the API.
var ErrCutoffPassed = errors.New("too close to the start to change online")

// CutoffPassed reports whether a booking that starts at start is inside
// et's cancel_cutoff at now, so the visitor can no longer cancel or move
// it themselves. With no event type or no cutoff it never is.
func CutoffPassed(et *config.EventType, start, now time.Time) bool {
	if et == nil || et.CancelCutoff <= 0 {
		return false
	}
	return !now.Before(start.Add(-et.CancelCutoff))
}
