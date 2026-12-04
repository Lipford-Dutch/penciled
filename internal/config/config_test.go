package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadFixture(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "data")
	cfg, types, err := Load(dir)
	if err != nil {
		t.Fatalf("Load fixture failed: %v", err)
	}
	if cfg.Business.Name != "Fixture Plumbing & Heating" {
		t.Errorf("business.name = %q", cfg.Business.Name)
	}
	if cfg.Business.TimeZone != "America/New_York" || cfg.Business.Location == nil {
		t.Errorf("business.time_zone = %q, loc = %v", cfg.Business.TimeZone, cfg.Business.Location)
	}
	if len(types) != 2 {
		t.Fatalf("len(types) = %d, want 2", len(types))
	}
	if types[0].Slug != "estimate-visit" || types[1].Slug != "intro-call" {
		t.Errorf("slugs = [%s, %s], want [estimate-visit, intro-call]", types[0].Slug, types[1].Slug)
	}
	if types[0].Kind != "window" || len(types[0].Windows) != 3 {
		t.Errorf("estimate-visit kind=%q windows=%d", types[0].Kind, len(types[0].Windows))
	}
	if types[1].Kind != "exact" || types[1].Step != 30*time.Minute {
		t.Errorf("intro-call kind=%q step=%v", types[1].Kind, types[1].Step)
	}
	if !types[0].Enabled || !types[1].Enabled {
		t.Errorf("expected both fixture types to default to enabled=true")
	}

	_, et, err := LoadType(dir, "intro-call")
	if err != nil || et.Name != "Intro call" {
		t.Fatalf("LoadType(intro-call) = %v, %v", et, err)
	}
	_, _, err = LoadType(dir, "nope")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("LoadType(nope) err = %v, want ErrNotFound", err)
	}
}

func TestDataDirPrecedence(t *testing.T) {
	t.Setenv("PENCILED_DATA", "/env/data")
	if got := DataDir("/flag/data"); got != "/flag/data" {
		t.Errorf("flag precedence = %q", got)
	}
	if got := DataDir(""); got != "/env/data" {
		t.Errorf("env precedence = %q", got)
	}
	t.Setenv("PENCILED_DATA", "")
	if got := DataDir(""); got != DefaultDataDir {
		t.Errorf("default = %q", got)
	}
}

func TestInit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fresh")
	if err := Init(dir); err != nil {
		t.Fatalf("Init fresh dir: %v", err)
	}
	if _, types, err := Load(dir); err != nil || len(types) != 2 {
		t.Fatalf("Load after Init: types=%d err=%v", len(types), err)
	}
	if err := Init(dir); err == nil {
		t.Fatal("Init on non-empty dir succeeded, want error")
	}

	emptyDir := t.TempDir()
	if err := Init(emptyDir); err != nil {
		t.Fatalf("Init existing empty dir: %v", err)
	}

	filePath := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Init(filePath); err == nil {
		t.Fatal("Init on file path succeeded, want error")
	}
}

func TestDefaultsAndOptionalFields(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "config.toml"), `
[business]
name = "Shop"
time_zone = "Europe/London"
`)
	writeFile(t, filepath.Join(dir, "types", "quick.toml"), `
name = "Quick"
kind = "exact"
length = "15m"
step = "30m"
how_far_ahead = "7d"
enabled = false

[hours]
mon = ["09:00-12:00"]
`)
	_, types, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	et := types[0]
	if et.TimeZone != "Europe/London" {
		t.Errorf("default time_zone = %q, want Europe/London", et.TimeZone)
	}
	if et.Enabled {
		t.Errorf("enabled = true, want false")
	}
	if et.Step != 30*time.Minute {
		t.Errorf("step = %v, want 30m", et.Step)
	}
}

func TestBadFilesReportFileAndKey(t *testing.T) {
	validCfg := "[business]\nname = \"Shop\"\ntime_zone = \"America/New_York\"\n"
	validExact := `
name = "Call"
kind = "exact"
length = "30m"
how_far_ahead = "14d"
[hours]
mon = ["09:00-12:00"]
`

	tests := []struct {
		name     string
		cfg      string // empty means omit config.toml
		typeFile string // filename under types/
		typeBody string
		wantFile string
		wantKey  string
	}{
		{
			name:     "missing config.toml",
			wantFile: "config.toml",
			wantKey:  "file",
		},
		{
			name:     "config syntax error",
			cfg:      "[business\nname = 1",
			wantFile: "config.toml",
			wantKey:  "toml",
		},
		{
			name:     "config unknown key",
			cfg:      validCfg + "extra = true\n",
			wantFile: "config.toml",
			wantKey:  "business.extra",
		},
		{
			name:     "config empty business name",
			cfg:      "[business]\nname = \" \"\ntime_zone = \"UTC\"\n",
			wantFile: "config.toml",
			wantKey:  "business.name",
		},
		{
			name:     "config Local zone rejected",
			cfg:      "[business]\nname = \"Shop\"\ntime_zone = \"Local\"\n",
			wantFile: "config.toml",
			wantKey:  "business.time_zone",
		},
		{
			name:     "invalid slug",
			cfg:      validCfg,
			typeFile: "Bad_Slug.toml",
			typeBody: validExact,
			wantFile: "types/Bad_Slug.toml",
			wantKey:  "slug",
		},
		{
			name:     "reserved slug b",
			cfg:      validCfg,
			typeFile: "b.toml",
			typeBody: validExact,
			wantFile: "types/b.toml",
			wantKey:  "slug",
		},
		{
			name:     "reserved slug static",
			cfg:      validCfg,
			typeFile: "static.toml",
			typeBody: validExact,
			wantFile: "types/static.toml",
			wantKey:  "slug",
		},
		{
			name:     "reserved slug healthz",
			cfg:      validCfg,
			typeFile: "healthz.toml",
			typeBody: validExact,
			wantFile: "types/healthz.toml",
			wantKey:  "slug",
		},
		{
			name:     "reserved slug admin",
			cfg:      validCfg,
			typeFile: "admin.toml",
			typeBody: validExact,
			wantFile: "types/admin.toml",
			wantKey:  "slug",
		},
		{
			name:     "type unknown key",
			cfg:      validCfg,
			typeFile: "call.toml",
			typeBody: "typo_key = 1\n" + validExact,
			wantFile: "types/call.toml",
			wantKey:  "typo_key",
		},
		{
			name:     "type bad kind",
			cfg:      validCfg,
			typeFile: "call.toml",
			typeBody: strings.Replace(validExact, `"exact"`, `"fuzzy"`, 1),
			wantFile: "types/call.toml",
			wantKey:  "kind",
		},
		{
			name:     "type non-minute length",
			cfg:      validCfg,
			typeFile: "call.toml",
			typeBody: strings.Replace(validExact, `"30m"`, `"90s"`, 1),
			wantFile: "types/call.toml",
			wantKey:  "length",
		},
		{
			name:     "type negative buffer_before",
			cfg:      validCfg,
			typeFile: "call.toml",
			typeBody: "buffer_before = \"-5m\"\n" + validExact,
			wantFile: "types/call.toml",
			wantKey:  "buffer_before",
		},
		{
			name:     "type bad how_far_ahead",
			cfg:      validCfg,
			typeFile: "call.toml",
			typeBody: strings.Replace(validExact, `"14d"`, `"14h"`, 1),
			wantFile: "types/call.toml",
			wantKey:  "how_far_ahead",
		},
		{
			name:     "type negative daily_cap",
			cfg:      validCfg,
			typeFile: "call.toml",
			typeBody: "daily_cap = -1\n" + validExact,
			wantFile: "types/call.toml",
			wantKey:  "daily_cap",
		},
		{
			name:     "type bad time_zone",
			cfg:      validCfg,
			typeFile: "call.toml",
			typeBody: "time_zone = \"Mars/Phobos\"\n" + validExact,
			wantFile: "types/call.toml",
			wantKey:  "time_zone",
		},
		{
			name:     "type bad hours range",
			cfg:      validCfg,
			typeFile: "call.toml",
			typeBody: strings.Replace(validExact, `"09:00-12:00"`, `"12:00-09:00"`, 1),
			wantFile: "types/call.toml",
			wantKey:  "hours.mon",
		},
		{
			name:     "exact with windows",
			cfg:      validCfg,
			typeFile: "call.toml",
			typeBody: validExact + "\n[[windows]]\nstart = \"08:00\"\nend = \"10:00\"\ncapacity = 1\n",
			wantFile: "types/call.toml",
			wantKey:  "windows",
		},
		{
			name:     "window with step",
			cfg:      validCfg,
			typeFile: "visit.toml",
			typeBody: `
name = "Visit"
kind = "window"
length = "1h"
step = "30m"
how_far_ahead = "14d"
[[windows]]
start = "08:00"
end = "10:00"
capacity = 1
`,
			wantFile: "types/visit.toml",
			wantKey:  "step",
		},
		{
			name:     "window missing windows",
			cfg:      validCfg,
			typeFile: "visit.toml",
			typeBody: `
name = "Visit"
kind = "window"
length = "1h"
how_far_ahead = "14d"
`,
			wantFile: "types/visit.toml",
			wantKey:  "windows",
		},
		{
			name:     "window bad capacity",
			cfg:      validCfg,
			typeFile: "visit.toml",
			typeBody: `
name = "Visit"
kind = "window"
length = "1h"
how_far_ahead = "14d"
[[windows]]
start = "08:00"
end = "10:00"
capacity = 0
`,
			wantFile: "types/visit.toml",
			wantKey:  "windows[0].capacity",
		},
		{
			name:     "window unknown day",
			cfg:      validCfg,
			typeFile: "visit.toml",
			typeBody: `
name = "Visit"
kind = "window"
length = "1h"
how_far_ahead = "14d"
[[windows]]
start = "08:00"
end = "10:00"
capacity = 1
days = ["monday"]
`,
			wantFile: "types/visit.toml",
			wantKey:  "windows[0].days",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.cfg != "" {
				writeFile(t, filepath.Join(dir, "config.toml"), tt.cfg)
			}
			if tt.typeFile != "" {
				writeFile(t, filepath.Join(dir, "types", tt.typeFile), tt.typeBody)
			}
			_, _, err := Load(dir)
			if err == nil {
				t.Fatal("Load succeeded, want validation error")
			}
			var errs Errors
			if !errors.As(err, &errs) {
				t.Fatalf("error type = %T, want config.Errors", err)
			}
			found := false
			for _, fe := range errs {
				if fe.File == tt.wantFile && fe.Key == tt.wantKey {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("got errors:\n%s\nwant file=%q key=%q", errs.Error(), tt.wantFile, tt.wantKey)
			}
		})
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
