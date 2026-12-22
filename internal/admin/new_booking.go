package admin

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type newBookingData struct {
	shellData
	Types                   []*config.EventType
	Selected                *config.EventType
	MultiCrew               bool
	Crews                   []config.Crew
	CrewSlug                string
	Date, Zone, Postal, Key string
	Slots                   []reschedOption
	Form                    url.Values
	Searched                bool
	Questions               []newBookingQuestion
	Meetings                []meetingChangeOption // the service's methods, when it offers several
	AskMeetPhone            bool                  // "We call you" is offered: ask for the phone
	Carry                   []carryField          // customer details kept through "Find times"

	// "Book anyway": the owner's own time, without the public rules.
	Anyway             bool
	IsWindow           bool
	StartTime, EndTime string // "15:04" on Date, in Zone
	Conflicts          []conflictRow
	Confirm            string // the times the listed conflicts are for
}

// newBookingQuestion is one intake question on the owner's booking form.
type newBookingQuestion struct {
	config.Question
	Name    string // form field: q_<id>
	Value   string
	Checked bool
}

func newBookingQuestions(et *config.EventType, form url.Values) []newBookingQuestion {
	out := make([]newBookingQuestion, len(et.Questions))
	for i, q := range et.Questions {
		name := "q_" + q.ID
		out[i] = newBookingQuestion{Question: q, Name: name, Value: form.Get(name), Checked: form.Get(name) != ""}
	}
	return out
}

// formAnswers reads the answers to et's questions; an unticked box is "no".
func formAnswers(et *config.EventType, form url.Values) map[string]string {
	if len(et.Questions) == 0 {
		return nil
	}
	out := make(map[string]string, len(et.Questions))
	for _, q := range et.Questions {
		v := strings.TrimSpace(form.Get("q_" + q.ID))
		if q.Kind == config.QuestionCheckbox {
			v = booking.AnswerNo
			if form.Get("q_"+q.ID) != "" {
				v = booking.AnswerYes
			}
		}
		out[q.ID] = v
	}
	return out
}

func (h *Handler) handleNewBooking(w http.ResponseWriter, r *http.Request) {
	cfg, types, err := config.Load(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load settings", err.Error())
		return
	}
	biz := cfg.Business
	now := h.now()
	d := newBookingData{
		shellData: h.newShell(r, "New appointment", "appointments"), Zone: tz.Label(biz.TimeZone),
		MultiCrew: cfg.MultiCrew(),
		CrewSlug:  strings.TrimSpace(r.FormValue("crew_slug")),
		Date:      r.FormValue("date"), Postal: strings.TrimSpace(r.FormValue("postal_code")), Form: r.PostForm,
		Anyway:    r.FormValue("anyway") != "",
		StartTime: strings.TrimSpace(r.FormValue("start_time")), EndTime: strings.TrimSpace(r.FormValue("end_time")),
	}
	if d.Date == "" {
		d.Date = now.In(biz.Location).Format(time.DateOnly)
	}
	if r.Method == http.MethodGet {
		d.Form = r.URL.Query() // "Book again" fills in the customer
	}
	d.Carry = carryFields(d.Form)
	for _, et := range types {
		if et.Enabled && !et.Archived {
			d.Types = append(d.Types, et)
			if et.Slug == r.FormValue("type") {
				d.Selected = et
			}
		}
	}
	if d.Selected != nil {
		d.IsWindow = d.Selected.Kind == "window"
		d.Meetings, d.AskMeetPhone = newBookingMeetings(cfg, d.Selected, r.FormValue("meeting"))
	}
	if d.Selected != nil && cfg.MultiCrew() {
		d.Crews = cfg.EligibleCrews(d.Selected)
	}
	render := func(status int, msg string) { d.Error = msg; h.render(w, status, "new_booking.html", d) }
	if d.Selected == nil {
		if r.FormValue("type") != "" || r.Method == http.MethodPost {
			render(http.StatusBadRequest, "Choose a service that is turned on.")
			return
		}
		render(http.StatusOK, "")
		return
	}
	day, err := time.ParseInLocation(time.DateOnly, d.Date, biz.Location)
	if err != nil {
		render(http.StatusBadRequest, "Choose a valid date.")
		return
	}
	d.Questions = newBookingQuestions(d.Selected, r.PostForm)
	if d.Selected.NeedsAddress && d.Postal == "" {
		render(http.StatusBadRequest, "Enter the customer's postal code to find visit times.")
		return
	}
	if d.Anyway {
		h.newBookingAnyway(w, r, &d, biz, now)
		return
	}
	status := http.StatusOK
	if r.Method == http.MethodPost && r.PostForm.Get("action") != "search" {
		f := r.PostForm.Get
		start, err := time.Parse(time.RFC3339, f("start"))
		if err != nil || start.In(biz.Location).Format(time.DateOnly) != d.Date || len(f("key")) != 32 {
			render(http.StatusBadRequest, "Reload and choose a time on the selected date.")
			return
		}
		b, err := h.svc.Book(r.Context(), booking.Request{
			Admin: true, Type: d.Selected.Slug, Start: start, TimeZone: biz.TimeZone,
			Name: f("name"), Email: f("email"), Note: f("note"), Phone: f("phone"), Meeting: f("meeting"),
			Street: f("street"), City: f("city"), PostalCode: d.Postal,
			CrewSlug:       d.CrewSlug,
			Answers:        formAnswers(d.Selected, r.PostForm),
			IdempotencyKey: "admin:" + f("key"),
		}, now)
		if err == nil {
			http.Redirect(w, r, fmt.Sprintf("/admin/bookings/%d?flash=created", b.ID), http.StatusSeeOther)
			return
		}
		status, d.Error = http.StatusBadRequest, bookErrorText(d.Selected, err)
		if errors.Is(err, booking.ErrSlotTaken) {
			status = http.StatusConflict
		}
	}
	d.Key, err = randomToken(24)
	if err != nil {
		render(http.StatusInternalServerError, "Could not prepare the appointment form.")
		return
	}
	open, err := h.svc.OpenForCrew(r.Context(), d.Selected.Slug, d.Postal, d.CrewSlug, day, day.AddDate(0, 0, 1), now)
	if err != nil {
		h.logf("admin: open slots %s: %v", d.Selected.Slug, err)
		render(http.StatusBadRequest, plainBookingError(d.Selected, err))
		return
	}
	d.Searched = true
	for _, sl := range open {
		start, end := sl.Start.In(biz.Location), sl.End.In(biz.Location)
		label := config.FormatClock(start, biz.TimeFormat) + " " + start.Format("MST") + " – " + config.FormatClock(end, biz.TimeFormat) + " " + end.Format("MST")
		d.Slots = append(d.Slots, reschedOption{Value: sl.Start.Format(time.RFC3339), Label: label})
	}
	render(status, d.Error)
}

// bookErrorText is what the owner is told when Book refuses.
func bookErrorText(et *config.EventType, err error) string {
	return plainBookingError(et, err)
}

// questionLabel is the label of question id on et, or the id.
func questionLabel(et *config.EventType, id string) string {
	for _, q := range et.Questions {
		if q.ID == id {
			return q.Label
		}
	}
	return id
}
