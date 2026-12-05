package calendar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Syncer reads busy time from every configured source into the store and
// retries pending calendar write-backs. Settings are re-read on each sync,
// so edits apply without a restart.
type Syncer struct {
	DataDir   string
	Store     *store.Store
	Endpoints Endpoints
	Feeds     *http.Client         // ICS feeds; nil means NewFeedClient(30s)
	Now       func() time.Time     // nil means time.Now
	Logf      func(string, ...any) // nil means log.Printf
	After     func(time.Duration) <-chan time.Time
}

// Run syncs at once and then every [calendar] refresh until ctx is done.
// A failed sync is logged and tried again on the next tick.
func (s *Syncer) Run(ctx context.Context) error {
	s.syncLogged(ctx)
	return s.Loop(ctx)
}

// Loop waits one [calendar] refresh, syncs, and repeats until ctx is done.
// Use it after a first SyncOnce of your own.
func (s *Syncer) Loop(ctx context.Context) error {
	after := s.After
	if after == nil {
		after = time.After
	}
	for {
		refresh := config.DefaultRefresh
		if cfg, err := config.LoadConfig(s.DataDir); err == nil {
			refresh = cfg.Calendar.Refresh
		}
		select {
		case <-ctx.Done():
			return nil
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
	cfg, types, err := config.Load(s.DataDir)
	if err != nil {
		return err
	}
	now := s.now()
	from, to := syncWindow(now, types)
	own, err := s.ownEventIDs(ctx)
	if err != nil {
		return err
	}
	loc := cfg.Business.Location
	origins := cfg.Calendar.Origins()
	recs, err := s.Store.SourceStates(ctx)
	if err != nil {
		return err
	}
	// A source now read from somewhere else starts again as never synced.
	for _, name := range cfg.Calendar.Sources() {
		if rec, ok := recs[name]; (ok || origins[name] != "") && rec.Origin != origins[name] {
			if err := s.Store.ResetSource(ctx, name, origins[name], now); err != nil {
				return err
			}
		}
	}
	var errs []error
	feeds := s.Feeds
	if feeds == nil {
		feeds = NewFeedClient(feedTimeout)
	}
	for _, f := range cfg.Calendar.ICS {
		errs = append(errs, s.syncSource(ctx, "ics:"+f.Name, now, func() ([]slots.Interval, error) {
			body, err := fetchFeed(ctx, feeds, f.URL)
			if err != nil {
				return nil, err
			}
			return parseICS(bytes.NewReader(body), loc, from, to, ownUID(own))
		}))
	}
	if g := cfg.Calendar.Google; g != nil {
		client, gerr := OpenGoogle(s.DataDir, g, s.Endpoints)
		for _, id := range g.Busy {
			errs = append(errs, s.syncSource(ctx, "google:"+id, now, func() ([]slots.Interval, error) {
				if gerr != nil {
					return nil, gerr
				}
				events, err := client.listEvents(ctx, id, from, to)
				if err != nil {
					return nil, err
				}
				return googleBusy(events, loc, own)
			}))
		}
		if n, err := NewWriter(s.DataDir, s.Store, s.Endpoints).Retry(ctx); err != nil {
			errs = append(errs, fmt.Errorf("calendar write-back: %d booking(s) waiting: %w", n, err))
		}
	}
	return errors.Join(errs...)
}

// syncSource runs fetch for one source and stores its result or its error.
func (s *Syncer) syncSource(ctx context.Context, name string, now time.Time, fetch func() ([]slots.Interval, error)) error {
	ivs, err := fetch()
	if err != nil {
		if rerr := s.Store.RecordSyncError(ctx, name, now, err.Error()); rerr != nil {
			return rerr
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	rows := make([]store.Interval, len(ivs))
	for i, iv := range ivs {
		rows[i] = store.Interval{Start: iv.Start, End: iv.End}
	}
	return s.Store.ReplaceBusy(ctx, name, rows, now)
}

// syncWindow is the span read from calendars: a day before now to a day
// after the furthest any event type books ahead.
func syncWindow(now time.Time, types []*config.EventType) (time.Time, time.Time) {
	days := 0
	for _, et := range types {
		days = max(days, et.HowFarAhead)
	}
	day := 24 * time.Hour
	return now.Add(-day), now.Add(time.Duration(days)*day + day)
}

// ownEventIDs lists the calendar event ids penciled chose for its bookings.
func (s *Syncer) ownEventIDs(ctx context.Context) (map[string]bool, error) {
	events, err := s.Store.CalendarEvents(ctx, providerGoogle, "")
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, e := range events {
		ids[e.EventID] = true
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
