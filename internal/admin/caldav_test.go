package admin_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakecaldav"
)

func TestCalendarsCalDAVFlow(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_FEEDS", "1")
	const (
		user = "ann@icloud.com"
		pass = "APP-SPECIFIC-9999-zzzz"
	)
	fake := fakecaldav.New(user, pass)
	home := fake.AddCalendar("home", "Home")
	fake.AddCalendar("work", "Work")
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)

	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	secretPath := filepath.Join(env.dir, "secrets", "caldav_icloud_password")
	page := func() (string, string) {
		t.Helper()
		rec := env.get("/admin/calendars")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/calendars: %d", rec.Code)
		}
		return rec.Body.String(), extractFileHash(t, rec.Body.String())
	}
	form := func(fh, u, pw string, write bool) url.Values {
		v := url.Values{
			"csrf_token":      {csrf},
			"file_hash":       {fh},
			"caldav_name":     {"icloud"},
			"caldav_url":      {u},
			"caldav_username": {user},
			"caldav_password": {pw},
			"caldav_busy":     {"1"},
		}
		if write {
			v.Set("caldav_write", "1")
		}
		return v
	}
	noLeak := func(what, body string) {
		t.Helper()
		if strings.Contains(body, pass) || strings.Contains(body, "WRONG-PASS-1234") {
			t.Errorf("%s shows a password", what)
		}
	}

	body, fh := page()
	if !strings.Contains(body, "app-specific password") || !strings.Contains(body, `action="/admin/calendars/caldav"`) {
		t.Fatal("calendars page has no CalDAV form with the iCloud hint")
	}

	// Without a CSRF token nothing is saved.
	v := form(fh, srv.URL+home, pass, true)
	v.Del("csrf_token")
	if rec := env.postForm("/admin/calendars/caldav", v); rec.Code != http.StatusForbidden {
		t.Errorf("no CSRF: %d", rec.Code)
	}

	// A wrong password is refused with the server's answer, and nothing is
	// written.
	rec := env.postForm("/admin/calendars/caldav", form(fh, srv.URL+home, "WRONG-PASS-1234", true))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "401") {
		t.Fatalf("wrong password: %d\n%s", rec.Code, rec.Body.String())
	}
	noLeak("wrong-password page", rec.Body.String())
	if _, err := os.Stat(secretPath); err == nil {
		t.Error("password stored although sign-in failed")
	}

	// The server's address lists the account's calendars to pick from.
	rec = env.postForm("/admin/calendars/caldav", form(fh, srv.URL+"/", pass, true))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), srv.URL+home) || !strings.Contains(rec.Body.String(), "Work") {
		t.Fatalf("server address: %d\n%s", rec.Code, rec.Body.String())
	}
	noLeak("discovery page", rec.Body.String())
	if cfg, _ := config.LoadConfig(env.dir); len(cfg.Calendar.CalDAV) != 0 {
		t.Error("saved a calendar that is not one")
	}

	// A stale page is refused.
	if rec := env.postForm("/admin/calendars/caldav", form("stale-hash", srv.URL+home, pass, true)); rec.Code != http.StatusConflict {
		t.Errorf("stale hash: %d", rec.Code)
	}

	// The calendar itself is saved: secret file 0600, config points to it.
	rec = env.postForm("/admin/calendars/caldav", form(fh, srv.URL+home, pass, true))
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "flash=caldav_saved") {
		t.Fatalf("save: %d %q\n%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	info, err := os.Stat(secretPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("secret file: %v %v", info, err)
	}
	cfg, err := config.LoadConfig(env.dir)
	if err != nil || len(cfg.Calendar.CalDAV) != 1 {
		t.Fatalf("config: %+v %v", cfg, err)
	}
	if d := cfg.Calendar.CalDAV[0]; d.URL != srv.URL+home || d.Username != user || d.PasswordFile != "secrets/caldav_icloud_password" || !d.Busy || !d.Write {
		t.Errorf("saved entry = %+v", d)
	}
	raw, _ := os.ReadFile(filepath.Join(env.dir, "config.toml"))
	noLeak("config.toml", string(raw))
	body, fh = page()
	noLeak("calendars page", body)
	if !strings.Contains(body, "caldav:icloud") || !strings.Contains(body, "takes confirmed appointments") {
		t.Error("saved calendar not listed")
	}
	if strings.Contains(body, home) {
		t.Error("the page shows the calendar's path (only the host is shown)")
	}

	// Edit with a blank password keeps the stored one.
	rec = env.get("/admin/calendars?edit_caldav=icloud")
	if !strings.Contains(rec.Body.String(), `value="`+srv.URL+home+`"`) || !strings.Contains(rec.Body.String(), "Leave blank to keep") {
		t.Errorf("edit form not filled in:\n%s", rec.Body.String())
	}
	noLeak("edit form", rec.Body.String())
	v = form(fh, srv.URL+home, "", false)
	rec = env.postForm("/admin/calendars/caldav", v)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("edit: %d\n%s", rec.Code, rec.Body.String())
	}
	if got, _ := os.ReadFile(secretPath); strings.TrimSpace(string(got)) != pass {
		t.Error("blank password changed the stored one")
	}
	if cfg, _ := config.LoadConfig(env.dir); cfg.Calendar.CalDAV[0].Write {
		t.Error("write not turned off")
	}

	// Seed a pending write-back row for "icloud"; removing the calendar must abandon it.
	b, err := env.svc.Book(t.Context(), booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Ann",
		Email: "ann@example.com",
	}, time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if err := env.st.PutCalendarEvent(t.Context(), store.CalendarEvent{
		BookingID: b.ID, Provider: "caldav", CalendarID: "icloud",
		EventID: "penciled-orphan", State: store.EventPending, LastError: "503",
	}); err != nil {
		t.Fatal(err)
	}

	// Remove: the entry, the password file, and pending write-back rows go.
	_, fh = page()
	rec = env.postForm("/admin/calendars/caldav/remove", url.Values{"csrf_token": {csrf}, "file_hash": {fh}, "caldav_name": {"icloud"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("remove: %d", rec.Code)
	}
	if cfg, _ := config.LoadConfig(env.dir); len(cfg.Calendar.CalDAV) != 0 {
		t.Error("entry left after remove")
	}
	if _, err := os.Stat(secretPath); !os.IsNotExist(err) {
		t.Errorf("password file left after remove: %v", err)
	}
	if ev, ok, err := env.st.CalendarEvent(t.Context(), b.ID, "caldav"); err != nil || !ok || ev.State != store.EventAbandoned {
		t.Errorf("caldav event after remove = %+v, ok=%v err=%v; want abandoned", ev, ok, err)
	}
	if pending, err := calendar.PendingWrites(t.Context(), env.st); err != nil || len(pending) != 0 {
		t.Errorf("pending writes after remove = %+v, %v; want empty", pending, err)
	}
}
