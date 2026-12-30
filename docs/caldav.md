# Connecting Apple iCloud and other CalDAV calendars

penciled can check when you are busy on your calendar, and put bookings on it.
This page is for calendars that offer CalDAV, a common way to share a calendar
with other apps: Apple iCloud, Fastmail, Nextcloud, Radicale, Baikal and most
calendar servers you run yourself. It signs in with a username and
password. No one else's server sits between penciled and your calendar, and
nothing here costs money.

What penciled does with the access:

- With `busy = true` (the default), it reads the events on that calendar from
  a day ago to a day after the furthest any service can be booked, and
  treats them as busy. Events marked free, cancelled events and penciled's own
  booking events don't count. Repeating events are
  expanded the same way as in an ICS feed.
- With `write = true`, it puts each confirmed booking on that calendar as an
  event, moves the event when the booking is rescheduled and deletes it when
  the booking is cancelled. The event's notes have the visitor's name, email
  address, phone and note. Only one CalDAV calendar can take bookings (a
  Google calendar can take them too, at the same time).

## Apple iCloud

iCloud does not accept your Apple Account password from other apps. You need
an **app-specific password**, which needs two-factor authentication on your
Apple Account (it is on for nearly every account).

1. Sign in at [account.apple.com](https://account.apple.com).
2. Open **Sign-In and Security**, then **App-Specific Passwords**.
3. Add one named `penciled` and copy it (it looks like `abcd-efgh-ijkl-mnop`).
   Apple shows it once.

Then, on `/admin/calendars` under **Apple iCloud and CalDAV calendars**:

1. **Short name:** `icloud` (or anything in lowercase letters, numbers and dashes).
2. **Calendar address:** `https://caldav.icloud.com/`.
3. **Username:** your Apple Account email address.
4. **Password:** the app-specific password.
5. Tick what penciled should do with the calendar, then **Add CalDAV calendar**.

`https://caldav.icloud.com/` is the server, not a calendar, so penciled signs
in, lists the calendars on your account with their addresses, and asks you to
pick one. Copy the address of the calendar you want (it looks like
`https://p42-caldav.icloud.com/1234567890/calendars/home/`) into **Calendar
address**, type the password again, and save. penciled signs in once more
before anything is written, so a wrong password or address is caught at once.

To stop penciled's access, delete the app-specific password at
account.apple.com, or remove the calendar from `/admin/calendars`.

## Fastmail, Nextcloud, Radicale, Baikal and others

The steps are the same; only the address and password differ. Enter your
server's address to list your calendars, or the calendar's own address
directly:

| Server | Server address | Password |
|---|---|---|
| Fastmail | `https://caldav.fastmail.com/` | An app password (Settings, Privacy & Security, Manage app passwords) with CalDAV access |
| Nextcloud | `https://cloud.example.com/remote.php/dav/` | An app password (Personal settings, Security, Devices & sessions) |
| Radicale | `https://radicale.example.com/` | Your Radicale password |
| Baikal | `https://dav.example.com/dav.php/` | Your Baikal password |

The address must be `https`. A server on your own network with plain `http`
(`http://192.168.1.10:5232/`, `http://localhost:5232/`) is allowed only for a
local address, and penciled only connects to loopback or private network
addresses at all when `PENCILED_ALLOW_LOCAL_FEEDS=1` is set, as for ICS feeds.
Link-local addresses (where cloud metadata services live) are always refused.

## In `config.toml`

The web admin writes this; you can write it by hand or let an agent do it.

```toml
[[calendar.caldav]]
name = "icloud"
url = "https://p42-caldav.icloud.com/1234567890/calendars/home/"
username = "you@icloud.com"
password_file = "secrets/caldav_icloud_password"
busy = true
write = true
```

The password is a [secret reference](config.md#secrets): `password_file` (a
file only you can read, `chmod 600`) or `password_env`. The web admin stores it
in `secrets/caldav_<name>_password`. Every key is in
[config.md](config.md#calendar-optional).

To find a calendar's address from the command line, put the server address in
`url` and run:

```bash
penciled caldav test icloud
```

It signs in to each CalDAV calendar (or the one named) and prints `ok` with
the calendar's name, or, for an address that is not a calendar, the calendars
on the account. It exits 1 while one fails.

## When a booking is made, moved or cancelled

penciled saves the booking first and then changes your calendar, so a slow or
broken calendar never holds up a customer.

If the change fails, penciled keeps it and tries again after 30 seconds, then 1,
2, 4 and 8 minutes, then every 15 minutes, until it works. Trying again never
makes a second event. `penciled check` tells you when changes are waiting.

While [sending is paused](guide/calendars-and-email.md#if-sending-is-paused),
changes wait and nothing is sent. Your busy time is still read.

## When something fails

A calendar that can't be read keeps the busy time it last read; one that has
never been read blocks every slot. **penciled never opens times because a
calendar failed.** The error shows on `/admin/calendars`, in `penciled check`
and `penciled sync`, and a `calendar.sync_failed` webhook is sent if you
subscribed to it. Errors give the server's status (`401 Unauthorized`, `503
Service Unavailable`) and never the calendar's address, the password or what
the server sent back.

| Error | What to do |
|---|---|
| `401` or `403` | Check the username and password. For iCloud, use an app-specific password, not your Apple Account password, and your Apple Account email. |
| `404` | The calendar address is wrong, or the calendar was deleted. Run `penciled caldav test` to list the calendars. |
| `that address is not a calendar` | Put one calendar's address in `url`, not the server's. |
| `feed address is not allowed` | The address is on your own network; set `PENCILED_ALLOW_LOCAL_FEEDS=1`. |

## Technical details

For whoever looks after the calendar server.

- penciled speaks CalDAV as in RFC 4791. Free events are the ones marked
  `TRANSP:TRANSPARENT`.
- A booking's event has the UID `penciled<booking id>t<created time>` and is
  stored at `<calendar address><UID>.ics`, so penciled finds it again.
- A new event is a `PUT` with `If-None-Match: *` (create only). If the event is
  already there, penciled replaces it. Moving a booking raises the event's
  `SEQUENCE`.
- A cancelled booking is a `DELETE`. An event already gone (`404` or `410`)
  counts as deleted.
- While changes wait to be tried again, `/healthz` says `degraded`.
