package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const sampleConfigTOML = `[business]
name = "My Business"
time_zone = "America/New_York"

# Where the web server listens and the address used in links to it.
# [server]
# addr = "127.0.0.1:3003"
# base_url = "https://book.example.com"

# Calendars: busy time is read from these, and bookings written to Google
# or a CalDAV calendar (Apple iCloud, Fastmail, Nextcloud ...).
# See docs/config.md, docs/google-calendar.md and docs/caldav.md.
# [calendar]
# refresh = "15m"
#
# [[calendar.ics]]
# name = "work"
# url = "https://example.com/work.ics"
#
# [[calendar.caldav]]
# name = "icloud"
# url = "https://caldav.icloud.com/"
# username = "you@icloud.com"
# password_file = "secrets/caldav_icloud_password"
# busy = true
# write = false
#
# [calendar.google]
# client_id = "1234-abc.apps.googleusercontent.com"
# client_secret_file = "secrets/google_client_secret"
# busy = ["primary"]
# write = "primary"

# Service area for visits (event types with needs_address = true). Visitors
# give their postal code first; one outside these codes is told
# outside_message and books nothing. Codes may be whole codes or prefixes.
# Replace these sample codes with your own. See docs/service-business.md.
[service_area]
postal_codes = ["321"]
outside_message = "We do not travel to your area yet. Call us and we will see what we can do."

# Zones group postal codes so travel time can differ by area. A code belongs
# to one zone; the longest matching prefix wins.
[[service_area.zones]]
name = "north"
postal_codes = ["3210"]

[[service_area.zones]]
name = "south"
postal_codes = ["3211"]

# Minutes of travel between two zones; one row covers both directions. A
# zone to itself is 0 minutes. Without a row, a visit type's travel_buffer
# is used.
[[service_area.travel]]
from = "north"
to = "south"
minutes = 45
`

const sampleWindowTypeTOML = `# Service style: a visit to the customer's address in a two-hour arrival
# window, each window taking a number of jobs.
name = "Estimate visit"
kind = "window"
length = "1h"
buffer_before = "0m"
buffer_after = "0m"
minimum_notice = "24h"
how_far_ahead = "21d"
daily_cap = 5
needs_address = true   # ask for the address and check [service_area]
travel_buffer = "30m"  # travel kept between jobs when the zone table has no answer

[[windows]]
start = "08:00"
end = "10:00"
capacity = 2

[[windows]]
start = "10:00"
end = "12:00"
capacity = 2

[[windows]]
start = "13:00"
end = "15:00"
capacity = 1

[hours]
mon = ["08:00-15:00"]
tue = ["08:00-15:00"]
wed = ["08:00-15:00"]
thu = ["08:00-15:00"]
fri = ["08:00-15:00"]
`

const sampleExactTypeTOML = `# Meeting style: exact start times. The file name is the slug and URL path.
name = "Intro call"
kind = "exact"
length = "30m"
buffer_before = "0m"
buffer_after = "10m"
minimum_notice = "4h"
how_far_ahead = "30d"
daily_cap = 6

[hours]
mon = ["09:00-12:00", "13:00-17:00"]
tue = ["09:00-12:00", "13:00-17:00"]
wed = ["09:00-12:00", "13:00-17:00"]
thu = ["09:00-12:00", "13:00-17:00"]
fri = ["09:00-12:00"]
`

// Init creates a data folder with a sample config, one exact event type and
// one window event type. It refuses a non-empty directory.
func Init(dir string) error {
	if dir == "" {
		return errors.New("directory path must not be empty")
	}
	info, err := os.Stat(dir)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s: exists and is not a directory", dir)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("%s: directory is not empty", dir)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	typesDir := filepath.Join(dir, "types")
	if err := os.MkdirAll(typesDir, 0o755); err != nil {
		return err
	}
	files := []struct {
		path    string
		content string
		perm    os.FileMode
	}{
		{filepath.Join(dir, "config.toml"), sampleConfigTOML, 0o600},
		{filepath.Join(typesDir, "estimate-visit.toml"), sampleWindowTypeTOML, 0o644},
		{filepath.Join(typesDir, "intro-call.toml"), sampleExactTypeTOML, 0o644},
	}
	for _, f := range files {
		if err := os.WriteFile(f.path, []byte(f.content), f.perm); err != nil {
			return err
		}
	}
	return nil
}
