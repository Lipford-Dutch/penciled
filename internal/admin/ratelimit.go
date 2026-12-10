package admin

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

const (
	rateWindow     = 15 * time.Minute
	rateLimitPerIP = 5
	rateSweepLimit = 1000
)

type rateEntry struct {
	id uint64
	at time.Time
}

// rateLimiter tracks sign-in and setup attempts per client address in memory:
// at most 5 attempts per IP in any 15-minute sliding window. Attempts are
// reserved atomically before PBKDF2 runs and refunded on success, so parallel
// requests cannot bypass the limit and failures from other IPs never lock out
// the owner's IP.
type rateLimiter struct {
	mu     sync.Mutex
	nextID uint64
	perIP  map[string][]rateEntry
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{perIP: make(map[string][]rateEntry)}
}

// clientAddr extracts the IP from r.RemoteAddr without trusting forwarded headers.
func clientAddr(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

// clientKeyFor is the address an attempt is counted against. It is the peer's
// address unless the peer is a trusted proxy (loopback or explicitly listed in
// [server] trusted_proxies / PENCILED_TRUSTED_PROXIES), in which case the last
// valid IP in X-Forwarded-For is used.
func clientKeyFor(r *http.Request, trustedProxies []string) string {
	peer := clientAddr(r.RemoteAddr)
	if !config.IsTrustedProxy(peer, trustedProxies) {
		return peer
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	last := strings.TrimSpace(hops[len(hops)-1])
	if fwd := net.ParseIP(last); fwd != nil {
		return fwd.String()
	}
	return peer
}

// Reserve atomically checks whether remoteAddr is under the per-IP limit at
// now and reserves one slot before expensive password verification runs.
// Callers must invoke refund() if authentication succeeds; on failure, the
// reservation stays counted.
func (rl *rateLimiter) Reserve(remoteAddr string, now time.Time) (allowed bool, retryAfter time.Duration, refund func()) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	cutoff := now.Add(-rateWindow)
	if len(rl.perIP) > rateSweepLimit {
		for k, entries := range rl.perIP {
			kept := pruneEntries(entries, cutoff)
			if len(kept) == 0 {
				delete(rl.perIP, k)
			} else {
				rl.perIP[k] = kept
			}
		}
	}

	ip := clientAddr(remoteAddr)
	hits := pruneEntries(rl.perIP[ip], cutoff)
	if len(hits) >= rateLimitPerIP {
		rl.perIP[ip] = hits
		wait := hits[0].at.Add(rateWindow).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait, nil
	}

	rl.nextID++
	id := rl.nextID
	rl.perIP[ip] = append(hits, rateEntry{id: id, at: now})

	var once sync.Once
	return true, 0, func() {
		once.Do(func() {
			rl.mu.Lock()
			defer rl.mu.Unlock()
			entries := rl.perIP[ip]
			for i, e := range entries {
				if e.id == id {
					entries = append(entries[:i], entries[i+1:]...)
					break
				}
			}
			if len(entries) == 0 {
				delete(rl.perIP, ip)
			} else {
				rl.perIP[ip] = entries
			}
		})
	}
}

// RecordFailure records a failed attempt for remoteAddr at now.
func (rl *rateLimiter) RecordFailure(remoteAddr string, now time.Time) {
	_, _, _ = rl.Reserve(remoteAddr, now)
}

func pruneEntries(ts []rateEntry, cutoff time.Time) []rateEntry {
	i := 0
	for i < len(ts) && !ts[i].at.After(cutoff) {
		i++
	}
	if i == 0 {
		return ts
	}
	out := make([]rateEntry, len(ts)-i)
	copy(out, ts[i:])
	return out
}
