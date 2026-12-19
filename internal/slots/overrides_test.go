package slots

import (
	"testing"
	"time"
)

func TestBusinessOverridesDST(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		day   string
		count int
	}{{"2027-03-14", 4}, {"2027-11-07", 8}} {
		day, err := time.ParseInLocation(time.DateOnly, tc.day, zone)
		if err != nil {
			t.Fatal(err)
		}
		r := Rules{Kind: KindExact, Enabled: true, Location: time.UTC, BusinessZone: zone, Length: 30 * time.Minute, Overrides: map[string][]TimeRange{tc.day: {{60, 240}}}}
		for i := range r.Hours {
			r.Hours[i] = []TimeRange{{0, 1440}}
		}
		end := day.AddDate(0, 0, 1)
		got := Open(r, nil, nil, day, day, end.Add(30*time.Minute))
		if len(got) != tc.count+1 || !got[len(got)-1].Start.Equal(end) {
			t.Fatalf("%s: %v", tc.day, got)
		}
		for i, sl := range got[:tc.count] {
			if !sl.Start.Equal(day.Add(time.Hour + time.Duration(i)*30*time.Minute)) {
				t.Errorf("slot %d: %v", i, sl)
			}
		}
		r.Overrides[tc.day] = nil
		if got := Open(r, nil, nil, day, day, end); len(got) != 0 {
			t.Errorf("closed: %v", got)
		}
	}
}

func TestOverrideArrivalWindows(t *testing.T) {
	day := time.Date(2027, 3, 13, 0, 0, 0, 0, time.UTC)
	r := Rules{Kind: KindWindow, Enabled: true, Location: time.UTC, BusinessZone: time.UTC, Length: 30 * time.Minute, Overrides: map[string][]TimeRange{"2027-03-13": {{540, 720}}}, Windows: []WindowRule{
		{Start: 480, End: 600, Capacity: 1}, {Start: 600, End: 720, Capacity: 2}, {Start: 540, End: 600, Capacity: 1, Days: []time.Weekday{time.Monday}},
	}}
	got := Open(r, nil, nil, day, day, day.AddDate(0, 0, 1))
	if len(got) != 1 || got[0].Start.Hour() != 10 || got[0].CapacityLeft != 2 {
		t.Fatalf("Saturday: %v", got)
	}
	r.Windows[0].Days = []time.Weekday{time.Saturday}
	r.Overrides["2027-03-13"] = nil
	if got := Open(r, nil, nil, day, day, day.AddDate(0, 0, 1)); len(got) != 0 {
		t.Fatalf("closed: %v", got)
	}
}
