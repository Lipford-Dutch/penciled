package calendar

import (
	"context"
	"fmt"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Source statuses.
const (
	StatusOK          = "ok"
	StatusFailing     = "failing"      // the last sync failed; older data is in use
	StatusNeverSynced = "never_synced" // no sync has worked; nothing is offered
)

// SourceState is what `penciled check` and /healthz report for one source.
type SourceState struct {
	Source       string    `json:"source"`
	Status       string    `json:"status"`
	LastOK       time.Time `json:"last_ok_at"`  // zero when never synced
	LastTry      time.Time `json:"last_try_at"` // zero when never tried
	CoveredUntil time.Time `json:"covered_until,omitempty"`
	Error        string    `json:"error"`
}

// States returns the state of every configured source, in config order.
func States(ctx context.Context, cfg *config.Config, st *store.Store) ([]SourceState, error) {
	recs, err := st.SourceStates(ctx)
	if err != nil {
		return nil, err
	}
	out := []SourceState{}
	origins := cfg.Calendar.Origins()
	for _, name := range cfg.Calendar.Sources() {
		r := recs[name]
		if expected := origins[name]; expected != "" && r.Origin != expected {
			// Read from somewhere else (the feed was replaced): not this source's state.
			r = store.SourceState{}
		}
		s := SourceState{Source: name, LastOK: r.LastOK, LastTry: r.LastTry, CoveredUntil: r.CoveredUntil, Error: r.LastError}
		switch {
		case r.LastOK.IsZero():
			s.Status = StatusNeverSynced
		case r.LastError != "":
			s.Status = StatusFailing
		default:
			s.Status = StatusOK
		}
		out = append(out, s)
	}
	return out, nil
}

// Describe is the one-line text form of a state at now.
func (s SourceState) Describe(now time.Time) string {
	switch s.Status {
	case StatusOK:
		return "ok, synced " + ago(now, s.LastOK)
	case StatusFailing:
		return fmt.Sprintf("failing: %s; using busy time from %s", s.Error, ago(now, s.LastOK))
	}
	if s.Error != "" {
		return "never synced, so no times are offered: " + s.Error
	}
	return "never synced, so no times are offered; run `penciled sync`"
}

func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "under a minute ago"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
}

// PendingWrites lists bookings whose calendar event is still to be written
// or removed.
func PendingWrites(ctx context.Context, st *store.Store) ([]store.CalendarEvent, error) {
	return st.CalendarEvents(ctx, "", store.EventPending)
}

// Busy is the booking.BusySource for calendar busy time cached by the
// Syncer. A configured source that has never synced is an error, so the
// booking service offers no slots and takes no bookings until it has.
type Busy struct {
	DataDir string
	Store   *store.Store
}

var (
	_ booking.BusySource     = (*Busy)(nil)
	_ booking.CrewBusySource = (*Busy)(nil)
)

// NewBusy returns the calendar busy source for a data folder.
func NewBusy(dataDir string, st *store.Store) *Busy { return &Busy{DataDir: dataDir, Store: st} }

// Busy returns cached busy time overlapping [from, to) from every
// configured source.
func (b *Busy) Busy(ctx context.Context, from, to time.Time) ([]slots.Interval, error) {
	cfg, err := config.LoadConfig(b.DataDir)
	if err != nil {
		return nil, err
	}
	return b.busyForSources(ctx, cfg, cfg.Calendar.Sources(), from, to)
}

// BusyForCrew returns cached busy time overlapping [from, to) from the
// calendar sources that apply to crewSlug (that crew's bound calendars plus
// any unbound shop-wide calendars).
func (b *Busy) BusyForCrew(ctx context.Context, crewSlug string, from, to time.Time) ([]slots.Interval, error) {
	cfg, err := config.LoadConfig(b.DataDir)
	if err != nil {
		return nil, err
	}
	return b.busyForSources(ctx, cfg, cfg.CrewBusySources(crewSlug), from, to)
}

func (b *Busy) busyForSources(ctx context.Context, cfg *config.Config, sources []string, from, to time.Time) ([]slots.Interval, error) {
	if len(sources) == 0 {
		return nil, nil
	}
	recs, err := b.Store.SourceStates(ctx)
	if err != nil {
		return nil, err
	}
	origins := cfg.Calendar.Origins()
	var uncovered []slots.Interval
	for _, name := range sources {
		rec := recs[name]
		expected := origins[name]
		if rec.LastOK.IsZero() || (expected != "" && rec.Origin != expected) {
			return nil, fmt.Errorf("calendar %s has never synced, so no times are offered; run `penciled sync` and see `penciled check`", name)
		}
		// Fail closed outside the last-read sync window: anything after
		// CoveredUntil (or everything if CoveredUntil is unset) is busy.
		if to.After(from) {
			if rec.CoveredUntil.IsZero() {
				uncovered = append(uncovered, slots.Interval{Start: from, End: to})
			} else if to.After(rec.CoveredUntil) {
				start := rec.CoveredUntil
				if start.Before(from) {
					start = from
				}
				uncovered = append(uncovered, slots.Interval{Start: start, End: to})
			}
		}
	}
	rows, err := b.Store.BusyOverlapping(ctx, sources, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]slots.Interval, 0, len(rows)+len(uncovered))
	for _, r := range rows {
		out = append(out, slots.Interval{Start: r.Start, End: r.End})
	}
	out = append(out, uncovered...)
	return out, nil
}
