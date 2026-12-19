// Package fakecaldav is a small in-memory CalDAV server for tests: one
// account with basic auth, discovery (/.well-known/caldav, the principal,
// the calendar home), calendar-query REPORT (every event of a calendar, no
// filtering), PUT with If-None-Match and DELETE. It speaks just enough of
// RFC 4791 for penciled's client.
package fakecaldav

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

const (
	principal = "/principals/user/"
	home      = "/calendars/user/"
)

// Request is one request the fake answered.
type Request struct {
	Method      string
	Path        string
	IfNoneMatch string
	Depth       string
	Body        string
}

// Fake is the server state. The zero value is not usable; call New.
type Fake struct {
	User, Password string

	mu        sync.Mutex
	calendars map[string]map[string]string // calendar name -> resource name -> iCalendar
	names     map[string]string            // calendar name -> display name
	failNext  int
	failCode  int
	log       []Request
}

// New returns a fake with one account and no calendars.
func New(user, password string) *Fake {
	return &Fake{User: user, Password: password, calendars: map[string]map[string]string{}, names: map[string]string{}}
}

// AddCalendar makes an empty calendar and returns its path.
func (f *Fake) AddCalendar(name, display string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calendars[name] == nil {
		f.calendars[name] = map[string]string{}
	}
	f.names[name] = display
	return home + name + "/"
}

// Put stores an event resource directly (an event the owner made).
func (f *Fake) Put(cal, resource, ics string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calendars[cal][resource] = ics
}

// Events returns a copy of a calendar's resources.
func (f *Fake) Events(cal string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for k, v := range f.calendars[cal] {
		out[k] = v
	}
	return out
}

// FailNext makes the next n requests answer code.
func (f *Fake) FailNext(n, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failNext, f.failCode = n, code
}

// Requests returns the requests answered so far.
func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.log...)
}

// Handler serves the fake.
func (f *Fake) Handler() http.Handler {
	return http.HandlerFunc(f.serve)
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, Request{Method: r.Method, Path: r.URL.Path, IfNoneMatch: r.Header.Get("If-None-Match"), Depth: r.Header.Get("Depth"), Body: string(body)})
	if r.URL.Path == "/.well-known/caldav" {
		// As most servers do: a permanent redirect, before sign-in.
		http.Redirect(w, r, "/", http.StatusMovedPermanently)
		return
	}
	if u, p, ok := r.BasicAuth(); !ok || u != f.User || p != f.Password {
		w.Header().Set("WWW-Authenticate", `Basic realm="fake"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if f.failNext > 0 {
		f.failNext--
		http.Error(w, "failing on purpose", f.failCode)
		return
	}
	p := r.URL.Path
	switch {
	case p == "/":
		if r.Method != "PROPFIND" {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		f.multistatus(w, response(p, `<D:current-user-principal><D:href>`+principal+`</D:href></D:current-user-principal><D:resourcetype><D:collection/></D:resourcetype>`))
	case p == principal:
		f.multistatus(w, response(p, `<C:calendar-home-set><D:href>`+home+`</D:href></C:calendar-home-set><D:resourcetype><D:principal/></D:resourcetype>`))
	case p == home:
		out := response(p, `<D:resourcetype><D:collection/></D:resourcetype>`)
		if r.Header.Get("Depth") == "1" {
			names := make([]string, 0, len(f.calendars))
			for n := range f.calendars {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				out += calendarResponse(home+n+"/", f.names[n])
			}
			out += response(home+"inbox/", `<D:resourcetype><D:collection/><C:schedule-inbox/></D:resourcetype>`)
		}
		f.multistatus(w, out)
	case strings.HasPrefix(p, home):
		rest := strings.TrimPrefix(p, home)
		cal, resource, _ := strings.Cut(rest, "/")
		events, ok := f.calendars[cal]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if resource == "" {
			f.collection(w, r, p, cal, events)
			return
		}
		f.resource(w, r, events, resource, string(body))
	default:
		http.NotFound(w, r)
	}
}

func (f *Fake) collection(w http.ResponseWriter, r *http.Request, p, cal string, events map[string]string) {
	switch r.Method {
	case "PROPFIND":
		f.multistatus(w, calendarResponse(p, f.names[cal]))
	case "REPORT":
		names := make([]string, 0, len(events))
		for n := range events {
			names = append(names, n)
		}
		sort.Strings(names)
		out := ""
		for _, n := range names {
			out += response(p+n, `<D:getetag>"1"</D:getetag><C:calendar-data>`+html.EscapeString(events[n])+`</C:calendar-data>`)
		}
		f.multistatus(w, out)
	default:
		http.Error(w, "method", http.StatusMethodNotAllowed)
	}
}

func (f *Fake) resource(w http.ResponseWriter, r *http.Request, events map[string]string, name, body string) {
	switch r.Method {
	case http.MethodPut:
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/calendar") {
			http.Error(w, "content type", http.StatusUnsupportedMediaType)
			return
		}
		_, exists := events[name]
		if exists && r.Header.Get("If-None-Match") == "*" {
			http.Error(w, "exists", http.StatusPreconditionFailed)
			return
		}
		events[name] = body
		if exists {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}
	case http.MethodDelete:
		if _, ok := events[name]; !ok {
			http.NotFound(w, r)
			return
		}
		delete(events, name)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodGet:
		ics, ok := events[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/calendar")
		_, _ = io.WriteString(w, ics)
	default:
		http.Error(w, "method", http.StatusMethodNotAllowed)
	}
}

func calendarResponse(href, display string) string {
	return response(href, `<D:resourcetype><D:collection/><C:calendar/></D:resourcetype><D:displayname>`+html.EscapeString(display)+`</D:displayname>`+
		`<C:supported-calendar-component-set><C:comp name="VEVENT"/></C:supported-calendar-component-set>`)
}

func response(href, props string) string {
	return fmt.Sprintf(`<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, href, props)
}

func (f *Fake) multistatus(w http.ResponseWriter, responses string) {
	w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`+responses+`</D:multistatus>`)
}
