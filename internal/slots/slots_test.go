package slots

import (
	"testing"
	"time"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("LoadLocation(%q): %v", name, err)
	}
	return loc
}

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

func hm(h, m int) TimeOfDay {
	return TimeOfDay(h*60 + m)
}

func TestOpenExactRules(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	// 2027-03-08 is Monday in EST (-05:00). 09:00 EST = 14:00Z.
	dayFrom := utc("2027-03-08T05:00:00Z")
	dayTo := utc("2027-03-09T05:00:00Z")
	now := utc("2027-03-01T12:00:00Z")

	base := Rules{
		Kind:        KindExact,
		Location:    ny,
		Length:      30 * time.Minute,
		HowFarAhead: 30,
		Enabled:     true,
	}
	base.Hours[time.Monday] = []TimeRange{{Start: hm(9, 0), End: hm(11, 0)}}

	tests := []struct {
		name      string
		mutate    func(*Rules)
		busy      []Interval
		booked    []Booked
		now       time.Time
		wantStart []string
	}{
		{
			name: "plain hours",
			now:  now,
			wantStart: []string{
				"2027-03-08T14:00:00Z",
				"2027-03-08T14:30:00Z",
				"2027-03-08T15:00:00Z",
				"2027-03-08T15:30:00Z",
			},
		},
		{
			name:   "disabled returns empty",
			mutate: func(r *Rules) { r.Enabled = false },
			now:    now,
		},
		{
			name:   "custom step",
			mutate: func(r *Rules) { r.Step = 60 * time.Minute },
			now:    now,
			wantStart: []string{
				"2027-03-08T14:00:00Z",
				"2027-03-08T15:00:00Z",
			},
		},
		{
			name: "busy with buffers",
			mutate: func(r *Rules) {
				r.BufferBefore = 15 * time.Minute
				r.BufferAfter = 15 * time.Minute
			},
			// Busy 09:45-10:00 EST (14:45Z-15:00Z):
			// 09:00 (14:00Z) padded [13:45Z, 14:45Z) touches 14:45Z -> open.
			// 09:30 (14:30Z) padded [14:15Z, 15:15Z) overlaps -> blocked.
			// 10:00 (15:00Z) padded [14:45Z, 15:45Z) overlaps -> blocked.
			// 10:30 (15:30Z) padded [15:15Z, 16:15Z) free -> open.
			busy: []Interval{{Start: utc("2027-03-08T14:45:00Z"), End: utc("2027-03-08T15:00:00Z")}},
			now:  now,
			wantStart: []string{
				"2027-03-08T14:00:00Z",
				"2027-03-08T15:30:00Z",
			},
		},
		{
			name: "booked job padded with buffer_after",
			mutate: func(r *Rules) {
				r.BufferAfter = 10 * time.Minute
			},
			// Booked 09:30-10:00 EST (14:30Z-15:00Z), padded to [14:30Z, 15:10Z).
			// 09:00 (14:00Z) padded [14:00Z, 14:40Z) overlaps -> blocked.
			// 09:30 (14:30Z) overlaps -> blocked.
			// 10:00 (15:00Z) overlaps [14:30Z, 15:10Z) -> blocked.
			// 10:30 (15:30Z) padded [15:30Z, 16:10Z) -> open.
			booked: []Booked{{Start: utc("2027-03-08T14:30:00Z"), End: utc("2027-03-08T15:00:00Z")}},
			now:    now,
			wantStart: []string{
				"2027-03-08T15:30:00Z",
			},
		},
		{
			name:   "minimum notice boundary",
			mutate: func(r *Rules) { r.MinimumNotice = 2 * time.Hour },
			// now = 13:00Z => earliest = 15:00Z (10:00 EST).
			now: utc("2027-03-08T13:00:00Z"),
			wantStart: []string{
				"2027-03-08T15:00:00Z",
				"2027-03-08T15:30:00Z",
			},
		},
		{
			name:   "horizon boundary",
			mutate: func(r *Rules) { r.HowFarAhead = 2 },
			// now = 2027-03-06T15:00:00Z => horizon = 2027-03-08T15:00:00Z (exclusive).
			now: utc("2027-03-06T15:00:00Z"),
			wantStart: []string{
				"2027-03-08T14:00:00Z",
				"2027-03-08T14:30:00Z",
			},
		},
		{
			name:   "daily cap reached blocks day",
			mutate: func(r *Rules) { r.DailyCap = 2 },
			booked: []Booked{
				{Start: utc("2027-03-08T17:00:00Z"), End: utc("2027-03-08T17:30:00Z")},
				{Start: utc("2027-03-08T18:00:00Z"), End: utc("2027-03-08T18:30:00Z")},
			},
			now: now,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := base
			if tt.mutate != nil {
				tt.mutate(&r)
			}
			got := Open(r, tt.busy, tt.booked, tt.now, dayFrom, dayTo)
			if got == nil {
				t.Fatal("Open returned nil slice, want non-nil")
			}
			if len(got) != len(tt.wantStart) {
				t.Fatalf("got %d slots (%v), want %d (%v)", len(got), got, len(tt.wantStart), tt.wantStart)
			}
			for i, want := range tt.wantStart {
				if got[i].Start.Format(time.RFC3339) != want {
					t.Errorf("slot[%d].Start = %s, want %s", i, got[i].Start.Format(time.RFC3339), want)
				}
				if got[i].Kind != KindExact || got[i].CapacityLeft != 0 {
					t.Errorf("slot[%d] kind=%q cap=%d", i, got[i].Kind, got[i].CapacityLeft)
				}
			}
		})
	}
}

func TestOpenWindowRules(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	// 2027-03-08 Monday EST (-05:00): 08:00-10:00 = 13:00Z-15:00Z, 10:00-12:00 = 15:00Z-17:00Z.
	dayFrom := utc("2027-03-08T05:00:00Z")
	dayTo := utc("2027-03-09T05:00:00Z")
	now := utc("2027-03-01T12:00:00Z")

	base := Rules{
		Kind:        KindWindow,
		Location:    ny,
		Length:      1 * time.Hour,
		HowFarAhead: 21,
		DailyCap:    3,
		Enabled:     true,
		Windows: []WindowRule{
			{Start: hm(8, 0), End: hm(10, 0), Capacity: 2},
			{Start: hm(10, 0), End: hm(12, 0), Capacity: 1},
		},
	}
	base.Hours[time.Monday] = []TimeRange{{Start: hm(8, 0), End: hm(12, 0)}}

	tests := []struct {
		name     string
		mutate   func(*Rules)
		busy     []Interval
		booked   []Booked
		now      time.Time
		wantCaps []int
	}{
		{
			name:     "open with full capacity",
			now:      now,
			wantCaps: []int{2, 1},
		},
		{
			name: "window capacity decrements and exhausts",
			booked: []Booked{
				{Start: utc("2027-03-08T13:00:00Z"), End: utc("2027-03-08T14:00:00Z")},
				{Start: utc("2027-03-08T15:30:00Z"), End: utc("2027-03-08T16:30:00Z")},
			},
			now:      now,
			wantCaps: []int{1}, // first window has 1 left; second window is full (0)
		},
		{
			name: "daily cap blocks all windows on day",
			booked: []Booked{
				{Start: utc("2027-03-08T13:00:00Z"), End: utc("2027-03-08T14:00:00Z")},
				{Start: utc("2027-03-08T18:00:00Z"), End: utc("2027-03-08T19:00:00Z")},
				{Start: utc("2027-03-08T19:00:00Z"), End: utc("2027-03-08T20:00:00Z")},
			},
			now:      now,
			wantCaps: nil,
		},
		{
			name: "busy blocks first window when no 1h stretch fits",
			// 13:00Z-14:30Z busy AND 15:00Z-16:00Z busy leaves only 30m (14:30-15:00) in first window.
			// Second window (15:00Z-17:00Z) has 16:00Z-17:00Z free (1h) -> open!
			busy: []Interval{
				{Start: utc("2027-03-08T13:00:00Z"), End: utc("2027-03-08T14:30:00Z")},
				{Start: utc("2027-03-08T15:00:00Z"), End: utc("2027-03-08T16:00:00Z")},
			},
			now:      now,
			wantCaps: []int{1},
		},
		{
			name: "busy leaves 1h stretch starting near end of window",
			// 13:00Z-14:30Z busy leaves 14:30Z-15:30Z free (starts inside 13:00-15:00, lasts 1h).
			busy: []Interval{
				{Start: utc("2027-03-08T13:00:00Z"), End: utc("2027-03-08T14:30:00Z")},
			},
			now:      now,
			wantCaps: []int{2, 1},
		},
		{
			name: "explicit window days filter",
			mutate: func(r *Rules) {
				r.Windows = []WindowRule{
					{Start: hm(8, 0), End: hm(10, 0), Capacity: 2, Days: []time.Weekday{time.Tuesday}},
					{Start: hm(10, 0), End: hm(12, 0), Capacity: 1, Days: []time.Weekday{time.Monday}},
				}
			},
			now:      now,
			wantCaps: []int{1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := base
			if tt.mutate != nil {
				tt.mutate(&r)
			}
			got := Open(r, tt.busy, tt.booked, tt.now, dayFrom, dayTo)
			if len(got) != len(tt.wantCaps) {
				t.Fatalf("got %d slots (%v), want %d", len(got), got, len(tt.wantCaps))
			}
			for i, wantCap := range tt.wantCaps {
				if got[i].Kind != KindWindow || got[i].CapacityLeft != wantCap {
					t.Errorf("slot[%d] kind=%q cap=%d, want window/%d", i, got[i].Kind, got[i].CapacityLeft, wantCap)
				}
			}
		})
	}
}
