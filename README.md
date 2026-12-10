# penciled

penciled is a booking page you run yourself. Customers pick an arrival
window for a visit to their address, or a time for a call, and the job lands
on your calendar with travel time kept around it.

It is for a one-person trade or a small shop (plumbers, cleaners, HVAC,
window fitters, consultants) who would otherwise pay for Calendly and hand
it their calendar. It is one program and one folder of files, with no
account at anyone else's service and nothing to pay for.

<p>
  <img src="docs/images/booking-phone.png" alt="Booking page on a phone: a postal code check, a calendar of open days and the 1:00 PM to 3:00 PM arrival window" width="260">
  <img src="docs/images/admin-phone.png" alt="Day sheet on a phone: three visits in order with arrival windows, phone numbers, addresses, notes and the travel time between them" width="260">
</p>

<img src="docs/images/booking-desktop.png" alt="Booking page on a computer: the visit's details beside the calendar and arrival windows" width="800">

<img src="docs/images/admin-desktop.png" alt="Owner's dashboard: upcoming bookings, event types, calendar and mail status" width="800">

## Quick start

Download the archive for your computer from the Releases page, then:

```console
$ tar -xzf penciled_<version>_<os>_<arch>.tar.gz
$ ./penciled serve
penciled: no config.toml in ./data; wrote a starter one (finish setup at /admin/setup)
penciled: listening on http://127.0.0.1:3003
penciled: admin setup is open at /admin/setup; setup code: k3td-9xwq-4hmn-p7ra
```

Open <http://127.0.0.1:3003/admin>, enter the setup code from that last line,
choose an owner password, enter your
business name and time zone and your first event type. Your booking page is
at <http://127.0.0.1:3003>.

Or with Docker, from this folder: `docker compose up -d`, then the same
address.

[docs/install.md](docs/install.md) goes from there to a page on the
internet: calendars, mail, a service area, a reverse proxy or tunnel, and
backups.

## What it does

In version 1:

- **Visits with arrival windows**: "we will arrive between 8:00 and 10:00",
  with a number of jobs per window and a daily cap.
- **Service area** by postal code, with your own message for addresses you
  do not cover.
- **Travel time** between jobs, from zones and minutes you write down.
  Nothing is looked up on a map.
- **Day sheet**: the day's jobs in order with windows, phone numbers, addresses,
  notes and travel, on your phone or printed. Tap to call or open a map.
- **Plain meeting links** with exact start times, buffers, minimum notice
  and how far ahead people can book.
- **Google Calendar**: busy time read from it and bookings written to it,
  through a free key you create in your own Google account.
- **Calendar feeds** (ICS) from HEY, iCloud, Outlook, Fastmail and others,
  read for busy time.
- **Mail** through your own mailbox: confirmations, changes and
  cancellations with a calendar invite, and links for the customer to cancel
  or move the booking.
- **A web admin** for all of it, on a phone or a computer, and the same
  settings as plain text files and a command line for those who prefer them.
- One program for Linux and macOS (Intel and ARM), a Docker image recipe and
  a systemd unit.

Not yet: writing bookings to Apple iCloud (they arrive as mailed invites
until then), reminder mail, custom questions on the booking form, several
staff members, an embeddable widget, Windows. Payments and SMS need a paid
service, so they are not in version 1.

## Documentation

[docs/README.md](docs/README.md) lists every guide. The main ones:

- [Install guide](docs/install.md)
- [Running a service business](docs/service-business.md)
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
