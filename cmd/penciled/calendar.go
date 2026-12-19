package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// googleEndpoints are the Google addresses used; tests point them at a fake.
var googleEndpoints = calendar.GoogleEndpoints

// caldavHTTP is the CalDAV HTTP client; nil means the default (tests may
// replace it).
var caldavHTTP *http.Client

// openBrowser tries to open u in the desktop browser; failure is fine, the
// address is printed too. Tests replace it.
var openBrowser = func(u string) {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	_ = exec.Command(name, u).Start()
}

func cmdSync(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("sync", &gf, stderr)
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, "usage: penciled sync")
		return exitUsage
	}
	now, err := gf.clock()
	if err != nil {
		fmt.Fprintf(stderr, "penciled: sync: %v\n", err)
		return exitUsage
	}
	dir := config.DataDir(gf.dataDir)
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if !cfg.Calendar.Configured() {
		fmt.Fprintln(stdout, "no calendars configured")
		return exitOK
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dir)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: sync: %v\n", err)
		return exitError
	}
	defer st.Close()
	if _, _, err := reconcileOutbound(ctx, dir, st, now); err != nil {
		fmt.Fprintf(stderr, "penciled: sync: %v\n", err)
		return exitError
	}
	s := &calendar.Syncer{DataDir: dir, Store: st, Endpoints: googleEndpoints, CalDAV: caldavHTTP, Now: func() time.Time { return now }}
	syncErr := s.SyncOnce(ctx)
	if _, err := reportCalendars(ctx, cfg, st, now, stdout); err != nil {
		fmt.Fprintf(stderr, "penciled: sync: %v\n", err)
		return exitError
	}
	if inst, err := st.InstanceState(ctx); err == nil && inst.OutboundPaused {
		fmt.Fprintf(stdout, "outbound: paused (%s); calendar write-back held\n", inst.OutboundPausedReason)
	}
	if syncErr != nil {
		fmt.Fprintf(stderr, "penciled: sync: %v\n", syncErr)
		return exitError
	}
	return exitOK
}

// reportCalendars prints one line per source and one for waiting calendar
// writes, and reports whether all is well.
func reportCalendars(ctx context.Context, cfg *config.Config, st *store.Store, now time.Time, out io.Writer) (bool, error) {
	states, err := calendar.States(ctx, cfg, st)
	if err != nil {
		return false, err
	}
	healthy := true
	for _, s := range states {
		fmt.Fprintf(out, "calendar %s: %s\n", s.Source, s.Describe(now))
		healthy = healthy && s.Status == calendar.StatusOK
	}
	pending, err := calendar.PendingWrites(ctx, st)
	if err != nil {
		return false, err
	}
	if len(pending) > 0 {
		fmt.Fprintf(out, "calendar write-back: %s\n", pendingSentence(pending))
		healthy = false
	}
	return healthy, nil
}

// checkCalendars is the calendar part of `penciled check`. It opens the
// database only when calendars are configured.
func checkCalendars(dir string, cfg *config.Config, now time.Time, stdout io.Writer) (bool, error) {
	g := cfg.Calendar.Google
	if !cfg.Calendar.Configured() {
		return true, nil
	}
	healthy := true
	for _, d := range cfg.Calendar.CalDAV {
		if _, err := d.Password(dir); err != nil {
			fmt.Fprintf(stdout, "calendar caldav:%s: calendar.caldav.%v\n", d.Name, err)
			healthy = false
		}
	}
	if g != nil {
		switch _, err := g.ClientSecret(dir); {
		case err != nil:
			fmt.Fprintf(stdout, "calendar google: calendar.google.%v\n", err)
			healthy = false
		case !calendar.Connected(dir):
			fmt.Fprintf(stdout, "calendar google: %v\n", calendar.ErrNotConnected)
			healthy = false
		}
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dir)
	if err != nil {
		return false, err
	}
	defer st.Close()
	ok, err := reportCalendars(ctx, cfg, st, now, stdout)
	return healthy && ok, err
}

func cmdConnect(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	var disconnect, noBrowser bool
	fs := newFlagSet("connect", &gf, stderr)
	fs.BoolVar(&disconnect, "disconnect", false, "delete the stored Google token")
	fs.BoolVar(&noBrowser, "no-browser", false, "only print the sign-in address")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 1 || pos[0] != "google" {
		fmt.Fprintln(stderr, "usage: penciled connect google [--disconnect] [--no-browser]")
		return exitUsage
	}
	dir := config.DataDir(gf.dataDir)
	if disconnect {
		if err := calendar.DeleteToken(dir); err != nil {
			fmt.Fprintf(stderr, "penciled: connect: %v\n", err)
			return exitError
		}
		fmt.Fprintln(stdout, "disconnected Google: the stored token is deleted. To also withdraw penciled's access, remove it at https://myaccount.google.com/permissions")
		return exitOK
	}
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if cfg.Calendar.Google == nil {
		fmt.Fprintln(stderr, "penciled: connect: add [calendar.google] to config.toml first; see docs/google-calendar.md")
		return exitError
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	open := openBrowser
	if noBrowser {
		open = nil
	}
	if err := calendar.Connect(ctx, dir, cfg.Calendar.Google, googleEndpoints, stdout, open); err != nil {
		fmt.Fprintf(stderr, "penciled: connect: %v\n", err)
		return exitError
	}
	fmt.Fprintln(stdout, "connected to Google")
	g, err := calendar.OpenGoogle(dir, cfg.Calendar.Google, googleEndpoints)
	if err == nil {
		var cals []calendar.CalendarInfo
		if cals, err = g.Calendars(ctx); err == nil {
			fmt.Fprintln(stdout, "calendars you can name in [calendar.google] busy and write:")
			for _, c := range cals {
				primary := ""
				if c.Primary {
					primary = " (primary)"
				}
				fmt.Fprintf(stdout, "  %s  %s%s\n", c.ID, c.Summary, primary)
			}
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "penciled: connect: signed in, but listing calendars failed: %v\n", err)
	}
	return exitOK
}

const caldavUsage = "usage: penciled caldav test [<name>]"

// cmdCalDAV is `penciled caldav test`: a PROPFIND on each configured CalDAV
// calendar (or the one named). When an address is not a calendar it lists
// the calendars of that account, to copy one into config.toml.
func cmdCalDAV(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("caldav", &gf, stderr)
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) < 1 || len(pos) > 2 || pos[0] != "test" {
		fmt.Fprintln(stderr, caldavUsage)
		return exitUsage
	}
	dir := config.DataDir(gf.dataDir)
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	srcs := cfg.Calendar.CalDAV
	if len(pos) == 2 {
		d := cfg.Calendar.CalDAVByName(pos[1])
		if d == nil {
			fmt.Fprintf(stderr, "penciled: caldav: no [[calendar.caldav]] named %q\n", pos[1])
			return exitError
		}
		srcs = []config.CalDAV{*d}
	}
	if len(srcs) == 0 {
		fmt.Fprintln(stdout, "no CalDAV calendars configured")
		return exitOK
	}
	ctx := context.Background()
	code := exitOK
	for i := range srcs {
		d := &srcs[i]
		c, err := calendar.OpenCalDAV(dir, d, caldavHTTP)
		if err != nil {
			fmt.Fprintf(stdout, "caldav %s: %v\n", d.Name, err)
			code = exitError
			continue
		}
		name, err := c.Check(ctx)
		switch {
		case err == nil:
			if name == "" {
				name = "(no name)"
			}
			fmt.Fprintf(stdout, "caldav %s: ok, calendar %q\n", d.Name, name)
		case errors.Is(err, calendar.ErrNotCalendar):
			code = exitError
			cals, derr := c.Discover(ctx)
			if derr != nil {
				fmt.Fprintf(stdout, "caldav %s: %v; finding the account's calendars failed: %v\n", d.Name, err, derr)
				continue
			}
			fmt.Fprintf(stdout, "caldav %s: not a calendar; put one of these addresses in url:\n", d.Name)
			for _, cal := range cals {
				fmt.Fprintf(stdout, "  %s  %s\n", cal.URL, cal.Name)
			}
		default:
			fmt.Fprintf(stdout, "caldav %s: %v\n", d.Name, err)
			code = exitError
		}
	}
	return code
}
