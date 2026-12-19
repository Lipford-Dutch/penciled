package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

type jsonEventType struct {
	Slug                 string         `json:"slug"`
	Name                 string         `json:"name"`
	Description          string         `json:"description,omitempty"`
	Kind                 string         `json:"kind"`
	LengthMinutes        int            `json:"length_minutes"`
	StepMinutes          int            `json:"step_minutes,omitempty"`
	BufferBeforeMinutes  int            `json:"buffer_before_minutes"`
	BufferAfterMinutes   int            `json:"buffer_after_minutes"`
	MinimumNoticeMinutes int            `json:"minimum_notice_minutes"`
	HowFarAheadDays      int            `json:"how_far_ahead_days"`
	CancelCutoffMinutes  int            `json:"cancel_cutoff_minutes,omitempty"`
	DailyCap             int            `json:"daily_cap"`
	TimeZone             string         `json:"time_zone"`
	Enabled              bool           `json:"enabled"`
	ReminderMinutes      []int          `json:"reminder_minutes,omitempty"`
	Questions            []jsonQuestion `json:"questions,omitempty"`
}

// jsonQuestion is one intake question in types --json output.
type jsonQuestion struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Required bool     `json:"required"`
	Options  []string `json:"options,omitempty"`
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
	fs := newFlagSet("check", &gf, stderr)
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, "usage: penciled check [--data <dir>]")
		return exitUsage
	}
	now, err := gf.clock()
	if err != nil {
		fmt.Fprintf(stderr, "penciled: check: %v\n", err)
		return exitUsage
	}
	dir := config.DataDir(gf.dataDir)
	cfg, types, err := config.Load(dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	fmt.Fprintf(stdout, "ok (%d event types)\n", len(types))
	calendarsOK, err := checkCalendars(dir, cfg, now, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: check: %v\n", err)
		return exitError
	}
	mailOK := checkMail(dir, cfg, stdout, stderr)
	if _, serr := os.Stat(filepath.Join(dir, store.FileName)); serr == nil {
		ctx := context.Background()
		if st, oerr := store.Open(ctx, dir); oerr == nil {
			defer st.Close()
			if inst, _, rerr := reconcileOutbound(ctx, dir, st, now); rerr == nil && inst.OutboundPaused {
				fmt.Fprintf(stdout, "outbound: paused (%s); run 'penciled outbound resume' to re-enable\n", inst.OutboundPausedReason)
			}
		}
	}
	if !calendarsOK {
		fmt.Fprintln(stderr, "penciled: check: calendar problems (see above)")
	}
	if !calendarsOK || !mailOK {
		return exitError
	}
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
				Description:          et.Description,
				Kind:                 et.Kind,
				LengthMinutes:        int(et.Length / time.Minute),
				StepMinutes:          stepMins,
				BufferBeforeMinutes:  int(et.BufferBefore / time.Minute),
				BufferAfterMinutes:   int(et.BufferAfter / time.Minute),
				MinimumNoticeMinutes: int(et.MinimumNotice / time.Minute),
				HowFarAheadDays:      et.HowFarAhead,
				CancelCutoffMinutes:  int(et.CancelCutoff / time.Minute),
				DailyCap:             et.DailyCap,
				TimeZone:             et.TimeZone,
				Enabled:              et.Enabled,
			}
			for _, d := range et.Reminders {
				out[i].ReminderMinutes = append(out[i].ReminderMinutes, int(d/time.Minute))
			}
			for _, q := range et.Questions {
				out[i].Questions = append(out[i].Questions, jsonQuestion{ID: q.ID, Label: q.Label, Kind: q.Kind, Required: q.Required, Options: q.Options})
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

func writeJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(stderr, "penciled: json: %v\n", err)
		return exitError
	}
	return exitOK
}

// checkMail is the mail part of `penciled check`: one line on stdout, or the
// problem on stderr and false.
func checkMail(dir string, cfg *config.Config, stdout, stderr io.Writer) bool {
	if cfg.Mail == nil {
		fmt.Fprintln(stdout, "mail: not configured")
		return true
	}
	password, err := cfg.Mail.Password(dir)
	if err != nil {
		fmt.Fprintf(stderr, "mail: %v\n", err)
		return false
	}
	sender := &mail.Sender{Config: cfg.Mail, Password: password}
	if err := sender.Check(context.Background()); err != nil {
		fmt.Fprintf(stderr, "mail: %v\n", err)
		return false
	}
	if !cfg.Mail.HasAuth() {
		fmt.Fprintln(stdout, "mail: ok (no authentication)")
		return true
	}
	fmt.Fprintln(stdout, "mail: ok")
	return true
}
