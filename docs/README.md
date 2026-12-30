# penciled documentation

These files are also built into a site with MkDocs (`mkdocs.yml` at the
repository root; `index.md` is its home page). Preview it with
`pip install -r docs/requirements.txt && mkdocs serve`.

For owners:

| Guide | What is in it |
|---|---|
| [install.md](install.md) | Install (download or Docker), first-run setup, services, service area, calendars and email; then the same by files and commands |
| [on-the-internet.md](on-the-internet.md) | A public `https` address: a reverse proxy or a Cloudflare Tunnel |
| [backup.md](backup.md) | Backing up the program or Docker, restoring, and checking the restored copy |
| [updating.md](updating.md) | Updating the program or Docker, and going back to an older version |
| [admin.md](admin.md) | The admin at a glance, with a task list |
| [guide/](guide/) | One page per task: first-run setup, services, your day, appointments, customers, days off, calendars and email, settings, what customers see, booking on your website, crews, when something is wrong |
| [DESKTOP.md](DESKTOP.md) | The desktop app: setting up, using it with a server, backup, updating, how it works |
| [service-business.md](service-business.md) | Going to your customers: visits, arrival windows, service areas, travel time and the schedule |
| [google-calendar.md](google-calendar.md) | Creating your own Google sign-in key and connecting your calendar |
| [caldav.md](caldav.md) | Connecting Apple iCloud, Fastmail, Nextcloud and other CalDAV calendars |
| [config.md](config.md) | Every setting in `config.toml` and `types/<slug>.toml`, environment variables and secrets |
| [reference/command-line.md](reference/command-line.md) | Every command, its flags and exit codes |
| [api.md](api.md) | The owner's REST API at `/api/v1`: `pen_v1_` tokens and scopes, endpoints, errors |
| [operations.md](operations.md) | What `serve` does with calendars, `/healthz` and `penciled healthcheck`, sign-in sessions and limits |

For developers:

| Document | What is in it |
|---|---|
| [PLAN.md](PLAN.md) | Goal, feature matrix, architecture, CLI and HTTP contract, milestones, decisions |
| [DESIGN.md](DESIGN.md) | Visual design system and words; [design/](design/) holds the logos, app icon and fonts |
| [RESEARCH.md](RESEARCH.md) | Background research, and what was and was not checked |

Elsewhere in the repository: `deploy/penciled.service` (systemd unit),
`Dockerfile` and `compose.yaml`, `scripts/build-release.sh` (release
archives), `scripts/accept.sh` (the acceptance) and `THIRD_PARTY_NOTICES.md`.
