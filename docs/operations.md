# Running penciled

## `penciled serve` and calendars

When calendars are configured (`[calendar]` in `config.toml`), `serve` reads
every calendar once before it starts answering requests. That first read
takes at most 30 seconds. If it fails or runs out of time, `serve` logs the
error and starts anyway: a calendar that has never been read offers no times,
so nothing can be double booked. After that `serve` reads every calendar again
every `calendar.refresh` (15 minutes by default) and retries calendar writes
that failed, until it stops. With no calendars configured it does none of this
and logs nothing about calendars.

While a calendar has never been read, visitors see "Online booking is paused"
(HTTP 503) on the booking and reschedule pages instead of open times. The list
of services and existing bookings' pages still work, and cancelling still
works. The cause goes to the log, never to the visitor.

## Stopping

When it is asked to stop, `serve` finishes the requests it is answering (up to
10 seconds), starts waiting emails for up to 5 seconds more, and finishes the
email it is sending (up to 30 seconds). Usually that takes less than a second.
`compose.yaml` and `penciled.service` allow it 60 seconds. If it is ended sooner,
an email that was being sent is sent again after the next start, because nobody
can know whether it arrived. See
[Updating](updating.md#if-you-installed-v034-or-earlier) for an installation from
before that.

## The public address and restore protection

With no `base_url` (in `config.toml` or `PENCILED_BASE_URL`), the public
address is derived from the address `serve` actually listens on: the `--addr`
flag, then `PENCILED_ADDR`, then `[server] addr`. So `serve --addr
127.0.0.1:3791` puts `http://127.0.0.1:3791` in emailed links, the dashboard
link, the Google redirect URI and the agent endpoints. A wildcard host
(`0.0.0.0`, `::`) becomes `localhost`. The derived address is never written
to `config.toml`.

penciled records the public address it last sent from in `penciled.db`. Only
`serve` compares it with the configured one, at start and when Settings are
saved in the admin. Every other command (`check`, `outbound status`, `book`,
`sync`, `mail test` ...) only reads the pause state, so running one from a
shell without the server's environment never pauses a live server. Commands
that send (`mail test`, `sync`) still respect a pause.

- A loopback or `localhost` address, including the built-in default
  `http://127.0.0.1:3003` and the desktop app's, is never recorded. Moving
  from one of them to a real address is first setup, not a restore.
- Moving from a recorded real address to any other address pauses emails,
  reminders, Google Calendar and CalDAV writes, and webhooks until the owner
  resumes. That covers a production backup started at a staging address and
  a production data folder copied onto a laptop and run on `127.0.0.1`.

While paused, every admin page shows a banner with what is held and a
**Resume sending** button. It leads to a confirm page listing the held
emails, calendar writes and webhook deliveries; confirming records the
configured public address and sends them. `penciled outbound resume` does the
same from the command line, using that shell's environment.

## `GET /healthz`

Always JSON with a single `status` field. The HTTP status says whether bookings
can be taken:

| `status` | HTTP | Meaning |
|---|---|---|
| `ok` | 200 | Everything is fine. |
| `degraded` | 200 | Bookings work, but something needs attention: a calendar failed its last read and older busy time is in use, or calendar writes are waiting to be retried. |
| `unavailable` | 503 | Nothing can be booked: a calendar has never been read successfully. |

Public `/healthz` intentionally returns **aggregate status only**:

```json
{"status":"ok"}
```

```json
{"status":"degraded"}
```

```json
{"status":"unavailable"}
```

Because `/healthz` is unauthenticated, it never includes per-source names,
calendar IDs, owner addresses, or raw error messages. The top-level `status` is
the worst across all active checks (every configured calendar source and, when
`[calendar.google]` is set or a `[[calendar.caldav]]` calendar has
`write = true`, the calendar write-back queue).

For per-calendar status, sync ages, write-back queues, and error details, run
CLI diagnostics (`penciled check` or `penciled sync`) or sign in to `/admin`.

## `penciled healthcheck`

```
penciled healthcheck [--url <url>]
```

GETs `/healthz` and exits 0 when it answers 200 (`ok` or `degraded`), and 1
when it answers anything else (`unavailable` is 503) or cannot be reached
within 5 seconds. Without `--url` it asks the address `serve` listens on:
`PENCILED_ADDR`, else `server.addr` in `config.toml`, else `127.0.0.1:3003`,
with an unspecified host (`0.0.0.0`, `::`) replaced by loopback. It needs no
shell or `curl`, so the container image's `HEALTHCHECK` runs it: a container
is unhealthy while nothing can be booked.

## Public booking limits

The booking page takes at most 5 bookings an hour from one internet address
and 3 upcoming bookings for one email address, and lets a visitor move one
booking 5 times. Each is a `[server]` key ([config.md](config.md)) and a field
under Settings in the admin; 0 turns one off. A visitor over a limit gets a
429 with a plain sentence.

## Signing in to the admin

- Sessions last 30 days, extended on use up to 90 days, and are stored as
  SHA-256 hashes in `penciled.db`. Changing the password ends them all.
- Sign-in attempts are limited: 5 failures per address and 30 across all
  addresses in 15 minutes. Behind a reverse proxy on the same machine or a
  private network (Caddy, a Cloudflare Tunnel, a Docker network), the address
  counted is the visitor's, taken from the last entry the proxy adds to
  `X-Forwarded-For`, so a stranger's wrong guesses do not lock you out. When
  penciled is reached directly, that header is ignored.
- The sign-in cookies are marked `Secure` when the request arrived over https:
  TLS on the connection, or `X-Forwarded-Proto: https` from one of those
  trusted proxies. A plain-http request, such as the desktop app's on
  `127.0.0.1`, gets cookies without it, whatever the public address is.
- Files under `secrets/` have mode `0600`.
- The desktop app opens the setup page with the setup code filled in. That
  needs `PENCILED_SETUP_PREFILL=1` (which only the app sets), a code from
  `PENCILED_SETUP_CODE`, a request straight from this computer with no proxy
  headers, and the same code in the page's address. A server install always
  asks for the code.

## A new data folder

`serve` on a data folder with no `config.toml` writes a minimal one and logs
`no config.toml in <dir>; wrote a starter one`. Until the owner finishes
`/admin/setup`, the public pages list no event types.
