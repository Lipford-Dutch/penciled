---
name: skeptic-env
description: "How a skeptical reviewer builds, runs, seeds and attacks penciled. Read by the skeptic-review skill; not a workflow on its own."
---

# skeptic-env — penciled

Self-hosted booking: one Go binary serving public booking pages and an owner
admin, reading busy time from Google Calendar, CalDAV and ICS feeds, storing
bookings in SQLite. "Done" for v1 is every row marked v1 in `docs/PLAN.md` §3 passing
`scripts/accept.sh` on Linux and macOS.

## Stack and commands

Go (version in `go.mod`), pure Go, `CGO_ENABLED=0`, `modernc.org/sqlite`.

```bash
bash scripts/accept.sh            # the acceptance: tests -race, gofmt, vet, staticcheck, build, goldens, live checks, release archives, Docker image
go test -race ./...               # unit tests only
gofmt -l . && go vet ./... && staticcheck ./...   # staticcheck v0.8.2, as CI pins it
CGO_ENABLED=0 go build -ldflags "-X main.version=v0.0.0" -o penciled ./cmd/penciled
bash scripts/build-release.sh v0.0.0 "$SCRATCH/dist"   # release archives and checksums.txt
docker build -t penciled-qa . && docker run --rm penciled-qa version
cp -r testdata/data "$SCRATCH/data"        # plain meeting-link fixture
cp -r testdata/service "$SCRATCH/service"  # service-business fixture (area, zones, travel)
./penciled --data "$SCRATCH/data" check
./penciled --data "$SCRATCH/data" serve --addr 127.0.0.1:<free port>
```

Scratch data: `--data <dir>` or `PENCILED_DATA`. Always a copy under
`mktemp -d`; never `./data`, never `/srv/penciled`, never port 3700 or the
live install at penciled.kodade.com. `--now <RFC3339>` pins the clock on
`slots`, `book`, `bookings`, `cancel`, `reschedule`, `serve`, `sync`, `check`
and `day`; the fixtures are dated around 2027-03-12.

Calendars and mail are never real. The fakes are in `internal/testutil/`:
`fakeics` and `fakegoogle` (each has a tiny server under `server/`),
`fakecaldav` (a handler for tests) and `fakesmtp` (the SMTP sink).
`scripts/accept.sh` shows how to start the feed server and the sink. No Google
account, real feed or real mailbox may be contacted.

## Platforms

| Platform | Ships | Review on | Notes |
|---|---|---|---|
| Linux | yes (amd64, arm64) | Omarchy | Docker is usable here |
| macOS | yes (amd64, arm64) | Mac Studio | CI runs `accept.sh` on macOS after merge |
| Windows | no | not reviewed | |

## What to attack

Standing list for anything that writes files: two processes writing the same
file at once; a child symlink swapped in between listing and reading; ids with
`..`, `.hidden`, trailing space, `#` `|` `[` `]`, NFC vs NFD, case-only
differences; every listed id read back; a rename followed by its reverse and a
rename into another item's basename; the database deleted, corrupted and given
an older schema; every doc command from a fresh shell on this box.

- **Slots and time**: DST gaps and overlaps in the business zone and in the
  visitor's zone, a booking across a change, minimum notice and horizon at the
  boundary, daily cap, buffers at the edge of weekly hours, window capacity,
  an event type with no hours, a zone name that does not exist.
- **Booking lifecycle**: the same slot from many requests at once (CLI and
  HTTP together), the last place in a window, cancel twice, reschedule onto
  its own slot, reschedule then cancel, a token guessed, reused after cancel
  or used on another booking, huge and negative ids.
- **Public pages**: every form field malformed, oversized, empty, unicode and
  HTML; header injection through name, email and note into mail and `.ics`;
  postal codes with spaces and case; an out-of-area address posted straight
  to `POST /<type>`; a slug that is a reserved route (`admin`, `b`, `static`,
  `healthz`); no JavaScript.
- **Admin**: `/admin/setup` before and after a password exists, with and
  without `PENCILED_SETUP_CODE`; every `/admin` route without a session; CSRF
  on every POST (missing, stale, cross-origin); session after
  `penciled admin password`; sign-in rate limits and what resets them; cookie
  flags behind a proxy and on plain HTTP; the setup code guessed, replayed
  after a restart, or leaked into a page, header or error; two tabs saving the same file
  (stale hash); an event-type slug with `..` or a slash; a file edited by
  hand while the admin has it open; the Google OAuth callback with a wrong
  state.
- **Config and files**: a corrupt or half-written `config.toml` and
  `types/*.toml`; unknown keys; secrets file modes; a read-only data folder;
  a symlinked data folder; whether any secret (SMTP password, Google client
  secret or token, admin hash, booking tokens) reaches stdout, stderr, logs,
  `/healthz`, an error page or the process list.
- **Calendars**: a feed that is slow, huge, truncated, not ICS, redirects, or
  returns 500 after having worked; recurring events, all-day events,
  floating times, `TRANSP:TRANSPARENT`; a source that has never synced must
  block every slot; Google 401, 403, 429 and an expired token; a write that
  fails and is retried by `sync` must not create a second event.
- **Mail**: SMTP down, slow, rejecting; booking still succeeds or fails as
  the docs say; the `.ics` validates and carries the right instant.
- **Install and packaging**: every command in `README.md`, `docs/install.md`,
  `docs/config.md`, `docs/admin.md`, `docs/operations.md` and
  `docs/service-business.md` as typed; the release archive and the Docker
  image run, not the dev build; `deploy/penciled.service` and `compose.yaml`
  against what the docs say; `/healthz` against `docs/operations.md`; the
  docs URLs resolve.

## Traps

- A calendar that fails keeps its last busy time; one that has never synced
  blocks every slot. That is intended, not a bug.
- penciled's own calendar events never count as busy time.
- First-run `/admin/setup` always asks for a setup code: `PENCILED_SETUP_CODE`
  when set, otherwise one made at each start and printed once in the serve
  log. The code in the log is intended. Attack every way to finish setup
  without it.
- The default clock is 12-hour (`[business] time_format`); CLI text other than `day` stays 24-hour.
- Either of a booking's two tokens may cancel or reschedule over HTTP, by decision (PLAN §9).
- The sign-in rate limit trusts the last `X-Forwarded-For` entry only when the peer is loopback or private.
- `--json` on `book` prints the cancel and reschedule tokens once, on
  purpose; `bookings` never prints them.
- Service areas and travel use the owner's postal-code tables. No geocoding
  is intended, so "does not validate the address" is not a finding.
- Nothing may need a paid service, and nothing may need CGO.
- A new migration is a new file; an applied one is never edited.

## Earlier rounds

- 2026-12-05, main at 205a5f9 (Linux): `worklog/reports/penciled-review-2026-12-05.md`. Ten bugs and the
  real-Google findings were fixed on `fix/skeptic-round-1`. Re-check that each stayed fixed.
- 2026-12-05, PR #34 at a2b69db (macOS): `worklog/reports/penciled-review-2026-12-05-r2.md`. Five bugs (three of them
  round-1 fixes that stopped short: a symlink in `secrets/`, a dropped SMTP session, the setup page's slug) fixed on the PR.
