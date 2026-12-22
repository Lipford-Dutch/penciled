package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/ops"
)

// maxBody caps a request body.
const maxBody = 64 << 10

func rfc3339(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// decode reads a JSON body into v, refusing unknown fields so a typo in a
// field name is an error and not a silent default.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		writeProblem(w, problem(http.StatusUnsupportedMediaType, CodeBadRequest, "send the body as application/json"))
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeProblem(w, problem(http.StatusBadRequest, CodeBadRequest, "invalid JSON body: "+err.Error()))
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeProblem(w, problem(http.StatusBadRequest, CodeBadRequest, "invalid JSON body: more than one value"))
		return false
	}
	return true
}

// answer writes v as JSON with status, or err as a problem.
func (h *Handler) answer(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	writeJSON(w, status, v)
}

// ---- token

type tokenJSON struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Hint      string   `json:"hint"`
	Scopes    []string `json:"scopes"`
	CreatedAt string   `json:"created_at"`
}

func (h *Handler) getToken(w http.ResponseWriter, r *http.Request) {
	t, err := h.ops.GetToken(r.Context(), callerFrom(r))
	h.answer(w, http.StatusOK, tokenJSON{ID: t.ID, Name: t.Name, Hint: t.Hint, Scopes: t.Scopes, CreatedAt: rfc3339(t.CreatedAt)}, err)
}

// ---- event types

type eventTypeJSON struct {
	Slug                 string `json:"slug"`
	Name                 string `json:"name"`
	Description          string `json:"description,omitempty"`
	Kind                 string `json:"kind"`
	LengthMinutes        int    `json:"length_minutes"`
	StepMinutes          int    `json:"step_minutes,omitempty"`
	BufferBeforeMinutes  int    `json:"buffer_before_minutes"`
	BufferAfterMinutes   int    `json:"buffer_after_minutes"`
	MinimumNoticeMinutes int    `json:"minimum_notice_minutes"`
	HowFarAheadDays      int    `json:"how_far_ahead_days"`
	CancelCutoffMinutes  int    `json:"cancel_cutoff_minutes"`
	DailyCap             int    `json:"daily_cap"`
	TimeZone             string `json:"time_zone"`
	Enabled              bool   `json:"enabled"`
	NeedsAddress         bool   `json:"needs_address"`
	// The meeting methods offered, by key; a create names one in "meeting"
	// when there are several. Always present, maybe empty.
	Meetings []string `json:"meetings"`
	// The intake questions to answer in a create's "answers", and the
	// reminder email lead times; both always present, maybe empty.
	Questions       []questionJSON `json:"questions"`
	ReminderMinutes []int          `json:"reminder_minutes"`
	Crews           []string       `json:"crews,omitempty"`
}

type questionJSON struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Required bool     `json:"required"`
	Options  []string `json:"options,omitempty"`
}

type answerJSON struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func eventTypeOut(et *config.EventType) eventTypeJSON {
	step := 0
	if et.Kind == "exact" {
		step = int(et.Step / time.Minute)
	}
	return eventTypeJSON{
		Slug: et.Slug, Name: et.Name, Description: et.Description, Kind: et.Kind,
		LengthMinutes:        int(et.Length / time.Minute),
		StepMinutes:          step,
		BufferBeforeMinutes:  int(et.BufferBefore / time.Minute),
		BufferAfterMinutes:   int(et.BufferAfter / time.Minute),
		MinimumNoticeMinutes: int(et.MinimumNotice / time.Minute),
		HowFarAheadDays:      et.HowFarAhead,
		CancelCutoffMinutes:  int(et.CancelCutoff / time.Minute),
		DailyCap:             et.DailyCap,
		TimeZone:             et.TimeZone,
		Enabled:              et.Enabled,
		NeedsAddress:         et.NeedsAddress,
		Meetings:             meetingKeys(et),
		Questions:            questionsOut(et.Questions),
		ReminderMinutes:      remindersOut(et.Reminders),
		Crews:                et.Crews,
	}
}

func questionsOut(qs []config.Question) []questionJSON {
	out := make([]questionJSON, len(qs))
	for i, q := range qs {
		out[i] = questionJSON{ID: q.ID, Label: q.Label, Kind: q.Kind, Required: q.Required, Options: q.Options}
	}
	return out
}

func remindersOut(ds []time.Duration) []int {
	out := make([]int, len(ds))
	for i, d := range ds {
		out[i] = int(d / time.Minute)
	}
	return out
}

func answersOut(as []booking.Answer) []answerJSON {
	out := make([]answerJSON, len(as))
	for i, a := range as {
		out[i] = answerJSON{ID: a.QuestionID, Label: a.Label, Kind: a.Kind, Value: a.Value}
	}
	return out
}

func (h *Handler) listTypes(w http.ResponseWriter, r *http.Request) {
	types, err := h.ops.ListEventTypes(r.Context(), callerFrom(r))
	out := make([]eventTypeJSON, len(types))
	for i, et := range types {
		out[i] = eventTypeOut(et)
	}
	h.answer(w, http.StatusOK, map[string]any{"types": out}, err)
}

func (h *Handler) getType(w http.ResponseWriter, r *http.Request) {
	et, err := h.ops.GetEventType(r.Context(), callerFrom(r), r.PathValue("slug"))
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	writeJSON(w, http.StatusOK, eventTypeOut(et))
}

// ---- slots

type slotJSON struct {
	Start        string `json:"start"`
	End          string `json:"end"`
	Kind         string `json:"kind"`
	CapacityLeft int    `json:"capacity_left,omitempty"`
}

type slotsJSON struct {
	EventType string     `json:"event_type"`
	TimeZone  string     `json:"time_zone"`
	From      string     `json:"from"`
	To        string     `json:"to"`
	Postal    string     `json:"postal_code,omitempty"`
	Slots     []slotJSON `json:"slots"`
}

// listSlots answers the open slots of one type on the local days from..to
// (YYYY-MM-DD in the type's zone, both included; from defaults to today
// and to to a week after from). For a visit, postal_code checks the service
// area and makes travel come from the zone table.
func (h *Handler) listSlots(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.ops.ListSlots(r.Context(), callerFrom(r), ops.SlotsQuery{
		EventType: r.PathValue("slug"), From: q.Get("from"), To: q.Get("to"), PostalCode: q.Get("postal_code"),
	})
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	out := slotsJSON{
		EventType: res.EventType.Slug, TimeZone: res.EventType.TimeZone,
		From: res.From.Format("2006-01-02"), To: res.To.Format("2006-01-02"),
		Postal: res.PostalCode,
		Slots:  make([]slotJSON, len(res.Slots)),
	}
	for i, s := range res.Slots {
		out.Slots[i] = slotJSON{Start: rfc3339(s.Start), End: rfc3339(s.End), Kind: string(s.Kind), CapacityLeft: s.CapacityLeft}
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- bookings

// bookingJSON is a booking as the API shows it. It never carries the
// visitor's cancel or reschedule token: those belong to /b/<token> links.
type bookingJSON struct {
	ID           int64  `json:"id"`
	EventType    string `json:"event_type"`
	Kind         string `json:"kind"`
	Status       string `json:"status"`
	Start        string `json:"start"`
	End          string `json:"end"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	Phone        string `json:"phone,omitempty"`
	TimeZone     string `json:"time_zone"`
	Note         string `json:"note"`
	Street       string `json:"street,omitempty"`
	City         string `json:"city,omitempty"`
	PostalCode   string `json:"postal_code,omitempty"`
	Zone         string `json:"zone,omitempty"`
	CrewSlug     string `json:"crew_slug,omitempty"`
	OnTheWaySent string `json:"on_the_way_sent_at,omitempty"`
	CompletedAt  string `json:"completed_at,omitempty"`
	ChangedBy    string `json:"changed_by,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	// Answers to the type's intake questions; always present, maybe empty.
	Answers []answerJSON `json:"answers"`
	// How they meet; absent when the booking has no meeting method.
	Meeting *meetingJSON `json:"meeting,omitempty"`
	// The owner's private note: only for an admin-scope token, and only
	// when there is one.
	PrivateNote string `json:"private_note,omitempty"`
}

func bookingOut(b ops.Booking) bookingJSON {
	out := bookingJSON{
		ID: b.ID, EventType: b.EventType, Kind: b.Kind, Status: b.Status,
		Start: rfc3339(b.Start), End: rfc3339(b.End),
		Name: b.Name, Email: b.Email, Phone: b.Phone, TimeZone: b.TimeZone, Note: b.Note,
		Street: b.Street, City: b.City, PostalCode: b.PostalCode, Zone: b.Zone,
		CrewSlug:  b.CrewSlug,
		ChangedBy: b.ChangedBy, CreatedAt: rfc3339(b.CreatedAt), UpdatedAt: rfc3339(b.UpdatedAt),
		Answers:     answersOut(b.Answers),
		Meeting:     meetingOut(b),
		PrivateNote: b.PrivateNote,
	}
	if !b.OnTheWaySent.IsZero() {
		out.OnTheWaySent = rfc3339(b.OnTheWaySent)
	}
	if !b.CompletedAt.IsZero() {
		out.CompletedAt = rfc3339(b.CompletedAt)
	}
	return out
}

// listBookings answers upcoming confirmed bookings, or with status=all
// every booking, past and cancelled included.
func (h *Handler) listBookings(w http.ResponseWriter, r *http.Request) {
	list, err := h.ops.ListBookings(r.Context(), callerFrom(r), r.URL.Query().Get("status"))
	out := make([]bookingJSON, len(list))
	for i, b := range list {
		out[i] = bookingOut(b)
	}
	h.answer(w, http.StatusOK, map[string]any{"bookings": out}, err)
}

// pathID reads the {id} path value, answering 404 when it is not a
// positive integer.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeProblem(w, problem(http.StatusNotFound, CodeNotFound, "no such booking"))
		return 0, false
	}
	return id, true
}

// oneBooking answers a single booking, or err as a problem.
func (h *Handler) oneBooking(w http.ResponseWriter, status int, b ops.Booking, err error) {
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	writeJSON(w, status, bookingOut(b))
}

func (h *Handler) getBooking(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		b, err := h.ops.GetBooking(r.Context(), callerFrom(r), id)
		h.oneBooking(w, http.StatusOK, b, err)
	}
}

type createBookingJSON struct {
	EventType  string `json:"event_type"`
	Start      string `json:"start"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	TimeZone   string `json:"time_zone"`
	Note       string `json:"note"`
	Phone      string `json:"phone"`
	Street     string `json:"street"`
	City       string `json:"city"`
	PostalCode string `json:"postal_code"`
	CrewSlug   string `json:"crew_slug"`
	Meeting    string `json:"meeting"`

	Answers map[string]string `json:"answers"`
}

func (h *Handler) createBooking(w http.ResponseWriter, r *http.Request) {
	var in createBookingJSON
	if !decode(w, r, &in) {
		return
	}
	b, err := h.ops.CreateBooking(r.Context(), callerFrom(r), ops.NewBooking{
		EventType: in.EventType, Start: in.Start, Name: in.Name, Email: in.Email,
		TimeZone: in.TimeZone, Note: in.Note, Phone: in.Phone,
		Street: in.Street, City: in.City, PostalCode: in.PostalCode,
		CrewSlug:       in.CrewSlug,
		Meeting:        in.Meeting,
		Answers:        in.Answers,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	// Over HTTP the key is the Idempotency-Key header: name it so.
	var ve *booking.ValidationError
	if errors.As(err, &ve) && ve.Field == ops.FieldIdempotencyKey {
		err = &booking.ValidationError{Field: "Idempotency-Key", Msg: ve.Msg}
	}
	if err == nil {
		w.Header().Set("Location", fmt.Sprintf("/api/v1/bookings/%d", b.ID))
	}
	h.oneBooking(w, http.StatusCreated, b, err)
}

// cancelBooking cancels a booking as the owner. Cancelling a cancelled
// booking answers it again, so a retry is safe.
func (h *Handler) cancelBooking(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		b, err := h.ops.CancelBooking(r.Context(), callerFrom(r), id)
		h.oneBooking(w, http.StatusOK, b, err)
	}
}

func (h *Handler) rescheduleBooking(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Start   string  `json:"start"`
		Meeting *string `json:"meeting"`
		Phone   string  `json:"phone"`
	}
	if !decode(w, r, &in) {
		return
	}
	var choice *booking.MeetingChoice
	if in.Meeting != nil {
		choice = &booking.MeetingChoice{Method: *in.Meeting, Phone: in.Phone}
	}
	b, err := h.ops.RescheduleBookingMeeting(r.Context(), callerFrom(r), id, in.Start, choice)
	h.oneBooking(w, http.StatusOK, b, err)
}

// ---- day sheet

type dayJSON struct {
	Date     string       `json:"date"`
	TimeZone string       `json:"time_zone"`
	Jobs     []dayJobJSON `json:"jobs"`
}

type dayJobJSON struct {
	bookingJSON
	EventName     string `json:"event_name"`
	LengthMinutes int    `json:"length_minutes"`
	TravelMinutes int    `json:"travel_minutes"`
	TravelSource  string `json:"travel_source"`
}

// getDay answers the day sheet for date (YYYY-MM-DD in the business's zone;
// default today).
func (h *Handler) getDay(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sheet, err := h.ops.GetDaySheetForCrew(r.Context(), callerFrom(r), q.Get("date"), q.Get("crew"))
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	out := dayJSON{Date: sheet.Date.Format("2006-01-02"), TimeZone: sheet.Location.String(), Jobs: []dayJobJSON{}}
	for _, j := range sheet.Jobs {
		out.Jobs = append(out.Jobs, dayJobJSON{
			bookingJSON:   bookingOut(j.Booking),
			EventName:     j.EventName,
			LengthMinutes: int(j.Length / time.Minute),
			TravelMinutes: int(j.Travel / time.Minute),
			TravelSource:  j.TravelSource,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
