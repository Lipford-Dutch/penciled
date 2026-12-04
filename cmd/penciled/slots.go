package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
)

type jsonSlot struct {
	Start        string `json:"start"`
	End          string `json:"end"`
	Kind         string `json:"kind"`
	CapacityLeft int    `json:"capacity_left,omitempty"`
}

func cmdSlots(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	var fromFlag, toFlag, postal string
	fs := newFlagSet("slots", &gf, stderr)
	fs.StringVar(&postal, "postal", "", "the visitor's postal code (visit types: area and travel)")
	fs.BoolVar(&gf.asJSON, "json", gf.asJSON, "JSON output")
	fs.StringVar(&fromFlag, "from", "", "start date (YYYY-MM-DD)")
	fs.StringVar(&toFlag, "to", "", "end date (YYYY-MM-DD)")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: penciled slots <type> [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--postal <code>] [--json]")
		return exitUsage
	}
	now, err := gf.clock()
	if err != nil {
		fmt.Fprintf(stderr, "penciled: slots: %v\n", err)
		return exitUsage
	}

	_, et, err := config.LoadType(config.DataDir(gf.dataDir), pos[0])
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			fmt.Fprintf(stderr, "penciled: slots: unknown event type %q\n", pos[0])
			return exitNotFound
		}
		fmt.Fprintln(stderr, err)
		return exitError
	}

	fromDate, toDate, err := resolveDateRange(fromFlag, toFlag, now.In(et.Location))
	if err != nil {
		fmt.Fprintf(stderr, "penciled: slots: %v\n", err)
		return exitUsage
	}
	fromUTC := time.Date(fromDate.Year(), fromDate.Month(), fromDate.Day(), 0, 0, 0, 0, et.Location).UTC()
	toUTC := time.Date(toDate.Year(), toDate.Month(), toDate.Day()+1, 0, 0, 0, 0, et.Location).UTC()

	ctx := context.Background()
	svc, done, err := openService(ctx, gf.dataDir, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: slots: %v\n", err)
		return exitError
	}
	defer done()
	open, err := svc.OpenFor(ctx, et.Slug, postal, fromUTC, toUTC, now)
	if err != nil {
		return fail(stderr, "slots", err)
	}
	if et.NeedsAddress && postal == "" {
		fmt.Fprintf(stderr, "penciled: slots: no --postal given, so travel uses the flat buffer (%d min)\n", int(et.TravelBuffer/time.Minute))
	}
	if gf.asJSON {
		out := make([]jsonSlot, len(open))
		for i, s := range open {
			out[i] = jsonSlot{
				Start:        s.Start.UTC().Format(time.RFC3339),
				End:          s.End.UTC().Format(time.RFC3339),
				Kind:         string(s.Kind),
				CapacityLeft: s.CapacityLeft,
			}
		}
		return writeJSON(stdout, stderr, out)
	}

	if len(open) == 0 {
		fmt.Fprintln(stdout, "(no open slots)")
		return exitOK
	}
	for _, s := range open {
		line := localSpan(s.Start, s.End, et.Location)
		if s.Kind == slots.KindWindow {
			line += fmt.Sprintf(" (%d left)", s.CapacityLeft)
		}
		fmt.Fprintln(stdout, line)
	}
	return exitOK
}

// localSpan formats [start, end) on the wall clock of loc. Across a DST
// change the two ends carry different abbreviations.
func localSpan(start, end time.Time, loc *time.Location) string {
	ls, le := start.In(loc), end.In(loc)
	e := le.Format("15:04")
	if le.Format("MST") != ls.Format("MST") {
		e = le.Format("15:04 MST")
	}
	return fmt.Sprintf("%s %s %s to %s", ls.Format("2006-01-02"), ls.Format("15:04"), ls.Format("MST"), e)
}

func resolveDateRange(fromFlag, toFlag string, nowLocal time.Time) (time.Time, time.Time, error) {
	today := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, time.UTC)
	fromDate := today
	if fromFlag != "" {
		d, err := time.Parse("2006-01-02", fromFlag)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid --from %q (want YYYY-MM-DD)", fromFlag)
		}
		fromDate = d
	}
	toDate := fromDate.AddDate(0, 0, 7)
	if toFlag != "" {
		d, err := time.Parse("2006-01-02", toFlag)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid --to %q (want YYYY-MM-DD)", toFlag)
		}
		toDate = d
	}
	if toDate.Before(fromDate) {
		return time.Time{}, time.Time{}, fmt.Errorf("--to (%s) is before --from (%s)", toDate.Format("2006-01-02"), fromDate.Format("2006-01-02"))
	}
	return fromDate, toDate, nil
}

// newFlagSet makes a subcommand flag set with --data and the --now clock
// override (a testing aid) bound to gf.
func newFlagSet(name string, gf *globalFlags, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&gf.dataDir, "data", gf.dataDir, "data folder")
	fs.StringVar(&gf.now, "now", gf.now, "override current clock (RFC3339, testing aid)")
	return fs
}

// clock returns the --now override, or the real time, in UTC.
func (gf globalFlags) clock() (time.Time, error) {
	if gf.now == "" {
		return time.Now().UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, gf.now)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid --now %q (want RFC3339)", gf.now)
	}
	return t.UTC(), nil
}
