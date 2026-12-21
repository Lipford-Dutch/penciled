package admin

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// caldavRow is one [[calendar.caldav]] entry as the page shows it: never
// the password, and only the host of the address.
type caldavRow struct {
	Name     string
	Host     string
	Username string
	Busy     bool
	Write    bool
	FromEnv  string // password_env, when the password comes from the environment
}

// caldavForm refills the add/edit form. It never carries a password.
type caldavForm struct {
	Name     string
	URL      string
	Username string
	Busy     bool
	Write    bool
	Editing  bool
}

// caldavCheckTimeout bounds the sign-in test made before a CalDAV calendar
// is saved.
const caldavCheckTimeout = 20 * time.Second

func caldavSecretName(name string) string { return "caldav_" + name + "_password" }

// handleCalDAVSavePost adds a CalDAV calendar, or replaces the one with the
// same short name (a blank password keeps the stored one). The calendar is
// signed in to with PROPFIND before anything is written; when the address
// is an account rather than a calendar, the account's calendars are listed.
func (h *Handler) handleCalDAVSavePost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh := r.FormValue("file_hash")
	form := caldavForm{
		Name:     strings.TrimSpace(r.FormValue("caldav_name")),
		URL:      strings.TrimSpace(r.FormValue("caldav_url")),
		Username: strings.TrimSpace(r.FormValue("caldav_username")),
		Busy:     r.FormValue("caldav_busy") != "",
		Write:    r.FormValue("caldav_write") != "",
	}
	password := strings.TrimSpace(r.FormValue("caldav_password"))
	newPassword := password != ""
	fail := func(code int, msg string, found []calendar.CalDAVCalendar) {
		d := h.buildCalendarsData(r, cfg, fh)
		d.Error = msg
		d.CalDAVForm = form
		d.CalDAVFound = found
		h.render(w, code, "calendars.html", d)
	}

	entry := config.CalDAV{Name: form.Name, URL: form.URL, Username: form.Username, Busy: form.Busy, Write: form.Write}
	existing := cfg.Calendar.CalDAVByName(form.Name)
	switch {
	case newPassword:
		entry.PasswordFile = "secrets/" + caldavSecretName(form.Name)
	case existing != nil:
		entry.PasswordFile, entry.PasswordEnv = existing.PasswordFile, existing.PasswordEnv
	default:
		fail(http.StatusBadRequest, "Enter the password. For iCloud, make an app-specific password at account.apple.com.", nil)
		return
	}
	if u, msg := config.CalDAVURL(entry.URL); msg == "" {
		entry.URL = u
	}

	next := *cfg
	next.Calendar.CalDAV = nil
	replaced := false
	for _, c := range cfg.Calendar.CalDAV {
		if c.Name == entry.Name {
			c, replaced = entry, true
		} else if entry.Write {
			c.Write = false // one calendar takes the bookings
		}
		next.Calendar.CalDAV = append(next.Calendar.CalDAV, c)
	}
	if !replaced {
		next.Calendar.CalDAV = append(next.Calendar.CalDAV, entry)
	}

	// Validate and check the hash before touching the network or the secret
	// file, so a refused save leaves everything as it was.
	if err := config.ValidateConfig(h.svc.DataDir, &next); err != nil {
		d := h.buildCalendarsData(r, cfg, fh)
		d.CalDAVForm = form
		h.setConfigError(&d.shellData, err)
		h.render(w, http.StatusBadRequest, "calendars.html", d)
		return
	}
	if fh != "" {
		if cur, herr := config.ConfigHash(h.svc.DataDir); herr == nil && cur != fh {
			h.renderStaleCalendars(w, r)
			return
		}
	}

	if !newPassword {
		if password, err = existing.Password(h.svc.DataDir); err != nil {
			fail(http.StatusBadRequest, "The stored password could not be read: "+err.Error()+". Enter it again.", nil)
			return
		}
	}
	hc := h.caldavHTTP
	if hc == nil {
		hc = calendar.NewCalDAVHTTPClient(caldavCheckTimeout, os.Getenv(calendar.EnvAllowLocalFeeds) == "1")
	}
	client := &calendar.CalDAV{HTTP: hc, URL: entry.URL, Username: entry.Username, Password: password}
	ctx, cancel := context.WithTimeout(r.Context(), caldavCheckTimeout)
	defer cancel()
	if _, err := client.Check(ctx); err != nil {
		if errors.Is(err, calendar.ErrNotCalendar) {
			found, derr := client.Discover(ctx)
			switch {
			case derr != nil:
				fail(http.StatusBadRequest, "That address signed in but is not a calendar, and its calendars could not be listed: "+derr.Error(), nil)
			case len(found) == 0:
				fail(http.StatusBadRequest, "That address signed in but is not a calendar, and the account has no event calendars.", nil)
			default:
				fail(http.StatusBadRequest, "That address is an account, not a calendar. Pick one of its calendars below and save again with the password.", found)
			}
			return
		}
		fail(http.StatusBadRequest, "Could not sign in to the CalDAV calendar: "+err.Error(), nil)
		return
	}

	if newPassword {
		if _, err := config.WriteSecret(h.svc.DataDir, caldavSecretName(entry.Name), password); err != nil {
			fail(http.StatusInternalServerError, "Could not save the password.", nil)
			return
		}
	}
	if err := h.saveCalendarsConfig(w, r, &next, fh); err != nil {
		return
	}
	h.fireSync()
	http.Redirect(w, r, "/admin/calendars?flash=caldav_saved", http.StatusSeeOther)
}

// handleCalDAVRemovePost removes a CalDAV calendar and the password file
// penciled stored for it. Events already written to it stay there; a
// booking cancelled later is no longer removed from it.
func (h *Handler) handleCalDAVRemovePost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	name := strings.TrimSpace(r.FormValue("caldav_name"))
	fh := r.FormValue("file_hash")
	next := *cfg
	next.Calendar.CalDAV = nil
	var removed *config.CalDAV
	for _, c := range cfg.Calendar.CalDAV {
		if c.Name == name {
			removed = &c
			continue
		}
		next.Calendar.CalDAV = append(next.Calendar.CalDAV, c)
	}
	next.Crews = append([]config.Crew(nil), cfg.Crews...)
	stripRemovedCalendar(&next, "caldav:"+name)
	if err := h.saveCalendarsConfig(w, r, &next, fh); err != nil {
		return
	}
	_, _ = h.svc.Store.AbandonCalendarEvents(r.Context(), "caldav", name, "calendar removed")
	if removed != nil && removed.PasswordFile == "secrets/"+caldavSecretName(name) {
		_ = os.Remove(filepath.Join(h.svc.DataDir, "secrets", caldavSecretName(name)))
	}
	h.fireSync()
	http.Redirect(w, r, "/admin/calendars?flash=caldav_removed", http.StatusSeeOther)
}
