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
		{davTOML("a", "http://caldav.example.com/", ""), "calendar.caldav[0].url: must be an https URL"},
		{davTOML("a", "https://u:p@caldav.example.com/", ""), "calendar.caldav[0].url"},
		{davTOML("a", "webcal://caldav.example.com/", ""), "calendar.caldav[0].url"},
		{davTOML("A", "https://caldav.example.com/", ""), "calendar.caldav[0].name"},
		{davTOML("a", "https://x.example/", "write = true\n") + davTOML("b", "https://y.example/", "write = true\n"), "calendar.caldav[1].write: only one"},
		{davTOML("a", "https://x.example/", "") + davTOML("a", "https://y.example/", ""), "calendar.caldav[1].name: \"a\" is used twice"},
		{davTOML("a", "https://x.example/", "busy = false\n"), "calendar.caldav[0].busy"},
		{"[[calendar.caldav]]\nname = \"a\"\nurl = \"https://x.example/\"\nusername = \"u\"\n", "calendar.caldav[0].password_file: set exactly one"},
		{"[[calendar.caldav]]\nname = \"a\"\nurl = \"https://x.example/\"\npassword_env = \"P\"\n", "calendar.caldav[0].username: must not be empty"},
		{"[[calendar.caldav]]\nname = \"a\"\nurl = \"https://x.example/\"\nusername = \"u\"\npassword = \"p\"\n", "unknown key"},
	}
	for _, tt := range tests {
		_, err := loadCalendar(t, tt.body)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: err = %v, want %q", tt.body, err, tt.want)
		}
	}
}

func davTOML(name, url, extra string) string {
	return "[[calendar.caldav]]\nname = \"" + name + "\"\nurl = \"" + url + "\"\nusername = \"u\"\npassword_file = \"secrets/p\"\n" + extra
}

func TestCalDAVConfig(t *testing.T) {
	c, err := loadCalendar(t, davTOML("icloud", "https://caldav.icloud.com/123/calendars/home", "")+
		davTOML("lan", "http://192.168.1.10:5232/user/cal/", "busy = false\nwrite = true\n")+
		davTOML("local", "http://localhost:5232/cal/", ""))
	if err != nil {
		t.Fatal(err)
	}
	cal := c.Calendar
	if got := cal.Sources(); !reflect.DeepEqual(got, []string{"caldav:icloud", "caldav:local"}) {
		t.Errorf("Sources = %v (a write-only calendar is no busy source)", got)
	}
	if cal.CalDAV[0].URL != "https://caldav.icloud.com/123/calendars/home/" || !cal.CalDAV[0].Busy || cal.CalDAV[0].Write {
		t.Errorf("icloud = %+v (trailing slash, busy by default, no write)", cal.CalDAV[0])
	}
	if w := cal.CalDAVWriter(); w == nil || w.Name != "lan" || !cal.WritesBack() || !cal.Configured() {
		t.Errorf("writer = %+v", w)
	}
	o := cal.Origins()
	if !strings.HasPrefix(o["caldav:icloud"], "sha256:") || strings.Contains(o["caldav:icloud"], "icloud") {
		t.Errorf("origin = %q", o["caldav:icloud"])
	}
}
