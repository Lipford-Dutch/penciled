package main

import (
	"context"
	"fmt"
	"io"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

// openService builds the booking service for a data folder: the config and
// event-type files, the database, busy sources and notifiers. Every command
// that touches bookings goes through it. Calendar busy time, calendar
// write-back and mail each register here with one line.
func openService(ctx context.Context, dataDir string, stderr io.Writer) (*booking.Service, func(), error) {
	dir := config.DataDir(dataDir)
	st, err := store.Open(ctx, dir)
	if err != nil {
		return nil, nil, err
	}
	svc := &booking.Service{
		DataDir: dir,
		Store:   st,
		Logf:    func(format string, args ...any) { fmt.Fprintf(stderr, format+"\n", args...) },
	}
	// svc.Busy = append(svc.Busy, ...)           // calendar busy time
	svc.Notifiers = append(svc.Notifiers, mail.NewNotifier(dir, st))
	return svc, func() { st.Close() }, nil
}

// newWebServer builds the public HTTP handler and registers any health checks.
func newWebServer(svc *booking.Service, opts web.Options) (*web.Server, error) {
	srv, err := web.New(svc, opts)
	if err != nil {
		return nil, err
	}
	// srv.RegisterHealthCheck(...) // calendar sync, etc.
	return srv, nil
}
