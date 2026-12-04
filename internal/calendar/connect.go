package calendar

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"golang.org/x/oauth2"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// ConnectTimeout is how long `connect google` waits for the browser.
const ConnectTimeout = 5 * time.Minute

// Connect runs Google's desktop sign-in: it listens on a random port of
// 127.0.0.1, prints the consent address (and calls open with it, to start
// a browser), takes the code Google redirects back with, checks the state,
// exchanges the code with its PKCE verifier and saves the token.
func Connect(ctx context.Context, dataDir string, g *config.Google, ep Endpoints, out io.Writer, open func(string)) error {
	secret, err := g.ClientSecret(dataDir)
	if err != nil {
		return fmt.Errorf("calendar.google: %w", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	conf := OAuthConfig(g, secret, ep, "http://"+ln.Addr().String()+"/")
	state, err := randomState()
	if err != nil {
		ln.Close()
		return err
	}
	verifier := oauth2.GenerateVerifier()
	authURL := conf.AuthCodeURL(state, oauth2.AccessTypeOffline,
		oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "consent"))

	codes := make(chan result, 1)
	srv := &http.Server{Handler: callback(state, codes), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	fmt.Fprintf(out, "Sign in to Google in a browser on this machine:\n\n  %s\n\nWaiting for Google (up to %v)...\n", authURL, ConnectTimeout)
	if open != nil {
		go open(authURL)
	}
	var code string
	select {
	case r := <-codes:
		if r.err != nil {
			return r.err
		}
		code = r.code
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(ConnectTimeout):
		return errors.New("no answer from the browser in time; run `penciled connect google` again")
	}
	hctx := context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: googleTimeout})
	tok, err := conf.Exchange(hctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) {
			return fmt.Errorf("google refused the sign-in: %s %s", re.ErrorCode, re.ErrorDescription)
		}
		return plainHTTPError(err)
	}
	if tok.RefreshToken == "" {
		return errors.New("google sent no refresh token; remove penciled under https://myaccount.google.com/permissions and connect again")
	}
	return SaveToken(dataDir, tok)
}

type result struct {
	code string
	err  error
}

// callback handles Google's redirect back to the loopback address. Only
// the first answer counts.
func callback(state string, codes chan<- result) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		var res result
		switch {
		case q.Get("state") != state:
			res.err = errors.New("the sign-in answer did not match this request (state mismatch); try again")
		case q.Get("error") != "":
			res.err = fmt.Errorf("google sign-in was not completed: %s", q.Get("error"))
		case q.Get("code") == "":
			res.err = errors.New("google sent no authorization code")
		default:
			res.code = q.Get("code")
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if res.err != nil {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, "penciled: %v\n", res.err)
		} else {
			fmt.Fprintln(w, "penciled: signed in. You can close this tab and go back to the terminal.")
		}
		select {
		case codes <- res:
		default:
		}
	})
}

func randomState() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
