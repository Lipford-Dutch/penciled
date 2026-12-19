package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
)

// version is set at build time with -ldflags "-X main.version=<v>".
var version = "dev"

// Exit codes from the CLI contract in docs/PLAN.md §6.
const (
	exitOK       = 0
	exitError    = 1
	exitUsage    = 2
	exitNotFound = 3
	exitTaken    = 4
)

const usage = `usage: penciled <command> [flags]

commands:
  serve [--addr <host:port>] [--restore]
                              run the web server and calendar sync (--restore
                              pauses outbound calendar writes and emails)
  init <dir>                  create a data folder with a sample config and event type
  types [--json]              list event types
  slots <type> [--from --to] [--postal <code>] [--json]
                              show open slots (--postal: a visitor's postal code)
  book <type> <start> --name <n> --email <e> [--zone <iana>] [--note <t>]
       [--phone <p> --street <s> --city <c> --postal <code>] [--json]
                              book an open slot (<start> is RFC 3339; a visit
                              type needs the phone and address)
  bookings [--all] [--json]   list upcoming bookings (--all: past and cancelled too)
  cancel <id>                 cancel a booking
  reschedule <id> <start> [--json]
                              move a booking to another open slot
  connect google [--disconnect] [--no-browser]
                              one-time browser sign-in; stores the refresh token
  caldav test [<name>]        sign in to each [[calendar.caldav]] calendar; list the
                              calendars of an account when the address is not one
  sync                        read busy time from every calendar once; retry calendar writes
  mail test [<address>]       send a test message over SMTP
  day [<date>] [--json]       the day sheet: jobs in order with windows, addresses
                              and travel
  admin password              set or reset the owner password and sign out all sessions
  tokens create --name <n> [--scope read,book,admin] [--json]
                              make an API token for /api/v1 (shown once; default scope read)
  tokens list [--json]        list API tokens (never the tokens themselves)
  tokens revoke <id> [--json] revoke an API token at once
  mcp [--scope read,book,admin]
                              run the local stdio MCP server over stdin/stdout
  outbound status [--json]    show instance identity and outbound pause state
  outbound pause [--reason <t>] [--json]
                              pause outbound calendar writes and emails
  outbound resume [--json]    resume outbound delivery for the current base_url
  check                       validate config, event types, calendar and SMTP settings
  healthcheck [--url <url>]   GET /healthz of the running server; exit 0 when it answers 200
  version                     print the version
  help                        show this help

global flags:
  --data <dir>                data folder (env PENCILED_DATA)
  --json                      machine-readable output on read commands
  --now <RFC3339>             pin the clock (testing aid; slots, book, bookings,
                              cancel, reschedule, serve, sync, check, day,
                              tokens)
`

// planned lists the commands that later milestones implement.
var planned = map[string]bool{}

type globalFlags struct {
	dataDir string
	asJSON  bool
	now     string // --now clock override, RFC 3339
}

// run dispatches one CLI invocation and returns its exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}

	// Allow global flags before the subcommand.
	var gf globalFlags
	cmd, rest, err := splitLeadingGlobals(args, &gf)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: %v\n", err)
		return exitUsage
	}
	if cmd == "" {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}

	switch {
	case cmd == "help" || cmd == "--help" || cmd == "-h":
		fmt.Fprint(stdout, usage)
		return exitOK
	case cmd == "version":
		if len(rest) != 0 {
			fmt.Fprintln(stderr, "penciled: version takes no arguments")
			return exitUsage
		}
		fmt.Fprintf(stdout, "penciled %s\n", version)
		return exitOK
	case cmd == "serve":
		return cmdServe(gf, rest, stdout, stderr)
	case cmd == "init":
		return cmdInit(rest, stdout, stderr)
	case cmd == "check":
		return cmdCheck(gf, rest, stdout, stderr)
	case cmd == "types":
		return cmdTypes(gf, rest, stdout, stderr)
	case cmd == "slots":
		return cmdSlots(gf, rest, stdout, stderr)
	case cmd == "book":
		return cmdBook(gf, rest, stdout, stderr)
	case cmd == "bookings":
		return cmdBookings(gf, rest, stdout, stderr)
	case cmd == "cancel":
		return cmdCancel(gf, rest, stdout, stderr)
	case cmd == "reschedule":
		return cmdReschedule(gf, rest, stdout, stderr)
	case cmd == "sync":
		return cmdSync(gf, rest, stdout, stderr)
	case cmd == "connect":
		return cmdConnect(gf, rest, stdout, stderr)
	case cmd == "caldav":
		return cmdCalDAV(gf, rest, stdout, stderr)
	case cmd == "mail":
		return cmdMail(gf, rest, stdout, stderr)
	case cmd == "day":
		return cmdDay(gf, rest, stdout, stderr)
	case cmd == "admin":
		return cmdAdmin(gf, rest, stdout, stderr)
	case cmd == "tokens":
		return cmdTokens(gf, rest, stdout, stderr)
	case cmd == "mcp":
		return cmdMCP(gf, rest, stdout, stderr)
	case cmd == "outbound":
		return cmdOutbound(gf, rest, stdout, stderr)
	case cmd == "healthcheck":
		return cmdHealthcheck(gf, rest, stdout, stderr)
	case planned[cmd]:
		fmt.Fprintf(stderr, "penciled: %s: not implemented yet\n", cmd)
		return exitError
	default:
		fmt.Fprintf(stderr, "penciled: unknown command %q\n\n%s", cmd, usage)
		return exitUsage
	}
}

// splitLeadingGlobals consumes known global flags (--data, --json, --now) appearing
// before the command name and returns the command and remaining arguments.
func splitLeadingGlobals(args []string, gf *globalFlags) (string, []string, error) {
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--json":
			gf.asJSON = true
			i++
		case a == "--data":
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("--data requires a value")
			}
			gf.dataDir = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--data="):
			gf.dataDir = strings.TrimPrefix(a, "--data=")
			i++
		case a == "--now":
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("--now requires a value")
			}
			gf.now = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--now="):
			gf.now = strings.TrimPrefix(a, "--now=")
			i++
		default:
			return a, args[i+1:], nil
		}
	}
	return "", nil, nil
}

// parseInterspersed parses flags that may appear before or after positional
// arguments, returning the positional arguments in order.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	rest := args
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			return nil, err
		}
		rem := fs.Args()
		if len(rem) == 0 {
			break
		}
		if rem[0] == "--" {
			pos = append(pos, rem[1:]...)
			break
		}
		pos = append(pos, rem[0])
		rest = rem[1:]
	}
	return pos, nil
}
