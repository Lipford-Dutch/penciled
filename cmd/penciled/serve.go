package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/admin"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/datalock"
	"github.com/Lipford-Dutch/penciled/internal/web"
	"github.com/Lipford-Dutch/penciled/internal/webhook"
)

func cmdServe(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&gf.dataDir, "data", gf.dataDir, "data folder")
	fs.StringVar(&gf.now, "now", gf.now, "pin the clock (RFC 3339)")
	var addrFlag string
	var restoreFlag, withApp bool
	fs.StringVar(&addrFlag, "addr", "", "listen address (host:port)")
	fs.BoolVar(&restoreFlag, "restore", false, "pause outbound calendar writes and emails on startup")
	fs.BoolVar(&withApp, "stop-with-app", false, "for the desktop app: stop when standard input closes")

	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, "usage: penciled serve [--addr <host:port>] [--restore]")
		return exitUsage
	}

	var nowFn func() time.Time
	if gf.now != "" {
		pinned, err := time.Parse(time.RFC3339, gf.now)
		if err != nil {
			fmt.Fprintf(stderr, "penciled: --now: %v\n", err)
			return exitUsage
		}
		nowFn = func() time.Time { return pinned }
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if withApp {
		ctx = untilClosed(ctx, os.Stdin, stderr)
	}

	if err := serveWithRestore(ctx, addrFlag, gf.dataDir, restoreFlag, nowFn, stderr, nil); err != nil {
		fmt.Fprintf(stderr, "penciled: serve: %v\n", err)
		return exitError
	}
	return exitOK
}

// untilClosed returns a context that ends when in does. The desktop app holds
// the other end of the pipe and never writes to it. The system closes that end
// when the app is gone, however it went, so its server never outlives it.
func untilClosed(ctx context.Context, in io.Reader, stderr io.Writer) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		_, _ = io.Copy(io.Discard, in)
		fmt.Fprintln(stderr, "penciled: the desktop app is gone; stopping")
		cancel()
	}()
	return ctx
}

// lockWait is how long serve waits for a server that is just stopping.
var lockWait = 5 * time.Second

// serveWithRestore starts the HTTP server on addrFlag (or [server] addr from config) and
// shuts down gracefully when ctx is cancelled.
func serveWithRestore(ctx context.Context, addrFlag, dataDir string, restoreFlag bool, nowFn func() time.Time, stderr io.Writer, onReady func(addr string)) error {
	dir := config.DataDir(dataDir)
	if err := ensureStarterConfig(dir, stderr); err != nil {
		return err
	}
	cfg, _, err := config.Load(dir)
	if err != nil {
		return err
	}
	addr := cfg.Server.Addr
	if addrFlag != "" {
		addr = addrFlag
	}

	// Before the database is opened, since that can update it.
	unlock, err := datalock.Take(dir, lockWait)
	switch {
	case errors.Is(err, datalock.ErrHeld):
		return fmt.Errorf("another penciled server is already using the data folder %s; stop that one first, or choose another folder with --data", dir)
	case err != nil:
		// Not worth refusing to start: it worked without a lock before.
		fmt.Fprintf(stderr, "penciled: the data folder %s cannot be locked (%v); make sure only one server uses it\n", dir, err)
	default:
		defer unlock()
	}

	svc, closeSvc, err := openService(ctx, dir, stderr)
	if err != nil {
		return err
	}
	defer closeSvc()

	logf := func(format string, args ...any) { fmt.Fprintf(stderr, format+"\n", args...) }
	// Sweep expired admin sessions at startup and hourly while running.
	sweepNow := func() time.Time {
		if nowFn != nil {
			return nowFn().UTC()
		}
		return time.Now().UTC()
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	// With no base_url, the public address follows the address actually
	// listened on (flag, PENCILED_ADDR or config), not the config default.
	defer config.SetListenAddr(dir, ln.Addr().String())()

	// Only serve reconciles the origin: it is the one process that runs with
	// the server's own environment.
	if _, _, err := reconcileOutbound(ctx, dir, svc.Store, sweepNow()); err != nil {
		return err
	}
	if restoreFlag || envBool(envRestore) {
		if _, err := svc.Store.PauseOutbound(ctx, "started in restore mode", sweepNow()); err != nil {
			return err
		}
	}
	if inst, err := svc.Store.InstanceState(ctx); err == nil && inst.OutboundPaused {
		logf("penciled: outbound delivery is paused (%s); resume it from the admin dashboard or run 'penciled outbound resume'", inst.OutboundPausedReason)
	}
	_ = svc.Store.DeleteExpiredAdminSessions(ctx, sweepNow())
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = svc.Store.DeleteExpiredAdminSessions(ctx, sweepNow())
			}
		}
	}()

	stopWebhooks := webhook.Start(ctx, svc.Store)
	defer stopWebhooks()

	// Deliver mail and Google Calendar write-backs asynchronously from a bounded
	// background worker so slow SMTP/Google never hits HTTP WriteTimeout.
	wakeDelivery, drainDelivery := startDeliveryWorker(svc, nowFn, logf)
	svc.AsyncNotify = true
	svc.WakeNotify = wakeDelivery

	// Always start the calendar sync loop (running an initial SyncOnce only
	// when calendars are already configured).
	triggerSync, stopCalendars := startCalendars(ctx, svc, nowFn, logf)
	defer func() {
		stopCalendars()
		drainDelivery()
	}()

	handler, adm, err := newWebServer(svc, web.Options{
		Now:  nowFn,
		Logf: logf,
	}, triggerSync)
	if err != nil {
		return err
	}

	httpSrv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	fmt.Fprintf(stderr, "penciled: listening on http://%s\n", ln.Addr().String())
	if !admin.HasPassword(dir) {
		// Setup always asks for a code. The owner's own is not repeated here;
		// one penciled made is shown, since this log is the only place it is.
		if strings.TrimSpace(os.Getenv("PENCILED_SETUP_CODE")) != "" {
			fmt.Fprintf(stderr, "penciled: admin setup is open at /admin/setup and requires PENCILED_SETUP_CODE\n")
		} else {
			fmt.Fprintf(stderr, "penciled: admin setup is open at /admin/setup; setup code: %s\n", adm.SetupCode())
		}
	}
	if onReady != nil {
		onReady(ln.Addr().String())
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
		return <-errCh
	}
}
