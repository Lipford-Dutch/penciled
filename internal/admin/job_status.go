package admin

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// jobStatusView is what the schedule and the appointment page show of a
// visit's job status: which buttons to offer, what was recorded, and whether
// the message is still held and can be undone.
type jobStatusView struct {
	ShowStatus   bool // a confirmed visit: the status block is shown
	CanOnTheWay  bool
	CanDone      bool
	OnTheWayAt   string
	OnTheWayNote string
	OnTheWayHeld bool
	CompletedAt  string
	DoneHeld     bool
}

func (h *Handler) jobStatus(b booking.Booking, loc *time.Location, tf string) jobStatusView {
	now := h.now()
	a := h.svc.StatusAllowed(b, now)
	return jobStatusView{
		ShowStatus:   a.Visit && b.Status == booking.StatusConfirmed,
		CanOnTheWay:  a.OnTheWay && b.OnTheWaySent.IsZero(),
		CanDone:      a.Done && b.CompletedAt.IsZero(),
		OnTheWayAt:   formatStatusTime(b.OnTheWaySent, loc, tf),
		OnTheWayNote: b.OnTheWayNote,
		OnTheWayHeld: booking.StatusHeld(b.OnTheWaySent, now),
		CompletedAt:  formatStatusTime(b.CompletedAt, loc, tf),
		DoneHeld:     booking.StatusHeld(b.CompletedAt, now),
	}
}

// statusAction is one of the four job-status POSTs.
type statusAction func(h *Handler, r *http.Request, id int64) (booking.Booking, error)

func (h *Handler) handleBookingOnTheWayPost(w http.ResponseWriter, r *http.Request) {
	h.doStatus(w, r, "on_the_way", func(h *Handler, r *http.Request, id int64) (booking.Booking, error) {
		return h.svc.SendOnTheWay(r.Context(), id, r.PostFormValue("note"), h.now())
	})
}

func (h *Handler) handleBookingDonePost(w http.ResponseWriter, r *http.Request) {
	h.doStatus(w, r, "done", func(h *Handler, r *http.Request, id int64) (booking.Booking, error) {
		return h.svc.MarkDone(r.Context(), id, h.now())
	})
}

func (h *Handler) handleBookingOnTheWayUndoPost(w http.ResponseWriter, r *http.Request) {
	h.doStatus(w, r, "on_the_way_undone", func(h *Handler, r *http.Request, id int64) (booking.Booking, error) {
		return h.svc.UndoOnTheWay(r.Context(), id, h.now())
	})
}

func (h *Handler) handleBookingDoneUndoPost(w http.ResponseWriter, r *http.Request) {
	h.doStatus(w, r, "done_undone", func(h *Handler, r *http.Request, id int64) (booking.Booking, error) {
		return h.svc.UndoDone(r.Context(), id, h.now())
	})
}

func (h *Handler) doStatus(w http.ResponseWriter, r *http.Request, flash string, act statusAction) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	_, err = act(h, r, id)
	switch {
	case err == nil, errors.Is(err, booking.ErrAlreadySent):
		h.redirectStatus(w, r, id, flash)
	case errors.Is(err, booking.ErrNotFound), errors.Is(err, store.ErrNoBooking):
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
	case errors.Is(err, booking.ErrStatusNotVisit), errors.Is(err, booking.ErrOnTheWayNotToday),
		errors.Is(err, booking.ErrDoneTooEarly), errors.Is(err, booking.ErrUndoTooLate):
		h.renderBookingDetail(w, r, id, http.StatusConflict, err.Error()+".")
	default:
		h.logf("admin: job status booking %d: %v", id, err)
		h.renderBookingDetail(w, r, id, http.StatusBadRequest, plainBookingError(nil, err))
	}
}

// statusFlash is the notice shown after a job-status action.
func statusFlash(flash string) string {
	switch flash {
	case "on_the_way":
		return `"On the way" recorded. The customer is told in 2 minutes unless you undo it.`
	case "done":
		return `Appointment marked "Done". The customer is told in 2 minutes unless you undo it.`
	case "on_the_way_undone":
		return `"On the way" undone. Nothing was sent.`
	case "done_undone":
		return `"Done" undone. Nothing was sent.`
	}
	return ""
}

// redirectStatus returns to return_to (the schedule, at this appointment's
// row) or to the appointment page, with a flash.
func (h *Handler) redirectStatus(w http.ResponseWriter, r *http.Request, id int64, flash string) {
	if ret := safeNextPath(r.PostFormValue("return_to")); ret != "" {
		u, err := url.Parse(ret)
		if err == nil {
			q := u.Query()
			q.Set("flash", flash)
			u.RawQuery = q.Encode()
			u.Fragment = fmt.Sprintf("job-%d", id)
			http.Redirect(w, r, u.String(), http.StatusSeeOther)
			return
		}
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=%s", id, flash), http.StatusSeeOther)
}
