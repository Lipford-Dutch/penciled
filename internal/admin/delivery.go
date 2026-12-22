package admin

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type deliveryRow struct {
	Kind        string
	KindLabel   string
	Detail      string
	ID          int64
	Provider    string
	BookingID   int64
	BookingHref string
	BookingText string
	State       string
	StateLabel  string
	CanRetry    bool
	Error       string
	When        string
}

type deliveryPageData struct {
	shellData
	TimeZone    string
	Items       []deliveryRow
	FailedCount int
	HeldCount   int
}

func (h *Handler) handleDeliveryGet(w http.ResponseWriter, r *http.Request) {
	d := deliveryPageData{
		shellData: h.newShell(r, "Email and calendar delivery", "connect/delivery"),
	}
	switch r.URL.Query().Get("flash") {
	case "retried":
		d.Flash = "Item queued to retry now."
	case "retried_all":
		d.Flash = "All failed items queued to retry now."
	}

	loc := time.UTC
	tf := config.TimeFormat12h
	zone := "UTC"
	if cfg, err := config.LoadConfig(h.svc.DataDir); err == nil {
		if cfg.Business.Location != nil {
			loc = cfg.Business.Location
		}
		if cfg.Business.TimeZone != "" {
			zone = cfg.Business.TimeZone
		}
		if cfg.Business.TimeFormat != "" {
			tf = cfg.Business.TimeFormat
		}
	}
	d.TimeZone = tz.Label(zone)

	items, err := h.svc.Store.DeliveryItems(r.Context(), h.now())
	if err != nil {
		h.logf("admin: load delivery items: %v", err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load delivery queue", "Please try again.")
		return
	}

	bookingCache := map[int64]string{}
	for _, it := range items {
		detail := it.SubKind
		if it.Kind == store.DeliveryKindMail && detail == store.MailKindMeetingLink {
			detail = "Meeting link"
		}
		row := deliveryRow{
			Kind:       it.Kind,
			KindLabel:  deliveryKindLabel(it.Kind, it.Provider),
			Detail:     detail,
			ID:         it.ID,
			Provider:   it.Provider,
			BookingID:  it.BookingID,
			State:      it.State,
			StateLabel: deliveryStateLabel(it.State),
			CanRetry:   it.State == store.DeliveryStateFailed || it.State == store.DeliveryStateRetrying,
			Error:      it.Error,
		}
		if !it.At.IsZero() {
			local := it.At.In(loc)
			row.When = local.Format("2006-01-02") + " " + config.FormatClock(local, tf)
		}
		if it.BookingID > 0 {
			row.BookingHref = fmt.Sprintf("/admin/bookings/%d", it.BookingID)
			if lbl, ok := bookingCache[it.BookingID]; ok {
				row.BookingText = lbl
			} else {
				lbl := fmt.Sprintf("Appointment #%d", it.BookingID)
				if b, berr := h.svc.Get(r.Context(), booking.ByID(it.BookingID)); berr == nil {
					lbl = fmt.Sprintf("#%d · %s", b.ID, b.Name)
				}
				bookingCache[it.BookingID] = lbl
				row.BookingText = lbl
			}
		}
		if row.CanRetry {
			d.FailedCount++
		} else {
			d.HeldCount++
		}
		d.Items = append(d.Items, row)
	}
	h.render(w, http.StatusOK, "delivery.html", d)
}

func (h *Handler) handleDeliveryRetryPost(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.PostFormValue("kind"))
	provider := strings.TrimSpace(r.PostFormValue("provider"))
	id, err := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("id")), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusBadRequest, "Invalid delivery item", "Reload the page and try again.")
		return
	}
	if _, err := h.svc.Store.RetryDeliveryItem(r.Context(), kind, id, provider, h.now()); err != nil {
		h.logf("admin: retry delivery %s/%d: %v", kind, id, err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not retry item", "Please try again.")
		return
	}
	h.wakeDelivery(kind)
	http.Redirect(w, r, "/admin/delivery?flash=retried", http.StatusSeeOther)
}

func (h *Handler) handleDeliveryRetryAllPost(w http.ResponseWriter, r *http.Request) {
	if _, err := h.svc.Store.RetryAllFailedDeliveries(r.Context(), h.now()); err != nil {
		h.logf("admin: retry all deliveries: %v", err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not retry failed items", "Please try again.")
		return
	}
	h.wakeDelivery("")
	http.Redirect(w, r, "/admin/delivery?flash=retried_all", http.StatusSeeOther)
}

func (h *Handler) wakeDelivery(kind string) {
	if kind == "" || kind == store.DeliveryKindMail || kind == store.DeliveryKindReminder || kind == store.DeliveryKindWebhook || kind == store.DeliveryKindCalendar {
		if h.svc.WakeNotify != nil {
			h.svc.WakeNotify()
		}
	}
	if kind == "" || kind == store.DeliveryKindCalendar {
		h.fireSync()
	}
}

func deliveryKindLabel(kind, provider string) string {
	switch kind {
	case store.DeliveryKindMail:
		return "Email"
	case store.DeliveryKindReminder:
		return "Reminder email"
	case store.DeliveryKindCalendar:
		if provider == "caldav" {
			return "CalDAV calendar"
		}
		return "Google Calendar"
	case store.DeliveryKindWebhook:
		return "Webhook"
	default:
		return kind
	}
}

func deliveryStateLabel(state string) string {
	switch state {
	case store.DeliveryStateFailed:
		return "Failed"
	case store.DeliveryStateRetrying:
		return "Retrying"
	case store.DeliveryStateHeld:
		return "Held"
	default:
		return state
	}
}
