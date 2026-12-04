package admin

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
)

const preSessionCookieName = "penciled_pre"

// sessionCSRFToken returns the CSRF token bound to a live session.
func sessionCSRFToken(sessionToken string) string {
	mac := hmac.New(sha256.New, []byte(sessionToken))
	mac.Write([]byte("penciled-admin-csrf-v1"))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// verifySessionCSRF checks got against the expected session-bound CSRF token
// in constant time.
func verifySessionCSRF(sessionToken, got string) bool {
	if sessionToken == "" || got == "" {
		return false
	}
	want := sessionCSRFToken(sessionToken)
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// ensurePreCSRF returns the pre-session CSRF token for sign-in and setup
// forms, setting an HttpOnly cookie if one is not already present.
func ensurePreCSRF(w http.ResponseWriter, r *http.Request, secure bool) (string, error) {
	if c, err := r.Cookie(preSessionCookieName); err == nil && len(c.Value) >= 32 {
		return preCSRFToken(c.Value), nil
	}
	raw, err := randomToken(32)
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     preSessionCookieName,
		Value:    raw,
		Path:     "/admin",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   3600,
	})
	return preCSRFToken(raw), nil
}

func preCSRFToken(raw string) string {
	mac := hmac.New(sha256.New, []byte(raw))
	mac.Write([]byte("penciled-pre-csrf-v1"))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func verifyPreCSRF(r *http.Request, got string) bool {
	c, err := r.Cookie(preSessionCookieName)
	if err != nil || len(c.Value) < 32 || got == "" {
		return false
	}
	want := preCSRFToken(c.Value)
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
