package admin

import (
	"net/http"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// newBookingRow is b as one row of an appointments list, in loc.
func newBookingRow(r *http.Request, cfg *config.Config, loc *time.Location, typeNames map[string]string, b booking.Booking) bookingRow {
	st, en := b.Start.In(loc), b.End.In(loc)
	when := config.FormatClock(st, cfg.Business.TimeFormat)
	if b.Kind == "window" {
		when += " to " + config.FormatClock(en, cfg.Business.TimeFormat)
	}
	evName := typeNames[b.EventType]
	if evName == "" {
		evName = b.EventType
	}
	return bookingRow{
		ID:           b.ID,
		Date:         st.Format("2006-01-02"),
		When:         when,
		EventName:    evName,
		CrewName:     crewNameFor(cfg, b.CrewSlug),
		Name:         b.Name,
		Email:        b.Email,
		Address:      b.Address(),
		Meeting:      meetingCellFor(r, b),
		Status:       b.Status,
		Cancelled:    b.Status == booking.StatusCancelled,
		CustomerHref: customerHref(b),
	}
}

// keepCrew keeps the bookings assigned to crew; "" keeps all.
func keepCrew(list []booking.Booking, crew string) []booking.Booking {
	if crew == "" {
		return list
	}
	var out []booking.Booking
	for _, b := range list {
		if b.CrewSlug == crew {
			out = append(out, b)
		}
	}
	return out
}
