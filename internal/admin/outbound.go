package admin

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// outboundResumeData is the confirm page for resuming paused sending.
type outboundResumeData struct {
	shellData
	Paused bool
	Reason string
	Held   store.HeldOutbound
	Origin string // the public address resuming records as this install's home
	Local  bool   // Origin is loopback, so nothing is recorded
}

// heldSummary names everything a pause holds back, with counts.
func heldSummary(h store.HeldOutbound) string {
	parts := []string{
		plural(h.Emails, "email", "emails"),
		plural(h.GoogleWrites, "Google Calendar write", "Google Calendar writes"),
		plural(h.CalDAVWrites, "CalDAV calendar write", "CalDAV calendar writes"),
		plural(h.Webhooks, "webhook delivery", "webhook deliveries"),
	}
	return strings.Join(parts[:3], ", ") + " and " + parts[3]
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// handleOutboundResumeGet shows what resuming will send before it happens.
func (h *Handler) handleOutboundResumeGet(w http.ResponseWriter, r *http.Request) {
	d := outboundResumeData{shellData: h.newShell(r, "Resume sending", "dashboard")}
	inst, err := h.svc.Store.InstanceState(r.Context())
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not read the sending state", "Please try again.")
		return
	}
	d.Paused, d.Reason = inst.OutboundPaused, inst.OutboundPausedReason
	if d.Held, err = h.svc.Store.HeldOutbound(r.Context()); err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not read the sending state", "Please try again.")
		return
	}
	if cfg, err := config.LoadConfig(h.svc.DataDir); err == nil {
		d.Origin = store.NormalizeOrigin(cfg.Server.BaseURL)
		d.Local = store.IsLocalOrigin(d.Origin)
	}
	h.render(w, http.StatusOK, "outbound_resume.html", d)
}

// handleOutboundResumePost resumes sending and records the configured
// public address as this install's home. CSRF is checked in ServeHTTP.
func (h *Handler) handleOutboundResumePost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not read config.toml", err.Error())
		return
	}
	if _, err := h.svc.Store.ResumeOutbound(r.Context(), cfg.Server.BaseURL, h.now()); err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not resume sending", "Please try again.")
		return
	}
	h.logf("admin: outbound delivery resumed from the admin")
	if h.svc.WakeNotify != nil {
		h.svc.WakeNotify()
	}
	if h.triggerSync != nil {
		h.triggerSync()
	}
	http.Redirect(w, r, "/admin?outbound=resumed", http.StatusSeeOther)
}
