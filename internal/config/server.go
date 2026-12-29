package config

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// DefaultAddr is the listen address when [server] addr is not set.
const DefaultAddr = "127.0.0.1:3003"

// Default public booking limits when not set in [server].
const (
	DefaultMaxBookingsPerIP         = 5
	DefaultMaxUpcomingPerEmail      = 3
	DefaultMaxReschedulesPerBooking = 5
)

// Environment variables that override [server] in config.toml.
const (
	EnvAddr           = "PENCILED_ADDR"
	EnvBaseURL        = "PENCILED_BASE_URL"
	EnvTrustedProxies = "PENCILED_TRUSTED_PROXIES"
	EnvAgentDiscovery = "PENCILED_AGENT_DISCOVERY"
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
		errs = append(errs, FieldError{File: addrFile, Key: addrKey, Msg: `must be host:port, like "127.0.0.1:3003"`})
	}
	if s.BaseURL == "" && err == nil {
		s.derivedBase = defaultBaseURLFor(s.Addr)
		s.BaseURL = s.derivedBase
	}
	if msg := checkBaseURL(s.BaseURL); msg != "" && s.BaseURL != "" {
		errs = append(errs, FieldError{File: baseFile, Key: baseKey, Msg: msg})
	}
	for i, entry := range raw.TrustedProxies {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			errs = append(errs, FieldError{File: rel, Key: fmt.Sprintf("server.trusted_proxies[%d]", i), Msg: "must not be empty"})
			continue
		}
		if _, err := parseProxyEntry(entry); err != nil {
			errs = append(errs, FieldError{File: rel, Key: fmt.Sprintf("server.trusted_proxies[%d]", i), Msg: "must be an IP address or CIDR like 172.17.0.0/16"})
			continue
		}
		s.TrustedProxies = append(s.TrustedProxies, entry)
	}
	s.MaxBookingsPerIP = DefaultMaxBookingsPerIP
	if raw.MaxBookingsPerIP != nil {
		s.hasMaxBookingsPerIP = true
		if *raw.MaxBookingsPerIP < 0 {
			errs = append(errs, FieldError{File: rel, Key: "server.max_bookings_per_ip", Msg: "must be 0 or greater"})
		} else {
			s.MaxBookingsPerIP = *raw.MaxBookingsPerIP
		}
	}
	s.MaxUpcomingPerEmail = DefaultMaxUpcomingPerEmail
	if raw.MaxUpcomingPerEmail != nil {
		s.hasMaxUpcomingPerEmail = true
		if *raw.MaxUpcomingPerEmail < 0 {
			errs = append(errs, FieldError{File: rel, Key: "server.max_upcoming_per_email", Msg: "must be 0 or greater"})
		} else {
			s.MaxUpcomingPerEmail = *raw.MaxUpcomingPerEmail
		}
	}
	s.MaxReschedulesPerBooking = DefaultMaxReschedulesPerBooking
	if raw.MaxReschedulesPerBooking != nil {
		s.hasMaxReschedulesPerBook = true
		if *raw.MaxReschedulesPerBooking < 0 {
			errs = append(errs, FieldError{File: rel, Key: "server.max_reschedules_per_booking", Msg: "must be 0 or greater"})
		} else {
			s.MaxReschedulesPerBooking = *raw.MaxReschedulesPerBooking
		}
	}
	s.AgentDiscovery = true
	if raw.AgentDiscovery != nil {
		v := *raw.AgentDiscovery
		s.fileAgentDiscovery = &v
		s.hasAgentDiscovery = true
		s.AgentDiscovery = v
	}
	if env := strings.TrimSpace(os.Getenv(EnvAgentDiscovery)); env != "" {
		s.envAgentDiscovery = true
		switch strings.ToLower(env) {
		case "1", "true", "yes", "on":
			s.AgentDiscovery = true
		case "0", "false", "no", "off":
			s.AgentDiscovery = false
		default:
			errs = append(errs, FieldError{File: "environment", Key: EnvAgentDiscovery, Msg: `must be true or false`})
		}
	}
	return s, errs
}

// SetAgentDiscovery sets whether public zero-PII agent discovery endpoints
// (/llms.txt and /.well-known/penciled.json) are served, and marks the value
// to be written to config.toml when it differs from the default (true).
func (s *Server) SetAgentDiscovery(enabled bool) {
	s.hasAgentDiscovery = s.hasAgentDiscovery || !enabled
	s.AgentDiscovery = enabled
	s.envAgentDiscovery = false
}

// SetLimits sets the public booking limits (0 turns one off) so that saving
// the config writes each one that is not the default, or that the file had.
func (s *Server) SetLimits(perIP, perEmail, reschedules int) {
	s.hasMaxBookingsPerIP = s.hasMaxBookingsPerIP || perIP != DefaultMaxBookingsPerIP
	s.hasMaxUpcomingPerEmail = s.hasMaxUpcomingPerEmail || perEmail != DefaultMaxUpcomingPerEmail
	s.hasMaxReschedulesPerBook = s.hasMaxReschedulesPerBook || reschedules != DefaultMaxReschedulesPerBooking
	s.MaxBookingsPerIP, s.MaxUpcomingPerEmail, s.MaxReschedulesPerBooking = perIP, perEmail, reschedules
}

func parseProxyEntry(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		return netip.ParsePrefix(s)
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()), nil
}

// ClientIP is the address used for rate limits. Only a trusted peer may
// supply the last entry in X-Forwarded-For. An invalid entry uses the peer.
func ClientIP(remoteAddr string, forwardedFor, trustedProxies []string) string {
	peer := remoteAddr
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	if !IsTrustedProxy(peer, trustedProxies) {
		return peer
	}
	hops := strings.Split(strings.Join(forwardedFor, ","), ",")
	last := strings.TrimSpace(hops[len(hops)-1])
	if fwd := net.ParseIP(last); fwd != nil {
		return fwd.String()
	}
	return peer
}

// IsTrustedProxy reports whether peerIP is allowed to supply X-Forwarded-For.
// Loopback peers are always trusted (local reverse proxy like Caddy or
// cloudflared on the same host). Other peers are trusted only if they match
// an entry in trusted (from [server] trusted_proxies) or PENCILED_TRUSTED_PROXIES.
func IsTrustedProxy(peerIP string, trusted []string) bool {
	addr, err := netip.ParseAddr(peerIP)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return true
	}
	for _, entry := range trusted {
		if p, err := parseProxyEntry(strings.TrimSpace(entry)); err == nil && p.Contains(addr) {
			return true
		}
	}
	if env := strings.TrimSpace(os.Getenv(EnvTrustedProxies)); env != "" {
		for _, entry := range strings.Split(env, ",") {
			if p, err := parseProxyEntry(strings.TrimSpace(entry)); err == nil && p.Contains(addr) {
				return true
			}
		}
	}
	return false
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

// checkBaseURL returns why u is not an origin-only absolute http(s) URL
// (scheme, host, optional port; no credentials, path, trailing slash, query,
// or fragment), or "" when it is fine.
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
	if p.Path != "" || p.RawPath != "" || p.Opaque != "" {
		return `must be an origin without a path, like "https://book.example.com"`
	}
	return ""
}

// listenAddrs maps a data folder to the address `penciled serve` is
// listening on for it, so that a base_url derived from the listen address
// follows --addr and not just [server] addr.
var listenAddrs sync.Map

func listenKey(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return filepath.Clean(dir)
}

// SetListenAddr records that this process serves dir on addr (host:port).
// While set, a config with no base_url (in the file or PENCILED_BASE_URL)
// derives its public address from addr. The returned func removes it.
func SetListenAddr(dir, addr string) (undo func()) {
	key := listenKey(dir)
	listenAddrs.Store(key, addr)
	return func() { listenAddrs.CompareAndDelete(key, addr) }
}

// applyListenAddr re-derives BaseURL from the address serve listens on, when
// BaseURL was derived in the first place.
func (s *Server) applyListenAddr(dir string) {
	if s.derivedBase == "" || s.BaseURL != s.derivedBase {
		return
	}
	v, ok := listenAddrs.Load(listenKey(dir))
	if !ok {
		return
	}
	if base := defaultBaseURLFor(v.(string)); base != "" {
		s.derivedBase, s.BaseURL = base, base
	}
}
