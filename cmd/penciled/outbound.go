package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// envRestore pauses outbound delivery on `penciled serve` startup when set to
// a truthy value ("1", "true", "yes"). Useful for same-origin restores.
const envRestore = "PENCILED_RESTORE"

const outboundUsage = `usage: penciled outbound status [--json]
       penciled outbound pause [--reason <text>] [--json]
       penciled outbound resume [--json]`

type jsonOutboundStatus struct {
	InstanceID            string `json:"instance_id"`
	OutboundPaused        bool   `json:"outbound_paused"`
	PausedReason          string `json:"paused_reason,omitempty"`
	PausedAt              string `json:"paused_at,omitempty"`
	PersistedOrigin       string `json:"persisted_origin,omitempty"`
	ConfiguredOrigin      string `json:"configured_origin,omitempty"`
	PendingMail           int    `json:"pending_mail"`
	PendingCalendarWrites int    `json:"pending_calendar_writes"`
}

func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// reconcileOutbound compares the configured base_url origin against the
// persisted origin in st and auto-pauses outbound delivery if it changed.
// Only `penciled serve` calls it: every other command runs with whatever
// environment the shell has, which may not be the server's, so they only
// read instance_state. When config.toml cannot be loaded yet, it returns the
// current stored state.
func reconcileOutbound(ctx context.Context, dir string, st *store.Store, now time.Time) (store.InstanceState, bool, error) {
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		inst, ierr := st.InstanceState(ctx)
		return inst, false, ierr
	}
	return st.ReconcileOrigin(ctx, cfg.Server.BaseURL, now)
}

func outboundSnapshot(ctx context.Context, dir string, st *store.Store, inst store.InstanceState) (jsonOutboundStatus, error) {
	configuredOrigin := ""
	if cfg, err := config.LoadConfig(dir); err == nil {
		configuredOrigin = store.NormalizeOrigin(cfg.Server.BaseURL)
	}
	pendingMail, err := st.PendingMailCount(ctx)
	if err != nil {
		return jsonOutboundStatus{}, err
	}
	pendingCal, err := calendar.PendingWrites(ctx, st)
	if err != nil {
		return jsonOutboundStatus{}, err
	}
	pausedAt := ""
	if !inst.OutboundPausedAt.IsZero() {
		pausedAt = inst.OutboundPausedAt.UTC().Format(time.RFC3339)
	}
	return jsonOutboundStatus{
		InstanceID:            inst.InstanceID,
		OutboundPaused:        inst.OutboundPaused,
		PausedReason:          inst.OutboundPausedReason,
		PausedAt:              pausedAt,
		PersistedOrigin:       inst.LastOrigin,
		ConfiguredOrigin:      configuredOrigin,
		PendingMail:           pendingMail,
		PendingCalendarWrites: len(pendingCal),
	}, nil
}

func printOutboundStatus(stdout io.Writer, snap jsonOutboundStatus) {
	state := "active"
	if snap.OutboundPaused {
		state = "paused"
	}
	fmt.Fprintf(stdout, "instance_id: %s\n", snap.InstanceID)
	fmt.Fprintf(stdout, "outbound: %s\n", state)
	if snap.OutboundPaused {
		if snap.PausedReason != "" {
			fmt.Fprintf(stdout, "reason: %s\n", snap.PausedReason)
		}
		if snap.PausedAt != "" {
			fmt.Fprintf(stdout, "paused_at: %s\n", snap.PausedAt)
		}
	}
	if snap.PersistedOrigin != "" {
		fmt.Fprintf(stdout, "persisted_origin: %s\n", snap.PersistedOrigin)
	}
	if snap.ConfiguredOrigin != "" {
		fmt.Fprintf(stdout, "configured_origin: %s\n", snap.ConfiguredOrigin)
	}
	fmt.Fprintf(stdout, "pending_mail: %d\n", snap.PendingMail)
	fmt.Fprintf(stdout, "pending_calendar_writes: %d\n", snap.PendingCalendarWrites)
}

func cmdOutbound(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, outboundUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	var reason string
	fs := newFlagSet("outbound "+sub, &gf, stderr)
	fs.BoolVar(&gf.asJSON, "json", gf.asJSON, "JSON output")
	if sub == "pause" {
		fs.StringVar(&reason, "reason", "", "why outbound delivery is paused")
	}
	pos, err := parseInterspersed(fs, rest)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, outboundUsage)
		return exitUsage
	}
	now, err := gf.clock()
	if err != nil {
		fmt.Fprintf(stderr, "penciled: outbound: %v\n", err)
		return exitUsage
	}

	dir := config.DataDir(gf.dataDir)
	ctx := context.Background()

	fail := func(err error) int {
		fmt.Fprintf(stderr, "penciled: outbound %s: %v\n", sub, err)
		return exitError
	}
	var baseURL string
	switch sub {
	case "status", "pause":
	case "resume":
		// Refuse invalid config before opening or creating the database.
		cfg, err := config.LoadConfig(dir)
		if err != nil {
			return fail(err)
		}
		baseURL = cfg.Server.BaseURL
	default:
		fmt.Fprintln(stderr, outboundUsage)
		return exitUsage
	}
	st, err := store.Open(ctx, dir)
	if err != nil {
		return fail(err)
	}
	defer st.Close()

	var inst store.InstanceState
	switch sub {
	case "status":
		inst, err = st.InstanceState(ctx)
	case "pause":
		inst, err = st.PauseOutbound(ctx, reason, now)
	case "resume":
		inst, err = st.ResumeOutbound(ctx, baseURL, now)
	}
	if err != nil {
		return fail(err)
	}
	snap, err := outboundSnapshot(ctx, dir, st, inst)
	if err != nil {
		return fail(err)
	}
	if gf.asJSON {
		return writeJSON(stdout, stderr, snap)
	}
	printOutboundStatus(stdout, snap)
	return exitOK
}
