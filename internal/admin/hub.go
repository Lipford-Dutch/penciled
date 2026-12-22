package admin

import (
	"fmt"
	"net/http"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// hubLink is one card on a hub page: a settings page and its state in a line.
type hubLink struct {
	Title, Text, Href, Status string
}

type hubData struct {
	shellData
	Heading, Intro string
	Links          []hubLink
}

// handleConnectGet is the "Calendars & email" hub: one place that leads to
// the calendar and mail settings and says whether each is set up.
func (h *Handler) handleConnectGet(w http.ResponseWriter, r *http.Request) {
	d := hubData{
		shellData: h.newShell(r, "Calendars & email", "connect"),
		Heading:   "Calendars & email",
		Intro:     "Connect the calendars penciled reads your busy time from and writes appointments to, and the mailbox it sends email from.",
	}
	cals, mailStatus := "No calendar connected yet", "Email is off"
	if cfg, err := config.LoadConfig(h.svc.DataDir); err == nil {
		n := len(cfg.Calendar.ICS) + len(cfg.Calendar.CalDAV)
		if cfg.Calendar.Google != nil {
			n++
		}
		if n == 1 {
			cals = "1 calendar connected"
		} else if n > 1 {
			cals = fmt.Sprintf("%d calendars connected", n)
		}
		if cfg.Mail != nil {
			mailStatus = "Sending from " + cfg.Mail.From.Address
		}
	}
	deliveryStatus := "All caught up"
	if h.svc != nil && h.svc.Store != nil {
		if failed, err := h.svc.Store.FailedDeliveryCount(r.Context()); err == nil && failed > 0 {
			deliveryStatus = plural(failed, "failed item", "failed items")
		}
	}
	d.Links = []hubLink{
		{Title: "Calendars", Href: "/admin/calendars", Status: cals,
			Text: "Google Calendar, Apple iCloud and other CalDAV calendars, and calendar feeds."},
		{Title: "Email", Href: "/admin/mail", Status: mailStatus,
			Text: "Your own mailbox, for confirmations and reminders to customers and notices to you."},
		{Title: "Email and calendar delivery", Href: "/admin/delivery", Status: deliveryStatus,
			Text: "Failed and held emails, calendar writes and webhooks, with retry."},
	}
	h.render(w, http.StatusOK, "hub.html", d)
}

// handleIntegrationsGet leads to API tokens and webhooks.
func (h *Handler) handleIntegrationsGet(w http.ResponseWriter, r *http.Request) {
	d := hubData{
		shellData: h.newShell(r, "Integrations", "settings/integrations"),
		Heading:   "Integrations",
		Intro:     "Let your own scripts, AI agents and other apps read and make appointments.",
	}
	tokens, hooks := "No tokens", "No endpoints"
	if list, err := h.svc.Store.APITokens(r.Context()); err == nil {
		n := 0
		for _, t := range list {
			if t.Active() {
				n++
			}
		}
		if n > 0 {
			tokens = plural(n, "active token", "active tokens")
		}
	}
	if list, err := h.svc.Store.Webhooks(r.Context()); err == nil && len(list) > 0 {
		hooks = plural(len(list), "endpoint", "endpoints")
	}
	d.Links = []hubLink{
		{Title: "API tokens", Href: "/admin/tokens", Status: tokens,
			Text: "Tokens for the REST API and MCP, each with its own scopes."},
		{Title: "Webhooks", Href: "/admin/webhooks", Status: hooks,
			Text: "Signed notices to an address you trust when an appointment is made, moved or cancelled."},
	}
	h.render(w, http.StatusOK, "hub.html", d)
}
