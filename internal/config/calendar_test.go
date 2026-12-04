package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func loadCalendar(t *testing.T, body string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	cfg := "[business]\nname = \"B\"\ntime_zone = \"UTC\"\n" + body
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	c, _, err := Load(dir)
	return c, err
}

func TestCalendarDefaults(t *testing.T) {
	c, err := loadCalendar(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Calendar.Refresh != DefaultRefresh || c.Calendar.Google != nil || len(c.Calendar.Sources()) != 0 {
		t.Errorf("empty calendar = %+v", c.Calendar)
	}

	c, err = loadCalendar(t, `
[calendar]
refresh = "5m"

[[calendar.ics]]
name = "work"
url = "webcal://example.com/a.ics?k=1"

[[calendar.ics]]
name = "hey"
url = "http://127.0.0.1:9/hey.ics"

[calendar.google]
client_id = "id"
client_secret_env = "X"
`)
	if err != nil {
		t.Fatal(err)
	}
	cal := c.Calendar
	if cal.Refresh != 5*time.Minute || cal.ICS[0].URL != "https://example.com/a.ics?k=1" {
		t.Errorf("calendar = %+v", cal)
	}
	if cal.Google.Write != "primary" || !reflect.DeepEqual(cal.Google.Busy, []string{"primary"}) {
		t.Errorf("google defaults = %+v", cal.Google)
	}
	want := []string{"ics:work", "ics:hey", "google:primary"}
	if got := cal.Sources(); !reflect.DeepEqual(got, want) {
		t.Errorf("Sources = %v, want %v", got, want)
	}

	c, err = loadCalendar(t, `
[calendar.google]
client_id = "id"
client_secret_file = "secrets/g"
busy = []
write = ""
`)
	if err != nil {
		t.Fatal(err)
	}
	if g := c.Calendar.Google; len(g.Busy) != 0 || g.Write != "" {
		t.Errorf("write-off google = %+v", g)
	}
}

func TestCalendarErrors(t *testing.T) {
	tests := []struct{ body, want string }{
		{"[calendar]\nrefresh = \"30s\"\n", "calendar.refresh: must be at least 1m"},
		{"[calendar]\nrefresh = \"soon\"\n", "calendar.refresh: invalid duration"},
		{"[[calendar.ics]]\nname = \"Work\"\nurl = \"https://x/a.ics\"\n", "calendar.ics[0].name"},
		{"[[calendar.ics]]\nname = \"a\"\nurl = \"https://x/a.ics\"\n[[calendar.ics]]\nname = \"a\"\nurl = \"https://x/b.ics\"\n", "calendar.ics[1].name: \"a\" is used twice"},
		{"[[calendar.ics]]\nname = \"a\"\nurl = \"ftp://x/a.ics\"\n", "calendar.ics[0].url"},
		{"[[calendar.ics]]\nname = \"a\"\nurl = \"/a.ics\"\n", "calendar.ics[0].url"},
		{"[calendar.google]\nclient_secret_env = \"X\"\n", "calendar.google.client_id"},
		{"[calendar.google]\nclient_id = \"i\"\n", "calendar.google.client_secret_file: set exactly one"},
		{"[calendar.google]\nclient_id = \"i\"\nclient_secret_env = \"X\"\nclient_secret_file = \"f\"\n", "set exactly one"},
		{"[calendar.google]\nclient_id = \"i\"\nclient_secret_env = \"X\"\nbusy = [\"a\", \"a\"]\n", "calendar.google.busy"},
		{"[calendar.google]\nclient_id = \"i\"\nclient_secret_env = \"X\"\ntoken = \"t\"\n", "calendar.google.token: unknown key"},
	}
	for _, tt := range tests {
		_, err := loadCalendar(t, tt.body)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: err = %v, want %q", tt.body, err, tt.want)
		}
	}
}
