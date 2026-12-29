package mail

import (
	"cmp"
	"context"
	"fmt"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// NoteDetails marks a queued reschedule-kind job as the optional "updated
// details" email, sent only when the owner asks for it. The time is the
// same, so it goes out as an update of the same invite.
const NoteDetails = "details"

var (
	_ booking.DetailsTxNotifier = (*Notifier)(nil)
	_ booking.DetailsNotifier   = (*Notifier)(nil)
)

// OnDetailsTx queues the "updated details" email when the owner ticked
// "Email the customer the updated details". Nothing is sent otherwise.
func (n *Notifier) OnDetailsTx(ctx context.Context, tx *store.Tx, old, updated booking.Booking, _, emailCustomer bool) error {
	if !emailCustomer {
		return nil
	}
	return n.enqueueTx(ctx, tx, KindReschedule, updated, &old, NoteDetails)
}

// DetailsChanged sends the queued "updated details" email now (AsyncNotify off).
func (n *Notifier) DetailsChanged(ctx context.Context, old, updated booking.Booking, _, emailCustomer bool) error {
	if !emailCustomer {
		return nil
	}
	return n.deliverSync(ctx, KindReschedule, updated, &old, true)
}

// detailsWording is the subject, heading and lead of the "updated details" email.
func detailsWording(in RenderInput, dateStr string) (subject, heading, lead string) {
	if in.Role == RoleVisitor {
		return fmt.Sprintf("Booking updated: %s on %s", cmp.Or(in.EventName, "Appointment"), dateStr),
			"Your details were updated",
			fmt.Sprintf("%s updated your details for this booking. The time is the same.", in.BusinessName)
	}
	return fmt.Sprintf("Appointment updated: %s — %s on %s", in.Booking.Name, cmp.Or(in.EventName, "Appointment"), dateStr),
		"Customer details updated",
		fmt.Sprintf("You updated the details of %s (%s) for %s. The time is the same.", in.Booking.Name, in.Booking.Email, cmp.Or(in.EventName, "this appointment"))
}
