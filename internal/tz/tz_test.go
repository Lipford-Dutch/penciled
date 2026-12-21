package tz

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func TestLabel(t *testing.T) {
	cases := []struct {
		iana string
		want string
	}{
		{"America/New_York", "Eastern Time (New York)"},
		{"America/Chicago", "Central Time (Chicago)"},
		{"America/Denver", "Mountain Time (Denver)"},
		{"America/Phoenix", "Mountain Time (Phoenix)"},
		{"America/Los_Angeles", "Pacific Time (Los Angeles)"},
		{"America/Toronto", "Eastern Time (Toronto)"},
		{"America/St_Johns", "Newfoundland Time (St. John's)"},
		{"Europe/London", "UK Time (London)"},
		{"Europe/Berlin", "Central European Time (Berlin)"},
		{"Europe/Athens", "Eastern European Time (Athens)"},
		{"Australia/Sydney", "Australian Eastern Time (Sydney)"},
		{"Australia/Perth", "Australian Western Time (Perth)"},
		{"Pacific/Auckland", "New Zealand Time (Auckland)"},
		{"Asia/Tokyo", "Japan Time (Tokyo)"},
		{"Asia/Bangkok", "Bangkok"},
		{"America/Argentina/Buenos_Aires", "Buenos Aires"},
		{"America/Port-au-Prince", "Port-au-Prince"},
		{"UTC", "UTC"},
		{"Etc/UTC", "UTC"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := Label(tc.iana); got != tc.want {
			t.Errorf("Label(%q) = %q, want %q", tc.iana, got, tc.want)
		}
	}
}

func TestGroupsCommonFirstNoDuplicatesAndValidIANA(t *testing.T) {
	groups := Groups("US/Eastern")
	if len(groups) != 2 {
		t.Fatalf("len(Groups) = %d, want 2", len(groups))
	}
	if len(groups[0].Options) == 0 || len(groups[1].Options) == 0 {
		t.Fatalf("empty group: common=%d rest=%d", len(groups[0].Options), len(groups[1].Options))
	}

	seen := make(map[string]bool)
	commonSet := make(map[string]bool)
	for i, g := range groups {
		for _, opt := range g.Options {
			if seen[opt.Value] {
				t.Errorf("duplicate zone %q", opt.Value)
			}
			seen[opt.Value] = true
			if i == 0 {
				commonSet[opt.Value] = true
			}
			if opt.Label == "" {
				t.Errorf("empty label for %q", opt.Value)
			}
			if _, err := time.LoadLocation(opt.Value); err != nil {
				t.Errorf("zone %q failed LoadLocation: %v", opt.Value, err)
			}
		}
	}

	for _, wantCommon := range []string{"America/New_York", "America/Toronto", "Europe/London", "Europe/Berlin", "Australia/Sydney"} {
		if !commonSet[wantCommon] {
			t.Errorf("common group missing %q", wantCommon)
		}
	}
	if !seen["US/Eastern"] {
		t.Errorf("extra zone US/Eastern not included")
	}
}
