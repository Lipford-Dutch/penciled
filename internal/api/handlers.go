package api

import (
	"crypto/sha256"
	"encoding/hex"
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
)

// maxBody caps a request body.
const maxBody = 64 << 10

// maxSlotDays caps the date range of one slots request.
const maxSlotDays = 62

// maxIdempotencyKey caps the Idempotency-Key header.
const maxIdempotencyKey = 255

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

func badField(w http.ResponseWriter, field, detail string) {
	p := problem(http.StatusUnprocessableEntity, CodeInvalidField, field+": "+detail)
	p.Field = field
	writeProblem(w, p)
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
	t := tokenFrom(r)
	writeJSON(w, http.StatusOK, tokenJSON{ID: t.ID, Name: t.Name, Hint: t.Hint, Scopes: t.Scopes, CreatedAt: rfc3339(t.CreatedAt)})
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
	DailyCap             int    `json:"daily_cap"`
	TimeZone             string `json:"time_zone"`
	Enabled              bool   `json:"enabled"`
	NeedsAddress         bool   `json:"needs_address"`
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
		DailyCap:             et.DailyCap,
		TimeZone:             et.TimeZone,
		Enabled:              et.Enabled,
		NeedsAddress:         et.NeedsAddress,
	}
}

func (h *Handler) listTypes(w http.ResponseWriter, r *http.Request) {
	_, types, err := config.Load(h.svc.DataDir)
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	out := make([]eventTypeJSON, len(types))
	for i, et := range types {
		out[i] = eventTypeOut(et)
	}
	writeJSON(w, http.StatusOK, map[string]any{"types": out})
}

// loadType loads one event type, answering 404 when there is none.
func (h *Handler) loadType(w http.ResponseWriter, slug string) (*config.EventType, bool) {
	_, et, err := config.LoadType(h.svc.DataDir, slug)
	if errors.Is(err, config.ErrNotFound) {
		writeProblem(w, problem(http.StatusNotFound, CodeNotFound, fmt.Sprintf("no event type %q", slug)))
		return nil, false
	}
	if err != nil {
		writeProblem(w, h.fromError(err))
		return nil, false
	}
	return et, true
}

func (h *Handler) getType(w http.ResponseWriter, r *http.Request) {
	if et, ok := h.loadType(w, r.PathValue("slug")); ok {
		writeJSON(w, http.StatusOK, eventTypeOut(et))
	}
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
	et, ok := h.loadType(w, r.PathValue("slug"))
	if !ok {
		return
	}
	q := r.URL.Query()
	now := h.now()
	nl := now.In(et.Location)
	from := time.Date(nl.Year(), nl.Month(), nl.Day(), 0, 0, 0, 0, time.UTC)
	if s := q.Get("from"); s != "" {
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			badField(w, "from", "want a date as YYYY-MM-DD")
			return
		}
		from = d
	}
	to := from.AddDate(0, 0, 7)
	if s := q.Get("to"); s != "" {
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			badField(w, "to", "want a date as YYYY-MM-DD")
			return
		}
		to = d
	}
	if to.Before(from) {
		badField(w, "to", "is before from")
		return
	}
	if to.Sub(from) > maxSlotDays*24*time.Hour {
		badField(w, "to", fmt.Sprintf("the range is longer than %d days", maxSlotDays))
		return
	}
	postal := strings.TrimSpace(q.Get("postal_code"))
	fromUTC := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, et.Location).UTC()
	toUTC := time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, et.Location).UTC()
	open, err := h.svc.OpenFor(r.Context(), et.Slug, postal, fromUTC, toUTC, now)
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	out := slotsJSON{
		EventType: et.Slug, TimeZone: et.TimeZone,
		From: from.Format("2006-01-02"), To: to.Format("2006-01-02"),
		Slots: make([]slotJSON, len(open)),
	}
	if et.NeedsAddress {
		out.Postal = postal
	}
	for i, s := range open {
		out.Slots[i] = slotJSON{Start: rfc3339(s.Start), End: rfc3339(s.End), Kind: string(s.Kind), CapacityLeft: s.CapacityLeft}
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- bookings

// bookingJSON is a booking as the API shows it. It never carries the
// visitor's cancel or reschedule token: those belong to /b/<token> links.
type bookingJSON struct {
	ID         int64  `json:"id"`
	EventType  string `json:"event_type"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	Start      string `json:"start"`
	End        string `json:"end"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Phone      string `json:"phone,omitempty"`
	TimeZone   string `json:"time_zone"`
	Note       string `json:"note"`
	Street     string `json:"street,omitempty"`
	City       string `json:"city,omitempty"`
	PostalCode string `json:"postal_code,omitempty"`
	Zone       string `json:"zone,omitempty"`
	ChangedBy  string `json:"changed_by,omitempty"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

func bookingOut(b booking.Booking) bookingJSON {
	return bookingJSON{
		ID: b.ID, EventType: b.EventType, Kind: b.Kind, Status: b.Status,
		Start: rfc3339(b.Start), End: rfc3339(b.End),
		Name: b.Name, Email: b.Email, Phone: b.Phone, TimeZone: b.TimeZone, Note: b.Note,
		Street: b.Street, City: b.City, PostalCode: b.PostalCode, Zone: b.Zone,
		ChangedBy: b.ChangedBy, CreatedAt: rfc3339(b.CreatedAt), UpdatedAt: rfc3339(b.UpdatedAt),
	}
}

// listBookings answers upcoming confirmed bookings, or with status=all
// every booking, past and cancelled included.
func (h *Handler) listBookings(w http.ResponseWriter, r *http.Request) {
	f := booking.Filter{EndAfter: h.now()}
	switch r.URL.Query().Get("status") {
	case "", "upcoming":
	case "all":
		f = booking.Filter{IncludeCancelled: true}
	default:
		badField(w, "status", "want upcoming or all")
		return
	}
	list, err := h.svc.List(r.Context(), f)
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	out := make([]bookingJSON, len(list))
	for i, b := range list {
		out[i] = bookingOut(b)
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookings": out})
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

func (h *Handler) getBooking(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	b, err := h.svc.Get(r.Context(), booking.ByID(id))
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	writeJSON(w, http.StatusOK, bookingOut(b))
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
}

// idempotencyKey scopes a client's Idempotency-Key to the token that sent
// it and hashes it, so it can never match another token's key or a key
// from a public booking form.
func idempotencyKey(tokenHash, key string) string {
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(tokenHash + "\x00" + key))
	return "api:" + hex.EncodeToString(sum[:])
}

func (h *Handler) createBooking(w http.ResponseWriter, r *http.Request) {
	var in createBookingJSON
	if !decode(w, r, &in) {
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) > maxIdempotencyKey {
		badField(w, "Idempotency-Key", fmt.Sprintf("is longer than %d characters", maxIdempotencyKey))
		return
	}
	if strings.TrimSpace(in.EventType) == "" {
		badField(w, "event_type", "is required")
		return
	}
	start, err := time.Parse(time.RFC3339, in.Start)
	if err != nil {
		badField(w, "start", "want an RFC 3339 time, like 2027-03-12T14:00:00Z")
		return
	}
	b, err := h.svc.Book(r.Context(), booking.Request{
		Type: in.EventType, Start: start, Name: in.Name, Email: in.Email,
		TimeZone: in.TimeZone, Note: in.Note, Phone: in.Phone,
		Street: in.Street, City: in.City, PostalCode: in.PostalCode,
		IdempotencyKey: idempotencyKey(tokenFrom(r).Hash, key),
	}, h.now())
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	w.Header().Set("Location", fmt.Sprintf("/api/v1/bookings/%d", b.ID))
	writeJSON(w, http.StatusCreated, bookingOut(b))
}

// cancelBooking cancels a booking as the owner. Cancelling a cancelled
// booking answers it again, so a retry is safe.
func (h *Handler) cancelBooking(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	b, err := h.svc.Cancel(r.Context(), booking.ByID(id), h.now())
	if err != nil && !errors.Is(err, booking.ErrAlreadyCancelled) {
		writeProblem(w, h.fromError(err))
		return
	}
	writeJSON(w, http.StatusOK, bookingOut(b))
}

func (h *Handler) rescheduleBooking(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Start string `json:"start"`
	}
	if !decode(w, r, &in) {
		return
	}
	start, err := time.Parse(time.RFC3339, in.Start)
	if err != nil {
		badField(w, "start", "want an RFC 3339 time, like 2027-03-12T14:00:00Z")
		return
	}
	b, err := h.svc.Reschedule(r.Context(), booking.ByID(id), start, h.now())
	if err != nil {
		writeProblem(w, h.fromError(err))
		return
	}
	writeJSON(w, http.StatusOK, bookingOut(b))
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
	date := r.URL.Query().Get("date")
	if _, err := time.Parse("2006-01-02", date); date != "" && err != nil {
		badField(w, "date", "want a date as YYYY-MM-DD")
		return
	}
	sheet, err := h.svc.Day(r.Context(), date, h.now())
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
