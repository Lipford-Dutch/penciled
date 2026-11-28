# penciled

Self-hosted scheduling and booking: one Go binary that serves booking pages,
reads free time from the owner's calendars (Google Calendar and ICS feeds) and writes confirmed appointments
back. It leads with service businesses (arrival windows, service areas, travel
time between jobs) and also does plain meeting links. For one person or a small
shop who would otherwise pay for Calendly.
"Done" for v1 is every row marked v1 in `docs/PLAN.md` §3 passing
`scripts/accept.sh` on Linux and macOS.

## Status
planned, no code yet. Last touched 2026-11-28. `docs/PLAN.md` is a draft: the
decisions in its §9 are Keith's and are not settled.

## Commands
```bash
bash scripts/accept.sh   # the acceptance; passes once M0 lands (needs go.mod and cmd/penciled)
```

## Pointers
- `docs/PLAN.md` — goal, feature matrix, architecture, contract, milestones, open decisions.
- Origin of the idea: `~/Projects/project-ideas/ideas/scheduling-booking/`.
- Session logs: `~/Projects/worklog/projects/penciled.md` (not in this repo).

## Conventions & Gotchas
- Nothing in the build or at runtime may need a paid service. Calendars are
  Google Calendar (the owner's own free OAuth client) and ICS feeds; mail is
  the owner's own SMTP mailbox.
- The web admin and the CLI edit the same config and event-type files. Settings
  live nowhere else, so a setup can be made in the browser, by hand or by an agent.
- Service areas and travel time use postal codes and tables the owner writes.
  Never call a geocoding or mapping service.
- Pure Go only (`modernc.org/sqlite`, no CGO) so cross-compiles stay one command.
- Stands alone: it must install and run without `hoist` or any other repo of Keith's.
- All slot arithmetic is done in UTC with IANA zone names at the edges; never
  store or compare local wall-clock times.
- One milestone = one issue = one branch = one PR = one worker thread in its own worktree.
- Commits: `<type>: <description>`, author @ContractorKeith only.

## Out of Scope
- Payments at booking, SMS reminders, hosted video-meeting integrations: each
  needs a paid or third-party service.
- A hosted multi-tenant service. One install serves one owner or shop.
