package calendar

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
)

// Limits on reading an ICS feed.
const (
	maxFeedBytes  = 10 << 20
	maxRedirects  = 5
	feedTimeout   = 30 * time.Second
	googleTimeout = 20 * time.Second
)

// EnvAllowLocalFeeds opts in to fetching ICS feeds from loopback or private
// network addresses (used by local test harnesses and self-hosted LAN feeds).
const EnvAllowLocalFeeds = "PENCILED_ALLOW_LOCAL_FEEDS"

// ErrBlockedAddress is returned when an ICS feed URL or redirect resolves to a
// blocked IP address (loopback, link-local/metadata, multicast, or private).
var ErrBlockedAddress = errors.New("feed address is not allowed")

// NewFeedClient returns the HTTP client used for ICS feeds: a whole-request
// timeout, at most five http/https redirects, and DialContext Control IP
// validation blocking loopback, link-local/metadata, multicast, unspecified,
// and private addresses (unless PENCILED_ALLOW_LOCAL_FEEDS=1 is set).
func NewFeedClient(timeout time.Duration) *http.Client {
	allowLocal := os.Getenv(EnvAllowLocalFeeds) == "1"
	return NewFeedClientWithOptions(timeout, allowLocal)
}

// NewFeedClientWithOptions returns a feed HTTP client with explicit control
// over whether local/private IP addresses are permitted.
func NewFeedClientWithOptions(timeout time.Duration, allowLocal bool) *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	if !allowLocal {
		dialer.Control = validateFeedPeer
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("more than %d redirects", maxRedirects)
			}
			scheme := strings.ToLower(req.URL.Scheme)
			if scheme != "http" && scheme != "https" {
				return fmt.Errorf("redirect to disallowed scheme %q", req.URL.Scheme)
			}
			return nil
		},
	}
}

// validateFeedPeer rejects connections to non-global IP addresses before the
// socket connects (preventing DNS-rebinding and redirect SSRF to metadata or
// internal services).
func validateFeedPeer(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrBlockedAddress
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return ErrBlockedAddress
	}
	addr = addr.Unmap()
	if isBlockedFeedIP(addr) {
		return ErrBlockedAddress
	}
	return nil
}

func isBlockedFeedIP(addr netip.Addr) bool {
	return addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsPrivate()
}

// fetchFeed GETs an ICS feed and returns its body, at most 10 MB. Errors
// never repeat the URL, which for a private feed is itself a secret.
func fetchFeed(ctx context.Context, client *http.Client, feedURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, errors.New("invalid feed URL")
	}
	scheme := strings.ToLower(req.URL.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, errors.New("invalid feed URL scheme")
	}
	req.Header.Set("Accept", "text/calendar")
	req.Header.Set("User-Agent", "penciled")
	resp, err := client.Do(req)
	if err != nil {
		return nil, plainHTTPError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feed answered %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes+1))
	if err != nil {
		return nil, plainHTTPError(err)
	}
	if len(body) > maxFeedBytes {
		return nil, fmt.Errorf("feed is larger than %d MB", maxFeedBytes>>20)
	}
	return body, nil
}

// plainHTTPError drops the method and URL that net/http puts in its errors.
func plainHTTPError(err error) error {
	var te interface{ Timeout() bool }
	if errors.As(err, &te) && te.Timeout() {
		return errors.New("no answer before the timeout")
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
