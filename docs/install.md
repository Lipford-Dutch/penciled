# Installing penciled

This guide takes you from nothing to a booking page your customers can use.
It is written for the owner of a service business, or the friend who helps
them with computers. You can try penciled in the desktop app without a
terminal. To run a server yourself, you will type a few commands.

## Desktop app

Choose your download on the [Releases page](https://github.com/Lipford-Dutch/penciled/releases/latest).
These are the filenames for v0.3.5.

| Computer | Download | Install |
|---|---|---|
| Windows, x64 | `Penciled-v0.3.5-Windows-x64-setup.exe` | Run the installer. |
| Mac with Apple silicon | `Penciled-v0.3.5-macOS-arm64-signed.dmg` | Versions after v0.3.5 need macOS 15 or newer. Open the disk image and drag Penciled to Applications. |
| Linux, x86-64 (Debian or Ubuntu) | `Penciled-v0.3.5-Linux-amd64.deb` | Open the package in your software installer. |
| Linux, x86-64 (AppImage) | `Penciled-v0.3.5-Linux-x86_64.AppImage` | v0.3.5 needs Ubuntu 26.04 or newer, later versions Ubuntu 24.04 or newer, or Debian 13 with a desktop. Allow the file to run as a program, then open it. |

On Ubuntu 24.04 or Debian 13, use the `.deb` package of v0.3.5. Its AppImage does
not start there: it needs glibc 2.43 or newer, a part of the system that
`ldd --version` shows the version of.

The desktop app includes the server. On first launch, it opens the local
workspace with the setup code filled in. Choose how you meet customers,
set your owner password and enter your business details. The app keeps
the data on this computer and chooses its own local port.

The local booking page is only on this computer by default. Quitting
Penciled stops the local server. If you already run a server elsewhere,
choose **Workspace → Switch Server / Workspace…** and add its HTTPS
address. Switching servers leaves your local appointments on this computer.

[Desktop app](DESKTOP.md) has the rest: using it with a server, backing up and
updating.

### Check the installer

The installers come with a file of their own,
`Penciled-<version>-desktop-checksums.txt`. It shows that your download is the
file on the release page and arrived whole. Who made it is shown by the
signature, which the Mac and Windows installers have. In the folder with both
files, on Linux:

```console
$ sha256sum -c Penciled-<version>-desktop-checksums.txt --ignore-missing
```

On a Mac, use `shasum -a 256 -c` in place of `sha256sum -c`. On Windows, run
`Get-FileHash <installer>` in PowerShell and compare the result with the
installer's line in the file.

## Running a standalone server

For a public booking page that stays available when you quit the app,
follow the rest of this guide on a computer that stays on.

Part 1 does everything in the browser after penciled is running. Part 2 does
the same setup by editing files and running commands, for people who prefer
that.

## What you need

- A computer that stays on: a small Linux server, a home server, a Mac mini,
  or a cheap virtual server from any hosting company. Linux and macOS on
  Intel or ARM (Apple silicon, Raspberry Pi 4 and newer with a 64-bit
  system) are supported. The Windows download is the desktop app.
- About 50 MB of disk and 50 MB of memory for the standalone server.
- For mail to your customers: your own mailbox's SMTP settings (any provider
  that lets you send with an app password works).
- For customers to book from anywhere: an address on the internet. [Put
  it on the internet](on-the-internet.md) shows two free ways.

penciled needs no account anywhere and no paid service. It stores
everything in one folder, the **data folder**.

# Part 1: install and set up in the browser

## 1. Install

Pick one of the two ways.

### Option A: download the program

1. On the project's GitHub page, open **Releases** and download two files
   from the newest release: the archive for your computer, and
   `checksums.txt`.

   | Computer | Archive |
   |---|---|
   | Linux, Intel or AMD | `penciled_<version>_linux_amd64.tar.gz` |
   | Linux, ARM (Raspberry Pi, ARM servers) | `penciled_<version>_linux_arm64.tar.gz` |
   | Mac with Apple silicon (M1 and newer) | `penciled_<version>_darwin_arm64.tar.gz` |
   | Mac with an Intel processor | `penciled_<version>_darwin_amd64.tar.gz` |

2. Put both in a new folder, say `~/penciled`, open a terminal there, and
   check that the download is complete and unchanged. This example is
   release `v0.3.5` on Linux; use the names of the files you downloaded:

   ```console
   $ sha256sum -c checksums.txt --ignore-missing
   penciled_v0.3.5_linux_amd64.tar.gz: OK
   ```

   On a Mac, use `shasum -a 256 -c checksums.txt --ignore-missing`.

3. Unpack it and check it runs:

   ```console
   $ tar -xzf penciled_v0.3.5_linux_amd64.tar.gz
   $ ls
   LICENSE
   README.md
   THIRD_PARTY_NOTICES.md
   checksums.txt
   penciled
   penciled.service
   penciled_v0.3.5_linux_amd64.tar.gz
   $ ./penciled version
   penciled v0.3.5
   ```

   On a Mac, if the system says penciled cannot be opened because the
   developer cannot be verified, allow it under *System Settings → Privacy &
   Security* and run it again.

### Option B: Docker

If the computer already runs Docker, get the source of the latest release
and start it from there. The first command asks GitHub which release is the
latest and fetches that one into a new folder named `penciled`:

```console
$ git clone --branch "$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/Lipford-Dutch/penciled/releases/latest | sed -n 's|^.*/releases/tag/\(v[0-9][0-9.]*\)$|\1|p')" https://github.com/Lipford-Dutch/penciled.git
$ cd penciled
```

Git then says a few lines about a "detached HEAD". That is expected: the
folder holds one release, not work in progress.

Without Git, download **Source code (zip)** from the
[latest release](https://github.com/Lipford-Dutch/penciled/releases/latest),
unpack it and rename the folder to `penciled`. Docker names your data after
this folder, so keep the name the same when you update.

In that folder:

```console
$ docker compose up -d
$ docker compose ps --format '{{.Name}} {{.Status}}'
penciled-penciled-1 Up 5 seconds (healthy)
```

If another program already uses port 3003, make the `.env` file described
below with `PENCILED_PORT` and `PENCILED_BASE_URL` in it first.

The first run builds the image, which takes a minute. The data folder is a
Docker volume, mounted at `/data`. Docker puts the source folder's name in
front of the container's and the volume's names: in a folder named
`penciled` the volume is `penciled_penciled-data`. The image has no
shell; it runs as an ordinary user (uid 65532), not root, and checks its own
health every 30 seconds.

`compose.yaml` publishes penciled only to the computer itself, at
`http://127.0.0.1:3003`. Step 6 makes it public. The settings you can give
it as environment variables are in a file named `.env` next to
`compose.yaml`, one per line. You make this file yourself; without it the
defaults apply. After changing it, run `docker compose up -d` again:

| Variable | What it does |
|---|---|
| `PENCILED_BASE_URL` | The public address of your booking pages, for example `https://book.example.com`. Wins over the one set in the admin. |
| `PENCILED_SETUP_CODE` | Your own code for the first-run setup page, in place of the one penciled makes and prints in its log. See [The setup code](guide/first-run.md#the-setup-code). |
| `PENCILED_PORT` | The port on this computer, `3003` unless you set it. If you do, and have no public address yet, also set `PENCILED_BASE_URL` to `http://localhost:` and the port. |
| `PENCILED_ADDR` | Where penciled listens. The image sets `0.0.0.0:3003`; leave it. |
| `PENCILED_DATA` | The data folder. The image sets `/data`; leave it. |
| `PENCILED_RESTORE` | Set to `1` when starting from a restored backup at the same address to pause webhooks, outgoing emails and Google Calendar writes until you run `penciled outbound resume`. Remove it afterward. |

To use a folder on the computer in place of the volume, make the folder
first (if Docker makes it, it belongs to root and penciled cannot write to
it), mount it at `/data` and run the container as the folder's owner, for
example
`mkdir -p data && docker run -d --user "$(id -u):$(id -g)" -v "$PWD/data:/data" -p 127.0.0.1:3003:3003 penciled:local`.

Every command in this guide works in the container: put
`docker compose exec penciled /penciled` in front of it. Before you finish
setup (step 3) there is no service yet, so `check` counts 0 event types:

```console
$ docker compose exec penciled /penciled check
ok (0 event types)
mail: not configured
```

`admin password` cannot hide what you type in a container, so it reads the
password only from a pipe:
`printf '%s\n' 'your password' | docker compose exec -T penciled /penciled admin password`.

### Running it all the time (Linux with systemd)

For Option A on a Linux server, the `penciled.service` file that came in the
Linux archive (`deploy/penciled.service` in the source) runs penciled in
the background, starts it at boot and restarts it if it stops. Its first
lines say how to install it. Run the commands below in the folder you
unpacked the archive in. It keeps the data folder in
`/var/lib/penciled`, runs as a user named `penciled` that can write nowhere
else, and listens on `127.0.0.1:3003`. As root:

```console
# useradd --system --home-dir /var/lib/penciled --shell /usr/sbin/nologin penciled
# install -m 755 penciled /usr/local/bin/penciled
# install -m 644 penciled.service /etc/systemd/system/penciled.service
# systemctl daemon-reload
# systemctl enable --now penciled
# journalctl -u penciled --no-pager
penciled: no config.toml in /var/lib/penciled; wrote a starter one (finish setup at /admin/setup)
penciled: listening on http://127.0.0.1:3003
penciled: admin setup is open at /admin/setup; setup code: k3td-9xwq-4hmn-p7ra
```

Run other commands as the `penciled` user, on its data folder:

```console
# runuser -u penciled -- env PENCILED_DATA=/var/lib/penciled penciled check
ok (2 event types)
calendar ics:work: ok, synced under a minute ago
mail: ok (no authentication)
```

Environment variables (`PENCILED_BASE_URL`, `PENCILED_SETUP_CODE`) go in an
override made with `systemctl edit penciled`; the unit file shows an example.

## 2. Start it

With Option A, in the folder where you unpacked it:

```console
$ ./penciled serve
penciled: no config.toml in ./data; wrote a starter one (finish setup at /admin/setup)
penciled: listening on http://127.0.0.1:3003
penciled: admin setup is open at /admin/setup; setup code: k3td-9xwq-4hmn-p7ra
```

It makes the data folder `./data` next to it and keeps running until you
press Ctrl-C. Docker and systemd start it for you.

## 3. First-run setup

Open <http://127.0.0.1:3003/admin> in a browser on the same computer (with
your own port in place of 3003 if you set `PENCILED_PORT`). The first time, you
see **Set up your booking page**. It asks how you meet customers, for your video
meeting link if you have one, the setup code, a password, and your business name
and time zone. [First-run setup](guide/first-run.md) explains each question.

The **setup code** is on the line penciled printed when it started, such as
`setup code: k3td-9xwq-4hmn-p7ra` above. Yours is different, and changes at each
start: if there are several, use the last one. With Docker, read it with
`docker compose logs`; with systemd, `journalctl -u penciled`.

Press **Finish setup**. You are signed in and see the dashboard, with your first
service made and a checklist of what to do before you share your booking link.

The admin works on a phone as well as on a computer. Your public booking
page is the address shown on the dashboard, `http://127.0.0.1:3003` for now.

## 4. Make a service of each kind

A service is one thing customers can book. Open **Services → New service**.

- **A meeting at an exact time** (a phone call, a video meeting, an
  appointment at your office): choose *Exact start times*, set the
  *Appointment length* (30 minutes), *Spacing between start times* (30
  minutes), *Buffer after* (10 minutes) and your *Weekly hours*. Under *How
  you meet*, tick each way it can happen, such as *We call you*.
- **A visit with arrival windows** ("we will arrive between 8:00 and
  10:00"), if you go to your customers: for *Scheduling style* choose
  *Arrival windows*, set the *Appointment length* (1 hour), tick *At your
  address* under *How you meet*, add windows with *Appointments per window*
  (8:00 to 10:00, 2), and fill in *Weekly hours*. Set *Fallback travel time*
  (30 minutes): the time kept free between two visits when penciled cannot tell how far
  apart they are.

Each length is a number and a unit: minutes, hours or days.

Both kinds have *Minimum notice* (how soon a customer can book) and *How far
ahead (days)*. Save, then open your booking page: each service has its own
link, like `http://127.0.0.1:3003/intro-call`.

## 5. Set the service area

For visits, open **Settings → Business** (the service area is hidden there if you answered *I meet them*; switch the mode to *I go to them* or *Both* first):

- **Served postal codes or prefixes**: whole codes or the start of codes. `321`
  covers every code starting 321. Leave it empty to go anywhere.
- **Outside-area message**: what a customer outside it
  reads, for example "We do not travel to that area yet. Call us on 555
  0142."
- **Zones** and **Travel table** (optional): group codes into zones, such as
  north `3210` and south `3211`, and say how many minutes it takes to drive
  between them (45). penciled then keeps that time free between jobs in
  different zones. Nothing is looked up on a map; the minutes are yours.

A customer types their postal code first and sees times only if you go
there. [service-business.md](service-business.md) explains how travel time
decides which windows are offered.

## 6. Put it on the internet

So far only your own computer can open the booking page. To let customers in,
give penciled a public `https` address, then type it in **Settings → Business →
Public booking address**. [Put it on the internet](on-the-internet.md) shows two
free ways, for a server and for a computer at home or the office.

Do this before you connect Google Calendar: the sign-in uses this address.

## 7. Connect Google Calendar

penciled can read your busy time from Google Calendar and put each booking
on it. You create a free sign-in key (an "OAuth client") in your own Google
account once; it takes about ten minutes.
[google-calendar.md](google-calendar.md) walks through it.

In short: with a public `https` address (step 6), create a **Web
application** client, paste its ID and secret into **Calendars & email → Calendars**, press
**Connect Google Calendar** and choose your calendars. Without one, use the
command `penciled connect google` on a computer with a browser.

## 8. Add a calendar feed (ICS)

Any calendar that publishes a feed address can block times: open
**Calendars & email → Calendars**, give the feed a short name (`work`) and paste its address.
penciled reads it now and every 15 minutes after.

- **HEY Calendar**: HEY offers a feed per calendar ("Get an ICS feed" in the
  calendar's sharing options). penciled reads your busy time from it but
  cannot write to HEY; you get each booking as a mailed invite (step 9).
- **Apple iCloud, Fastmail, Nextcloud and other CalDAV calendars**: connect
  them with an app-specific password instead, and penciled can also write
  bookings into them. See [caldav.md](caldav.md). A read-only feed works too:
  in Apple's Calendar app, share the calendar as a *Public Calendar* and copy
  its `webcal://` address. Anyone with that address can see the calendar, so
  treat it like a password.
- **Outlook and others**: use the calendar's "publish" or "ICS" address.

Until a calendar has been read once, penciled offers no times at all rather
than times that might be taken. If a feed fails later, penciled keeps the
busy time it last read.

## 9. Mail through your own mailbox

Open **Calendars & email → Email** and enter your mailbox's outgoing (SMTP) settings: *SMTP
host*, *Port* and *Security* (*STARTTLS (port 587)* or *TLS (port 465)*, as
your provider says), *Username*, *Password or app password* and the *From
address*. Most providers want an **app password** here, made in your
mailbox's security settings, not your normal password. Save, then press
**Send test message**; it goes to the owner address.

From then on every booking, change and cancellation mails the customer and
you, with an invite your calendar app can add. Customers' mail has links to
cancel or move the booking.

## 10. Backup and restore

Make a backup before you rely on penciled, before each update, and as often as
you can afford to lose appointments. [Backup and restore](backup.md) has the
command for each way of installing, how to restore one, and how to check it.

## 11. Updating

[Updating penciled](updating.md) has the steps for the program and for Docker,
and how to go back to an older version. [Back up](backup.md) first.

## Checking on it

- The dashboard shows calendar and mail status.
- `penciled check` checks every file, calendar and the mail server and says
  what is wrong.
- `GET /healthz` answers 200 while bookings can be taken, and
  `penciled healthcheck` asks it from the same computer (exit 0 or 1). What
  it reports is in [operations.md](operations.md).

# Part 2: the same setup by files and commands

Everything the admin does is saved in the data folder's text files, so you
can do it all by hand, or have a script or an assistant write them.
[config.md](config.md) describes every setting.

1. Make a data folder with a working sample (a visit type, a meeting type
   and a sample service area to edit):

   ```console
   $ ./penciled init ./data
   initialized ./data
   $ ./penciled check
   ok (2 event types)
   mail: not configured
   $ ./penciled types
   estimate-visit  window  60m  America/New_York  Estimate visit
   intro-call      exact   30m  America/New_York  Intro call
   ```

2. Edit `data/config.toml` (business name, time zone, service area) and
   `data/types/*.toml` (one file per event type; the file name is the link,
   `estimate-visit.toml` is `/estimate-visit`). Run `./penciled check`
   after each change; it names the file and setting that is wrong.

3. Set the owner password, which also closes the setup page. It asks twice,
   or reads two lines from a pipe:

   ```console
   $ printf "%s\n%s\n" "cli-owner-password-1" "cli-owner-password-1" | ./penciled admin password
   owner password updated; all admin sessions signed out
   ```

4. Mail: put the password in a file only you can read, then add `[mail]` to
   `config.toml` ([config.md](config.md#mail-optional) has an example):

   ```console
   $ mkdir -p data/secrets && chmod 700 data/secrets && printf "%s\n" "app-pass-1234" > data/secrets/smtp_password && chmod 600 data/secrets/smtp_password
   $ ./penciled mail test
   sent test mail to owner@example.com
   ```

5. Calendars: add `[[calendar.ics]]` entries, and `[calendar.google]` with
   `penciled connect google` ([google-calendar.md](google-calendar.md)).
   Read them once:

   ```console
   $ ./penciled sync
   calendar ics:work: ok, synced under a minute ago
   $ ./penciled check
   ok (2 event types)
   calendar ics:work: ok, synced under a minute ago
   mail: ok
   ```

6. Try it before going live:

   ```console
   $ ./penciled slots estimate-visit --postal 32101 | head -3
   2026-12-07 08:00 EST to 10:00 (2 left)
   2026-12-07 10:00 EST to 12:00 (2 left)
   2026-12-07 13:00 EST to 15:00 (1 left)
   $ ./penciled day
   Thursday 2026-12-03 (America/New_York)
   (no jobs)
   ```

7. Start it with `./penciled serve`. Where it listens and its public
   address come from, in order: the `--addr` flag, then `PENCILED_ADDR` and
   `PENCILED_BASE_URL`, then `[server]` in `config.toml`, then the default
   `127.0.0.1:3003`. With no public address set, it is the address `serve`
   listens on, so `--addr 127.0.0.1:3791` gives `http://127.0.0.1:3791`. The data folder comes from `--data`, then
   `PENCILED_DATA`, then `./data`.

`penciled help` lists every command, and [Command line](reference/command-line.md)
explains them.
