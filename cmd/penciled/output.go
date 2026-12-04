package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// withService resolves the clock, opens the booking service and runs fn.
func withService(gf globalFlags, cmd string, stderr io.Writer,
	fn func(context.Context, *booking.Service, time.Time) int) int {
	now, err := gf.clock()
	if err != nil {
		fmt.Fprintf(stderr, "penciled: %s: %v\n", cmd, err)
		return exitUsage
	}
	ctx := context.Background()
	svc, done, err := openService(ctx, gf.dataDir, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: %s: %v\n", cmd, err)
		return exitError
	}
	defer done()
	return fn(ctx, svc, now)
}

// fail prints err and maps it to the exit codes of PLAN §6.
func fail(stderr io.Writer, cmd string, err error) int {
	fmt.Fprintf(stderr, "penciled: %s: %v\n", cmd, err)
	switch {
	case errors.Is(err, booking.ErrNotFound):
		return exitNotFound
	case errors.Is(err, booking.ErrSlotTaken):
		return exitTaken
	default:
		return exitError
	}
}

// parseID reads a positive booking id from pos[0] when len(pos) == n.
func parseID(pos []string, n int) (int64, bool) {
	if len(pos) != n {
		return 0, false
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	return id, err == nil && id > 0
}

// zones returns a lookup from event-type slug to its time zone, for showing
// bookings on the owner's wall clock. Unknown slugs fall back to UTC.
func zones(gf globalFlags) func(string) *time.Location {
	_, types, _ := config.Load(config.DataDir(gf.dataDir))
	m := map[string]*time.Location{}
	for _, et := range types {
		m[et.Slug] = et.Location
	}
	return func(slug string) *time.Location {
		if loc := m[slug]; loc != nil {
			return loc
		}
		return time.UTC
	}
}

// describe is the one-line text form of a booking.
func describe(b booking.Booking, zone func(string) *time.Location) string {
	s := fmt.Sprintf("%d: %s %s, %s <%s>", b.ID, b.EventType, localSpan(b.Start, b.End, zone(b.EventType)), b.Name, b.Email)
	if b.HasAddress() {
		s += ", " + b.Address()
	}
	return s
}
