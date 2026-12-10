package web

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

const (
	publicRateWindow     = time.Hour
	publicRateSweepLimit = 2000
)

type publicRateEntry struct {
	id uint64
	at time.Time
}

// publicLimiter enforces a per-IP sliding-window rate limit on public booking
// endpoints to prevent email bombing and calendar stuffing.
type publicLimiter struct {
	mu     sync.Mutex
	nextID uint64
	perIP  map[string][]publicRateEntry
}

func newPublicLimiter() *publicLimiter {
	return &publicLimiter{perIP: make(map[string][]publicRateEntry)}
}

func clientKey(r *http.Request, trustedProxies []string) string {
	peer := r.RemoteAddr
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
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

// Reserve atomically checks whether the caller's IP is below limit in the last
// hour and reserves a slot. Callers may invoke refund() if the request does
// not actually consume a booking (e.g. an idempotent replay).
func (pl *publicLimiter) Reserve(r *http.Request, trustedProxies []string, limit int, now time.Time) (allowed bool, retryAfter time.Duration, refund func()) {
	if limit <= 0 {
		return true, 0, func() {}
	}
	ip := clientKey(r, trustedProxies)

	pl.mu.Lock()
	defer pl.mu.Unlock()

	cutoff := now.Add(-publicRateWindow)
	if len(pl.perIP) > publicRateSweepLimit {
		for k, entries := range pl.perIP {
			kept := prunePublicEntries(entries, cutoff)
			if len(kept) == 0 {
				delete(pl.perIP, k)
			} else {
				pl.perIP[k] = kept
			}
		}
	}

	hits := prunePublicEntries(pl.perIP[ip], cutoff)
	if len(hits) >= limit {
		pl.perIP[ip] = hits
		wait := hits[0].at.Add(publicRateWindow).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait, nil
	}

	pl.nextID++
	id := pl.nextID
	pl.perIP[ip] = append(hits, publicRateEntry{id: id, at: now})

	var once sync.Once
	return true, 0, func() {
		once.Do(func() {
			pl.mu.Lock()
			defer pl.mu.Unlock()
			entries := pl.perIP[ip]
			for i, e := range entries {
				if e.id == id {
					entries = append(entries[:i], entries[i+1:]...)
					break
				}
			}
			if len(entries) == 0 {
				delete(pl.perIP, ip)
			} else {
				pl.perIP[ip] = entries
			}
		})
	}
}

func prunePublicEntries(ts []publicRateEntry, cutoff time.Time) []publicRateEntry {
	i := 0
	for i < len(ts) && !ts[i].at.After(cutoff) {
		i++
	}
	if i == 0 {
		return ts
	}
	out := make([]publicRateEntry, len(ts)-i)
	copy(out, ts[i:])
	return out
}
