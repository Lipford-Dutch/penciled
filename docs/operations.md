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

## `GET /healthz`

Always JSON. The HTTP status says whether bookings can be taken:

| `status` | HTTP | Meaning |
|---|---|---|
| `ok` | 200 | Everything is fine. |
| `degraded` | 200 | Bookings work, but something needs attention: a calendar failed its last read and older busy time is in use, or calendar writes are waiting to be retried. |
| `unavailable` | 503 | Nothing can be booked: a calendar has never been read successfully. |

With no checks registered (no calendars configured) the body is exactly
`{"status":"ok"}`. Otherwise `checks` holds one entry per check:

```json
{
  "status": "degraded",
  "checks": {
    "calendar ics:work": {
      "ok": false,
      "status": "degraded",
      "detail": "failing: feed answered 503 Service Unavailable; using busy time from 2h ago"
    },
    "calendar google:primary": {"ok": true, "status": "ok", "detail": "ok, synced 4m ago"},
    "calendar write-back": {"ok": true, "status": "ok"}
  }
}
```

- `calendar <source>`: one per source in `config.toml` when `serve` started
  (`ics:<name>`, `google:<calendar id>`). Its `status` is `ok`, `degraded`
  (failing, older data in use) or `unavailable` (never synced). `detail` is
  the same sentence `penciled check` prints.
- `calendar write-back`: present when `[calendar.google]` is set; `degraded`
  while bookings wait to be written to or removed from Google.

`ok` is `true` exactly when that check's `status` is `ok`. The top-level
`status` is the worst of the checks. Sources added to `config.toml` get a check
after a restart; a removed source reports `ok` with "no longer in config.toml".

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

## A new data folder

`serve` on a data folder with no `config.toml` writes a minimal one and logs
`no config.toml in <dir>; wrote a starter one`. Until the owner finishes
`/admin/setup`, the public pages list no event types.
