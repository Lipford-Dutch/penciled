// Package tz formats IANA time zone names for display and builds ordered
// option lists for HTML <select> elements.
package tz

import (
	"sort"
	"strings"
)

// Option is one choice in a time zone <select>: Value is always the IANA name,
// and Label is the human-friendly display name.
type Option struct {
	Value string
	Label string
}

// Group is a labelled <optgroup> of time zone options.
type Group struct {
	Label   string
	Options []Option
}

// commonZones lists frequently used US, Canada, UK/EU, and Australia/NZ zones
// (plus UTC) shown first in time zone selectors.
var commonZones = []string{
	// United States
	"America/New_York",
	"America/Chicago",
	"America/Denver",
	"America/Phoenix",
	"America/Los_Angeles",
	"America/Anchorage",
	"Pacific/Honolulu",
	// Canada
	"America/Toronto",
	"America/Winnipeg",
	"America/Edmonton",
	"America/Vancouver",
	"America/Halifax",
	"America/St_Johns",
	// UK and EU
	"Europe/London",
	"Europe/Dublin",
	"Europe/Lisbon",
	"Europe/Paris",
	"Europe/Berlin",
	"Europe/Brussels",
	"Europe/Madrid",
	"Europe/Rome",
	"Europe/Zurich",
	"Europe/Vienna",
	"Europe/Warsaw",
	"Europe/Athens",
	"Europe/Helsinki",
	// Australia and New Zealand
	"Australia/Sydney",
	"Australia/Melbourne",
	"Australia/Brisbane",
	"Australia/Adelaide",
	"Australia/Perth",
	"Pacific/Auckland",
	// Universal
	"UTC",
}

// genericNames maps IANA zones that have a widely recognised regional name to
// that generic (DST-neutral) name. Label combines it with the city, e.g.
// "Eastern Time (New York)".
var genericNames = map[string]string{
	// North America — Eastern
	"America/New_York":             "Eastern Time",
	"America/Detroit":              "Eastern Time",
	"America/Toronto":              "Eastern Time",
	"America/Iqaluit":              "Eastern Time",
	"America/Indiana/Indianapolis": "Eastern Time",
	"America/Indiana/Marengo":      "Eastern Time",
	"America/Indiana/Petersburg":   "Eastern Time",
	"America/Indiana/Vevay":        "Eastern Time",
	"America/Indiana/Vincennes":    "Eastern Time",
	"America/Indiana/Winamac":      "Eastern Time",
	"America/Kentucky/Louisville":  "Eastern Time",
	"America/Kentucky/Monticello":  "Eastern Time",
	// North America — Central
	"America/Chicago":                "Central Time",
	"America/Winnipeg":               "Central Time",
	"America/Menominee":              "Central Time",
	"America/Indiana/Knox":           "Central Time",
	"America/Indiana/Tell_City":      "Central Time",
	"America/North_Dakota/Beulah":    "Central Time",
	"America/North_Dakota/Center":    "Central Time",
	"America/North_Dakota/New_Salem": "Central Time",
	"America/Rankin_Inlet":           "Central Time",
	"America/Resolute":               "Central Time",
	"America/Regina":                 "Central Time",
	"America/Swift_Current":          "Central Time",
	"America/Mexico_City":            "Central Time",
	"America/Monterrey":              "Central Time",
	"America/Merida":                 "Central Time",
	"America/Matamoros":              "Central Time",
	"America/Bahia_Banderas":         "Central Time",
	// North America — Mountain
	"America/Denver":        "Mountain Time",
	"America/Boise":         "Mountain Time",
	"America/Phoenix":       "Mountain Time",
	"America/Edmonton":      "Mountain Time",
	"America/Cambridge_Bay": "Mountain Time",
	"America/Inuvik":        "Mountain Time",
	"America/Dawson_Creek":  "Mountain Time",
	"America/Fort_Nelson":   "Mountain Time",
	"America/Ciudad_Juarez": "Mountain Time",
	"America/Ojinaga":       "Mountain Time",
	// North America — Pacific, Alaska, Hawaii, Atlantic, Newfoundland
	"America/Los_Angeles": "Pacific Time",
	"America/Vancouver":   "Pacific Time",
	"America/Tijuana":     "Pacific Time",
	"America/Whitehorse":  "Pacific Time",
	"America/Dawson":      "Pacific Time",
	"America/Anchorage":   "Alaska Time",
	"America/Juneau":      "Alaska Time",
	"America/Metlakatla":  "Alaska Time",
	"America/Nome":        "Alaska Time",
	"America/Sitka":       "Alaska Time",
	"America/Yakutat":     "Alaska Time",
	"Pacific/Honolulu":    "Hawaii Time",
	"America/Adak":        "Hawaii-Aleutian Time",
	"America/Halifax":     "Atlantic Time",
	"America/Moncton":     "Atlantic Time",
	"America/Glace_Bay":   "Atlantic Time",
	"America/Goose_Bay":   "Atlantic Time",
	"America/Puerto_Rico": "Atlantic Time",
	"Atlantic/Bermuda":    "Atlantic Time",
	"America/St_Johns":    "Newfoundland Time",
	// UK, Ireland and Europe
	"Europe/London":    "UK Time",
	"Europe/Dublin":    "Ireland Time",
	"Europe/Lisbon":    "Western European Time",
	"Atlantic/Canary":  "Western European Time",
	"Atlantic/Madeira": "Western European Time",
	"Atlantic/Faroe":   "Western European Time",
	"Europe/Andorra":   "Central European Time",
	"Europe/Belgrade":  "Central European Time",
	"Europe/Berlin":    "Central European Time",
	"Europe/Brussels":  "Central European Time",
	"Europe/Budapest":  "Central European Time",
	"Europe/Gibraltar": "Central European Time",
	"Europe/Madrid":    "Central European Time",
	"Europe/Malta":     "Central European Time",
	"Europe/Paris":     "Central European Time",
	"Europe/Prague":    "Central European Time",
	"Europe/Rome":      "Central European Time",
	"Europe/Tirane":    "Central European Time",
	"Europe/Vienna":    "Central European Time",
	"Europe/Warsaw":    "Central European Time",
	"Europe/Zurich":    "Central European Time",
	"Europe/Athens":    "Eastern European Time",
	"Europe/Bucharest": "Eastern European Time",
	"Europe/Chisinau":  "Eastern European Time",
	"Europe/Helsinki":  "Eastern European Time",
	"Europe/Kyiv":      "Eastern European Time",
	"Europe/Riga":      "Eastern European Time",
	"Europe/Sofia":     "Eastern European Time",
	"Europe/Tallinn":   "Eastern European Time",
	"Europe/Vilnius":   "Eastern European Time",
	"Asia/Nicosia":     "Eastern European Time",
	// Australia and New Zealand
	"Australia/Sydney":      "Australian Eastern Time",
	"Australia/Melbourne":   "Australian Eastern Time",
	"Australia/Brisbane":    "Australian Eastern Time",
	"Australia/Hobart":      "Australian Eastern Time",
	"Australia/Lindeman":    "Australian Eastern Time",
	"Australia/Adelaide":    "Australian Central Time",
	"Australia/Broken_Hill": "Australian Central Time",
	"Australia/Darwin":      "Australian Central Time",
	"Australia/Perth":       "Australian Western Time",
	"Pacific/Auckland":      "New Zealand Time",
	// Other widely recognised generic names
	"Asia/Tokyo":          "Japan Time",
	"Asia/Seoul":          "Korea Time",
	"Asia/Kolkata":        "India Time",
	"Asia/Shanghai":       "China Time",
	"Asia/Dubai":          "Gulf Time",
	"America/Sao_Paulo":   "Brasilia Time",
	"Africa/Johannesburg": "South Africa Time",
	"Africa/Nairobi":      "East Africa Time",
	"Africa/Lagos":        "West Africa Time",
}

// Label turns an IANA time zone name into a human-friendly label such as
// "Eastern Time (New York)", using the zone's generic name where it has one
// and the city name otherwise.
func Label(iana string) string {
	iana = strings.TrimSpace(iana)
	if iana == "" {
		return ""
	}
	if iana == "UTC" || iana == "Etc/UTC" {
		return "UTC"
	}
	city := cityName(iana)
	if gen, ok := genericNames[iana]; ok {
		return gen + " (" + city + ")"
	}
	return city
}

func cityName(iana string) string {
	if i := strings.LastIndexByte(iana, '/'); i >= 0 && i+1 < len(iana) {
		iana = iana[i+1:]
	}
	name := strings.ReplaceAll(iana, "_", " ")
	if name == "St Johns" {
		return "St. John's"
	}
	return name
}

// Groups returns time zone options grouped with common zones first (US,
// Canada, UK and EU, Australia/NZ, UTC), followed by all remaining canonical
// IANA zones (plus any extra zones passed in). Each option's Value is the
// IANA name and its Label is the friendly display name.
func Groups(extra ...string) []Group {
	seen := make(map[string]bool, len(ianaZones)+len(extra))
	common := make([]Option, 0, len(commonZones))
	for _, z := range commonZones {
		if !seen[z] {
			seen[z] = true
			common = append(common, Option{Value: z, Label: Label(z)})
		}
	}

	restNames := make([]string, 0, len(ianaZones)+len(extra))
	for _, z := range ianaZones {
		if !seen[z] {
			seen[z] = true
			restNames = append(restNames, z)
		}
	}
	for _, z := range extra {
		z = strings.TrimSpace(z)
		if z != "" && !seen[z] {
			seen[z] = true
			restNames = append(restNames, z)
		}
	}
	sort.Strings(restNames)

	rest := make([]Option, len(restNames))
	for i, z := range restNames {
		rest[i] = Option{Value: z, Label: Label(z)}
	}

	return []Group{
		{Label: "Common time zones", Options: common},
		{Label: "All other time zones", Options: rest},
	}
}

// All returns all canonical IANA time zone names (plus any extra) in sorted
// order.
func All(extra ...string) []string {
	seen := make(map[string]bool, len(ianaZones)+len(extra))
	out := make([]string, 0, len(ianaZones)+len(extra))
	for _, z := range ianaZones {
		if !seen[z] {
			seen[z] = true
			out = append(out, z)
		}
	}
	for _, z := range extra {
		z = strings.TrimSpace(z)
		if z != "" && !seen[z] {
			seen[z] = true
			out = append(out, z)
		}
	}
	sort.Strings(out)
	return out
}
