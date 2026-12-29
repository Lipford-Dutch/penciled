package booking

import (
	"context"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
)

// Where the travel time between two jobs on a day sheet comes from.
const (
	TravelNone   = "none"        // the first job, or a job that is not a visit
	TravelTable  = "zone_table"  // the service area's travel table
	TravelBuffer = "flat_buffer" // the event type's travel_buffer
)

// DaySheet is one day's confirmed jobs, in order, in the business's zone.
type DaySheet struct {
	Date       time.Time // local midnight
	Location   *time.Location
	TimeFormat string // "24h" or "12h"
	Jobs       []DayJob
}

// DayJob is one job on a day sheet, with the travel allowed for from the
// job before it.
type DayJob struct {
	Booking
	EventName      string // the slug when the service is missing, as returned by the API and CLI
	ServiceMissing bool
	Length         time.Duration // time on site
	Travel         time.Duration // from the previous job
	TravelSource   string        // TravelNone, TravelTable or TravelBuffer
}

func newDayJob(b Booking, et *config.EventType) DayJob {
	job := DayJob{Booking: b, TravelSource: TravelNone}
	if et == nil {
		job.EventName, job.ServiceMissing = b.EventType, true
	} else {
		job.EventName, job.Length = et.Name, et.Length
	}
	return job
}

// MissingServiceLabel keeps a removed service identifiable on owner screens.
func MissingServiceLabel(slug string) string {
	return "Appointment (" + slug + ")"
}

// Day returns the day sheet for date (YYYY-MM-DD in the business's time
// zone; "" means today at now): every confirmed booking starting that day,
// by start. Between two visits it gives the travel the slot engine allows
// for: the zone table when both zones have a row, else the later job's
// event type's travel_buffer. When multiple crews are present, travel is
// computed per crew.
func (s *Service) Day(ctx context.Context, date string, now time.Time) (DaySheet, error) {
	return s.DayForCrew(ctx, date, "", now)
}

// DayForCrew returns the day sheet for date filtered to crewSlug when
// crewSlug is non-empty.
func (s *Service) DayForCrew(ctx context.Context, date, crewSlug string, now time.Time) (DaySheet, error) {
	cfg, err := config.LoadConfig(s.DataDir)
	if err != nil {
		return DaySheet{}, err
	}
	if crewSlug != "" && cfg.CrewBySlug(crewSlug) == nil {
		return DaySheet{}, &ValidationError{Field: "crew", Msg: "unknown crew " + crewSlug}
	}
	loc := cfg.Business.Location
	day := now.In(loc)
	if date != "" {
		if day, err = time.ParseInLocation("2006-01-02", date, loc); err != nil {
			return DaySheet{}, &ValidationError{Field: "date", Msg: "must be a date like 2027-03-12"}
		}
	}
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	to := from.AddDate(0, 0, 1)
	existing, err := s.Store.ConfirmedOverlapping(ctx, from, to)
	if err != nil {
		return DaySheet{}, err
	}
	types := map[string]*config.EventType{}
	if _, list, err := config.Load(s.DataDir); err == nil {
		for _, et := range list {
			types[et.Slug] = et
		}
	}
	sheet := DaySheet{Date: from, Location: loc, TimeFormat: cfg.Business.TimeFormat, Jobs: []DayJob{}}
	prevByCrew := map[string]DayJob{}
	for _, b := range existing {
		if b.Start.Before(from) || !b.Start.Before(to) {
			continue
		}
		if crewSlug != "" && b.CrewSlug != crewSlug {
			continue
		}
		job := newDayJob(b, types[b.EventType])
		if prev, hasPrev := prevByCrew[b.CrewSlug]; hasPrev && b.HasAddress() && prev.HasAddress() {
			tr := slots.Travel{Zone: b.Zone, Table: cfg.Service.TravelTime}
			if et := types[b.EventType]; et != nil {
				tr.Buffer = et.TravelBuffer
			}
			var fromTable bool
			job.Travel, fromTable = tr.Between(prev.Zone)
			job.TravelSource = TravelBuffer
			if fromTable {
				job.TravelSource = TravelTable
			}
		}
		prevByCrew[b.CrewSlug] = job
		sheet.Jobs = append(sheet.Jobs, job)
	}
	return sheet, nil
}
