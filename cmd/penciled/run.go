package main

import (
	"fmt"
	"io"
)

// version is set at build time with -ldflags "-X main.version=<v>".
var version = "dev"

// Exit codes from the CLI contract in docs/PLAN.md §6.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

const usage = `usage: penciled <command> [flags]

commands:
  serve                       run the web server and calendar sync
  init <dir>                  create a data folder with a sample config and event type
  types [--json]              list event types
  slots <type> [--from --to] [--json]
                              show open slots
  bookings [--json]           list bookings
  cancel <id>                 cancel a booking
  connect google              one-time browser sign-in; stores the refresh token
  day [<date>] [--json]       the day sheet: jobs in order with windows and addresses
  check                       validate config, event types, calendar and SMTP settings
  version                     print the version
  help                        show this help

global flags:
  --data <dir>                data folder (env PENCILED_DATA)
  --json                      machine-readable output on read commands
`

// planned lists the commands that later milestones implement.
var planned = map[string]bool{
	"serve": true, "init": true, "types": true, "slots": true, "bookings": true,
	"cancel": true, "connect": true, "day": true, "check": true,
}

// run dispatches one CLI invocation and returns its exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmd, rest := args[0], args[1:]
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
	case planned[cmd]:
		fmt.Fprintf(stderr, "penciled: %s: not implemented yet\n", cmd)
		return exitError
	default:
		fmt.Fprintf(stderr, "penciled: unknown command %q\n\n%s", cmd, usage)
		return exitUsage
	}
}
