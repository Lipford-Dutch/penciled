package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func cmdMail(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mail", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&gf.dataDir, "data", gf.dataDir, "data folder")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) < 1 || pos[0] != "test" || len(pos) > 2 {
		fmt.Fprintln(stderr, "usage: penciled mail test [<address>]")
		return exitUsage
	}

	dir := config.DataDir(gf.dataDir)
	cfg, _, err := config.Load(dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if cfg.Mail == nil {
		fmt.Fprintln(stderr, "penciled: mail test: mail is not configured")
		return exitError
	}

	to := cfg.Mail.OwnerTo
	if len(pos) == 2 {
		raw := strings.TrimSpace(pos[1])
		if strings.ContainsAny(raw, "\r\n\x00") {
			fmt.Fprintf(stderr, "penciled: mail test: invalid address %q\n", raw)
			return exitUsage
		}
		parsed, err := netmail.ParseAddress(raw)
		if err != nil {
			fmt.Fprintf(stderr, "penciled: mail test: invalid address %q: %v\n", raw, err)
			return exitUsage
		}
		to = *parsed
	}

	ctx := context.Background()
	st, err := store.Open(ctx, dir)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: mail test: %v\n", err)
		return exitError
	}
	defer st.Close()
	inst, _, err := reconcileOutbound(ctx, dir, st, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "penciled: mail test: %v\n", err)
		return exitError
	}
	if inst.OutboundPaused {
		fmt.Fprintf(stderr, "penciled: mail test: outbound delivery is paused (%s); run 'penciled outbound resume' to re-enable\n", inst.OutboundPausedReason)
		return exitError
	}

	password, err := cfg.Mail.Password(dir)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: mail test: %v\n", err)
		return exitError
	}
	if err := mail.SendTest(ctx, cfg, password, to, time.Now()); err != nil {
		fmt.Fprintf(stderr, "penciled: mail test: %v\n", err)
		return exitError
	}
	fmt.Fprintf(stdout, "sent test mail to %s\n", to.Address)
	return exitOK
}
