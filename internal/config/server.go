package config

import (
	"net"
	"net/url"
	"os"
	"strings"
)

// DefaultAddr is the listen address when [server] addr is not set.
const DefaultAddr = "127.0.0.1:8080"

// Environment variables that override [server] in config.toml.
const (
	EnvAddr    = "PENCILED_ADDR"
	EnvBaseURL = "PENCILED_BASE_URL"
)

// parseServer validates [server], applies the PENCILED_ADDR and
// PENCILED_BASE_URL overrides (env beats the file) and fills in defaults.
func parseServer(rel string, raw rawServer) (Server, []FieldError) {
	var errs []FieldError
	s := Server{
		fileAddr:    strings.TrimSpace(raw.Addr),
		fileBaseURL: strings.TrimSpace(raw.BaseURL),
		envAddr:     strings.TrimSpace(os.Getenv(EnvAddr)),
		envBaseURL:  strings.TrimSpace(os.Getenv(EnvBaseURL)),
	}
	s.Addr, s.BaseURL = s.fileAddr, s.fileBaseURL
	addrFile, addrKey := rel, "server.addr"
	if s.envAddr != "" {
		s.Addr, addrFile, addrKey = s.envAddr, "environment", EnvAddr
	}
	baseFile, baseKey := rel, "server.base_url"
	if s.envBaseURL != "" {
		s.BaseURL, baseFile, baseKey = s.envBaseURL, "environment", EnvBaseURL
	}
	if s.Addr == "" {
		s.Addr = DefaultAddr
	}
	_, port, err := net.SplitHostPort(s.Addr)
	if err != nil || port == "" {
		errs = append(errs, FieldError{File: addrFile, Key: addrKey, Msg: `must be host:port, like "127.0.0.1:8080"`})
	}
	if s.BaseURL == "" && err == nil {
		s.derivedBase = defaultBaseURLFor(s.Addr)
		s.BaseURL = s.derivedBase
	}
	if msg := checkBaseURL(s.BaseURL); msg != "" && s.BaseURL != "" {
		errs = append(errs, FieldError{File: baseFile, Key: baseKey, Msg: msg})
	}
	return s, errs
}

// fileValues returns the addr and base_url to write back to config.toml:
// values that came from the environment or a default are not written.
func (s Server) fileValues() (addr, baseURL string) {
	addr, baseURL = s.Addr, s.BaseURL
	if s.envAddr != "" && addr == s.envAddr {
		addr = s.fileAddr
	}
	if (s.envBaseURL != "" && baseURL == s.envBaseURL) || (s.derivedBase != "" && baseURL == s.derivedBase) {
		baseURL = s.fileBaseURL
	}
	return addr, baseURL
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
