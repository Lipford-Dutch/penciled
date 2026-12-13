package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/api"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

const tokensUsage = `usage: penciled tokens create --name <name> [--scope read,book,admin] [--json]
       penciled tokens list [--json]
       penciled tokens revoke <id> [--json]`

// jsonToken is an API token in --json output. Token is filled in only by
// create, the one time it is shown.
type jsonToken struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Hint      string   `json:"hint"`
	Scopes    []string `json:"scopes"`
	CreatedAt string   `json:"created_at"`
	LastUsed  string   `json:"last_used_at,omitempty"`
	RevokedAt string   `json:"revoked_at,omitempty"`
	Token     string   `json:"token,omitempty"`
}

func tokenJSON(t store.APIToken) jsonToken {
	opt := func(x time.Time) string {
		if x.IsZero() {
			return ""
		}
		return x.UTC().Format(time.RFC3339)
	}
	return jsonToken{ID: t.ID, Name: t.Name, Hint: t.Hint, Scopes: t.Scopes,
		CreatedAt: opt(t.CreatedAt), LastUsed: opt(t.LastUsed), RevokedAt: opt(t.Revoked)}
}

// cmdTokens manages the pen_v1_ API tokens that /api/v1 accepts.
func cmdTokens(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, tokensUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	var name, scopeFlag string
	fs := newFlagSet("tokens "+sub, &gf, stderr)
	fs.BoolVar(&gf.asJSON, "json", gf.asJSON, "JSON output")
	if sub == "create" {
		fs.StringVar(&name, "name", "", "what the token is for, such as the agent that uses it")
		fs.StringVar(&scopeFlag, "scope", api.ScopeRead, "comma-separated scopes: read, book, admin")
	}
	pos, err := parseInterspersed(fs, rest)
	if err != nil {
		return exitUsage
	}
	now, err := gf.clock()
	if err != nil {
		fmt.Fprintf(stderr, "penciled: tokens: %v\n", err)
		return exitUsage
	}

	var run func(context.Context, *store.Store) int
	switch sub {
	case "create":
		if len(pos) != 0 || strings.TrimSpace(name) == "" {
			fmt.Fprintln(stderr, tokensUsage)
			return exitUsage
		}
		scopes, err := api.ParseScopes(scopeFlag)
		if err != nil {
			fmt.Fprintf(stderr, "penciled: tokens create: %v\n", err)
			return exitUsage
		}
		run = func(ctx context.Context, st *store.Store) int {
			token, t, err := api.CreateToken(ctx, st, name, scopes, now)
			if err != nil {
				fmt.Fprintf(stderr, "penciled: tokens create: %v\n", err)
				return exitError
			}
			if gf.asJSON {
				out := tokenJSON(t)
				out.Token = token
				return writeJSON(stdout, stderr, out)
			}
			fmt.Fprintf(stdout, "token %d %q (%s)\n%s\n", t.ID, t.Name, strings.Join(t.Scopes, ", "), token)
			fmt.Fprintln(stderr, "penciled: this is the only time the token is shown; store it now")
			return exitOK
		}
	case "list":
		if len(pos) != 0 {
			fmt.Fprintln(stderr, tokensUsage)
			return exitUsage
		}
		run = func(ctx context.Context, st *store.Store) int {
			list, err := st.APITokens(ctx)
			if err != nil {
				fmt.Fprintf(stderr, "penciled: tokens list: %v\n", err)
				return exitError
			}
			if gf.asJSON {
				out := make([]jsonToken, len(list))
				for i, t := range list {
					out[i] = tokenJSON(t)
				}
				return writeJSON(stdout, stderr, out)
			}
			if len(list) == 0 {
				fmt.Fprintln(stdout, "(no tokens)")
				return exitOK
			}
			tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
			for _, t := range list {
				state := "active"
				if !t.Active() {
					state = "revoked"
				}
				used := "never used"
				if !t.LastUsed.IsZero() {
					used = "used " + t.LastUsed.UTC().Format(time.RFC3339)
				}
				fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", t.ID, state, t.Hint, strings.Join(t.Scopes, ","), used, t.Name)
			}
			_ = tw.Flush()
			return exitOK
		}
	case "revoke":
		id, ok := parseID(pos, 1)
		if !ok {
			fmt.Fprintln(stderr, tokensUsage)
			return exitUsage
		}
		run = func(ctx context.Context, st *store.Store) int {
			t, err := st.RevokeAPIToken(ctx, id, now)
			if errors.Is(err, store.ErrNoAPIToken) {
				fmt.Fprintf(stderr, "penciled: tokens revoke: no token %d\n", id)
				return exitNotFound
			}
			if err != nil {
				fmt.Fprintf(stderr, "penciled: tokens revoke: %v\n", err)
				return exitError
			}
			if gf.asJSON {
				return writeJSON(stdout, stderr, tokenJSON(t))
			}
			fmt.Fprintf(stdout, "revoked token %d %q\n", t.ID, t.Name)
			return exitOK
		}
	default:
		fmt.Fprintln(stderr, tokensUsage)
		return exitUsage
	}

	ctx := context.Background()
	st, err := store.Open(ctx, config.DataDir(gf.dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "penciled: tokens: %v\n", err)
		return exitError
	}
	defer st.Close()
	return run(ctx, st)
}
