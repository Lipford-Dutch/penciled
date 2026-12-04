# Configuration and Event-Type Files

Settings live in TOML files under the data folder (`--data <dir>` > `PENCILED_DATA` > `./data`):

```
<data>/
  config.toml
  types/
    <slug>.toml
```

Run `penciled init <dir>` to create a starter folder, and `penciled check` to validate every file. Unknown keys are rejected so typos are caught early.

## `config.toml`

```toml
[business]
name = "Fixture Plumbing & Heating"
time_zone = "America/New_York"
```

| Key | Required | Description |
|---|---|---|
| `business.name` | yes | Display name for the business or owner. |
| `business.time_zone` | yes | Default IANA time zone (for example `America/New_York`, `Europe/London`, `UTC`). `"Local"` is rejected. |

### `[server]` (optional)

Used by the web server (from M3) and for links in pages and mail.

```toml
[server]
addr = "127.0.0.1:8080"
base_url = "https://book.example.com"
```

| Key | Required | Default | Description |
|---|---|---|---|
| `server.addr` | no | `"127.0.0.1:8080"` | Listen address, `host:port`. |
| `server.base_url` | no | `http://<addr>` | The public address of the booking pages: an absolute `http` or `https` URL with no trailing slash, query or fragment. A path is allowed (`https://example.com/book`). When `addr` has no host or `0.0.0.0`, the default uses `localhost`. |

### Secrets

Settings that need a secret (a mail password, an OAuth client secret) never hold
the value itself. They take a key pair, and exactly one of the two must be set:

| Key | Meaning |
|---|---|
| `<name>_file` | Path relative to the data folder, conventionally `secrets/<name>`. The file must not be readable by group or others (`chmod 600`). Trailing line breaks are ignored. |
| `<name>_env` | The name of an environment variable holding the value. |

```toml
password_file = "secrets/smtp_password"
# or
password_env = "PENCILED_SMTP_PASSWORD"
```

### `[mail]` (optional)

Sends confirmation, reschedule and cancellation emails (plain text, HTML, and an
`invite.ics` attachment) to the visitor and the owner over the owner's SMTP
mailbox. Omit the `[mail]` table to turn mail off: bookings still work and
`penciled check` reports `mail: not configured`.

| Key | Required | Default | Description |
|---|---|---|---|
| `mail.host` | yes | — | SMTP server hostname or IP address. |
| `mail.port` | yes | — | SMTP server port (`1` to `65535`; typically `587` for STARTTLS or `465` for implicit TLS). |
| `mail.security` | no | `"starttls"` | `"starttls"`, `"tls"` (implicit TLS), or `"none"`. `"none"` is only allowed for a loopback host (`localhost`, `127.0.0.1`, `::1`). Certificate verification is always on. |
| `mail.username` | no | — | SMTP login username. Omit together with `password_file`/`password_env` for an unauthenticated local relay. |
| `mail.password_file` | if `username` | — | Relative path to a `chmod 600` file holding the SMTP password. Required (or `password_env`) when `username` is set; forbidden when `username` is empty. |
| `mail.password_env` | if `username` | — | Environment variable name holding the SMTP password. |
| `mail.from` | yes | — | Sender address, optionally with a display name (for example `"Fixture Plumbing <bookings@example.com>"`). |
| `mail.owner_to` | no | `mail.from` | Address where the owner's copy of each booking email is sent. |

#### Worked example (Fastmail)

```toml
[mail]
host = "smtp.fastmail.com"
port = 465
security = "tls"
username = "owner@example.com"
password_file = "secrets/smtp_password"
from = "Fixture Plumbing <bookings@example.com>"
owner_to = "owner@example.com"
```

Create the password file so only the owner can read it:

```bash
mkdir -p ./data/secrets
chmod 700 ./data/secrets
printf '%s\n' 'your-app-password' > ./data/secrets/smtp_password
chmod 600 ./data/secrets/smtp_password
```

Most mailbox providers (Fastmail, Gmail, iCloud Mail, Outlook) require an **app
password** rather than your account login password when two-factor
authentication is enabled. Generate one in your mailbox provider's security
settings, store it in `secrets/smtp_password` (or an environment variable via
`password_env`), and verify it with `penciled check` and `penciled mail test`.

## `types/<slug>.toml`

The file name without `.toml` is the event type's slug and URL path. It must match `[a-z0-9][a-z0-9-]*`. The slugs `b`, `static`, `healthz` and `admin` are reserved and rejected by `penciled check`.

| Key | Required | Default | Description |
|---|---|---|---|
| `name` | yes | — | Display name of the event type. |
| `kind` | yes | — | `"exact"` (exact start times) or `"window"` (arrival windows). |
| `length` | yes | — | Job or meeting duration as a Go duration in whole minutes (for example `"30m"`, `"1h"`). Must be `> 0`. |
| `step` | no | `length` | `exact` only. Interval between offered start times in whole minutes (`> 0`). |
| `buffer_before` | no | `"0m"` | Prep time before a booking, in whole minutes (`>= 0`). |
| `buffer_after` | no | `"0m"` | Buffer after a booking, in whole minutes (`>= 0`). |
| `minimum_notice` | no | `"0m"` | Minimum lead time from now before a slot can be booked, in whole minutes (`>= 0`). |
| `how_far_ahead` | yes | — | Booking horizon in whole days, written `"<N>d"` (for example `"21d"`). Must be `> 0`. |
| `daily_cap` | no | `0` | Maximum bookings per local day (`0` = no cap). |
| `time_zone` | no | `business.time_zone` | Optional IANA time zone override for this event type. |
| `enabled` | no | `true` | Set to `false` to pause an event type without deleting its file. |

### `[hours]`

Weekly working hours in local wall-clock time, keyed by `mon`, `tue`, `wed`, `thu`, `fri`, `sat`, `sun`. Each value is a list of `"HH:MM-HH:MM"` ranges (`00:00` to `24:00`, end after start).

```toml
[hours]
mon = ["09:00-12:00", "13:00-17:00"]
fri = ["09:00-12:00"]
```

### `[[windows]]` (`kind = "window"` only)

At least one window is required when `kind = "window"` (and forbidden when `kind = "exact"`).

| Key | Required | Default | Description |
|---|---|---|---|
| `start` | yes | — | Local window start `"HH:MM"`. |
| `end` | yes | — | Local window end `"HH:MM"` (after `start`). |
| `capacity` | yes | — | Number of jobs the window can take (`> 0`). |
| `days` | no | every day with `[hours]` | Optional list of weekdays (`mon`..`sun`) when this window applies. |

```toml
[[windows]]
start = "08:00"
end = "10:00"
capacity = 2
```

## Bookings database

Bookings are not settings: they live in `<data>/penciled.db` (SQLite, with
`penciled.db-wal` and `penciled.db-shm` beside it while in use). It is created on
first use; deleting it removes every booking and the next command starts empty.

## Testing Aid

`slots`, `book`, `bookings`, `cancel` and `reschedule` accept `--now <RFC3339>` (for example `--now 2027-03-01T12:00:00Z`) to pin the clock for deterministic testing and goldens. It sets the minimum-notice and horizon reference, what counts as upcoming, and the stored created and updated times.
