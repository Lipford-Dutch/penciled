package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// DefaultRefresh is how often calendars are read when [calendar] refresh is
// not set; MinRefresh is the shortest refresh allowed.
const (
	DefaultRefresh = 15 * time.Minute
	MinRefresh     = time.Minute
)

// Calendar holds the [calendar] table: where busy time is read from and
// where bookings are written to.
type Calendar struct {
	Refresh time.Duration
	ICS     []ICSFeed
	CalDAV  []CalDAV
	Google  *Google // nil when there is no [calendar.google]
}

// CalDAV is one [[calendar.caldav]] entry: a calendar collection on a CalDAV
// server (iCloud, Fastmail, Nextcloud, Radicale, Baikal ...), read for busy
// time when Busy is set and written to when Write is set. The password (for
// iCloud an app-specific password) is a secret reference (see Secret).
type CalDAV struct {
	Name         string
	URL          string // the calendar collection, https (http only for a local host)
	Username     string
	PasswordFile string
	PasswordEnv  string
	Busy         bool // read for busy time (default true)
	Write        bool // confirmed bookings are written here (default false; at most one)
}

// Password resolves the CalDAV password from password_file or password_env.
func (c *CalDAV) Password(dataDir string) (string, error) {
	return Secret(dataDir, "password", c.PasswordFile, c.PasswordEnv)
}

// CalDAVWriter returns the CalDAV calendar bookings are written to, or nil.
func (c Calendar) CalDAVWriter() *CalDAV {
	for i := range c.CalDAV {
		if c.CalDAV[i].Write {
			return &c.CalDAV[i]
		}
	}
	return nil
}

// CalDAVByName returns the [[calendar.caldav]] entry called name, or nil.
func (c Calendar) CalDAVByName(name string) *CalDAV {
	for i := range c.CalDAV {
		if c.CalDAV[i].Name == name {
			return &c.CalDAV[i]
		}
	}
	return nil
}

// WritesBack reports whether bookings are written to any calendar.
func (c Calendar) WritesBack() bool {
	return (c.Google != nil && c.Google.Write != "") || c.CalDAVWriter() != nil
}

// Configured reports whether there is any calendar to sync or write to.
func (c Calendar) Configured() bool {
	return len(c.Sources()) > 0 || c.Google != nil || len(c.CalDAV) > 0
}

// ICSFeed is one [[calendar.ics]] entry. URL is http or https; a webcal://
// address is stored as https.
type ICSFeed struct {
	Name string
	URL  string
}

// Google is the [calendar.google] table. The client secret is a secret
// reference (see Secret); the refresh token lives in secrets/google-token.json.
type Google struct {
	ClientID         string
	ClientSecretFile string
	ClientSecretEnv  string
	Busy             []string // calendar ids read for busy time
	Write            string   // calendar id bookings are written to; "" = off
}

// ClientSecret resolves the OAuth client secret.
func (g *Google) ClientSecret(dataDir string) (string, error) {
	return Secret(dataDir, "client_secret", g.ClientSecretFile, g.ClientSecretEnv)
}

// Sources names every busy-time source, in config order: "ics:<name>" for
// each feed, "caldav:<name>" for each CalDAV calendar read for busy time,
// then "google:<calendar id>" for each Google busy calendar.
func (c Calendar) Sources() []string {
	var out []string
	for _, f := range c.ICS {
		out = append(out, "ics:"+f.Name)
	}
	for _, d := range c.CalDAV {
		if d.Busy {
			out = append(out, "caldav:"+d.Name)
		}
	}
	if c.Google != nil {
		for _, id := range c.Google.Busy {
			out = append(out, "google:"+id)
		}
	}
	return out
}

// Origins says what each source in Sources is read from, by source name: a
// hash of an ICS feed's URL (the URL itself is a secret), a hash of a CalDAV
// calendar's URL and username, and "" for a
// Google calendar, whose id is already in its name. Busy time cached under
// a different origin belongs to some other calendar and must not be used.
func (c Calendar) Origins() map[string]string {
	out := map[string]string{}
	for _, f := range c.ICS {
		sum := sha256.Sum256([]byte(f.URL))
		out["ics:"+f.Name] = "sha256:" + hex.EncodeToString(sum[:])
	}
	for _, d := range c.CalDAV {
		if d.Busy {
			sum := sha256.Sum256([]byte(d.URL + "\n" + d.Username))
			out["caldav:"+d.Name] = "sha256:" + hex.EncodeToString(sum[:])
		}
	}
	if c.Google != nil {
		for _, id := range c.Google.Busy {
			if id == "primary" {
				out["google:"+id] = ""
			} else {
				out["google:"+id] = id
			}
		}
	}
	return out
}

type rawCalendar struct {
	Refresh string      `toml:"refresh"`
	ICS     []rawICS    `toml:"ics"`
	CalDAV  []rawCalDAV `toml:"caldav"`
	Google  *rawGoogle  `toml:"google"`
}

type rawCalDAV struct {
	Name         string `toml:"name"`
	URL          string `toml:"url"`
	Username     string `toml:"username"`
	PasswordFile string `toml:"password_file"`
	PasswordEnv  string `toml:"password_env"`
	Busy         *bool  `toml:"busy"`
	Write        bool   `toml:"write"`
}

type rawICS struct {
	Name string `toml:"name"`
	URL  string `toml:"url"`
}

type rawGoogle struct {
	ClientID         string   `toml:"client_id"`
	ClientSecretFile string   `toml:"client_secret_file"`
	ClientSecretEnv  string   `toml:"client_secret_env"`
	Busy             []string `toml:"busy"`
	Write            *string  `toml:"write"`
}

// parseCalendar validates [calendar] and fills in defaults.
func parseCalendar(rel string, raw rawCalendar) (Calendar, []FieldError) {
	var errs []FieldError
	bad := func(key, msg string) { errs = append(errs, FieldError{File: rel, Key: key, Msg: msg}) }
	c := Calendar{Refresh: DefaultRefresh}
	if s := strings.TrimSpace(raw.Refresh); s != "" {
		d, err := time.ParseDuration(s)
		switch {
		case err != nil:
			bad("calendar.refresh", fmt.Sprintf("invalid duration %q", s))
		case d < MinRefresh:
			bad("calendar.refresh", "must be at least 1m")
		default:
			c.Refresh = d
		}
	}
	seen := map[string]bool{}
	for i, f := range raw.ICS {
		key := fmt.Sprintf("calendar.ics[%d]", i)
		name := strings.TrimSpace(f.Name)
		switch {
		case !validSlug(name):
			bad(key+".name", "must match [a-z0-9][a-z0-9-]*")
		case seen[name]:
			bad(key+".name", fmt.Sprintf("%q is used twice", name))
		}
		seen[name] = true
		u, msg := feedURL(strings.TrimSpace(f.URL))
		if msg != "" {
			bad(key+".url", msg)
		}
		c.ICS = append(c.ICS, ICSFeed{Name: name, URL: u})
	}
	seenDAV := map[string]bool{}
	writers := 0
	for i, r := range raw.CalDAV {
		d, derrs := parseCalDAV(rel, fmt.Sprintf("calendar.caldav[%d]", i), r)
		errs = append(errs, derrs...)
		if seenDAV[d.Name] {
			bad(fmt.Sprintf("calendar.caldav[%d].name", i), fmt.Sprintf("%q is used twice", d.Name))
		}
		seenDAV[d.Name] = true
		if d.Write {
			writers++
			if writers == 2 {
				bad(fmt.Sprintf("calendar.caldav[%d].write", i), "only one CalDAV calendar can have write = true")
			}
		}
		c.CalDAV = append(c.CalDAV, d)
	}
	if raw.Google != nil {
		g, gerrs := parseGoogle(rel, *raw.Google)
		errs = append(errs, gerrs...)
		c.Google = g
	}
	return c, errs
}

func parseGoogle(rel string, raw rawGoogle) (*Google, []FieldError) {
	var errs []FieldError
	bad := func(key, msg string) {
		errs = append(errs, FieldError{File: rel, Key: "calendar.google." + key, Msg: msg})
	}
	g := &Google{
		ClientID:         strings.TrimSpace(raw.ClientID),
		ClientSecretFile: strings.TrimSpace(raw.ClientSecretFile),
		ClientSecretEnv:  strings.TrimSpace(raw.ClientSecretEnv),
		Busy:             raw.Busy,
		Write:            "primary",
	}
	if g.ClientID == "" {
		bad("client_id", "must not be empty")
	} else if hasControl(g.ClientID) {
		bad("client_id", "must be a single line of text")
	}
	if (g.ClientSecretFile == "") == (g.ClientSecretEnv == "") {
		bad("client_secret_file", "set exactly one of client_secret_file and client_secret_env")
	}
	if g.Busy == nil {
		g.Busy = []string{"primary"}
	}
	seen := map[string]bool{}
	for i, id := range g.Busy {
		g.Busy[i] = strings.TrimSpace(id)
		if g.Busy[i] == "" || seen[g.Busy[i]] {
			bad("busy", "calendar ids must be non-empty and listed once")
		}
		seen[g.Busy[i]] = true
	}
	if raw.Write != nil {
		g.Write = strings.TrimSpace(*raw.Write)
	}
	return g, errs
}

func parseCalDAV(rel, key string, raw rawCalDAV) (CalDAV, []FieldError) {
	var errs []FieldError
	bad := func(k, msg string) { errs = append(errs, FieldError{File: rel, Key: key + "." + k, Msg: msg}) }
	d := CalDAV{
		Name:         strings.TrimSpace(raw.Name),
		Username:     strings.TrimSpace(raw.Username),
		PasswordFile: strings.TrimSpace(raw.PasswordFile),
		PasswordEnv:  strings.TrimSpace(raw.PasswordEnv),
		Busy:         raw.Busy == nil || *raw.Busy,
		Write:        raw.Write,
	}
	if !validSlug(d.Name) {
		bad("name", "must match [a-z0-9][a-z0-9-]*")
	}
	u, msg := CalDAVURL(strings.TrimSpace(raw.URL))
	if msg != "" {
		bad("url", msg)
	}
	d.URL = u
	switch {
	case d.Username == "":
		bad("username", "must not be empty")
	case hasControl(d.Username):
		bad("username", "must be a single line of text")
	}
	switch {
	case (d.PasswordFile == "") == (d.PasswordEnv == ""):
		bad("password_file", "set exactly one of password_file and password_env")
	case d.PasswordFile != "" && filepath.IsAbs(d.PasswordFile):
		bad("password_file", `must be relative to the data folder, like "secrets/caldav_password"`)
	}
	if !d.Busy && !d.Write {
		bad("busy", "a CalDAV calendar must be read for busy time, written to, or both")
	}
	return d, errs
}

// CalDAVURL checks a CalDAV calendar address and returns it with a trailing
// slash. It must be https, or http for a local host only (localhost, a
// loopback or private IP address), because the password goes with every
// request.
func CalDAVURL(s string) (string, string) {
	const msg = `must be an https URL, like "https://caldav.icloud.com/"`
	if hasControl(s) {
		return s, "must be a single line of text"
	}
	p, err := url.Parse(s)
	if err != nil || p.Host == "" || p.User != nil || p.RawQuery != "" || p.Fragment != "" {
		return s, msg
	}
	switch strings.ToLower(p.Scheme) {
	case "https":
	case "http":
		if !isLocalHost(p.Hostname()) {
			return s, msg + " (http is only allowed for localhost or a private network address)"
		}
	default:
		return s, msg
	}
	p.Scheme = strings.ToLower(p.Scheme)
	if !strings.HasSuffix(p.Path, "/") {
		p.Path += "/"
		if p.RawPath != "" {
			p.RawPath += "/"
		}
	}
	return p.String(), ""
}

func isLocalHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	a, err := netip.ParseAddr(host)
	return err == nil && (a.IsLoopback() || a.IsPrivate())
}

// feedURL checks an ICS feed address and reads webcal:// as https://.
func feedURL(s string) (string, string) {
	const msg = `must be an http, https or webcal URL, like "https://example.com/cal.ics"`
	if hasControl(s) {
		return s, "must be a single line of text"
	}
	p, err := url.Parse(s)
	if err != nil || p.Host == "" {
		return s, msg
	}
	switch strings.ToLower(p.Scheme) {
	case "http", "https":
	case "webcal":
		p.Scheme = "https"
	default:
		return s, msg
	}
	return p.String(), ""
}
