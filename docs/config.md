# Configuration and Event-Type Files

Settings live in TOML files under the data folder (`--data <dir>` > `PENCILED_DATA` > `./data`):

```
<data>/
  config.toml
  types/
    <slug>.toml
```

Run `penciled init <dir>` to create a starter folder with samples, and `penciled check` to validate every file. `penciled serve` on a folder without `config.toml` (a new install, an empty container volume) writes a minimal one (`name = "My business"`, `time_zone = "UTC"`) and the first-run setup at `/admin/setup` fills it in. Unknown keys are rejected so typos are caught early. The web admin (`/admin`) reads and writes these exact files in a canonical layout; hand-written comments in a file are not kept if the admin later saves that file.

## `config.toml`

```toml
[business]
name = "Fixture Plumbing & Heating"
time_zone = "America/New_York"
time_format = "12h"
mode = "both"
```

| Key | Required | Description |
|---|---|---|
| `business.name` | yes | Display name for the business or owner. |
| `business.phone` | no | Your phone number. Visitors see it, as a link to call, when booking is paused or a page cannot be shown. |
| `business.email` | no | Your public email address, shown in the same places. |
| `business.office_address` | no | Your office address on one line (at most 500 characters). Services that meet "At our office" use it unless they give their own `address`; customers see it only after booking. |
| `business.time_zone` | yes | Default IANA time zone (for example `America/New_York`, `Europe/London`, `UTC`). `"Local"` is rejected. |
| `business.time_format` | no | `"12h"` (default, e.g. `1:30 PM`) or `"24h"` (e.g. `13:30`). Used on public pages, mail, the day sheet (`penciled day` text output and `/admin/day`) and the admin. Other CLI text output stays 24-hour, and `--json` output is unaffected. |
| `business.mode` | no | How you meet customers: `"meetings"` (video, phone or your office), `"visits"` (at the customer's address) or `"both"`. A missing value means `"both"`, so older files load unchanged. With `"meetings"` the web admin hides the service area, zones and travel, crews, the "At your address" meeting method and the On the way and Done actions; nothing is removed, and booking pages, the CLI and the API work the same in every mode. First-run setup sets it; change it under Settings → Business. |
| `business.holidays` | no | National holiday preset to treat as closed days: `""` (default, none) or `"us"` (US federal holidays computed by rule for any year, including Saturday-to-Friday and Sunday-to-Monday observed-day shifts). Holidays close every service and crew like a closed `[[override]]`; an explicit `[[override]]` for the same date wins. |

### `[[override]]` (optional)

Use one entry per date in `config.toml`. Each entry replaces the weekly
schedule for **all event types** on that date in `business.time_zone`, even
when a type has its own time zone.

```toml
[[override]]
date = "2027-11-25"
label = "Thanksgiving"
closed = true

[[override]]
date = "2027-11-27"
hours = ["09:00-12:00", "13:00-15:00"]
```

Quote dates as `YYYY-MM-DD`. The optional label is a single line of up to 80
characters. Choose either `closed = true` or one or more non-overlapping
`HH:MM-HH:MM` ranges. Each end must follow its start. Use `24:00` only as
an end. Delete the entry to restore weekly hours.

Custom hours can open a weekend. Exact slots start at each range's opening
and advance by the event type's step. Arrival windows must fit entirely
inside one range and still obey explicit weekday restrictions. A holiday
also blocks weekly slots that would run into it from another time zone.
Notice, horizon, buffers, daily caps, capacity, travel and calendar conflicts
still apply. Existing bookings do not move.

### `[[crews]]` (optional)

Add two or more `[[crews]]` entries when your shop runs multiple trucks or
technicians under one owner login. When `[[crews]]` is omitted, penciled runs
in single-crew mode with zero crew UI chrome.

```toml
[[crews]]
slug = "truck-1"
name = "Truck 1"
calendars = ["ics:truck-1"]

[crews.hours]
mon = ["08:00-16:00"]
tue = ["08:00-16:00"]

[[crews.override]]
date = "2027-03-15"
label = "Truck 1 off"
closed = true

[[crews]]
slug = "truck-2"
name = "Truck 2"
calendars = ["ics:truck-2"]
```

| Key | Required | Description |
|---|---|---|
| `slug` | yes | Unique identifier (`[a-z0-9][a-z0-9-]*`, up to 64 chars). |
| `name` | yes | Display name shown on day sheets and in the admin (up to 80 chars). |
| `active` | no | `true` by default; `false` pauses the crew for new bookings. |
| `calendars` | no | Configured busy calendar source names bound to this crew (e.g. `"ics:truck-1"`, `"caldav:truck-1"`, `"google:primary"`). A calendar bound to one crew blocks only that crew; unbound calendars apply to every crew. |
| `[crews.hours]` | no | Optional per-crew weekly hours (`mon`..`sun`). When set, offered times are the overlap of the service's weekly hours and the crew's weekly hours; arrival windows must fit inside the crew's hours for that day. When omitted, the crew uses the service's weekly hours. |
| `[[crews.override]]` | no | Optional per-crew date overrides. When both the shop (or a national holiday) and a crew have an override on the same date, their hours are intersected so a closed day on either side closes it. |

A service may also set `crews = ["truck-1", "truck-2"]` in
`types/<slug>.toml` to restrict which crews can take that service (leaving it
empty allows every active crew). A slot is open if at least one eligible crew
is free, and booking assigns an available crew inside the booking transaction.
`daily_cap` is counted across every crew for the day.

### `[server]` (optional)

Used by the web server and for links in pages and mail.

```toml
[server]
addr = "127.0.0.1:3003"
base_url = "https://book.example.com"
```

| Key | Required | Default | Description |
|---|---|---|---|
| `server.addr` | no | `"127.0.0.1:3003"` | Listen address, `host:port`. |
| `server.trusted_proxies` | no | `[]` | IP addresses or ranges (`"172.17.0.0/16"`) of reverse proxies whose `X-Forwarded-For` is believed, so that limits count the visitor and not the proxy. One on the same machine is always believed. |
| `server.max_bookings_per_ip` | no | `5` | Bookings one internet address may make in an hour. `0` is no limit. |
| `server.max_upcoming_per_email` | no | `3` | Upcoming confirmed bookings one email address may hold. `0` is no limit. |
| `server.max_reschedules_per_booking` | no | `5` | Times a visitor may move one booking. `0` is no limit. |
| `server.base_url` | no | `http://<addr>` | The public origin of the booking pages: an absolute `http` or `https` URL with a host and optional port, and no credentials, path, trailing slash, query or fragment (for example `https://book.example.com` or `http://localhost:3003`). When `addr` has no host or `0.0.0.0`, the default uses `localhost`. |
| `server.agent_discovery` | no | `true` | Serve public zero-PII agent discovery endpoints (`GET /llms.txt` and `GET /.well-known/penciled.json`). Set to `false` to return `404`. |

The three limits guard the public booking page and can be changed in the admin
under Settings. They do not apply to bookings made from the command line. The
booking form also has a hidden field that only a bot fills in; a form sent
with it filled in is refused.

`addr` and `base_url` can also come from the environment, which wins over the file:
`PENCILED_ADDR` for `addr` and `PENCILED_BASE_URL` for `base_url`. `penciled
serve --addr` wins over both. So the order is flag > environment > file >
default. A value from the environment is never written into the file when the
admin saves `config.toml`, and an invalid one is reported as
`environment: PENCILED_ADDR: ...` by `penciled check`. An empty variable
counts as unset.

#### Upgrading from a path-based `base_url`

Earlier versions accepted a path prefix in `server.base_url` (such as
`https://example.com/book`), even though penciled serves all routes from the
root (`/<slug>`, `/admin`, `/healthz`). Path-based `base_url` values are now
rejected by `penciled check`, `penciled serve`, and the web admin. To upgrade:

1. Host penciled on its own origin (for example a dedicated subdomain like
   `https://book.example.com`, or `http://localhost:3003` locally) and update
   your reverse proxy so requests go to penciled at `/`.
2. Update `server.base_url` in `config.toml` (or `PENCILED_BASE_URL` in your
   environment / Compose / systemd unit) to the origin with no path or trailing
   slash.
3. If you use Google Calendar web OAuth, add the updated redirect URI
   `<base_url>/admin/calendars/google/callback` to your Google Cloud OAuth
   client, then run `penciled check` to verify the configuration.

### Environment variables

| Variable | Meaning |
|---|---|
| `PENCILED_DATA` | The data folder, when `--data` is not given. Default `./data`. |
| `PENCILED_ADDR` | Listen address, over `server.addr`. The container image sets `0.0.0.0:3003`. |
| `PENCILED_BASE_URL` | Public address, over `server.base_url`. |
| `PENCILED_TRUSTED_PROXIES` | Comma-separated addresses or ranges, in addition to `server.trusted_proxies`. |
| `PENCILED_AGENT_DISCOVERY` | `true` or `false` (`1`/`0`), over `server.agent_discovery`. Controls `/llms.txt` and `/.well-known/penciled.json`. |
| `PENCILED_PORT` | Docker Compose only: the port published on this computer. Default `3003`. |
| `PENCILED_SETUP_CODE` | While no owner password exists, `/admin/setup` asks for a setup code: this one if set, otherwise one `penciled serve` makes at each start and prints in its log. See [The setup code](guide/first-run.md#the-setup-code). |
| `PENCILED_RESTORE` | `1` pauses mail, webhooks and calendar changes when `penciled serve` starts, for the first start of a restored backup. Remove it afterwards. See [Backup and restore](install.md#10-backup-and-restore). |
| `PENCILED_ALLOW_LOCAL_FEEDS` | `1` lets penciled read ICS feeds and CalDAV calendars on this computer or your private network, which it otherwise refuses. Set it only for a calendar server of your own. |
| `PENCILED_ALLOW_LOCAL_WEBHOOKS` | `1` lets webhooks use plain HTTP and reach this computer or your private network. See [Webhooks](#webhooks). |
| any name in `*_env` | A secret named by a `<name>_env` key (see [Secrets](#secrets)). |

### `[calendar]` (optional)

Busy time is read from ICS feeds, CalDAV calendars (Apple iCloud, Fastmail,
Nextcloud ...) and Google Calendar and cached in the database. A slot that
overlaps busy time is not offered. Bookings can be written to a Google
calendar and to one CalDAV calendar.

```toml
[calendar]
refresh = "15m"

[[calendar.ics]]
name = "work"
url = "https://calendar.example.com/private/abc123/basic.ics"

[[calendar.ics]]
name = "hey"
url = "webcal://app.hey.com/calendar/feed/xyz.ics"

[[calendar.caldav]]
name = "icloud"
url = "https://p42-caldav.icloud.com/1234567890/calendars/home/"
username = "you@icloud.com"
password_file = "secrets/caldav_icloud_password"
busy = true
write = false

[calendar.google]
client_id = "1234-abc.apps.googleusercontent.com"
client_secret_file = "secrets/google_client_secret"
busy = ["primary", "team@group.calendar.google.com"]
write = "primary"
```

| Key | Required | Default | Description |
|---|---|---|---|
| `calendar.refresh` | no | `"15m"` | How often `serve` reads every calendar again. A Go duration of at least `"1m"`. |
| `calendar.ics[].name` | yes | — | A short unique name for the feed, matching `[a-z0-9][a-z0-9-]*`. The source is shown as `ics:<name>`. |
| `calendar.ics[].url` | yes | — | The feed address: `http`, `https`, or `webcal` (read as `https`). A private feed address is a secret: penciled never repeats it in errors. |
| `calendar.caldav[].name` | yes | — | A short unique name, matching `[a-z0-9][a-z0-9-]*`. The source is shown as `caldav:<name>`. |
| `calendar.caldav[].url` | yes | — | The address of one calendar collection. `https`, or `http` only for `localhost` or a loopback or private IP address. A trailing `/` is added. See [caldav.md](caldav.md) for finding it. |
| `calendar.caldav[].username` | yes | — | The sign-in name; for iCloud, your Apple Account email. |
| `calendar.caldav[].password_file` / `password_env` | one | — | The password (for iCloud an app-specific password), as a [secret reference](#secrets). |
| `calendar.caldav[].busy` | no | `true` | Read the calendar's events as busy time. |
| `calendar.caldav[].write` | no | `false` | Write confirmed bookings to this calendar. At most one CalDAV calendar may set it. A calendar must set `busy`, `write` or both. |
| `calendar.google.client_id` | yes | — | The client ID of your own OAuth client. See [google-calendar.md](google-calendar.md). |
| `calendar.google.client_secret_file` / `client_secret_env` | one | — | The client secret, as a [secret reference](#secrets). |
| `calendar.google.busy` | no | `["primary"]` | Ids of the calendars whose events are busy time. `[]` reads none. Each is shown as `google:<id>`. |
| `calendar.google.write` | no | `"primary"` | Id of the calendar bookings are written to. `""` turns writing off. |

How busy time is read:

- The window is from a day before now to a day after the furthest any event
  type books ahead (`how_far_ahead`).
- In a feed, recurring events are expanded with their `RRULE`, `RDATE`,
  `EXDATE` and moved or cancelled occurrences (`RECURRENCE-ID`). An all-day
  event blocks the whole local day in `business.time_zone`. A floating time
  is read in `business.time_zone`. A `TZID` must be an IANA zone name; an
  unknown one fails the sync rather than guessing.
- Events marked cancelled (`STATUS:CANCELLED`, Google `cancelled`), free
  (`TRANSP:TRANSPARENT`, Google *Free*) or declined by you (Google) are not busy.
- penciled's own booking events are never busy time, whether read through the
  Google API, over CalDAV, or through the calendar's ICS address. Otherwise a window that
  takes two jobs would close after its first booking.
- A feed is read with a 30 second timeout, at most 5 redirects and at most
  10 MB. A CalDAV calendar is read with one `REPORT` (`calendar-query` for
  events in the window), a 30 second timeout, at most 5 redirects that stay on
  `https` and at most 20 MB.
- A feed is known by its name and its address together. Change a feed's
  `url`, or remove a feed and add another under the same name, and it counts
  as never read until the new address has been read once: what the old
  address said is dropped. The same holds for a CalDAV calendar's `url` and
  `username`.

When a calendar can't be read, penciled keeps the busy time it last read and
records the error. **It never opens times because a calendar failed.** A
calendar that has never been read successfully blocks everything: no slots
are offered and no bookings taken until `penciled sync` (or `serve`) reads it.
`penciled check` prints the state of each calendar and exits 1 while one is
failing or has never synced. `penciled serve` reads the calendars itself and reflects their aggregate status
on `/healthz` (without exposing source names or error details); see
[operations.md](operations.md).

The Google sign-in made by `penciled connect google` is stored in
`secrets/google-token.json` (mode 600, folder 700). It never appears in this
file or in the database.

### `[service_area]` (optional)

Where the business goes for visits: event types with `needs_address = true`.
A visitor gives their postal code before any time is shown; a code outside
the area is told `outside_message` and nothing can be booked. Zones and a
travel table set the travel time kept between jobs. Nothing is looked up from
a map or geocoding service: the codes and minutes are the ones you write.
See [service-business.md](service-business.md) for a walk-through.

```toml
[service_area]
postal_codes = ["321", "32204"]
outside_message = "We do not travel to that area yet. Call us on 555 0142."

[[service_area.zones]]
name = "north"
postal_codes = ["3210"]

[[service_area.zones]]
name = "south"
postal_codes = ["3211", "32204"]

[[service_area.travel]]
from = "north"
to = "south"
minutes = 45
```

| Key | Required | Default | Description |
|---|---|---|---|
| `service_area.postal_codes` | no | `[]` | Codes or prefixes served. `"321"` covers every code starting `321`. Empty or absent means no limit. |
| `service_area.outside_message` | no | "We do not travel to your area yet. Please get in touch with us directly." | What a visitor outside the area is told, on the page and by `penciled book`. At most 500 characters. |
| `service_area.zones[].name` | yes | — | A short unique name matching `[a-z0-9][a-z0-9-]*`. |
| `service_area.zones[].postal_codes` | yes | — | Codes or prefixes in the zone. A code or prefix belongs to one zone only; when prefixes of different zones match, the longest wins. A code in no zone is still served if `postal_codes` covers it; travel to it uses the flat `travel_buffer`. |
| `service_area.travel[].from`, `to` | yes | — | Two zone names. One row covers both directions. |
| `service_area.travel[].minutes` | yes | — | Travel minutes between them, `0` to `1440`. A zone to itself is `0` unless a row says otherwise. |

Postal codes are compared after upper-casing and removing spaces and hyphens,
so `sw1a 1aa` matches `SW1A1AA`, and `32159-1234` matches the prefix `32159`.
A code is letters and digits only, at most 12 after that.

### `[brand]` (optional)

Your accent color, logo and optional customer email footer on the public
booking pages and customer emails. The admin's **Settings → Brand and embed**
page (`/admin/brand`) edits all three.

```toml
[brand]
accent = "#1f3a93"
logo = "brand/logo.png"
email_footer = "Licensed & insured. Reply to this email with any questions."
```

| Key | Required | Default | Notes |
|---|---|---|---|
| `brand.accent` | no | penciled's teal | A `#rrggbb` color that fills the confirm button and the chosen day and time on booking pages, and styles the heading rule and main button in customer emails. It is checked against WCAG 2.2 AA: it must stand out from the light page background (`#f4f6f8`) by at least 3:1, and penciled picks white or dark button text, whichever reads better, which must reach 4.5:1. A color that fails is refused with the ratio it reached. Links and focus rings use the accent darkened just enough to read at 4.5:1; in dark mode the accent is lightened until it reads on the dark page. |
| `brand.logo` | no | none | `"brand/logo.png"`, `"brand/logo.jpg"` or `"brand/logo.webp"`, relative to the data folder; no other value is accepted. The file must be a PNG, JPEG or WebP image of at most 256 KB (PNG and JPEG at most 4096 pixels a side), checked by its first bytes when it is uploaded and again every time it is served. SVG is never accepted. The logo is shown above every public page and embedded inline (as a CID attachment) in customer emails, with the business name as its text alternative. |
| `brand.email_footer` | no | none | Optional plain text (up to 500 characters, newlines allowed) shown at the bottom of every customer email below your business name, phone and email. |

The admin's upload stores the file under the right name and removes a logo
of another type. To set a logo by hand, copy the image to one of those names
and set `logo` to match.

### `[embed]` (optional)

The sites that may show your booking pages in an iframe. Without it (the
default) every page sends `Content-Security-Policy: frame-ancestors 'none'`
and no site can frame them.

```toml
[embed]
allowed_origins = ["https://www.example.com"]
```

| Key | Required | Default | Notes |
|---|---|---|---|
| `embed.allowed_origins` | no | `[]` | Up to 20 origins, each an `http://` or `https://` scheme and host with an optional port and nothing else (the same rule as `server.base_url`), like `"https://www.example.com"`. Hosts are letters, digits, dots and dashes or an IP address; wildcards are not accepted. Origins are lowercased and a default port (`:443`, `:80`) is dropped. |

With origins set, the public booking pages (`/`, `/<slug>`, `/b/<token>` and
their error pages) send `frame-ancestors 'self'` followed by those origins.
The admin, `/api`, `/mcp`, `/healthz`, `/llms.txt`, `/.well-known/` and
static files always keep `frame-ancestors 'none'`.

Add `?embed=1` to a booking link for the chromeless view meant for a frame:
no logo link to the service list, no "All services" link and no footer. The
flag is kept through picking a day, booking, and the booking's own page. When
`allowed_origins` is set, the embedded page posts `{ type: "penciled:resize",
height: <px> }` to the parent window via `postMessage` (only to origins in
`allowed_origins`, never `*`) whenever its height changes. The admin's Brand
and embed page gives a ready-made `<iframe>` and tiny resize listener script
for the all-services index page and for each enabled service:

```html
<iframe src="https://book.example.com/estimate-visit?embed=1" title="Book Estimate visit with Example Plumbing" style="width:100%;height:600px;border:0;max-width:100%" loading="lazy"></iframe>
<script>(function(){var o="https://book.example.com";window.addEventListener("message",function(e){if(e.origin!==o||!e.data||e.data.type!=="penciled:resize"||!(e.data.height>0))return;var fs=document.querySelectorAll('iframe[src^="'+o+'/"]');for(var i=0;i<fs.length;i++)if(fs[i].contentWindow===e.source)fs[i].style.height=Math.ceil(e.data.height)+"px";});})();</script>
```

### Prefilling the booking form

A link to `/<slug>` may carry plain details to fill in the form:
`name`, `email`, `phone` (visits only) and `postal` (visits: the postal code
is checked straight away). For example
`/estimate-visit?postal=32110&name=Ann%20Lee&email=ann@example.com`.
Values are trimmed; one longer than its field (`name` 200, `email` 254,
`phone` 40, `postal` 20 characters) or with a control character is ignored.
They are only shown in the form, escaped like anything else a visitor types,
and are kept in the day links of the picker. Nothing is booked until the
visitor confirms.

### Secrets

Settings that need a secret (a mail or CalDAV password, an OAuth client secret) never hold
the value itself. They take a key pair, and exactly one of the two must be set:

| Key | Meaning |
|---|---|
| `<name>_file` | Path relative to the data folder, conventionally `secrets/<name>`. It must stay inside the data folder (an absolute path, one with `..`, or a symlink that leads out of the folder is refused). The file must not be readable by group or others (`chmod 600`). Trailing line breaks are ignored. |
| `<name>_env` | The name of an environment variable holding the value. |

```toml
password_file = "secrets/smtp_password"
# or
password_env = "PENCILED_SMTP_PASSWORD"
```

### `[mail]` (optional)

Sends confirmation, reschedule and cancellation emails (plain text, HTML, and an
`invite.ics` attachment) to the visitor and the owner over the owner's SMTP
mailbox. Omit the `[mail]` table to turn mail off: bookings still work, the booking
page asks the visitor to save it rather than saying they were emailed, the
admin dashboard shows a warning, and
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

The file name without `.toml` is the event type's slug and URL path. It must match `[a-z0-9][a-z0-9-]*`. The slugs `b`, `static`, `healthz`, `admin`, `api` and `mcp` are reserved and rejected by `penciled check`.

| Key | Required | Default | Description |
|---|---|---|---|
| `name` | yes | — | Display name of the event type. |
| `description` | no | — | A sentence or two for visitors, shown in the list and on the booking page. Line breaks are preserved; at most 500 characters. |
| `kind` | yes | — | `"exact"` (exact start times) or `"window"` (arrival windows). |
| `length` | yes | — | Job or meeting duration as a Go duration in whole minutes (for example `"30m"`, `"1h"`). Must be `> 0`. |
| `step` | no | `length` | `exact` only. Interval between offered start times in whole minutes (`> 0`). |
| `buffer_before` | no | `"0m"` | Prep time before a booking, in whole minutes (`>= 0`). |
| `buffer_after` | no | `"0m"` | Buffer after a booking, in whole minutes (`>= 0`). |
| `minimum_notice` | no | `"0m"` | Minimum lead time from now before a slot can be booked, in whole minutes (`>= 0`). |
| `how_far_ahead` | yes | — | Booking horizon in whole days, written `"<N>d"` (for example `"21d"`). Must be `> 0`. |
| `cancel_cutoff` | no | `"0m"` | How long before the start a visitor can no longer cancel or reschedule from their own link, in whole minutes, at most `"720h"` (30 days). Inside it the booking page tells them to contact you (with `business.phone` and `business.email` when set). The owner can still change the booking from the admin, the CLI and the API. `"0m"` keeps self-service open until the booking starts. While this value cannot be read, cancelling online is closed too. Rescheduling online also needs `config.toml` and the rest of this file to be free of errors. |
| `daily_cap` | no | `0` | Maximum bookings per local day (`0` = no cap). |
| `time_zone` | no | `business.time_zone` | Optional IANA time zone override for this event type. |
| `enabled` | no | `true` | Set to `false` to pause an event type without deleting its file. |
| `archived` | no | `false` | Set to `true` to archive a service: hidden from the admin list by default, its booking link returns "no longer available" (HTTP 410), and existing bookings are kept. |
| `needs_address` | no | `false` | A visit to the customer's address: the page asks for the postal code first and checks it against `[service_area]`, the booking needs a phone number, street, city and postal code, times are shown in the event type's own zone, and travel time is kept around the job. It is the same as one `[[meeting]]` with `method = "address"`, and is how penciled writes that method. See [`[[meeting]]`](#meeting-optional). |
| `travel_buffer` | no | `"0m"` | `needs_address` only. Travel kept between this visit and another when the zone table has no answer (either zone unknown, or no row), in whole minutes. |
| `reminders` | no | none | Reminder emails to the customer, as up to 3 lead times before the start, each from `"15m"` to `"168h"` (7 days) in whole minutes, no repeats (for example `["24h", "2h"]`). See [Reminder emails](#reminder-emails). |

#### Travel time

For a visit, the travel between two jobs is the zone table's minutes when
both postal codes are in zones with a row (or the same zone), otherwise the
`travel_buffer` of the event type being booked. Meetings (no address) take no
travel. Visits of every event type count, each with its own length.

- **Exact times:** the gap between two jobs is at least the buffers plus the
  travel between them, in both directions.
- **Arrival windows**, worst case: a job in an earlier window may arrive at
  the very end of its window, so it is clear at its window end plus its
  length. Add the travel; the later window is offered only if that moment
  is before the later window's end. The same holds the other way round for
  a job already booked in a later window. Jobs in the same window do not add
  travel to each other: the window's capacity governs them.

#### Reminder emails

With `[mail]` set up, each lead time in `reminders` queues one email to the
customer when a booking is made or moved: `["24h", "2h"]` sends one a day
before and one two hours before. The email gives the time in the
customer's zone (a visit's in the business zone), the address for a visit,
and the links to reschedule or cancel. It has no calendar invite: the
confirmation already did that.

- A reminder whose time has already passed when the booking is made is not
  queued. A booking made 5 hours ahead with `["24h", "2h"]` gets only the
  2-hour one.
- Cancelling a booking stops its reminders. Moving it stops the reminders
  for the old time and queues new ones for the new time. A reminder is only
  ever sent for the time the booking still has.
- Each reminder is sent once. The queue lives in `penciled.db`
  (`mail_reminders`), so a restart neither loses nor repeats one. A reminder
  the server was in the middle of sending when it stopped is marked failed,
  not sent again.
- While outbound delivery is paused (`penciled outbound pause`, a restore, or
  a changed `base_url`), due reminders wait. On resume, a booking that has
  started gets none, and of several reminders due at once only the nearest is
  sent.
- Changing `reminders` applies to bookings made or moved after the change.
- Reminders need `penciled serve` running: its delivery worker sends them.
  With mail off, none are queued.

### `[[meeting]]` (optional)

How the service's appointments happen. List one table per allowed method;
with more than one, the customer picks while booking ("How would you like to
meet?"), and can pick again when rescheduling. The owner can also change it
on the appointment's admin page. The method and what the customer is told
are stored with the booking, so editing the service later does not change
appointments already made. Links and phone numbers are shown only after
booking: on the confirmation page, in every email (confirmation, reschedule,
reminders), in the `.ics` file (`LOCATION`, the join link in `URL`, and
`DESCRIPTION`) and on the Google or CalDAV event (location and
description), never on the public service page.

```toml
[[meeting]]
method = "video"
url = "https://zoom.us/j/1234567890"
instructions = "The room opens five minutes early."

[[meeting]]
method = "we_call"
```

| `method` | Settings | The customer is asked | The customer is told |
|---|---|---|---|
| `"address"` | none (the `[service_area]` and `travel_buffer` apply) | address and phone | the arrival window and address, as for `needs_address = true` |
| `"office"` | `address` (optional; defaults to `business.office_address`) | — | the address, with a map link |
| `"we_call"` | `instructions` (optional) | phone (required) | "*Business* will call you at *phone* at the appointment time." |
| `"you_call"` | `phone` (optional; defaults to `business.phone`) | — | "Call *number* at the appointment time.", with a tap-to-call link |
| `"video"` | `url` (required, `https://` only), `instructions` (optional) | — | a Join button with the link |
| `"google_meet"` | `instructions` (optional); requires Google Calendar connected with `write` on | — | a fresh Google Meet link made per booking, emailed and shown with a Join button |
| `"other"` | `text` (required) | — | the text |

- Each method may be listed once. Text settings are one line, at most 500
  characters; `url` at most 2000.
- `"address"` cannot be combined with other methods: a visit asks for the
  postal code before it shows any time. Make a separate service for it.
- `"office"` with no address anywhere, or `"you_call"` with no phone
  anywhere, loads but is not offered to customers; the admin's service page
  says why.
- A service with no `[[meeting]]` and no `needs_address` says nothing about
  where it happens, as before. Files written before meeting methods load
  unchanged.

### `[[question]]` (optional)

Up to 5 questions every customer answers on the booking form, in the order
written. There is no branching: every question is always asked. Answers are
stored with the booking and shown on its admin page, the day sheet, the
owner's emails, and the API, CLI and MCP booking output. They are never sent
in webhooks.

| Key | Required | Default | Description |
|---|---|---|---|
| `id` | yes | — | The key the answer is stored under, unique in the file: `[a-z0-9][a-z0-9_-]*`, at most 32 characters. Keep it when rewording the label. |
| `label` | yes | — | The question as customers see it. One line, at most 200 characters. |
| `kind` | yes | — | `"text"` (one line, up to 500 characters), `"choice"` (one of `options`) or `"checkbox"` (yes or no). |
| `required` | no | `false` | Text and choice: must be answered. Checkbox: must be ticked. |
| `options` | `choice` only | — | 2 to 10 distinct options, each one line of at most 100 characters. Not allowed for other kinds. |

```toml
[[question]]
id = "gate-code"
label = "Gate code or parking notes"
kind = "text"

[[question]]
id = "pets"
label = "Any pets at home?"
kind = "choice"
required = true
options = ["None", "Dog", "Cat", "Other"]

[[question]]
id = "terms"
label = "I agree to the cancellation terms"
kind = "checkbox"
required = true
```

The label and kind are copied onto the booking when it is made, so later
edits to a question do not change what an earlier customer was asked. A
booking through the API, MCP or CLI passes answers keyed by `id`
(`--answer gate-code=1234` on the CLI); an unknown `id`, a missing required
answer or a choice that is not one of the options is refused.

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
The database also caches calendar busy time, records which calendar event
belongs to which booking (and the retry state of a calendar write that failed), keeps a visit's address with the zone its postal
code was in when it was booked (moving the booking keeps both), the meeting
method chosen and what the customer was told about it, the answers to
an event type's questions, and the queue of reminder emails. After deleting it, run `penciled sync` before
bookings are taken again.

## Testing Aid

`slots`, `book`, `bookings`, `cancel`, `reschedule`, `serve`, `sync`, `check` and `day` accept `--now <RFC3339>` (for example `--now 2027-03-01T12:00:00Z`) to pin the clock for deterministic testing and goldens. It sets the minimum-notice and horizon reference, what counts as upcoming, the stored created and updated times, the calendar sync window and the ages `check` reports.

## Webhooks

No endpoints are configured by default. Manage them at `/admin/webhooks`.
The owner-only SQLite database stores endpoint URLs, recoverable signing
keys and delivery history. Protect backups like the live database. Replace
an endpoint to rotate its key. Disabling it holds pending deliveries and
skips new events. Deleting it removes its queue and history.

Use HTTPS. The sender checks each connection after DNS resolution and
never uses HTTP proxies or follows redirects. For a trusted development
network, start `serve` with `PENCILED_ALLOW_LOCAL_WEBHOOKS=1` to permit
HTTP and private or loopback addresses. Link-local metadata stays blocked.
Leave this unset on public installations.

Restore protection holds all deliveries, including tests, while new events
continue to queue. Verify the endpoints before running
`penciled outbound resume`. See [delivery and signing](api.md#outbound-webhooks).
