package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCrewsConfigRoundTripAndHelpers(t *testing.T) {
	dir := t.TempDir()
	cfgTOML := `
[business]
name = "Two Truck Plumbing"
time_zone = "America/New_York"

[[override]]
date = "2027-03-15"
label = "Shop half day"
hours = ["08:00-12:00"]

[[calendar.ics]]
name = "truck-1"
url = "https://example.test/truck1.ics"

[[calendar.ics]]
name = "truck-2"
url = "https://example.test/truck2.ics"

[[calendar.ics]]
name = "shop-holidays"
url = "https://example.test/holidays.ics"

[[crews]]
slug = "truck-1"
name = "Truck 1"
calendars = ["ics:truck-1"]

[crews.hours]
mon = ["08:00-16:00"]
tue = ["08:00-16:00"]

[[crews.override]]
date = "2027-03-15"
label = "Truck 1 off"
closed = true

[[crews]]
slug = "truck-2"
name = "Truck 2"
calendars = ["ics:truck-2"]

[[crews]]
slug = "truck-3"
name = "Truck 3 (Backup)"
active = false
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfgTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "types"), 0o755); err != nil {
		t.Fatal(err)
	}
	etTOML := `
name = "Drain Repair"
kind = "exact"
length = "1h"
minimum_notice = "0m"
how_far_ahead = "30d"
crews = ["truck-1", "truck-2"]

[hours]
mon = ["08:00-17:00"]
tue = ["08:00-17:00"]
`
	if err := os.WriteFile(filepath.Join(dir, "types", "drain-repair.toml"), []byte(etTOML), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, types, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.HasCrews() || !cfg.MultiCrew() {
		t.Fatalf("expected HasCrews and MultiCrew to be true")
	}
	if len(cfg.Crews) != 3 {
		t.Fatalf("len(Crews) = %d, want 3", len(cfg.Crews))
	}
	if len(cfg.ActiveCrews()) != 2 {
		t.Fatalf("len(ActiveCrews) = %d, want 2", len(cfg.ActiveCrews()))
	}
	if !cfg.Crews[0].HasHours || cfg.Crews[1].HasHours {
		t.Fatalf("HasHours mismatch: truck-1=%v truck-2=%v", cfg.Crews[0].HasHours, cfg.Crews[1].HasHours)
	}

	// CrewBusySources: bound calendar is isolated, unbound calendar is shared.
	got1 := cfg.CrewBusySources("truck-1")
	want1 := []string{"ics:truck-1", "ics:shop-holidays"}
	if !reflect.DeepEqual(got1, want1) {
		t.Fatalf("CrewBusySources(truck-1) = %v, want %v", got1, want1)
	}
	got2 := cfg.CrewBusySources("truck-2")
	want2 := []string{"ics:truck-2", "ics:shop-holidays"}
	if !reflect.DeepEqual(got2, want2) {
		t.Fatalf("CrewBusySources(truck-2) = %v, want %v", got2, want2)
	}

	// CrewOverrideHours: truck-1 overrides 2027-03-15 as closed, truck-2 inherits shop half day.
	ov1 := cfg.CrewOverrideHours("truck-1")
	if ranges, ok := ov1["2027-03-15"]; !ok || len(ranges) != 0 {
		t.Fatalf("truck-1 override 2027-03-15 = %v (ok=%v), want closed", ranges, ok)
	}
	ov2 := cfg.CrewOverrideHours("truck-2")
	if ranges, ok := ov2["2027-03-15"]; !ok || len(ranges) != 1 {
		t.Fatalf("truck-2 override 2027-03-15 = %v (ok=%v), want 1 range", ranges, ok)
	}

	// EligibleCrews respects et.Crews and active flag.
	if len(types) != 1 {
		t.Fatalf("len(types) = %d, want 1", len(types))
	}
	elig := cfg.EligibleCrews(types[0])
	if len(elig) != 2 || elig[0].Slug != "truck-1" || elig[1].Slug != "truck-2" {
		t.Fatalf("EligibleCrews = %+v", elig)
	}

	// Round-trip through SaveConfig and SaveEventType.
	h, err := ConfigHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveConfig(dir, cfg, h); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	th, err := EventTypeHash(dir, "drain-repair")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveEventType(dir, types[0], th); err != nil {
		t.Fatalf("SaveEventType: %v", err)
	}
	cfg2, types2, err := Load(dir)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if len(cfg2.Crews) != 3 || !cfg2.Crews[0].HasHours || len(cfg2.Crews[0].Overrides) != 1 {
		t.Fatalf("crews lost on round-trip: %+v", cfg2.Crews)
	}
	if !reflect.DeepEqual(types2[0].Crews, []string{"truck-1", "truck-2"}) {
		t.Fatalf("event type crews lost on round-trip: %v", types2[0].Crews)
	}
}

func TestCrewsConfigValidationErrors(t *testing.T) {
	dir := t.TempDir()
	badCfg := `
[business]
name = "Shop"
time_zone = "UTC"

[[crews]]
slug = "truck-1"
name = "Truck 1"
calendars = ["ics:missing"]

[[crews]]
slug = "truck-1"
name = "Duplicate"
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(badCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(dir)
	if err == nil {
		t.Fatal("expected validation errors")
	}
	msg := err.Error()
	if !strings.Contains(msg, "unknown calendar source") || !strings.Contains(msg, "used twice") {
		t.Fatalf("unexpected error: %v", msg)
	}

	// Unknown crew referenced by event type.
	goodCfg := `
[business]
name = "Shop"
time_zone = "UTC"

[[crews]]
slug = "truck-1"
name = "Truck 1"
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(goodCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "types"), 0o755); err != nil {
		t.Fatal(err)
	}
	etTOML := `
name = "Visit"
kind = "exact"
length = "1h"
how_far_ahead = "14d"
crews = ["truck-99"]

[hours]
mon = ["09:00-17:00"]
`
	if err := os.WriteFile(filepath.Join(dir, "types", "visit.toml"), []byte(etTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "unknown crew") {
		t.Fatalf("expected unknown crew error, got %v", err)
	}
}
