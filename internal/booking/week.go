package booking

import (
	"context"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// WeekSheet is seven consecutive days (Monday through Sunday) in the business's
// time zone, with confirmed appointments bucketed into each day.
type WeekSheet struct {
	Monday     time.Time // local midnight of Monday
	Sunday     time.Time // local midnight of Sunday
	Location   *time.Location
	TimeFormat string // "24h" or "12h"
	Days       [7]WeekDay
}

// WeekDay is one column of a WeekSheet.
type WeekDay struct {
	Date        time.Time // local midnight
	Closed      bool
	Holiday     bool
	ClosedLabel string // holiday name, override label, or "Closed"
	Jobs        []DayJob
}

// WeekForCrew returns the Monday-to-Sunday week containing date (YYYY-MM-DD in
// the business time zone; "" means today at now), filtered to crewSlug when
// crewSlug is non-empty.
func (s *Service) WeekForCrew(ctx context.Context, date, crewSlug string, now time.Time) (WeekSheet, error) {
	cfg, err := config.LoadConfig(s.DataDir)
	if err != nil {
		return WeekSheet{}, err
	}
	var crew *config.Crew
	if crewSlug != "" {
		crew = cfg.CrewBySlug(crewSlug)
		if crew == nil {
			return WeekSheet{}, &ValidationError{Field: "crew", Msg: "unknown crew " + crewSlug}
		}
	}
	loc := cfg.Business.Location
	if loc == nil {
		loc = time.UTC
	}
	day := now.In(loc)
	if date != "" {
		if day, err = time.ParseInLocation("2006-01-02", date, loc); err != nil {
			return WeekSheet{}, &ValidationError{Field: "date", Msg: "must be a date like 2027-03-12"}
		}
	}
	localDay := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	offset := (int(localDay.Weekday()) + 6) % 7 // Mon=0 .. Sun=6
	monday := localDay.AddDate(0, 0, -offset)
	nextMonday := monday.AddDate(0, 0, 7)

	existing, err := s.Store.ConfirmedOverlapping(ctx, monday, nextMonday)
	if err != nil {
		return WeekSheet{}, err
	}

	types := map[string]*config.EventType{}
	var openWeekday [7]bool
	hasEnabled := false
	if _, list, err := config.Load(s.DataDir); err == nil {
		for _, et := range list {
			types[et.Slug] = et
			if et.Enabled && !et.Archived {
				hasEnabled = true
				for wd := time.Sunday; wd <= time.Saturday; wd++ {
					if len(et.Hours[wd]) > 0 {
						openWeekday[wd] = true
					}
				}
			}
		}
	}

	shopOverrides := make(map[string]config.DateOverride, len(cfg.Overrides))
	for _, o := range cfg.Overrides {
		shopOverrides[o.Date] = o
	}
	var crewOverrides map[string]config.DateOverride
	if crew != nil && len(crew.Overrides) > 0 {
		crewOverrides = make(map[string]config.DateOverride, len(crew.Overrides))
		for _, o := range crew.Overrides {
			crewOverrides[o.Date] = o
		}
	}

	sheet := WeekSheet{
		Monday:     monday,
		Sunday:     monday.AddDate(0, 0, 6),
		Location:   loc,
		TimeFormat: cfg.Business.TimeFormat,
	}

	var bounds [8]time.Time
	for i := range 8 {
		bounds[i] = monday.AddDate(0, 0, i)
	}
	for i := range 7 {
		d := bounds[i]
		wd := WeekDay{Date: d, Jobs: []DayJob{}}
		wd.Closed, wd.Holiday, wd.ClosedLabel = weekDayClosedState(cfg, d, shopOverrides, crew, crewOverrides, hasEnabled, openWeekday)
		sheet.Days[i] = wd
	}

	for _, b := range existing {
		if b.Start.Before(bounds[0]) || !b.Start.Before(bounds[7]) {
			continue
		}
		if crewSlug != "" && b.CrewSlug != crewSlug {
			continue
		}
		job := DayJob{Booking: b, EventName: b.EventType, TravelSource: TravelNone}
		if et := types[b.EventType]; et != nil {
			job.EventName, job.Length = et.Name, et.Length
		}
		for i := range 7 {
			if !b.Start.Before(bounds[i]) && b.Start.Before(bounds[i+1]) {
				sheet.Days[i].Jobs = append(sheet.Days[i].Jobs, job)
				break
			}
		}
	}
	return sheet, nil
}

// weekDayClosedState determines whether day d is closed or a holiday under shop
// overrides, national holidays, crew overrides/hours, and service weekly hours.
func weekDayClosedState(
	cfg *config.Config,
	d time.Time,
	shopOverrides map[string]config.DateOverride,
	crew *config.Crew,
	crewOverrides map[string]config.DateOverride,
	hasEnabled bool,
	openWeekday [7]bool,
) (closed, holiday bool, label string) {
	dateISO := d.Format(time.DateOnly)
	shopCustom := false
	if o, ok := shopOverrides[dateISO]; ok {
		if o.Closed {
			closed = true
			label = o.Label
			if label == "" {
				label = "Closed"
			}
		} else {
			shopCustom = true
		}
	} else if hname := HolidayName(cfg.Business.Holidays, d); hname != "" {
		closed = true
		holiday = true
		label = hname
	}

	if crew != nil {
		if co, ok := crewOverrides[dateISO]; ok && co.Closed {
			closed = true
			if !holiday {
				if co.Label != "" {
					label = co.Label
				} else if label == "" {
					label = "Closed"
				}
			}
		} else if !closed && !shopCustom && crew.HasHours && len(crew.SlotHours()[d.Weekday()]) == 0 {
			closed = true
			label = "Closed"
		}
	}

	if !closed && !shopCustom && hasEnabled && !openWeekday[d.Weekday()] {
		closed = true
		label = "Closed"
	}
	return closed, holiday, label
}
