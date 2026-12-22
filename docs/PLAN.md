# penciled — Build Plan

Status: **v1 feature-complete, release review under way** (2026-12-05).
Round 1 of the review (Linux, main at 205a5f9), round 2 (macOS, PR #34) and
the first run against a real Google account (#16) are done and their findings
fixed on `fix/skeptic-round-1`. Still to do before a tag: re-run the two
Google fixes (#31, #32) against a real account, and try first-run setup once
in Docker.
**M8 done**: release archives (`scripts/build-release.sh`,
`.github/workflows/release.yml`, draft release on a `v*` tag), Dockerfile
(distroless, non-root, `/data`, `HEALTHCHECK` via `penciled healthcheck`),
`compose.yaml`, `deploy/penciled.service`, `docs/install.md`, the README for
visitors, `THIRD_PARTY_NOTICES.md` (checked by `scripts/notices.sh --check`),
`PENCILED_ADDR` and `PENCILED_BASE_URL`, a starter `config.toml` when `serve`
finds none, and IANA zones embedded in the binary (`time/tzdata`).
**M0 to M7 done**. M7: web admin
(`/admin`, `internal/admin`), with `internal/config` write path (atomic save,
validation before write, stale-hash conflict detection), PBKDF2-SHA256 owner
password (`secrets/admin-password`, `penciled admin password`), session cookies
(`0007_admin.sql`), CSRF (`http.CrossOriginProtection` + session/pre-session
tokens), per-IP and global sign-in rate limits, first-run `/admin/setup` (it
always asks for a setup code: one printed in the log, or `PENCILED_SETUP_CODE`), event types, business/service-area settings,
`[business] time_format` (`12h`/`24h`), calendars (ICS + Google web OAuth),
SMTP mail settings and test send, bookings management, and the day sheet moved
to `/admin/day` (old `/day/<secret>` removed). Before that: M6 service-business
mode, M5 SMTP mail, M4 ICS and Google Calendar, M3 public booking pages, M2
SQLite store and CLI, M1 config loader and slot engine. Written from the
original idea brief,
the decisions made the same day (§9) and the research in `docs/RESEARCH.md`, which
says what was checked and what was not.

The pre-release P0 pass on 2026-12-10 (#38, #39) then added booking limits, a
phone number on visits, a two-step admin cancel, the setup checklist, an
"Add to calendar" file, accessibility fixes, and port 3003 as the default.

## 1. Goal

One Go binary that serves a booking page per event type, works out open slots from
the owner's rules and calendars, takes a booking, writes it to the owner's calendar
and mails both sides a confirmation with links to cancel or reschedule. It leads
with **service businesses**: trades and home services that book a visit to the
customer's address and promise an arrival window, not a meeting at an exact minute.
It also does the plain Calendly case of a meeting link, for one person or a small
shop who wants that without paying for it or handing over their calendar.
Since 2026-12-21 (decision 15 in §9) it is positioned for small businesses and
freelancers in general: consultants, advisers, attorneys, trades, anyone with one
calendar or a small team. Going to the customer's address is one option,
chosen with `[business] mode`, not the product's identity. v1 is done when every row marked **v1** in §3 works on
Linux and macOS and `scripts/accept.sh` passes from a clean clone.

## 2. Inspirations and what to skip

From `docs/RESEARCH.md`. Licences in that file are unchecked; read each project's
licence file before copying anything.

| Source | Copy | Skip |
|---|---|---|
| Calendly | The core list: event types, hours, buffers, notice, horizon, time-zone-aware page, confirmations, cancel and reschedule | Teams, routing forms, payments |
| Cal.diy (the self-hostable Cal.com line) | How it models availability and calendar conflicts | Next.js, Postgres and a monorepo to run a booking page |
| Easy!Appointments | Services and providers, for the later service-business mode | PHP and MySQL hosting |
| Calnode | The same shape as penciled: one Go binary and SQLite. Read it before M1 | Video, AI booking and team routing in a small tool |
| calrs | Its calendar connectors (CalDAV, Google) as a reference for ours | Teams and the wider platform |

**The single-binary niche is not empty.** Calnode (Go, SQLite, started June 2026)
and calrs (Rust, started March 2026) already do it and are active. One binary is
therefore not what sets penciled apart. What does: the service-business mode
(§3 rows 13 to 13c), which none of the five is built around, and staying smaller
than all of them. The decision on 2026-11-28 was to lead with it; on 2026-12-21
it became one option among several (§9, decision 15).

## 3. Feature matrix

**v1** = in scope now. **Later** = not in v1, and not ruled out. **Drop** = deliberately never.

| # | Feature | Decision | Milestone | Notes |
|---|---|---|---|---|
| 1 | Event types as files: name, length, buffers, minimum notice, how far ahead, weekly hours | v1 | M1 | TOML in the data folder, so an agent can write one |
| 2 | Slot engine: weekly hours minus busy time, buffers, notice, daily cap, time zones and DST | v1 | M1 | Pure functions, golden-tested |
| 3 | Bookings stored in SQLite; book, cancel and reschedule by secret link | v1 | M2 | |
| 4 | No double booking under concurrent requests | v1 | M2 | One transaction decides |
| 5 | CLI: list event types and bookings, cancel, show open slots, `--json` on reads | v1 | M2 | |
| 6 | Public pages: event list, slot picker in the visitor's time zone, form, confirmation | v1 | M3 | Server-rendered, works without JavaScript; day links target `?day=YYYY-MM-DD#slots` for smooth mobile jumps |
| 7 | Busy time from ICS feed URLs (read-only) | v1 | M4 | Covers any calendar that publishes a feed |
| 8 | Google Calendar: busy time read from, and bookings written to, the owner's calendars | v1 | M4 | Free OAuth client the owner creates once; see §9 |
| 9 | Confirmation, cancellation and reschedule mail over the owner's SMTP, with `.ics` attached | v1 | M5 | |
| 10 | Release binaries, Dockerfile, systemd unit, install docs | v1 | M8 | Linux and macOS on amd64 and arm64, `checksums.txt`, draft GitHub release; `docs/install.md` |
| 11 | Apple Calendar (iCloud) read and write over CalDAV, which also covers Fastmail and Nextcloud | v1.2 | #43 | `[[calendar.caldav]]` with a username and (app-specific) password secret; busy time by `REPORT` `calendar-query` through the ICS parser; bookings `PUT` (create-only, then replace) and `DELETE`d through the write-back queue with bounded backoff, held while outbound is paused; added on `/admin/calendars` after a `PROPFIND` sign-in test that lists an account's calendars; `penciled caldav test`; see `docs/caldav.md` |
| 11a | Custom questions on the booking form | v1.1 | #43 | Up to 5 per event type (`[[question]]`): text, choice or checkbox, no branching. Asked on the public form and in the admin; answers stored on the booking and shown on its page and the day sheet; accepted as `answers` by the API, MCP and CLI; never in webhooks |
| 12 | Reminder mail before the appointment | v1.1 | #43 | Up to 3 lead times per event type (`reminders`), queued in SQLite and sent by `serve`'s delivery worker; cancelled or moved with the booking, sent once, held while outbound is paused and skipped once the booking has started |
| 13 | Arrival windows: an event type can offer windows ("8 to 10") in place of exact times, with a number of jobs each window can take | v1 | M1 | The slot engine handles both kinds from the start |
| 13a | Customer phone and address on a visit's booking; service area as a list of postal codes; an address outside it is turned away with a message the owner writes | v1 | M6 | No geocoding service: upfront postal-code check on visit booking pages (carried into the form) |
| 13b | Travel time between jobs: a flat buffer per event type, or a table of minutes between zones of postal codes | v1 | M6 | Nothing is looked up from a paid mapping service |
| 13c | Day sheet: the day's jobs in order with windows, phone numbers, addresses and notes, on a page and from the CLI | v1 | M6 | |
| 13d | Drive time from a self-hosted routing engine; several crews | Later | | |
| 13e | Meeting methods per service: at the customer's address, at the office, we call you, you call us, a fixed video link, Google Meet per booking, other; the customer picks when several are allowed | v1.2 | #60, #68 | `[[meeting]]` tables (`needs_address = true` is the address method, which cannot be combined); `[business] office_address`; the method and what the customer is told are stored on the booking (`0020_booking_meeting.sql`) and shown after booking only: confirmation page, every email, `.ics` `LOCATION`/`URL`/`DESCRIPTION`, Google and CalDAV location and description, admin list, page and schedule with Call or Join; changed on reschedule and by the owner (`booking.updated` webhook); `meeting` in the API, MCP and webhooks. `google_meet` (#68) requires Google Calendar connected with write-back on, requests `conferenceData` (`hangoutsMeet`) with `conferenceDataVersion=1` on insert and patch, preserves the link on reschedule, waits briefly before sending confirmation or sends a follow-up "Your meeting link" email (`0022_meeting_link_mail.sql`), and lets the owner enter a link by hand on failure; Zoom and Teams per booking are later |
| 13f | Find customers, fix their details, keep private notes | v1.2 | #69 | Search on Appointments (name, email, phone by digits, street, city, postal code, customer and private note; past, upcoming and cancelled; newest first; server-side, no script) and its CSV export; a customer's history by email (or phone) with Book again; the owner edits name, email, phone, a visit's address and answers, checked as the public form does, with a warning when the address leaves the service area; an upcoming appointment's calendar event is rewritten, a `booking.updated` webhook is sent, and the customer is emailed only when the owner asks. Private notes live in their own table (`0021_customer_notes.sql`), show on the appointment page and the schedule, and reach only the admin-scope API |
| 14 | Several people: round-robin and collective availability | Later | | |
| 15 | MCP server so an agent can read slots and book | Later | v1.1.0 | #40. Slice 1 done: `pen_v1_` scoped tokens (`penciled tokens`), REST `/api/v1` (types, slots, bookings, day sheet), OpenAPI 3.1, problem+json; see `docs/api.md`. MCP, discovery and opt-in outbound webhooks are available |
| 16 | Embeddable widget for another site | v1.2 | #43, #71 | Opt-in iframe: `[embed] allowed_origins` (origin-only, like `base_url`) sends `frame-ancestors 'self' <origins>` on public booking pages only, `'none'` by default and always on the admin, API and MCP; `?embed=1` is the chromeless view and posts its height (`penciled:resize`) only to `allowed_origins`; the admin gives copy-ready auto-height snippets for the all-services index and each enabled service. Plain `?name=&email=&phone=&postal=` prefill (#41) |
| 16a | Owner accent color, logo and email contact/branding | v1.2 | #43, #71 | `[brand] accent` checked for WCAG 2.2 AA (3:1 against the page, 4.5:1 button text picked white or dark), applied to booking pages and customer email buttons/heading rules; `[brand] logo` PNG, JPEG or WebP of at most 256 KB, checked by magic bytes on upload and on every serve, never SVG, shown on public pages and embedded inline (CID) in customer emails; `[brand] email_footer` (up to 500 chars, plain text). Customer emails set `Reply-To` (`business.email` then `mail.owner_to`), include business contact footer, and cancellation emails include a Book again link; optional cancel reason (`0023_cancel_reason.sql`) routes to owner/webhook and only to the customer when the owner cancelled and wrote it |
| 16b | Cancellation cutoff per event type | v1.2 | #43 | `cancel_cutoff` locks self-service cancel and reschedule that close to the start with a contact-the-shop message; the owner's admin, CLI and API are not bound. Booking window stays `minimum_notice` and `how_far_ahead` |
| 17 | Web admin for the owner: sign-in, event types, business and service-area settings, calendars, mail, bookings, day sheet, first-run setup | v1 | M7 | It writes the same files the CLI reads, so files stay the source of truth |
| 17a | Several staff accounts and roles | Later | | |
| 17b | Run the day | v1.1 | #43, #63 | Create bookings from Bookings or the day sheet. Set days off and custom hours in Settings. All booking channels use the same availability rules, except the owner's **Book anyway** (#63), which skips notice, horizon, hours, capacity and the daily cap after listing conflicts. "On the way" and "Done" are for visits only, on the visit's day (from its start for "Done"), held 2 minutes with Undo, checked again at send time, and cleared by a reschedule |
| 18 | Payments at booking | Later | | Needs a paid processor, so not in v1 |
| 19 | SMS reminders | Later | | Needs a paid gateway, so not in v1 |
| 20 | A hosted or managed multi-tenant service | Later | | Not ruled out. In v1 one install serves one owner; the licence lets anyone offer hosting |
| 21 | Native mobile apps | Later | | Not ruled out |

## 4. Architecture

```
cmd/penciled/        main, flag parsing, command dispatch
internal/config/     config file and event-type files
internal/slots/      the slot engine; no I/O
internal/store/      SQLite: bookings, tokens, cached busy time; migrations
internal/booking/    the booking lifecycle: open slots, book, cancel, reschedule, list
internal/calendar/   ICS feed reader, Google Calendar client
internal/mail/       SMTP sending, .ics generation
internal/web/        HTTP handlers and templates for the public pages
internal/admin/      the owner's pages; edits go through internal/config to the files
internal/ops/        the owner's operation contract over internal/booking: tokens, scopes, operations
internal/api/        the owner's REST API at /api/v1: the HTTP edge of internal/ops, problem+json
testdata/data/       fixture data folder: config.toml and types/*.toml
testdata/golden/     expected --json output of read commands
```

Rules:
- `internal/slots` takes rules and busy intervals and returns slots. It never reads
  a clock, a file, the network or the database; the caller passes "now" in.
- `internal/store` alone imports `database/sql`. Migrations are embedded
  `internal/store/migrations/NNNN_name.sql` files, applied in name order, each in
  its own transaction, and recorded by name in `schema_migrations`. 0002 is
  bookings, 0004 calendar, 0005 mail, 0006 service, 0007 admin, 0008 source
  origin, 0009 outbox and limits, 0010 booking phone, 0011 who changed a booking, 0012 API tokens, ... 0021 private notes.
- `internal/booking` is the only way to change bookings; the CLI and the web pages
  call it. `Book` and `Reschedule` run in one `BEGIN IMMEDIATE` transaction that
  reloads the bookings, asks `slots.Open` whether the start is still offered and
  writes. External busy time comes from `BusySource`s and side effects (calendar
  write-back, mail) from `Notifier`s run after commit, whose errors are logged and
  never undo a booking. Both are registered in `cmd/penciled/wire.go`.
- `internal/ops` is the one contract for token holders: each operation (`ops.Op`,
  named by its OpenAPI `operationId`) checks its scope against the `Caller`,
  validates input and calls `internal/booking`; what it returns has no visitor
  token, invite UID or token hash. It never imports `net/http`. Transports
  (`internal/api` now; MCP and the remote CLI next) keep only how a token is
  carried, status codes, headers and wire shapes.
- `internal/calendar` reads busy time from ICS feeds and Google (`Syncer`)
  into the store; its `BusySource` reads only that cache, so slot lookups never
  wait on the network. A source that has never synced makes `Busy` return an
  error, which `booking` returns as `ErrUnavailable`: no slot is offered and no
  booking taken, and the pages answer 503 "Online booking is paused". A source
  that fails later keeps its last busy time. Google write-back is a `Notifier` that marks the
  booking's event pending, tries once, and is retried on each sync; event ids
  are chosen by penciled so a retry never duplicates an event.
- Event-type files and the config file are the source of truth for settings; the
  database is the source of truth for bookings. The web admin edits those files
  through `internal/config` and never keeps settings anywhere else. Cached busy time is rebuildable.

### Dependencies and why

Checked in M0 (2026-12-03). A module is added to `go.mod` by the milestone that
first uses it.

| Module | Status | Why |
|---|---|---|
| `modernc.org/sqlite` | in `go.mod` (v1.64.0) | SQLite without CGO, so one command cross-compiles. A store test opens an in-memory database to prove it |
| `github.com/BurntSushi/toml` | in `go.mod` (v1.6.0) | Config and event-type files |
| `github.com/emersion/go-ical` | in `go.mod` (v0.0.0-20261112170022-46c5b53a1723) | Read and write iCalendar; not worth hand-rolling. Chosen over `arran4/golang-ical` because it expands recurrence (RRULE, RDATE, EXDATE) into occurrences through `Component.RecurrenceSet` (backed by `teambition/rrule-go`), which reading busy time from feeds needs; `arran4/golang-ical` only parses and prints RRULE and would leave expansion to us. It is MIT like penciled (`arran4` is Apache-2.0), has one small dependency, and was last committed 2026-11-12 with input-hardening fixes. It has no tagged releases, so M4/M5 pin a pseudo-version |
| `github.com/teambition/rrule-go` | in `go.mod` (v1.8.2), pulled in by go-ical | M4 calls it directly to expand a recurrence inside the sync window with a step cap, instead of go-ical's `RecurrenceSet`, which reads only one value per `EXDATE` line |
| `golang.org/x/oauth2` | in `go.mod` (v0.38.0) | Google sign-in (PKCE, token refresh) for calendar access; the Calendar API itself is plain HTTP. Its `google` subpackage is not used, so no cloud metadata client comes in |

HTTP, templates and SMTP use the standard library.

## 5. Data model

- **Event type**: identified by its file name slug (`intro-call.toml`); the slug is
  the URL path.
- **Booking**: integer id plus two random URL-safe tokens (cancel, reschedule;
  32 bytes from `crypto/rand` each, unique). Holds event-type slug, kind (`exact`,
  `window`), start and end in UTC (a window booking stores the window's edges; the
  job length stays in the event type), the visitor's name, email, IANA zone and
  note, the phone number of a visit or of "We call you" (empty otherwise), who last moved or
  cancelled it (`visitor` or `owner`), status (`confirmed`, `cancelled`), and created and updated times. Times
  are RFC 3339 UTC text. Its meeting method (`meeting_method`, empty before
  #60 or for a service with none) and what the customer is told about it
  (`meeting_address`, `meeting_phone`, `meeting_url`, `meeting_note`) are
  copied from the service when booked or changed.
- **Calendar event**: the event written for a booking, in its own table
  (`calendar_events`: booking id, provider, calendar id, event id, `pending` or
  `done`, last error); the bookings table is unchanged. The event id is
  `penciled<booking id>t<created unix time>`, which Google accepts as a
  client-chosen id and an ICS feed of the same calendar shows as
  `<id>@google.com`, so penciled's own events are never read back as busy.
- **Address**: a visit's street, city and postal code, in its own table
  (`booking_addresses`: booking id, street, city, postal code, zone) so the
  bookings table is unchanged. The zone is the service-area zone the postal
  code was in when it was booked; moving the booking keeps address and zone.
  A booking without a row is a meeting.
- **What blocks a slot**: the event type's own confirmed bookings (with its
  buffers, and counted against window capacity and the daily cap), confirmed
  bookings of other event types for their stored `[start, end)`, external
  busy time, and for a visit type the travel time to and from every other
  visit (the zone table, else the type's `travel_buffer`; worst case for
  arrival windows, see `docs/config.md`).
- **Service area**: postal codes or prefixes, zones and a symmetric table of
  travel minutes, all in `config.toml`. Postal codes are compared upper-cased
  without spaces or hyphens. Nothing is geocoded.
- **Busy interval**: source id (`ics:<name>`, `google:<calendar id>`), start and
  end in UTC. A cache, replaced per source in one transaction on each successful
  sync. Each source's last good sync, last try and last error are kept beside it
  (`calendar_sources`).

Times are stored in UTC. Zone names are IANA (`America/New_York`).

## 6. CLI and HTTP contract

```
penciled serve [--addr <host:port>] run the web server and calendar sync
penciled init <dir>                 create a data folder with a sample config and event type
penciled types [--json]             list event types
penciled slots <type> [--from --to] [--postal <code>] [--json]
                                    show open slots; for a visit type --postal checks
                                    the service area (exit 1 with the owner's message
                                    outside it) and sets travel from its zone; without
                                    it travel is the flat buffer and stderr says so
penciled book <type> <start> --name <n> --email <e> [--zone <iana>] [--note <t>]
              [--phone <p> --street <s> --city <c> --postal <code>] [--json]
                                    book an open slot; <start> is RFC 3339; --json
                                    prints the cancel and reschedule tokens, once; a
                                    visit type needs the phone and address, and one outside the
                                    service area exits 1 with the owner's message
penciled bookings [--all] [--json]  list upcoming confirmed bookings (--all: past and
                                    cancelled too); never prints tokens
penciled cancel <id>                cancel a booking; cancelling twice is exit 0
penciled reschedule <id> <start> [--json]   move a booking to another open slot
penciled connect google [--disconnect] [--no-browser]
                                    one-time browser sign-in (desktop loopback, PKCE);
                                    stores the token in secrets/google-token.json
penciled caldav test [<name>]       PROPFIND each [[calendar.caldav]] calendar; for an
                                    address that is not a calendar, list the account's
                                    calendars; exit 1 if one fails
penciled sync                       read every calendar once and retry calendar writes;
                                    exit 1 if a source failed
penciled mail test [<address>]      send a test message over SMTP (defaults to owner_to)
penciled day [<date>] [--json]      the day sheet for <date> (YYYY-MM-DD in the
                                    business zone, default today): jobs in order with
                                    windows, addresses, notes and the travel between
                                    them
penciled admin password             set or reset the owner password and sign out every
                                    admin session (reads twice from TTY or from stdin)
penciled healthcheck [--url <url>]  GET /healthz of the running server (default: the serve
                                    address on loopback); exit 0 on 200, 1 otherwise
penciled check                      validate config, event types, calendar and SMTP settings;
                                    one line each, in this order: config and event types,
                                    each calendar's state, mail; exit 1 when a calendar is
                                    failing or has never synced, or mail fails
penciled version

GET  /                              event types
GET  /<type>[?postal=<code>]        slot picker; a visit type asks for the postal code
                                    first and shows the owner's message (200) outside
                                    the service area
POST /<type>                        create a booking; with action=check_postal, show the
                                    times for a new postal code and keep the typed fields
GET  /b/<token>                     booking page (cancel or reschedule); a booking has two
                                    tokens, mailed as its cancel and reschedule links,
                                    and either opens this page and may do both
GET  /b/<token>/booking.ics         the confirmed booking as a calendar file
POST /b/<token>/cancel
POST /b/<token>/reschedule
GET  /healthz                       JSON; 200 ok or degraded, 503 unavailable (docs/operations.md)
GET  /admin[/...]                   owner web admin (setup, sign-in, dashboard, day sheet
                                    at /admin/day, bookings, event types, calendars, mail,
                                    business settings); no-store, noindex
GET  /static/<hash>/…               embedded stylesheet, font and icons
GET  /static/brand.css              the owner's accent as CSS custom properties ([brand] accent)
GET  /static/logo                   the owner's logo ([brand] logo), re-checked by magic bytes
```

Exit codes: 0 ok, 1 error, 2 usage, 3 not found, 4 slot no longer open.
Global flags: `--data <dir>`, `--json`, and `--now <RFC3339>` (a testing aid that
pins the clock on `slots`, `book`, `bookings`, `cancel`, `reschedule`, `serve`,
`sync`, `check` and `day`). Config
precedence: flag > env > file > default (`--data` > `PENCILED_DATA` > `./data`;
`serve --addr` > `PENCILED_ADDR` > `server.addr`; `PENCILED_BASE_URL` >
`server.base_url`). `serve` on a data folder without `config.toml` writes a
minimal one for `/admin/setup` to fill in. JSON keys are lower_snake, times RFC 3339
UTC, and arrays are never null.

## 7. Milestones

Each milestone is one GitHub issue, one branch, one PR, one worker thread in its own
worktree. `Depends on` shows which milestones can run in parallel.

| M | Deliverable | Depends on | Done when |
|---|---|---|---|
| M0 | Scaffold, CI on Linux and macOS, fixture data, `scripts/accept.sh` passing | – | `accept.sh` passes with `penciled version` |
| M1 | Config, event-type files, slot engine with exact times and arrival windows | M0 | §3 rows 1–2, 13 |
| M2 | Store, booking lifecycle, CLI | M1 | §3 rows 3–5 |
| M3 | Public booking pages | M2 | §3 row 6 |
| M4 | ICS feeds and Google Calendar | M1 | §3 rows 7–8 |
| M5 | Mail | M2 | §3 row 9 |
| M6 | Service-business mode: addresses, service areas, travel buffers, day sheet | M2, M3 | §3 rows 13a–13c |
| M7 | Web admin | M3, M4, M5, M6 | §3 row 17 |
| M8 | Packaging and install docs | M7 | §3 row 10 |

M4 can run beside M2 and M3; M5 and M6 beside M4. Each milestone is a GitHub issue:
M0 is #1 through M8 is #9.

## 8. Acceptance

`scripts/accept.sh` is the acceptance. It runs the gate (tests with the race
detector, gofmt, vet, staticcheck), builds, seeds a scratch data folder from
`testdata/`, diffs each read command's `--json` against `testdata/golden/`, then the
live checks goldens cannot express: a double booking is refused with exit 4, a
cancelled slot reopens, and a booking across a DST change lands at the right
instant. On the service fixture (`testdata/service/`) it pins `day --json` by a
golden and checks that an out-of-area booking exits 1 with the owner's message
and stores nothing, that a far-zone window disappears after a booking in the
other zone while a near one stays, and that the old `/day/<secret>` route is
404. It runs first-run setup, sign-in and an event type through `/admin`,
`penciled healthcheck` against the server (0) and a dead port (1), checks
`THIRD_PARTY_NOTICES.md` against the build, builds the release archives for
the host and one cross target and checks their contents, checksums and
version, and, where Docker is usable, builds the image and runs it on a
mounted scratch folder until `/healthz` answers. Calendar and mail are tested against local fakes started by the script;
no test touches a real calendar or mailbox.

## 9. Decisions

Decided on 2026-11-28:

1. **Lead with the service-business mode.** (Superseded on 2026-12-21 by
   decision 15.) Arrival windows, service areas, travel
   buffers and a day sheet are in v1, because two active projects already cover
   the plain single-binary booking page and none is built around a visit to the
   customer. The plain meeting-link case stays supported.
2. **Google Calendar is in v1**, read and write, because that is what most people
   who would use this have. Each install uses an OAuth client the owner creates in
   their own Google Cloud project, which is free. Checked against Google's
   documentation on 2026-12-03 (sources in `docs/google-calendar.md`): an
   External app in Testing status gets refresh tokens that expire after 7 days;
   published to In production without verification it shows an "unverified app"
   screen and is capped at 100 new users over its life, which does not matter for
   one owner. Google now also offers a **Personal** user type for an app only its
   creator signs in to: no verification, no user cap, no 7-day expiry and no
   unverified screen, with a Desktop app client. The install guide recommends
   Personal mode and falls back to an External app published to production.
   The device flow allows no Calendar scopes, so `connect google` uses the
   desktop loopback flow with PKCE. Scopes: `calendar.events` (read busy time,
   write bookings, on calendars shared with the owner too) and
   `calendar.calendarlist.readonly` (show calendar ids). Not yet tried against a
   real Google account; the M4 PR lists the manual run.
3. **Apple Calendar is the first connector after v1.**
4. **HEY Calendar works for reading only.** HEY offers a one-way ICS feed per
   calendar (HEY help, checked 2026-11-28), which §3 row 7 already reads. A HEY
   user gets their busy time read in v1 and each booking as a mailed invite;
   penciled cannot write to HEY.
5. **A web admin is in v1.** A service-business owner should be able to set up
   and run penciled from a browser. It writes the same files the CLI reads.
6. **Licence: MIT, copyright Lipford-Dutch.** Nothing is restricted that does not
   have to be. The Go module path is `github.com/Lipford-Dutch/penciled` from the
   first commit. The door is open to paid hosting or premium features later; the
   core stays MIT.

Decided on 2026-12-05, after the first review round:

7. **The clock is 12-hour by default** (`[business] time_format = "12h"`);
   `"24h"` is the other choice.
8. **Either of a booking's two links does both.** The cancel and reschedule
   links open the same page, which offers both actions, so over HTTP either
   token may cancel or reschedule. The CLI works by booking id.
9. **Visibility.** The repo is public.
10. **First-run setup always needs a code.** With no `PENCILED_SETUP_CODE`,
    `penciled serve` makes one at each start and prints it in its log, so
    only someone who can read the log can claim a new install.

Decided on 2026-12-10, before 1.0:

11. **A visit needs a phone number; a meeting does not ask for one.**
12. **The default port is 3003** (it was 8080, which other programs want).
13. **Booking limits without a CAPTCHA**: 5 bookings an hour per internet
    address, 3 upcoming per email address, and a hidden field for bots. The
    owner can change them. Booking works with mail off, with a warning to the
    owner and "Save this page" for the visitor.
14. **An address on the day sheet opens the device's maps app** when the owner
    taps it. penciled still looks nothing up.

Decided on 2026-12-21 (#65):

15. **Small businesses and freelancers first; visits are an option.** This
    supersedes decision 1. penciled is for anyone with one calendar or a small
    team, and most of them meet customers by video, phone or at their office.
    `[business] mode` (`meetings`, `visits`, `both`; missing means `both`, so
    existing installs are unchanged) chooses what the owner UI shows: in
    `meetings` it hides service area, zones, travel, crews, the visit option
    and On the way / Done. The config, CLI and API work the same in every mode.
    Setup asks "How do you meet customers?" and creates an intro call (meetings
    or both) or an estimate visit (visits). Owners read appointment, customer,
    service and schedule; URLs, CLI commands, config keys and the API keep their
    names.
16. **Each service lists the meeting methods it allows (#60)**; with several,
    the customer picks one while booking. The method and its details are
    copied onto the booking so later edits do not change appointments already
    made. Links and phone numbers go out only after booking. The visit method
    stands alone (a visit asks for the postal code before any time is shown),
    and a method missing its office address or phone is not offered rather
    than failing to load. Setup's first intro call uses the owner's video link
    when given, otherwise "We call you".

## 10. Process

- One milestone per worker session in its own worktree, delivered as a draft PR. A
  maintainer reads the full diff and reruns `scripts/accept.sh` before the PR is
  marked ready and squash-merged.
- A diff that touches input handling, concurrency, permissions or stored data gets
  a short edge-case test pass from someone who did not write it.
- Before a release tag: a sceptical review of main from a fresh session on each
  shipping platform, one labelled issue per confirmed bug, each fixed with a test.
- GitHub issues are the record of what is planned and what is done.
