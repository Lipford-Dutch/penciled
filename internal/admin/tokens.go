package admin

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/ops"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type tokenRow struct {
	ID        int64
	Name      string
	Hint      string
	Scopes    string
	CreatedAt string
	LastUsed  string
	RevokedAt string
	Active    bool
}

type tokensPageData struct {
	shellData
	BaseURL        string
	TimeZone       string
	AgentDiscovery bool

	// Create form values (preserved on validation error).
	Name       string
	ScopeRead  bool
	ScopeBook  bool
	ScopeAdmin bool

	// CreatedToken is populated only on the single POST response that created
	// the token; it is never persisted or shown again.
	CreatedToken  string
	CreatedName   string
	CreatedScopes string

	// Confirm step before revoking a token.
	ConfirmRevokeID   int64
	ConfirmRevokeName string
	ConfirmRevokeHint string

	Tokens []tokenRow
}

func (h *Handler) buildTokensData(r *http.Request) (tokensPageData, error) {
	sh := h.newShell(r, "API tokens", "settings/integrations")
	d := tokensPageData{
		shellData:      sh,
		ScopeRead:      true,
		AgentDiscovery: true,
	}
	loc := time.UTC
	timeFmt := config.TimeFormat12h
	if cfg, err := config.LoadConfig(h.svc.DataDir); err == nil {
		d.BaseURL = cfg.Server.BaseURL
		d.AgentDiscovery = cfg.Server.AgentDiscovery
		if cfg.Business.Location != nil {
			loc = cfg.Business.Location
		}
		if cfg.Business.TimeZone != "" {
			d.TimeZone = cfg.Business.TimeZone
		}
		if cfg.Business.TimeFormat != "" {
			timeFmt = cfg.Business.TimeFormat
		}
	}
	if d.TimeZone == "" {
		d.TimeZone = "UTC"
	}
	d.TimeZone = tz.Label(d.TimeZone)

	list, err := h.svc.Store.APITokens(r.Context())
	if err != nil {
		return d, err
	}
	fmtTime := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		local := t.In(loc)
		return local.Format("2006-01-02") + " " + config.FormatClock(local, timeFmt)
	}
	// Show newest tokens first, with active tokens before revoked ones.
	slices.SortFunc(list, func(a, b store.APIToken) int {
		if a.Active() != b.Active() {
			if a.Active() {
				return -1
			}
			return 1
		}
		if a.ID > b.ID {
			return -1
		}
		if a.ID < b.ID {
			return 1
		}
		return 0
	})
	d.Tokens = make([]tokenRow, len(list))
	for i, tok := range list {
		d.Tokens[i] = tokenRow{
			ID:        tok.ID,
			Name:      tok.Name,
			Hint:      tok.Hint,
			Scopes:    strings.Join(tok.Scopes, ", "),
			CreatedAt: fmtTime(tok.CreatedAt),
			LastUsed:  fmtTime(tok.LastUsed),
			RevokedAt: fmtTime(tok.Revoked),
			Active:    tok.Active(),
		}
	}
	return d, nil
}

func (h *Handler) handleTokensGet(w http.ResponseWriter, r *http.Request) {
	d, err := h.buildTokensData(r)
	if err != nil {
		h.logf("admin: tokens list: %v", err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load API tokens", "Please try again.")
		return
	}
	if r.URL.Query().Get("revoked") == "1" {
		d.Flash = "Token revoked. It stopped working immediately."
	}
	if rawID := strings.TrimSpace(r.URL.Query().Get("revoke")); rawID != "" {
		if id, err := strconv.ParseInt(rawID, 10, 64); err == nil && id > 0 {
			for _, tok := range d.Tokens {
				if tok.ID == id && tok.Active {
					d.ConfirmRevokeID = tok.ID
					d.ConfirmRevokeName = tok.Name
					d.ConfirmRevokeHint = tok.Hint
					break
				}
			}
		}
	}
	h.render(w, http.StatusOK, "tokens.html", d)
}

func (h *Handler) handleTokensCreatePost(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.FormValue("name"))
	rawScopes := r.Form["scope"]
	var scopes []string
	for _, sc := range ops.Scopes {
		if slices.Contains(rawScopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	// Reject any unknown scope value sent in the form.
	for _, sc := range rawScopes {
		if !slices.Contains(ops.Scopes, sc) {
			d, err := h.buildTokensData(r)
			if err != nil {
				h.logf("admin: tokens list: %v", err)
				h.renderAuthError(w, http.StatusInternalServerError, "Could not load API tokens", "Please try again.")
				return
			}
			d.Name = name
			d.ScopeRead = slices.Contains(scopes, ops.ScopeRead)
			d.ScopeBook = slices.Contains(scopes, ops.ScopeBook)
			d.ScopeAdmin = slices.Contains(scopes, ops.ScopeAdmin)
			d.Error = "Unknown scope selected."
			h.render(w, http.StatusUnprocessableEntity, "tokens.html", d)
			return
		}
	}

	rawToken, tok, err := ops.CreateToken(r.Context(), h.svc.Store, name, scopes, h.now())
	if err != nil {
		d, listErr := h.buildTokensData(r)
		if listErr != nil {
			h.logf("admin: tokens list: %v", listErr)
			h.renderAuthError(w, http.StatusInternalServerError, "Could not load API tokens", "Please try again.")
			return
		}
		d.Name = name
		d.ScopeRead = slices.Contains(scopes, ops.ScopeRead)
		d.ScopeBook = slices.Contains(scopes, ops.ScopeBook)
		d.ScopeAdmin = slices.Contains(scopes, ops.ScopeAdmin)
		if name == "" {
			addFieldError(&d.shellData, "token_name", "Token name", "must not be empty")
		} else if len(scopes) == 0 {
			addFieldError(&d.shellData, "token_scopes", "Scopes", "choose at least one scope")
		} else {
			d.Error = err.Error()
		}
		h.render(w, http.StatusUnprocessableEntity, "tokens.html", d)
		return
	}

	d, err := h.buildTokensData(r)
	if err != nil {
		h.logf("admin: tokens list: %v", err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load API tokens", "Please try again.")
		return
	}
	d.CreatedToken = rawToken
	d.CreatedName = tok.Name
	d.CreatedScopes = strings.Join(tok.Scopes, ", ")
	d.Flash = "API token created. Copy it now — it will not be shown again."
	h.render(w, http.StatusOK, "tokens.html", d)
}

func (h *Handler) handleTokensRevokePost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Token not found", "That API token does not exist.")
		return
	}
	if _, err := h.svc.Store.RevokeAPIToken(r.Context(), id, h.now()); err != nil {
		if errors.Is(err, store.ErrNoAPIToken) {
			h.renderAuthError(w, http.StatusNotFound, "Token not found", "That API token does not exist.")
			return
		}
		h.logf("admin: revoke token %d: %v", id, err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not revoke token", "Please try again.")
		return
	}
	http.Redirect(w, r, "/admin/tokens?revoked=1", http.StatusSeeOther)
}
