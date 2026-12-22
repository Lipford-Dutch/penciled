package admin_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// Setup asks how the owner meets customers, writes mode and holidays, and
// creates the first service that fits the answer.
func TestSetupEachModeWritesConfigAndFirstService(t *testing.T) {
	cases := []struct {
		mode, slug, kind string
		address          bool
		windows          int
		video, method    string
	}{
		{config.ModeMeetings, "intro-call", "exact", false, 0, "", config.MethodWeCall},
		{config.ModeMeetings, "intro-call", "exact", false, 0, "https://meet.example.com/room", config.MethodVideo},
		{config.ModeVisits, "estimate-visit", "window", true, 4, "", config.MethodAddress},
		{config.ModeBoth, "intro-call", "exact", false, 0, "", config.MethodWeCall},
	}
	for _, tc := range cases {
		t.Run(tc.mode+tc.method, func(t *testing.T) {
			env := newTestEnv(t, false)
			if err := os.RemoveAll(filepath.Join(env.dir, "types")); err != nil {
				t.Fatal(err)
			}
			page := env.get("/admin/setup").Body.String()
			for _, want := range []string{"How do you meet customers?", `value="meetings"`, `value="visits"`, `value="both"`,
				`id="setup_code" name="setup_code" type="text"`, `name="holidays" value="us" checked`, "data-guess-zone", "setup.js"} {
				if !strings.Contains(page, want) {
					t.Errorf("setup page lacks %q", want)
				}
			}
			for _, path := range []string{"config.toml", "types/", "secrets/", "file-path"} {
				if strings.Contains(page, path) {
					t.Errorf("setup page shows %q", path)
				}
			}
			rec := env.postForm("/admin/setup", url.Values{
				"csrf_token": {extractCSRF(t, page)}, "mode": {tc.mode}, "holidays": {"us"},
				"password": {"owner-secret-pass-123"}, "password_confirm": {"owner-secret-pass-123"},
				"business_name": {"Clear Counsel"}, "time_zone": {"America/Denver"}, "video_url": {tc.video},
			})
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("setup: %d\n%s", rec.Code, rec.Body.String())
			}
			cfg, et, err := config.LoadType(env.dir, tc.slug)
			if err != nil {
				t.Fatalf("LoadType(%s): %v", tc.slug, err)
			}
			if cfg.Business.Mode != tc.mode || cfg.Business.Holidays != config.HolidaysUS || cfg.Business.TimeZone != "America/Denver" {
				t.Errorf("business = %+v", cfg.Business)
			}
			if et.Kind != tc.kind || et.NeedsAddress != tc.address || len(et.Windows) != tc.windows {
				t.Errorf("first service = %+v", et)
			}
			if len(et.Meetings) != 1 || et.Meetings[0].Method != tc.method || et.Meetings[0].URL != tc.video {
				t.Errorf("first service meetings = %+v", et.Meetings)
			}
			mon := et.Hours[time.Monday]
			if tc.kind == "exact" {
				if et.Length != 30*time.Minute || len(mon) != 1 || mon[0].Start != 9*60 || mon[0].End != 17*60 {
					t.Errorf("intro call length %v hours %v", et.Length, mon)
				}
			} else if len(mon) != 1 || mon[0].Start != 8*60 || mon[0].End != 17*60 {
				t.Errorf("estimate visit hours %v", mon)
			}
			if len(et.Hours[time.Saturday]) != 0 || len(et.Hours[time.Sunday]) != 0 {
				t.Errorf("weekend hours set: %v", et.Hours)
			}
			if entries, _ := os.ReadDir(filepath.Join(env.dir, "types")); len(entries) != 1 {
				t.Errorf("types/ has %d files, want 1", len(entries))
			}
		})
	}
}

// Unchecking the holiday box leaves holidays off; a service already in the
// data folder is kept as it is rather than duplicated.
func TestSetupHolidaysOffAndExistingServiceKept(t *testing.T) {
	env := newTestEnv(t, false)
	before, err := os.ReadFile(filepath.Join(env.dir, "types", "intro-call.toml"))
	if err != nil {
		t.Fatal(err)
	}
	rec := env.postForm("/admin/setup", url.Values{
		"csrf_token": {extractCSRF(t, env.get("/admin/setup").Body.String())}, "mode": {"meetings"},
		"password": {"owner-secret-pass-123"}, "password_confirm": {"owner-secret-pass-123"},
		"business_name": {"Clear Counsel"}, "time_zone": {"UTC"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("setup: %d\n%s", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadConfig(env.dir)
	if err != nil || cfg.Business.Holidays != "" || cfg.Business.Mode != config.ModeMeetings {
		t.Fatalf("config %+v, %v", cfg, err)
	}
	after, _ := os.ReadFile(filepath.Join(env.dir, "types", "intro-call.toml"))
	if string(after) != string(before) {
		t.Error("setup rewrote the existing intro-call service")
	}
	if _, err := os.Stat(filepath.Join(env.dir, "types", "intro-call-2.toml")); err == nil {
		t.Error("setup made a second intro call")
	}
}

// An unknown mode is refused and nothing is saved.
func TestSetupRejectsUnknownMode(t *testing.T) {
	env := newTestEnv(t, false)
	rec := env.postForm("/admin/setup", url.Values{
		"csrf_token": {extractCSRF(t, env.get("/admin/setup").Body.String())}, "mode": {"teleport"},
		"password": {"owner-secret-pass-123"}, "password_confirm": {"owner-secret-pass-123"},
		"business_name": {"Clear Counsel"}, "time_zone": {"UTC"},
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Choose how you meet customers") {
		t.Fatalf("setup with mode teleport: %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(env.dir, "secrets", "admin-password")); err == nil {
		t.Error("a password was saved")
	}
}
