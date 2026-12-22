package ops

import (
	"context"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

// seesPrivate reports whether c may read the owner's private notes: only
// the admin scope may. read and book never see them.
func seesPrivate(c Caller) bool {
	return c.token.ID != 0 && HasScope(c.token.Scopes, ScopeAdmin)
}

// addPrivate fills in the private notes of list when c holds the admin scope.
func (s *Service) addPrivate(ctx context.Context, c Caller, list []Booking) error {
	if !seesPrivate(c) || len(list) == 0 {
		return nil
	}
	ids := make([]int64, len(list))
	for i, b := range list {
		ids[i] = b.ID
	}
	notes, err := s.svc.Store.PrivateNotes(ctx, ids)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].PrivateNote = notes[list[i].ID]
	}
	return nil
}

// viewFor is b as c may see it.
func (s *Service) viewFor(ctx context.Context, c Caller, b booking.Booking) (Booking, error) {
	out := []Booking{view(b)}
	err := s.addPrivate(ctx, c, out)
	return out[0], err
}
