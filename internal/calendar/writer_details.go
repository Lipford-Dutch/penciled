package calendar

import (
	"context"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

var (
	_ booking.DetailsTxNotifier = (*Writer)(nil)
	_ booking.DetailsNotifier   = (*Writer)(nil)
)

// OnDetailsTx marks the write-back rows pending when the owner edits the
// customer's details on an appointment still to come, so its event
// description is rewritten. Past and cancelled ones are left alone.
func (w *Writer) OnDetailsTx(ctx context.Context, tx *store.Tx, _, b booking.Booking, upcoming, _ bool) error {
	if !upcoming {
		return nil
	}
	return w.enqueueTx(ctx, tx, b)
}

// DetailsChanged rewrites the event of an appointment still to come.
func (w *Writer) DetailsChanged(ctx context.Context, _, b booking.Booking, upcoming, _ bool) error {
	if !upcoming {
		return nil
	}
	return w.changed(ctx, b)
}
