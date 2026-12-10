package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhone(t *testing.T) {
	for in, want := range map[string]string{
		"555 0142":                  "tel:5550142",
		"+1 (386) 555-0142":         "tel:+13865550142",
		"386.555.0142 ext. 12":      "tel:3865550142;ext=12",
		"3865550142x9":              "tel:3865550142;ext=9",
		"020 7946 0958":             "tel:02079460958",
		"":                          "",
		"123":                       "",
		"call me maybe":             "",
		"555 123 4567 + 1":          "",
		"5551234567 ext":            "",
		"5551234567 ext javascript": "",
		"555 123 4567\nBcc: x":      "",
		"٥٥٥١٢٣٤٥٦٧":                "",
		strings.Repeat("5", 21):     "",
	} {
		if got := PhoneURI(in); got != want {
			t.Errorf("PhoneURI(%q) = %q, want %q", in, got, want)
		}
		if ValidPhone(in) != (want != "") {
			t.Errorf("ValidPhone(%q) = %v", in, !(want != ""))
		}
	}
}

func TestContactDescriptionAndLimitsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	cfg, et, err := LoadType(dir, "estimate-visit")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Addr != "127.0.0.1:3003" || cfg.Server.BaseURL != "http://127.0.0.1:3003" {
		t.Errorf("default server = %+v, want port 3003", cfg.Server)
	}
	cfg.Business.Phone, cfg.Business.Email = "555 123 4567", "shop@example.com"
	cfg.Server.SetLimits(0, 3, 9)
	if _, err := SaveConfig(dir, cfg, ""); err != nil {
		t.Fatal(err)
	}
	hash, err := EventTypeHash(dir, "estimate-visit")
	if err != nil {
		t.Fatal(err)
	}
	et.Description = `We look, measure & quote. It is "free".`
	if _, err := SaveEventType(dir, et, hash); err != nil {
		t.Fatal(err)
	}
	cfg, et, err = LoadType(dir, "estimate-visit")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Business.Phone != "555 123 4567" || cfg.Business.Email != "shop@example.com" {
		t.Errorf("business = %+v", cfg.Business)
	}
	if s := cfg.Server; s.MaxBookingsPerIP != 0 || s.MaxUpcomingPerEmail != 3 || s.MaxReschedulesPerBooking != 9 {
		t.Errorf("limits = %+v", s)
	}
	if et.Description != `We look, measure & quote. It is "free".` {
		t.Errorf("description = %q", et.Description)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "config.toml"))
	if strings.Contains(string(raw), "max_upcoming_per_email") {
		t.Error("a limit left at its default was written to config.toml")
	}

	cfg.Business.Phone = "not a phone"
	if err := ValidateConfig(dir, cfg); err == nil || !strings.Contains(err.Error(), "business.phone") {
		t.Errorf("bad phone: %v", err)
	}
	cfg.Business.Phone, cfg.Business.Email = "", "not an email"
	if err := ValidateConfig(dir, cfg); err == nil || !strings.Contains(err.Error(), "business.email") {
		t.Errorf("bad email: %v", err)
	}
	et.Description = strings.Repeat("é", 501)
	if err := ValidateEventType(cfg, et); err == nil || !strings.Contains(err.Error(), "description") {
		t.Errorf("long description: %v", err)
	}
}
