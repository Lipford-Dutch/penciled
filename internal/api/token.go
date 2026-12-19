package api

import (
	"context"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/ops"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// TokenPrefix starts every API token. Tokens and scopes are defined in
// internal/ops, which every transport shares; these names stay for callers
// of this package.
const TokenPrefix = ops.TokenPrefix

// The scopes a token can hold. admin implies the other two.
const (
	ScopeRead  = ops.ScopeRead
	ScopeBook  = ops.ScopeBook
	ScopeAdmin = ops.ScopeAdmin
)

// Scopes lists every scope in a fixed order.
var Scopes = ops.Scopes

// ParseScopes reads a comma- or space-separated list of scopes.
func ParseScopes(s string) ([]string, error) { return ops.ParseScopes(s) }

// HasScope reports whether scopes grant want. admin grants everything.
func HasScope(scopes []string, want string) bool { return ops.HasScope(scopes, want) }

// HashToken is the hex SHA-256 of a token, the only form that is stored.
func HashToken(token string) string { return ops.HashToken(token) }

// wellFormed reports whether token has the shape of a pen_v1_ token.
func wellFormed(token string) bool { return ops.WellFormed(token) }

// CreateToken makes and stores a new token named name with scopes, and
// returns the token itself, which is shown only this once.
func CreateToken(ctx context.Context, st *store.Store, name string, scopes []string, now time.Time) (string, store.APIToken, error) {
	return ops.CreateToken(ctx, st, name, scopes, now)
}
