package ops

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

// tokenBytes is the token's entropy: 256 bits.
const tokenBytes = 32

// touchEvery is how often a token's last-used time is written, at most.
const touchEvery = time.Minute

// enc is lower-case base32 without padding: no characters that a double
// click splits a word on, nothing ambiguous to read aloud.
var enc = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// tokenLen is the length of a well-formed token.
var tokenLen = len(TokenPrefix) + enc.EncodedLen(tokenBytes)

// HashToken is the hex SHA-256 of a token, the only form that is stored.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// WellFormed reports whether token has the shape of a pen_v1_ token, so a
// malformed one is turned away without a database lookup.
func WellFormed(token string) bool {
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

// Caller is who an operation runs for: the API token that authenticated.
// Transports get one only from Authenticate.
type Caller struct {
	token store.APIToken
}

// Can reports whether the caller may run op. A zero Caller may run nothing;
// an operation with no scope is open to every authenticated caller.
func (c Caller) Can(op Op) bool {
	return c.token.ID != 0 && (op.Scope == "" || HasScope(c.token.Scopes, op.Scope))
}

// TokenID is the id of the caller's token.
func (c Caller) TokenID() int64 { return c.token.ID }

// LocalCaller builds an in-process caller for local CLI transports such as
// `penciled mcp` over stdio. It carries the given scopes and a distinct
// non-token hash namespace so idempotency keys never collide with API tokens.
func LocalCaller(name string, scopes []string) Caller {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "local-stdio"
	}
	return Caller{token: store.APIToken{
		ID:     -1,
		Name:   name,
		Hash:   "local:" + name,
		Hint:   "local",
		Scopes: slices.Clone(scopes),
	}}
}

// Authenticate turns a raw pen_v1_ token into a Caller. A malformed,
// unknown or revoked token is ErrUnauthorized; any other error is the
// store's. The token's last-used time is written at most once a minute.
// Transports pass only what the client sent as its bearer token: never a
// cookie or a visitor's /b/<token>.
func (s *Service) Authenticate(ctx context.Context, raw string) (Caller, error) {
	if !WellFormed(raw) {
		return Caller{}, ErrUnauthorized
	}
	tok, err := s.svc.Store.APITokenByHash(ctx, HashToken(raw))
	if errors.Is(err, store.ErrNoAPIToken) || (err == nil && !tok.Active()) {
		return Caller{}, ErrUnauthorized
	}
	if err != nil {
		return Caller{}, err
	}
	now := s.now()
	if now.Sub(tok.LastUsed) >= touchEvery {
		if err := s.svc.Store.TouchAPIToken(ctx, tok.ID, now); err != nil {
			s.logf("penciled: api: token %d: last used: %v", tok.ID, err)
		}
	}
	return Caller{token: tok}, nil
}

// TokenInfo is what a caller may learn about its own token: never the
// token or its hash.
type TokenInfo struct {
	ID        int64
	Name      string
	Hint      string
	Scopes    []string
	CreatedAt time.Time
}

// GetToken describes the caller's own token.
func (s *Service) GetToken(ctx context.Context, c Caller) (TokenInfo, error) {
	if err := require(c, OpGetToken); err != nil {
		return TokenInfo{}, err
	}
	t := c.token
	return TokenInfo{ID: t.ID, Name: t.Name, Hint: t.Hint, Scopes: slices.Clone(t.Scopes), CreatedAt: t.CreatedAt}, nil
}
