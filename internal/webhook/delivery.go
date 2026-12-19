// Package webhook delivers the durable outbox using Standard Webhooks 1.0.
package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

func signature(secret, id, stamp, body string) (string, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil || len(key) == 0 {
		return "", errors.New("invalid signing key")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + stamp + "." + body))
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

var errBlocked = errors.New("blocked webhook destination")

func allowed(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if ip.IsPrivate() || ip.IsLoopback() {
		return os.Getenv("PENCILED_ALLOW_LOCAL_WEBHOOKS") == "1" && ip.String() != "fd00:ec2::254"
	}
	if !ip.IsGlobalUnicast() {
		return false
	}
	for _, prefix := range []string{"0.0.0.0/8", "100.64.0.0/10", "168.63.129.16/32", "198.18.0.0/15", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "::/96"} {
		if netip.MustParsePrefix(prefix).Contains(ip) {
			return false
		}
	}
	return true
}

func ValidURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(raw) > 2048 {
		return false
	}
	local := os.Getenv("PENCILED_ALLOW_LOCAL_WEBHOOKS") == "1"
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return false
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		return allowed(ip)
	}
	return local || !strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), "localhost")
}

// Check the actual socket peer after DNS resolution. Never use proxies or
// forward signed bodies across redirects.
func client() *http.Client {
	dialer := net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		peer, err := netip.ParseAddrPort(address)
		if err != nil || !allowed(peer.Addr()) {
			return errBlocked
		}
		return nil
	}}
	return &http.Client{
		Timeout:       10 * time.Second,
		Transport:     &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func send(ctx context.Context, c *http.Client, j store.WebhookJob, now time.Time) (int, string) {
	if !ValidURL(j.URL) {
		return 0, "Blocked URL"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", j.URL, strings.NewReader(j.Body))
	if err != nil {
		return 0, "Invalid URL"
	}
	stamp := strconv.FormatInt(now.Unix(), 10)
	sig, err := signature(j.Secret, j.EventID, stamp, j.Body)
	if err != nil {
		return 0, "Invalid signing key"
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("webhook-id", j.EventID)
	req.Header.Set("webhook-timestamp", stamp)
	req.Header.Set("webhook-signature", sig)
	resp, err := c.Do(req)
	if errors.Is(err, errBlocked) {
		return 0, "Blocked address"
	}
	if err != nil {
		return 0, "Request failed"
	}
	resp.Body.Close()
	return resp.StatusCode, ""
}

func deliver(ctx context.Context, s *store.Store, c *http.Client) (bool, error) {
	j, err := s.ClaimWebhook(ctx, time.Now())
	if err != nil || j.ID == 0 {
		return false, err
	}
	if paused, err := s.IsOutboundPaused(ctx); err != nil || paused {
		return false, err
	}
	code, reason := send(ctx, c, j, time.Now())
	return true, s.FinishWebhook(ctx, j, code, reason, time.Now())
}

// Start runs a bounded pool independent of mail and calendar delivery.
func Start(parent context.Context, s *store.Store) func() {
	ctx, cancel := context.WithCancel(parent)
	c := client()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for ctx.Err() == nil {
				sent, err := deliver(ctx, s, c)
				if err != nil && ctx.Err() == nil {
					log.Printf("penciled: webhook outbox: %v", err)
				}
				if !sent || err != nil {
					select {
					case <-ctx.Done():
						return
					case <-time.After(2 * time.Second):
					}
				}
			}
		})
	}
	return func() { cancel(); wg.Wait() }
}
