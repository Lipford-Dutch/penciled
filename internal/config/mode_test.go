package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A config.toml written before [business] mode existed loads as "both",
// shows every feature, and is saved back without a mode line.
func TestBusinessModeMissingMeansBoth(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "config.toml"))
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Business.Mode != ModeBoth || !cfg.Business.ShowsVisits() {
		t.Fatalf("mode = %q, ShowsVisits = %v", cfg.Business.Mode, cfg.Business.ShowsVisits())
	}
	if len(cfg.Service.PostalCodes) == 0 || len(cfg.Service.Zones) != 2 {
		t.Errorf("service area not loaded: %+v", cfg.Service)
	}
	if strings.Contains(string(FormatConfig(cfg)), "mode =") {
		t.Error("formatting a both-mode config writes a mode line")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "config.toml")); string(after) != string(before) {
		t.Error("loading changed config.toml")
	}
}

func TestBusinessModeValuesRoundTripAndInvalid(t *testing.T) {
	for _, mode := range []string{ModeMeetings, ModeVisits, ModeBoth} {
		dir := t.TempDir()
		cfg := &Config{Business: Business{Name: "Shop", TimeZone: "UTC", Mode: mode}}
		if _, err := SaveConfig(dir, cfg, ""); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		got, err := LoadConfig(dir)
		if err != nil || got.Business.Mode != mode {
			t.Fatalf("%s: got %+v, %v", mode, got, err)
		}
		if got.Business.ShowsVisits() != (mode != ModeMeetings) {
			t.Errorf("%s: ShowsVisits = %v", mode, got.Business.ShowsVisits())
		}
	}
	dir := t.TempDir()
	raw := "[business]\nname = \"Shop\"\ntime_zone = \"UTC\"\nmode = \"office\"\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(dir); err == nil || !strings.Contains(err.Error(), "business.mode") {
		t.Fatalf("mode = office: err = %v", err)
	}
}
