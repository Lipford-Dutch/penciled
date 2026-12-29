package admin

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/webhook"
)

type webhookRow struct {
	store.Webhook
	History []store.WebhookResult
}

func (h *Handler) handleWebhooks(w http.ResponseWriter, r *http.Request) {
	d := struct {
		shellData
		Secret         string
		Events         []string
		Hooks          []webhookRow
		Name           string
		URL            string
		SelectedEvents []string
	}{
		shellData: h.newShell(r, "Webhooks", "settings/integrations"),
		Events:    []string{"booking.created", "booking.rescheduled", "booking.updated", "booking.reassigned", "booking.canceled", "booking.on_the_way", "booking.completed", "calendar.sync_failed"},
	}
	ctx := r.Context()
	st := h.svc.Store
	status := http.StatusOK
	if r.Method == "POST" {
		name := strings.TrimSpace(r.PostFormValue("name"))
		raw := strings.TrimSpace(r.PostFormValue("url"))
		events := r.PostForm["event"]
		d.Name = name
		d.URL = raw
		d.SelectedEvents = events
		if name == "" || len(name) > 100 {
			addFieldError(&d.shellData, "hook-name", "Name", "enter a name of up to 100 characters")
		}
		if !webhook.ValidURL(raw) {
			addFieldError(&d.shellData, "hook-url", "Endpoint URL", "enter a public HTTPS URL")
		}
		if len(events) == 0 || len(events) > len(d.Events) || slices.ContainsFunc(events, func(e string) bool { return !slices.Contains(d.Events, e) }) {
			addFieldError(&d.shellData, "hook-events", "Events", "choose at least one valid event")
		}
		if len(d.ErrorItems) > 0 {
			status = http.StatusUnprocessableEntity
		} else {
			secret, err := st.CreateWebhook(ctx, name, raw, events, h.now())
			if err != nil {
				h.webhookError(w, "create", err)
				return
			}
			d.Secret = secret
			d.Name = ""
			d.URL = ""
			d.SelectedEvents = nil
		}
	}
	hooks, err := st.Webhooks(ctx)
	if err != nil {
		h.webhookError(w, "list", err)
		return
	}
	for _, hook := range hooks {
		history, err := st.RecentDeliveries(ctx, hook.ID)
		if err != nil {
			h.webhookError(w, "read deliveries of", err)
			return
		}
		for i, result := range history {
			if result.Status != "" {
				history[i].Status = strings.ToUpper(result.Status[:1]) + result.Status[1:]
			}
		}
		// A receiver may put credentials in the path or query.
		if u, err := url.Parse(hook.URL); err == nil {
			hook.URL = u.Host
		} else {
			hook.URL = ""
		}
		hook.Events = strings.ReplaceAll(hook.Events, ",", ", ")
		d.Hooks = append(d.Hooks, webhookRow{hook, history})
	}
	if r.URL.Query().Get("queued") == "1" {
		d.Flash = "Test queued. Refresh to see the result."
	}
	h.render(w, status, "webhooks.html", d)
}

// webhookError logs why what failed and shows the generic error page.
func (h *Handler) webhookError(w http.ResponseWriter, what string, err error) {
	h.logf("admin: %s webhook: %v", what, err)
	h.renderAuthError(w, 500, "Could not update webhooks", "Refresh the list and try again.")
}

func (h *Handler) handleWebhookAction(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	st := h.svc.Store
	dest := "/admin/webhooks"
	action := r.PostFormValue("action")
	switch action {
	case "enable", "disable":
		err = st.SetWebhookEnabled(r.Context(), id, action == "enable", h.now())
	case "delete":
		err = st.DeleteWebhook(r.Context(), id)
	case "test":
		err = st.QueueWebhookTest(r.Context(), id, h.now())
		dest += "?queued=1"
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.webhookError(w, action, err)
		return
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}
