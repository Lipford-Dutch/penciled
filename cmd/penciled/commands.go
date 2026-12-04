package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
)

type jsonEventType struct {
	Slug                 string `json:"slug"`
	Name                 string `json:"name"`
	Kind                 string `json:"kind"`
	LengthMinutes        int    `json:"length_minutes"`
	StepMinutes          int    `json:"step_minutes,omitempty"`
	BufferBeforeMinutes  int    `json:"buffer_before_minutes"`
	BufferAfterMinutes   int    `json:"buffer_after_minutes"`
	MinimumNoticeMinutes int    `json:"minimum_notice_minutes"`
	HowFarAheadDays      int    `json:"how_far_ahead_days"`
	DailyCap             int    `json:"daily_cap"`
	TimeZone             string `json:"time_zone"`
	Enabled              bool   `json:"enabled"`
}

type jsonSlot struct {
	Start        string `json:"start"`
	End          string `json:"end"`
	Kind         string `json:"kind"`
	CapacityLeft int    `json:"capacity_left,omitempty"`
}

func cmdInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: penciled init <dir>")
		return exitUsage
	}
	if err := config.Init(pos[0]); err != nil {
		fmt.Fprintf(stderr, "penciled: init: %v\n", err)
		return exitError
	}
	fmt.Fprintf(stdout, "initialized %s\n", pos[0])
	return exitOK
}

func cmdCheck(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&gf.dataDir, "data", gf.dataDir, "data folder")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, "usage: penciled check [--data <dir>]")
		return exitUsage
	}
	_, types, err := config.Load(config.DataDir(gf.dataDir))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	fmt.Fprintf(stdout, "ok (%d event types)\n", len(types))
	return exitOK
}

func cmdTypes(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("types", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&gf.dataDir, "data", gf.dataDir, "data folder")
	fs.BoolVar(&gf.asJSON, "json", gf.asJSON, "JSON output")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, "usage: penciled types [--json]")
		return exitUsage
	}
	_, types, err := config.Load(config.DataDir(gf.dataDir))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if gf.asJSON {
		out := make([]jsonEventType, len(types))
		for i, et := range types {
			stepMins := 0
			if et.Kind == "exact" {
				stepMins = int(et.Step / time.Minute)
			}
			out[i] = jsonEventType{
				Slug:                 et.Slug,
				Name:                 et.Name,
				Kind:                 et.Kind,
				LengthMinutes:        int(et.Length / time.Minute),
				StepMinutes:          stepMins,
				BufferBeforeMinutes:  int(et.BufferBefore / time.Minute),
				BufferAfterMinutes:   int(et.BufferAfter / time.Minute),
				MinimumNoticeMinutes: int(et.MinimumNotice / time.Minute),
				HowFarAheadDays:      et.HowFarAhead,
				DailyCap:             et.DailyCap,
				TimeZone:             et.TimeZone,
				Enabled:              et.Enabled,
			}
		}
		return writeJSON(stdout, stderr, out)
	}

	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	for _, et := range types {
		status := ""
		if !et.Enabled {
			status = " [disabled]"
		}
		fmt.Fprintf(tw, "%s\t%s\t%dm\t%s\t%s%s\n",
			et.Slug, et.Kind, int(et.Length/time.Minute), et.TimeZone, et.Name, status)
	}
	_ = tw.Flush()
	return exitOK
}

func cmdSlots(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	var fromFlag, toFlag, nowFlag string
	fs := flag.NewFlagSet("slots", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&gf.dataDir, "data", gf.dataDir, "data folder")
	fs.BoolVar(&gf.asJSON, "json", gf.asJSON, "JSON output")
	fs.StringVar(&fromFlag, "from", "", "start date (YYYY-MM-DD)")
	fs.StringVar(&toFlag, "to", "", "end date (YYYY-MM-DD)")
	fs.StringVar(&nowFlag, "now", "", "override current clock (RFC3339, testing aid)")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: penciled slots <type> [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--json]")
		return exitUsage
	}

	now := time.Now().UTC()
	if nowFlag != "" {
		parsed, err := time.Parse(time.RFC3339, nowFlag)
		if err != nil {
			fmt.Fprintf(stderr, "penciled: slots: invalid --now %q (want RFC3339)\n", nowFlag)
			return exitUsage
		}
		now = parsed.UTC()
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

	open := slots.Open(et.SlotRules(), nil, nil, now, fromUTC, toUTC)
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
		ls := s.Start.In(et.Location)
		le := s.End.In(et.Location)
		// Across a DST change the two ends carry different abbreviations.
		end := le.Format("15:04")
		if le.Format("MST") != ls.Format("MST") {
			end = le.Format("15:04 MST")
		}
		line := fmt.Sprintf("%s %s %s to %s", ls.Format("2006-01-02"), ls.Format("15:04"), ls.Format("MST"), end)
		if s.Kind == slots.KindWindow {
			line += fmt.Sprintf(" (%d left)", s.CapacityLeft)
		}
		fmt.Fprintln(stdout, line)
	}
	return exitOK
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

func writeJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(stderr, "penciled: json: %v\n", err)
		return exitError
	}
	return exitOK
}
