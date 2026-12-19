package calendar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// defaultSyncHorizonDays is used when no valid event-type files can be loaded,
// so one broken types/*.toml never halts calendar sync.
const defaultSyncHorizonDays = 60

// Syncer reads busy time from every configured source into the store and
// retries pending calendar write-backs. Settings are re-read on each sync,
// so edits apply without a restart.
type Syncer struct {
	DataDir   string
	Store     *store.Store
	Endpoints Endpoints
	Feeds     *http.Client         // ICS feeds; nil means NewFeedClient(30s)
	CalDAV    *http.Client         // CalDAV calendars; nil means NewCalDAVHTTPClient(30s)
	Now       func() time.Time     // nil means time.Now
	Logf      func(string, ...any) // nil means log.Printf
	After     func(time.Duration) <-chan time.Time

	trigMu  sync.Mutex
	trigger chan struct{}
}

func (s *Syncer) triggerCh() chan struct{} {
	s.trigMu.Lock()
	defer s.trigMu.Unlock()
	if s.trigger == nil {
		s.trigger = make(chan struct{}, 1)
	}
	return s.trigger
}

// Trigger wakes Loop to run an immediate sync (non-blocking if one is already
// queued). Safe to call from any goroutine.
func (s *Syncer) Trigger() {
	ch := s.triggerCh()
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Run syncs at once and then every [calendar] refresh until ctx is done.
// A failed sync is logged and tried again on the next tick.
func (s *Syncer) Run(ctx context.Context) error {
	s.syncLogged(ctx)
	return s.Loop(ctx)
}

// Loop waits one [calendar] refresh (or until Trigger is called), syncs, and
// repeats until ctx is done. Use it after a first SyncOnce of your own.
func (s *Syncer) Loop(ctx context.Context) error {
	after := s.After
	if after == nil {
		after = time.After
	}
	trig := s.triggerCh()
	for {
		refresh := config.DefaultRefresh
		if cfg, err := config.LoadConfig(s.DataDir); err == nil {
			refresh = cfg.Calendar.Refresh
		}
		select {
		case <-ctx.Done():
			return nil
		case <-trig:
		case <-after(refresh):
		}
		s.syncLogged(ctx)
	}
}

func (s *Syncer) syncLogged(ctx context.Context) {
	if err := s.SyncOnce(ctx); err != nil && ctx.Err() == nil {
		s.logf("penciled: calendar sync: %v", err)
	}
}

// SyncOnce reads every source once. A source that fails keeps its last
// busy time and records the error; the result joins every failure.
func (s *Syncer) SyncOnce(ctx context.Context) error {
	err := s.syncOnce(ctx)
	if err != nil && ctx.Err() == nil {
		if queueErr := s.Store.QueueSyncFailure(ctx, s.now()); queueErr != nil {
			return errors.Join(err, queueErr)
		}
	}
	return err
}

func (s *Syncer) syncOnce(ctx context.Context) error {
	now := s.now()
	cfg, err := config.LoadConfig(s.DataDir)
	if err != nil {
		return err
	}
	sources := cfg.Calendar.Sources()
	if !cfg.Calendar.Configured() {
		return nil
	}
	recordAllError := func(err error) error {
		for _, name := range sources {
			_ = s.Store.RecordSyncError(ctx, name, now, err.Error())
		}
		return err
	}
	types, typeErrs := config.LoadValidTypes(s.DataDir, cfg)
	for _, te := range typeErrs {
		s.logf("penciled: calendar sync: ignoring invalid event type: %v", te)
	}
	from, to := syncWindow(now, types)
	own, err := s.ownEventIDs(ctx)
	if err != nil {
		return recordAllError(err)
	}
	loc := cfg.Business.Location
	origins := cfg.Calendar.Origins()
	recs, err := s.Store.SourceStates(ctx)
	if err != nil {
		return recordAllError(err)
	}
	// A source now read from somewhere else starts again as never synced.
	for _, name := range sources {
		expected := origins[name]
		if expected == "" {
			continue
		}
		if rec, ok := recs[name]; !ok || rec.Origin != expected {
			if err := s.Store.ResetSource(ctx, name, expected, now); err != nil {
				return recordAllError(err)
			}
		}
	}
	var errs []error
	feeds := s.Feeds
	if feeds == nil {
		feeds = NewFeedClient(feedTimeout)
	}
	for _, f := range cfg.Calendar.ICS {
		name := "ics:" + f.Name
		orig := origins[name]
		errs = append(errs, s.syncSource(ctx, name, now, to, orig, func() ([]slots.Interval, string, error) {
			body, err := fetchFeed(ctx, feeds, f.URL)
			if err != nil {
				return nil, orig, err
			}
			ivs, err := parseICS(bytes.NewReader(body), loc, from, to, ownUID(own))
			return ivs, orig, err
		}))
	}
	for i := range cfg.Calendar.CalDAV {
		d := &cfg.Calendar.CalDAV[i]
		if !d.Busy {
			continue
		}
		name := "caldav:" + d.Name
		orig := origins[name]
		errs = append(errs, s.syncSource(ctx, name, now, to, orig, func() ([]slots.Interval, string, error) {
			c, err := OpenCalDAV(s.DataDir, d, s.CalDAV)
			if err != nil {
				return nil, orig, err
			}
			ivs, err := c.busy(ctx, loc, from, to, ownUID(own))
			return ivs, orig, err
		}))
	}
	if g := cfg.Calendar.Google; g != nil {
		client, gerr := OpenGoogle(s.DataDir, g, s.Endpoints)
		for _, id := range g.Busy {
			name := "google:" + id
			errs = append(errs, s.syncSource(ctx, name, now, to, origins[name], func() ([]slots.Interval, string, error) {
				if gerr != nil {
					return nil, origins[name], gerr
				}
				realID, err := client.CalendarID(ctx, id)
				if err != nil {
					return nil, origins[name], err
				}
				if rec, ok := recs[name]; ok && rec.Origin != "" && rec.Origin != realID {
					if rerr := s.Store.ResetSource(ctx, name, realID, now); rerr != nil {
						return nil, realID, rerr
					}
				}
				events, err := client.listEvents(ctx, id, from, to)
				if err != nil {
					return nil, realID, err
				}
				ivs, err := googleBusy(events, loc, own)
				return ivs, realID, err
			}))
		}
	}
	if cfg.Calendar.Google != nil || cfg.Calendar.WritesBack() {
		w := &Writer{DataDir: s.DataDir, Store: s.Store, Endpoints: s.Endpoints, CalDAVHTTP: s.CalDAV, Now: s.Now}
		if n, err := w.Retry(ctx); err != nil {
			errs = append(errs, fmt.Errorf("calendar write-back: %d booking(s) waiting: %w", n, err))
		}
	}
	return errors.Join(errs...)
}

// syncSource runs fetch for one source and stores its result or its error.
func (s *Syncer) syncSource(ctx context.Context, name string, now, coveredUntil time.Time, fallbackOrigin string, fetch func() ([]slots.Interval, string, error)) error {
	ivs, origin, err := fetch()
	if err != nil {
		if rerr := s.Store.RecordSyncError(ctx, name, now, err.Error()); rerr != nil {
			return rerr
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	if origin == "" {
		origin = fallbackOrigin
	}
	rows := make([]store.Interval, len(ivs))
	for i, iv := range ivs {
		rows[i] = store.Interval{Start: iv.Start, End: iv.End}
	}
	return s.Store.ReplaceBusy(ctx, name, rows, now, coveredUntil, origin)
}

// syncWindow is the span read from calendars: a day before now to a day
// after the furthest any event type books ahead (or defaultSyncHorizonDays
// when no valid event types are loaded).
func syncWindow(now time.Time, types []*config.EventType) (time.Time, time.Time) {
	days := 0
	for _, et := range types {
		days = max(days, et.HowFarAhead)
	}
	if days == 0 {
		days = defaultSyncHorizonDays
	}
	day := 24 * time.Hour
	return now.Add(-day), now.Add(time.Duration(days)*day + day)
}

// ownEventIDs lists the calendar event ids and emailed invite UIDs penciled
// chose for its bookings, so neither Google or CalDAV write-back nor
// accepted .ics invites read back as external busy time.
func (s *Syncer) ownEventIDs(ctx context.Context) (map[string]bool, error) {
	events, err := s.Store.CalendarEvents(ctx, "", "")
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, e := range events {
		ids[e.EventID] = true
	}
	inviteUIDs, err := s.Store.BookingInviteUIDs(ctx)
	if err != nil {
		return nil, err
	}
	for _, uid := range inviteUIDs {
		ids[uid] = true
	}
	return ids, nil
}

func (s *Syncer) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Syncer) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}
