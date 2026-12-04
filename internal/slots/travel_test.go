package slots

import (
	"testing"
	"time"
)

// zoneTable is a symmetric table: same zone 0, north to south d.
func zoneTable(d time.Duration) func(a, b string) (time.Duration, bool) {
	return func(a, b string) (time.Duration, bool) {
		if a == b {
			return 0, true
		}
		if (a == "north" && b == "south") || (a == "south" && b == "north") {
			return d, true
		}
		return 0, false
	}
}

// Friday 2027-03-12 in New York (EST, UTC-5).
var (
	win8  = utc("2027-03-12T13:00:00Z") // 08:00 to 10:00
	win10 = utc("2027-03-12T15:00:00Z") // 10:00 to 12:00
	win13 = utc("2027-03-12T18:00:00Z") // 13:00 to 15:00
)

func visitRules(t *testing.T, tr *Travel) Rules {
	r := Rules{
		Kind:        KindWindow,
		Location:    mustLoc(t, "America/New_York"),
		Length:      time.Hour,
		HowFarAhead: 30,
		Enabled:     true,
		Windows: []WindowRule{
			{Start: hm(8, 0), End: hm(10, 0), Capacity: 2},
			{Start: hm(10, 0), End: hm(12, 0), Capacity: 2},
			{Start: hm(13, 0), End: hm(15, 0), Capacity: 2},
		},
		Travel: tr,
	}
	r.Hours[time.Friday] = []TimeRange{{Start: hm(8, 0), End: hm(15, 0)}}
	return r
}

// visitAt is a booked one-hour visit in the window starting at start.
func visitAt(start time.Time, zone string) Booked {
	return Booked{Start: start, End: start.Add(2 * time.Hour), Visit: true, Zone: zone, Window: true, Length: time.Hour}
}

func openOn(rules Rules, busy []Interval, booked []Booked) map[time.Time]int {
	from := utc("2027-03-12T05:00:00Z")
	out := map[time.Time]int{}
	for _, s := range Open(rules, busy, booked, utc("2027-03-01T12:00:00Z"), from, from.Add(24*time.Hour)) {
		out[s.Start] = s.CapacityLeft
	}
	return out
}

func TestTravelWindows(t *testing.T) {
	tests := []struct {
		name   string
		travel *Travel
		booked []Booked
		want   map[time.Time]int // window start -> capacity left; absent = not offered
	}{
		{
			name:   "no travel: old behaviour",
			booked: []Booked{visitAt(win8, "north")},
			want:   map[time.Time]int{win8: 1, win10: 2, win13: 2},
		},
		{
			name:   "flat buffer applies when no table is set",
			travel: &Travel{Zone: "south", Buffer: 90 * time.Minute},
			booked: []Booked{visitAt(win8, "north")},
			// earlier job clear at 10:00 + 1h + 90m = 12:30, not before 12:00
			want: map[time.Time]int{win8: 1, win13: 2},
		},
		{
			name:   "short flat buffer leaves the next window",
			travel: &Travel{Zone: "south", Buffer: 30 * time.Minute},
			booked: []Booked{visitAt(win8, "north")},
			want:   map[time.Time]int{win8: 1, win10: 2, win13: 2},
		},
		{
			name:   "zone table puts the earlier job too far away",
			travel: &Travel{Zone: "south", Buffer: 30 * time.Minute, Table: zoneTable(3 * time.Hour)},
			booked: []Booked{visitAt(win8, "north")},
			// clear at 11:00 + 3h = 14:00: not before 12:00, before 15:00
			want: map[time.Time]int{win8: 1, win13: 2},
		},
		{
			name:   "zone table: near job leaves the next window",
			travel: &Travel{Zone: "north", Buffer: 3 * time.Hour, Table: zoneTable(3 * time.Hour)},
			booked: []Booked{visitAt(win8, "north")},
			want:   map[time.Time]int{win8: 1, win10: 2, win13: 2},
		},
		{
			name:   "mirror: a later job too far away",
			travel: &Travel{Zone: "south", Table: zoneTable(3 * time.Hour)},
			booked: []Booked{visitAt(win13, "north")},
			// candidate 10:00-12:00 clear at 13:00 + 3h = 16:00, not before 15:00
			want: map[time.Time]int{win8: 2, win13: 1},
		},
		{
			name:   "unknown zone falls back to the flat buffer",
			travel: &Travel{Zone: "", Buffer: 90 * time.Minute, Table: zoneTable(0)},
			booked: []Booked{visitAt(win8, "north")},
			want:   map[time.Time]int{win8: 1, win13: 2},
		},
		{
			name:   "same-window jobs do not add travel",
			travel: &Travel{Zone: "south", Table: zoneTable(8 * time.Hour)},
			booked: []Booked{visitAt(win10, "north")},
			want:   map[time.Time]int{win10: 1},
		},
		{
			name:   "a meeting has no travel",
			travel: &Travel{Zone: "south", Buffer: 8 * time.Hour},
			booked: []Booked{{Start: win8, End: win8.Add(2 * time.Hour)}},
			want:   map[time.Time]int{win8: 1, win10: 2, win13: 2},
		},
		{
			name:   "another type's visit counts for travel, not capacity",
			travel: &Travel{Zone: "south", Table: zoneTable(3 * time.Hour)},
			booked: []Booked{func() Booked { b := visitAt(win8, "north"); b.Other = true; return b }()},
			want:   map[time.Time]int{win8: 2, win13: 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := openOn(visitRules(t, tt.travel), nil, tt.booked)
			if len(got) != len(tt.want) {
				t.Fatalf("open = %v, want %v", got, tt.want)
			}
			for start, left := range tt.want {
				if g, ok := got[start]; !ok || g != left {
					t.Errorf("window %s: got %d (offered %v), want %d", start.Format(time.Kitchen), g, ok, left)
				}
			}
		})
	}
}

func TestTravelExact(t *testing.T) {
	rules := Rules{
		Kind:        KindExact,
		Location:    mustLoc(t, "America/New_York"),
		Length:      30 * time.Minute,
		BufferAfter: 10 * time.Minute,
		HowFarAhead: 30,
		Enabled:     true,
	}
	rules.Hours[time.Friday] = []TimeRange{{Start: hm(9, 0), End: hm(13, 0)}}
	job := Booked{Start: utc("2027-03-12T15:00:00Z"), End: utc("2027-03-12T15:30:00Z"), Visit: true, Zone: "north"} // 10:00-10:30

	tests := []struct {
		name   string
		travel *Travel
		booked []Booked
		open   []string // local starts that must be offered
		closed []string // local starts that must not be
	}{
		{
			name:   "no travel: buffers only",
			booked: []Booked{job},
			open:   []string{"09:00", "11:00"},
			closed: []string{"09:30", "10:00", "10:30"},
		},
		{
			name:   "flat buffer on both sides",
			travel: &Travel{Zone: "south", Buffer: 30 * time.Minute},
			booked: []Booked{job},
			// 9:00 ends 9:30, +10m buffer +30m travel = 10:10, after 10:00
			open:   []string{"11:30", "12:00"},
			closed: []string{"09:00", "09:30", "11:00"},
		},
		{
			name:   "zone table, near",
			travel: &Travel{Zone: "north", Buffer: time.Hour, Table: zoneTable(time.Hour)},
			booked: []Booked{job},
			open:   []string{"09:00", "11:00"},
			closed: []string{"09:30"},
		},
		{
			name:   "zone table, far",
			travel: &Travel{Zone: "south", Table: zoneTable(time.Hour)},
			booked: []Booked{job},
			open:   []string{"12:00"},
			closed: []string{"09:00", "11:00"},
		},
		{
			name:   "a meeting has no travel",
			travel: &Travel{Zone: "south", Buffer: 2 * time.Hour},
			booked: []Booked{{Start: job.Start, End: job.End}},
			open:   []string{"09:00", "11:00"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := rules
			r.Travel = tt.travel
			got := openOn(r, nil, tt.booked)
			at := func(hhmm string) time.Time {
				lt, _ := time.ParseInLocation("2006-01-02 15:04", "2027-03-12 "+hhmm, r.Location)
				return lt.UTC()
			}
			for _, s := range tt.open {
				if _, ok := got[at(s)]; !ok {
					t.Errorf("%s not offered", s)
				}
			}
			for _, s := range tt.closed {
				if _, ok := got[at(s)]; ok {
					t.Errorf("%s offered", s)
				}
			}
		})
	}
}
