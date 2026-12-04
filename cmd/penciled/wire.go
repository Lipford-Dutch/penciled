package main

import (
	"context"
	"fmt"
	"io"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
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
	// svc.Notifiers = append(svc.Notifiers, ...) // calendar write-back, mail
	return svc, func() { st.Close() }, nil
}
