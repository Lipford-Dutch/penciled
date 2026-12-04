package fakegoogle

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
)

// authorize stands in for the consent screen: it checks the request the
// way Google would for a desktop client and redirects straight back with a
// code, as if the owner had clicked Allow.
func (f *Fake) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirect := q.Get("redirect_uri")
	switch {
	case q.Get("client_id") != f.ClientID:
		http.Error(w, "invalid_client", http.StatusBadRequest)
		return
	case !strings.HasPrefix(redirect, "http://127.0.0.1:"):
		http.Error(w, "redirect_uri must be a loopback address", http.StatusBadRequest)
		return
	case q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "":
		http.Error(w, "PKCE with S256 is required", http.StatusBadRequest)
		return
	case q.Get("access_type") != "offline" || q.Get("state") == "":
		http.Error(w, "access_type=offline and state are required", http.StatusBadRequest)
		return
	}
	code := newID()
	f.mu.Lock()
	f.codes[code] = grant{challenge: q.Get("code_challenge"), redirect: redirect}
	f.scope = q.Get("scope")
	f.mu.Unlock()
	back := redirect + "?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
	http.Redirect(w, r, back, http.StatusFound)
}

// token exchanges an authorization code (checking the PKCE verifier) or a
// refresh token for an access token.
func (f *Fake) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	if r.Form.Get("client_id") != f.ClientID || r.Form.Get("client_secret") != f.ClientSecret {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	resp := map[string]any{"token_type": "Bearer", "expires_in": 3600}
	switch r.Form.Get("grant_type") {
	case "authorization_code":
		g, ok := f.codes[r.Form.Get("code")]
		delete(f.codes, r.Form.Get("code"))
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || g.challenge != base64.RawURLEncoding.EncodeToString(sum[:]) || g.redirect != r.Form.Get("redirect_uri") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		rt := "refresh-" + newID()
		f.refresh[rt] = true
		resp["refresh_token"] = rt
	case "refresh_token":
		if !f.refresh[r.Form.Get("refresh_token")] {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "invalid_grant", "error_description": "Token has been expired or revoked."})
			return
		}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	at := "access-" + newID()
	f.access[at] = true
	resp["access_token"] = at
	writeJSON(w, http.StatusOK, resp)
}

// api wraps a Calendar API handler with the bearer-token check, the request
// log and injected failures.
func (f *Fake) api(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r.Method+" "+r.URL.Path)
		authed := f.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		fail := f.failNext > 0
		if fail {
			f.failNext--
		}
		f.mu.Unlock()
		switch {
		case !authed:
			apiError(w, http.StatusUnauthorized, "Invalid Credentials")
		case fail:
			apiError(w, http.StatusInternalServerError, "Backend Error")
		default:
			h(w, r)
		}
	}
}
