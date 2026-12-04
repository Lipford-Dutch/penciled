package main

import (
	"context"
	"fmt"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

// firstSyncTimeout bounds the calendar sync serve runs before it listens.
const firstSyncTimeout = 30 * time.Second

// calendarsConfigured reports whether there is anything to sync.
func calendarsConfigured(cfg *config.Config) bool {
	return len(cfg.Calendar.Sources()) > 0 || cfg.Calendar.Google != nil
}

// startCalendars syncs every calendar once (at most 30 seconds; a failure
// is logged and serve starts anyway, since a never-synced source already
// offers nothing), then keeps syncing in the background until ctx is done.
// The returned stop waits for the background loop to end. With no
// calendars configured it does nothing.
func startCalendars(ctx context.Context, svc *booking.Service, nowFn func() time.Time, logf func(string, ...any)) (stop func()) {
	cfg, err := config.LoadConfig(svc.DataDir)
	if err != nil || !calendarsConfigured(cfg) {
		return func() {}
	}
	s := &calendar.Syncer{DataDir: svc.DataDir, Store: svc.Store, Endpoints: googleEndpoints, Now: nowFn, Logf: logf}
	first, cancelFirst := context.WithTimeout(ctx, firstSyncTimeout)
	if err := s.SyncOnce(first); err != nil {
		logf("penciled: calendar sync: %v", err)
	}
	cancelFirst()
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.Loop(loopCtx)
	}()
	return func() { cancel(); <-done }
}

// registerCalendarChecks adds one /healthz check per calendar source and one
// for calendar writes, with the sentences `penciled check` prints. A source
// that has never synced is unavailable (nothing can be booked); one that is
// failing is degraded (older busy time is in use).
func registerCalendarChecks(srv *web.Server, svc *booking.Service, nowFn func() time.Time) {
	cfg, err := config.LoadConfig(svc.DataDir)
	if err != nil || !calendarsConfigured(cfg) {
		return
	}
	now := func() time.Time {
		if nowFn != nil {
			return nowFn().UTC()
		}
		return time.Now().UTC()
	}
	for _, src := range cfg.Calendar.Sources() {
		name := "calendar " + src
		srv.RegisterStatusCheck(func() (string, string, string) {
			state, found, err := sourceState(svc, src)
			switch {
			case err != nil:
				return name, web.HealthUnavailable, err.Error()
			case !found:
				return name, web.HealthOK, "no longer in config.toml"
			}
			switch state.Status {
			case calendar.StatusOK:
				return name, web.HealthOK, state.Describe(now())
			case calendar.StatusFailing:
				return name, web.HealthDegraded, state.Describe(now())
			}
			return name, web.HealthUnavailable, state.Describe(now())
		})
	}
	if cfg.Calendar.Google != nil {
		srv.RegisterStatusCheck(func() (string, string, string) {
			pending, err := calendar.PendingWrites(context.Background(), svc.Store)
			if err != nil {
				return "calendar write-back", web.HealthDegraded, err.Error()
			}
			if len(pending) > 0 {
				return "calendar write-back", web.HealthDegraded, pendingSentence(pending)
			}
			return "calendar write-back", web.HealthOK, ""
		})
	}
}

// sourceState is the current state of one source; found is false once the
// source has been removed from the config (it then blocks nothing).
func sourceState(svc *booking.Service, src string) (calendar.SourceState, bool, error) {
	cfg, err := config.LoadConfig(svc.DataDir)
	if err != nil {
		return calendar.SourceState{}, false, err
	}
	states, err := calendar.States(context.Background(), cfg, svc.Store)
	if err != nil {
		return calendar.SourceState{}, false, err
	}
	for _, s := range states {
		if s.Source == src {
			return s, true, nil
		}
	}
	return calendar.SourceState{}, false, nil
}

// pendingSentence describes calendar writes still to do.
func pendingSentence(pending []store.CalendarEvent) string {
	return fmt.Sprintf("%d booking(s) waiting to be written; last error: %s",
		len(pending), pending[len(pending)-1].LastError)
}
