package admin

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	rateWindow      = 15 * time.Minute
	rateLimitPerIP  = 5
	rateLimitGlobal = 30
	rateSweepLimit  = 1000
)

// rateLimiter tracks failed sign-in attempts in memory: 5 per client address
// and 30 across all addresses in any 15-minute sliding window.
type rateLimiter struct {
	mu     sync.Mutex
	perIP  map[string][]time.Time
	global []time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{perIP: make(map[string][]time.Time)}
}

// clientAddr extracts the IP from r.RemoteAddr without trusting forwarded headers.
func clientAddr(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

// clientKey is the address a sign-in attempt is counted against. It is the
// peer's address, except when the peer is a reverse proxy on this machine or
// a private network (Caddy, cloudflared, a Docker network, as docs/install.md
// sets up): then every visitor would share the proxy's address and five wrong
// passwords from anyone would lock the owner out, so the last address in
// X-Forwarded-For is used, which is the one that proxy itself added. A peer
// on a public address is never a trusted proxy and its header is ignored.
func clientKey(r *http.Request) string {
	peer := clientAddr(r.RemoteAddr)
	ip := net.ParseIP(peer)
	if ip == nil || !(ip.IsLoopback() || ip.IsPrivate()) {
		return peer
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	last := strings.TrimSpace(hops[len(hops)-1])
	if fwd := net.ParseIP(last); fwd != nil {
		return fwd.String()
	}
	return peer
}

// Allow reports whether a sign-in attempt from remoteAddr is permitted at now.
// When denied, retryAfter is how long the caller must wait.
func (rl *rateLimiter) Allow(remoteAddr string, now time.Time) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	cutoff := now.Add(-rateWindow)
	ip := clientAddr(remoteAddr)

	rl.global = pruneTimes(rl.global, cutoff)
	if len(rl.global) >= rateLimitGlobal {
		wait := rl.global[0].Add(rateWindow).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait
	}

	hits := pruneTimes(rl.perIP[ip], cutoff)
	if len(hits) == 0 {
		delete(rl.perIP, ip)
	} else {
		rl.perIP[ip] = hits
	}
	if len(hits) >= rateLimitPerIP {
		wait := hits[0].Add(rateWindow).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait
	}
	return true, 0
}

// RecordFailure records a failed sign-in attempt for remoteAddr at now.
func (rl *rateLimiter) RecordFailure(remoteAddr string, now time.Time) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	cutoff := now.Add(-rateWindow)
	if len(rl.perIP) > rateSweepLimit {
		for k, ts := range rl.perIP {
			kept := pruneTimes(ts, cutoff)
			if len(kept) == 0 {
				delete(rl.perIP, k)
			} else {
				rl.perIP[k] = kept
			}
		}
	}
	ip := clientAddr(remoteAddr)
	rl.global = append(pruneTimes(rl.global, cutoff), now)
	rl.perIP[ip] = append(pruneTimes(rl.perIP[ip], cutoff), now)
}

func pruneTimes(ts []time.Time, cutoff time.Time) []time.Time {
	i := 0
	for i < len(ts) && !ts[i].After(cutoff) {
		i++
	}
	if i == 0 {
		return ts
	}
	out := make([]time.Time, len(ts)-i)
	copy(out, ts[i:])
	return out
}
