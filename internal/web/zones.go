package web

import "github.com/Lipford-Dutch/penciled/internal/tz"

// ZoneOptions returns a sorted list of all canonical IANA time zones,
// including any extra zones passed in.
func ZoneOptions(extra ...string) []string {
	return tz.All(extra...)
}
