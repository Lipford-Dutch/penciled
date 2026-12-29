package admin

import (
	"net/http"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// appointmentTime shows an end time only for arrival windows. The week
// view uses a shorter separator to fit its narrow columns.
func appointmentTime(start, end time.Time, kind, format, separator string) string {
	label := config.FormatClock(start, format)
	if kind == "window" {
		label += separator + config.FormatClock(end, format)
	}
	return label
}

func missingServiceLabel(slug string) string {
	return "Appointment (" + slug + ")"
}

func scheduleServiceName(j booking.DayJob) string {
	if j.ServiceMissing {
		return missingServiceLabel(j.EventType)
	}
	return j.EventName
}

// newBookingRow is b as one row of an appointments list, in loc.
func newBookingRow(r *http.Request, cfg *config.Config, loc *time.Location, typeNames map[string]string, b booking.Booking) bookingRow {
	st, en := b.Start.In(loc), b.End.In(loc)
	when := appointmentTime(st, en, b.Kind, cfg.Business.TimeFormat, " to ")
	evName := typeNames[b.EventType]
	if evName == "" {
		evName = missingServiceLabel(b.EventType)
	}
	return bookingRow{
		ID:           b.ID,
		Date:         st.Format("2006-01-02"),
		When:         when,
		EventName:    evName,
		CrewName:     crewNameFor(cfg, b.CrewSlug),
		Name:         b.Name,
		Address:      b.Address(),
		Meeting:      meetingCellFor(r, b),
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
