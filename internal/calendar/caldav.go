package calendar

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/slots"
)

// CalDAV (RFC 4791) over net/http: read busy time with a calendar-query
// REPORT, write a booking's event with PUT, remove it with DELETE, and check
// an address with PROPFIND. Errors never repeat the calendar's URL, the
// username or the password, nor anything the server sent back but its status.

const (
	providerCalDAV = "caldav"

	caldavTimeout  = 30 * time.Second
	maxCalDAVBytes = 20 << 20
)

// ErrNotCalendar is returned by CalDAV.Check when the address answers but is
// not a calendar collection (it may be the server root or an account).
var ErrNotCalendar = errors.New("that address is not a calendar; use the address of one calendar (see `penciled caldav test`)")

// NewCalDAVHTTPClient returns the HTTP client used for CalDAV: a
// whole-request timeout, at most five redirects that never leave https, and
// the same address guard as ICS feeds (loopback and private addresses only
// with PENCILED_ALLOW_LOCAL_FEEDS=1). Link-local addresses, where cloud
// metadata services live, are refused even then.
func NewCalDAVHTTPClient(timeout time.Duration, allowLocal bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if allowLocal {
		dialer.Control = validateLocalPeer
	} else {
		dialer.Control = validateFeedPeer
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           dialer.DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          10,
			IdleConnTimeout:       30 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
	}
}

func defaultCalDAVHTTPClient() *http.Client {
	return NewCalDAVHTTPClient(caldavTimeout, os.Getenv(EnvAllowLocalFeeds) == "1")
}

// validateLocalPeer allows loopback and private addresses but still refuses
// link-local (169.254.169.254 and the like), multicast and unspecified ones.
func validateLocalPeer(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrBlockedAddress
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return ErrBlockedAddress
	}
	addr = addr.Unmap()
	if addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() ||
		addr.IsUnspecified() || addr == awsIMDSv6 {
		return ErrBlockedAddress
	}
	return nil
}

var awsIMDSv6 = netip.MustParseAddr("fd00:ec2::254")

// CalDAV is a client for one calendar collection.
type CalDAV struct {
	HTTP     *http.Client
	URL      string // the collection, ending in "/"
	Username string
	Password string
}

// OpenCalDAV returns the client for a [[calendar.caldav]] entry, reading its
// password. hc nil means the default CalDAV HTTP client.
func OpenCalDAV(dataDir string, src *config.CalDAV, hc *http.Client) (*CalDAV, error) {
	pw, err := src.Password(dataDir)
	if err != nil {
		return nil, fmt.Errorf("calendar.caldav %s: %v", src.Name, err)
	}
	if hc == nil {
		hc = defaultCalDAVHTTPClient()
	}
	return &CalDAV{HTTP: hc, URL: src.URL, Username: src.Username, Password: pw}, nil
}

// caldavStatusError is a CalDAV answer other than the one expected.
type caldavStatusError struct {
	method string
	code   int
}

func (e *caldavStatusError) Error() string {
	msg := fmt.Sprintf("CalDAV server answered %d %s to %s", e.code, http.StatusText(e.code), e.method)
	switch e.code {
	case http.StatusUnauthorized, http.StatusForbidden:
		msg += "; check the username and password (iCloud needs an app-specific password)"
	case http.StatusNotFound:
		msg += "; check the calendar address"
	}
	return msg
}

// redact removes the URL and password from an error message, in case a
// server or the transport repeated either of them.
func (c *CalDAV) redact(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	for _, s := range []string{c.Password, url.QueryEscape(c.Password), c.URL, strings.TrimSuffix(c.URL, "/")} {
		if len(s) >= 3 {
			msg = strings.ReplaceAll(msg, s, "[redacted]")
		}
	}
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}

// do sends one request with basic auth and follows at most five redirects
// itself, keeping the method and body (net/http would turn a PROPFIND or
// REPORT into a GET on a 301 or 302). A redirect never leaves https, and the
// credentials go along only to the same host or a sibling of it
// (caldav.icloud.com to p12-caldav.icloud.com).
func (c *CalDAV) do(ctx context.Context, method, target, depth string, body []byte, hdr map[string]string) (*http.Response, error) {
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid CalDAV address")
	}
	if s := strings.ToLower(u.Scheme); s != "https" && s != "http" {
		return nil, errors.New("invalid CalDAV address scheme")
	}
	origHost := u.Hostname()
	origHTTPS := strings.EqualFold(u.Scheme, "https")
	hc := *c.HTTP
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	auth := true
	for hop := 0; ; hop++ {
		var rd io.Reader
		if body != nil {
			rd = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
		if err != nil {
			return nil, errors.New("invalid CalDAV address")
		}
		if auth {
			req.SetBasicAuth(c.Username, c.Password)
		}
		req.Header.Set("User-Agent", "penciled")
		if depth != "" {
			req.Header.Set("Depth", depth)
		}
		if body != nil {
			req.Header.Set("Content-Type", `application/xml; charset=utf-8`)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := hc.Do(req)
		if err != nil {
			return nil, c.redact(plainHTTPError(err))
		}
		switch resp.StatusCode {
		case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
			http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		default:
			return resp, nil
		}
		loc := resp.Header.Get("Location")
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if loc == "" {
			return nil, &caldavStatusError{method, resp.StatusCode}
		}
		if hop >= maxRedirects {
			return nil, fmt.Errorf("more than %d redirects", maxRedirects)
		}
		next, err := u.Parse(loc)
		if err != nil || next.Host == "" {
			return nil, errors.New("CalDAV server redirected to an invalid address")
		}
		scheme := strings.ToLower(next.Scheme)
		if scheme != "https" && (origHTTPS || scheme != "http") {
			return nil, errors.New("CalDAV redirect away from https refused")
		}
		auth = auth && (strings.EqualFold(next.Hostname(), origHost) || (scheme == "https" && sameSite(origHost, next.Hostname())))
		u = next
	}
}

// sameSite reports whether b is a or a sibling host under a's parent domain,
// where a has at least three labels.
func sameSite(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	if a == b {
		return true
	}
	labels := strings.Split(a, ".")
	if len(labels) < 3 {
		return false
	}
	if _, err := netip.ParseAddr(a); err == nil {
		return false
	}
	return strings.HasSuffix(b, "."+strings.Join(labels[1:], "."))
}

func readBody(resp *http.Response) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCalDAVBytes+1))
	if err != nil {
		return nil, plainHTTPError(err)
	}
	if len(body) > maxCalDAVBytes {
		return nil, fmt.Errorf("CalDAV answer is larger than %d MB", maxCalDAVBytes>>20)
	}
	return body, nil
}

// multistatus is the part of a WebDAV 207 answer penciled reads.
type multistatus struct {
	Responses []msResponse `xml:"DAV: response"`
}

type msResponse struct {
	Href      string       `xml:"DAV: href"`
	Status    string       `xml:"DAV: status"`
	Propstats []msPropstat `xml:"DAV: propstat"`
}

type msPropstat struct {
	Status string `xml:"DAV: status"`
	Prop   msProp `xml:"DAV: prop"`
}

type msHref struct {
	Href string `xml:"DAV: href"`
}

type msProp struct {
	ResourceType struct {
		Calendar *struct{} `xml:"urn:ietf:params:xml:ns:caldav calendar"`
	} `xml:"DAV: resourcetype"`
	DisplayName          string  `xml:"DAV: displayname"`
	CalendarData         string  `xml:"urn:ietf:params:xml:ns:caldav calendar-data"`
	CurrentUserPrincipal *msHref `xml:"DAV: current-user-principal"`
	CalendarHomeSet      *msHref `xml:"urn:ietf:params:xml:ns:caldav calendar-home-set"`
	Components           *struct {
		Comp []struct {
			Name string `xml:"name,attr"`
		} `xml:"urn:ietf:params:xml:ns:caldav comp"`
	} `xml:"urn:ietf:params:xml:ns:caldav supported-calendar-component-set"`
}

// okProps returns the props of a response whose status is 200.
func (r msResponse) okProps() []msProp {
	var out []msProp
	for _, ps := range r.Propstats {
		if ps.Status == "" || strings.Contains(ps.Status, " 200 ") || strings.HasSuffix(ps.Status, " 200") {
			out = append(out, ps.Prop)
		}
	}
	return out
}

// propfind sends a PROPFIND for props at target and returns the answer and
// the address it finally came from (after redirects).
func (c *CalDAV) propfind(ctx context.Context, target, depth, props string) (multistatus, *url.URL, error) {
	body := []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<D:propfind xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop>` + props + `</D:prop></D:propfind>`)
	resp, err := c.do(ctx, "PROPFIND", target, depth, body, nil)
	if err != nil {
		return multistatus{}, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMultiStatus {
		return multistatus{}, nil, &caldavStatusError{"PROPFIND", resp.StatusCode}
	}
	raw, err := readBody(resp)
	if err != nil {
		return multistatus{}, nil, err
	}
	var ms multistatus
	if err := xml.Unmarshal(raw, &ms); err != nil {
		return multistatus{}, nil, errors.New("CalDAV server sent an answer that is not WebDAV XML")
	}
	return ms, resp.Request.URL, nil
}

// Check is the connection test: a PROPFIND (depth 0) on the calendar
// address. It fails with ErrNotCalendar when the address is not a calendar
// collection, and with the server's status when sign-in fails.
func (c *CalDAV) Check(ctx context.Context) (name string, err error) {
	ms, _, err := c.propfind(ctx, c.URL, "0", `<D:resourcetype/><D:displayname/>`)
	if err != nil {
		return "", c.redact(err)
	}
	for _, r := range ms.Responses {
		for _, p := range r.okProps() {
			if p.ResourceType.Calendar != nil {
				return strings.TrimSpace(p.DisplayName), nil
			}
		}
	}
	return "", ErrNotCalendar
}

// CalDAVCalendar is a calendar found on a CalDAV account.
type CalDAVCalendar struct {
	Name string
	URL  string
}

// Discover lists the event calendars of the account at the client's address
// (a server root such as https://caldav.icloud.com/ or a principal): the
// current-user-principal, its calendar-home-set, then the calendars in it.
func (c *CalDAV) Discover(ctx context.Context) ([]CalDAVCalendar, error) {
	cals, err := c.discover(ctx)
	return cals, c.redact(err)
}

func (c *CalDAV) discover(ctx context.Context) ([]CalDAVCalendar, error) {
	start := c.URL
	if u, err := url.Parse(start); err == nil && (u.Path == "" || u.Path == "/") {
		u.Path = "/.well-known/caldav"
		start = u.String()
	}
	ms, base, err := c.propfind(ctx, start, "0", `<D:current-user-principal/>`)
	if err != nil {
		return nil, err
	}
	principal := ""
	for _, r := range ms.Responses {
		for _, p := range r.okProps() {
			if p.CurrentUserPrincipal != nil && strings.TrimSpace(p.CurrentUserPrincipal.Href) != "" {
				principal = resolveHref(base, p.CurrentUserPrincipal.Href)
			}
		}
	}
	if principal == "" {
		return nil, errors.New("the CalDAV server did not name the signed-in account")
	}
	ms, base, err = c.propfind(ctx, principal, "0", `<C:calendar-home-set/>`)
	if err != nil {
		return nil, err
	}
	home := ""
	for _, r := range ms.Responses {
		for _, p := range r.okProps() {
			if p.CalendarHomeSet != nil && strings.TrimSpace(p.CalendarHomeSet.Href) != "" {
				home = resolveHref(base, p.CalendarHomeSet.Href)
			}
		}
	}
	if home == "" {
		return nil, errors.New("the CalDAV server did not name the account's calendar home")
	}
	ms, base, err = c.propfind(ctx, home, "1", `<D:resourcetype/><D:displayname/><C:supported-calendar-component-set/>`)
	if err != nil {
		return nil, err
	}
	var out []CalDAVCalendar
	for _, r := range ms.Responses {
		for _, p := range r.okProps() {
			if p.ResourceType.Calendar == nil || !supportsEvents(p) {
				continue
			}
			name := strings.TrimSpace(p.DisplayName)
			u := resolveHref(base, r.Href)
			if name == "" {
				name = u
			}
			out = append(out, CalDAVCalendar{Name: name, URL: u})
		}
	}
	return out, nil
}

func supportsEvents(p msProp) bool {
	if p.Components == nil || len(p.Components.Comp) == 0 {
		return true
	}
	for _, c := range p.Components.Comp {
		if strings.EqualFold(c.Name, "VEVENT") {
			return true
		}
	}
	return false
}

func resolveHref(base *url.URL, href string) string {
	ref, err := url.Parse(strings.TrimSpace(href))
	if err != nil || base == nil {
		return href
	}
	return base.ResolveReference(ref).String()
}

// busy reads the busy time in [from, to) with a calendar-query REPORT
// (VEVENTs overlapping the window) and reads each event with the ICS parser,
// so transparent, cancelled, recurring and penciled's own events are handled
// as in a feed.
func (c *CalDAV) busy(ctx context.Context, loc *time.Location, from, to time.Time, own func(string) bool) ([]slots.Interval, error) {
	ivs, err := c.report(ctx, loc, from, to, own)
	return ivs, c.redact(err)
}

func (c *CalDAV) report(ctx context.Context, loc *time.Location, from, to time.Time, own func(string) bool) ([]slots.Interval, error) {
	const f = "20060102T150405Z"
	body := []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` +
		`<D:prop><C:calendar-data/></D:prop>` +
		`<C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT">` +
		`<C:time-range start="` + from.UTC().Format(f) + `" end="` + to.UTC().Format(f) + `"/>` +
		`</C:comp-filter></C:comp-filter></C:filter></C:calendar-query>`)
	resp, err := c.do(ctx, "REPORT", c.URL, "1", body, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMultiStatus {
		return nil, &caldavStatusError{"REPORT", resp.StatusCode}
	}
	raw, err := readBody(resp)
	if err != nil {
		return nil, err
	}
	var ms multistatus
	if err := xml.Unmarshal(raw, &ms); err != nil {
		return nil, errors.New("CalDAV server sent an answer that is not WebDAV XML")
	}
	var out []slots.Interval
	for _, r := range ms.Responses {
		for _, p := range r.okProps() {
			data := strings.TrimSpace(p.CalendarData)
			if data == "" {
				continue
			}
			ivs, err := parseICS(strings.NewReader(data+"\r\n"), loc, from, to, own)
			if err != nil {
				return nil, err
			}
			out = append(out, ivs...)
		}
	}
	return out, nil
}

// eventURL is the address of the event resource penciled owns for uid.
func (c *CalDAV) eventURL(uid string) string {
	base := c.URL
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base + url.PathEscape(uid) + ".ics"
}

// put writes an event. It first asks for creation only (If-None-Match: *);
// if the resource is already there (a retry whose first answer was lost, or
// a reschedule) it replaces it, so a retry never makes a second event.
func (c *CalDAV) put(ctx context.Context, uid string, ics []byte) error {
	return c.redact(c.putOnce(ctx, uid, ics))
}

func (c *CalDAV) putOnce(ctx context.Context, uid string, ics []byte) error {
	hdr := map[string]string{"Content-Type": "text/calendar; charset=utf-8", "If-None-Match": "*"}
	for range 2 {
		resp, err := c.do(ctx, http.MethodPut, c.eventURL(uid), "", ics, hdr)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			return nil
		case resp.StatusCode == http.StatusPreconditionFailed && hdr["If-None-Match"] != "":
			delete(hdr, "If-None-Match") // it exists: replace it
			continue
		default:
			return &caldavStatusError{"PUT", resp.StatusCode}
		}
	}
	return &caldavStatusError{"PUT", http.StatusPreconditionFailed}
}

// remove deletes an event; one already gone (404 or 410) counts as removed.
func (c *CalDAV) remove(ctx context.Context, uid string) error {
	resp, err := c.do(ctx, http.MethodDelete, c.eventURL(uid), "", nil, nil)
	if err != nil {
		return c.redact(err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300,
		resp.StatusCode == http.StatusNotFound, resp.StatusCode == http.StatusGone:
		return nil
	}
	return &caldavStatusError{"DELETE", resp.StatusCode}
}
