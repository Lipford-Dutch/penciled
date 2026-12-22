package admin

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

// customerData is one customer's history: their latest contact details and
// every appointment with their email (or phone, when there is no email).
type customerData struct {
	shellData
	Latest        booking.Booking // the most recently changed appointment
	PhoneURI      template.URL
	Address       string
	TimeZone      string
	Rows          []bookingRow
	BookAgainHref template.URL
}

func (h *Handler) handleCustomerGet(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.URL.Query().Get("email"))
	phone := strings.TrimSpace(r.URL.Query().Get("phone"))
	cfg, types, err := config.Load(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	list, err := h.svc.Store.ByCustomer(r.Context(), email, phone)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load appointments", err.Error())
		return
	}
	if len(list) == 0 {
		h.renderAuthError(w, http.StatusNotFound, "Customer not found", "No appointments have that email or phone number.")
		return
	}
	loc := cfg.Business.Location
	if loc == nil {
		loc = time.UTC
	}
	typeNames := map[string]string{}
	enabled := map[string]bool{}
	for _, et := range types {
		typeNames[et.Slug] = et.Name
		enabled[et.Slug] = et.Enabled && !et.Archived
	}
	latest := list[0]
	for _, b := range list[1:] {
		if b.UpdatedAt.After(latest.UpdatedAt) {
			latest = b
		}
	}
	d := customerData{
		shellData: h.newShell(r, latest.Name, "appointments"),
		Latest:    latest,
		PhoneURI:  telLink(latest.Phone),
		Address:   latest.Address(),
		TimeZone:  tz.Label(loc.String()),
	}
	for _, b := range list {
		d.Rows = append(d.Rows, newBookingRow(r, cfg, loc, typeNames, b))
	}
	// The last service is that of the newest appointment, when it can still be booked.
	last := ""
	if enabled[list[0].EventType] {
		last = list[0].EventType
	}
	d.BookAgainHref = bookAgainHref(latest, last)
	h.render(w, http.StatusOK, "customer.html", d)
}

// bookAgainHref opens the owner's new appointment form with the customer's
// details and service filled in.
func bookAgainHref(b booking.Booking, service string) template.URL {
	v := url.Values{}
	for k, val := range map[string]string{
		"type": service, "name": b.Name, "email": b.Email, "phone": b.Phone,
		"street": b.Street, "city": b.City, "postal_code": b.PostalCode,
	} {
		if val != "" {
			v.Set(k, val)
		}
	}
	return template.URL("/admin/bookings/new?" + v.Encode())
}
