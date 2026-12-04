package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// loadArea writes a config with the given [service_area] TOML and loads it.
func loadArea(t *testing.T, area string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	body := "[business]\nname = \"B\"\ntime_zone = \"UTC\"\n" + area
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(dir)
	return cfg, err
}

const sampleArea = `
[service_area]
postal_codes = ["321", "sw1a"]
outside_message = "We do not travel there yet."

[[service_area.zones]]
name = "north"
postal_codes = ["3210", "SW1A 1"]

[[service_area.zones]]
name = "north-east"
postal_codes = ["32105"]

[[service_area.zones]]
name = "south"
postal_codes = ["3211"]

[[service_area.travel]]
from = "north"
to = "south"
minutes = 45
`

func TestServiceAreaMatching(t *testing.T) {
	cfg, err := loadArea(t, sampleArea)
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Service
	for _, tt := range []struct {
		postal string
		covers bool
		zone   string
	}{
		{"32101", true, "north"},
		{"32105", true, "north-east"}, // the longest prefix wins
		{"32105-1234", true, "north-east"},
		{"32110", true, "south"},
		{"32199", true, ""},
		{"sw1a 1aa", true, "north"},
		{"SW1A2AA", true, ""},
		{"90210", false, ""},
		{"3", false, ""},
	} {
		if got := a.Covers(tt.postal); got != tt.covers {
			t.Errorf("Covers(%q) = %v, want %v", tt.postal, got, tt.covers)
		}
		if got := a.ZoneOf(tt.postal); got != tt.zone {
			t.Errorf("ZoneOf(%q) = %q, want %q", tt.postal, got, tt.zone)
		}
	}
	if a.OutsideMessage != "We do not travel there yet." {
		t.Errorf("message = %q", a.OutsideMessage)
	}
	for _, tt := range []struct {
		from, to string
		want     time.Duration
		ok       bool
	}{
		{"north", "south", 45 * time.Minute, true},
		{"south", "north", 45 * time.Minute, true},
		{"north", "north", 0, true},
		{"north", "north-east", 0, false},
		{"", "", 0, false},
	} {
		got, ok := a.TravelTime(tt.from, tt.to)
		if got != tt.want || ok != tt.ok {
			t.Errorf("TravelTime(%q, %q) = %v %v, want %v %v", tt.from, tt.to, got, ok, tt.want, tt.ok)
		}
	}
}

func TestServiceAreaDefaults(t *testing.T) {
	cfg, err := loadArea(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Service.Covers("anything") || cfg.Service.OutsideMessage != DefaultOutsideMessage {
		t.Errorf("empty area = %+v", cfg.Service)
	}
}

func TestServiceAreaValidation(t *testing.T) {
	for _, tt := range []struct{ area, err string }{
		{"[service_area]\npostal_codes = [\"32!\"]\n", "service_area.postal_codes"},
		{"[[service_area.zones]]\nname = \"a\"\npostal_codes = [\"321\"]\n[[service_area.zones]]\nname = \"b\"\npostal_codes = [\"32 1\"]\n",
			`config.toml: service_area.zones[1].postal_codes: 321 is already in zone "a"`},
		{"[[service_area.zones]]\nname = \"a\"\npostal_codes = [\"321\"]\n[[service_area.travel]]\nfrom = \"a\"\nto = \"nowhere\"\nminutes = 5\n",
			`config.toml: service_area.travel[0].to: unknown zone "nowhere"`},
		{"[[service_area.zones]]\nname = \"a\"\npostal_codes = [\"321\"]\n[[service_area.travel]]\nfrom = \"a\"\nto = \"a\"\n",
			"service_area.travel[0].minutes: must be set"},
		{"[[service_area.zones]]\nname = \"A B\"\npostal_codes = [\"321\"]\n", "service_area.zones[0].name"},
		{"[[service_area.zones]]\nname = \"a\"\n", "service_area.zones[0].postal_codes: must list"},
		{"[service_area]\nradius = 5\n", "service_area.radius: unknown key"},
		{"[server]\nday_sheet_secret_file = \"/etc/x\"\n", "server.day_sheet_secret_file: must be relative"},
	} {
		_, err := loadArea(t, tt.area)
		if err == nil || !strings.Contains(err.Error(), tt.err) {
			t.Errorf("%q: err = %v, want %q", tt.area, err, tt.err)
		}
	}
}

func TestEventTypeVisitKeys(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[business]\nname = \"B\"\ntime_zone = \"UTC\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "types"), 0o755); err != nil {
		t.Fatal(err)
	}
	base := "name = \"V\"\nkind = \"exact\"\nlength = \"1h\"\nhow_far_ahead = \"7d\"\n"
	write := func(extra string) error {
		if err := os.WriteFile(filepath.Join(dir, "types", "v.toml"), []byte(base+extra), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, err := Load(dir)
		return err
	}
	if err := write("needs_address = true\ntravel_buffer = \"30m\"\n"); err != nil {
		t.Fatal(err)
	}
	_, et, _ := LoadType(dir, "v")
	if !et.NeedsAddress || et.TravelBuffer != 30*time.Minute {
		t.Errorf("type = %+v", et)
	}
	if err := write("travel_buffer = \"30m\"\n"); err == nil || !strings.Contains(err.Error(), "types/v.toml: travel_buffer: only applies with needs_address") {
		t.Errorf("travel_buffer without needs_address: %v", err)
	}
	if err := write("needs_address = true\ntravel_buffer = \"-5m\"\n"); err == nil || !strings.Contains(err.Error(), "travel_buffer") {
		t.Errorf("negative travel_buffer: %v", err)
	}
}

func TestDaySheetSecret(t *testing.T) {
	dir := t.TempDir()
	if _, err := (Server{}).DaySheetSecret(dir); err != ErrNoDaySheet {
		t.Errorf("unset: %v", err)
	}
	t.Setenv("DAY_SECRET", "short")
	s := Server{DaySheetSecretEnv: "DAY_SECRET"}
	if _, err := s.DaySheetSecret(dir); err == nil || !strings.Contains(err.Error(), "at least 24") {
		t.Errorf("short: %v", err)
	}
	t.Setenv("DAY_SECRET", strings.Repeat("x", 24))
	if v, err := s.DaySheetSecret(dir); err != nil || v != strings.Repeat("x", 24) {
		t.Errorf("ok: %q %v", v, err)
	}
}

func TestInitSampleServiceSetup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fresh")
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	cfg, et, err := LoadType(dir, "estimate-visit")
	if err != nil {
		t.Fatal(err)
	}
	if !et.NeedsAddress || et.Kind != "window" || et.Windows[0].End-et.Windows[0].Start != 120 {
		t.Errorf("sample visit = %+v", et)
	}
	a := cfg.Service
	if len(a.Zones) != 2 || !a.Covers("32101") || a.Covers("90210") {
		t.Errorf("sample area = %+v", a)
	}
	if d, ok := a.TravelTime(a.ZoneOf("32101"), a.ZoneOf("32110")); !ok || d != 45*time.Minute {
		t.Errorf("sample travel = %v %v", d, ok)
	}
}
