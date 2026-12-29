package admin_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// saveConfig applies change to config.toml.
func (e *testEnv) saveConfig(t *testing.T, change func(*config.Config)) {
	t.Helper()
	cfg, err := config.LoadConfig(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	change(cfg)
	if _, err := config.SaveConfig(e.dir, cfg, ""); err != nil {
		t.Fatal(err)
	}
}

// Calendar writes and webhooks fail with or without email, so the dashboard
// says so either way.
func TestDashboardShowsFailuresWithEmailOff(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	env.saveConfig(t, func(cfg *config.Config) { cfg.Mail = nil })
	const warning = "1 outbound email, calendar or webhook item(s) failed to deliver."
	wantNone(t, "dashboard before", env.get("/admin").Body.String(), "failed to deliver")

	b := bookMorningVisit(t, env)
	if err := env.st.PutCalendarEvent(t.Context(), store.CalendarEvent{
		BookingID: b.ID, Provider: "google", CalendarID: "primary", EventID: "e1",
		State: store.EventPending, Attempts: 2, LastError: "503 unavailable",
	}); err != nil {
		t.Fatal(err)
	}
	wantAll(t, "dashboard", env.get("/admin").Body.String(), warning, "Email is off.", "Not configured")
}

// blockDelete puts a folder that is not empty where a credential file goes,
// so deleting it fails.
func blockDelete(t *testing.T, dir, rel string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "keep"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestCalendarRemovalReportsCredentialLeftOnDisk(t *testing.T) {
	const googleSecret, caldavSecret = "secrets/google_client_secret", "secrets/caldav_icloud_password"
	for _, c := range []struct {
		name, blocked, path, flash string
		form                       url.Values
	}{
		{"google token", calendar.TokenFile, "/admin/calendars/google/remove", "google_removed", url.Values{}},
		{"google client secret", googleSecret, "/admin/calendars/google/remove", "google_removed", url.Values{}},
		{"caldav password", caldavSecret, "/admin/calendars/caldav/remove", "caldav_removed", url.Values{"caldav_name": {"icloud"}}},
	} {
		for _, blocked := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s blocked=%v", c.name, blocked), func(t *testing.T) {
				env := newTestEnv(t, true)
				env.signIn(t, "owner-secret-pass-123")
				if err := os.MkdirAll(filepath.Join(env.dir, "secrets"), 0o700); err != nil {
					t.Fatal(err)
				}
				secrets := []string{calendar.TokenFile, googleSecret, caldavSecret}
				for _, rel := range secrets {
					if err := os.WriteFile(filepath.Join(env.dir, rel), []byte("{}\n"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				env.saveConfig(t, func(cfg *config.Config) {
					cfg.Calendar.Google = &config.Google{ClientID: "id", ClientSecretFile: googleSecret}
					cfg.Calendar.CalDAV = []config.CalDAV{{Name: "icloud", URL: "https://caldav.example.com/", Username: "a", PasswordFile: caldavSecret, Busy: true}}
				})
				if blocked {
					blockDelete(t, env.dir, c.blocked)
				}
				page := env.get("/admin/calendars").Body.String()
				form := url.Values{"csrf_token": {extractCSRF(t, page)}, "file_hash": {extractFileHash(t, page)}}
				for k, v := range c.form {
					form[k] = v
				}
				want := "/admin/calendars?flash=" + c.flash
				if blocked {
					want = "/admin/calendars?err=secret_left"
				}
				rec := env.postForm(c.path, form)
				if got := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || got != want {
					t.Fatalf("remove = %d %q, want %q", rec.Code, got, want)
				}
				if !blocked {
					if _, err := os.Stat(filepath.Join(env.dir, c.blocked)); !os.IsNotExist(err) {
						t.Errorf("%s is still there: %v", c.blocked, err)
					}
					return
				}
				wantAll(t, "calendars page", env.get(want).Body.String(), "could not be deleted from the secrets folder")
				wantAll(t, "log", env.logText(), filepath.Base(c.blocked))
			})
		}
	}
}

// The error page tells the owner nothing, so the log has to.
func TestWebhookFailuresAreLogged(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	rec := env.postForm("/admin/webhooks/99", url.Values{"csrf_token": {csrf}, "action": {"test"}})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("test of a missing webhook = %d, want 500", rec.Code)
	}
	wantAll(t, "log", env.logText(), "admin: test webhook: ")
}

// In meetings mode no page has a crew filter, so one left in an address is
// not applied: it would hide appointments with nothing saying so.
func TestHiddenCrewFilterIsNotApplied(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	env.saveConfig(t, func(cfg *config.Config) {
		cfg.Crews = []config.Crew{{Slug: "truck-1", Name: "Truck 1", Active: true}, {Slug: "truck-2", Name: "Truck 2", Active: true}}
	})
	for _, name := range []string{"Annabel", "Bertram"} { // truck-1, then truck-2
		if _, err := env.svc.Book(t.Context(), booking.Request{
			Type: "intro-call", Start: time.Date(2027, 3, 8, 14, 0, 0, 0, time.UTC), Name: name, Email: "a@example.com",
		}, env.now); err != nil {
			t.Fatal(err)
		}
	}
	paths := []string{
		"/admin/day?date=2027-03-08&crew=truck-2", "/admin/week?date=2027-03-08&crew=truck-2",
		"/admin/bookings?crew=truck-2", "/admin/bookings/export?tab=upcoming&crew=truck-2",
	}
	for _, p := range paths {
		body := env.get(p).Body.String()
		wantAll(t, "visits "+p, body, "Bertram")
		wantNone(t, "visits "+p, body, "Annabel")
	}
	env.saveConfig(t, func(cfg *config.Config) { cfg.Business.Mode = config.ModeMeetings })
	for _, p := range paths {
		wantAll(t, "meetings "+p, env.get(p).Body.String(), "Bertram", "Annabel")
	}
}
