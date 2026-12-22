package mcp

import (
	"fmt"
	"strings"
)

func (s *Server) prompts() []Prompt {
	return []Prompt{
		{
			Name:        "daily_briefing",
			Description: "Summarize the day sheet with arrival windows, addresses, notes, and travel buffers.",
			Arguments: []PromptArgument{
				{Name: "date", Description: "Optional YYYY-MM-DD date in the business time zone (defaults to today)."},
			},
		},
		{
			Name:        "book_appointment",
			Description: "Walk through checking open slots (with service-area postal checks) and creating a booking safely.",
			Arguments: []PromptArgument{
				{Name: "event_type", Description: "Optional event type slug."},
				{Name: "postal_code", Description: "Optional visitor postal code for visit types."},
			},
		},
		{
			Name:        "reschedule_or_cancel",
			Description: "Inspect an existing booking and safely reschedule or cancel it after checking open slots.",
			Arguments: []PromptArgument{
				{Name: "booking_id", Description: "Optional booking ID to inspect."},
			},
		},
	}
}

func (s *Server) getPrompt(name string, args map[string]string) (any, *rpcError) {
	switch name {
	case "daily_briefing":
		date := strings.TrimSpace(args["date"])
		target := "today"
		if date != "" {
			target = date
		}
		text := fmt.Sprintf(
			"Fetch the day sheet for %s using get_day_sheet (or read penciled://day/%s). "+
				"Summarize each confirmed job in chronological order with its arrival window or exact time, "+
				"visitor name, phone, address, zone, travel buffer from the previous job, and any notes.",
			target, target,
		)
		return getPromptResult{
			Description: "Daily briefing from penciled's day sheet",
			Messages: []promptMessage{{
				Role:    "user",
				Content: textContent{Type: "text", Text: text},
			}},
		}, nil

	case "book_appointment":
		var b strings.Builder
		b.WriteString("Help book an appointment in penciled:\n")
		if et := strings.TrimSpace(args["event_type"]); et != "" {
			fmt.Fprintf(&b, "1. Call get_event_type for %q to check whether needs_address is true, which meetings it offers and which questions it asks.\n", et)
		} else {
			b.WriteString("1. Call list_event_types to pick the right event type.\n")
		}
		if pc := strings.TrimSpace(args["postal_code"]); pc != "" {
			fmt.Fprintf(&b, "2. Call list_slots with postal_code %q so service-area and travel-zone rules apply.\n", pc)
		} else {
			b.WriteString("2. Call list_slots (include postal_code when needs_address is true).\n")
		}
		b.WriteString("3. Confirm the chosen slot start (exact RFC 3339 string from list_slots) and visitor details, ask how they would like to meet when the event type offers several meetings, ask the event type's questions (if any), then call create_booking with meeting, with their answers keyed by question id and a unique idempotency_key.")
		return getPromptResult{
			Description: "Guided appointment booking workflow",
			Messages: []promptMessage{{
				Role:    "user",
				Content: textContent{Type: "text", Text: b.String()},
			}},
		}, nil

	case "reschedule_or_cancel":
		var b strings.Builder
		if id := strings.TrimSpace(args["booking_id"]); id != "" {
			fmt.Fprintf(&b, "1. Call get_booking for id %s to review the current booking details.\n", id)
		} else {
			b.WriteString("1. Call list_bookings to find the booking to change.\n")
		}
		b.WriteString("2. If rescheduling, call list_slots for its event_type (and postal_code if it is a visit) to pick a valid RFC 3339 start, then call reschedule_booking.\n")
		b.WriteString("3. If cancelling, confirm the booking ID and call cancel_booking.")
		return getPromptResult{
			Description: "Guided reschedule or cancel workflow",
			Messages: []promptMessage{{
				Role:    "user",
				Content: textContent{Type: "text", Text: b.String()},
			}},
		}, nil

	default:
		return nil, &rpcError{Code: codeInvalidParams, Message: "unknown prompt: " + name}
	}
}
