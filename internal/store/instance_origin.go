package store

import (
	"net/netip"
	"net/url"
	"strings"
)

// NormalizeOrigin canonicalizes an http(s) origin for comparison: lowercase
// scheme and host, strip default port (:80 for http, :443 for https), and drop
// any trailing slash. Returns "" for empty input.
func NormalizeOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return strings.TrimRight(strings.ToLower(raw), "/")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		// IPv6 literal.
		host = "[" + host + "]"
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}

// IsLocalOrigin reports whether origin points at this machine only:
// localhost (or a *.localhost name), a loopback IP, or an unspecified IP.
// Such an origin, including the built-in default http://127.0.0.1:3003, is
// never recorded as an install's home, so moving to or from one never
// counts as a restore.
func IsLocalOrigin(origin string) bool {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsUnspecified()
}
