package slots

import (
	"testing"
	"time"
)

func TestDSTExactTransitions(t *testing.T) {
	tests := []struct {
		name       string
		zone       string
		date       string // local YYYY-MM-DD of transition
		weekday    time.Weekday
		hours      TimeRange
		wantStarts []string // exact expected UTC RFC3339 starts
	}{
		{
			name:    "America/New_York spring forward skips 02:00-02:59",
			zone:    "America/New_York",
			date:    "2027-03-14",
			weekday: time.Sunday,
			hours:   TimeRange{Start: hm(1, 0), End: hm(4, 0)},
			// 01:00 EST (06:00Z), 01:30 EST (06:30Z), [02:00..02:59 skipped], 03:00 EDT (07:00Z), 03:30 EDT (07:30Z)
			wantStarts: []string{
				"2027-03-14T06:00:00Z",
				"2027-03-14T06:30:00Z",
				"2027-03-14T07:00:00Z",
				"2027-03-14T07:30:00Z",
			},
		},
		{
			name:       "America/New_York spring forward hours inside gap yield none",
			zone:       "America/New_York",
			date:       "2027-03-14",
			weekday:    time.Sunday,
			hours:      TimeRange{Start: hm(2, 0), End: hm(3, 0)},
			wantStarts: nil,
		},
		{
			name:    "America/New_York fall back repeats 01:00-01:59 once per UTC instant",
			zone:    "America/New_York",
			date:    "2027-11-07",
			weekday: time.Sunday,
			hours:   TimeRange{Start: hm(0, 30), End: hm(2, 30)},
			// 00:30 EDT (04:30Z), 01:00 EDT (05:00Z), 01:30 EDT (05:30Z),
			// 01:00 EST (06:00Z), 01:30 EST (06:30Z), 02:00 EST (07:00Z)
			wantStarts: []string{
				"2027-11-07T04:30:00Z",
				"2027-11-07T05:00:00Z",
				"2027-11-07T05:30:00Z",
				"2027-11-07T06:00:00Z",
				"2027-11-07T06:30:00Z",
				"2027-11-07T07:00:00Z",
			},
		},
		{
			name:    "Europe/London spring forward skips 01:00-01:59",
			zone:    "Europe/London",
			date:    "2027-03-28",
			weekday: time.Sunday,
			hours:   TimeRange{Start: hm(0, 30), End: hm(2, 30)},
			// 00:30 GMT (00:30Z), [01:00..01:59 skipped], 02:00 BST (01:00Z)
			wantStarts: []string{
				"2027-03-28T00:30:00Z",
				"2027-03-28T01:00:00Z",
			},
		},
		{
			name:    "Europe/London fall back repeats 01:00-01:59 once per UTC instant",
			zone:    "Europe/London",
			date:    "2027-10-31",
			weekday: time.Sunday,
			hours:   TimeRange{Start: hm(0, 30), End: hm(2, 30)},
			// 00:30 BST (23:30Z Oct 30), 01:00 BST (00:00Z), 01:30 BST (00:30Z),
			// 01:00 GMT (01:00Z), 01:30 GMT (01:30Z), 02:00 GMT (02:00Z)
			wantStarts: []string{
				"2027-10-30T23:30:00Z",
				"2027-10-31T00:00:00Z",
				"2027-10-31T00:30:00Z",
				"2027-10-31T01:00:00Z",
				"2027-10-31T01:30:00Z",
				"2027-10-31T02:00:00Z",
			},
		},
		{
			name:    "Australia/Sydney spring forward skips 02:00-02:59",
			zone:    "Australia/Sydney",
			date:    "2027-10-03",
			weekday: time.Sunday,
			hours:   TimeRange{Start: hm(1, 30), End: hm(3, 30)},
			// 01:30 AEST (+10 => 15:30Z Oct 2), [02:00..02:59 skipped], 03:00 AEDT (+11 => 16:00Z Oct 2)
			wantStarts: []string{
				"2027-10-02T15:30:00Z",
				"2027-10-02T16:00:00Z",
			},
		},
		{
			name:    "Australia/Sydney fall back repeats 02:00-02:59 once per UTC instant",
			zone:    "Australia/Sydney",
			date:    "2027-04-04",
			weekday: time.Sunday,
			hours:   TimeRange{Start: hm(1, 30), End: hm(3, 30)},
			// 01:30 AEDT (+11 => 14:30Z Apr 3), 02:00 AEDT (15:00Z), 02:30 AEDT (15:30Z),
			// 02:00 AEST (+10 => 16:00Z), 02:30 AEST (16:30Z), 03:00 AEST (17:00Z)
			wantStarts: []string{
				"2027-04-03T14:30:00Z",
				"2027-04-03T15:00:00Z",
				"2027-04-03T15:30:00Z",
				"2027-04-03T16:00:00Z",
				"2027-04-03T16:30:00Z",
				"2027-04-03T17:00:00Z",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loc := mustLoc(t, tt.zone)
			d, err := time.Parse("2006-01-02", tt.date)
			if err != nil {
				t.Fatal(err)
			}
			from := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc).UTC()
			to := time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, loc).UTC()
			now := from.Add(-48 * time.Hour)

			var r Rules
			r.Kind = KindExact
			r.Location = loc
			r.Length = 30 * time.Minute
			r.Step = 30 * time.Minute
			r.HowFarAhead = 30
			r.Enabled = true
			r.Hours[tt.weekday] = []TimeRange{tt.hours}

			got := Open(r, nil, nil, now, from, to)
			if len(got) != len(tt.wantStarts) {
				t.Fatalf("got %d slots (%v), want %d (%v)", len(got), got, len(tt.wantStarts), tt.wantStarts)
			}
			for i, want := range tt.wantStarts {
				if got[i].Start.Format(time.RFC3339) != want {
					t.Errorf("slot[%d].Start = %s, want %s", i, got[i].Start.Format(time.RFC3339), want)
				}
				if i > 0 && !got[i].Start.After(got[i-1].Start) {
					t.Errorf("slots not strictly sorted/unique at %d: %v <= %v", i, got[i].Start, got[i-1].Start)
				}
			}
		})
	}
}

func TestDSTWindowTransitions(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	// Span Friday 2027-03-12 through Monday 2027-03-15 (spring forward Sunday 2027-03-14).
	from := time.Date(2027, 3, 12, 0, 0, 0, 0, ny).UTC()
	to := time.Date(2027, 3, 16, 0, 0, 0, 0, ny).UTC()
	now := utc("2027-03-01T12:00:00Z")

	var r Rules
	r.Kind = KindWindow
	r.Location = ny
	r.Length = 1 * time.Hour
	r.HowFarAhead = 30
	r.Enabled = true
	r.Hours[time.Friday] = []TimeRange{{Start: hm(8, 0), End: hm(12, 0)}}
	r.Hours[time.Sunday] = []TimeRange{{Start: hm(1, 0), End: hm(12, 0)}}
	r.Hours[time.Monday] = []TimeRange{{Start: hm(8, 0), End: hm(12, 0)}}
	r.Windows = []WindowRule{
		{Start: hm(2, 0), End: hm(4, 0), Capacity: 1, Days: []time.Weekday{time.Sunday}}, // non-existent 02:00 on spring forward -> skipped
		{Start: hm(8, 0), End: hm(10, 0), Capacity: 2},
	}

	got := Open(r, nil, nil, now, from, to)
	want := []struct {
		start string
		end   string
	}{
		{"2027-03-12T13:00:00Z", "2027-03-12T15:00:00Z"}, // Fri 08:00-10:00 EST (-05:00)
		{"2027-03-14T12:00:00Z", "2027-03-14T14:00:00Z"}, // Sun 08:00-10:00 EDT (-04:00); 02:00-04:00 skipped
		{"2027-03-15T12:00:00Z", "2027-03-15T14:00:00Z"}, // Mon 08:00-10:00 EDT (-04:00)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d window slots (%v), want %d", len(got), got, len(want))
	}
	for i, w := range want {
		if got[i].Start.Format(time.RFC3339) != w.start || got[i].End.Format(time.RFC3339) != w.end {
			t.Errorf("slot[%d] = [%s, %s), want [%s, %s)",
				i, got[i].Start.Format(time.RFC3339), got[i].End.Format(time.RFC3339), w.start, w.end)
		}
	}
}
