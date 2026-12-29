package admin

import (
	"fmt"
	"net/http"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// conflictRow is one conflict on the "Book anyway" confirm step.
type conflictRow struct {
	When string // empty when the time is unknown
	What string
}

// anywayTimes reads the owner's start (and, for a window, end) on d.Date in
// loc. Accepts both 12-hour and 24-hour clock input. An exact type's end is
// left zero: the service adds its length.
func anywayTimes(d *newBookingData, loc *time.Location) (start, end time.Time, problem string) {
	day, err := time.ParseInLocation(time.DateOnly, d.Date, loc)
	if err != nil {
		return start, start, "Choose a valid date."
	}
	parse := func(clock string, allow24 bool) (time.Time, bool) {
		tod, msg := config.ParseFlexibleTimeOfDay(clock, allow24)
		if msg != "" {
			return time.Time{}, false
		}
		h, m := int(tod)/60, int(tod)%60
		return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc), true
	}
	var ok bool
	start, ok = parse(d.StartTime, false)
	if !ok {
		return start, start, "Enter a start time."
	}
	if !d.IsWindow {
		return start, time.Time{}, ""
	}
	if end, ok = parse(d.EndTime, true); !ok {
		return start, end, "Enter the time the arrival window ends."
	}
	if !end.After(start) {
		return start, end, "The arrival window must end after it starts."
	}
	return start, end, ""
}

// newBookingAnyway handles a "Book anyway" request: the owner's own time,
// with the public rules off. Conflicts are listed on a confirm step first;
// posting again with the same times books it.
func (h *Handler) newBookingAnyway(w http.ResponseWriter, r *http.Request, d *newBookingData, biz config.Business, now time.Time) {
	render := func(status int, msg string) { d.Error = msg; h.render(w, status, "new_booking.html", d) }
	if d.Key == "" {
		key, err := randomToken(24)
		if err != nil {
			render(http.StatusInternalServerError, "Could not prepare the appointment form.")
			return
		}
		d.Key = key
	}
	if r.Method != http.MethodPost || r.PostForm.Get("action") == "search" {
		render(http.StatusOK, "")
		return
	}
	f := r.PostForm.Get
	if len(f("key")) != 32 {
		render(http.StatusBadRequest, "Reload the page and try again.")
		return
	}
	d.Key = f("key")
	start, end, problem := anywayTimes(d, biz.Location)
	if problem != "" {
		render(http.StatusBadRequest, problem)
		return
	}
	confirm := start.UTC().Format(time.RFC3339) + "/" + end.UTC().Format(time.RFC3339)
	if f("confirmed") != confirm {
		conflicts, err := h.svc.Conflicts(r.Context(), d.Selected.Slug, start, end, d.CrewSlug)
		if err != nil {
			h.logf("admin: conflicts %s: %v", d.Selected.Slug, err)
			render(http.StatusBadRequest, plainBookingError(d.Selected, err))
			return
		}
		if len(conflicts) > 0 {
			d.Confirm = confirm
			for _, c := range conflicts {
				d.Conflicts = append(d.Conflicts, conflictRow{When: conflictWhen(c, biz), What: c.What})
			}
			render(http.StatusOK, "")
			return
		}
	}
	b, err := h.svc.Book(r.Context(), booking.Request{
		Admin: true, Override: true, Type: d.Selected.Slug, Start: start, End: end, TimeZone: biz.TimeZone,
		Name: f("name"), Email: f("email"), Note: f("note"), Phone: f("phone"), Meeting: f("meeting"),
		Street: f("street"), City: f("city"), PostalCode: d.Postal,
		CrewSlug:       d.CrewSlug,
		Answers:        formAnswers(d.Selected, r.PostForm),
		IdempotencyKey: "admin:" + d.Key,
	}, now)
	if err == nil {
		http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=created", b.ID), http.StatusSeeOther)
		return
	}
	render(http.StatusBadRequest, plainBookingError(d.Selected, err))
}

func conflictWhen(c booking.Conflict, biz config.Business) string {
	if c.Start.IsZero() {
		return ""
	}
	st, en := c.Start.In(biz.Location), c.End.In(biz.Location)
	return config.FormatClock(st, biz.TimeFormat) + " to " + config.FormatClock(en, biz.TimeFormat)
}
