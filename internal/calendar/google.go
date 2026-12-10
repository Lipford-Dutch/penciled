package calendar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"golang.org/x/oauth2"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// Endpoints are the Google addresses penciled talks to. Tests point them at
// a local fake.
type Endpoints struct {
	AuthURL  string
	TokenURL string
	APIBase  string // Calendar API v3 root, without a trailing slash
}

// GoogleEndpoints are Google's real endpoints.
var GoogleEndpoints = Endpoints{
	AuthURL:  "https://accounts.google.com/o/oauth2/auth",
	TokenURL: "https://oauth2.googleapis.com/token",
	APIBase:  "https://www.googleapis.com/calendar/v3",
}

// Scopes: read and write events on every calendar the owner can see (busy
// time and write-back), and list the calendars so `connect google` can show
// their ids. See docs/google-calendar.md for why these two.
var Scopes = []string{
	"https://www.googleapis.com/auth/calendar.events",
	"https://www.googleapis.com/auth/calendar.calendarlist.readonly",
}

// OAuthConfig is the OAuth client for g's client id and secret.
func OAuthConfig(g *config.Google, secret string, ep Endpoints, redirect string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     g.ClientID,
		ClientSecret: secret,
		Endpoint:     oauth2.Endpoint{AuthURL: ep.AuthURL, TokenURL: ep.TokenURL, AuthStyle: oauth2.AuthStyleInParams},
		RedirectURL:  redirect,
		Scopes:       Scopes,
	}
}

// Google is a signed-in Calendar API client.
type Google struct {
	api    string
	client *http.Client
	// fresh returns a client that gets a new access token from the stored
	// refresh token before its first request.
	fresh func() *http.Client
}

// OpenGoogle signs in with the stored token, refreshing it (and saving the
// refreshed token) as needed.
func OpenGoogle(dataDir string, g *config.Google, ep Endpoints) (*Google, error) {
	secret, err := g.ClientSecret(dataDir)
	if err != nil {
		return nil, fmt.Errorf("calendar.google: %w", err)
	}
	tok, err := loadToken(dataDir)
	if err != nil {
		return nil, err
	}
	base := &http.Client{Timeout: googleTimeout}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, base)
	conf := OAuthConfig(g, secret, ep, "")
	client := func(tok *oauth2.Token) *http.Client {
		src := &savingSource{src: conf.TokenSource(ctx, tok), dataDir: dataDir, last: tok.AccessToken}
		return &http.Client{
			Timeout:   googleTimeout,
			Transport: &oauth2.Transport{Source: oauth2.ReuseTokenSource(nil, src)},
		}
	}
	return &Google{
		api:    ep.APIBase,
		client: client(tok),
		// Without an access token the source must refresh first.
		fresh: func() *http.Client { return client(&oauth2.Token{RefreshToken: tok.RefreshToken}) },
	}, nil
}

// apiError is a non-2xx answer from the Calendar API.
type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("google calendar: HTTP %d", e.Status)
	}
	return fmt.Sprintf("google calendar: HTTP %d: %s", e.Status, e.Message)
}

// statusIs reports whether err is an API answer with one of the codes.
func statusIs(err error, codes ...int) bool {
	var ae *apiError
	if !errors.As(err, &ae) {
		return false
	}
	for _, c := range codes {
		if ae.Status == c {
			return true
		}
	}
	return false
}

// do sends one request to path (below the API root) and decodes a JSON
// answer into out when out is not nil.
//
// Google answers 401 when the access token is no longer good, which is how
// access removed by the owner shows while the stored access token has not
// yet run out. The call is then tried once more with a new access token; if
// the refresh token is refused, or the answer is 401 again, the owner has to
// sign in again and the error is ErrSignInExpired.
func (g *Google) do(ctx context.Context, method, path string, q url.Values, in, out any) error {
	err := g.send(ctx, method, path, q, in, out)
	if !statusIs(err, http.StatusUnauthorized) || g.fresh == nil {
		return err
	}
	g.client = g.fresh()
	if err = g.send(ctx, method, path, q, in, out); statusIs(err, http.StatusUnauthorized) {
		return ErrSignInExpired
	}
	return err
}

func (g *Google) send(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	u := g.api + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrSignInExpired) {
			return ErrSignInExpired
		}
		return plainHTTPError(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes))
	if err != nil {
		return plainHTTPError(err)
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return &apiError{Status: resp.StatusCode, Message: e.Error.Message}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// CalendarInfo is one entry of the owner's calendar list.
type CalendarInfo struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
	Primary bool   `json:"primary"`
}

// CalendarID returns the canonical Google calendar id for calID (resolving
// aliases like "primary" to the account's real calendar id).
func (g *Google) CalendarID(ctx context.Context, calID string) (string, error) {
	if calID != "primary" {
		return calID, nil
	}
	var resp struct {
		ID string `json:"id"`
	}
	if err := g.do(ctx, http.MethodGet, "/calendars/"+url.PathEscape(calID), nil, nil, &resp); err != nil {
		return "", err
	}
	if resp.ID == "" {
		return calID, nil
	}
	return resp.ID, nil
}

// Calendars lists the calendars the signed-in account can see.
func (g *Google) Calendars(ctx context.Context) ([]CalendarInfo, error) {
	var out []CalendarInfo
	q := url.Values{}
	for page := 0; page < maxPages; page++ {
		var resp struct {
			Items         []CalendarInfo `json:"items"`
			NextPageToken string         `json:"nextPageToken"`
		}
		if err := g.do(ctx, http.MethodGet, "/users/me/calendarList", q, nil, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Items...)
		if resp.NextPageToken == "" {
			return out, nil
		}
		q.Set("pageToken", resp.NextPageToken)
	}
	return nil, fmt.Errorf("google calendar: more than %d pages of calendars", maxPages)
}
