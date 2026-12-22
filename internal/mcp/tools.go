package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/ops"
)

type toolDef struct {
	op   ops.Op
	tool Tool
	run  func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error)
}

func rfc3339(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func decodeArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return &badArgsError{msg: "invalid arguments: " + err.Error()}
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return &badArgsError{msg: "invalid arguments: trailing data"}
	}
	return nil
}

type badArgsError struct{ msg string }

func (e *badArgsError) Error() string { return e.msg }

// ---- Wire models matching /api/v1 (zero visitor secrets)

type tokenJSON struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Hint      string   `json:"hint"`
	Scopes    []string `json:"scopes"`
	CreatedAt string   `json:"created_at"`
}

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
	// The meeting methods offered, by key; create_booking names one in
	// "meeting" when there are several. Always present, maybe empty.
	Meetings []string `json:"meetings"`
	// The intake questions create_booking's answers must cover, and the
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
	out := eventTypeJSON{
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
		Questions:            make([]questionJSON, len(et.Questions)),
		ReminderMinutes:      make([]int, len(et.Reminders)),
		Crews:                et.Crews,
	}
	for i, q := range et.Questions {
		out.Questions[i] = questionJSON{ID: q.ID, Label: q.Label, Kind: q.Kind, Required: q.Required, Options: q.Options}
	}
	for i, d := range et.Reminders {
		out.ReminderMinutes[i] = int(d / time.Minute)
	}
	return out
}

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
	answers := make([]answerJSON, len(b.Answers))
	for i, a := range b.Answers {
		answers[i] = answerJSON{ID: a.QuestionID, Label: a.Label, Kind: a.Kind, Value: a.Value}
	}
	out := bookingJSON{
		Answers: answers,
		ID:      b.ID, EventType: b.EventType, Kind: b.Kind, Status: b.Status,
		Start: rfc3339(b.Start), End: rfc3339(b.End),
		Name: b.Name, Email: b.Email, Phone: b.Phone, TimeZone: b.TimeZone, Note: b.Note,
		Street: b.Street, City: b.City, PostalCode: b.PostalCode, Zone: b.Zone,
		CrewSlug:  b.CrewSlug,
		ChangedBy: b.ChangedBy, CreatedAt: rfc3339(b.CreatedAt), UpdatedAt: rfc3339(b.UpdatedAt),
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

func dayOut(sheet ops.DaySheet) dayJSON {
	out := dayJSON{
		Date:     sheet.Date.Format("2006-01-02"),
		TimeZone: sheet.Location.String(),
		Jobs:     []dayJobJSON{},
	}
	for _, j := range sheet.Jobs {
		out.Jobs = append(out.Jobs, dayJobJSON{
			bookingJSON:   bookingOut(j.Booking),
			EventName:     j.EventName,
			LengthMinutes: int(j.Length / time.Minute),
			TravelMinutes: int(j.Travel / time.Minute),
			TravelSource:  j.TravelSource,
		})
	}
	return out
}

func (s *Server) toolDefs() []toolDef {
	readOnly := ToolAnnotations{
		ReadOnlyHint:    boolPtr(true),
		DestructiveHint: boolPtr(false),
		IdempotentHint:  boolPtr(true),
		OpenWorldHint:   boolPtr(false),
	}
	return []toolDef{
		{
			op: ops.OpGetToken,
			tool: Tool{
				Name:        "get_token",
				Title:       "Get Token Info",
				Description: "Return the calling token's name, hint, scopes, and creation time (never the raw secret).",
				InputSchema: map[string]any{
					"type":                 "object",
					"properties":           map[string]any{},
					"additionalProperties": false,
				},
				Annotations: readOnly,
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct{}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				t, err := s.ops.GetToken(ctx, c)
				if err != nil {
					return nil, err
				}
				created := ""
				if !t.CreatedAt.IsZero() {
					created = rfc3339(t.CreatedAt)
				}
				return tokenJSON{ID: t.ID, Name: t.Name, Hint: t.Hint, Scopes: t.Scopes, CreatedAt: created}, nil
			},
		},
		{
			op: ops.OpListEventTypes,
			tool: Tool{
				Name:        "list_event_types",
				Title:       "List Event Types",
				Description: "List all configured event types (enabled and paused). Requires the read scope.",
				InputSchema: map[string]any{
					"type":                 "object",
					"properties":           map[string]any{},
					"additionalProperties": false,
				},
				Annotations: readOnly,
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct{}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				types, err := s.ops.ListEventTypes(ctx, c)
				if err != nil {
					return nil, err
				}
				out := make([]eventTypeJSON, len(types))
				for i, et := range types {
					out[i] = eventTypeOut(et)
				}
				return map[string]any{"types": out}, nil
			},
		},
		{
			op: ops.OpGetEventType,
			tool: Tool{
				Name:        "get_event_type",
				Title:       "Get Event Type",
				Description: "Get one event type by its slug. Requires the read scope.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"slug": map[string]any{"type": "string", "description": "Event type slug (e.g. intro-call)."},
					},
					"required":             []string{"slug"},
					"additionalProperties": false,
				},
				Annotations: readOnly,
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct {
					Slug string `json:"slug"`
				}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				et, err := s.ops.GetEventType(ctx, c, in.Slug)
				if err != nil {
					return nil, err
				}
				return eventTypeOut(et), nil
			},
		},
		{
			op: ops.OpListSlots,
			tool: Tool{
				Name:        "list_slots",
				Title:       "List Open Slots",
				Description: "List open slots for an event type over a local date range (YYYY-MM-DD, up to 62 days). For visit types (needs_address: true), pass postal_code to check the service area and apply zone travel time. Requires the read scope.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"event_type":  map[string]any{"type": "string", "description": "Event type slug."},
						"from":        map[string]any{"type": "string", "description": "Start date YYYY-MM-DD in the event type's time zone (default today)."},
						"to":          map[string]any{"type": "string", "description": "End date YYYY-MM-DD inclusive (default 7 days after from)."},
						"postal_code": map[string]any{"type": "string", "description": "Visitor's postal code for service-area and travel-zone checks on visit types."},
					},
					"required":             []string{"event_type"},
					"additionalProperties": false,
				},
				Annotations: readOnly,
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct {
					EventType  string `json:"event_type"`
					From       string `json:"from"`
					To         string `json:"to"`
					PostalCode string `json:"postal_code"`
				}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				res, err := s.ops.ListSlots(ctx, c, ops.SlotsQuery{
					EventType:  in.EventType,
					From:       in.From,
					To:         in.To,
					PostalCode: in.PostalCode,
				})
				if err != nil {
					return nil, err
				}
				out := slotsJSON{
					EventType: res.EventType.Slug,
					TimeZone:  res.EventType.TimeZone,
					From:      res.From.Format("2006-01-02"),
					To:        res.To.Format("2006-01-02"),
					Postal:    res.PostalCode,
					Slots:     make([]slotJSON, len(res.Slots)),
				}
				for i, sl := range res.Slots {
					out.Slots[i] = slotJSON{
						Start:        rfc3339(sl.Start),
						End:          rfc3339(sl.End),
						Kind:         string(sl.Kind),
						CapacityLeft: sl.CapacityLeft,
					}
				}
				return out, nil
			},
		},
		{
			op: ops.OpListBookings,
			tool: Tool{
				Name:        "list_bookings",
				Title:       "List Bookings",
				Description: "List upcoming confirmed bookings (status 'upcoming', default) or all bookings including past and cancelled (status 'all'). Never returns visitor cancel/reschedule tokens. Requires the read scope.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"status": map[string]any{"type": "string", "enum": []string{"upcoming", "all"}, "description": "Filter: upcoming (default) or all."},
					},
					"additionalProperties": false,
				},
				Annotations: readOnly,
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct {
					Status string `json:"status"`
				}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				list, err := s.ops.ListBookings(ctx, c, in.Status)
				if err != nil {
					return nil, err
				}
				out := make([]bookingJSON, len(list))
				for i, b := range list {
					out[i] = bookingOut(b)
				}
				return map[string]any{"bookings": out}, nil
			},
		},
		{
			op: ops.OpGetBooking,
			tool: Tool{
				Name:        "get_booking",
				Title:       "Get Booking",
				Description: "Get one booking by ID (without visitor cancel/reschedule secrets). Requires the read scope.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id": map[string]any{"type": "integer", "description": "Positive booking ID."},
					},
					"required":             []string{"id"},
					"additionalProperties": false,
				},
				Annotations: readOnly,
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct {
					ID int64 `json:"id"`
				}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				b, err := s.ops.GetBooking(ctx, c, in.ID)
				if err != nil {
					return nil, err
				}
				return bookingOut(b), nil
			},
		},
		{
			op: ops.OpCreateBooking,
			tool: Tool{
				Name:        "create_booking",
				Title:       "Create Booking",
				Description: "Book an open slot as the owner. start must match an offered RFC 3339 slot start from list_slots. Visit types also require phone, street, city, and postal_code. If get_event_type lists several meetings, pass meeting (one of them); we_call also needs phone. If get_event_type lists questions, pass answers keyed by question id (required ones must be answered; a choice must be one of its options; a checkbox is yes or no). Pass idempotency_key so retries return the original booking. Requires the book scope.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"event_type":  map[string]any{"type": "string", "description": "Event type slug."},
						"start":       map[string]any{"type": "string", "description": "RFC 3339 slot start time."},
						"name":        map[string]any{"type": "string", "description": "Visitor full name."},
						"email":       map[string]any{"type": "string", "description": "Visitor email address."},
						"time_zone":   map[string]any{"type": "string", "description": "Optional visitor IANA time zone."},
						"note":        map[string]any{"type": "string", "description": "Optional booking note."},
						"phone":       map[string]any{"type": "string", "description": "Visitor phone (required for visit types)."},
						"street":      map[string]any{"type": "string", "description": "Street address (required for visit types)."},
						"city":        map[string]any{"type": "string", "description": "City (required for visit types)."},
						"postal_code": map[string]any{"type": "string", "description": "Postal code (required for visit types)."},
						"crew_slug":   map[string]any{"type": "string", "description": "Optional crew slug to assign in multi-crew setups."},
						"meeting":     map[string]any{"type": "string", "enum": config.Methods(), "description": "Meeting method, one of the event type's meetings (required when it lists several)."},
						"answers": map[string]any{
							"type":                 "object",
							"description":          "Answers to the event type's intake questions, keyed by question id. Text up to 500 characters; choice: one of the options; checkbox: yes or no.",
							"additionalProperties": map[string]any{"type": "string"},
							"maxProperties":        config.MaxQuestions,
						},
						"idempotency_key": map[string]any{"type": "string", "description": "Optional unique retry key (up to 255 chars), scoped per token."},
					},
					"required":             []string{"event_type", "start", "name", "email"},
					"additionalProperties": false,
				},
				Annotations: ToolAnnotations{
					ReadOnlyHint:    boolPtr(false),
					DestructiveHint: boolPtr(false),
					IdempotentHint:  boolPtr(false),
					OpenWorldHint:   boolPtr(false),
				},
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct {
					EventType      string            `json:"event_type"`
					Start          string            `json:"start"`
					Name           string            `json:"name"`
					Email          string            `json:"email"`
					TimeZone       string            `json:"time_zone"`
					Note           string            `json:"note"`
					Phone          string            `json:"phone"`
					Street         string            `json:"street"`
					City           string            `json:"city"`
					PostalCode     string            `json:"postal_code"`
					CrewSlug       string            `json:"crew_slug"`
					Meeting        string            `json:"meeting"`
					Answers        map[string]string `json:"answers"`
					IdempotencyKey string            `json:"idempotency_key"`
				}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				b, err := s.ops.CreateBooking(ctx, c, ops.NewBooking{
					EventType:      in.EventType,
					Start:          in.Start,
					Name:           in.Name,
					Email:          in.Email,
					TimeZone:       in.TimeZone,
					Note:           in.Note,
					Phone:          in.Phone,
					Street:         in.Street,
					City:           in.City,
					PostalCode:     in.PostalCode,
					CrewSlug:       in.CrewSlug,
					Meeting:        in.Meeting,
					Answers:        in.Answers,
					IdempotencyKey: in.IdempotencyKey,
				})
				if err != nil {
					return nil, err
				}
				return bookingOut(b), nil
			},
		},
		{
			op: ops.OpRescheduleBooking,
			tool: Tool{
				Name:        "reschedule_booking",
				Title:       "Reschedule Booking",
				Description: "Move a booking to another open RFC 3339 slot start as the owner, optionally changing its meeting method. Requires the book scope.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":      map[string]any{"type": "integer", "description": "Positive booking ID."},
						"start":   map[string]any{"type": "string", "description": "New RFC 3339 slot start time."},
						"meeting": map[string]any{"type": "string", "enum": config.Methods(), "description": "Optional new meeting method, one of the event type's meetings."},
						"phone":   map[string]any{"type": "string", "description": "Customer phone, for meeting we_call."},
					},
					"required":             []string{"id", "start"},
					"additionalProperties": false,
				},
				Annotations: ToolAnnotations{
					ReadOnlyHint:    boolPtr(false),
					DestructiveHint: boolPtr(false),
					IdempotentHint:  boolPtr(true),
					OpenWorldHint:   boolPtr(false),
				},
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct {
					ID      int64   `json:"id"`
					Start   string  `json:"start"`
					Meeting *string `json:"meeting"`
					Phone   string  `json:"phone"`
				}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				var choice *booking.MeetingChoice
				if in.Meeting != nil {
					choice = &booking.MeetingChoice{Method: *in.Meeting, Phone: in.Phone}
				}
				b, err := s.ops.RescheduleBookingMeeting(ctx, c, in.ID, in.Start, choice)
				if err != nil {
					return nil, err
				}
				return bookingOut(b), nil
			},
		},
		{
			op: ops.OpCancelBooking,
			tool: Tool{
				Name:        "cancel_booking",
				Title:       "Cancel Booking",
				Description: "Cancel a booking as the owner. Cancelling an already-cancelled booking returns it again safely. Requires the book scope.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id": map[string]any{"type": "integer", "description": "Positive booking ID."},
					},
					"required":             []string{"id"},
					"additionalProperties": false,
				},
				Annotations: ToolAnnotations{
					ReadOnlyHint:    boolPtr(false),
					DestructiveHint: boolPtr(true),
					IdempotentHint:  boolPtr(true),
					OpenWorldHint:   boolPtr(false),
				},
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct {
					ID int64 `json:"id"`
				}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				b, err := s.ops.CancelBooking(ctx, c, in.ID)
				if err != nil {
					return nil, err
				}
				return bookingOut(b), nil
			},
		},
		{
			op: ops.OpGetDaySheet,
			tool: Tool{
				Name:        "get_day_sheet",
				Title:       "Get Day Sheet",
				Description: "Return one day's confirmed jobs in order with windows, addresses, and travel times in the business time zone. Requires the read scope.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"date": map[string]any{"type": "string", "description": "Local date YYYY-MM-DD in the business time zone (default today)."},
						"crew": map[string]any{"type": "string", "description": "Optional crew slug to filter the day sheet in multi-crew setups."},
					},
					"additionalProperties": false,
				},
				Annotations: readOnly,
			},
			run: func(ctx context.Context, c ops.Caller, args json.RawMessage) (any, error) {
				var in struct {
					Date string `json:"date"`
					Crew string `json:"crew"`
				}
				if err := decodeArgs(args, &in); err != nil {
					return nil, err
				}
				sheet, err := s.ops.GetDaySheetForCrew(ctx, c, in.Date, in.Crew)
				if err != nil {
					return nil, err
				}
				return dayOut(sheet), nil
			},
		},
	}
}

func (s *Server) callTool(ctx context.Context, caller ops.Caller, name string, args json.RawMessage) (any, *rpcError) {
	for _, def := range s.toolDefs() {
		if def.tool.Name == name {
			res, err := def.run(ctx, caller, args)
			if err != nil {
				return s.toolErrorResult(err), nil
			}
			encoded, err := json.MarshalIndent(res, "", "  ")
			if err != nil {
				s.logf("penciled: mcp: marshal %s: %v", name, err)
				return s.toolErrorResult(err), nil
			}
			return callToolResult{
				Content:           []textContent{{Type: "text", Text: string(encoded)}},
				StructuredContent: res,
			}, nil
		}
	}
	return nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool: " + name}
}

type toolErrorPayload struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Field  string `json:"field,omitempty"`
}

func (s *Server) mapOpsError(err error) toolErrorPayload {
	var ba *badArgsError
	var ve *booking.ValidationError
	var oa *booking.OutsideAreaError
	var se *ops.ScopeError
	switch {
	case errors.As(err, &ba):
		return toolErrorPayload{Code: "bad_request", Detail: ba.Error()}
	case errors.Is(err, ops.ErrUnauthorized):
		return toolErrorPayload{Code: "unauthorized", Detail: err.Error()}
	case errors.As(err, &se):
		return toolErrorPayload{Code: "insufficient_scope", Detail: se.Error()}
	case errors.As(err, &oa):
		return toolErrorPayload{Code: "outside_area", Detail: oa.Message}
	case errors.As(err, &ve):
		return toolErrorPayload{Code: "invalid_field", Detail: ve.Error(), Field: ve.Field}
	case errors.Is(err, booking.ErrNotFound):
		return toolErrorPayload{Code: "not_found", Detail: err.Error()}
	case errors.Is(err, booking.ErrSlotTaken):
		return toolErrorPayload{Code: "slot_taken", Detail: "that start is not an open slot (any more)"}
	case errors.Is(err, booking.ErrBookingEnded):
		return toolErrorPayload{Code: "booking_ended", Detail: "the booking has already ended"}
	case errors.Is(err, booking.ErrUnavailable):
		return toolErrorPayload{
			Code:   "unavailable",
			Detail: "online booking is paused: a calendar could not be read, so no slot can be offered",
		}
	}
	s.logf("penciled: mcp: %v", err)
	return toolErrorPayload{Code: "internal", Detail: "internal server error"}
}

func (s *Server) toolErrorResult(err error) callToolResult {
	p := s.mapOpsError(err)
	encoded, _ := json.Marshal(p)
	return callToolResult{
		Content:           []textContent{{Type: "text", Text: string(encoded)}},
		StructuredContent: p,
		IsError:           true,
	}
}
