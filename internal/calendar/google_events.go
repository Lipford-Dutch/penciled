package calendar

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
)

// maxPages bounds a paged listing.
const maxPages = 200

// marker is the private extended property penciled sets on its own events.
const marker = "penciled"

// gEvent is the part of a Calendar API event resource penciled uses.
type gEvent struct {
	ID                 string           `json:"id,omitempty"`
	Status             string           `json:"status,omitempty"`
	Summary            string           `json:"summary,omitempty"`
	Description        string           `json:"description,omitempty"`
	Location           string           `json:"location,omitempty"`
	Transparency       string           `json:"transparency,omitempty"`
	Start              gTime            `json:"start"`
	End                gTime            `json:"end"`
	Attendees          []gAttendee      `json:"attendees,omitempty"`
	ExtendedProperties *gProperties     `json:"extendedProperties,omitempty"`
	ConferenceData     *gConferenceData `json:"conferenceData,omitempty"`
	HangoutLink        string           `json:"hangoutLink,omitempty"`
}

type gConferenceData struct {
	CreateRequest *gConferenceCreate `json:"createRequest,omitempty"`
	EntryPoints   []gEntryPoint      `json:"entryPoints,omitempty"`
}

type gConferenceCreate struct {
	RequestID             string               `json:"requestId,omitempty"`
	ConferenceSolutionKey *gConferenceSolution `json:"conferenceSolutionKey,omitempty"`
	Status                *gConferenceStatus   `json:"status,omitempty"`
}

type gConferenceSolution struct {
	Type string `json:"type,omitempty"`
}

type gConferenceStatus struct {
	StatusCode string `json:"statusCode,omitempty"`
}

type gEntryPoint struct {
	EntryPointType string `json:"entryPointType,omitempty"`
	URI            string `json:"uri,omitempty"`
}

// gEventPatch is the PATCH body for updating an existing Google event.
// Summary, Description and Location have no omitempty so clearing a field
// sends "" and clears it on Google Calendar, while ConferenceData keeps
// omitempty so an existing Google Meet conference is preserved.
type gEventPatch struct {
	Status             string           `json:"status,omitempty"`
	Summary            string           `json:"summary"`
	Description        string           `json:"description"`
	Location           string           `json:"location"`
	Start              gTime            `json:"start"`
	End                gTime            `json:"end"`
	ExtendedProperties *gProperties     `json:"extendedProperties,omitempty"`
	ConferenceData     *gConferenceData `json:"conferenceData,omitempty"`
}

type gTime struct {
	Date     string `json:"date,omitempty"`     // all-day: YYYY-MM-DD
	DateTime string `json:"dateTime,omitempty"` // RFC 3339
	TimeZone string `json:"timeZone,omitempty"`
}

type gAttendee struct {
	Self           bool   `json:"self,omitempty"`
	ResponseStatus string `json:"responseStatus,omitempty"`
}

type gProperties struct {
	Private map[string]string `json:"private,omitempty"`
}

func eventPath(calID string) string { return "/calendars/" + url.PathEscape(calID) + "/events" }

// listEvents returns every event instance overlapping [from, to), following
// pages. Recurring events come expanded (singleEvents).
func (g *Google) listEvents(ctx context.Context, calID string, from, to time.Time) ([]gEvent, error) {
	q := url.Values{
		"singleEvents": {"true"},
		"timeMin":      {from.UTC().Format(time.RFC3339)},
		"timeMax":      {to.UTC().Format(time.RFC3339)},
		"maxResults":   {"2500"},
	}
	var out []gEvent
	for page := 0; page < maxPages; page++ {
		var resp struct {
			Items         []gEvent `json:"items"`
			NextPageToken string   `json:"nextPageToken"`
		}
		if err := g.do(ctx, http.MethodGet, eventPath(calID), q, nil, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Items...)
		if resp.NextPageToken == "" {
			return out, nil
		}
		q.Set("pageToken", resp.NextPageToken)
	}
	return nil, fmt.Errorf("google calendar: more than %d pages of events", maxPages)
}

// googleBusy turns events into busy time. Cancelled, transparent (free) and
// declined events are skipped, and so are penciled's own (marked and listed
// in own). An all-day event is busy for whole days in loc.
func googleBusy(events []gEvent, loc *time.Location, own map[string]bool) ([]slots.Interval, error) {
	var out []slots.Interval
	for _, ev := range events {
		if ev.Status == "cancelled" || ev.Transparency == "transparent" || declined(ev) || isOwn(ev, own) {
			continue
		}
		start, err := ev.Start.instant(loc)
		if err != nil {
			return nil, fmt.Errorf("event %s: start: %w", ev.ID, err)
		}
		end, err := ev.End.instant(loc)
		if err != nil {
			return nil, fmt.Errorf("event %s: end: %w", ev.ID, err)
		}
		if end.After(start) {
			out = append(out, slots.Interval{Start: start.UTC(), End: end.UTC()})
		}
	}
	return out, nil
}

func declined(ev gEvent) bool {
	for _, a := range ev.Attendees {
		if a.Self && a.ResponseStatus == "declined" {
			return true
		}
	}
	return false
}

func isOwn(ev gEvent, own map[string]bool) bool {
	return ev.ExtendedProperties != nil && ev.ExtendedProperties.Private[marker] != "" && own[ev.ID]
}

func (t gTime) instant(loc *time.Location) (time.Time, error) {
	if t.DateTime != "" {
		return time.Parse(time.RFC3339, t.DateTime)
	}
	return time.ParseInLocation("2006-01-02", t.Date, loc)
}

// upsert makes calID hold ev under ev.ID. It inserts first; when the id is
// already taken (a retry after a lost answer, or a reschedule) it patches,
// so repeating it never makes a second event and a reschedule preserves any
// Google Meet conference. conferenceDataVersion=1 is always sent so Google
// processes and returns conferenceData.
func (g *Google) upsert(ctx context.Context, calID string, ev gEvent) (gEvent, error) {
	q := url.Values{"conferenceDataVersion": {"1"}}
	var out gEvent
	err := g.do(ctx, http.MethodPost, eventPath(calID), q, ev, &out)
	if !statusIs(err, http.StatusConflict) {
		return out, err
	}
	patch := gEventPatch{
		Status:             ev.Status,
		Summary:            ev.Summary,
		Description:        ev.Description,
		Location:           ev.Location,
		Start:              ev.Start,
		End:                ev.End,
		ExtendedProperties: ev.ExtendedProperties,
		ConferenceData:     ev.ConferenceData,
	}
	err = g.do(ctx, http.MethodPatch, eventPath(calID)+"/"+url.PathEscape(ev.ID), q, patch, &out)
	return out, err
}

// meetLink returns the valid https:// Google Meet join link from ev, checking
// hangoutLink first and then video entry points in conferenceData.
func meetLink(ev gEvent) string {
	if config.ValidVideoURL(ev.HangoutLink) {
		return ev.HangoutLink
	}
	if ev.ConferenceData != nil {
		for _, ep := range ev.ConferenceData.EntryPoints {
			if ep.EntryPointType == "video" && config.ValidVideoURL(ep.URI) {
				return ep.URI
			}
		}
	}
	return ""
}

// conferenceFailed reports whether Google explicitly failed conference creation.
func conferenceFailed(ev gEvent) bool {
	return ev.ConferenceData != nil &&
		ev.ConferenceData.CreateRequest != nil &&
		ev.ConferenceData.CreateRequest.Status != nil &&
		ev.ConferenceData.CreateRequest.Status.StatusCode == "failure"
}

// remove deletes event id from calID; an event already gone counts as done.
func (g *Google) remove(ctx context.Context, calID, id string) error {
	err := g.do(ctx, http.MethodDelete, eventPath(calID)+"/"+url.PathEscape(id), nil, nil, nil)
	if statusIs(err, http.StatusNotFound, http.StatusGone) {
		return nil
	}
	return err
}

// privateProps marks an event as penciled's and names its booking.
func privateProps(bookingID int64) *gProperties {
	return &gProperties{Private: map[string]string{marker: "booking", "penciled_booking_id": strconv.FormatInt(bookingID, 10)}}
}
