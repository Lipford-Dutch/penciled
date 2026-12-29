package admin

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

type oauthPending struct {
	verifier    string
	sessionHash string
	expiresAt   time.Time
}

type sourceRow struct {
	Source   string
	Status   string // "ok", "failing", "never_synced"
	LastSync string
	Detail   string
}

type icsRow struct {
	Name string
	Host string
}

type googleCalOption struct {
	ID      string
	Summary string
	Primary bool
	Busy    bool
}

type calendarsPageData struct {
	shellData
	FileHash          string
	Sources           []sourceRow
	ICSFeeds          []icsRow
	ICSName           string
	ICSURL            string
	GoogleClientID    string
	GoogleHasSecret   bool
	GoogleSecretHint  string
	GoogleConnected   bool
	GoogleRedirectURL string
	GoogleCalendars   []googleCalOption
	GoogleWrite       string
	GoogleListErr     string
	StaleConflict     bool
	CurrentOnDisk     string
	CalDAV            []caldavRow
	CalDAVForm        caldavForm
	CalDAVFound       []calendar.CalDAVCalendar
	ConfirmKind       string // "ics", "caldav", "google-disconnect", "google-remove"
	ConfirmName       string
}

func (h *Handler) googleEndpoints() calendar.Endpoints {
	if h.googleEP.AuthURL != "" {
		return h.googleEP
	}
	return calendar.GoogleEndpoints
}

func (h *Handler) handleCalendarsGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh, _ := config.ConfigHash(h.svc.DataDir)
	d := h.buildCalendarsData(r, cfg, fh)
	switch r.URL.Query().Get("flash") {
	case "ics_added":
		d.Flash = "Calendar feed added."
	case "ics_removed":
		d.Flash = "Calendar feed removed."
	case "google_saved":
		d.Flash = "Google Calendar credentials saved."
	case "google_connected":
		d.Flash = "Google Calendar connected."
	case "google_disconnected":
		d.Flash = "Google Calendar disconnected."
	case "google_removed":
		d.Flash = "Google Calendar credentials removed."
	case "google_calendars":
		d.Flash = "Google Calendar selection saved."
	case "synced":
		d.Flash = "Calendars synced."
	case "caldav_saved":
		d.Flash = "CalDAV calendar signed in and saved."
	case "caldav_removed":
		d.Flash = "CalDAV calendar removed."
	}
	if name := r.URL.Query().Get("edit_caldav"); name != "" {
		if src := cfg.Calendar.CalDAVByName(name); src != nil {
			d.CalDAVForm = caldavForm{Name: src.Name, URL: src.URL, Username: src.Username, Busy: src.Busy, Write: src.Write, Editing: true}
		}
	}
	switch kind := r.URL.Query().Get("confirm"); kind {
	case "ics":
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		for _, f := range cfg.Calendar.ICS {
			if f.Name == name {
				d.ConfirmKind = "ics"
				d.ConfirmName = f.Name
				break
			}
		}
	case "caldav":
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if src := cfg.Calendar.CalDAVByName(name); src != nil {
			d.ConfirmKind = "caldav"
			d.ConfirmName = src.Name
		}
	case "google-disconnect":
		if d.GoogleConnected {
			d.ConfirmKind = "google-disconnect"
		}
	case "google-remove":
		if cfg.Calendar.Google != nil {
			d.ConfirmKind = "google-remove"
		}
	}
	switch r.URL.Query().Get("err") {
	case "missing_creds":
		d.Error = "Save your Google client ID and secret first."
	case "secret_unreadable":
		d.Error = "Google client secret is missing or unreadable."
	case "state_mismatch":
		d.Error = "Google sign-in state did not match this session. Try again."
	case "oauth_denied":
		d.Error = "Google sign-in was not completed. Try again when ready."
	case "no_code":
		d.Error = "Google returned no authorization code. Try again."
	case "exchange_failed":
		d.Error = "Google sign-in failed during token exchange. Check your client ID, client secret and redirect URI."
	case "no_refresh_token":
		d.Error = "Google did not send a refresh token. Remove penciled in your Google account permissions and connect again."
	case "token_save_failed":
		d.Error = "Could not save the Google token on disk."
	case "disconnect_failed":
		d.Error = "Could not remove the Google token."
	case "secret_left":
		d.Error = "The calendar is removed, but its saved password or sign-in could not be deleted from the secrets folder. The log names the file; delete it by hand."
	case "sync_failed":
		d.Error = "Sync finished with errors. See each calendar's status below."
	}
	h.render(w, http.StatusOK, "calendars.html", d)
}

func (h *Handler) buildCalendarsData(r *http.Request, cfg *config.Config, hash string) calendarsPageData {
	d := calendarsPageData{
		shellData:         h.newShell(r, "Calendars", "connect/calendars"),
		FileHash:          hash,
		GoogleRedirectURL: cfg.Server.BaseURL + "/admin/calendars/google/callback",
		GoogleConnected:   calendar.Connected(h.svc.DataDir),
	}

	loc := cfg.Business.Location
	if loc == nil {
		loc = time.UTC
	}
	if states, err := calendar.States(r.Context(), cfg, h.svc.Store); err == nil {
		for _, st := range states {
			last := "Never"
			if !st.LastOK.IsZero() {
				lt := st.LastOK.In(loc)
				last = lt.Format("2006-01-02") + " " + config.FormatClock(lt, cfg.Business.TimeFormat) + " (" + loc.String() + ")"
			}
			detail := "Synced."
			switch st.Status {
			case calendar.StatusNeverSynced:
				if st.Error != "" {
					detail = "Never synced, so online booking is paused: " + st.Error
				} else {
					detail = "Never synced, so online booking is paused. Run Sync now."
				}
			case calendar.StatusFailing:
				detail = "Last sync failed (using older busy time): " + st.Error
			}
			d.Sources = append(d.Sources, sourceRow{
				Source:   st.Source,
				Status:   st.Status,
				LastSync: last,
				Detail:   detail,
			})
		}
	}

	for _, f := range cfg.Calendar.ICS {
		host := ""
		if u, err := url.Parse(f.URL); err == nil {
			host = u.Host
		}
		d.ICSFeeds = append(d.ICSFeeds, icsRow{Name: f.Name, Host: host})
	}
	d.CalDAVForm = caldavForm{Busy: true}
	for _, c := range cfg.Calendar.CalDAV {
		host := ""
		if u, err := url.Parse(c.URL); err == nil {
			host = u.Host
		}
		d.CalDAV = append(d.CalDAV, caldavRow{Name: c.Name, Host: host, Username: c.Username, Busy: c.Busy, Write: c.Write, FromEnv: c.PasswordEnv})
	}

	if g := cfg.Calendar.Google; g != nil {
		d.GoogleClientID = g.ClientID
		d.GoogleWrite = g.Write
		if g.ClientSecretFile != "" {
			d.GoogleHasSecret = true
			d.GoogleSecretHint = "Stored in a file only this computer's penciled can read (" + g.ClientSecretFile + "). Leave blank to keep it."
		} else if g.ClientSecretEnv != "" {
			d.GoogleHasSecret = true
			d.GoogleSecretHint = "Read from environment variable " + g.ClientSecretEnv + ". Enter a new value to store in secrets/google_client_secret instead."
		}
		if d.GoogleConnected {
			client, err := calendar.OpenGoogle(h.svc.DataDir, g, h.googleEndpoints())
			if err != nil {
				d.GoogleListErr = err.Error()
			} else if cals, err := client.Calendars(r.Context()); err != nil {
				d.GoogleListErr = err.Error()
			} else {
				busySet := map[string]bool{}
				for _, id := range g.Busy {
					busySet[id] = true
				}
				for _, c := range cals {
					d.GoogleCalendars = append(d.GoogleCalendars, googleCalOption{
						ID:      c.ID,
						Summary: c.Summary,
						Primary: c.Primary,
						Busy:    busySet[c.ID],
					})
				}
			}
		}
	}
	return d
}

func (h *Handler) fireSync() {
	if h.triggerSync != nil {
		h.triggerSync()
	}
}

func (h *Handler) handleICSAddPost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh := r.FormValue("file_hash")
	next := *cfg
	next.Calendar.ICS = append(append([]config.ICSFeed(nil), cfg.Calendar.ICS...), config.ICSFeed{
		Name: strings.TrimSpace(r.FormValue("ics_name")),
		URL:  strings.TrimSpace(r.FormValue("ics_url")),
	})
	if err := h.saveCalendarsConfig(w, r, &next, fh); err != nil {
		return
	}
	h.fireSync()
	http.Redirect(w, r, "/admin/calendars?flash=ics_added", http.StatusSeeOther)
}

func (h *Handler) handleICSRemovePost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	name := strings.TrimSpace(r.FormValue("ics_name"))
	fh := r.FormValue("file_hash")
	next := *cfg
	var kept []config.ICSFeed
	for _, f := range cfg.Calendar.ICS {
		if f.Name != name {
			kept = append(kept, f)
		}
	}
	next.Calendar.ICS = kept
	next.Crews = append([]config.Crew(nil), cfg.Crews...)
	stripRemovedCalendar(&next, "ics:"+name)
	if err := h.saveCalendarsConfig(w, r, &next, fh); err != nil {
		return
	}
	h.fireSync()
	http.Redirect(w, r, "/admin/calendars?flash=ics_removed", http.StatusSeeOther)
}

func (h *Handler) handleGoogleCredsPost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh := r.FormValue("file_hash")
	clientID := strings.TrimSpace(r.FormValue("client_id"))
	clientSecret := strings.TrimSpace(r.FormValue("client_secret"))

	next := *cfg
	var g config.Google
	if cfg.Calendar.Google != nil {
		g = *cfg.Calendar.Google
	} else {
		// Leave Busy empty until OAuth finishes so saving credentials never
		// 503-locks the public booking pages before the owner signs in.
		g = config.Google{Busy: []string{}, Write: ""}
	}
	g.ClientID = clientID
	if clientSecret != "" {
		g.ClientSecretFile = "secrets/google_client_secret"
		g.ClientSecretEnv = ""
	}
	next.Calendar.Google = &g

	// Validate config and check stale hash BEFORE writing the secret file so a
	// refused save (400 or 409) leaves any existing secret untouched, while a
	// valid save writes the secret before config.toml points to it.
	if err := config.ValidateConfig(h.svc.DataDir, &next); err != nil {
		d := h.buildCalendarsData(r, cfg, fh)
		d.GoogleClientID = clientID
		h.setConfigError(&d.shellData, err)
		h.render(w, http.StatusBadRequest, "calendars.html", d)
		return
	}
	if fh != "" {
		if curHash, herr := config.ConfigHash(h.svc.DataDir); herr == nil && curHash != fh {
			h.renderStaleCalendars(w, r)
			return
		}
	}
	if clientSecret != "" {
		if _, err := config.WriteSecret(h.svc.DataDir, "google_client_secret", clientSecret); err != nil {
			d := h.buildCalendarsData(r, cfg, fh)
			d.Error = "Could not save client secret."
			h.render(w, http.StatusInternalServerError, "calendars.html", d)
			return
		}
	}
	if err := h.saveCalendarsConfig(w, r, &next, fh); err != nil {
		return
	}
	http.Redirect(w, r, "/admin/calendars?flash=google_saved", http.StatusSeeOther)
}

func (h *Handler) handleGoogleRemovePost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh := r.FormValue("file_hash")
	next := *cfg
	next.Calendar.Google = nil
	next.Crews = append([]config.Crew(nil), cfg.Crews...)
	if cfg.Calendar.Google != nil {
		for _, id := range cfg.Calendar.Google.Busy {
			stripRemovedCalendar(&next, "google:"+id)
		}
	}
	if err := h.saveCalendarsConfig(w, r, &next, fh); err != nil {
		return
	}
	h.finishCalendarRemoval(w, r, "google", "", "google_removed", calendar.TokenFile, "secrets/google_client_secret")
}

// finishCalendarRemoval drops the queued writes of a calendar already taken
// out of config.toml, deletes the credential files penciled stored for it
// (secrets, relative to the data folder) and goes back to the calendars page.
// A credential that could not be deleted is reported there, not hidden.
func (h *Handler) finishCalendarRemoval(w http.ResponseWriter, r *http.Request, provider, name, flash string, secrets ...string) {
	if _, err := h.svc.Store.AbandonCalendarEvents(r.Context(), provider, name, "calendar removed"); err != nil {
		h.logf("admin: drop queued %s calendar writes: %v", provider, err)
	}
	dest := "/admin/calendars?flash=" + flash
	for _, rel := range secrets {
		if err := os.Remove(filepath.Join(h.svc.DataDir, rel)); err != nil && !errors.Is(err, os.ErrNotExist) {
			h.logf("admin: delete the removed calendar's credentials: %v", err)
			dest = "/admin/calendars?err=secret_left"
		}
	}
	h.fireSync()
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func (h *Handler) handleGoogleStartPost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil || cfg.Calendar.Google == nil {
		http.Redirect(w, r, "/admin/calendars?err=missing_creds", http.StatusSeeOther)
		return
	}
	secret, err := cfg.Calendar.Google.ClientSecret(h.svc.DataDir)
	if err != nil {
		http.Redirect(w, r, "/admin/calendars?err=secret_unreadable", http.StatusSeeOther)
		return
	}
	state, err := randomToken(24)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Something went wrong", "Please try again.")
		return
	}
	verifier := oauth2.GenerateVerifier()
	sessHash := hashSessionToken(sessionFromContext(r.Context()))
	h.putOAuthState(state, oauthPending{
		verifier:    verifier,
		sessionHash: sessHash,
		expiresAt:   h.now().Add(10 * time.Minute),
	})

	redirect := cfg.Server.BaseURL + "/admin/calendars/google/callback"
	conf := calendar.OAuthConfig(cfg.Calendar.Google, secret, h.googleEndpoints(), redirect)
	authURL := conf.AuthCodeURL(state, oauth2.AccessTypeOffline,
		oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "consent"))
	http.Redirect(w, r, authURL, http.StatusSeeOther)
}

func (h *Handler) handleGoogleCallbackGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	pending, ok := h.takeOAuthState(state)
	sessHash := hashSessionToken(sessionFromContext(r.Context()))
	if !ok || subtle.ConstantTimeCompare([]byte(pending.sessionHash), []byte(sessHash)) != 1 || h.now().After(pending.expiresAt) {
		http.Redirect(w, r, "/admin/calendars?err=state_mismatch", http.StatusSeeOther)
		return
	}
	if q.Get("error") != "" {
		http.Redirect(w, r, "/admin/calendars?err=oauth_denied", http.StatusSeeOther)
		return
	}
	code := q.Get("code")
	if code == "" {
		http.Redirect(w, r, "/admin/calendars?err=no_code", http.StatusSeeOther)
		return
	}

	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil || cfg.Calendar.Google == nil {
		http.Redirect(w, r, "/admin/calendars?err=missing_creds", http.StatusSeeOther)
		return
	}
	secret, err := cfg.Calendar.Google.ClientSecret(h.svc.DataDir)
	if err != nil {
		http.Redirect(w, r, "/admin/calendars?err=secret_unreadable", http.StatusSeeOther)
		return
	}
	redirect := cfg.Server.BaseURL + "/admin/calendars/google/callback"
	conf := calendar.OAuthConfig(cfg.Calendar.Google, secret, h.googleEndpoints(), redirect)
	hctx := context.WithValue(r.Context(), oauth2.HTTPClient, &http.Client{Timeout: 30 * time.Second})
	tok, err := conf.Exchange(hctx, code, oauth2.VerifierOption(pending.verifier))
	if err != nil {
		http.Redirect(w, r, "/admin/calendars?err=exchange_failed", http.StatusSeeOther)
		return
	}
	if tok.RefreshToken == "" {
		http.Redirect(w, r, "/admin/calendars?err=no_refresh_token", http.StatusSeeOther)
		return
	}
	if err := calendar.SaveToken(h.svc.DataDir, tok); err != nil {
		http.Redirect(w, r, "/admin/calendars?err=token_save_failed", http.StatusSeeOther)
		return
	}
	h.fireSync()
	http.Redirect(w, r, "/admin/calendars?flash=google_connected", http.StatusSeeOther)
}

func (h *Handler) handleGoogleCalendarsPost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil || cfg.Calendar.Google == nil {
		http.Redirect(w, r, "/admin/calendars", http.StatusSeeOther)
		return
	}
	fh := r.FormValue("file_hash")
	next := *cfg
	g := *cfg.Calendar.Google
	busy := r.Form["busy"]
	if busy == nil {
		busy = []string{}
	}
	g.Busy = busy
	g.Write = strings.TrimSpace(r.FormValue("write"))
	next.Calendar.Google = &g
	if err := h.saveCalendarsConfig(w, r, &next, fh); err != nil {
		return
	}
	h.fireSync()
	http.Redirect(w, r, "/admin/calendars?flash=google_calendars", http.StatusSeeOther)
}

func (h *Handler) handleGoogleDisconnectPost(w http.ResponseWriter, r *http.Request) {
	if err := calendar.DeleteToken(h.svc.DataDir); err != nil {
		http.Redirect(w, r, "/admin/calendars?err=disconnect_failed", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/calendars?flash=google_disconnected", http.StatusSeeOther)
}

func (h *Handler) handleCalendarsSyncPost(w http.ResponseWriter, r *http.Request) {
	syncer := &calendar.Syncer{
		DataDir:   h.svc.DataDir,
		Store:     h.svc.Store,
		Endpoints: h.googleEndpoints(),
		CalDAV:    h.caldavHTTP,
		Now:       h.now,
		Logf:      h.logf,
	}
	if err := syncer.SyncOnce(r.Context()); err != nil {
		http.Redirect(w, r, "/admin/calendars?err=sync_failed", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/calendars?flash=synced", http.StatusSeeOther)
}

func (h *Handler) renderStaleCalendars(w http.ResponseWriter, r *http.Request) {
	cur, err := config.LoadConfig(h.svc.DataDir)
	if err != nil || cur == nil {
		h.renderAuthError(w, http.StatusConflict, "Settings changed", "The settings changed and could not be reloaded. Reload the page and try again.")
		return
	}
	fresh, _ := config.ConfigHash(h.svc.DataDir)
	d := h.buildCalendarsData(r, cur, fresh)
	d.StaleConflict = true
	d.CurrentOnDisk = string(config.FormatConfig(cur))
	d.Error = "These settings changed since you opened this page. Review and try again."
	h.render(w, http.StatusConflict, "calendars.html", d)
}

func (h *Handler) saveCalendarsConfig(w http.ResponseWriter, r *http.Request, next *config.Config, fh string) error {
	_, err := config.SaveConfig(h.svc.DataDir, next, fh)
	if errors.Is(err, config.ErrStale) {
		h.renderStaleCalendars(w, r)
		return err
	}
	if err != nil {
		cur, lerr := config.LoadConfig(h.svc.DataDir)
		if lerr != nil || cur == nil {
			h.logf("admin: save calendars: %v", err)
			h.renderAuthError(w, http.StatusBadRequest, "Could not save calendars", "Please check your entries and try again.")
			return err
		}
		d := h.buildCalendarsData(r, cur, fh)
		d.ICSName = strings.TrimSpace(r.FormValue("ics_name"))
		d.ICSURL = strings.TrimSpace(r.FormValue("ics_url"))
		if cid := strings.TrimSpace(r.FormValue("client_id")); cid != "" {
			d.GoogleClientID = cid
		}
		h.setConfigError(&d.shellData, err)
		h.render(w, http.StatusBadRequest, "calendars.html", d)
		return err
	}
	return nil
}

func (h *Handler) putOAuthState(state string, p oauthPending) {
	h.oauthMu.Lock()
	defer h.oauthMu.Unlock()
	now := h.now()
	for k, v := range h.oauthStates {
		if now.After(v.expiresAt) {
			delete(h.oauthStates, k)
		}
	}
	h.oauthStates[state] = p
}

func (h *Handler) takeOAuthState(state string) (oauthPending, bool) {
	h.oauthMu.Lock()
	defer h.oauthMu.Unlock()
	p, ok := h.oauthStates[state]
	if ok {
		delete(h.oauthStates, state)
	}
	return p, ok
}
