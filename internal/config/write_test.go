package config_test

import (
	"bytes"
	"errors"
	"net/mail"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copyDir(%s -> %s): %v", src, dst, err)
	}
}

func assertConfigEqual(t *testing.T, want, got *config.Config) {
	t.Helper()
	// Compare Location by string since time.LoadLocation pointers may differ.
	wLoc, gLoc := want.Business.Location.String(), got.Business.Location.String()
	if wLoc != gLoc {
		t.Fatalf("Business.Location: want %s, got %s", wLoc, gLoc)
	}
	wCopy, gCopy := *want, *got
	wCopy.Business.Location, gCopy.Business.Location = nil, nil
	if !reflect.DeepEqual(wCopy, gCopy) {
		t.Fatalf("Config mismatch:\nwant: %+v\ngot:  %+v", wCopy, gCopy)
	}
}

func assertEventTypeEqual(t *testing.T, want, got *config.EventType) {
	t.Helper()
	if want.Location.String() != got.Location.String() {
		t.Fatalf("EventType %s Location: want %s, got %s", want.Slug, want.Location, got.Location)
	}
	wCopy, gCopy := *want, *got
	wCopy.Location, gCopy.Location = nil, nil
	if !reflect.DeepEqual(wCopy, gCopy) {
		t.Fatalf("EventType %s mismatch:\nwant: %+v\ngot:  %+v", want.Slug, wCopy, gCopy)
	}
}

func TestRoundTripFixturesAndInit(t *testing.T) {
	cases := []struct {
		name string
		prep func(t *testing.T, dir string)
	}{
		{
			name: "testdata/data",
			prep: func(t *testing.T, dir string) {
				copyDir(t, filepath.Join("..", "..", "testdata", "data"), dir)
			},
		},
		{
			name: "testdata/service",
			prep: func(t *testing.T, dir string) {
				copyDir(t, filepath.Join("..", "..", "testdata", "service"), dir)
			},
		},
		{
			name: "init-sample",
			prep: func(t *testing.T, dir string) {
				if err := config.Init(dir); err != nil {
					t.Fatalf("Init: %v", err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.prep(t, dir)

			cfg1, types1, err := config.Load(dir)
			if err != nil {
				t.Fatalf("Load 1: %v", err)
			}
			cfgHash, err := config.ConfigHash(dir)
			if err != nil {
				t.Fatalf("ConfigHash: %v", err)
			}
			if _, err := config.SaveConfig(dir, cfg1, cfgHash); err != nil {
				t.Fatalf("SaveConfig: %v", err)
			}
			for _, et := range types1 {
				h, err := config.EventTypeHash(dir, et.Slug)
				if err != nil {
					t.Fatalf("EventTypeHash(%s): %v", et.Slug, err)
				}
				if _, err := config.SaveEventType(dir, et, h); err != nil {
					t.Fatalf("SaveEventType(%s): %v", et.Slug, err)
				}
			}

			cfg2, types2, err := config.Load(dir)
			if err != nil {
				t.Fatalf("Load 2: %v", err)
			}
			assertConfigEqual(t, cfg1, cfg2)
			if len(types1) != len(types2) {
				t.Fatalf("types count: want %d, got %d", len(types1), len(types2))
			}
			for i := range types1 {
				assertEventTypeEqual(t, types1[i], types2[i])
			}
		})
	}
}

func TestRoundTripFullConfig(t *testing.T) {
	dir := t.TempDir()
	loc, _ := time.LoadLocation("America/Chicago")
	cfg := &config.Config{
		Business: config.Business{
			Name:       "Acme HVAC",
			TimeZone:   "America/Chicago",
			TimeFormat: config.TimeFormat12h,
			Location:   loc,
		},
		Server: config.Server{
			Addr:    "0.0.0.0:9090",
			BaseURL: "https://book.acme.example",
		},
		Calendar: config.Calendar{
			Refresh: 5 * time.Minute,
			ICS: []config.ICSFeed{
				{Name: "work", URL: "https://cal.example/work.ics"},
			},
			CalDAV: []config.CalDAV{
				{Name: "icloud", URL: "https://caldav.icloud.com/123/calendars/home/", Username: "me@icloud.com", PasswordFile: "secrets/caldav_icloud_password", Busy: true, Write: true},
				{Name: "fastmail", URL: "https://caldav.fastmail.com/dav/calendars/user/me@fastmail.com/work/", Username: "me@fastmail.com", PasswordEnv: "FM_PASS", Busy: true},
			},
			Google: &config.Google{
				ClientID:         "cid-123",
				ClientSecretFile: "secrets/google_client_secret",
				Busy:             []string{"primary", "crew@group.calendar.google.com"},
				Write:            "",
			},
		},
		Mail: &config.Mail{
			Host:         "smtp.example.com",
			Port:         465,
			Security:     "tls",
			Username:     "owner@acme.example",
			PasswordFile: "secrets/smtp_password",
			From:         mail.Address{Name: "Acme HVAC", Address: "bookings@acme.example"},
			OwnerTo:      mail.Address{Address: "owner@acme.example"},
		},
		Service: config.ServiceArea{
			PostalCodes:    []string{"606", "60707"},
			OutsideMessage: "Call 555-0100.",
			Zones: []config.Zone{
				{Name: "north", PostalCodes: []string{"6061"}},
				{Name: "south", PostalCodes: []string{"6062"}},
			},
			Travel: []config.TravelEntry{
				{From: "north", To: "south", Minutes: 40},
			},
		},
	}

	h, err := config.SaveConfig(dir, cfg, "")
	if err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if h == "" {
		t.Fatal("expected non-empty hash")
	}
	got, err := config.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got.Business.TimeFormat != config.TimeFormat12h {
		t.Fatalf("TimeFormat: want 12h, got %q", got.Business.TimeFormat)
	}
	if got.Calendar.Google == nil || got.Calendar.Google.Write != "" {
		t.Fatalf("Google.Write should stay empty, got %+v", got.Calendar.Google)
	}
	if d, ok := got.Service.TravelTime("south", "north"); !ok || d != 40*time.Minute {
		t.Fatalf("TravelTime(south, north) = %v, %v; want 40m, true", d, ok)
	}
}

func TestStaleHashAndHandEdit(t *testing.T) {
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	oldHash, err := config.ConfigHash(dir)
	if err != nil {
		t.Fatalf("ConfigHash: %v", err)
	}

	// Hand edit on disk.
	cfgPath := filepath.Join(dir, "config.toml")
	raw, _ := os.ReadFile(cfgPath)
	edited := strings.Replace(string(raw), "My Business", "Hand Edited Shop", 1)
	if err := os.WriteFile(cfgPath, []byte(edited), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Next load sees the hand edit.
	reloaded, err := config.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig after hand edit: %v", err)
	}
	if reloaded.Business.Name != "Hand Edited Shop" {
		t.Fatalf("hand edit not seen: got %q", reloaded.Business.Name)
	}

	// Saving with the stale hash is refused and leaves the file byte-identical.
	cfg.Business.Name = "Admin Overwrite"
	if _, err := config.SaveConfig(dir, cfg, oldHash); !errors.Is(err, config.ErrStale) {
		t.Fatalf("expected ErrStale, got %v", err)
	}
	after, _ := os.ReadFile(cfgPath)
	if string(after) != edited {
		t.Fatal("stale save modified config.toml")
	}
}

func TestInvalidSaveLeavesFileIdentical(t *testing.T) {
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Invalid config.toml.
	cfgPath := filepath.Join(dir, "config.toml")
	beforeCfg, _ := os.ReadFile(cfgPath)
	cfg, _ := config.LoadConfig(dir)
	cfgHash, _ := config.ConfigHash(dir)
	cfg.Business.TimeFormat = "bogus"
	_, err := config.SaveConfig(dir, cfg, cfgHash)
	if err == nil || !strings.Contains(err.Error(), "business.time_format") {
		t.Fatalf("expected business.time_format error, got %v", err)
	}
	afterCfg, _ := os.ReadFile(cfgPath)
	if !bytes.Equal(beforeCfg, afterCfg) {
		t.Fatal("invalid SaveConfig modified config.toml")
	}

	// Invalid event type.
	etPath := filepath.Join(dir, "types", "intro-call.toml")
	beforeET, _ := os.ReadFile(etPath)
	_, et, _ := config.LoadType(dir, "intro-call")
	etHash, _ := config.EventTypeHash(dir, "intro-call")
	et.Length = 0
	_, err = config.SaveEventType(dir, et, etHash)
	if err == nil || !strings.Contains(err.Error(), "length") {
		t.Fatalf("expected length error, got %v", err)
	}
	afterET, _ := os.ReadFile(etPath)
	if !bytes.Equal(beforeET, afterET) {
		t.Fatal("invalid SaveEventType modified intro-call.toml")
	}

	// Creating an already-existing slug returns ErrExists.
	_, et2, _ := config.LoadType(dir, "intro-call")
	if _, err := config.SaveEventType(dir, et2, ""); !errors.Is(err, config.ErrExists) {
		t.Fatalf("expected ErrExists, got %v", err)
	}
}

func TestWriteSecretAndFormatClock(t *testing.T) {
	dir := t.TempDir()
	rel, err := config.WriteSecret(dir, "smtp_password", "super-secret-value")
	if err != nil {
		t.Fatalf("WriteSecret: %v", err)
	}
	if rel != "secrets/smtp_password" {
		t.Fatalf("rel = %q", rel)
	}
	info, err := os.Stat(filepath.Join(dir, rel))
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 0600", info.Mode().Perm())
	}
	got, err := config.Secret(dir, "password", rel, "")
	if err != nil || got != "super-secret-value" {
		t.Fatalf("Secret = %q, %v", got, err)
	}

	t1 := time.Date(2027, 3, 12, 8, 5, 0, 0, time.UTC)
	t2 := time.Date(2027, 3, 12, 13, 30, 0, 0, time.UTC)
	if got := config.FormatClock(t1, config.TimeFormat24h); got != "8:05" {
		t.Fatalf("24h t1 = %q", got)
	}
	if got := config.FormatClock(t2, config.TimeFormat24h); got != "13:30" {
		t.Fatalf("24h t2 = %q", got)
	}
	if got := config.FormatClock(t1, config.TimeFormat12h); got != "8:05 AM" {
		t.Fatalf("12h t1 = %q", got)
	}
	if got := config.FormatClock(t2, config.TimeFormat12h); got != "1:30 PM" {
		t.Fatalf("12h t2 = %q", got)
	}

	if s := config.Slugify("  Drain Cleaning & Inspection! "); s != "drain-cleaning-inspection" {
		t.Fatalf("Slugify = %q", s)
	}
	if s := config.UniqueSlug(dir, "admin"); s != "admin-type" {
		t.Fatalf("UniqueSlug(admin) = %q", s)
	}
}

func TestControlCharsRejectedAndTOMLEscaped(t *testing.T) {
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}
	cfg, _ := config.LoadConfig(dir)
	fh, _ := config.ConfigHash(dir)

	// Business name with vertical tab or newline fails with business.name, not a TOML parse error.
	bad1 := *cfg
	bad1.Business.Name = "Shop\vName"
	if _, err := config.SaveConfig(dir, &bad1, fh); err == nil || !strings.Contains(err.Error(), "business.name") || strings.Contains(err.Error(), ": toml:") {
		t.Fatalf("business.name with \\v: got %v, want business.name field error", err)
	}
	bad2 := *cfg
	bad2.Business.Name = "Line1\nLine2"
	if _, err := config.SaveConfig(dir, &bad2, fh); err == nil || !strings.Contains(err.Error(), "business.name") {
		t.Fatalf("business.name with \\n: got %v, want business.name field error", err)
	}

	// Event type name with control char fails with name field error.
	_, et, _ := config.LoadType(dir, "intro-call")
	etHash, _ := config.EventTypeHash(dir, "intro-call")
	et.Name = "Intro\vCall"
	if _, err := config.SaveEventType(dir, et, etHash); err == nil || !strings.Contains(err.Error(), "name:") || strings.Contains(err.Error(), ": toml:") {
		t.Fatalf("event type name with \\v: got %v, want name field error", err)
	}

	// Outside message allows newlines, rejects other control chars like \v.
	bad3 := *cfg
	bad3.Service.OutsideMessage = "Sorry\vno service"
	if _, err := config.SaveConfig(dir, &bad3, fh); err == nil || !strings.Contains(err.Error(), "outside_message") {
		t.Fatalf("outside_message with \\v: got %v, want outside_message error", err)
	}
	good := *cfg
	good.Service.OutsideMessage = "We do not travel there yet.\nCall us on 555-0142."
	if _, err := config.SaveConfig(dir, &good, fh); err != nil {
		t.Fatalf("outside_message with newline should succeed, got %v", err)
	}
	reloaded, err := config.LoadConfig(dir)
	if err != nil || reloaded.Service.OutsideMessage != good.Service.OutsideMessage {
		t.Fatalf("round-trip multi-line outside_message: got %q, err %v", reloaded.Service.OutsideMessage, err)
	}
}
