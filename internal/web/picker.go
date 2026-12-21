package web

import (
	"fmt"
	"net/url"
	"sort"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type dayCell struct {
	Blank     bool
	Number    int
	Date      string // YYYY-MM-DD
	HasOpen   bool
	Selected  bool
	IsToday   bool
	Href      string
	AriaLabel string
}

type slotOption struct {
	Value        string // UTC RFC 3339
	Label        string // "9:00" or "8:00 to 10:00"
	CapacityNote string // "2 spots left" or "1 spot left" (window only)
	Checked      bool
}

type pickerView struct {
	BasePath          string // "/<slug>" or "/b/<token>"
	ExtraQuery        string // "" or "action=reschedule"
	MonthLabel        string // "December 2026"
	MonthParam        string // "2026-12"
	PrevMonthHref     string
	NextMonthHref     string
	Days              []dayCell
	MonthHasOpen      bool
	NextAvailableText string
	NextAvailableHref string

	SelectedDay      string // YYYY-MM-DD
	SelectedDayLabel string // "Thursday, December 10, 2026"
	SelectedSlotText string // summary text for selected slot/window
	Slots            []slotOption
	IsWindow         bool

	TimeZone      string
	TimeZoneLabel string
	ZoneGroups    []tz.Group
}

type pickerParams struct {
	BasePath      string
	ActionParam   string // optional query param value for "action"
	DayParam      string
	MonthParam    string
	SelectedStart string     // UTC RFC 3339
	Postal        string     // the visitor's checked postal code, carried in links
	Extra         url.Values // embed flag and prefilled details, carried in links
	Zone          string
	Loc           *time.Location
	TimeFormat    string
	Now           time.Time
}

// buildPicker builds the month grid and day slot options from open UTC slots.
func buildPicker(et *config.EventType, open []slots.Slot, p pickerParams) pickerView {
	pv := pickerView{
		BasePath:      p.BasePath,
		ExtraQuery:    p.ActionParam,
		IsWindow:      et.Kind == "window",
		TimeZone:      p.Zone,
		TimeZoneLabel: tz.Label(p.Zone),
		ZoneGroups:    tz.Groups(et.TimeZone, p.Zone),
	}

	// Group open slots by visitor-local date YYYY-MM-DD.
	byDay := make(map[string][]slots.Slot)
	var openDays []string
	for _, sl := range open {
		d := sl.Start.In(p.Loc).Format("2006-01-02")
		if _, exists := byDay[d]; !exists {
			openDays = append(openDays, d)
		}
		byDay[d] = append(byDay[d], sl)
	}
	sort.Strings(openDays)

	nowLoc := p.Now.In(p.Loc)
	todayStr := nowLoc.Format("2006-01-02")
	horizonEnd := p.Now.Add(time.Duration(et.HowFarAhead) * 24 * time.Hour).In(p.Loc)

	firstMonth := time.Date(nowLoc.Year(), nowLoc.Month(), 1, 0, 0, 0, 0, p.Loc)
	lastMonth := time.Date(horizonEnd.Year(), horizonEnd.Month(), 1, 0, 0, 0, 0, p.Loc)

	// Pick which month and day to display.
	selectedDay := ""
	if t, err := time.ParseInLocation("2006-01-02", p.DayParam, p.Loc); err == nil {
		selectedDay = t.Format("2006-01-02")
	}

	viewMonth := firstMonth
	if selectedDay != "" {
		if t, err := time.ParseInLocation("2006-01-02", selectedDay, p.Loc); err == nil {
			viewMonth = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, p.Loc)
		}
	} else if t, err := time.ParseInLocation("2006-01", p.MonthParam, p.Loc); err == nil {
		viewMonth = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, p.Loc)
	} else if len(openDays) > 0 {
		if t, err := time.ParseInLocation("2006-01-02", openDays[0], p.Loc); err == nil {
			viewMonth = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, p.Loc)
		}
	}

	if viewMonth.Before(firstMonth) {
		viewMonth = firstMonth
	}
	if viewMonth.After(lastMonth) {
		viewMonth = lastMonth
	}

	pv.MonthLabel = viewMonth.Format("January 2006")
	pv.MonthParam = viewMonth.Format("2006-01")

	prevMonth := viewMonth.AddDate(0, -1, 0)
	if !prevMonth.Before(firstMonth) {
		pv.PrevMonthHref = pickerURL(p, "", prevMonth.Format("2006-01"), "month")
	}
	nextMonth := viewMonth.AddDate(0, 1, 0)
	if !nextMonth.After(lastMonth) {
		pv.NextMonthHref = pickerURL(p, "", nextMonth.Format("2006-01"), "month")
	}

	// Default selectedDay to the first open day in viewMonth if none requested.
	monthPrefix := viewMonth.Format("2006-01-")
	for _, d := range openDays {
		if len(d) >= len(monthPrefix) && d[:len(monthPrefix)] == monthPrefix {
			pv.MonthHasOpen = true
			if selectedDay == "" {
				selectedDay = d
			}
			break
		}
	}

	// Build Monday-first calendar grid.
	leadBlanks := (int(viewMonth.Weekday()) + 6) % 7
	for range leadBlanks {
		pv.Days = append(pv.Days, dayCell{Blank: true})
	}
	daysInMonth := viewMonth.AddDate(0, 1, -1).Day()
	for d := 1; d <= daysInMonth; d++ {
		dt := time.Date(viewMonth.Year(), viewMonth.Month(), d, 0, 0, 0, 0, p.Loc)
		dateStr := dt.Format("2006-01-02")
		hasOpen := len(byDay[dateStr]) > 0
		isSel := dateStr == selectedDay
		isToday := dateStr == todayStr

		label := formatDateLong(dt)
		if isToday {
			label += ", today"
		}
		switch {
		case isSel:
			label += ", selected"
		case hasOpen:
			label += ", openings available"
		default:
			label += ", no openings"
		}

		cell := dayCell{
			Number:    d,
			Date:      dateStr,
			HasOpen:   hasOpen,
			Selected:  isSel,
			IsToday:   isToday,
			AriaLabel: label,
		}
		if hasOpen {
			cell.Href = pickerURL(p, dateStr, "", "slots")
		}
		pv.Days = append(pv.Days, cell)
	}

	// Empty-month next-available link.
	if !pv.MonthHasOpen && len(openDays) > 0 {
		nextDay := openDays[0]
		for _, d := range openDays {
			if d > viewMonth.AddDate(0, 1, -1).Format("2006-01-02") {
				nextDay = d
				break
			}
		}
		if t, err := time.ParseInLocation("2006-01-02", nextDay, p.Loc); err == nil {
			pv.NextAvailableText = formatDateLong(t)
			pv.NextAvailableHref = pickerURL(p, nextDay, "", "slots")
		}
	}

	// Populate slots for the selected day.
	if selectedDay != "" {
		pv.SelectedDay = selectedDay
		if t, err := time.ParseInLocation("2006-01-02", selectedDay, p.Loc); err == nil {
			pv.SelectedDayLabel = formatDateLong(t)
		}
		daySlots := byDay[selectedDay]
		for _, sl := range daySlots {
			st := sl.Start.In(p.Loc)
			en := sl.End.In(p.Loc)
			val := sl.Start.UTC().Format(time.RFC3339)
			opt := slotOption{
				Value:   val,
				Checked: val == p.SelectedStart,
			}
			if et.Kind == "window" {
				opt.Label = formatWindow(st, en, p.TimeFormat)
				if sl.CapacityLeft == 1 {
					opt.CapacityNote = "1 spot left"
				} else {
					opt.CapacityNote = fmt.Sprintf("%d spots left", sl.CapacityLeft)
				}
			} else {
				opt.Label = formatClock(st, p.TimeFormat)
			}
			if opt.Checked {
				pv.SelectedSlotText = opt.Label
			}
			pv.Slots = append(pv.Slots, opt)
		}
	}

	return pv
}

func pickerURL(p pickerParams, day, month, fragment string) string {
	q := url.Values{}
	for k, vs := range p.Extra {
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	if p.ActionParam != "" {
		q.Set("action", p.ActionParam)
	}
	if p.Postal != "" {
		q.Set("postal", p.Postal)
	}
	if day != "" {
		q.Set("day", day)
	}
	if month != "" {
		q.Set("month", month)
	}
	if p.Zone != "" {
		q.Set("tz", p.Zone)
	}
	u := p.BasePath
	if enc := q.Encode(); enc != "" {
		u += "?" + enc
	}
	if fragment != "" {
		u += "#" + fragment
	}
	return u
}
