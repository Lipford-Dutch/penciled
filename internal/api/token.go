package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

// TokenPrefix starts every API token, so a leaked one is easy to recognise
// (and for secret scanners to match).
const TokenPrefix = "pen_v1_"

// The scopes a token can hold. admin implies the other two.
const (
	ScopeRead  = "read"  // read event types, open slots, bookings and the day sheet
	ScopeBook  = "book"  // create, reschedule and cancel bookings
	ScopeAdmin = "admin" // everything, including what later versions add for settings
)

// Scopes lists every scope in a fixed order.
var Scopes = []string{ScopeRead, ScopeBook, ScopeAdmin}

// tokenBytes is the token's entropy: 256 bits.
const tokenBytes = 32

// enc is lower-case base32 without padding: no characters that a double
// click splits a word on, nothing ambiguous to read aloud.
var enc = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// tokenLen is the length of a well-formed token.
var tokenLen = len(TokenPrefix) + enc.EncodedLen(tokenBytes)

// ParseScopes reads a comma- or space-separated list of scopes, returning
// them de-duplicated in the order of Scopes. An empty list is an error.
func ParseScopes(s string) ([]string, error) {
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		f = strings.ToLower(strings.TrimSpace(f))
		if !slices.Contains(Scopes, f) {
			return nil, fmt.Errorf("unknown scope %q (want %s)", f, strings.Join(Scopes, ", "))
		}
		seen[f] = true
	}
	var out []string
	for _, sc := range Scopes {
		if seen[sc] {
			out = append(out, sc)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no scope given (want one or more of read, book, admin)")
	}
	return out, nil
}

// HasScope reports whether scopes grant want. admin grants everything.
func HasScope(scopes []string, want string) bool {
	return slices.Contains(scopes, want) || slices.Contains(scopes, ScopeAdmin)
}

// HashToken is the hex SHA-256 of a token, the only form that is stored.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// wellFormed reports whether token has the shape of a pen_v1_ token, so a
// malformed one is turned away without a database lookup.
func wellFormed(token string) bool {
	if len(token) != tokenLen || !strings.HasPrefix(token, TokenPrefix) {
		return false
	}
	for _, r := range token[len(TokenPrefix):] {
		if (r < 'a' || r > 'z') && (r < '2' || r > '7') {
			return false
		}
	}
	return true
}

// hint is the short, non-secret part of a token shown in lists.
func hint(token string) string {
	return token[:len(TokenPrefix)+6] + "…"
}

// CreateToken makes and stores a new token named name with scopes, and
// returns the token itself, which is shown only this once.
func CreateToken(ctx context.Context, st *store.Store, name string, scopes []string, now time.Time) (string, store.APIToken, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", store.APIToken{}, errors.New("a token needs a name")
	}
	if len(name) > 100 {
		return "", store.APIToken{}, errors.New("token name is longer than 100 characters")
	}
	for _, sc := range scopes {
		if !slices.Contains(Scopes, sc) {
			return "", store.APIToken{}, fmt.Errorf("unknown scope %q", sc)
		}
	}
	if len(scopes) == 0 {
		return "", store.APIToken{}, errors.New("a token needs at least one scope")
	}
	buf := make([]byte, tokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", store.APIToken{}, err
	}
	token := TokenPrefix + enc.EncodeToString(buf)
	t, err := st.CreateAPIToken(ctx, store.APIToken{
		Name:      name,
		Hash:      HashToken(token),
		Hint:      hint(token),
		Scopes:    scopes,
		CreatedAt: now.UTC(),
	})
	if err != nil {
		return "", store.APIToken{}, err
	}
	return token, t, nil
}
