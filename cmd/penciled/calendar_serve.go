package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

// firstSyncTimeout bounds the calendar sync serve runs before it listens.
const firstSyncTimeout = 30 * time.Second

// deliveryDrainTimeout is how long serve goes on starting queued mail and
// calendar write-backs when shutting down. A mail that has been started is
// finished, which takes up to 30 seconds more if the mail server does not
// answer. Cutting it would send it again after the next start.
var deliveryDrainTimeout = 5 * time.Second

// startCalendars always starts the background sync loop so calendars added
// after serve starts (via /admin/calendars or config edits) sync immediately
// on Trigger or on the next refresh tick. When calendars are already configured
// at startup, it also runs one bounded SyncOnce before returning.
func startCalendars(ctx context.Context, svc *booking.Service, nowFn func() time.Time, logf func(string, ...any)) (trigger func(), stop func()) {
	s := &calendar.Syncer{DataDir: svc.DataDir, Store: svc.Store, Endpoints: googleEndpoints, Now: nowFn, Logf: logf}
	if cfg, err := config.LoadConfig(svc.DataDir); err == nil && cfg.Calendar.Configured() {
		first, cancelFirst := context.WithTimeout(ctx, firstSyncTimeout)
		if err := s.SyncOnce(first); err != nil {
			logf("penciled: calendar sync: %v", err)
		}
		cancelFirst()
	}
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.Loop(loopCtx)
	}()
	return s.Trigger, func() { cancel(); <-done }
}

// startDeliveryWorker runs a bounded background worker that processes queued
// mail_outbox jobs, due mail_reminders and calendar_events write-back jobs
// asynchronously, retrying on failure and draining cleanly on shutdown.
func startDeliveryWorker(svc *booking.Service, nowFn func() time.Time, logf func(string, ...any)) (wake func(), drain func()) {
	wakeCh := make(chan struct{}, 1)
	stopCh := make(chan struct{})
	done := make(chan struct{})
	base, cancelBase := context.WithCancel(context.Background())

	mn := &mail.Notifier{DataDir: svc.DataDir, Store: svc.Store, Clock: nowFn}
	cw := calendar.NewWriter(svc.DataDir, svc.Store, googleEndpoints)
	cw.Now = nowFn

	runOnce := func(ctx context.Context) {
		// Write pending calendar events before sending mail so a Google Meet
		// link created for a new booking is already stored when confirmation
		// goes out.
		if cfg, err := config.LoadConfig(svc.DataDir); err == nil && (cfg.Calendar.Google != nil || cfg.Calendar.WritesBack()) {
			if _, err := cw.Retry(ctx); err != nil && ctx.Err() == nil {
				logf("penciled: calendar write-back: %v", err)
			}
		}
		if ctx.Err() != nil {
			return // out of time; the queue waits for the next round
		}
		if _, err := mn.ProcessPending(ctx, 20); err != nil && !errors.Is(err, context.Canceled) {
			logf("penciled: mail delivery: %v", err)
		}
		if ctx.Err() != nil {
			return
		}
		if _, err := mn.ProcessReminders(ctx, 20); err != nil && !errors.Is(err, context.Canceled) {
			logf("penciled: reminder mail: %v", err)
		}
	}

	go func() {
		defer close(done)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		// Drain anything left pending from a previous run.
		initCtx, cancelInit := context.WithTimeout(base, 30*time.Second)
		runOnce(initCtx)
		cancelInit()

		for {
			select {
			case <-stopCh:
				runOnce(base)
				return
			case <-wakeCh:
				workCtx, cancelWork := context.WithTimeout(base, 30*time.Second)
				runOnce(workCtx)
				cancelWork()
			case <-ticker.C:
				workCtx, cancelWork := context.WithTimeout(base, 30*time.Second)
				runOnce(workCtx)
				cancelWork()
			}
		}
	}()

	wake = func() {
		select {
		case wakeCh <- struct{}{}:
		default:
		}
	}
	drain = func() {
		defer time.AfterFunc(deliveryDrainTimeout, cancelBase).Stop()
		defer cancelBase()
		close(stopCh)
		<-done
	}
	return wake, drain
}

// registerCalendarChecks adds a dynamic /healthz check that reads live
// config.toml on every request so calendars added or removed after startup
// are reflected immediately, and stale syncs are marked degraded.
func registerCalendarChecks(srv *web.Server, svc *booking.Service, nowFn func() time.Time) {
	now := func() time.Time {
		if nowFn != nil {
			return nowFn().UTC()
		}
		return time.Now().UTC()
	}
	srv.RegisterStatusCheck(func() (string, string, string) {
		cfg, err := config.LoadConfig(svc.DataDir)
		if err != nil {
			return "calendars", web.HealthUnavailable, ""
		}
		if !cfg.Calendar.Configured() {
			return "calendars", web.HealthOK, ""
		}
		states, err := calendar.States(context.Background(), cfg, svc.Store)
		if err != nil {
			return "calendars", web.HealthUnavailable, ""
		}
		level := web.HealthOK
		refresh := cfg.Calendar.Refresh
		if refresh <= 0 {
			refresh = config.DefaultRefresh
		}
		staleAfter := 2 * refresh
		curNow := now()
		for _, st := range states {
			switch st.Status {
			case calendar.StatusNeverSynced:
				return "calendars", web.HealthUnavailable, ""
			case calendar.StatusFailing:
				level = web.HealthDegraded
			case calendar.StatusOK:
				if curNow.Sub(st.LastOK) > staleAfter {
					level = web.HealthDegraded
				}
			}
		}
		if cfg.Calendar.Google != nil || cfg.Calendar.WritesBack() {
			pending, err := calendar.PendingWrites(context.Background(), svc.Store)
			if err != nil || len(pending) > 0 {
				level = web.HealthDegraded
			}
		}
		return "calendars", level, ""
	})
}

// pendingSentence describes calendar writes still to do.
func pendingSentence(pending []store.CalendarEvent) string {
	lastErr := pending[len(pending)-1].LastError
	if lastErr == "" {
		return fmt.Sprintf("%d booking(s) waiting to be written", len(pending))
	}
	return fmt.Sprintf("%d booking(s) waiting to be written; last error: %s",
		len(pending), lastErr)
}
