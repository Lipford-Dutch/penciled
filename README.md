# penciled

penciled is a booking page you run yourself. Customers pick a time for a
call, a video meeting or a visit to your office, and the appointment lands on
your calendar with an email to both of you. If you go to your customers
instead, they can pick an arrival window and penciled keeps travel time
between visits.

It is for small businesses and freelancers: consultants, advisers,
attorneys, coaches, trades, anyone with one calendar or a small team who
would otherwise pay for Calendly and hand it their calendar. It is one
program and one folder of files, with no account at anyone else's service
and nothing to pay for.

<p>
  <img src="docs/images/booking-phone.png" alt="Booking page on a phone: a postal code check, a calendar of open days and the 1:00 PM to 3:00 PM arrival window" width="260">
  <img src="docs/images/admin-phone.png" alt="Schedule on a phone: three visits in order with arrival windows, phone numbers, addresses, notes and the travel time between them" width="260">
</p>

<img src="docs/images/booking-desktop.png" alt="Booking page on a computer: the visit's details beside the calendar and arrival windows" width="800">

<img src="docs/images/admin-desktop.png" alt="Owner's dashboard: upcoming appointments, services, calendar and email status" width="800">

## Quick start

**Desktop app.** Download the Windows x64 installer, Apple silicon Mac
disk image or Linux x86-64 package from [Releases](https://github.com/Lipford-Dutch/penciled/releases/latest).
Open Penciled to set up a local workspace with the setup code filled in.
To use an existing server, choose **Workspace → Switch Server / Workspace…**.

**Self-hosted server.** For a booking page that stays available when you
quit the desktop app, run penciled on a computer that stays on. Download
the Linux or macOS archive for that computer from Releases, then run:

```console
$ tar -xzf penciled_<version>_<os>_<arch>.tar.gz
$ ./penciled serve
penciled: no config.toml in ./data; wrote a starter one (finish setup at /admin/setup)
penciled: listening on http://127.0.0.1:3003
penciled: admin setup is open at /admin/setup; setup code: k3td-9xwq-4hmn-p7ra
```

Open <http://127.0.0.1:3003/admin>, say how you meet customers (you meet
them, you go to them, or both), enter the setup code from that last line,
choose an owner password and enter your business name and time zone.
penciled creates your first service: a 30-minute intro call, or an estimate
visit if you go to your customers. Your booking page is at
<http://127.0.0.1:3003>.

Or with Docker:

```console
$ git clone --branch "$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/Lipford-Dutch/penciled/releases/latest | sed -n 's|^.*/releases/tag/\(v[0-9][0-9.]*\)$|\1|p')" https://github.com/Lipford-Dutch/penciled.git
$ cd penciled
$ docker compose up -d
```

The first command asks GitHub which release is the latest and fetches that one.
Then open the same address. `docker compose logs penciled` shows the setup code.

[docs/install.md](docs/install.md) goes from there to a page on the
internet: calendars, mail, a service area, a reverse proxy or tunnel, and
backups.

## What it does

In version 1:

- **Meetings** with exact start times: calls, video meetings or visits to
  your office, with buffers, minimum notice, a daily cap and how far ahead
  people can book.
- **Appointments at the customer's address**, if you go to them: arrival
  windows ("we will arrive between 8:00 and 10:00"), a service area by postal
  code, and travel time between visits from zones and minutes you write
  down. Nothing is looked up on a map. Setup asks whether you need this;
  without it the admin hides these settings.
- **A schedule** for each day: the appointments in order with phone numbers,
  addresses, notes and travel, on your phone or printed. Close a day from it
  when something comes up.
- **Calendars**: busy time read from Google Calendar, Apple iCloud and other
  CalDAV calendars, and calendar feeds (ICS) from HEY, Outlook, Fastmail and
  others; appointments written to Google or a CalDAV calendar.
- **Email** through your own mailbox: confirmations, changes, cancellations
  and reminders with a calendar invite, and links for the customer to cancel
  or move the appointment.
- **A web admin** for all of it, on a phone or a computer, and the same
  settings as plain text files and a command line for those who prefer them.
- A desktop app for Windows, macOS and Linux, plus standalone server
  downloads for Linux and macOS (Intel and ARM), a Docker image recipe
  and a systemd unit.

Payments and SMS need a paid service, so they are not in version 1.

## Documentation

[docs/README.md](docs/README.md) lists every guide. The main ones:

- [Install guide](docs/install.md)
- [Going to your customers: visits, service area and travel](docs/service-business.md)
- [Web admin](docs/admin.md)
- [Connecting Google Calendar](docs/google-calendar.md)
- [Settings reference](docs/config.md)

## Building from source

Needs Go 1.27 and no C compiler:

```console
$ CGO_ENABLED=0 go build -o penciled ./cmd/penciled
$ bash scripts/accept.sh
```

The second command runs the tests and the full acceptance.
`scripts/build-release.sh <version> <folder>` builds the release archives.

## Licence

MIT, copyright Lipford-Dutch. See [LICENSE](LICENSE). The licences of the
libraries, fonts and icons built into penciled are in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
