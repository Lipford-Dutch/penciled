package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// jsonDay is `penciled day --json`.
type jsonDay struct {
	Date     string       `json:"date"`
	TimeZone string       `json:"time_zone"`
	Jobs     []jsonDayJob `json:"jobs"`
}

type jsonDayJob struct {
	ID            int64        `json:"id"`
	EventType     string       `json:"event_type"`
	EventName     string       `json:"event_name"`
	Kind          string       `json:"kind"`
	Start         string       `json:"start"`
	End           string       `json:"end"`
	LengthMinutes int          `json:"length_minutes"`
	Name          string       `json:"name"`
	Email         string       `json:"email"`
	Phone         string       `json:"phone"`
	Street        string       `json:"street"`
	City          string       `json:"city"`
	PostalCode    string       `json:"postal_code"`
	Zone          string       `json:"zone"`
	CrewSlug      string       `json:"crew_slug,omitempty"`
	Note          string       `json:"note"`
	TravelMinutes int          `json:"travel_minutes"` // from the previous job
	TravelSource  string       `json:"travel_source"`  // none, zone_table or flat_buffer
	Answers       []jsonAnswer `json:"answers,omitempty"`
}

func cmdDay(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("day", &gf, stderr)
	fs.BoolVar(&gf.asJSON, "json", gf.asJSON, "JSON output")
	var crew string
	fs.StringVar(&crew, "crew", "", "filter to one crew slug")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) > 1 {
		fmt.Fprintln(stderr, "usage: penciled day [<YYYY-MM-DD>] [--crew <slug>] [--json]")
		return exitUsage
	}
	date := ""
	if len(pos) == 1 {
		date = pos[0]
	}
	if _, err := time.Parse("2006-01-02", date); date != "" && err != nil {
		fmt.Fprintf(stderr, "penciled: day: invalid date %q (want YYYY-MM-DD)\n", date)
		return exitUsage
	}
	return withService(gf, "day", stderr, func(ctx context.Context, svc *booking.Service, now time.Time) int {
		sheet, err := svc.DayForCrew(ctx, date, crew, now)
		var ve *booking.ValidationError
		if errors.As(err, &ve) {
			fmt.Fprintf(stderr, "penciled: day: %v\n", err)
			return exitUsage
		}
		if err != nil {
			return fail(stderr, "day", err)
		}
		if gf.asJSON {
			return writeJSON(stdout, stderr, dayJSON(sheet))
		}
		printDay(stdout, sheet)
		return exitOK
	})
}

func dayJSON(sheet booking.DaySheet) jsonDay {
	f := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	out := jsonDay{Date: sheet.Date.Format("2006-01-02"), TimeZone: sheet.Location.String(), Jobs: []jsonDayJob{}}
	for _, j := range sheet.Jobs {
		out.Jobs = append(out.Jobs, jsonDayJob{
			ID: j.ID, EventType: j.EventType, EventName: j.EventName, Kind: j.Kind,
			Start: f(j.Start), End: f(j.End), LengthMinutes: int(j.Length / time.Minute),
			Name: j.Name, Email: j.Email, Phone: j.Phone, Street: j.Street, City: j.City, PostalCode: j.PostalCode,
			Zone: j.Zone, CrewSlug: j.CrewSlug, Note: j.Note, TravelMinutes: int(j.Travel / time.Minute), TravelSource: j.TravelSource,
			Answers: answersJSON(j.Answers),
		})
	}
	return out
}

// printDay writes the day sheet as text, with the same order and travel
// lines as the page.
func printDay(w io.Writer, sheet booking.DaySheet) {
	fmt.Fprintf(w, "%s %s (%s)\n", sheet.Date.Format("Monday"), sheet.Date.Format("2006-01-02"), sheet.Location)
	if len(sheet.Jobs) == 0 {
		fmt.Fprintln(w, "(no jobs)")
		return
	}
	for _, j := range sheet.Jobs {
		if j.TravelSource != booking.TravelNone {
			src := "flat buffer"
			if j.TravelSource == booking.TravelTable {
				src = "zone table"
			}
			fmt.Fprintf(w, "    travel %d min (%s)\n", int(j.Travel/time.Minute), src)
		}
		st, en := j.Start.In(sheet.Location), j.End.In(sheet.Location)
		fmtTime := func(t time.Time) string {
			if sheet.TimeFormat == config.TimeFormat12h {
				return config.FormatClock(t, config.TimeFormat12h)
			}
			return t.Format("15:04")
		}
		when := fmtTime(st) + " to " + fmtTime(en)
		if j.Kind != "window" {
			when = fmtTime(st)
		}
		fmt.Fprintf(w, "%-14s  %s  %s <%s>\n", when, j.EventName, j.Name, j.Email)
		if j.Phone != "" {
			fmt.Fprintf(w, "                %s\n", j.Phone)
		}
		if j.HasAddress() {
			fmt.Fprintf(w, "                %s\n", j.Address())
		}
		if j.Note != "" {
			fmt.Fprintf(w, "                Note: %s\n", j.Note)
		}
		for _, a := range j.Answers {
			fmt.Fprintf(w, "                %s: %s\n", a.Label, a.Value)
		}
	}
}
