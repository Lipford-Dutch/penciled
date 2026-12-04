package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

const (
	sessionCookieName = "penciled_admin"
	sessionTokenBytes = 32
	sessionIdleTTL    = 30 * 24 * time.Hour
	sessionMaxAge     = 90 * 24 * time.Hour
)

func hashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func isHTTPS(baseURL string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(baseURL)), "https://")
}

func (h *Handler) createSession(ctx context.Context, w http.ResponseWriter, secure bool) (string, error) {
	raw, err := randomToken(sessionTokenBytes)
	if err != nil {
		return "", err
	}
	now := h.now()
	exp := now.Add(sessionIdleTTL)
	if err := h.svc.Store.CreateAdminSession(ctx, hashSessionToken(raw), now, exp); err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    raw,
		Path:     "/admin",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   int(sessionIdleTTL.Seconds()),
	})
	return raw, nil
}

func clearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/admin",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   -1,
	})
}

// authenticate checks the session cookie against the store. If valid, it
// extends the session (up to 90 days from creation) and returns the raw
// cookie token (for session-bound CSRF). Returns ("", false) when unauthenticated.
func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request, secure bool) (string, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return "", false
	}
	hash := hashSessionToken(c.Value)
	sess, err := h.svc.Store.AdminSession(r.Context(), hash)
	if err != nil {
		if !errors.Is(err, store.ErrNoSession) {
			h.logf("admin: session lookup: %v", err)
		}
		return "", false
	}
	now := h.now()
	if !now.Before(sess.ExpiresAt) {
		_ = h.svc.Store.DeleteAdminSession(r.Context(), hash)
		clearSessionCookie(w, secure)
		return "", false
	}
	newExp := now.Add(sessionIdleTTL)
	hardCap := sess.CreatedAt.Add(sessionMaxAge)
	if newExp.After(hardCap) {
		newExp = hardCap
	}
	if !now.Before(hardCap) {
		_ = h.svc.Store.DeleteAdminSession(r.Context(), hash)
		clearSessionCookie(w, secure)
		return "", false
	}
	if err := h.svc.Store.TouchAdminSession(r.Context(), hash, now, newExp); err != nil {
		h.logf("admin: session touch: %v", err)
	}
	return c.Value, true
}
