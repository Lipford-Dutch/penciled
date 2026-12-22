package fakegoogle

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// Event is the part of a Calendar API event the fake keeps.
type Event struct {
	ID                 string                       `json:"id,omitempty"`
	Status             string                       `json:"status,omitempty"`
	Summary            string                       `json:"summary,omitempty"`
	Description        string                       `json:"description,omitempty"`
	Location           string                       `json:"location,omitempty"`
	Transparency       string                       `json:"transparency,omitempty"`
	Start              Time                         `json:"start"`
	End                Time                         `json:"end"`
	Attendees          []Attendee                   `json:"attendees,omitempty"`
	ExtendedProperties map[string]map[string]string `json:"extendedProperties,omitempty"`
	ConferenceData     *ConferenceData              `json:"conferenceData,omitempty"`
	HangoutLink        string                       `json:"hangoutLink,omitempty"`
}

// ConferenceData models Google Calendar's conferenceData resource.
type ConferenceData struct {
	CreateRequest *ConferenceCreate `json:"createRequest,omitempty"`
	EntryPoints   []EntryPoint      `json:"entryPoints,omitempty"`
}

// ConferenceCreate models conferenceData.createRequest.
type ConferenceCreate struct {
	RequestID             string              `json:"requestId,omitempty"`
	ConferenceSolutionKey *ConferenceSolution `json:"conferenceSolutionKey,omitempty"`
	Status                *ConferenceStatus   `json:"status,omitempty"`
}

// ConferenceSolution identifies the conference provider ("hangoutsMeet").
type ConferenceSolution struct {
	Type string `json:"type,omitempty"`
}

// ConferenceStatus reports whether conference creation succeeded.
type ConferenceStatus struct {
	StatusCode string `json:"statusCode,omitempty"`
}

// EntryPoint is one way to join a conference (video, phone, etc.).
type EntryPoint struct {
	EntryPointType string `json:"entryPointType,omitempty"`
	URI            string `json:"uri,omitempty"`
}

// Time is an event start or end: Date for all-day, DateTime otherwise.
type Time struct {
	Date     string `json:"date,omitempty"`
	DateTime string `json:"dateTime,omitempty"`
	TimeZone string `json:"timeZone,omitempty"`
}

// Attendee is one guest; Self marks the calendar's owner.
type Attendee struct {
	Self           bool   `json:"self,omitempty"`
	ResponseStatus string `json:"responseStatus,omitempty"`
}

// instant reads a Time; an all-day date counts from midnight UTC, which is
// close enough for the fake's overlap filter.
func (t Time) instant() time.Time {
	if t.DateTime != "" {
		v, _ := time.Parse(time.RFC3339, t.DateTime)
		return v
	}
	v, _ := time.Parse("2006-01-02", t.Date)
	return v
}

func (f *Fake) getCalendar(w http.ResponseWriter, r *http.Request) {
	calID := r.PathValue("cal")
	f.mu.Lock()
	_, ok := f.calendars[calID]
	realID := calID
	if calID == "primary" {
		if f.primaryID != "" {
			realID = f.primaryID
		} else {
			realID = "primary@example.com"
		}
	}
	f.mu.Unlock()
	if !ok {
		apiError(w, http.StatusNotFound, "Not Found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": realID, "summary": "Calendar " + realID})
}

func (f *Fake) calendarList(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	var items []map[string]any
	for id := range f.calendars {
		items = append(items, map[string]any{"id": id, "summary": "Calendar " + id, "primary": id == "primary"})
	}
	f.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i]["id"].(string) < items[j]["id"].(string) })
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// list returns the live events overlapping [timeMin, timeMax), sorted by
// start, a page at a time; the page token is the offset of the next item.
func (f *Fake) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("singleEvents") != "true" {
		apiError(w, http.StatusBadRequest, "the fake only lists singleEvents")
		return
	}
	lo, err1 := time.Parse(time.RFC3339, q.Get("timeMin"))
	hi, err2 := time.Parse(time.RFC3339, q.Get("timeMax"))
	if err1 != nil || err2 != nil {
		apiError(w, http.StatusBadRequest, "timeMin and timeMax are required")
		return
	}
	f.mu.Lock()
	cal, ok := f.calendars[r.PathValue("cal")]
	var items []Event
	for _, e := range cal {
		if e.Status != "cancelled" && e.Start.instant().Before(hi) && e.End.instant().After(lo) {
			items = append(items, *e)
		}
	}
	size := f.pageSize
	f.mu.Unlock()
	if !ok {
		apiError(w, http.StatusNotFound, "Not Found")
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Start.instant().Before(items[j].Start.instant()) })
	if n, err := strconv.Atoi(q.Get("maxResults")); err == nil && n < size {
		size = n
	}
	off, _ := strconv.Atoi(q.Get("pageToken"))
	end := min(off+size, len(items))
	resp := map[string]any{"items": items[min(off, end):end]}
	if end < len(items) {
		resp["nextPageToken"] = strconv.Itoa(end)
	}
	writeJSON(w, http.StatusOK, resp)
}

// write runs fn on the named calendar under the lock and answers status,
// or 500 when the answer is to be dropped.
func (f *Fake) write(w http.ResponseWriter, r *http.Request, fn func(map[string]*Event) (int, any)) {
	f.mu.Lock()
	cal, ok := f.calendars[r.PathValue("cal")]
	status, body := http.StatusNotFound, any(nil)
	if ok {
		status, body = fn(cal)
	}
	drop := f.dropNext > 0 && status/100 == 2
	if drop {
		f.dropNext--
	}
	f.mu.Unlock()
	switch {
	case drop:
		apiError(w, http.StatusInternalServerError, "Backend Error")
	case status/100 != 2:
		apiError(w, status, http.StatusText(status))
	case body == nil:
		w.WriteHeader(status)
	default:
		writeJSON(w, status, body)
	}
}

func decodeEvent(r *http.Request) (Event, bool) {
	var e Event
	err := json.NewDecoder(r.Body).Decode(&e)
	return e, err == nil && (e.Start.Date != "" || e.Start.DateTime != "")
}

func (f *Fake) insert(w http.ResponseWriter, r *http.Request) {
	e, ok := decodeEvent(r)
	if !ok {
		apiError(w, http.StatusBadRequest, "invalid event")
		return
	}
	confVer := r.URL.Query().Get("conferenceDataVersion")
	f.write(w, r, func(cal map[string]*Event) (int, any) {
		f.writeQs = append(f.writeQs, r.Method+" "+r.URL.RawQuery)
		if e.ID == "" {
			e.ID = newID()
		}
		if cal[e.ID] != nil { // Google keeps deleted ids too
			return http.StatusConflict, nil
		}
		if e.Status == "" {
			e.Status = "confirmed"
		}
		f.applyConference(&e, confVer)
		cal[e.ID] = &e
		return http.StatusOK, e
	})
}

func (f *Fake) update(w http.ResponseWriter, r *http.Request) {
	e, ok := decodeEvent(r)
	if !ok {
		apiError(w, http.StatusBadRequest, "invalid event")
		return
	}
	confVer := r.URL.Query().Get("conferenceDataVersion")
	f.write(w, r, func(cal map[string]*Event) (int, any) {
		f.writeQs = append(f.writeQs, r.Method+" "+r.URL.RawQuery)
		id := r.PathValue("id")
		if cal[id] == nil {
			return http.StatusNotFound, nil
		}
		e.ID = id
		if e.Status == "" {
			e.Status = "confirmed"
		}
		f.applyConference(&e, confVer)
		cal[id] = &e
		return http.StatusOK, e
	})
}

func (f *Fake) patch(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		apiError(w, http.StatusBadRequest, "invalid event")
		return
	}
	var e Event
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &e); err != nil || json.Unmarshal(raw, &fields) != nil {
		apiError(w, http.StatusBadRequest, "invalid event")
		return
	}
	confVer := r.URL.Query().Get("conferenceDataVersion")
	f.write(w, r, func(cal map[string]*Event) (int, any) {
		f.writeQs = append(f.writeQs, r.Method+" "+r.URL.RawQuery)
		id := r.PathValue("id")
		prev := cal[id]
		if prev == nil {
			return http.StatusNotFound, nil
		}
		// Model Google Calendar PATCH semantics: only keys present in the
		// JSON body overwrite existing fields, so omitted fields stick.
		merged := *prev
		if _, ok := fields["status"]; ok {
			merged.Status = e.Status
		}
		if _, ok := fields["summary"]; ok {
			merged.Summary = e.Summary
		}
		if _, ok := fields["description"]; ok {
			merged.Description = e.Description
		}
		if _, ok := fields["location"]; ok {
			merged.Location = e.Location
		}
		if _, ok := fields["start"]; ok {
			merged.Start = e.Start
		}
		if _, ok := fields["end"]; ok {
			merged.End = e.End
		}
		if _, ok := fields["extendedProperties"]; ok {
			merged.ExtendedProperties = e.ExtendedProperties
		}
		if merged.Status == "" {
			merged.Status = "confirmed"
		}
		if prev.HangoutLink == "" {
			if _, ok := fields["conferenceData"]; ok {
				merged.ConferenceData = e.ConferenceData
				f.applyConference(&merged, confVer)
			}
		}
		cal[id] = &merged
		return http.StatusOK, merged
	})
}

// applyConference fulfills conferenceData.createRequest for hangoutsMeet when
// conferenceDataVersion=1 is set on the request.
func (f *Fake) applyConference(e *Event, confVer string) {
	if confVer != "1" || e.ConferenceData == nil || e.ConferenceData.CreateRequest == nil {
		return
	}
	cr := e.ConferenceData.CreateRequest
	if cr.RequestID == "" || cr.ConferenceSolutionKey == nil || cr.ConferenceSolutionKey.Type != "hangoutsMeet" {
		return
	}
	if f.failMeet {
		cr.Status = &ConferenceStatus{StatusCode: "failure"}
		return
	}
	link := fakeMeetURL(cr.RequestID)
	cr.Status = &ConferenceStatus{StatusCode: "success"}
	e.HangoutLink = link
	e.ConferenceData.EntryPoints = []EntryPoint{{EntryPointType: "video", URI: link}}
}

func fakeMeetURL(requestID string) string {
	sum := sha256.Sum256([]byte(requestID))
	const alpha = "abcdefghijklmnopqrstuvwxyz"
	var code [10]byte
	for i := range code {
		code[i] = alpha[int(sum[i])%len(alpha)]
	}
	return fmt.Sprintf("https://meet.google.com/%s-%s-%s", string(code[0:3]), string(code[3:7]), string(code[7:10]))
}

func (f *Fake) delete(w http.ResponseWriter, r *http.Request) {
	f.write(w, r, func(cal map[string]*Event) (int, any) {
		e := cal[r.PathValue("id")]
		switch {
		case e == nil:
			return http.StatusNotFound, nil
		case e.Status == "cancelled":
			return http.StatusGone, nil
		}
		e.Status = "cancelled"
		return http.StatusNoContent, nil
	})
}
