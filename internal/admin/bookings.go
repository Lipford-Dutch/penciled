package admin

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

const bookingsPageSize = 25

type bookingRow struct {
	ID        int64
	Date      string
	When      string
	EventName string
	CrewName  string
	Name      string
	Email     string
	Address   string
	Meeting   *meetingCell
	Status    string
	Cancelled bool

	CustomerHref string // the customer's history
}

type crewFilterLink struct {
	Slug   string
	Name   string
	Href   string
	Active bool
}

type bookingsListData struct {
	shellData
	Tab        string // "upcoming" or "past"
	CrewFilter string
	MultiCrew  bool
	CrewLinks  []crewFilterLink
	TimeZone   string
	WeekHref   string
	ExportHref string
	Rows       []bookingRow
	Page       int
	HasPrev    bool
	HasNext    bool
	PrevPage   int
	NextPage   int
	Total      int

	Query    string       // the search, when there is one: every tab, newest first
	PrevHref template.URL // pagination links that keep the tab, crew and search
	NextHref template.URL
}

func (h *Handler) handleBookingsList(w http.ResponseWriter, r *http.Request) {
	cfg, types, err := config.Load(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	typeNames := map[string]string{}
	for _, et := range types {
		typeNames[et.Slug] = et.Name
	}

	tab := r.URL.Query().Get("tab")
	if tab != "past" {
		tab = "upcoming"
	}
	crewFilter := strings.TrimSpace(r.URL.Query().Get("crew"))
	if crewFilter != "" && cfg.CrewBySlug(crewFilter) == nil {
		crewFilter = ""
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}

	now := h.now()
	query := searchQuery(r)
	var all, filtered []booking.Booking
	if query != "" {
		found, err := h.svc.Store.Search(r.Context(), query)
		if err != nil {
			h.renderAuthError(w, http.StatusInternalServerError, "Could not search appointments", err.Error())
			return
		}
		filtered = keepCrew(found, crewFilter)
	} else if all, err = h.svc.List(r.Context(), booking.Filter{IncludeCancelled: true, CrewSlug: crewFilter}); err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load appointments", err.Error())
		return
	}
	for _, b := range all {
		if tab == "past" {
			if !b.End.After(now) {
				filtered = append(filtered, b)
			}
		} else {
			if b.End.After(now) {
				filtered = append(filtered, b)
			}
		}
	}
	if tab == "past" && query == "" {
		sort.Slice(filtered, func(i, j int) bool {
			if !filtered[i].Start.Equal(filtered[j].Start) {
				return filtered[i].Start.After(filtered[j].Start)
			}
			return filtered[i].ID > filtered[j].ID
		})
	}

	total := len(filtered)
	// Clamp the page before multiplying: a huge ?page= would overflow to a
	// negative index.
	if maxPage := total/bookingsPageSize + 1; page > maxPage {
		page = maxPage
	}
	startIdx := (page - 1) * bookingsPageSize
	if startIdx > total {
		startIdx = total
	}
	endIdx := startIdx + bookingsPageSize
	if endIdx > total {
		endIdx = total
	}

	loc := cfg.Business.Location
	if loc == nil {
		loc = time.UTC
	}
	rows := make([]bookingRow, 0, endIdx-startIdx)
	for _, b := range filtered[startIdx:endIdx] {
		rows = append(rows, newBookingRow(r, cfg, loc, typeNames, b))
	}

	multiCrew := cfg.MultiCrew() && cfg.Business.ShowsVisits() // crews are hidden in meetings mode
	var crewLinks []crewFilterLink
	if multiCrew {
		q := func(slug string) string {
			v := url.Values{"tab": {tab}}
			if query != "" {
				v.Set("q", query)
			}
			if slug != "" {
				v.Set("crew", slug)
			}
			return "/admin/bookings?" + v.Encode()
		}
		crewLinks = append(crewLinks, crewFilterLink{Slug: "", Name: "All crews", Href: q(""), Active: crewFilter == ""})
		for _, cr := range cfg.Crews {
			crewLinks = append(crewLinks, crewFilterLink{Slug: cr.Slug, Name: cr.Name, Href: q(cr.Slug), Active: crewFilter == cr.Slug})
		}
	}

	weekHref := "/admin/week"
	exportVals := url.Values{"tab": {tab}}
	if crewFilter != "" {
		weekHref = "/admin/week?" + url.Values{"crew": {crewFilter}}.Encode()
		exportVals.Set("crew", crewFilter)
	}
	if query != "" {
		exportVals.Set("q", query)
	}
	pageHref := func(p int) template.URL {
		v := url.Values{"page": {strconv.Itoa(p)}}
		for k := range exportVals {
			v.Set(k, exportVals.Get(k))
		}
		return template.URL("/admin/bookings?" + v.Encode())
	}
	d := bookingsListData{
		shellData:  h.newShell(r, "Appointments", "appointments"),
		Tab:        tab,
		CrewFilter: crewFilter,
		MultiCrew:  multiCrew,
		CrewLinks:  crewLinks,
		TimeZone:   tz.Label(loc.String()),
		WeekHref:   weekHref,
		ExportHref: "/admin/bookings/export?" + exportVals.Encode(),
		Rows:       rows,
		Page:       page,
		HasPrev:    page > 1,
		HasNext:    endIdx < total,
		PrevPage:   page - 1,
		NextPage:   page + 1,
		Total:      total,
		Query:      query,
		PrevHref:   pageHref(page - 1),
		NextHref:   pageHref(page + 1),
	}
	h.render(w, http.StatusOK, "bookings.html", d)
}

type reschedGroup struct {
	Label string // "Monday 2027-03-08"
	Slots []reschedOption
}

type reschedOption struct {
	Value string
	Label string
}

// calEventRow is a booking's event on one write-back calendar.
type calEventRow struct {
	Label      string
	CalendarID string
	State      string
	Error      string
}

type mailLogRow struct {
	When      string
	Kind      string
	Recipient string
	Status    string
	Error     string
}

type bookingDetailData struct {
	shellData
	Booking       booking.Booking
	EventName     string
	CrewName      string
	ShowCrew      bool
	MultiCrew     bool
	EligibleCrews []config.Crew
	jobStatusView
	DateLabel       string
	WhenLabel       string
	TimeZone        string
	IsConfirmed     bool
	IsPast          bool // confirmed and over: shown, never changed
	MailOn          bool
	ShowCancel      bool // the confirmation step, before anything is cancelled
	PhoneURI        template.URL
	Address         string
	MapsURL         template.URL
	Meeting         *meetingCell
	MeetingEdit     *meetingChange // the owner's choice of method, when the service offers several
	CanEditMeetLink bool           // confirmed google_meet appointment: owner can add or replace link by hand
	MeetLinkError   string         // non-empty when Google Meet link creation failed
	MailLogs        []mailLogRow
	HasCalEvent     bool
	CalEvents       []calEventRow
	OpenSlots       []reschedGroup
	Reminders       []reminderRow

	CustomerHref string       // the customer's history
	Details      *detailsForm // "Edit customer details"; nil when the service is gone
	PrivateNote  string       // the owner's own note, never shown to the customer
	Warning      string       // a kept edit the owner should check
}

// reminderRow is one reminder email on the booking page.
type reminderRow struct {
	Lead   string // "24h before"
	Due    string // when it is or was due, in the business zone
	Status string // in words
	Error  string
}

// reminderStatus says what became of a reminder in a few words.
func reminderStatus(r store.Reminder) string {
	switch r.Status {
	case store.ReminderPending:
		if r.Attempts > 0 {
			return "retrying"
		}
		return "scheduled"
	case store.ReminderSending:
		return "sending"
	case store.ReminderSent:
		return "sent"
	case store.ReminderFailed:
		return "failed"
	case store.ReminderCancelled:
		return "not sent (appointment cancelled or moved)"
	case store.ReminderSkipped:
		return "skipped"
	}
	return r.Status
}

func (h *Handler) handleBookingDetailGet(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	h.renderBookingDetail(w, r, id, http.StatusOK, "")
}

func (h *Handler) renderBookingDetail(w http.ResponseWriter, r *http.Request, id int64, status int, errMsg string) {
	b, err := h.svc.Get(r.Context(), booking.ByID(id))
	if errors.Is(err, booking.ErrNotFound) {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load appointment", err.Error())
		return
	}
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	eventName := b.EventType
	var et *config.EventType
	if _, loaded, lerr := config.LoadType(h.svc.DataDir, b.EventType); lerr == nil {
		et = loaded
		eventName = loaded.Name
	}

	loc := cfg.Business.Location
	if loc == nil {
		loc = time.UTC
	}
	st, en := b.Start.In(loc), b.End.In(loc)
	when := config.FormatClock(st, cfg.Business.TimeFormat)
	if b.Kind == "window" {
		when = config.FormatClock(st, cfg.Business.TimeFormat) + " to " + config.FormatClock(en, cfg.Business.TimeFormat)
	}

	d := bookingDetailData{
		shellData:     h.newShell(r, fmt.Sprintf("Appointment #%d", b.ID), "appointments"),
		Booking:       b,
		EventName:     eventName,
		CrewName:      crewNameFor(cfg, b.CrewSlug),
		ShowCrew:      cfg.MultiCrew() || b.CrewSlug != "",
		MultiCrew:     cfg.MultiCrew(),
		EligibleCrews: cfg.EligibleCrews(et),
		jobStatusView: h.jobStatus(b, loc, cfg.Business.TimeFormat),
		DateLabel:     st.Format("2006-01-02"),
		WhenLabel:     when,
		TimeZone:      tz.Label(loc.String()),
		IsConfirmed:   b.Status == booking.StatusConfirmed,
		IsPast:        b.Status == booking.StatusConfirmed && !b.End.After(h.now()),
		PhoneURI:      telLink(b.Phone),
		Address:       b.Address(),
		MapsURL:       mapsLink(r, b.Address()),
		Meeting:       meetingCellFor(r, b),
	}
	if d.IsConfirmed && !d.IsPast {
		d.MeetingEdit = meetingChangeFor(cfg, et, b)
		d.CanEditMeetLink = b.Meeting.Method == config.MethodGoogleMeet
	}
	d.CustomerHref = customerHref(b)
	d.Details = newDetailsForm(r, cfg, et, b, d.IsConfirmed && b.End.After(h.now()))
	if note, err := h.svc.Store.PrivateNote(r.Context(), b.ID); err == nil {
		d.PrivateNote = note
	}
	if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/private-note") {
		d.PrivateNote = r.PostFormValue("private_note")
	}
	d.MailOn = cfg.Mail != nil
	d.ShowCancel = d.IsConfirmed && !d.IsPast && r.Method == http.MethodGet && r.URL.Query().Get("action") == "cancel"
	if errMsg != "" {
		d.Error = errMsg
	} else {
		switch r.URL.Query().Get("flash") {
		case "created":
			d.Flash = "Appointment created."
		case "cancelled":
			d.Flash = "Appointment cancelled."
		case "rescheduled":
			d.Flash = "Appointment rescheduled."
		case "crew":
			d.Flash = "Crew updated."
		case "meeting":
			d.Flash = "How you meet was changed. The customer is sent the update."
		case "meeting_link":
			if d.MailOn {
				d.Flash = "Meeting link saved. The customer is emailed the link."
			} else {
				d.Flash = "Meeting link saved."
			}
		default:
			d.Flash, d.Warning = detailsFlash(r.URL.Query().Get("flash"))
			if d.Flash == "" {
				d.Flash = statusFlash(r.URL.Query().Get("flash"))
			}
		}
	}

	if logs, err := h.svc.Store.MailLogs(r.Context(), b.ID); err == nil {
		for _, m := range logs {
			at := m.At.In(loc)
			d.MailLogs = append(d.MailLogs, mailLogRow{
				When:      at.Format("2006-01-02") + " " + config.FormatClock(at, cfg.Business.TimeFormat),
				Kind:      m.Kind,
				Recipient: m.RecipientRole,
				Status:    m.Status,
				Error:     m.Error,
			})
		}
	}
	if rems, err := h.svc.Store.Reminders(r.Context(), b.ID); err == nil {
		for _, rm := range rems {
			due := rm.DueAt.In(loc)
			row := reminderRow{
				Lead:   config.FormatDuration(rm.Lead) + " before",
				Due:    due.Format("2006-01-02") + " " + config.FormatClock(due, cfg.Business.TimeFormat),
				Status: reminderStatus(rm),
			}
			if rm.Status == store.ReminderFailed || rm.Status == store.ReminderSkipped || rm.Attempts > 0 {
				row.Error = rm.LastError
			}
			d.Reminders = append(d.Reminders, row)
		}
	}
	for _, p := range []struct{ provider, label string }{{"google", "Google Calendar"}, {"caldav", "CalDAV calendar"}} {
		if ce, ok, err := h.svc.Store.CalendarEvent(r.Context(), b.ID, p.provider); err == nil && ok {
			d.HasCalEvent = true
			d.CalEvents = append(d.CalEvents, calEventRow{Label: p.label, CalendarID: ce.CalendarID, State: ce.State, Error: ce.LastError})
			if p.provider == "google" && b.Meeting.Method == config.MethodGoogleMeet && b.Meeting.URL == "" && ce.LastError != "" {
				d.MeetLinkError = ce.LastError
			}
		}
	}

	if d.IsConfirmed && !d.IsPast && et != nil && et.Enabled && !et.Archived {
		now := h.now()
		to := now.Add(time.Duration(et.HowFarAhead+2) * 24 * time.Hour)
		if open, err := h.svc.OpenForMove(r.Context(), b, now, to, now); err == nil {
			for _, sl := range open {
				sst, sen := sl.Start.In(loc), sl.End.In(loc)
				lbl := sst.Format("2006-01-02") + " · " + config.FormatClock(sst, cfg.Business.TimeFormat)
				if b.Kind == "window" {
					lbl = sst.Format("2006-01-02") + " · " + config.FormatClock(sst, cfg.Business.TimeFormat) + " to " + config.FormatClock(sen, cfg.Business.TimeFormat)
				}
				day := sst.Format("Monday 2006-01-02")
				if n := len(d.OpenSlots); n == 0 || d.OpenSlots[n-1].Label != day {
					d.OpenSlots = append(d.OpenSlots, reschedGroup{Label: day})
				}
				g := &d.OpenSlots[len(d.OpenSlots)-1]
				g.Slots = append(g.Slots, reschedOption{
					Value: sl.Start.UTC().Format(time.RFC3339),
					Label: lbl,
				})
			}
		}
	}

	h.render(w, status, "booking_detail.html", d)
}

func (h *Handler) handleBookingCancelPost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	reason := r.FormValue("reason")
	_, err = h.svc.CancelWithReason(r.Context(), booking.ByID(id), reason, h.now())
	if err != nil && !errors.Is(err, booking.ErrAlreadyCancelled) {
		if errors.Is(err, booking.ErrNotFound) {
			h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
			return
		}
		var ve *booking.ValidationError
		if errors.As(err, &ve) {
			h.renderBookingDetail(w, r, id, http.StatusBadRequest, plainBookingError(nil, err))
			return
		}
		h.logf("admin: cancel booking %d: %v", id, err)
		h.renderBookingDetail(w, r, id, http.StatusInternalServerError, plainBookingError(nil, err))
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=cancelled", id), http.StatusSeeOther)
}

func (h *Handler) handleBookingReschedulePost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	startStr := r.FormValue("start")
	newStart, err := time.Parse(time.RFC3339, startStr)
	if err != nil {
		h.renderBookingDetail(w, r, id, http.StatusBadRequest, "Pick a valid new time.")
		return
	}
	_, err = h.svc.Reschedule(r.Context(), booking.ByID(id), newStart, h.now())
	if err != nil {
		switch {
		case errors.Is(err, booking.ErrNotFound):
			h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		case errors.Is(err, booking.ErrSlotTaken):
			h.renderBookingDetail(w, r, id, http.StatusConflict, "That time is no longer open. Pick another one below.")
		case errors.Is(err, store.ErrNoBooking):
			h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		default:
			h.logf("admin: reschedule booking %d: %v", id, err)
			h.renderBookingDetail(w, r, id, http.StatusBadRequest, plainBookingError(nil, err))
		}
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=rescheduled", id), http.StatusSeeOther)
}

func (h *Handler) handleBookingCrewPost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		return
	}
	crewSlug := strings.TrimSpace(r.PostFormValue("crew_slug"))
	_, err = h.svc.ReassignCrew(r.Context(), id, crewSlug, h.now())
	if err != nil {
		switch {
		case errors.Is(err, booking.ErrNotFound), errors.Is(err, store.ErrNoBooking):
			h.renderAuthError(w, http.StatusNotFound, "Appointment not found", "No appointment with that ID exists.")
		case errors.Is(err, booking.ErrSlotTaken):
			msg := "That crew is not available for this appointment."
			var re *booking.ReassignError
			if errors.As(err, &re) {
				msg = re.Reason
			}
			h.renderBookingDetail(w, r, id, http.StatusConflict, msg)
		default:
			h.logf("admin: reassign crew booking %d: %v", id, err)
			h.renderBookingDetail(w, r, id, http.StatusBadRequest, plainBookingError(nil, err))
		}
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=crew", id), http.StatusSeeOther)
}
