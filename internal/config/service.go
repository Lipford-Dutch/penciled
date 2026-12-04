package config

import (
	"fmt"
	"strings"
	"time"
)

// DefaultOutsideMessage is what a visitor outside the service area is told
// when [service_area] outside_message is not set.
const DefaultOutsideMessage = "We do not travel to your area yet. Please get in touch with us directly."

// ServiceArea is the [service_area] table: which postal codes are served,
// their zones and the travel time between zones. Codes and prefixes are
// stored normalised (see NormalizePostal).
type ServiceArea struct {
	PostalCodes    []string // codes or prefixes served; empty means no limit
	OutsideMessage string
	Zones          []Zone
	Travel         []TravelEntry
	travel         map[[2]string]time.Duration
}

// TravelEntry is one [[service_area.travel]] row (symmetric between From and To).
type TravelEntry struct {
	From    string
	To      string
	Minutes int
}

// Zone is one [[service_area.zones]] entry.
type Zone struct {
	Name        string
	PostalCodes []string // codes or prefixes, normalised
}

type rawServiceArea struct {
	PostalCodes    []string    `toml:"postal_codes"`
	OutsideMessage string      `toml:"outside_message"`
	Zones          []rawZone   `toml:"zones"`
	Travel         []rawTravel `toml:"travel"`
}

type rawZone struct {
	Name        string   `toml:"name"`
	PostalCodes []string `toml:"postal_codes"`
}

type rawTravel struct {
	From    string `toml:"from"`
	To      string `toml:"to"`
	Minutes *int   `toml:"minutes"`
}

// NormalizePostal upper-cases a postal code and removes spaces and hyphens,
// so "sw1a 1aa" and "SW1A1AA" are the same code.
func NormalizePostal(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '\t' {
			return -1
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(s)))
}

// ValidPostal reports whether a normalised postal code is 1 to 12 letters
// and digits.
func ValidPostal(code string) bool {
	if code == "" || len(code) > 12 {
		return false
	}
	for _, r := range code {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// Covers reports whether postal (in any spelling) is in the service area.
func (a ServiceArea) Covers(postal string) bool {
	if len(a.PostalCodes) == 0 {
		return true
	}
	code := NormalizePostal(postal)
	for _, p := range a.PostalCodes {
		if strings.HasPrefix(code, p) {
			return true
		}
	}
	return false
}

// ZoneOf returns the zone whose longest code or prefix matches postal, or ""
// when no zone does.
func (a ServiceArea) ZoneOf(postal string) string {
	code := NormalizePostal(postal)
	zone, best := "", 0
	for _, z := range a.Zones {
		for _, p := range z.PostalCodes {
			if len(p) > best && strings.HasPrefix(code, p) {
				zone, best = z.Name, len(p)
			}
		}
	}
	return zone
}

// TravelTime returns the travel time between two zones from the table. One
// row covers both directions; a zone to itself is 0 unless a row says
// otherwise. ok is false when the table has no answer.
func (a ServiceArea) TravelTime(from, to string) (time.Duration, bool) {
	if d, ok := a.travel[[2]string{from, to}]; ok {
		return d, true
	}
	if from == to && from != "" && a.hasZone(from) {
		return 0, true
	}
	return 0, false
}

func (a ServiceArea) hasZone(name string) bool {
	for _, z := range a.Zones {
		if z.Name == name {
			return true
		}
	}
	return false
}

// parseServiceArea validates [service_area].
func parseServiceArea(rel string, raw rawServiceArea) (ServiceArea, []FieldError) {
	var errs []FieldError
	bad := func(key, msg string) {
		errs = append(errs, FieldError{File: rel, Key: "service_area." + key, Msg: msg})
	}
	a := ServiceArea{OutsideMessage: strings.TrimSpace(raw.OutsideMessage), travel: map[[2]string]time.Duration{}}
	if a.OutsideMessage == "" {
		a.OutsideMessage = DefaultOutsideMessage
	} else if hasNonNewlineControl(a.OutsideMessage) || len(a.OutsideMessage) > 500 {
		bad("outside_message", "must be at most 500 characters with no control characters")
	}
	var msg string
	if a.PostalCodes, msg = postalList(raw.PostalCodes); msg != "" {
		bad("postal_codes", msg)
	}
	owner := map[string]string{} // code or prefix -> zone
	for i, rz := range raw.Zones {
		key := fmt.Sprintf("zones[%d]", i)
		z := Zone{Name: strings.TrimSpace(rz.Name)}
		switch {
		case !validSlug(z.Name):
			bad(key+".name", "must match [a-z0-9][a-z0-9-]*")
		case a.hasZone(z.Name):
			bad(key+".name", fmt.Sprintf("zone %q is defined twice", z.Name))
		}
		if z.PostalCodes, msg = postalList(rz.PostalCodes); msg != "" {
			bad(key+".postal_codes", msg)
		} else if len(z.PostalCodes) == 0 {
			bad(key+".postal_codes", "must list at least one code or prefix")
		}
		for _, p := range z.PostalCodes {
			if other, taken := owner[p]; taken && other != z.Name {
				bad(key+".postal_codes", fmt.Sprintf("%s is already in zone %q; a code may belong to one zone only", p, other))
			}
			owner[p] = z.Name
		}
		a.Zones = append(a.Zones, z)
	}
	for i, rt := range raw.Travel {
		key := fmt.Sprintf("travel[%d]", i)
		from, to := strings.TrimSpace(rt.From), strings.TrimSpace(rt.To)
		if !a.hasZone(from) {
			bad(key+".from", fmt.Sprintf("unknown zone %q", rt.From))
		}
		if !a.hasZone(to) {
			bad(key+".to", fmt.Sprintf("unknown zone %q", rt.To))
		}
		switch {
		case rt.Minutes == nil:
			bad(key+".minutes", "must be set")
		case *rt.Minutes < 0 || *rt.Minutes > 24*60:
			bad(key+".minutes", "must be between 0 and 1440")
		default:
			if _, dup := a.travel[[2]string{from, to}]; dup {
				bad(key, fmt.Sprintf("%s to %s is given twice", from, to))
			}
			d := time.Duration(*rt.Minutes) * time.Minute
			a.travel[[2]string{from, to}], a.travel[[2]string{to, from}] = d, d
			a.Travel = append(a.Travel, TravelEntry{From: from, To: to, Minutes: *rt.Minutes})
		}
	}
	return a, errs
}

// postalList normalises a list of codes or prefixes.
func postalList(in []string) ([]string, string) {
	out := make([]string, 0, len(in))
	for _, s := range in {
		code := NormalizePostal(s)
		if !ValidPostal(code) {
			return nil, fmt.Sprintf("%q is not a postal code or prefix (letters and digits, at most 12)", s)
		}
		out = append(out, code)
	}
	return out, ""
}
