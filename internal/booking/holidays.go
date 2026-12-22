package booking

import (
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
)

// holidayOverrides returns closed-day entries (date -> nil) for every holiday
// in preset that falls near [from, to) in loc.
func holidayOverrides(preset string, from, to time.Time, loc *time.Location) map[string][]slots.TimeRange {
	if preset == "" {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}
	startYear := from.Add(-48 * time.Hour).In(loc).Year()
	endYear := to.Add(48 * time.Hour).In(loc).Year()
	if endYear < startYear {
		endYear = startYear
	}
	out := make(map[string][]slots.TimeRange)
	if preset == config.HolidaysUS {
		for y := startYear; y <= endYear; y++ {
			for _, d := range usHolidayDates(y) {
				out[d] = nil
			}
		}
	}
	return out
}

// HolidayName returns the holiday name for date under preset, or "" if date
// is not a holiday in preset.
func HolidayName(preset string, date time.Time) string {
	if preset != config.HolidaysUS {
		return ""
	}
	return usHolidayNames(date.Year())[date.Format(time.DateOnly)]
}

// usHolidayDates computes the US federal holidays for year by rule (fixed
// dates with Saturday->Friday / Sunday->Monday observed-day shifts, plus
// nth-weekday holidays). When a fixed holiday falls on a weekend, both the
// actual holiday and its observed weekday are returned as closed days.
func usHolidayDates(year int) []string {
	names := usHolidayNames(year)
	dates := make([]string, 0, len(names))
	for d := range names {
		dates = append(dates, d)
	}
	return dates
}

// usHolidayNames maps YYYY-MM-DD to the US federal holiday name for year.
func usHolidayNames(year int) map[string]string {
	names := make(map[string]string, 16)
	addDate := func(t time.Time, label string) {
		names[t.Format(time.DateOnly)] = label
	}
	addFixed := func(m time.Month, day int, label string) {
		d := time.Date(year, m, day, 0, 0, 0, 0, time.UTC)
		addDate(d, label)
		switch d.Weekday() {
		case time.Saturday:
			addDate(d.AddDate(0, 0, -1), label+" (observed)")
		case time.Sunday:
			addDate(d.AddDate(0, 0, 1), label+" (observed)")
		}
	}

	// Fixed-date federal holidays.
	addFixed(time.January, 1, "New Year's Day")
	addFixed(time.June, 19, "Juneteenth")
	addFixed(time.July, 4, "Independence Day")
	addFixed(time.November, 11, "Veterans Day")
	addFixed(time.December, 25, "Christmas Day")

	// If next year's New Year's Day is on a Saturday, its observed Friday is
	// December 31 of this year.
	if nextNY := time.Date(year+1, time.January, 1, 0, 0, 0, 0, time.UTC); nextNY.Weekday() == time.Saturday {
		addDate(nextNY.AddDate(0, 0, -1), "New Year's Day (observed)")
	}

	// Nth-weekday federal holidays.
	addDate(nthWeekday(year, time.January, time.Monday, 3), "Martin Luther King Jr. Day")
	addDate(nthWeekday(year, time.February, time.Monday, 3), "Presidents' Day")
	addDate(lastWeekday(year, time.May, time.Monday), "Memorial Day")
	addDate(nthWeekday(year, time.September, time.Monday, 1), "Labor Day")
	addDate(nthWeekday(year, time.October, time.Monday, 2), "Columbus Day")
	addDate(nthWeekday(year, time.November, time.Thursday, 4), "Thanksgiving Day")

	return names
}

// nthWeekday returns the nth occurrence (1-indexed) of wd in month of year.
func nthWeekday(year int, month time.Month, wd time.Weekday, n int) time.Time {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	offset := (int(wd) - int(first.Weekday()) + 7) % 7
	return first.AddDate(0, 0, offset+(n-1)*7)
}

// lastWeekday returns the last occurrence of wd in month of year.
func lastWeekday(year int, month time.Month, wd time.Weekday) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC)
	offset := (int(last.Weekday()) - int(wd) + 7) % 7
	return last.AddDate(0, 0, -offset)
}
