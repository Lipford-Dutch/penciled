# penciled — Build Plan

Status: **draft**, no code yet (2026-11-28). Written from the idea brief in
`project-ideas/ideas/scheduling-booking/`; no competitor has been studied yet and
the decisions in §9 are open. Nothing below is settled until Keith approves it.

## 1. Goal

One Go binary that serves a booking page per event type, works out open slots from
the owner's rules and calendars, takes a booking, writes it to the owner's calendar
and mails both sides a confirmation with links to cancel or reschedule. It is for
one person or a small shop who wants Calendly's core without paying for it or
handing over their calendar. v1 is done when every row marked **v1** in §3 works on
Linux and macOS and `scripts/accept.sh` passes from a clean clone.

## 2. Inspirations and what to skip

To be filled by a research pass before M1. Candidates to study: Cal.com (the
open-source incumbent, believed to be a heavy stack to self-host), Calendly (the
product being replaced), and any single-binary schedulers that turn up.

| Source | Copy | Skip |
|---|---|---|
| _not yet studied_ | | |

## 3. Feature matrix

**v1** = in scope now. **Later** = after v1. **Drop** = deliberately never.

| # | Feature | Decision | Milestone | Notes |
|---|---|---|---|---|
| 1 | Event types as files: name, length, buffers, minimum notice, how far ahead, weekly hours | v1 | M1 | TOML in the data folder, so an agent can write one |
| 2 | Slot engine: weekly hours minus busy time, buffers, notice, daily cap, time zones and DST | v1 | M1 | Pure functions, golden-tested |
| 3 | Bookings stored in SQLite; book, cancel and reschedule by secret link | v1 | M2 | |
| 4 | No double booking under concurrent requests | v1 | M2 | One transaction decides |
| 5 | CLI: list event types and bookings, cancel, show open slots, `--json` on reads | v1 | M2 | |
| 6 | Public pages: event list, slot picker in the visitor's time zone, form, confirmation | v1 | M3 | Server-rendered, works without JavaScript |
| 7 | Busy time from ICS feed URLs (read-only) | v1 | M4 | Covers any calendar that publishes a feed |
| 8 | Busy time from, and bookings written to, a CalDAV calendar | v1 | M4 | |
| 9 | Confirmation, cancellation and reschedule mail over the owner's SMTP, with `.ics` attached | v1 | M5 | |
| 10 | Release binaries, Dockerfile, systemd unit, install docs | v1 | M6 | |
| 11 | Custom questions on the booking form | Later | | |
| 12 | Reminder mail before the appointment | Later | | Needs a scheduler loop |
| 13 | Service-business mode: arrival windows, travel time between jobs, service areas | Later | | The contractor and home-services angle |
| 14 | Several people: round-robin and collective availability | Later | | |
| 15 | MCP server so an agent can read slots and book | Later | | |
| 16 | Embeddable widget for another site | Later | | |
| 17 | Admin web UI | Later | | Files and the CLI are the admin in v1 |
| 18 | Payments at booking | Drop | | Needs a paid processor |
| 19 | SMS reminders | Drop | | Needs a paid gateway |
| 20 | Hosted multi-tenant service | Drop | | One install, one owner |

## 4. Architecture

```
cmd/penciled/        main, flag parsing, command dispatch
internal/config/     config file and event-type files
internal/slots/      the slot engine; no I/O
internal/store/      SQLite: bookings, tokens, cached busy time
internal/calendar/   ICS feed reader, CalDAV client
internal/mail/       SMTP sending, .ics generation
internal/web/        HTTP handlers and templates
testdata/            fixture event types, calendars and goldens
```

Rules:
- `internal/slots` takes rules and busy intervals and returns slots. It never reads
  a clock, a file, the network or the database; the caller passes "now" in.
- `internal/store` alone imports `database/sql`.
- Event-type files and the config file are the source of truth for settings; the
  database is the source of truth for bookings. Cached busy time is rebuildable.

### Dependencies and why

Proposed; versions and fitness are unchecked until M0.

| Module | Why |
|---|---|
| `modernc.org/sqlite` | SQLite without CGO, so one command cross-compiles |
| `github.com/emersion/go-ical` | Read and write iCalendar; not worth hand-rolling |
| `github.com/emersion/go-webdav` | CalDAV client |
| `github.com/BurntSushi/toml` | Config and event-type files |

HTTP, templates and SMTP use the standard library.

## 5. Data model

- **Event type**: identified by its file name slug (`intro-call.toml`); the slug is
  the URL path.
- **Booking**: integer id plus two random URL-safe tokens (cancel, reschedule).
  Holds event-type slug, start and end in UTC, the visitor's name, email and IANA
  zone, status (`confirmed`, `cancelled`), and the calendar event UID once written.
- **Busy interval**: source id, start and end in UTC. A cache, replaced on each sync.

Times are stored in UTC. Zone names are IANA (`America/New_York`).

## 6. CLI and HTTP contract

```
penciled serve                      run the web server and calendar sync
penciled init <dir>                 create a data folder with a sample config and event type
penciled types [--json]             list event types
penciled slots <type> [--from --to] [--json]   show open slots
penciled bookings [--json]          list bookings
penciled cancel <id>                cancel a booking
penciled check                      validate config, event types, calendar and SMTP settings
penciled version

GET  /                              event types
GET  /<type>                        slot picker
POST /<type>                        create a booking
GET  /b/<token>                     booking page (cancel or reschedule)
POST /b/<token>/cancel
POST /b/<token>/reschedule
GET  /healthz
```

Exit codes: 0 ok, 1 error, 2 usage, 3 not found, 4 slot no longer open.
Global flags: `--data <dir>`, `--json`. Config precedence: flag > env > file > default.

## 7. Milestones

Each milestone is one GitHub issue, one branch, one PR, one worker thread in its own
worktree. `Depends on` tells the orchestrator which milestones can run in parallel.

| M | Deliverable | Depends on | Done when |
|---|---|---|---|
| M0 | Scaffold, CI on Linux and macOS, fixture data, `scripts/accept.sh` passing | – | `accept.sh` passes with `penciled version` |
| M1 | Config, event-type files, slot engine | M0 | §3 rows 1–2 |
| M2 | Store, booking lifecycle, CLI | M1 | §3 rows 3–5 |
| M3 | Public booking pages | M2 | §3 row 6 |
| M4 | ICS feeds and CalDAV | M1 | §3 rows 7–8 |
| M5 | Mail | M2 | §3 row 9 |
| M6 | Packaging and install docs | M3, M4, M5 | §3 row 10 |

M4 can run beside M2 and M3; M5 beside M3.

## 8. Acceptance

`scripts/accept.sh` is the acceptance. It runs the gate (tests with the race
detector, gofmt, vet, staticcheck), builds, seeds a scratch data folder from
`testdata/`, diffs each read command's `--json` against `testdata/golden/`, then the
live checks goldens cannot express: a double booking is refused with exit 4, a
cancelled slot reopens, and a booking across a DST change lands at the right
instant. Calendar and mail are tested against local fakes started by the script;
no test touches a real calendar or mailbox.

## 9. Open decisions

These are Keith's to make before M1.

1. **Google Calendar.** Its CalDAV needs OAuth, which is free but adds a setup step
   and a Google Cloud project per install. v1 as drafted reads Google through the
   secret ICS feed and writes by mailing the owner an `.ics` invite. Is that enough,
   or is native Google read and write a v1 requirement?
2. **Admin.** Files plus CLI in v1, web admin later, as drafted? Or is a web admin
   needed for anyone who is not comfortable in a terminal?
3. **Who it is for first.** A general tool as drafted, or lead with the
   service-business mode (row 13) because that is the gap nobody else fills?
4. **Licence.** MIT as scaffolded, matching most of Keith's repos.
5. **Visibility.** The repo is private until Keith says to publish it.

## 10. Process

- One milestone per worker thread (`worker-brief`), draft PR, orchestrator reads the
  full diff and reruns `scripts/accept.sh`, `pr-stress` when the diff touches its
  table, then `gh pr ready` and squash merge.
- Before the tag: `skeptic-review` on main from a fresh session per platform; one
  labelled issue per confirmed bug.
- Release through `ship`.
- Tracking: GitHub issues are the truth; the Basecamp card for this repo has one
  step per milestone.
- The orchestrator writes the worklog entry after each merge; workers report only.
