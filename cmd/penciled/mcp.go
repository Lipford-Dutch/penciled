package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/mcp"
	"github.com/Lipford-Dutch/penciled/internal/ops"
)

const mcpUsage = `usage: penciled mcp [serve] [--scope read,book,admin]`

func cmdMCP(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return runMCP(ctx, gf, args, os.Stdin, stdout, stderr)
}

func runMCP(ctx context.Context, gf globalFlags, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var scopeFlag string
	fs := newFlagSet("mcp", &gf, stderr)
	fs.StringVar(&scopeFlag, "scope", ops.ScopeAdmin, "comma-separated scopes: read, book, admin")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) > 1 || (len(pos) == 1 && pos[0] != "serve") {
		fmt.Fprintln(stderr, mcpUsage)
		return exitUsage
	}
	scopes, err := ops.ParseScopes(scopeFlag)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: mcp: %v\n", err)
		return exitUsage
	}
	var nowFn func() time.Time
	if gf.now != "" {
		pinned, err := time.Parse(time.RFC3339, gf.now)
		if err != nil {
			fmt.Fprintf(stderr, "penciled: mcp: --now: %v\n", err)
			return exitUsage
		}
		nowFn = func() time.Time { return pinned }
	}

	svc, closeSvc, err := openService(ctx, gf.dataDir, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: mcp: %v\n", err)
		return exitError
	}
	defer closeSvc()

	logf := func(format string, args ...any) { fmt.Fprintf(stderr, format+"\n", args...) }
	srv := mcp.New(svc, mcp.Options{Now: nowFn, Logf: logf, Version: version})
	if err := srv.ServeStdio(ctx, ops.LocalCaller("stdio", scopes), stdin, stdout); err != nil {
		fmt.Fprintf(stderr, "penciled: mcp: %v\n", err)
		return exitError
	}
	return exitOK
}
