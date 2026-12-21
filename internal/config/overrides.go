package config

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Lipford-Dutch/penciled/internal/slots"
)

// DateOverride replaces weekly hours on one business-local date.
type DateOverride struct {
	Date   string   `toml:"date"`
	Label  string   `toml:"label"`
	Closed bool     `toml:"closed"`
	Hours  []string `toml:"hours"`
	ranges []slots.TimeRange
}

func validateOverrides(rel string, overrides []DateOverride) []FieldError {
	seen := map[string]bool{}
	var errs []FieldError
	for i := range overrides {
		o := &overrides[i]
		fail := func(msg string) {
			errs = append(errs, FieldError{File: rel, Key: fmt.Sprintf("override[%d]", i), Msg: msg})
		}
		if _, err := time.Parse(time.DateOnly, o.Date); err != nil {
			fail("date must be a valid YYYY-MM-DD")
		}
		if seen[o.Date] {
			fail("duplicate date " + o.Date)
		}
		seen[o.Date] = true
		if hasControl(o.Label) || utf8.RuneCountInString(o.Label) > 80 {
			fail("label must be a single line of at most 80 characters")
		}
		if o.Closed == (len(o.Hours) > 0) {
			fail("choose either closed = true or custom hours")
		}
		for _, raw := range o.Hours {
			a, b, _ := strings.Cut(raw, "-")
			start, m1 := parseTimeOfDay(a, false)
			end, m2 := parseTimeOfDay(b, true)
			if m1 != "" || m2 != "" || end <= start || formatTimeOfDay(start) != a || formatTimeOfDay(end) != b {
				fail("invalid hours " + raw + " (use HH:MM-HH:MM, end after start)")
				continue
			}
			o.ranges = append(o.ranges, slots.TimeRange{Start: slots.TimeOfDay(start), End: slots.TimeOfDay(end)})
		}
		slices.SortFunc(o.ranges, func(a, b slots.TimeRange) int { return int(a.Start - b.Start) })
		for j := 1; j < len(o.ranges); j++ {
			if o.ranges[j].Start < o.ranges[j-1].End {
				fail("hours must not overlap")
				break
			}
		}
	}
	return errs
}

// Ranges returns the validated local wall-clock ranges for this override, or
// nil when the date is closed.
func (o DateOverride) Ranges() []slots.TimeRange {
	return o.ranges
}

func (c *Config) OverrideHours() map[string][]slots.TimeRange {
	out := make(map[string][]slots.TimeRange, len(c.Overrides))
	for _, o := range c.Overrides {
		out[o.Date] = o.ranges
	}
	return out
}
