package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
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
	Google  *Google // nil when there is no [calendar.google]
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
// each feed, then "google:<calendar id>" for each Google busy calendar.
func (c Calendar) Sources() []string {
	var out []string
	for _, f := range c.ICS {
		out = append(out, "ics:"+f.Name)
	}
	if c.Google != nil {
		for _, id := range c.Google.Busy {
			out = append(out, "google:"+id)
		}
	}
	return out
}

// Origins says what each source in Sources is read from, by source name: a
// hash of an ICS feed's URL (the URL itself is a secret), and "" for a
// Google calendar, whose id is already in its name. Busy time cached under
// a different origin belongs to some other calendar and must not be used.
func (c Calendar) Origins() map[string]string {
	out := map[string]string{}
	for _, f := range c.ICS {
		sum := sha256.Sum256([]byte(f.URL))
		out["ics:"+f.Name] = "sha256:" + hex.EncodeToString(sum[:])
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
	Refresh string     `toml:"refresh"`
	ICS     []rawICS   `toml:"ics"`
	Google  *rawGoogle `toml:"google"`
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
