package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"
)

// DefaultAddr is the listen address when [server] addr is not set.
const DefaultAddr = "127.0.0.1:8080"

// parseServer validates [server] and fills in defaults.
func parseServer(rel string, raw rawServer) (Server, []FieldError) {
	var errs []FieldError
	s := Server{
		Addr:               strings.TrimSpace(raw.Addr),
		BaseURL:            strings.TrimSpace(raw.BaseURL),
		DaySheetSecretFile: strings.TrimSpace(raw.DaySheetSecretFile),
		DaySheetSecretEnv:  strings.TrimSpace(raw.DaySheetSecretEnv),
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
	switch {
	case s.DaySheetSecretFile != "" && s.DaySheetSecretEnv != "":
		errs = append(errs, FieldError{File: rel, Key: "server.day_sheet_secret_file", Msg: "set only one of day_sheet_secret_file and day_sheet_secret_env"})
	case filepath.IsAbs(s.DaySheetSecretFile):
		errs = append(errs, FieldError{File: rel, Key: "server.day_sheet_secret_file", Msg: `must be relative to the data folder, like "secrets/day_sheet"`})
	}
	return s, errs
}

// MinDaySheetSecret is the shortest day sheet secret accepted.
const MinDaySheetSecret = 24

// ErrNoDaySheet means the day sheet page has no secret configured.
var ErrNoDaySheet = errors.New("the day sheet page is off: set [server] day_sheet_secret_file or day_sheet_secret_env")

// DaySheetSecret resolves the day sheet page's secret. It returns
// ErrNoDaySheet when none is configured, and an error when it is shorter
// than MinDaySheetSecret.
func (s Server) DaySheetSecret(dataDir string) (string, error) {
	if s.DaySheetSecretFile == "" && s.DaySheetSecretEnv == "" {
		return "", ErrNoDaySheet
	}
	v, err := Secret(dataDir, "day_sheet_secret", s.DaySheetSecretFile, s.DaySheetSecretEnv)
	if err != nil {
		return "", err
	}
	if len(v) < MinDaySheetSecret {
		return "", fmt.Errorf("day_sheet_secret: must be at least %d characters", MinDaySheetSecret)
	}
	return v, nil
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
