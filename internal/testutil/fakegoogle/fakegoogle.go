// Package fakegoogle is a local stand-in for the Google OAuth and Calendar
// API endpoints penciled uses, for tests. It keeps events in memory and can
// be told to fail, to lose answers, or to revoke the sign-in.
package fakegoogle

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
)

// Fake is one fake Google account with one OAuth client.
type Fake struct {
	ClientID, ClientSecret string

	mu        sync.Mutex
	codes     map[string]grant
	access    map[string]bool
	refresh   map[string]bool
	calendars map[string]map[string]*Event // calendar id -> event id -> event
	pageSize  int
	failNext  int // API calls that fail with 500 and change nothing
	dropNext  int // API writes that take effect but answer 500
	failMeet  bool
	requests  []string
	writeQs   []string // raw query strings of POST/PUT/PATCH event writes
	scope     string
	primaryID string // real calendar ID returned for "primary"
}

type grant struct{ challenge, redirect string }

// New returns a fake with a "primary" calendar and a page size of 2.
func New(clientID, clientSecret string) *Fake {
	return &Fake{
		ClientID: clientID, ClientSecret: clientSecret,
		codes: map[string]grant{}, access: map[string]bool{}, refresh: map[string]bool{},
		calendars: map[string]map[string]*Event{"primary": {}},
		pageSize:  2,
	}
}

// Handler serves the fake. Paths: /o/oauth2/auth, /token and /calendar/v3/...
func (f *Fake) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /o/oauth2/auth", f.authorize)
	mux.HandleFunc("POST /token", f.token)
	mux.HandleFunc("GET /calendar/v3/users/me/calendarList", f.api(f.calendarList))
	mux.HandleFunc("GET /calendar/v3/calendars/{cal}", f.api(f.getCalendar))
	mux.HandleFunc("GET /calendar/v3/calendars/{cal}/events", f.api(f.list))
	mux.HandleFunc("POST /calendar/v3/calendars/{cal}/events", f.api(f.insert))
	mux.HandleFunc("PUT /calendar/v3/calendars/{cal}/events/{id}", f.api(f.update))
	mux.HandleFunc("PATCH /calendar/v3/calendars/{cal}/events/{id}", f.api(f.patch))
	mux.HandleFunc("DELETE /calendar/v3/calendars/{cal}/events/{id}", f.api(f.delete))
	return mux
}

// AddCalendar creates an empty calendar.
func (f *Fake) AddCalendar(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calendars[id] == nil {
		f.calendars[id] = map[string]*Event{}
	}
}

// Put stores an event as the owner might have made it in Google.
func (f *Fake) Put(cal string, e Event) {
	f.AddCalendar(cal)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calendars[cal][e.ID] = &e
}

// Events returns copies of the events of cal that are not deleted.
func (f *Fake) Events(cal string) map[string]Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]Event{}
	for id, e := range f.calendars[cal] {
		if e.Status != "cancelled" {
			out[id] = *e
		}
	}
	return out
}

// FailNext makes the next n API calls answer 500 without effect.
func (f *Fake) FailNext(n int) { f.mu.Lock(); f.failNext = n; f.mu.Unlock() }

// DropNext makes the next n API writes take effect but answer 500, as if
// the answer had been lost.
func (f *Fake) DropNext(n int) { f.mu.Lock(); f.dropNext = n; f.mu.Unlock() }

// SetFailMeet makes Google Meet conference creation fail with statusCode
// "failure" and no hangoutLink.
func (f *Fake) SetFailMeet(v bool) { f.mu.Lock(); f.failMeet = v; f.mu.Unlock() }

// WriteQueries returns "METHOD query" for every event insert/update/patch.
func (f *Fake) WriteQueries() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.writeQs...)
}

// SetPrimaryID sets the real calendar ID returned for GET /calendars/primary.
func (f *Fake) SetPrimaryID(id string) { f.mu.Lock(); f.primaryID = id; f.mu.Unlock() }

// SetPageSize sets how many items a listing page holds at most.
func (f *Fake) SetPageSize(n int) { f.mu.Lock(); f.pageSize = n; f.mu.Unlock() }

// Revoke invalidates every refresh and access token, as when the owner
// removes access or a Testing-status token expires.
func (f *Fake) Revoke() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refresh, f.access = map[string]bool{}, map[string]bool{}
}

// Requests returns "METHOD path" for every API call so far.
func (f *Fake) Requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

// Scope returns the scope of the last authorization request.
func (f *Fake) Scope() string { f.mu.Lock(); defer f.mu.Unlock(); return f.scope }

func newID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": status, "message": msg}})
}
