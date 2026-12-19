package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/ops"
)

func (s *Server) resources() []Resource {
	return []Resource{
		{
			URI:         "penciled://types",
			Name:        "Event types",
			Description: "All configured event types (enabled and paused).",
			MimeType:    "application/json",
		},
		{
			URI:         "penciled://day/today",
			Name:        "Today's day sheet",
			Description: "Today's confirmed jobs in order with windows, addresses, and travel times.",
			MimeType:    "application/json",
		},
		{
			URI:         "penciled://bookings/upcoming",
			Name:        "Upcoming bookings",
			Description: "Upcoming confirmed bookings (without visitor cancel/reschedule tokens).",
			MimeType:    "application/json",
		},
	}
}

func (s *Server) resourceTemplates() []ResourceTemplate {
	return []ResourceTemplate{
		{
			URITemplate: "penciled://day/{date}",
			Name:        "Day sheet by date",
			Description: "Confirmed jobs in order for a YYYY-MM-DD local date in the business time zone.",
			MimeType:    "application/json",
		},
	}
}

func (s *Server) readResource(ctx context.Context, caller ops.Caller, uri string) (any, *rpcError) {
	var data any
	var err error

	switch {
	case uri == "penciled://types":
		types, lerr := s.ops.ListEventTypes(ctx, caller)
		if lerr != nil {
			err = lerr
			break
		}
		out := make([]eventTypeJSON, len(types))
		for i, et := range types {
			out[i] = eventTypeOut(et)
		}
		data = map[string]any{"types": out}

	case uri == "penciled://day/today" || uri == "penciled://day":
		sheet, derr := s.ops.GetDaySheet(ctx, caller, "")
		if derr != nil {
			err = derr
			break
		}
		data = dayOut(sheet)

	case strings.HasPrefix(uri, "penciled://day/"):
		date := strings.TrimPrefix(uri, "penciled://day/")
		sheet, derr := s.ops.GetDaySheet(ctx, caller, date)
		if derr != nil {
			err = derr
			break
		}
		data = dayOut(sheet)

	case uri == "penciled://bookings/upcoming" || uri == "penciled://upcoming":
		list, berr := s.ops.ListBookings(ctx, caller, "upcoming")
		if berr != nil {
			err = berr
			break
		}
		out := make([]bookingJSON, len(list))
		for i, b := range list {
			out[i] = bookingOut(b)
		}
		data = map[string]any{"bookings": out}

	default:
		return nil, &rpcError{Code: codeInvalidParams, Message: "unknown resource URI: " + uri}
	}

	if err != nil {
		p := s.mapOpsError(err)
		return nil, &rpcError{Code: codeInvalidParams, Message: p.Detail, Data: p}
	}

	encoded, mErr := json.MarshalIndent(data, "", "  ")
	if mErr != nil {
		s.logf("penciled: mcp: marshal resource %s: %v", uri, mErr)
		return nil, &rpcError{Code: codeInternalError, Message: "internal error"}
	}
	return map[string]any{
		"contents": []resourceContents{{
			URI:      uri,
			MimeType: "application/json",
			Text:     string(encoded),
		}},
	}, nil
}
