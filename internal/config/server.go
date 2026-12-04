package config

import (
	"net"
	"net/url"
	"strings"
)

// DefaultAddr is the listen address when [server] addr is not set.
const DefaultAddr = "127.0.0.1:8080"

// parseServer validates [server] and fills in defaults.
func parseServer(rel string, raw rawServer) (Server, []FieldError) {
	var errs []FieldError
	s := Server{
		Addr:    strings.TrimSpace(raw.Addr),
		BaseURL: strings.TrimSpace(raw.BaseURL),
	}
	if s.Addr == "" {
		s.Addr = DefaultAddr
	}
	host, port, err := net.SplitHostPort(s.Addr)
	if err != nil || port == "" {
		errs = append(errs, FieldError{File: rel, Key: "server.addr", Msg: `must be host:port, like "127.0.0.1:8080"`})
	}
	if s.BaseURL == "" && err == nil {
		if host == "" || host == "0.0.0.0" || host == "::" {
			host = "localhost"
		}
		s.BaseURL = "http://" + net.JoinHostPort(host, port)
	}
	if msg := checkBaseURL(s.BaseURL); msg != "" && s.BaseURL != "" {
		errs = append(errs, FieldError{File: rel, Key: "server.base_url", Msg: msg})
	}
	return s, errs
}

// checkBaseURL returns why u is not an absolute http(s) URL without a
// trailing slash, query or fragment, or "" when it is fine.
func checkBaseURL(u string) string {
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" || p.User != nil {
		return `must be an absolute http or https URL, like "https://book.example.com"`
	}
	if strings.HasSuffix(u, "/") {
		return "must not end with a slash"
	}
	if p.RawQuery != "" || p.Fragment != "" || strings.ContainsAny(u, "?#") {
		return "must not have a query or fragment"
	}
	return ""
}
