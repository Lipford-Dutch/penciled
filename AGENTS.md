# penciled

Self-hosted scheduling and booking: one Go binary that serves booking pages,
reads free time from the owner's calendars (Google Calendar and ICS feeds) and writes confirmed appointments
back. It leads with service businesses (arrival windows, service areas, travel
time between jobs) and also does plain meeting links. For one person or a small
shop who would otherwise pay for Calendly.
"Done" for v1 is every row marked v1 in `docs/PLAN.md` §3 passing
`scripts/accept.sh` on Linux and macOS.

## Status
M0 to M5 done (2026-12-03); M6 (#7, service-business mode) in review. M6: visit event types (`needs_address`,
`travel_buffer`), `[service_area]` with postal codes, zones and a travel
table (`internal/config/service.go`), travel time in the slot engine
(`internal/slots/travel.go`, worst case for arrival windows), addresses stored
by migration `0006_service.sql`, `booking.ErrOutsideArea` (not an error page:
the owner's message, status 200, CLI exit 1), the postal-code step on visit
pages, the address in mail, `.ics` `LOCATION` and the Google event, and the
day sheet (`penciled day`, `/day/<secret>` with `[server]
day_sheet_secret_file`/`_env`). Fixture `testdata/service/`. Before that:
public booking pages (`internal/web`, `penciled serve`); confirmation,
reschedule and cancellation mail over the owner's SMTP mailbox
(`internal/mail`, `[mail]`, `penciled mail test`, `internal/testutil/fakesmtp`);
calendars: busy time from ICS feeds and Google Calendar cached in the store
(`internal/calendar`), Google write-back as a notifier, `connect google` and
`sync`, calendar states in `check` and `/healthz`, and the "Online booking is
paused" page (503) while a calendar has never synced. All on top of M2's
store/booking lifecycle and M1's config/slot engine. Last touched 2026-12-03.
Next is M7 (#8, web admin).
Issues #1 to #9 are M0 to M8.

## Commands
```bash
bash scripts/accept.sh            # the acceptance: tests (-race), gofmt, vet, staticcheck, build, goldens, live checks
go test ./...                     # unit tests only
CGO_ENABLED=0 go build -ldflags "-X main.version=v0.0.0" -o penciled ./cmd/penciled
go install honnef.co/go/tools/cmd/staticcheck@2026.2.2   # the version CI pins
./penciled init ./data            # create starter config.toml and event types
./penciled check                  # validate config and event types
./penciled types --json           # list event types
./penciled slots estimate-visit --from 2027-03-12 --to 2027-03-16 --json
./penciled slots service-visit --postal 32110   # a visit type (testdata/service): area and travel
./penciled book intro-call 2027-03-12T14:00:00Z --name Ann --email ann@example.com
./penciled book service-visit 2027-03-12T13:00:00Z --name Ann --email ann@example.com \
  --street "1 Main St" --city Town --postal 32101   # a visit needs the address
./penciled bookings --json        # upcoming confirmed; --all adds past and cancelled
./penciled reschedule 1 2027-03-12T16:00:00Z
./penciled cancel 1
./penciled serve --addr 127.0.0.1:8080
./penciled connect google         # one-time browser sign-in (see docs/google-calendar.md)
./penciled sync                   # read every calendar once; retry calendar writes
./penciled mail test              # send a test message over SMTP (defaults to owner_to)
./penciled day 2027-03-12 --json  # the day sheet; --link prints the page's secret address
# --now <RFC3339> pins the clock on slots, book, bookings, cancel, reschedule, serve, sync, check, day
```

## Pointers
- `docs/PLAN.md` — goal, feature matrix, architecture, contract, milestones, open decisions.
- `docs/config.md` — reference for `config.toml` and `types/<slug>.toml`.
- `docs/operations.md` — what `serve` does with calendars, and the `/healthz` contract.
- `docs/service-business.md` — owner's walk-through of visits, service area, travel and the day sheet.
- `docs/google-calendar.md` — owner's guide to the Google OAuth client and sign-in, with sources.
- `docs/DESIGN.md` — visual design system, layouts, tokens, and component patterns (`docs/design/` holds the staged CSS, fonts, icons, and logos).
- `docs/RESEARCH.md` — background, with a list of what was and was not checked.

## Conventions & Gotchas
- Nothing in the build or at runtime may need a paid service. Calendars are
  Google Calendar (the owner's own free OAuth client) and ICS feeds; mail is
  the owner's own SMTP mailbox.
- The web admin and the CLI edit the same config and event-type files. Settings
  live nowhere else, so a setup can be made in the browser, by hand or by an agent.
- Service areas and travel time use postal codes and tables the owner writes.
  Never call a geocoding or mapping service.
- Pure Go only (`modernc.org/sqlite`, no CGO) so cross-compiles stay one command.
- Bookings live in `<data>/penciled.db`; deleting it and running any command
  recreates it. A new table or column is a new file in
  `internal/store/migrations/` (`NNNN_name.sql`), recorded by name; never edit
  an applied one.
- The CLI and web pages go through `internal/booking` only. New busy sources and
  notifiers are registered in `cmd/penciled/wire.go`.
- A calendar that fails keeps its last busy time; one that has never synced
  blocks every slot. Never open times because a calendar is unreachable.
- Tests never contact Google or a real feed: `internal/testutil/fakeics` and
  `internal/testutil/fakegoogle` are the fakes (a handler for `httptest`, a
  tiny server under `server/` for scripts).
- Stands alone: it must install and run without any other project.
- All slot arithmetic is done in UTC with IANA zone names at the edges; never
  store or compare local wall-clock times.
- One milestone = one issue = one branch = one PR = one worker thread in its own worktree.
- Commits: `<type>: <description>`. The author is the person who ran the
  session; no tool credits and no co-author trailers.

## Not in v1
None of these is ruled out for good; each is simply not part of the first version.
- Payments at booking, SMS reminders and hosted video-meeting integrations. Each
  needs a paid or third-party service, and v1 must not.
- A hosted or managed multi-tenant service. In v1 one install serves one owner or shop.
- Native mobile apps.
