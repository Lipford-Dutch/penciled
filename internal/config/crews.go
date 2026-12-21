package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Lipford-Dutch/penciled/internal/slots"
)

// Crew is one [[crews]] entry in config.toml. When no crews are configured
// penciled runs in single-crew mode with zero crew chrome.
type Crew struct {
	Slug      string
	Name      string
	Active    bool
	Hours     [7][]TimeRange // optional per-crew weekly hours (used when HasHours is true)
	HasHours  bool
	Overrides []DateOverride // optional per-crew date overrides (merged over shop overrides)
	Calendars []string       // optional calendar source names bound to this crew (e.g. "ics:truck-1", "caldav:truck-1", "google:primary")
}

// SlotHours converts Crew.Hours into slots.TimeRange slices.
func (cr Crew) SlotHours() [7][]slots.TimeRange {
	var hours [7][]slots.TimeRange
	for wd := range cr.Hours {
		if len(cr.Hours[wd]) == 0 {
			continue
		}
		hours[wd] = make([]slots.TimeRange, len(cr.Hours[wd]))
		for i, r := range cr.Hours[wd] {
			hours[wd][i] = slots.TimeRange{
				Start: slots.TimeOfDay(r.Start),
				End:   slots.TimeOfDay(r.End),
			}
		}
	}
	return hours
}

// HasCrews reports whether at least one [[crews]] entry is configured.
func (c *Config) HasCrews() bool { return c != nil && len(c.Crews) > 0 }

// MultiCrew reports whether two or more crews are configured.
func (c *Config) MultiCrew() bool { return c != nil && len(c.Crews) >= 2 }

// CrewBySlug returns the crew with slug, or nil.
func (c *Config) CrewBySlug(slug string) *Crew {
	if c == nil {
		return nil
	}
	for i := range c.Crews {
		if c.Crews[i].Slug == slug {
			return &c.Crews[i]
		}
	}
	return nil
}

// ActiveCrews returns all active crews in config order.
func (c *Config) ActiveCrews() []Crew {
	if c == nil || len(c.Crews) == 0 {
		return nil
	}
	out := make([]Crew, 0, len(c.Crews))
	for _, cr := range c.Crews {
		if cr.Active {
			out = append(out, cr)
		}
	}
	return out
}

// EligibleCrews returns the active crews that may take bookings of et, in
// config order. When no crews are configured, it returns nil. When et.Crews
// is empty, every active crew is eligible.
func (c *Config) EligibleCrews(et *EventType) []Crew {
	if c == nil || len(c.Crews) == 0 {
		return nil
	}
	var allowed map[string]bool
	if et != nil && len(et.Crews) > 0 {
		allowed = make(map[string]bool, len(et.Crews))
		for _, slug := range et.Crews {
			allowed[slug] = true
		}
	}
	out := make([]Crew, 0, len(c.Crews))
	for _, cr := range c.Crews {
		if !cr.Active {
			continue
		}
		if allowed != nil && !allowed[cr.Slug] {
			continue
		}
		out = append(out, cr)
	}
	return out
}

// CrewBusySources returns the calendar busy sources that apply to crewSlug:
// sources explicitly bound to that crew plus any configured calendar source
// not bound to any crew (shop-wide calendars). In single-crew mode or when
// crewSlug is empty, all configured calendar sources are returned.
func (c *Config) CrewBusySources(crewSlug string) []string {
	all := c.Calendar.Sources()
	if len(all) == 0 || !c.HasCrews() || crewSlug == "" {
		return all
	}
	boundAnywhere := map[string]bool{}
	boundToCrew := map[string]bool{}
	for _, cr := range c.Crews {
		for _, src := range cr.Calendars {
			boundAnywhere[src] = true
			if cr.Slug == crewSlug {
				boundToCrew[src] = true
			}
		}
	}
	out := make([]string, 0, len(all))
	for _, src := range all {
		if boundToCrew[src] || !boundAnywhere[src] {
			out = append(out, src)
		}
	}
	return out
}

// CrewOverrideHours returns the merged date-override map for crewSlug:
// shop-level overrides and crew-specific overrides on the same date are
// intersected, so a closed day on either side closes it.
func (c *Config) CrewOverrideHours(crewSlug string) map[string][]slots.TimeRange {
	base := c.OverrideHours()
	cr := c.CrewBySlug(crewSlug)
	if cr == nil || len(cr.Overrides) == 0 {
		return base
	}
	out := make(map[string][]slots.TimeRange, len(base)+len(cr.Overrides))
	maps.Copy(out, base)
	for _, o := range cr.Overrides {
		if shopRanges, exists := out[o.Date]; exists {
			out[o.Date] = slots.IntersectRanges(shopRanges, o.ranges)
		} else {
			out[o.Date] = o.ranges
		}
	}
	return out
}

type rawCrew struct {
	Slug      string         `toml:"slug"`
	Name      string         `toml:"name"`
	Active    *bool          `toml:"active"`
	Hours     *rawHours      `toml:"hours"`
	Overrides []DateOverride `toml:"override"`
	Calendars []string       `toml:"calendars"`
}

func parseCrews(rel string, raw []rawCrew, cal Calendar) ([]Crew, []FieldError) {
	if len(raw) == 0 {
		return nil, nil
	}
	var errs []FieldError
	validSources := map[string]bool{}
	for _, src := range cal.Sources() {
		validSources[src] = true
	}
	seen := map[string]bool{}
	out := make([]Crew, 0, len(raw))
	for i, rc := range raw {
		prefix := fmt.Sprintf("crews[%d]", i)
		bad := func(k, msg string) {
			errs = append(errs, FieldError{File: rel, Key: prefix + "." + k, Msg: msg})
		}
		slug := strings.TrimSpace(rc.Slug)
		switch {
		case !validSlug(slug):
			bad("slug", "must match [a-z0-9][a-z0-9-]*")
		case len(slug) > maxSlugLen:
			bad("slug", fmt.Sprintf("must be at most %d characters", maxSlugLen))
		case seen[slug]:
			bad("slug", fmt.Sprintf("%q is used twice", slug))
		}
		seen[slug] = true

		name := strings.TrimSpace(rc.Name)
		switch {
		case name == "":
			bad("name", "must not be empty")
		case hasControl(name) || utf8.RuneCountInString(name) > 80:
			bad("name", "must be a single line of at most 80 characters")
		}

		active := true
		if rc.Active != nil {
			active = *rc.Active
		}

		var hours [7][]TimeRange
		hasHours := false
		if rc.Hours != nil {
			hasHours = true
			var herrs []FieldError
			hours, herrs = parseHours(rel, *rc.Hours)
			for _, he := range herrs {
				errs = append(errs, FieldError{File: rel, Key: prefix + "." + he.Key, Msg: he.Msg})
			}
		}

		if len(rc.Overrides) > 0 {
			oerrs := validateOverrides(rel, rc.Overrides)
			for _, oe := range oerrs {
				errs = append(errs, FieldError{File: rel, Key: prefix + "." + oe.Key, Msg: oe.Msg})
			}
		}

		seenCal := map[string]bool{}
		var cals []string
		for _, c := range rc.Calendars {
			c = strings.TrimSpace(c)
			if c == "" {
				bad("calendars", "calendar source must not be empty")
				continue
			}
			if seenCal[c] {
				bad("calendars", fmt.Sprintf("%q is listed twice", c))
				continue
			}
			seenCal[c] = true
			if !validSources[c] {
				bad("calendars", fmt.Sprintf("unknown calendar source %q (must match a configured busy calendar)", c))
				continue
			}
			cals = append(cals, c)
		}

		out = append(out, Crew{
			Slug:      slug,
			Name:      name,
			Active:    active,
			Hours:     hours,
			HasHours:  hasHours,
			Overrides: rc.Overrides,
			Calendars: cals,
		})
	}
	return out, errs
}

func validateEventTypeCrews(rel string, et *EventType, crews []Crew) []FieldError {
	if len(et.Crews) == 0 {
		return nil
	}
	known := map[string]bool{}
	for _, cr := range crews {
		known[cr.Slug] = true
	}
	var errs []FieldError
	for _, slug := range et.Crews {
		if !known[slug] {
			errs = append(errs, FieldError{
				File: rel,
				Key:  "crews",
				Msg:  fmt.Sprintf("unknown crew %q (define it under [[crews]] in config.toml)", slug),
			})
		}
	}
	return errs
}

func writeCrewsTOML(b *strings.Builder, crews []Crew) {
	for _, cr := range crews {
		b.WriteString("\n[[crews]]\n")
		fmt.Fprintf(b, "slug = %s\n", tomlString(cr.Slug))
		fmt.Fprintf(b, "name = %s\n", tomlString(cr.Name))
		if !cr.Active {
			b.WriteString("active = false\n")
		}
		if len(cr.Calendars) > 0 {
			fmt.Fprintf(b, "calendars = %s\n", tomlStringSlice(cr.Calendars))
		}
		if cr.HasHours {
			b.WriteString("\n[crews.hours]\n")
			for _, wd := range weekdayOrder {
				ranges := cr.Hours[wd]
				if len(ranges) == 0 {
					continue
				}
				vals := make([]string, len(ranges))
				for i, r := range ranges {
					vals[i] = formatTimeOfDay(r.Start) + "-" + formatTimeOfDay(r.End)
				}
				fmt.Fprintf(b, "%s = %s\n", weekdayKey(wd), tomlStringSlice(vals))
			}
		}
		for _, o := range cr.Overrides {
			fmt.Fprintf(b, "\n[[crews.override]]\ndate = %s\n", tomlString(o.Date))
			if o.Label != "" {
				fmt.Fprintf(b, "label = %s\n", tomlString(o.Label))
			}
			if o.Closed {
				b.WriteString("closed = true\n")
			}
			if len(o.Hours) > 0 {
				fmt.Fprintf(b, "hours = %s\n", tomlStringSlice(o.Hours))
			}
		}
	}
}

// CrewHasCalendar reports whether cr is bound to source.
func (cr Crew) HasCalendar(source string) bool {
	return slices.Contains(cr.Calendars, source)
}
