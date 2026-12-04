package calendar

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Limits on reading an ICS feed.
const (
	maxFeedBytes  = 10 << 20
	maxRedirects  = 5
	feedTimeout   = 30 * time.Second
	googleTimeout = 20 * time.Second
)

// NewFeedClient returns the HTTP client used for ICS feeds: a whole-request
// timeout and at most five redirects.
func NewFeedClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("more than %d redirects", maxRedirects)
			}
			return nil
		},
	}
}

// fetchFeed GETs an ICS feed and returns its body, at most 10 MB. Errors
// never repeat the URL, which for a private feed is itself a secret.
func fetchFeed(ctx context.Context, client *http.Client, feedURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, errors.New("invalid feed URL")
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
