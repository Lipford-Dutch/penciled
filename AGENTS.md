# penciled

Self-hosted scheduling and booking: one Go binary that serves booking pages,
reads free time from the owner's calendars (Google Calendar and ICS feeds) and writes confirmed appointments
back. It leads with service businesses (arrival windows, service areas, travel
time between jobs) and also does plain meeting links. For one person or a small
shop who would otherwise pay for Calendly.
"Done" for v1 is every row marked v1 in `docs/PLAN.md` §3 passing
`scripts/accept.sh` on Linux and macOS.

## Status
M0 done: scaffold builds, `penciled version` works, CI runs `scripts/accept.sh`
on Linux and macOS for non-draft PRs. Every other command answers "not
implemented yet" (exit 1). Last touched 2026-12-03. Next is M1 (#2): config,
event types and the slot engine. Issues #1 to #9 are M0 to M8.

## Commands
```bash
bash scripts/accept.sh            # the acceptance: tests (-race), gofmt, vet, staticcheck, build, goldens, live checks
go test ./...                     # unit tests only
CGO_ENABLED=0 go build -ldflags "-X main.version=v0.0.0" -o penciled ./cmd/penciled
go install honnef.co/go/tools/cmd/staticcheck@2026.2.2   # the version CI pins
```

## Pointers
- `docs/PLAN.md` — goal, feature matrix, architecture, contract, milestones, open decisions.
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
