# Command line

Everything here can also be done in the [admin](../admin.md). The commands are
for scripts, for checking an install, and for a server you reach by terminal.

Run them on the computer penciled runs on, while it runs or not:

- downloaded program: `./penciled <command>`, in the folder that holds `data`;
- systemd: `runuser -u penciled -- env PENCILED_DATA=/var/lib/penciled penciled
  <command>`, as root;
- Docker: `docker compose exec penciled /penciled <command>`, in the `penciled`
  folder.

`penciled help` prints the full list. In these commands a service is called an
event type, and is named by the last part of its link: `intro-call`.

## For every command

| Flag | What it does |
|---|---|
| `--data <folder>` | The data folder. Without it: `PENCILED_DATA`, then `./data`. |
| `--json` | Prints the answer as JSON, for scripts. The commands that take it are marked below. |
| `--now <time>` | Pretends it is another time, for testing. Not for daily use. |

Dates are `2027-03-12`. A start time is written with its time zone:
`2027-03-12T14:00:00Z` is 14:00 UTC, and `2027-03-12T09:00:00-05:00` is the same
moment in New York.

## Setting up and checking

| Command | What it does |
|---|---|
| `init <folder>` | Makes a data folder with sample settings and two services. |
| `check` | Reads every setting and names the file and setting that is wrong. Also shows the state of calendars and email. |
| `admin password` | Sets the owner password and signs out every browser. Asks twice, or reads it from a pipe. |
| `serve` | Runs penciled. `--addr <host:port>` chooses where it listens. Only one can run on a data folder. `--restore` starts with sending paused, for a restored backup. |
| `healthcheck` | Asks the running penciled whether it can take bookings. `--url <address>` asks another address. See [Operations](../operations.md#penciled-healthcheck). |
| `version` | Prints the version. |

```console
$ penciled check
ok (2 event types)
mail: not configured
```

## Appointments

| Command | What it does |
|---|---|
| `types` | Lists your services. `--json` |
| `slots <service>` | Lists the open times. `--from` and `--to` choose the dates. `--postal <code>` shows what a customer there is offered. `--json` |
| `book <service> <start>` | Books a time. Needs `--name` and `--email`. `--json` |
| `bookings` | Lists upcoming appointments. `--all` adds past and cancelled ones. `--json` |
| `day [<date>]` | Prints one day's schedule; today without a date. `--crew <name>` shows one crew, by its short name. `--json` |
| `reschedule <number> <start>` | Moves an appointment to another open time. `--json` |
| `cancel <number>` | Cancels an appointment. |

The number is the first thing on each line of `bookings`. Booking, moving and
cancelling here emails the customer and changes your calendar, as in the admin.

```console
$ penciled slots estimate-visit --postal 32110 --from 2027-03-12 --to 2027-03-12
2027-03-12 08:00 EST to 10:00 (2 left)
2027-03-12 10:00 EST to 12:00 (2 left)
2027-03-12 13:00 EST to 15:00 (1 left)
$ penciled book estimate-visit 2027-03-12T13:00:00Z --name "Bob Lane" --email bob@example.com \
    --phone "555 010 0143" --street "1 Main St" --city Northtown --postal 32101
booked 1: estimate-visit 2027-03-12 08:00 EST to 10:00, Bob Lane <bob@example.com>, 1 Main St, Northtown 32101
```

`book` then prints two tokens, which are the customer's private links to cancel
and to move the appointment. Do not share them with anyone else.

More for `book`:

| Flag | When |
|---|---|
| `--phone`, `--street`, `--city`, `--postal` | All four for a visit. `--phone` also when you call the customer. |
| `--meeting <way>` | The service has several ways to meet: `video`, `we_call`, `you_call`, `office` or `other`. |
| `--answer <question>=<answer>` | The service asks questions. Repeat it for each one. The name of a question is its `id` in the [service's file](../config.md#question-optional). |
| `--crew <name>` | To choose the crew yourself. |
| `--zone <time zone>` | The customer's time zone, such as `America/Chicago`. |
| `--note <text>` | A note from the customer. |

## Calendars and email

| Command | What it does |
|---|---|
| `sync` | Reads every calendar now, and tries failed calendar changes again. |
| `connect google` | Signs in to Google once, in a browser. `--no-browser` only prints the address to open. `--disconnect` removes the sign-in. See [Google Calendar](../google-calendar.md). |
| `caldav test [<name>]` | Signs in to your iCloud or other CalDAV calendars and says whether it worked. See [Apple iCloud and CalDAV](../caldav.md). |
| `mail test [<address>]` | Sends a test email, to you unless you give an address. |

## Pausing what penciled sends

| Command | What it does |
|---|---|
| `outbound status` | Says whether sending is paused, and how much is waiting. `--json` |
| `outbound pause` | Holds emails, calendar changes and webhooks. `--reason <text>` notes why. `--json` |
| `outbound resume` | Sends what was held, and goes on. `--json` |

Use these around a restore: see
[Backup and restore](../install.md#10-backup-and-restore).

## Tokens and AI agents

| Command | What it does |
|---|---|
| `tokens create --name <name>` | Makes a token for the [API](../api.md) and shows it once. `--scope` is `read` (the default), `book` or `admin`, or several with commas. `--json` |
| `tokens list` | Lists the tokens, without showing them. `--json` |
| `tokens revoke <number>` | Stops a token at once. `--json` |
| `mcp` | Lets an AI agent on this computer work with your appointments. The agent's program starts it, not you. It has full `admin` access unless you limit it, for example with `--scope read`. |

## Exit codes

For scripts:

| Code | Meaning |
|---|---|
| 0 | It worked. |
| 1 | Something went wrong. The message says what. |
| 2 | The command was typed wrong. |
| 3 | There is no such appointment, service or token. |
| 4 | That time is not open. |
